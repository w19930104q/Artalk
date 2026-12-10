package quiethours

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// DefaultStart is the default quiet-hours start: 23:00.
const DefaultStart = "23:00"

// DefaultEnd is the default quiet-hours end on the next day: 08:00.
const DefaultEnd = "08:00"

// Window describes the quiet-hours interval containing a point in time.
type Window struct {
	Active     bool
	Start      time.Time
	End        time.Time
	StartClock string
	EndClock   string
	Location   *time.Location
}

// Config is the site-level quiet-hours schedule.
type Config struct {
	Enabled  bool
	Start    string
	End      string
	Timezone string
}

// Normalize applies the product defaults and validates a HH:MM clock value.
func (c Config) Normalize() Config {
	if strings.TrimSpace(c.Start) == "" {
		c.Start = DefaultStart
	}
	if strings.TrimSpace(c.End) == "" {
		c.End = DefaultEnd
	}
	c.Start, _ = NormalizeClock(c.Start)
	c.End, _ = NormalizeClock(c.End)
	return c
}

// Location resolves the configured timezone, falling back to the time location
// supplied by the caller (which is normally process time.Local).
func (c Config) Location(fallback *time.Location) *time.Location {
	if c.Timezone != "" {
		if loc, err := time.LoadLocation(c.Timezone); err == nil {
			return loc
		}
	}
	if fallback != nil {
		return fallback
	}
	return time.Local
}

// At returns the quiet window for now. Overnight windows are represented with
// an absolute start on the previous day and an absolute end on the current day.
func (c Config) At(now time.Time) (Window, error) {
	c = c.Normalize()
	loc := c.Location(now.Location())
	return AtLocation(now, c.Start, c.End, loc)
}

// NormalizeClock validates and canonicalizes a 24-hour clock value as HH:MM.
// It also accepts HH:MM:SS and ignores the seconds after validating them.
func NormalizeClock(value string) (string, error) {
	minute, err := ParseClock(value)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%02d:%02d", minute/60, minute%60), nil
}

// ParseClock parses HH:MM or HH:MM:SS and returns minutes since midnight.
func ParseClock(value string) (int, error) {
	value = strings.TrimSpace(value)
	parts := strings.Split(value, ":")
	if len(parts) < 2 || len(parts) > 3 {
		return 0, fmt.Errorf("invalid clock time %q: expected HH:MM", value)
	}

	hour, err := strconv.Atoi(parts[0])
	if err != nil || hour < 0 || hour > 23 {
		return 0, fmt.Errorf("invalid hour in clock time %q", value)
	}
	minute, err := strconv.Atoi(parts[1])
	if err != nil || minute < 0 || minute > 59 {
		return 0, fmt.Errorf("invalid minute in clock time %q", value)
	}
	if len(parts) == 3 {
		second, err := strconv.Atoi(parts[2])
		if err != nil || second < 0 || second > 59 {
			return 0, fmt.Errorf("invalid second in clock time %q", value)
		}
	}
	return hour*60 + minute, nil
}

// AtLocation calculates a window using an explicit location.
func AtLocation(now time.Time, startClock, endClock string, loc *time.Location) (Window, error) {
	startMinute, err := ParseClock(startClock)
	if err != nil {
		return Window{}, err
	}
	endMinute, err := ParseClock(endClock)
	if err != nil {
		return Window{}, err
	}
	if loc == nil {
		loc = time.Local
	}

	now = now.In(loc)
	year, month, day := now.Date()
	midnight := time.Date(year, month, day, 0, 0, 0, 0, loc)
	startToday := midnight.Add(time.Duration(startMinute) * time.Minute)
	endToday := midnight.Add(time.Duration(endMinute) * time.Minute)

	window := Window{
		StartClock: fmt.Sprintf("%02d:%02d", startMinute/60, startMinute%60),
		EndClock:   fmt.Sprintf("%02d:%02d", endMinute/60, endMinute%60),
		Location:   loc,
	}

	// A start at or after the end means the interval crosses midnight.
	// The common product default 23:00-08:00 takes this branch.
	if startMinute >= endMinute {
		if !now.Before(startToday) {
			window.Active = true
			window.Start = startToday
			window.End = endToday.Add(24 * time.Hour)
			return window, nil
		}
		if now.Before(endToday) {
			window.Active = true
			window.Start = startToday.Add(-24 * time.Hour)
			window.End = endToday
			return window, nil
		}
		window.Start = startToday
		window.End = endToday.Add(24 * time.Hour)
		return window, nil
	}

	if !now.Before(startToday) && now.Before(endToday) {
		window.Active = true
		window.Start = startToday
		window.End = endToday
		return window, nil
	}

	window.Start = startToday
	window.End = endToday
	return window, nil
}
