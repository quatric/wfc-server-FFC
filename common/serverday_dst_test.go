package common

import (
	"testing"
	"time"
)

// DST audit 2026-12-15: the server day (06:00 America/New_York) across the next transitions (spring forward
// 2027-03-14, fall back 2027-11-07), the year boundary and the leap day 2028-02-29.

// oracleDay: the server day by plain wall-clock arithmetic (New York wall clock minus 6 hours, its date), the
// same rule the dashboard's sday() uses. It does not use ServerDay.
var oracleLoc, _ = time.LoadLocation("America/New_York")

func oracleDay(t *testing.T, at time.Time) string {
	t.Helper()
	l := at.In(oracleLoc)
	w := time.Date(l.Year(), l.Month(), l.Day(), l.Hour(), l.Minute(), l.Second(), 0, time.UTC).Add(-6 * time.Hour)
	return w.Format("2006-01-02")
}

func nyDay(t *testing.T) ServerDay {
	t.Helper()
	d, err := NewServerDay("America/New_York", 6)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestServerDayDSTMatchesWallClockOracle(t *testing.T) {
	d := nyDay(t)
	// Every 5 minutes from 2027-01-01 to 2028-12-31 UTC: Date agrees with the wall-clock rule, Bounds contains t,
	// and NextReset is strictly after t.
	for at := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC); at.Before(time.Date(2029, 1, 1, 0, 0, 0, 0, time.UTC)); at = at.Add(5 * time.Minute) {
		if got, want := d.Date(at).Format("2006-01-02"), oracleDay(t, at); got != want {
			t.Fatalf("%v: day %s, want %s", at, got, want)
		}
		from, to := d.Bounds(at)
		if at.Before(from) || !at.Before(to) || !d.NextReset(at).After(at) {
			t.Fatalf("%v: bounds [%v, %v)", at, from, to)
		}
	}
}

