package main

import (
	"fmt"
	"testing"
	"time"
)

// DST audit 2026-12-15: the bot's day, week, season and clock-time features across spring forward 2027-03-14,
// fall back 2027-11-07, the year boundary and the leap day 2028-02-29.

var dstNY = func() *time.Location {
	l, err := time.LoadLocation("America/New_York")
	if err != nil {
		panic(err)
	}
	return l
}()

// dstOracle: New York wall clock minus 6 hours, its date (the dashboard's sday rule), independent of ServerDay.
func dstOracle(at time.Time) string {
	l := at.In(dstNY)
	return time.Date(l.Year(), l.Month(), l.Day(), l.Hour(), l.Minute(), 0, 0, time.UTC).Add(-6 * time.Hour).Format("2006-01-02")
}

// Rating caps, usage_daily, coverage_daily and regulars all key on DayOf: it must match the rule on every
// 5 minutes of 2027-2028 and change exactly once per day.
func TestDSTDayOfMatchesOracle(t *testing.T) {
	f := defaultServerDay
	prev, changes := f(time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)), 0
	for at := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC); at.Year() < 2029; at = at.Add(5 * time.Minute) {
		got := f(at)
		if want := dstOracle(at); got != want {
			t.Fatalf("%v: %s, want %s", at, got, want)
		}
		if got != prev {
			changes++
			if l := at.In(dstNY); l.Hour() != 6 || l.Minute() != 0 {
				t.Fatalf("day changed at %v local", l)
			}
			prev = got
		}
	}
	if changes != 731 { // 2027-01-01 .. 2028-12-31 (2028 is a leap year)
		t.Fatalf("%d day changes, want 731", changes)
	}
	for at, want := range map[string]string{
		"2027-11-07 05:30": "2027-11-06", // 01:30 EDT, first pass
		"2027-11-07 06:30": "2027-11-06", // 01:30 EST, second pass: same day, no second reset
		"2027-11-07 10:59": "2027-11-06", // 05:59 EST
		"2027-11-07 11:00": "2027-11-07", // 06:00 EST
		"2028-01-01 10:59": "2027-12-31",
		"2028-01-01 11:00": "2028-01-01",
		"2028-02-29 11:00": "2028-02-29",
		"2028-03-01 10:59": "2028-02-29",
	} {
		if got := f(utc(at)); got != want {
			t.Errorf("%s UTC: %s, want %s", at, got, want)
		}
	}
}

// The weekly post and the integrity summary: exactly one post per Monday at 13:00 local, no double or missed post in
// the DST weeks, across the new year and the leap day (minute ticks, meta key = local date).
func TestDSTWeeklyPostOncePerWeek(t *testing.T) {
	w := WeeklyPost{Enabled: true, Weekday: "Monday", loc: dstNY, hour: 13}
	for _, span := range [][2]string{
		{"2027-03-07 00:00", "2027-03-23 00:00"},
		{"2027-10-31 00:00", "2027-11-16 00:00"},
		{"2027-12-24 00:00", "2028-01-11 00:00"},
		{"2028-02-20 00:00", "2028-03-14 00:00"}, // leap day (Tue 2028-02-29) and the 2028 spring forward (Mar 12)
	} {
		last := ""
		var posts []string
		for at := utc(span[0]); at.Before(utc(span[1])); at = at.Add(time.Minute) {
			if key, due := w.Due(at); due && key != last {
				last = key
				posts = append(posts, at.In(dstNY).Format("Mon 2006-01-02 15:04 MST"))
			}
		}
		for i, p := range posts {
			if p[:3] != "Mon" || p[15:20] != "13:00" {
				t.Errorf("post at %s", p)
			}
			if i > 0 {
				a, _ := time.ParseInLocation("Mon 2006-01-02", posts[i-1][:14], dstNY)
				b, _ := time.ParseInLocation("Mon 2006-01-02", p[:14], dstNY)
				if b.Sub(a) < 6*24*time.Hour || b.Sub(a) > 8*24*time.Hour {
					t.Errorf("posts %s then %s", posts[i-1], p)
				}
			}
		}
		if len(posts) < 2 {
			t.Errorf("%v: posts %v", span, posts)
		}
	}
}

