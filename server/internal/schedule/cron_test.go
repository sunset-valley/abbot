package schedule

import (
	"testing"
	"time"
)

func mustLoc(t *testing.T, name string) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation(name)
	if err != nil {
		t.Fatal(err)
	}
	return loc
}

func TestNext(t *testing.T) {
	sh := mustLoc(t, "Asia/Shanghai")
	ny := mustLoc(t, "America/New_York")
	at := func(loc *time.Location, s string) time.Time {
		v, err := time.ParseInLocation("2006-01-02 15:04", s, loc)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	cases := []struct {
		expr string
		loc  *time.Location
		from string
		want []string
	}{
		{"0 8 * * *", sh, "2026-12-01 07:59", []string{"2026-12-01 08:00", "2026-12-02 08:00"}},
		{"0 8 * * *", sh, "2026-12-01 08:00", []string{"2026-12-02 08:00"}},
		{"0 8 * * 1-5", sh, "2026-12-04 09:00", []string{"2026-12-07 08:00"}}, // Friday → Monday
		{"*/15 9-10 * * *", sh, "2026-12-01 10:40", []string{"2026-12-01 10:45", "2026-12-02 09:00"}},
		{"0 9 * * 7", sh, "2026-12-01 00:00", []string{"2026-12-06 09:00"}},   // 7 is Sunday
		{"0 9 * * sun", sh, "2026-12-01 00:00", []string{"2026-12-06 09:00"}}, // names
		// Both day fields restricted: the 15th or any Monday.
		{"0 0 15 * mon", sh, "2026-12-01 00:00", []string{"2026-12-07 00:00", "2026-12-14 00:00", "2026-12-15 00:00"}},
		{"0 0 29 2 *", sh, "2026-01-01 00:00", []string{"2028-02-29 00:00"}},
		{"30 6 1 jan,jul *", sh, "2026-02-01 00:00", []string{"2026-07-01 06:30", "2027-01-01 06:30"}},
		// DST gap: 02:30 does not exist on 2026-03-08 in New York.
		{"30 2 * * *", ny, "2026-03-07 03:00", []string{"2026-03-09 02:30"}},
	}
	for _, c := range cases {
		cr, err := Parse(c.expr)
		if err != nil {
			t.Fatalf("%s: %v", c.expr, err)
		}
		got := cr.NextN(at(c.loc, c.from), c.loc, len(c.want))
		for i, w := range c.want {
			if i >= len(got) || !got[i].Equal(at(c.loc, w)) {
				t.Errorf("%s from %s: got %v, want %s", c.expr, c.from, got, c.want)
				break
			}
		}
	}
}

func TestNextRepeatedHourRunsOnce(t *testing.T) {
	ny := mustLoc(t, "America/New_York")
	cr, _ := Parse("30 1 * * *")
	// 2026-11-01: 01:00–02:00 happens twice.
	from := time.Date(2026, 11, 1, 0, 0, 0, 0, ny)
	runs := cr.NextN(from, ny, 2)
	if runs[1].Sub(runs[0]) < 23*time.Hour {
		t.Fatalf("ran twice in the repeated hour: %v", runs)
	}
}

func TestParseErrors(t *testing.T) {
	for _, expr := range []string{"", "* * * *", "60 * * * *", "* 24 * * *", "0 0 31 2 *", "*/0 * * * *", "5-1 * * * *", "x * * * *"} {
		if _, err := Parse(expr); err == nil {
			t.Errorf("Parse(%q) should fail", expr)
		}
	}
}
