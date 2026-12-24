package accountevents

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"src.solsynth.dev/sosys/stargate/model"
)

// Check-in constants mirror AccountEventService.
const (
	fortuneReportVersion = 2

	checkInWeeklyStreakDays      = 7
	checkInWeeklyStreakGold      = 1
	checkInMonthlyStreakDays     = 30
	checkInMonthlyStreakGold     = 5
	checkInStreakMaxLookbackDays = 366 * 5

	sourcePointCurrency = "points"
	goldenPointCurrency = "golds"

	captchaProbabilityPercent = 20
	captchaCacheTTL           = 24 * time.Hour

	checkInRewardPoints     = 10
	checkInRewardExperience = 100

	checkInFortuneTodayEvents  = 4
	checkInFortuneNotableLimit = 3
	checkInFortuneNotableTake  = 8
	checkInFortuneUpcomingDays = 4
)

var (
	// ErrCheckInNotAvailable mirrors PASSPORT_CHECK_IN_NOT_AVAILABLE.
	ErrCheckInNotAvailable = errors.New("check-in is not available for today")
	// ErrCheckInBackdatedNotAvailable mirrors
	// PASSPORT_CHECK_IN_BACKDATED_NOT_AVAILABLE.
	ErrCheckInBackdatedNotAvailable = errors.New("check-in is not available for this date")
)

type captchaDecision struct {
	required  bool
	expiresAt time.Time
}

// TodayCheckIn returns the account's newest check-in for the current UTC day.
func (s *Service) TodayCheckIn(ctx context.Context, accountID uuid.UUID) (*CheckInResult, error) {
	now := s.now()
	startOfDay := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	return s.deps.Store.GetCheckInBetween(ctx, accountID, startOfDay, startOfDay.Add(24*time.Hour))
}

// CheckInAvailable mirrors CheckInDailyIsAvailable: a check-in is available
// when the newest row's UTC date is before today.
func (s *Service) CheckInAvailable(ctx context.Context, accountID uuid.UUID) (bool, error) {
	latest, err := s.deps.Store.GetLatestCheckIn(ctx, accountID)
	if errors.Is(err, ErrNotFound) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	lastDate := latest.CreatedAt.Time().UTC()
	today := s.now()
	lastDay := time.Date(lastDate.Year(), lastDate.Month(), lastDate.Day(), 0, 0, 0, 0, time.UTC)
	currentDay := time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, time.UTC)
	return lastDay.Before(currentDay), nil
}

// BackdatedAvailable mirrors CheckInBackdatedIsAvailable: the day must be
// free and the month must hold fewer than four backdated check-ins.
func (s *Service) BackdatedAvailable(ctx context.Context, accountID uuid.UUID, backdated time.Time) (bool, error) {
	date := backdated.UTC()
	startOfDay := time.Date(date.Year(), date.Month(), date.Day(), 0, 0, 0, 0, time.UTC)
	endOfDay := startOfDay.Add(24 * time.Hour)
	if _, err := s.deps.Store.GetCheckInBetween(ctx, accountID, startOfDay, endOfDay); err == nil {
		return false, nil
	} else if !errors.Is(err, ErrNotFound) {
		return false, err
	}

	monthStart := time.Date(date.Year(), date.Month(), 1, 0, 0, 0, 0, time.UTC)
	count, err := s.deps.Store.CountBackdatedBetween(ctx, accountID, monthStart, monthStart.AddDate(0, 1, 0))
	if err != nil {
		return false, err
	}
	return count < 4, nil
}

// NeedsCaptcha mirrors CheckInDailyDoAskCaptcha: perk subscribers never need
// one, everybody else gets a random decision cached for 24 hours.
func (s *Service) NeedsCaptcha(ctx context.Context, accountID string) bool {
	if s.hasPerkSubscription(ctx, accountID) {
		return false
	}
	if cached, ok := s.captcha.Load(accountID); ok {
		decision := cached.(captchaDecision)
		if time.Now().Before(decision.expiresAt) {
			return decision.required
		}
	}
	required := randPercent() < captchaProbabilityPercent
	s.captcha.Store(accountID, captchaDecision{required: required, expiresAt: time.Now().Add(captchaCacheTTL)})
	return required
}

