package purchases

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"src.solsynth.dev/sosys/stargate/model"
)

// TestRegistrationInviteLimit pins the level/perk scaling and the superuser
// bypass for registration-invite purchases.
func TestRegistrationInviteLimit(t *testing.T) {
	cases := []struct {
		name      string
		base      int
		level     int
		perkLevel int
		superuser bool
		wantLimit int
		wantFree  bool
	}{
		{name: "base", base: 1, wantLimit: 1},
		{name: "below level tier", base: 1, level: 9, wantLimit: 1},
		{name: "level 10", base: 1, level: 10, wantLimit: 2},
		{name: "level 30", base: 1, level: 30, wantLimit: 3},
		{name: "level 60", base: 1, level: 60, wantLimit: 4},
		{name: "level 120", base: 1, level: 120, wantLimit: 4},
		{name: "perk levels add", base: 1, level: 30, perkLevel: 2, wantLimit: 5},
		{name: "negative bonus clamped", base: 1, level: -10, perkLevel: -2, wantLimit: 1},
		{name: "negative base clamped", base: -1, level: 10, perkLevel: 1, wantLimit: 2},
		{name: "superuser unlimited", base: 1, level: 0, perkLevel: 0, superuser: true, wantFree: true},
		{name: "superuser ignores base", base: 0, superuser: true, wantFree: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, unlimited := registrationInviteLimit(tc.base, tc.level, tc.perkLevel, tc.superuser)
			if unlimited != tc.wantFree {
				t.Fatalf("unlimited = %v, want %v", unlimited, tc.wantFree)
			}
			if !unlimited && got != tc.wantLimit {
				t.Fatalf("limit = %d, want %d", got, tc.wantLimit)
			}
		})
	}
}

type profileAccountStub struct {
	account *model.Account
}

func (s profileAccountStub) GetAccountByID(context.Context, uuid.UUID) (*model.Account, error) {
	return s.account, nil
}

func (s profileAccountStub) RenameAccount(context.Context, uuid.UUID, string) (*model.Account, error) {
	return s.account, nil
}

func (s profileAccountStub) GetAccountWithProfile(context.Context, uuid.UUID) (*model.Account, error) {
	return s.account, nil
}

type perksStub struct {
	level int
	err   error
}

func (p perksStub) Available() bool { return true }

func (p perksStub) Subscription(context.Context, string) (*model.SnSubscriptionReferenceObject, error) {
	return nil, nil
}

func (p perksStub) Level(context.Context, string) (int, error) {
	return p.level, p.err
}

// TestPurchaseLimitIdentity pins the account level and perk-level lookups the
// purchase limit feeds from, including the hydrated fallback when the port
// fails.
func TestPurchaseLimitIdentity(t *testing.T) {
	account := &model.Account{
		Id:        uuid.NewString(),
		PerkLevel: 2,
		Profile:   &model.Profile{Level: 45},
	}
	svc := NewService(nil, DefaultSettings(), nil, profileAccountStub{account: account}, nil, nil, nil,
		perksStub{level: 3})

	loaded, err := svc.accountWithProfile(context.Background(), uuid.MustParse(account.Id))
	if err != nil {
		t.Fatalf("accountWithProfile: %v", err)
	}
	if loaded == nil || loaded.Profile == nil || loaded.Profile.Level != 45 {
		t.Fatalf("accountWithProfile = %+v, want profile level 45", loaded)
	}
	if got := svc.accountPerkLevel(context.Background(), account.Id, loaded); got != 3 {
		t.Fatalf("accountPerkLevel with port = %d, want 3", got)
	}

	svc = NewService(nil, DefaultSettings(), nil, profileAccountStub{account: account}, nil, nil, nil,
		perksStub{err: context.DeadlineExceeded})
	if got := svc.accountPerkLevel(context.Background(), account.Id, loaded); got != 2 {
		t.Fatalf("accountPerkLevel fallback = %d, want 2", got)
	}
}
