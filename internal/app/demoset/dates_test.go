package demoset

import (
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
)

// parseDate - the value a set's YAML gives a date field.
func parseDate(t *testing.T, value string, now time.Time, zone *time.Location) (entity.DateValue, error) {
	t.Helper()
	var raw map[string]any
	if err := yaml.Unmarshal([]byte("d: "+value+"\n"), &raw); err != nil {
		t.Fatalf("%s: %v", value, err)
	}
	return dateValue(raw["d"], now, zone)
}

// TestDateValue - a date as a set writes it: absolute and relative to
// the install, with a time (the site's zone's, summer time too), with an
// end - a date or a time alone.
func TestDateValue(t *testing.T) {
	berlin, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	// 00:25 on the 30th in Berlin: the install's day is the site's.
	now := time.Date(2026, 10, 29, 23, 25, 0, 0, time.UTC)
	day := func(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }
	at := func(m time.Month, d, h, mi int) time.Time { return time.Date(2026, m, d, h, mi, 0, 0, time.UTC) }
	for value, want := range map[string]entity.DateValue{
		"2020-09-17":                            {Start: day(2020, 9, 17)},
		`"2020-09-17"`:                          {Start: day(2020, 9, 17)},
		"2026-11-07 20:00":                      {Start: at(11, 7, 19, 0), WithTime: true},
		"2026-07-07 20:00":                      {Start: at(7, 7, 18, 0), WithTime: true},
		"2026-11-07 20:00:00":                   {Start: at(11, 7, 19, 0), WithTime: true},
		"+12d":                                  {Start: day(2026, 11, 11)},
		"+0d":                                   {Start: day(2026, 10, 30)},
		"-2y":                                   {Start: day(2024, 10, 30)},
		"+5h":                                   {Start: at(10, 30, 4, 0), WithTime: true},
		"+3d 19:00":                             {Start: at(11, 2, 18, 0), WithTime: true},
		"+3d 9:05":                              {Start: at(11, 2, 8, 5), WithTime: true},
		"{start: +10d}":                         {Start: day(2026, 11, 9)},
		"{start: 2026-11-28, end: 2027-01-17}":  {Start: day(2026, 11, 28), End: day(2027, 1, 17)},
		"{start: -14d, end: +36d}":              {Start: day(2026, 10, 16), End: day(2026, 12, 5)},
		"{start: -1y, end: +36d}":               {Start: day(2025, 10, 30), End: day(2026, 12, 5)},
		"{start: +3d 19:00, end: 21:30}":        {Start: at(11, 2, 18, 0), End: at(11, 2, 20, 30), WithTime: true},
		`{start: "+3d 19:00", end: "21:30"}`:    {Start: at(11, 2, 18, 0), End: at(11, 2, 20, 30), WithTime: true},
		"{start: +3d 22:00, end: +4d 01:30}":    {Start: at(11, 2, 21, 0), End: at(11, 3, 0, 30), WithTime: true},
		"{start: 2026-11-07 00:30, end: 02:00}": {Start: at(11, 6, 23, 30), End: at(11, 7, 1, 0), WithTime: true},
		"{start: +2h, end: +5h}":                {Start: at(10, 30, 1, 0), End: at(10, 30, 4, 0), WithTime: true},
		"{start: +3d, end: +3d}":                {Start: day(2026, 11, 2)},
	} {
		got, err := parseDate(t, value, now, berlin)
		if err != nil || !got.Start.Equal(want.Start) || !got.End.Equal(want.End) || got.WithTime != want.WithTime {
			t.Errorf("%s: %+v %v, want %+v", value, got, err, want)
		}
	}
	// A period of one day is one, in a field that requires an end too.
	one := map[string]any{"start": "+3d", "end": "+3d"}
	if d, err := fieldDate(one, entity.DatePartRequired, now, berlin); err != nil || d.HasEnd() {
		t.Errorf("a period of one day: %+v %v", d, err)
	}
	if _, err := fieldDate(one, entity.DatePartNone, now, berlin); err == nil {
		t.Error("a period of one day in a field without an end: no error")
	}
	for value, want := range map[string]string{
		"tomorrow":                              `a date, not "tomorrow"`,
		"+3m":                                   "a date, not",
		"2026-13-01":                            "a date, not",
		"+3d 25:00":                             `a time, not "25:00"`,
		"+5h 19:00":                             "a date, not",
		"{end: +3d}":                            "without a start",
		"{start: +3d, end: }":                   "a date, not",
		"{start: +3d, for: 2h}":                 `not "for"`,
		"{start: +3d, end: 21:30}":              "needs a start of a day and a time",
		"{start: +5h, end: 21:30}":              "needs a start of a day and a time",
		"{start: +3d 19:00, end: +4d}":          "both with a time or both without",
		"{start: 2026-11-28, end: +36d}":        "both dates",
		"{start: +3d 19:00, end: +80h}":         "both hours",
		"{start: +3d, end: +2d}":                "the end (+2d) is before the start (+3d)",
		"{start: +3d 22:00, end: 01:30}":        "is before the start",
		"{start: 2026-11-28, end: 2026-11-27 }": "is before the start",
	} {
		if _, err := parseDate(t, value, now, berlin); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", value, err, want)
		}
	}
}
