package accountevents

import (
	"context"
	"log/slog"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"src.solsynth.dev/sosys/lighthouse/shared/platform/filerefs"
	"src.solsynth.dev/sosys/stargate/captcha"
	"src.solsynth.dev/sosys/stargate/model"
	"src.solsynth.dev/sosys/stargate/ports"
)

// AccountStore is the account/profile/social read surface the service needs.
// *store.Store implements it.
type AccountStore interface {
	GetAccountByID(ctx context.Context, id uuid.UUID) (*model.Account, error)
	GetAccountByName(ctx context.Context, name string) (*model.Account, error)
	GetOrCreateAccountProfile(ctx context.Context, accountID uuid.UUID) (*model.Profile, error)
	GetAccountsByIDs(ctx context.Context, ids []uuid.UUID) ([]model.Account, error)
	ListRelatedAccountIDs(ctx context.Context, accountID uuid.UUID, status model.RelationshipStatus, isRelated bool) ([]string, error)
	ListStatusesBetween(ctx context.Context, accountID uuid.UUID, from, to time.Time) ([]model.AccountStatus, error)
	ListStatusesForTimeline(ctx context.Context, accountID uuid.UUID) ([]model.AccountStatus, error)
	ListActivitiesForTimeline(ctx context.Context, accountID uuid.UUID) ([]model.PresenceActivity, error)
}

// ExperienceRecorder grants account experience. accountrecords.Store's
// AddExperienceWithMultiplier satisfies it through the module adapter.
type ExperienceRecorder interface {
	AddExperience(ctx context.Context, accountID uuid.UUID, reasonType, reason string, delta int64, multiplier float64) error
}

// CaptchaValidator verifies a captcha token (auth.AuthService).
type CaptchaValidator interface {
	ValidateCaptcha(ctx context.Context, token string) (bool, error)
}

// CaptchaVerifier is the action-aware form auth.AuthService also implements.
type CaptchaVerifier interface {
	VerifyCaptcha(ctx context.Context, token string, opts captcha.VerifyOptions) (bool, error)
}

// Deps is the service dependency set. Perks, Creditor and Files are optional
// ports: nil means the feature degrades (no captcha bypass, no payout, no file
// resolution) instead of panicking.
type Deps struct {
	Store    *Store
	Accounts AccountStore
	Rewards  ExperienceRecorder
	Perks    ports.Perks
	Creditor ports.Creditor
	Files    ports.Files
	// Refs records calendar artwork usage in the Drive file reference ledger.
	Refs    *filerefs.Client
	Captcha CaptchaValidator
	Notable *NotableService
	Fortune FortuneGenerator
	Log     *slog.Logger
	Now     func() time.Time
}

// Service is the account-events domain service.
type Service struct {
	deps Deps

	locks   sync.Map // account id -> *sync.Mutex
	captcha sync.Map // account id -> captchaDecision
}

// NewService constructs the service.
func NewService(deps Deps) *Service {
	if deps.Log == nil {
		deps.Log = slog.Default()
	}
	if deps.Now == nil {
		deps.Now = func() time.Time { return time.Now().UTC() }
	}
	return &Service{deps: deps}
}

func (s *Service) now() time.Time { return s.deps.Now().UTC() }

func (s *Service) log() *slog.Logger { return s.deps.Log }

// TimeZoneLocation resolves an IANA time zone name to a Location. A nil or
// invalid name yields nil so callers fall back to UTC.
func TimeZoneLocation(zone *string) *time.Location {
	if zone == nil {
		return nil
	}
	name := strings.TrimSpace(*zone)
	if name == "" {
		return nil
	}
	location, err := time.LoadLocation(name)
	if err != nil {
		return nil
	}
	return location
}

// requesterLocation resolves the all-day anchor zone for a calendar request:
// the authenticated requester's profile zone when present, otherwise the
// account's zone (public anonymous views), otherwise UTC.
func (s *Service) requesterLocation(ctx context.Context, viewerID *uuid.UUID, account *model.Account) *time.Location {
	if viewerID != nil {
		if account != nil && account.Profile != nil {
			if id, err := uuid.Parse(account.Id); err == nil && id == *viewerID {
				if location := TimeZoneLocation(account.Profile.TimeZone); location != nil {
					return location
				}
			}
		}
		if s.deps.Accounts != nil {
			if profile, err := s.deps.Accounts.GetOrCreateAccountProfile(ctx, *viewerID); err == nil && profile != nil {
				if location := TimeZoneLocation(profile.TimeZone); location != nil {
					return location
				}
			}
		}
		return time.UTC
	}
	if account != nil {
		if account.Profile != nil {
			if location := TimeZoneLocation(account.Profile.TimeZone); location != nil {
				return location
			}
		}
		if accountID, err := uuid.Parse(account.Id); err == nil && s.deps.Accounts != nil {
			if profile, err := s.deps.Accounts.GetOrCreateAccountProfile(ctx, accountID); err == nil && profile != nil {
				if location := TimeZoneLocation(profile.TimeZone); location != nil {
					return location
				}
			}
		}
	}
	return time.UTC
}

// accountLock serializes check-ins per account. Passing the same keyed mutex
// through the insert keeps concurrent requests from double-writing a day.
func (s *Service) accountLock(accountID uuid.UUID) *sync.Mutex {
	value, _ := s.locks.LoadOrStore(accountID, &sync.Mutex{})
	return value.(*sync.Mutex)
}

// ValidateCaptcha verifies a captcha token through the auth service.
func (s *Service) ValidateCaptcha(ctx context.Context, token string) (bool, error) {
	if s.deps.Captcha == nil {
		return false, nil
	}
	if verifier, ok := s.deps.Captcha.(CaptchaVerifier); ok {
		return verifier.VerifyCaptcha(ctx, token, captcha.VerifyOptions{Action: captcha.ActionCheckin})
	}
	return s.deps.Captcha.ValidateCaptcha(ctx, token)
}

// HasPerkSubscription reports whether the account has an active perk plan.
func (s *Service) HasPerkSubscription(ctx context.Context, accountID string) bool {
	return s.hasPerkSubscription(ctx, accountID)
}

// hasPerkSubscription mirrors the C# RemoteSubscriptionService check, now
// resolved from the integer perks.level permission node.
func (s *Service) hasPerkSubscription(ctx context.Context, accountID string) bool {
	if s.deps.Perks == nil || !s.deps.Perks.Available() {
		return false
	}
	level, err := s.deps.Perks.Level(ctx, accountID)
	if err != nil {
		s.log().Warn("resolve perk level", "account", accountID, "error", err)
		return false
	}
	return level > 0
}

// normalizeCalendarTags mirrors NormalizeCalendarTags: trim, lower-case,
// de-duplicate, sort.
func normalizeCalendarTags(tags []string) []string {
	seen := make(map[string]struct{}, len(tags))
	out := make([]string, 0, len(tags))
	for _, tag := range tags {
		trimmed := strings.ToLower(strings.TrimSpace(tag))
		if trimmed == "" {
			continue
		}
		if _, ok := seen[trimmed]; ok {
			continue
		}
		seen[trimmed] = struct{}{}
		out = append(out, trimmed)
	}
	sort.Strings(out)
	return out
}

// escapeLike neutralizes LIKE wildcards in user input.
func escapeLike(value string) string {
	out := make([]byte, 0, len(value))
	for i := 0; i < len(value); i++ {
		switch value[i] {
		case '\\', '%', '_':
			out = append(out, '\\')
		}
		out = append(out, value[i])
	}
	return string(out)
}

func modelTime(value time.Time) model.Time { return model.Time(value.UTC()) }