// The weekly windows (highlights, integrity summary) chain without overlap or gap across a DST change when each is
// [WeekBefore(post), post). With now-168 h (the code before this audit) they overlapped by 1 h after spring forward
// and left 1 h out after fall back.
func TestDSTWeeklyWindowsChain(t *testing.T) {
	for _, c := range []struct{ prev, post string }{
		{"2027-03-08 18:00", "2027-03-15 17:00"}, // Mon 13:00 EST -> Mon 13:00 EDT
		{"2027-11-01 17:00", "2027-11-08 18:00"}, // Mon 13:00 EDT -> Mon 13:00 EST
		{"2027-12-27 18:00", "2028-01-03 18:00"},
		{"2028-02-28 18:00", "2028-03-06 18:00"},
	} {
		if from := WeekBefore(utc(c.post), dstNY); !from.Equal(utc(c.prev)) {
			t.Errorf("window after %s starts %v, previous post was %s", c.post, from.UTC(), c.prev)
		}
		old := utc(c.post).Add(-7 * 24 * time.Hour)
		if d := old.Sub(utc(c.prev)); c.prev[:7] != "2027-12" && c.prev[:7] != "2028-02" && (d != time.Hour && d != -time.Hour) {
			t.Errorf("expected the old 168 h window to be 1 h off in a DST week, got %v", d)
		}
	}
	if !WeekBefore(utc("2027-03-15 17:00"), nil).Equal(utc("2027-03-08 17:00")) {
		t.Fatal("nil loc keeps 168 h")
	}
}

// Seasons (quarters at 06:00 ET) line up with the server days: a season's day keys are exactly the server days whose
// reset falls inside it, including the season that contains the year boundary and the leap day.
func TestDSTSeasonDayKeysMatchServerDays(t *testing.T) {
	r, err := NewSeasonRule("America/New_York", 6, "2027-04-01")
	if err != nil {
		t.Fatal(err)
	}
	for n := 2; n <= 6; n++ {
		s := r.ByNumber(n)
		from, to := s.dayKeys(r.Loc)
		if got := defaultServerDay(s.Start); got != from {
			t.Errorf("season %d starts on server day %s, keys from %s", n, got, from)
		}
		if got := defaultServerDay(s.End); got != to {
			t.Errorf("season %d ends at server day %s, keys to %s", n, got, to)
		}
		if got := defaultServerDay(s.End.Add(-time.Second)); got >= to || got < from {
			t.Errorf("season %d last second is server day %s, outside [%s, %s)", n, got, from, to)
		}
	}
	s5 := r.ByNumber(5) // 2028-01-01 06:00 EST .. 2028-04-01 06:00 EDT: 91 days (leap) minus the spring hour
	if h := s5.End.Sub(s5.Start).Hours(); h != 91*24-1 {
		t.Fatalf("season 5 is %v h", h)
	}
	f5, t5 := s5.dayKeys(r.Loc)
	if f5 != "2028-01-01" || t5 != "2028-04-01" || PlayXP(map[string]int64{"2028-02-29": 3600}, f5, t5) == 0 || PlayXP(map[string]int64{"2027-12-31": 3600}, f5, t5) != 0 {
		t.Fatal("leap day playtime not in season 5")
	}
}

// "Busiest" hour profile (meta online_hourly, New York clock hours): the spring-forward night has no 02 bucket and
// the fall-back night puts both 01:00 hours in one bucket; the averages stay right and nothing panics.
func TestDSTHourProfile(t *testing.T) {
	m := map[string]HourBucket{}
	add := func(at time.Time, n int) {
		k := onlineHourKey(at)
		b := m[k]
		b.Sum, b.N = b.Sum+n, b.N+1
		m[k] = b
	}
	start, end := utc("2027-11-01 00:00"), utc("2027-11-09 00:00")
	for at := start; at.Before(end); at = at.Add(time.Minute) {
		n := 1
		if at.In(dstNY).Hour() == 1 {
			n = 3
		}
		add(at, n)
	}
	if b := m["2027-11-07T01"]; b.N != 120 || b.Sum != 360 {
		t.Fatalf("fall-back 01 bucket %+v, want 120 samples", b)
	}
	avg, days := HourProfile(m, utc("2027-11-08 20:00"))
	if avg[1] != 3 || days[1] != 7 || avg[5] != 1 {
		t.Fatalf("avg %v days %v", avg, days)
	}
	if s, ok := BestTime(m, utc("2027-11-08 20:00")); !ok || s != "12–2 AM ET" && s != "1–3 AM ET" {
		t.Fatal(s, ok)
	}
	m = map[string]HourBucket{}
	for at := utc("2027-03-08 00:00"); at.Before(utc("2027-03-16 00:00")); at = at.Add(time.Minute) {
		add(at, 1)
	}
	if _, ok := m["2027-03-14T02"]; ok {
		t.Fatal("a 02 bucket on the spring-forward night")
	}
	if _, days := HourProfile(m, utc("2027-03-15 20:00")); days[2] != 6 || days[3] != 7 {
		t.Fatalf("days %v", days) // hour 2 sampled 6 of 7 days: still >= bestTimeMinDays, the line still shows
	}
}