// DoCheckIn persists a check-in and pays out its rewards. It is serialized
// per account so two concurrent requests cannot insert the same day twice.
func (s *Service) DoCheckIn(ctx context.Context, account *model.Account, backdated *time.Time, version int) (*CheckInResult, error) {
	accountID, err := uuid.Parse(account.Id)
	if err != nil {
		return nil, err
	}
	lock := s.accountLock(accountID)
	lock.Lock()
	defer lock.Unlock()

	now := s.now()
	isBirthday := s.isBirthday(ctx, accountID, now)

	// Re-check under the lock: two requests may both have passed the handler's
	// availability test before either acquired it.
	if backdated == nil {
		if existing, err := s.TodayCheckIn(ctx, accountID); err == nil {
			s.PrepareCheckInResult(account, existing, version)
			return existing, nil
		}
	} else {
		available, err := s.BackdatedAvailable(ctx, accountID, *backdated)
		if err != nil {
			return nil, err
		}
		if !available {
			return nil, ErrCheckInBackdatedNotAvailable
		}
	}
	tips := buildFortuneTips(account, isBirthday)

	level := rollCheckInLevel()
	if isBirthday {
		level = CheckInSpecial
	}

	createdAt := now
	if backdated != nil {
		createdAt = backdated.UTC()
	}
	experience := checkInRewardExperience
	result := &CheckInResult{
		Level:            level,
		Tips:             tips,
		AccountId:        account.Id,
		RewardExperience: &experience,
		CreatedAt:        modelTimePtrValue(createdAt),
		BackdatedFrom:    nil,
	}
	reason := fmt.Sprintf("Check-in reward on %s", now.Format("2006/01/02"))

	if backdated == nil {
		points := float64(checkInRewardPoints)
		result.RewardPoints = &points
	} else {
		instant := s.now()
		result.BackdatedFrom = modelTimePtrValue(instant)
	}

	if result.RewardPoints != nil {
		if !s.credit(ctx, account.Id, sourcePointCurrency, reason, checkInRewardPoints) {
			result.RewardPoints = nil
		}
	}

	if err := s.deps.Store.InsertCheckIn(ctx, result); err != nil {
		return nil, err
	}

	// Backdated rows skip the streak tier: they are not paid for and must not
	// re-trigger an already-paid day.
	if backdated == nil {
		s.grantStreakGold(ctx, account.Id, accountID, result.CreatedAt.Time().UTC())
	}

	if result.RewardExperience != nil {
		if s.deps.Rewards == nil {
			s.log().Warn("experience reward skipped: no recorder configured", "account", account.Id)
		} else if err := s.deps.Rewards.AddExperience(
			ctx, accountID, "check-in", reason, int64(*result.RewardExperience), s.perkMultiplier(ctx, account.Id),
		); err != nil {
			s.log().Warn("grant check-in experience", "account", account.Id, "error", err)
		}
	}

	s.populateAndPersistFortune(ctx, account, accountID, result, isBirthday, backdated != nil, version)
	s.PrepareCheckInResult(account, result, version)
	return result, nil
}

// populateAndPersistFortune builds real-life context, asks Persona (when
// configured, not a backdated fill-in, and the caller requested the AI report
// version) for a personalized fortune report and tips, fills any missing
// fields from the locale-aware fallback, and persists the finished report on
// the check-in row.
func (s *Service) populateAndPersistFortune(
	ctx context.Context,
	account *model.Account,
	accountID uuid.UUID,
	result *CheckInResult,
	isBirthday bool,
	isBackdated bool,
	version int,
) {
	targetInstant := s.now()
	if result.CreatedAt != nil {
		targetInstant = result.CreatedAt.Time().UTC()
	}
	fortuneCtx := s.buildFortuneContext(ctx, account, accountID, targetInstant, isBirthday, result.Level, result.Tips)
	fallback := fallbackFortuneReportForContext(fortuneCtx)

	var report *FortuneReport
	if s.deps.Fortune != nil && !isBackdated && version >= fortuneReportVersion {
		generated, err := s.deps.Fortune.GenerateFortune(ctx, fortuneCtx)
		if err != nil {
			s.log().Warn("generate LLM check-in fortune; using fallback",
				"account", account.Id, "error", err)
		} else if generated != nil {
			report = generated.Report
			if len(generated.Tips) > 0 {
				result.Tips = generated.Tips
			}
		}
	}
	result.FortuneReport = completeFortuneReportWithFallback(report, fallback)

	if s.deps.Store != nil {
		if err := s.deps.Store.UpdateCheckIn(ctx, result); err != nil {
			s.log().Warn("persist check-in fortune report", "account", account.Id, "error", err)
		}
	}
}

