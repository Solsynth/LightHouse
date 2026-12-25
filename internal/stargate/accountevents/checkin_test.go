package accountevents

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/datatypes"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"src.solsynth.dev/sosys/stargate/model"
)

type profileStub struct{ profile *model.Profile }

type countingFortuneGenerator struct {
	calls  int
	report *FortuneReport
}

func (g *countingFortuneGenerator) GenerateFortune(context.Context, FortuneContext) (*GeneratedFortune, error) {
	g.calls++
	return &GeneratedFortune{Report: g.report}, nil
}

// TestFortuneContextBringsOngoingFestivals pins the check-in prompt to the
// whole current occurrence of a multi-day festival, not just its first day.
func TestFortuneContextBringsOngoingFestivals(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:"+uuid.NewString()+"?mode=memory"), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&NotableDayEntity{}); err != nil {
		t.Fatalf("migrate notable days: %v", err)
	}
	store := NewStore(db)

	springPattern := "01-01"
	springKey := "SpringFestival"
	springLocal := "春节"
	tags, _ := json.Marshal([]NotableDayTag{NotableHoliday, NotableFestival})
	seed := &NotableDayEntity{
		Name:              "Spring Festival",
		LocalName:         &springLocal,
		LocalizableKey:    &springKey,
		StartDate:         time.Date(2024, 2, 10, 0, 0, 0, 0, time.UTC),
		EndDate:           time.Date(2024, 2, 17, 0, 0, 0, 0, time.UTC),
		Region:            "CN",
		Tags:              tags,
		Meta:              datatypes.JSON(`{"calendar":"lunar","priority":1}`),
		IsRecurring:       true,
		RecurrencePattern: &springPattern,
		IsPeriod:          true,
	}
	if err := db.Create(seed).Error; err != nil {
		t.Fatalf("seed notable day: %v", err)
	}

	// 2027-02-08 is day three of the festival week; 02:00 UTC is 10:00 in
	// Shanghai.
	zone := "Asia/Shanghai"
	instant := time.Date(2027, 2, 8, 2, 0, 0, 0, time.UTC)
	service := NewService(Deps{
		Accounts: profileStub{profile: &model.Profile{TimeZone: &zone}},
		Notable:  NewNotableService(store),
		Now:      func() time.Time { return instant },
	})
	account := &model.Account{Id: uuid.NewString(), Nick: "Tester", Language: "zh-CN", Region: "cn"}

	fortuneCtx := service.buildFortuneContext(context.Background(), account,
		uuid.MustParse(account.Id), instant, false, CheckInNormal, nil)
	const festivalName = "二零二七农历新年"
	if !slices.Contains(fortuneCtx.NotableDays, festivalName) {
		t.Fatalf("NotableDays = %v, want the ongoing %s festival", fortuneCtx.NotableDays, festivalName)
	}
	if prompt := buildChineseFortunePrompt(fortuneCtx); !strings.Contains(prompt, "今日节气/节日："+festivalName) {
		t.Fatalf("fortune prompt = %q, want the festival line", prompt)
	}
}

func TestCheckInFortuneOnlyGeneratesAIForReportVersion(t *testing.T) {
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	account := &model.Account{Id: uuid.NewString(), Nick: "Tester", Language: "en-US"}
	accountID := uuid.MustParse(account.Id)

	gen := &countingFortuneGenerator{report: &FortuneReport{Poem: "ai poem", Summary: "ai summary"}}
	service := NewService(Deps{
		Fortune: gen,
		Now:     func() time.Time { return now },
	})

	legacy := &CheckInResult{Level: CheckInNormal}
	service.populateAndPersistFortune(context.Background(), account, accountID, legacy, false, false, 1)
	if gen.calls != 0 {
		t.Fatalf("version 1 generated AI %d times, want 0", gen.calls)
	}
	service.PrepareCheckInResult(account, legacy, 1)
	if legacy.FortuneReport == nil || legacy.FortuneReport.Poem == "ai poem" {
		t.Fatalf("version 1 report = %+v, want randomized fallback", legacy.FortuneReport)
	}

	current := &CheckInResult{Level: CheckInNormal}
	service.populateAndPersistFortune(context.Background(), account, accountID, current, false, false, 2)
	if gen.calls != 1 {
		t.Fatalf("version 2 generated AI %d times, want 1", gen.calls)
	}
	if current.FortuneReport == nil || current.FortuneReport.Poem != "ai poem" {
		t.Fatalf("version 2 report = %+v, want generated report", current.FortuneReport)
	}
}

func (s profileStub) GetAccountByID(ctx context.Context, id uuid.UUID) (*model.Account, error) {
	return nil, nil
}
func (s profileStub) GetAccountByName(ctx context.Context, name string) (*model.Account, error) {
	return nil, nil
}
func (s profileStub) GetOrCreateAccountProfile(ctx context.Context, id uuid.UUID) (*model.Profile, error) {
	return s.profile, nil
}
func (s profileStub) GetAccountsByIDs(ctx context.Context, ids []uuid.UUID) ([]model.Account, error) {
	return nil, nil
}
func (s profileStub) ListRelatedAccountIDs(ctx context.Context, id uuid.UUID, status model.RelationshipStatus, related bool) ([]string, error) {
	return nil, nil
}
func (s profileStub) ListStatusesBetween(ctx context.Context, id uuid.UUID, from, to time.Time) ([]model.AccountStatus, error) {
	return nil, nil
}
func (s profileStub) ListStatusesForTimeline(ctx context.Context, id uuid.UUID) ([]model.AccountStatus, error) {
	return nil, nil
}
func (s profileStub) ListActivitiesForTimeline(ctx context.Context, id uuid.UUID) ([]model.PresenceActivity, error) {
	return nil, nil
}

