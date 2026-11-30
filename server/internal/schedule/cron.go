// Package schedule parses five-field cron expressions and finds their next
// run times in a time zone.
package schedule

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Cron is a parsed five-field expression: minute, hour, day of month,
// month, day of week. Each field is a bit set of the values it allows.
type Cron struct {
	minute, hour, dom, month, dow uint64
	// Standard cron: when both day fields are restricted, a day matches if
	// either does.
	domStar, dowStar bool
}

type field struct {
	min, max int
	names    map[string]int
}

var (
	months = map[string]int{"jan": 1, "feb": 2, "mar": 3, "apr": 4, "may": 5, "jun": 6, "jul": 7, "aug": 8, "sep": 9, "oct": 10, "nov": 11, "dec": 12}
	days   = map[string]int{"sun": 0, "mon": 1, "tue": 2, "wed": 3, "thu": 4, "fri": 5, "sat": 6}
	fields = [5]field{{0, 59, nil}, {0, 23, nil}, {1, 31, nil}, {1, 12, months}, {0, 7, days}}
	names  = [5]string{"minute", "hour", "day of month", "month", "day of week"}
)

// horizon bounds the search for a next run, so an expression that never
// matches (February 31) is rejected instead of searched forever.
const horizon = 5 * 366 * 24 * time.Hour

// Parse reads a five-field cron expression. Fields take *, numbers, names
// (jan, mon), ranges (1-5), steps (*/15, 8-18/2) and lists (1,15). Day of
// week 0 and 7 are both Sunday.
func Parse(expr string) (Cron, error) {
	parts := strings.Fields(strings.ToLower(expr))
	if len(parts) != 5 {
		return Cron{}, errors.New("a schedule needs five fields: minute hour day-of-month month day-of-week")
	}
	var sets [5]uint64
	for i, p := range parts {
		set, err := parseField(p, fields[i])
		if err != nil {
			return Cron{}, fmt.Errorf("%s: %w", names[i], err)
		}
		sets[i] = set
	}
	if sets[4]&(1<<7) != 0 {
		sets[4] |= 1 // 7 is Sunday too
	}
	c := Cron{minute: sets[0], hour: sets[1], dom: sets[2], month: sets[3], dow: sets[4] &^ (1 << 7),
		domStar: strings.HasPrefix(parts[2], "*"), dowStar: strings.HasPrefix(parts[4], "*")}
	if c.Next(time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC), time.UTC).IsZero() {
		return Cron{}, errors.New("this schedule never runs")
	}
	return c, nil
}

func parseField(s string, f field) (uint64, error) {
	var set uint64
	for _, part := range strings.Split(s, ",") {
		rng, stepText, hasStep := strings.Cut(part, "/")
		step := 1
		if hasStep {
			n, err := strconv.Atoi(stepText)
			if err != nil || n < 1 {
				return 0, fmt.Errorf("bad step %q", stepText)
			}
			step = n
		}
		lo, hi := f.min, f.max
		switch {
		case rng == "*":
		case strings.Contains(rng, "-"):
			a, b, _ := strings.Cut(rng, "-")
			var err error
			if lo, err = value(a, f); err != nil {
				return 0, err
			}
			if hi, err = value(b, f); err != nil {
				return 0, err
			}
			if lo > hi {
				return 0, fmt.Errorf("range %q runs backwards", rng)
			}
		default:
			v, err := value(rng, f)
			if err != nil {
				return 0, err
			}
			lo = v
			if hasStep {
				hi = f.max // 5/15 means 5, 20, 35, 50
			} else {
				hi = v
			}
		}
		for v := lo; v <= hi; v += step {
			set |= 1 << v
		}
	}
	return set, nil
}

func value(s string, f field) (int, error) {
	if v, ok := f.names[s]; ok {
		return v, nil
	}
	v, err := strconv.Atoi(s)
	if err != nil || v < f.min || v > f.max {
		return 0, fmt.Errorf("%q is not between %d and %d", s, f.min, f.max)
	}
	return v, nil
}

func has(set uint64, v int) bool { return set&(1<<v) != 0 }

func (c Cron) dayMatches(t time.Time) bool {
	dom, dow := has(c.dom, t.Day()), has(c.dow, int(t.Weekday()))
	if c.domStar || c.dowStar {
		return dom && dow
	}
	return dom || dow
}

// Next returns the first run time strictly after t, in loc, or the zero
// time if there is none within five years. Wall-clock times that a DST
// change skips do not run that day; times it repeats run once.
func (c Cron) Next(t time.Time, loc *time.Location) time.Time {
	t = t.In(loc).Truncate(time.Minute).Add(time.Minute)
	end := t.Add(horizon)
	for t.Before(end) {
		if !has(c.month, int(t.Month())) {
			t = time.Date(t.Year(), t.Month()+1, 1, 0, 0, 0, 0, loc)
			continue
		}
		if !c.dayMatches(t) {
			t = time.Date(t.Year(), t.Month(), t.Day()+1, 0, 0, 0, 0, loc)
			continue
		}
		if !has(c.hour, t.Hour()) {
			next := time.Date(t.Year(), t.Month(), t.Day(), t.Hour()+1, 0, 0, 0, loc)
			if !next.After(t) { // the DST repeat hour: step past it
				next = t.Add(time.Hour).Truncate(time.Hour)
			}
			t = next
			continue
		}
		if !has(c.minute, t.Minute()) || repeated(t, loc) {
			t = t.Add(time.Minute)
			continue
		}
		return t
	}
	return time.Time{}
}

// NextN returns up to n run times after t.
func (c Cron) NextN(t time.Time, loc *time.Location, n int) []time.Time {
	var out []time.Time
	for len(out) < n {
		t = c.Next(t, loc)
		if t.IsZero() {
			break
		}
		out = append(out, t)
	}
	return out
}

// repeated reports whether t's wall-clock time already happened an hour
// earlier, in the hour a DST change repeats.
func repeated(t time.Time, loc *time.Location) bool {
	e := t.Add(-time.Hour).In(loc)
	return e.Hour() == t.Hour() && e.Minute() == t.Minute()
}