// buildFortuneContext gathers lightweight real-life signals already owned by
// Stargate (local timezone clock, check-in streak, today's and upcoming
// calendar events, today's notable days, latest status, short bio). Every
// lookup is best-effort so missing data never blocks check-in.
func (s *Service) buildFortuneContext(
	ctx context.Context,
	account *model.Account,
	accountID uuid.UUID,
	instant time.Time,
	isBirthday bool,
	level CheckInLevel,
	tips []FortuneTip,
) FortuneContext {
	location := time.UTC
	var bio string
	if s.deps.Accounts != nil {
		if profile, err := s.deps.Accounts.GetOrCreateAccountProfile(ctx, accountID); err == nil && profile != nil {
			if profile.TimeZone != nil {
				if loaded, err := time.LoadLocation(*profile.TimeZone); err == nil {
					location = loaded
				}
			}
			if profile.Bio != nil {
				bio = truncateRunes(strings.TrimSpace(*profile.Bio), 120)
			}
		}
	}
	localNow := instant.In(location)

	fortuneCtx := FortuneContext{
		AccountID:  account.Id,
		Nick:       accountDisplayName(account),
		Language:   account.Language,
		Region:     account.Region,
		Level:      level,
		IsBirthday: isBirthday,
		LocalNow:   localNow,
		ProfileBio: bio,
		SeedTips:   tips,
	}

	if s.deps.Store != nil {
		if streak, err := s.resolveStreak(ctx, accountID, instant.UTC()); err == nil {
			fortuneCtx.Streak = streak
		}
		dayStart := time.Date(localNow.Year(), localNow.Month(), localNow.Day(), 0, 0, 0, 0, location).UTC()
		dayEnd := dayStart.Add(24 * time.Hour)
		upcomingEnd := dayStart.Add(checkInFortuneUpcomingDays * 24 * time.Hour)
		if events, err := s.deps.Store.ListAccountEvents(ctx, accountID, &accountID, CalendarEventFilter{
			StartTime: &dayStart,
			EndTime:   &upcomingEnd,
		}); err == nil {
			// The SQL filter passes recurring rows regardless of their stored
			// dates, so occurrences must be materialised for the real window;
			// otherwise a weekly event created months ago reports its original
			// (long past) start as today's schedule.
			events = ExpandCalendarEventsForRange(events, &dayStart, &upcomingEnd)
			var upcoming *upcomingEventCandidate
			for _, ev := range events {
				title := truncateRunes(strings.TrimSpace(ev.Title), 60)
				if title == "" {
					continue
				}
				// Finished events only confuse the model; for a backdated
				// check-in "finished" means before the check-in instant.
				if ev.EndTime.Time().Before(instant) {
					continue
				}
				start := ev.StartTime.Time()
				if start.Before(dayEnd) {
					if len(fortuneCtx.TodayEvents) < checkInFortuneTodayEvents {
						fortuneCtx.TodayEvents = append(fortuneCtx.TodayEvents, title)
					}
				} else if upcoming == nil || start.Before(upcoming.start) {
					// One upcoming event is enough context: keep the nearest.
					upcoming = &upcomingEventCandidate{title: title, start: start}
				}
			}
			if upcoming != nil {
				fortuneCtx.UpcomingEvents = append(fortuneCtx.UpcomingEvents,
					formatUpcomingEvent(upcoming.title, upcoming.start, dayStart, location, isChineseLanguage(account.Language)))
			}
		}
	}

	if s.deps.Notable != nil {
		region := strings.TrimSpace(account.Region)
		if region == "" {
			region = "cn"
		}
		chinese := isChineseLanguage(account.Language)
		localDayStart := time.Date(localNow.Year(), localNow.Month(), localNow.Day(), 0, 0, 0, 0, location)
		dayStart := localDayStart.UTC()
		dayEnd := localDayStart.AddDate(0, 0, 1).UTC()
		upcomingEnd := localDayStart.AddDate(0, 0, checkInFortuneUpcomingDays).UTC()
		if notable, _, err := s.deps.Notable.SearchNotableDays(ctx, region, &dayStart, &dayEnd, "", nil, 0, checkInFortuneNotableTake, location); err == nil {
			// The built-in global festival presets share the day with
			// region-seeded rows and used to be crowded out of the capped
			// list; presets take the first slots so they always surface.
			var presets, regional []string
			for _, item := range notable {
				name := notableDayName(item, chinese)
				if name == "" {
					continue
				}
				if isGlobalPresetDay(item) {
					presets = append(presets, name)
				} else {
					regional = append(regional, name)
				}
			}
			fortuneCtx.NotableDays = append(fortuneCtx.NotableDays, presets...)
			for _, name := range regional {
				if len(fortuneCtx.NotableDays) >= checkInFortuneNotableLimit {
					break
				}
				fortuneCtx.NotableDays = append(fortuneCtx.NotableDays, name)
			}
		}

		// With no user-configured upcoming event, the next notable day in the
		// lookahead window (regional day or global preset) fills the single
		// upcoming slot.
		if len(fortuneCtx.UpcomingEvents) == 0 {
			if notable, _, err := s.deps.Notable.SearchNotableDays(ctx, region, &dayEnd, &upcomingEnd, "", nil, 0, 1, location); err == nil && len(notable) > 0 {
				next := notable[0]
				if name := notableDayName(next, chinese); name != "" && !slices.Contains(fortuneCtx.NotableDays, name) {
					fortuneCtx.UpcomingEvents = append(fortuneCtx.UpcomingEvents,
						formatUpcomingEvent(name, next.Date.Time(), localDayStart, location, chinese))
				}
			}
		}
	}

	if s.deps.Accounts != nil {
		from := instant.Add(-48 * time.Hour)
		if statuses, err := s.deps.Accounts.ListStatusesBetween(ctx, accountID, from, instant.Add(time.Minute)); err == nil && len(statuses) > 0 {
			for i := len(statuses) - 1; i >= 0; i-- {
				if statuses[i].Label != nil {
					label := strings.TrimSpace(*statuses[i].Label)
					if label != "" && !strings.EqualFold(label, "online") && !strings.EqualFold(label, "offline") {
						fortuneCtx.RecentStatus = truncateRunes(label, 120)
						break
					}
				}
			}
		}
	}

	return fortuneCtx
}

