package accountevents

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestFormatChineseYear(t *testing.T) {
	cases := []struct {
		year int
		want string
	}{
		{2026, "二零二六"},
		{2027, "二零二七"},
		{2030, "二零三零"},
	}
	for _, tc := range cases {
		if got := formatChineseYear(tc.year); got != tc.want {
			t.Errorf("formatChineseYear(%d) = %q, want %q", tc.year, got, tc.want)
		}
	}
}

func TestGetGlobalHolidaysLocalizedAndDynamic(t *testing.T) {
	days := GetGlobalHolidays(2027, "cn")
	byKey := make(map[string]NotableDay, len(days))
	for _, day := range days {
		if day.LocalizableKey != nil {
			byKey[*day.LocalizableKey] = day
		}
	}

	newYear, ok := byKey["NewYear"]
	if !ok {
		t.Fatal("missing NewYear in GetGlobalHolidays")
	}
	if optionalString(newYear.LocalName) != "2027年元旦" {
		t.Errorf("NewYear LocalName = %q, want %q", optionalString(newYear.LocalName), "2027年元旦")
	}
	if optionalString(newYear.GlobalName) != "2027 New Year's Day" {
		t.Errorf("NewYear GlobalName = %q, want %q", optionalString(newYear.GlobalName), "2027 New Year's Day")
	}

	christmas, ok := byKey["Christmas"]
	if !ok {
		t.Fatal("missing Christmas in GetGlobalHolidays")
	}
	if optionalString(christmas.LocalName) != "圣诞节" {
		t.Errorf("Christmas LocalName = %q, want %q", optionalString(christmas.LocalName), "圣诞节")
	}
	if optionalString(christmas.GlobalName) != "Christmas" {
		t.Errorf("Christmas GlobalName = %q, want %q", optionalString(christmas.GlobalName), "Christmas")
	}
}

func TestGeneratePeriodDaysDynamicFestivalNames(t *testing.T) {
	lunarMeta, _ := json.Marshal(map[string]any{"calendar": "lunar", "priority": 1})
	solarMeta, _ := json.Marshal(map[string]any{"priority": 1})
	tags, _ := json.Marshal([]NotableDayTag{NotableHoliday, NotableFestival})

	springPattern := "01-01"
	springKey := "SpringFestival"
	springLocal := "春节"
	springEntity := &NotableDayEntity{
		Name:              "Spring Festival",
		LocalName:         &springLocal,
		LocalizableKey:    &springKey,
		StartDate:         time.Date(2024, 2, 10, 0, 0, 0, 0, time.UTC),
		EndDate:           time.Date(2024, 2, 12, 0, 0, 0, 0, time.UTC),
		Region:            "CN",
		Tags:              tags,
		Meta:              lunarMeta,
		IsRecurring:       true,
		RecurrencePattern: &springPattern,
		IsPeriod:          true,
	}

	springDays := generatePeriodDays(springEntity, 2027)
	if len(springDays) != 1 {
		t.Fatalf("expected one generated SpringFestival day for 2027, got %d", len(springDays))
	}
	if springDays[0].DurationDays != 2 {
		t.Errorf("SpringFestival 2027 DurationDays = %d, want 2", springDays[0].DurationDays)
	}
	if got := springDays[0].Date.Time(); !got.Equal(time.Date(2027, 2, 6, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("SpringFestival 2027 Date = %s, want 2027-02-06", got)
	}
	for _, day := range springDays {
		if optionalString(day.LocalName) != "二零二七农历新年" {
			t.Errorf("SpringFestival 2027 LocalName = %q, want %q", optionalString(day.LocalName), "二零二七农历新年")
		}
		if optionalString(day.GlobalName) != "2027 Lunar New Year" {
			t.Errorf("SpringFestival 2027 GlobalName = %q, want %q", optionalString(day.GlobalName), "2027 Lunar New Year")
		}
	}

	newYearPattern := "01-01"
	newYearKey := "NewYear"
	newYearLocal := "元旦"
	newYearEntity := &NotableDayEntity{
		Name:              "New Year's Day",
		LocalName:         &newYearLocal,
		LocalizableKey:    &newYearKey,
		StartDate:         time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC),
		EndDate:           time.Date(2024, 1, 2, 0, 0, 0, 0, time.UTC),
		Region:            "CN",
		Tags:              tags,
		Meta:              solarMeta,
		IsRecurring:       true,
		RecurrencePattern: &newYearPattern,
		IsPeriod:          true,
	}

	newYearDays := generatePeriodDays(newYearEntity, 2027)
	if len(newYearDays) != 1 {
		t.Fatalf("expected one generated NewYear day for 2027, got %d", len(newYearDays))
	}
	if newYearDays[0].DurationDays != 1 {
		t.Errorf("NewYear 2027 DurationDays = %d, want 1", newYearDays[0].DurationDays)
	}
	if optionalString(newYearDays[0].LocalName) != "2027年元旦" {
		t.Errorf("NewYear 2027 LocalName = %q, want %q", optionalString(newYearDays[0].LocalName), "2027年元旦")
	}
	if optionalString(newYearDays[0].GlobalName) != "2027 New Year's Day" {
		t.Errorf("NewYear 2027 GlobalName = %q, want %q", optionalString(newYearDays[0].GlobalName), "2027 New Year's Day")
	}
}

