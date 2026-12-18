package accountevents

import (
	"encoding/json"
	"testing"
	"time"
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
	if len(springDays) == 0 {
		t.Fatal("expected generated SpringFestival days for 2027")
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
	if len(newYearDays) == 0 {
		t.Fatal("expected generated NewYear days for 2027")
	}
	if optionalString(newYearDays[0].LocalName) != "2027年元旦" {
		t.Errorf("NewYear 2027 LocalName = %q, want %q", optionalString(newYearDays[0].LocalName), "2027年元旦")
	}
	if optionalString(newYearDays[0].GlobalName) != "2027 New Year's Day" {
		t.Errorf("NewYear 2027 GlobalName = %q, want %q", optionalString(newYearDays[0].GlobalName), "2027 New Year's Day")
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
}