func truncateRunes(value string, maxRunes int) string {
	runes := []rune(value)
	if len(runes) <= maxRunes {
		return value
	}
	return string(runes[:maxRunes])
}

// upcomingEventCandidate is the single nearest future event kept for the
// fortune context.
type upcomingEventCandidate struct {
	title string
	start time.Time
}

// globalPresetKeys are the LocalizableKeys of the built-in global holidays
// GetGlobalHolidays merges into every notable-day listing.
var globalPresetKeys = map[string]struct{}{
	"NewYear":     {},
	"Christmas":   {},
	"Anniversary": {},
}

// isGlobalPresetDay reports whether the notable day is one of the built-in
// global festival presets rather than a region-seeded row.
func isGlobalPresetDay(day NotableDay) bool {
	if day.LocalizableKey == nil {
		return false
	}
	_, ok := globalPresetKeys[*day.LocalizableKey]
	return ok
}

// notableDayName picks a display name: the local name wins for Chinese
// readers, otherwise the global name with the local name as fallback.
func notableDayName(day NotableDay, chinese bool) string {
	if chinese && day.LocalName != nil && strings.TrimSpace(*day.LocalName) != "" {
		return strings.TrimSpace(*day.LocalName)
	}
	if day.GlobalName != nil && strings.TrimSpace(*day.GlobalName) != "" {
		return strings.TrimSpace(*day.GlobalName)
	}
	if day.LocalName != nil {
		return strings.TrimSpace(*day.LocalName)
	}
	return ""
}

// formatUpcomingEvent renders the countdown on the local calendar: an event
// tomorrow reads as "in 1d" / "（1天后）".
func formatUpcomingEvent(title string, start, dayStart time.Time, location *time.Location, chinese bool) string {
	if location == nil {
		location = time.UTC
	}
	localDate := func(value time.Time) time.Time {
		local := value.In(location)
		return time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, time.UTC)
	}
	days := int(localDate(start).Sub(localDate(dayStart)).Hours() / 24)
	if days < 1 {
		days = 1
	}
	if chinese {
		return fmt.Sprintf("%s（%d天后）", title, days)
	}
	return fmt.Sprintf("%s (in %dd)", title, days)
}

// PrepareCheckInResult fills the response fortune report. Version 1 skips AI
// generation in DoCheckIn and keeps the randomized fallback report; version 2
// may carry the AI-personalized report, completed from the fallback when any
// field is missing.
func (s *Service) PrepareCheckInResult(account *model.Account, result *CheckInResult, _ int) {
	result.FortuneReport = completeFortuneReport(account, result)
}