func TestServerDayDSTLengthsAndResets(t *testing.T) {
	d := nyDay(t)
	utc := func(s string) time.Time {
		v, err := time.Parse("2006-01-02 15:04", s)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	for _, c := range []struct {
		name       string
		at         string // UTC instant inside the day
		day        string
		from, to   string // UTC reset instants
		lengthHour float64
	}{
		{"winter day", "2027-01-15 15:00", "2027-01-15", "2027-01-15 11:00", "2027-01-16 11:00", 24},
		// Spring forward is at 02:00 local, before the 06:00 reset: the day that CONTAINS the change is the server
		// day of Saturday 2027-03-13 (06:00 EST Sat -> 06:00 EDT Sun) and it is 23 hours long. Sunday's day is 24 h.
		{"spring short day", "2027-03-14 05:00", "2027-03-13", "2027-03-13 11:00", "2027-03-14 10:00", 23},
		{"spring next day", "2027-03-14 12:00", "2027-03-14", "2027-03-14 10:00", "2027-03-15 10:00", 24},
		// Fall back: the server day of Saturday 2027-11-06 (06:00 EDT -> 06:00 EST) is 25 hours long; the repeated
		// 01:00-02:00 hour stays in that one day (no double reset, no lost reset).
		{"fall long day", "2027-11-07 05:30", "2027-11-06", "2027-11-06 10:00", "2027-11-07 11:00", 25},
		{"fall repeated hour 2nd pass", "2027-11-07 06:30", "2027-11-06", "2027-11-06 10:00", "2027-11-07 11:00", 25},
		{"fall next day", "2027-11-07 11:00", "2027-11-07", "2027-11-07 11:00", "2027-11-08 11:00", 24},
		// Year boundary: New Year's Eve's server day runs until 06:00 EST Jan 1.
		{"new year eve late", "2028-01-01 10:59", "2027-12-31", "2027-12-31 11:00", "2028-01-01 11:00", 24},
		{"new year day", "2028-01-01 11:00", "2028-01-01", "2028-01-01 11:00", "2028-01-02 11:00", 24},
		// Leap day.
		{"leap day early", "2028-02-29 10:59", "2028-02-28", "2028-02-28 11:00", "2028-02-29 11:00", 24},
		{"leap day", "2028-02-29 11:00", "2028-02-29", "2028-02-29 11:00", "2028-03-01 11:00", 24},
		{"after leap day", "2028-03-01 10:59", "2028-02-29", "2028-02-29 11:00", "2028-03-01 11:00", 24},
	} {
		at := utc(c.at)
		if got := d.Date(at).Format("2006-01-02"); got != c.day {
			t.Errorf("%s: day %s, want %s", c.name, got, c.day)
		}
		from, to := d.Bounds(at)
		if !from.Equal(utc(c.from)) || !to.Equal(utc(c.to)) {
			t.Errorf("%s: bounds %v..%v, want %s..%s", c.name, from.UTC(), to.UTC(), c.from, c.to)
		}
		if h := to.Sub(from).Hours(); h != c.lengthHour {
			t.Errorf("%s: %v h long, want %v", c.name, h, c.lengthHour)
		}
	}
}

// Every reset is exactly one day after the previous one and no server day is skipped or repeated, across 2027-2028.
func TestServerDayDSTResetSequence(t *testing.T) {
	d := nyDay(t)
	at := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	prev := d.Date(at)
	for i := 0; i < 800; i++ {
		next := d.NextReset(at)
		if next.Sub(at) <= 0 {
			t.Fatalf("NextReset(%v) = %v: not after", at, next)
		}
		if h := next.In(d.Loc).Hour(); h != 6 {
			t.Fatalf("reset %v is at %d:00 local", next, h)
		}
		day := d.Date(next)
		if !day.Equal(prev.AddDate(0, 0, 1)) {
			t.Fatalf("after %s came %s", prev.Format("2006-01-02"), day.Format("2006-01-02"))
		}
		prev, at = day, next
	}
}

// Non-default reset hours inside the DST change (config.xml dayResetHour 1 or 2): documented behaviour, not used live.
func TestServerDayResetHourInsideDSTChange(t *testing.T) {
	two, err := NewServerDay("America/New_York", 2)
	if err != nil {
		t.Fatal(err)
	}
	// 02:00 does not exist on 2027-03-14: Go's time.Date normalizes it BACKWARD to 01:00 EST (06:00 UTC), so that
	// day's reset comes at 01:00 EST, an hour early; still exactly one reset.
	if r := two.NextReset(time.Date(2027, 3, 14, 5, 0, 0, 0, time.UTC)); !r.Equal(time.Date(2027, 3, 14, 6, 0, 0, 0, time.UTC)) {
		t.Fatal("spring reset at hour 2:", r.UTC())
	}
	one, err := NewServerDay("America/New_York", 1)
	if err != nil {
		t.Fatal(err)
	}
	// 01:00 happens twice on 2027-11-07: the reset is the first one (01:00 EDT = 05:00 UTC) and the second 01:00
	// (EST) does not reset again.
	if r := one.NextReset(time.Date(2027, 11, 7, 4, 0, 0, 0, time.UTC)); !r.Equal(time.Date(2027, 11, 7, 5, 0, 0, 0, time.UTC)) {
		t.Fatal("fall reset at hour 1:", r.UTC())
	}
	if a, b := one.Date(time.Date(2027, 11, 7, 5, 30, 0, 0, time.UTC)), one.Date(time.Date(2027, 11, 7, 6, 30, 0, 0, time.UTC)); !a.Equal(b) {
		t.Fatal("second 01:xx is a new day:", a, b)
	}
}

// ffccollect.derivedLocked and api stats_daily find a server date's bounds with Bounds(date + 12h) (12:00 UTC of
// that date). That lands inside the server day for the live rule (06:00 ET = 10:00/11:00 UTC) on every date of
// 2027-2028, DST days included. It would pick the PREVIOUS day for a reset hour of 8 or later in winter / 9 or later
// in summer (12:00 UTC = 07:00 EST / 08:00 EDT): a latent trap if config.xml dayResetHour is ever raised.
func TestServerDayNoonIdiom(t *testing.T) {
	d := nyDay(t)
	for day := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC); day.Year() < 2029; day = day.AddDate(0, 0, 1) {
		from, _ := d.Bounds(day.Add(12 * time.Hour))
		if !d.Date(from).Equal(day) {
			t.Fatalf("%s: noon idiom gives the day starting %v", day.Format("2006-01-02"), from.UTC())
		}
	}
	late, err := NewServerDay("America/New_York", 8)
	if err != nil {
		t.Fatal(err)
	}
	jan := time.Date(2027, 1, 15, 0, 0, 0, 0, time.UTC)
	if from, _ := late.Bounds(jan.Add(12 * time.Hour)); late.Date(from).Equal(jan) {
		t.Fatal("expected the noon idiom to miss with reset hour 8 in winter")
	}
}