// Tournament times (ParseWhen / presets) on the DST days.
func TestDSTParseWhen(t *testing.T) {
	// Bug fixed: "in 1 day" was now + 24 h. At 8 PM EST on Sat 2027-03-13 it gave 9 PM EDT on Sunday.
	sat := time.Date(2027, 3, 13, 20, 0, 0, 0, dstNY)
	got, ok := ParseWhen("in 1 day", sat, dstNY)
	if !ok || got.In(dstNY).Hour() != 20 || got.In(dstNY).Day() != 14 {
		t.Fatalf("in 1 day across spring forward: %v", got.In(dstNY))
	}
	if got, _ := ParseWhen("in 2 days", time.Date(2027, 11, 6, 20, 0, 0, 0, dstNY), dstNY); got.In(dstNY).Hour() != 20 {
		t.Fatalf("in 2 days across fall back: %v", got.In(dstNY))
	}
	// "in 24 hours" stays 24 real hours.
	if got, _ := ParseWhen("in 24 hours", sat, dstNY); !got.Equal(sat.Add(24 * time.Hour)) {
		t.Fatal(got)
	}
	// Bug fixed: a time in the spring-forward gap (02:00-02:59 on 2027-03-14) was moved BACK to 01:xx EST by
	// time.Date; now it moves forward to 03:xx EDT, never earlier than asked.
	for _, raw := range []string{"2027-03-14 02:30", "tomorrow 2:30am"} {
		got, ok := ParseWhen(raw, time.Date(2027, 3, 13, 12, 0, 0, 0, dstNY), dstNY)
		if !ok || !got.Equal(time.Date(2027, 3, 14, 7, 30, 0, 0, time.UTC)) {
			t.Errorf("%q: %v, want 03:30 EDT", raw, got.In(dstNY))
		}
	}
	// Bug fixed: the canonical value of a preset in the repeated 01:00 hour read back as the first (EDT) pass: at
	// 00:40 EDT on 2027-11-07 "In 2 hours" (= 01:40 EST) came back an hour early (01:40 EDT).
	now := time.Date(2027, 11, 7, 4, 40, 0, 0, time.UTC) // 00:40 EDT
	for _, p := range WhenPresets(now, dstNY) {
		v := whenValue(p.At, dstNY)
		back, ok := ParseWhen(v, now, dstNY)
		if !ok || !back.Equal(p.At) {
			t.Errorf("%s: value %q reads back as %v, want %v", p.Label, v, back.In(dstNY), p.At.In(dstNY))
		}
	}
	if v := whenValue(time.Date(2027, 11, 7, 6, 40, 0, 0, time.UTC), dstNY); v != "2027-11-07 01:40 EST" {
		t.Fatal(v)
	}
	if v := whenValue(time.Date(2027, 11, 7, 5, 40, 0, 0, time.UTC), dstNY); v != "2027-11-07 01:40" {
		t.Fatal(v) // the first pass keeps the plain form
	}
	// "8pm EST" typed in summer still means 8 PM Eastern (the suffix is a label, not an offset).
	if got, _ := ParseWhen("2027-07-10 20:00 EST", time.Date(2027, 7, 1, 12, 0, 0, 0, dstNY), dstNY); got.In(dstNY).Hour() != 20 {
		t.Fatal(got.In(dstNY))
	}
	// Leap day and year boundary.
	if got, ok := ParseWhen("tomorrow 8pm", time.Date(2028, 2, 28, 12, 0, 0, 0, dstNY), dstNY); !ok || got.Day() != 29 || got.Month() != 2 {
		t.Fatal(got)
	}
	if got, ok := ParseWhen("tomorrow", time.Date(2027, 12, 31, 12, 0, 0, 0, dstNY), dstNY); !ok || got.Year() != 2028 || got.Day() != 1 {
		t.Fatal(got)
	}
	if got, ok := ParseWhen("saturday 2pm", time.Date(2027, 12, 30, 12, 0, 0, 0, dstNY), dstNY); !ok || fmt.Sprint(got.Date()) != fmt.Sprint(time.Date(2028, 1, 1, 0, 0, 0, 0, dstNY).Date()) {
		t.Fatal(got)
	}
}