// TestSearchNotableDaysFindsOngoingYearCrossingFestival pins the search to
// occurrences that began in the previous year and are still running inside
// the requested window (e.g. the New Year holiday over Dec 31 → Jan 2).
func TestSearchNotableDaysFindsOngoingYearCrossingFestival(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:"+uuid.NewString()+"?mode=memory"), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&NotableDayEntity{}); err != nil {
		t.Fatalf("migrate notable days: %v", err)
	}

	pattern := "12-31"
	key := "NewYearWeek"
	entity := &NotableDayEntity{
		Name:              "New Year Week",
		LocalizableKey:    &key,
		StartDate:         time.Date(2024, 12, 31, 0, 0, 0, 0, time.UTC),
		EndDate:           time.Date(2025, 1, 3, 0, 0, 0, 0, time.UTC),
		Region:            "CN",
		Tags:              []byte(`[]`),
		IsRecurring:       true,
		RecurrencePattern: &pattern,
		IsPeriod:          true,
	}
	if err := db.Create(entity).Error; err != nil {
		t.Fatalf("seed notable day: %v", err)
	}

	start := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	end := time.Date(2027, 1, 2, 0, 0, 0, 0, time.UTC)
	days, total, err := NewNotableService(NewStore(db)).SearchNotableDays(context.Background(), "cn", &start, &end, "", nil, 0, 8)
	if err != nil {
		t.Fatalf("search notable days: %v", err)
	}
	found := false
	for _, day := range days {
		if optionalString(day.LocalizableKey) == key {
			found = true
		}
	}
	if !found || total == 0 {
		t.Fatalf("SearchNotableDays = %v (total %d), want the ongoing year-crossing occurrence", days, total)
	}
}

func TestGeneratedFestivalAnchoredToRequesterMidnight(t *testing.T) {
	shanghai, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		t.Fatal(err)
	}
	springPattern := "01-01"
	springKey := "SpringFestival"
	springLocal := "春节"
	meta, _ := json.Marshal(map[string]any{"calendar": "lunar", "priority": 1})
	tags, _ := json.Marshal([]NotableDayTag{NotableHoliday, NotableFestival})
	entity := &NotableDayEntity{
		Name:              "Spring Festival",
		LocalName:         &springLocal,
		LocalizableKey:    &springKey,
		StartDate:         time.Date(2024, 2, 10, 0, 0, 0, 0, time.UTC),
		EndDate:           time.Date(2024, 2, 12, 0, 0, 0, 0, time.UTC),
		Region:            "CN",
		Tags:              tags,
		Meta:              meta,
		IsRecurring:       true,
		RecurrencePattern: &springPattern,
		IsPeriod:          true,
	}

	days := generatePeriodDays(entity, 2027, shanghai)
	if len(days) != 1 {
		t.Fatalf("expected one generated day, got %d", len(days))
	}
	day := days[0]
	if got, want := day.Date.Time(), time.Date(2027, 2, 5, 16, 0, 0, 0, time.UTC); !got.Equal(want) {
		t.Errorf("SpringFestival Date = %s, want local midnight (2027-02-05T16:00:00Z)", got)
	}
	if got, want := notableDayEnd(day), time.Date(2027, 2, 7, 16, 0, 0, 0, time.UTC); !got.Equal(want) {
		t.Errorf("SpringFestival End = %s, want local midnight after 2 days", got)
	}
	if got, want := optionalString(day.OccurrenceKey), "cn|2027-02-06|springfestival"; got != want {
		t.Errorf("OccurrenceKey = %q, want %q", got, want)
	}

	for _, holiday := range GetGlobalHolidays(2027, "cn", shanghai) {
		if optionalString(holiday.LocalizableKey) != "Christmas" {
			continue
		}
		if got, want := holiday.Date.Time(), time.Date(2027, 12, 24, 16, 0, 0, 0, time.UTC); !got.Equal(want) {
			t.Errorf("Christmas Date = %s, want local midnight (2027-12-24T16:00:00Z)", got)
		}
		if got, want := optionalString(holiday.OccurrenceKey), "cn|2027-12-25|christmas"; got != want {
			t.Errorf("Christmas OccurrenceKey = %q, want %q", got, want)
		}
	}
}

func TestCountdownFromNotableDayRespectsLocale(t *testing.T) {
	local := "二零二七农历新年"
	global := "2027 Lunar New Year"
	day := NotableDay{
		Date:       modelTime(time.Date(2027, 2, 6, 0, 0, 0, 0, time.UTC)),
		LocalName:  &local,
		GlobalName: &global,
	}
	now := time.Date(2027, 2, 1, 0, 0, 0, 0, time.UTC)

	zhItem := countdownFromNotableDay(day, now, true)
	if zhItem.Title != local {
		t.Errorf("countdownFromNotableDay(chinese) Title = %q, want %q", zhItem.Title, local)
	}
	enItem := countdownFromNotableDay(day, now, false)
	if enItem.Title != global {
		t.Errorf("countdownFromNotableDay(english) Title = %q, want %q", enItem.Title, global)
	}

	multiDay := day
	multiDay.Date = modelTime(time.Date(2027, 2, 5, 0, 0, 0, 0, time.UTC))
	multiDay.DurationDays = 3
	item := countdownFromNotableDay(multiDay, now.AddDate(0, 0, 5), false)
	if !item.IsOngoing {
		t.Error("countdownFromNotableDay(multi-day) should be ongoing")
	}
	if got, want := item.EndTime.Time(), time.Date(2027, 2, 8, 0, 0, 0, 0, time.UTC); !got.Equal(want) {
		t.Errorf("countdownFromNotableDay(multi-day) EndTime = %s, want %s", got, want)
	}
}