// TestIsBirthdayRespectsPreferredTimeZone pins the birthday detection to the
// calendar date in the account's preferred zone: a May 5 birthday stored as
// the UTC instant of local midnight must fire on May 5 local, not May 4 UTC.
func TestIsBirthdayRespectsPreferredTimeZone(t *testing.T) {
	birthday := model.NewTime(time.Date(2000, 5, 5, 4, 0, 0, 0, time.UTC)) // May 5 00:00 EDT
	zone := "America/New_York"
	service := NewService(Deps{
		Accounts: profileStub{profile: &model.Profile{Birthday: birthday, TimeZone: &zone}},
		Now:      func() time.Time { return time.Unix(0, 0).UTC() },
	})

	cases := []struct {
		now   time.Time
		local string
		want  bool
	}{
		// May 5 08:00 EDT: birthday day in the profile zone.
		{time.Date(2000, 5, 5, 12, 0, 0, 0, time.UTC), "May 5 08:00 EDT", true},
		// May 5 22:00 EDT: still the local 5th.
		{time.Date(2000, 5, 6, 2, 0, 0, 0, time.UTC), "May 5 22:00 EDT", true},
		// May 4 23:00 EDT: the local 4th, not the birthday.
		{time.Date(2000, 5, 5, 3, 0, 0, 0, time.UTC), "May 4 23:00 EDT", false},
		// May 6 00:00 EDT: the local 6th.
		{time.Date(2000, 5, 6, 4, 0, 0, 0, time.UTC), "May 6 00:00 EDT", false},
	}
	for _, tc := range cases {
		if got := service.isBirthday(context.Background(), uuid.New(), tc.now); got != tc.want {
			t.Errorf("isBirthday at %s = %v, want %v", tc.local, got, tc.want)
		}
	}
}

// TestIsBirthdayFiresAfterLocalMidnight checks the eastern-hemisphere side:
// the detection must fire once the preferred zone crosses into the birthday
// date, not before. A May 5 birthday entered in CST is stored as May 4 16:00Z.
func TestIsBirthdayFiresAfterLocalMidnight(t *testing.T) {
	birthday := model.NewTime(time.Date(2000, 5, 4, 16, 0, 0, 0, time.UTC)) // May 5 00:00 CST
	zone := "Asia/Shanghai"
	service := NewService(Deps{
		Accounts: profileStub{profile: &model.Profile{Birthday: birthday, TimeZone: &zone}},
	})

	if !service.isBirthday(context.Background(), uuid.New(), time.Date(2000, 5, 4, 18, 0, 0, 0, time.UTC)) {
		t.Error("isBirthday at May 5 02:00 CST should be true")
	}
	if service.isBirthday(context.Background(), uuid.New(), time.Date(2000, 5, 4, 14, 0, 0, 0, time.UTC)) {
		t.Error("isBirthday at May 4 22:00 CST should be false")
	}
}

// TestIsGlobalPresetDay pins the preset detection to the LocalizableKeys the
// built-in global holidays carry, so the fortune context can reserve slots
// for them ahead of region-seeded rows.
func TestIsGlobalPresetDay(t *testing.T) {
	for year := 2025; year <= 2027; year++ {
		for _, day := range GetGlobalHolidays(year, "cn") {
			if !isGlobalPresetDay(day) {
				t.Errorf("global holiday %d %v not detected as preset", year, day.LocalizableKey)
			}
		}
	}
	if isGlobalPresetDay(NotableDay{}) {
		t.Error("empty notable day should not be a preset")
	}
	key := "SpringFestival"
	if isGlobalPresetDay(NotableDay{LocalizableKey: &key}) {
		t.Error("region-seeded day should not be a preset")
	}
}

// TestFormatUpcomingEvent pins the countdown to whole calendar days in the
// account's zone: tomorrow reads as one day, not a partial-day ceil or the
// old off-by-one "2d".
func TestFormatUpcomingEvent(t *testing.T) {
	shanghai, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		t.Fatal(err)
	}
	dayStart := time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC) // local Dec 11 encoded as UTC

	cases := []struct {
		title   string
		start   time.Time
		chinese bool
		want    string
	}{
		{"Standup", time.Date(2026, 12, 12, 6, 0, 0, 0, time.UTC), false, "Standup (in 1d)"},
		{"Review", time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC), false, "Review (in 3d)"},
		{"站会", time.Date(2026, 12, 12, 6, 0, 0, 0, time.UTC), true, "站会（1天后）"},
		// A UTC-midnight notable day resolves to the same local date.
		{"圣诞节", time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC), true, "圣诞节（4天后）"},
	}
	for _, tc := range cases {
		if got := formatUpcomingEvent(tc.title, tc.start, dayStart, shanghai, tc.chinese); got != tc.want {
			t.Errorf("formatUpcomingEvent(%q) = %q, want %q", tc.title, got, tc.want)
		}
	}
}

// TestNotableDayName pins the display-name preference: Chinese readers see
// the local name, everyone else the global name with local fallback.
func TestNotableDayName(t *testing.T) {
	local := "春节"
	global := "Spring Festival"
	day := NotableDay{LocalName: &local, GlobalName: &global}
	if got := notableDayName(day, true); got != local {
		t.Errorf("notableDayName(chinese) = %q, want %q", got, local)
	}
	if got := notableDayName(day, false); got != global {
		t.Errorf("notableDayName(english) = %q, want %q", got, global)
	}
	if got := notableDayName(NotableDay{LocalName: &local}, false); got != local {
		t.Errorf("notableDayName(local fallback) = %q, want %q", got, local)
	}
	if got := notableDayName(NotableDay{}, false); got != "" {
		t.Errorf("notableDayName(empty) = %q, want empty", got)
	}
}