// isBirthday compares the profile birthday's month/day in the account's
// timezone with the current local date.
func (s *Service) isBirthday(ctx context.Context, accountID uuid.UUID, now time.Time) bool {
	profile, err := s.deps.Accounts.GetOrCreateAccountProfile(ctx, accountID)
	if err != nil {
		s.log().Warn("load profile for check-in", "account", accountID, "error", err)
		return false
	}
	if profile.Birthday == nil {
		return false
	}
	location := time.UTC
	if profile.TimeZone != nil {
		if loaded, err := time.LoadLocation(*profile.TimeZone); err == nil {
			location = loaded
		} else {
			s.log().Warn("invalid profile time zone", "account", accountID, "zone", *profile.TimeZone, "error", err)
		}
	}
	// The birthday is stored as a UTC instant; converting it back to the
	// account's zone restores the calendar date the user entered. Comparing
	// the UTC date against local "today" fires a day early east of UTC.
	birthday := profile.Birthday.Time().In(location)
	localNow := now.In(location)
	return birthday.Month() == localNow.Month() && birthday.Day() == localNow.Day()
}

// perkMultiplier mirrors ExperienceService.AddRecord's subscription bonus.
func (s *Service) perkMultiplier(ctx context.Context, accountID string) float64 {
	if s.deps.Perks == nil || !s.deps.Perks.Available() {
		return 1
	}
	level, err := s.deps.Perks.Level(ctx, accountID)
	if err != nil {
		return 1
	}
	switch level {
	case 1:
		return 1.5
	case 2:
		return 2
	case 3:
		return 2.5
	}
	return 1
}

func (s *Service) credit(ctx context.Context, accountID, currency, remarks string, amount int64) bool {
	if s.deps.Creditor == nil {
		// A nil creditor means the payments port resolved to a provider that
		// cannot mint currency (for example the remote wallet adapter, which
		// only opens orders). Paying nothing silently made rewards vanish
		// without a trace, so this is logged.
		s.log().Warn("check-in reward skipped: no creditor configured on the payments port",
			"account", accountID, "currency", currency)
		return false
	}
	if err := s.deps.Creditor.Credit(ctx, accountID, currency, remarks, amount); err != nil {
		s.log().Warn("grant check-in currency", "account", accountID, "currency", currency, "error", err)
		return false
	}
	return true
}

// grantStreakGold pays the weekly/monthly streak tier. Failures are logged,
// never surfaced: the check-in itself already succeeded.
func (s *Service) grantStreakGold(ctx context.Context, accountID string, uuidAccountID uuid.UUID, checkInDate time.Time) {
	streak, err := s.resolveStreak(ctx, uuidAccountID, checkInDate)
	if err != nil {
		s.log().Warn("resolve check-in streak", "account", accountID, "error", err)
		return
	}
	reward := int64(0)
	if streak > 0 && streak%checkInWeeklyStreakDays == 0 {
		reward += checkInWeeklyStreakGold
	}
	if streak > 0 && streak%checkInMonthlyStreakDays == 0 {
		reward += checkInMonthlyStreakGold
	}
	if reward <= 0 {
		return
	}
	remarks := fmt.Sprintf("Check-in streak reward (%d days) on %s", streak, checkInDate.Format("2006/01/02"))
	if !s.credit(ctx, accountID, goldenPointCurrency, remarks, reward) {
		s.log().Warn("check-in streak gold reward failed", "account", accountID, "streak", streak)
	}
}

func (s *Service) resolveStreak(ctx context.Context, accountID uuid.UUID, checkInDate time.Time) (int, error) {
	date := time.Date(checkInDate.Year(), checkInDate.Month(), checkInDate.Day(), 0, 0, 0, 0, time.UTC)
	windowStart := date.AddDate(0, 0, -(checkInStreakMaxLookbackDays - 1))
	windowEnd := date.AddDate(0, 0, 1)
	dates, err := s.deps.Store.ListCheckInDatesBetween(ctx, accountID, windowStart, windowEnd)
	if err != nil {
		return 0, err
	}
	streak := 0
	for current := date; !current.Before(windowStart); current = current.AddDate(0, 0, -1) {
		if _, ok := dates[current.Format("2006-01-02")]; !ok {
			break
		}
		streak++
	}
	return streak, nil
}

func modelTimePtrValue(value time.Time) *model.Time {
	converted := modelTime(value)
	return &converted
}
