package ffcplay

import (
	"testing"
	"time"

	"wwfc/common"
)

// DST audit 2026-12-15: credited time across the 2027 transitions, the year boundary and the leap day is split at
// the right instants and never lost or double counted.
func TestSplitCreditDSTConservesTime(t *testing.T) {
	ny, err := common.NewServerDay("America/New_York", 6)
	if err != nil {
		t.Fatal(err)
	}
	u := func(s string) time.Time { v, _ := time.Parse("2006-01-02 15:04", s); return v }
	for _, c := range []struct {
		name     string
		from, to string
		days     []string
		secs     []float64
	}{
		// Spring: Sat 2027-03-13 server day is 23 h (11:00 UTC -> 10:00 UTC).
		{"spring 23h day", "2027-03-13 11:00", "2027-03-14 11:00", []string{"2027-03-13", "2027-03-14"}, []float64{23 * 3600, 3600}},
		// Fall: Sat 2027-11-06 server day is 25 h (10:00 UTC -> 11:00 UTC); the repeated 01:00 hour is in it.
		{"fall 25h day", "2027-11-06 10:00", "2027-11-07 12:00", []string{"2027-11-06", "2027-11-07"}, []float64{25 * 3600, 3600}},
		{"fall repeated hour", "2027-11-07 05:00", "2027-11-07 07:00", []string{"2027-11-06"}, []float64{2 * 3600}},
		{"new year", "2028-01-01 10:30", "2028-01-01 11:30", []string{"2027-12-31", "2028-01-01"}, []float64{1800, 1800}},
		{"leap day", "2028-02-29 10:30", "2028-03-01 11:30", []string{"2028-02-28", "2028-02-29", "2028-03-01"}, []float64{1800, 24 * 3600, 1800}},
	} {
		cs := splitCredit(u(c.from), u(c.to), kindMatch, ny)
		total := 0.0
		if len(cs) != len(c.days) {
			t.Fatalf("%s: %d credits %v, want %d", c.name, len(cs), cs, len(c.days))
		}
		for i, cr := range cs {
			if got := cr.Day.Format("2006-01-02"); got != c.days[i] || cr.Active != c.secs[i] || cr.Match != c.secs[i] {
				t.Errorf("%s #%d: %s %v s, want %s %v s", c.name, i, got, cr.Active, c.days[i], c.secs[i])
			}
			if cr.Active < 0 {
				t.Errorf("%s: negative credit %v", c.name, cr)
			}
			total += cr.Active
		}
		if want := u(c.to).Sub(u(c.from)).Seconds(); total != want {
			t.Errorf("%s: credited %v s, interval is %v s", c.name, total, want)
		}
	}
}
