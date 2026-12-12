package demoset

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
)

// relativeDay, relativeHour - a date relative to the install: "+10d",
// "-2y", "+3d 19:00" (a day at a time) and "+5h" (from its hour).
var (
	relativeDay  = regexp.MustCompile(`^([+-]\d+)([dy])(?: (\d{1,2}:\d{2}))?$`)
	relativeHour = regexp.MustCompile(`^([+-]\d+)h$`)
	clockOnly    = regexp.MustCompile(`^\d{1,2}:\d{2}$`)
)

// momentKind - what a date is counted from.
type momentKind int

const (
	// momentAbsolute - the calendar: 2026-11-07.
	momentAbsolute momentKind = iota
	// momentDay - the day of the install: +10d, -2y.
	momentDay
	// momentHour - the hour of the install: +5h.
	momentHour
)

// moment - a date as a set writes it, a value's start or end: the day
// at UTC midnight or, with a time, the instant (as entity.DateValue
// keeps them).
type moment struct {
	at       time.Time
	withTime bool
	kind     momentKind
}

// dateValue - a date field's value: a date alone (its start) or {start,
// end}, the end a date as the start is or a time alone, on the start's
// day. Times are zone's. The ends are of one kind (both of the calendar,
// both days from the install or both hours), so whether the end is
// before the start doesn't depend on when the set is installed: what
// loads installs.
func dateValue(raw any, now time.Time, zone *time.Location) (entity.DateValue, error) {
	period, ok := raw.(map[string]any)
	if !ok {
		start, err := parseMoment(raw, now, zone)
		return entity.DateValue{Start: start.at, WithTime: start.withTime}, err
	}
	for _, key := range slices.Sorted(maps.Keys(period)) {
		if key != "start" && key != "end" {
			return entity.DateValue{}, fmt.Errorf("a date has a start and an end, not %q", key)
		}
	}
	if period["start"] == nil {
		return entity.DateValue{}, fmt.Errorf("a date without a start")
	}
	start, err := parseMoment(period["start"], now, zone)
	if err != nil {
		return entity.DateValue{}, err
	}
	d := entity.DateValue{Start: start.at, WithTime: start.withTime}
	if _, has := period["end"]; !has {
		return d, nil
	}
	end, err := parseEnd(period["end"], start, now, zone)
	switch {
	case err != nil:
		return entity.DateValue{}, err
	case end.withTime != start.withTime:
		return entity.DateValue{}, fmt.Errorf("the start and the end: both with a time or both without")
	case end.kind != start.kind:
		return entity.DateValue{}, fmt.Errorf("the start and the end: both dates, both days (or years) from the install or both hours from it")
	case end.at.Before(start.at):
		return entity.DateValue{}, fmt.Errorf("the end (%v) is before the start (%v)", period["end"], period["start"])
	case end.at.After(start.at):
		d.End = end.at
	}
	return d, nil
}

// parseEnd - the end of a value starting at start: a date, or a time
// alone on the start's day.
func parseEnd(raw any, start moment, now time.Time, zone *time.Location) (moment, error) {
	clock, ok := raw.(string)
	if !ok || !clockOnly.MatchString(strings.TrimSpace(clock)) {
		return parseMoment(raw, now, zone)
	}
	if !start.withTime || start.kind == momentHour {
		return moment{}, fmt.Errorf("an end of a time alone (%s) needs a start of a day and a time", clock)
	}
	y, m, d := start.at.In(zone).Date()
	at, err := atClock(time.Date(y, m, d, 0, 0, 0, 0, time.UTC), strings.TrimSpace(clock), zone)
	return moment{at: at, withTime: true, kind: start.kind}, err
}

// parseMoment - a date: absolute ("2006-01-02", "2006-01-02 15:04") or
// relative to the install ("+10d", "-2y", "+3d 19:00", "+5h").
func parseMoment(raw any, now time.Time, zone *time.Location) (moment, error) {
	// YAML reads an unquoted 2006-01-02 as a time.
	if t, ok := raw.(time.Time); ok {
		raw = t.Format(time.DateOnly)
		if t.Hour() != 0 || t.Minute() != 0 {
			raw = t.Format("2006-01-02 15:04")
		}
	}
	s := strings.TrimSpace(fmt.Sprint(raw))
	if m := relativeHour.FindStringSubmatch(s); m != nil {
		n, _ := strconv.Atoi(m[1])
		return moment{at: now.Add(time.Duration(n) * time.Hour).Truncate(time.Hour).UTC(), withTime: true, kind: momentHour}, nil
	}
	if m := relativeDay.FindStringSubmatch(s); m != nil {
		n, _ := strconv.Atoi(m[1])
		day := entity.Today(now, zone)
		if m[2] == "y" {
			day = day.AddDate(n, 0, 0)
		} else {
			day = day.AddDate(0, 0, n)
		}
		if m[3] == "" {
			return moment{at: day, kind: momentDay}, nil
		}
		at, err := atClock(day, m[3], zone)
		return moment{at: at, withTime: true, kind: momentDay}, err
	}
	if t, err := time.Parse(time.DateOnly, s); err == nil {
		return moment{at: t, kind: momentAbsolute}, nil
	}
	t, err := time.ParseInLocation("2006-01-02 15:04", s, zone)
	if err != nil {
		return moment{}, fmt.Errorf("a date, not %q", s)
	}
	return moment{at: t.UTC(), withTime: true, kind: momentAbsolute}, nil
}

// atClock - the instant of clock ("19:00") on day in zone, in UTC.
func atClock(day time.Time, clock string, zone *time.Location) (time.Time, error) {
	c, err := time.Parse("15:04", clock)
	if err != nil {
		return time.Time{}, fmt.Errorf("a time, not %q", clock)
	}
	y, m, d := day.Date()
	return time.Date(y, m, d, c.Hour(), c.Minute(), 0, 0, zone).UTC(), nil
}

// fieldDate - the value raw gives a date field whose values' end is
// setting (the storage's config "date_end"): an end the field doesn't
// have wouldn't show, one it requires is there.
func fieldDate(raw any, setting entity.DatePart, now time.Time, zone *time.Location) (entity.DateValue, error) {
	d, err := dateValue(raw, now, zone)
	if err != nil {
		return entity.DateValue{}, err
	}
	// Of the set's, not d's: a period of one day is kept without its end.
	period, _ := raw.(map[string]any)
	_, has := period["end"]
	switch {
	case has && setting == entity.DatePartNone:
		return entity.DateValue{}, fmt.Errorf("an end, and the field has none (its storage's config: {date_end: optional})")
	case !has && setting == entity.DatePartRequired:
		return entity.DateValue{}, fmt.Errorf("no end, and the field requires one")
	}
	return d, nil
}
