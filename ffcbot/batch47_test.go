package main

import (
	"strings"
	"testing"
	"time"
)

// Batch 47: pair caps 3 a day / 5 a week, and a win by the player behind takes the counter down (paircap47.go).

func b47(id int64, winner string, minute int) RatedInput {
	switch winner {
	case "x":
		return ri44(id, "x", "y", tc(1, 0, 0, ""), minute)
	case "y":
		return ri44(id, "x", "y", tc(0, 1, 0, ""), minute)
	}
	return ri44(id, "x", "y", tc(0, 0, 1, ""), minute)
}

// seq: matches between x and y; each entry "x", "y" or "d" (draw), day*1440 + 20 min apart.
func seq(day int, from int64, results ...string) []RatedInput {
	var in []RatedInput
	for k, r := range results {
		in = append(in, b47(from+int64(k), r, day*1440+k*20))
	}
	return in
}

func ratedPattern(t *testing.T, in []RatedInput) string {
	t.Helper()
	_, ds := Replay(in)
	var b strings.Builder
	for _, m := range in {
		d := ds[m.ID]
		switch {
		case d.Rated:
			b.WriteByte('R')
		case d.CapKind == CapPair:
			b.WriteByte('d')
		case d.CapKind == CapPairWeek:
			b.WriteByte('w')
		default:
			b.WriteByte('?')
		}
	}
	return b.String()
}

func TestBatch47Defaults(t *testing.T) {
	if PairDailyRated != 3 || DefaultPairWeeklyRated != 5 || PlayerDailyRated != 20 {
		t.Fatal(PairDailyRated, DefaultPairWeeklyRated)
	}
}

func TestBatch47DailyComeback(t *testing.T) {
	cases := []struct {
		results []string
		want    string
	}{
		{[]string{"x", "x", "x", "x"}, "RRRd"},                   // one-sided: stops after 3
		{[]string{"x", "x", "x", "y", "x", "x"}, "RRRRRd"},       // y's win frees one; x's next win fills it again
		{[]string{"x", "x", "x", "y", "y", "y", "y"}, "RRRRRRR"}, // y keeps coming back
		{[]string{"x", "x", "x", "d", "x"}, "RRRRd"},             // a draw always counts and changes nothing
		{[]string{"x", "y", "x", "y", "x", "y", "x", "y"}, "RRRRRRRR"},
		{[]string{"d", "d", "d", "x", "x", "x", "x"}, "RRRRRRd"}, // draws don't count against the limit
	}
	for _, c := range cases {
		if got := ratedPattern(t, seq(0, 1, c.results...)); got != c.want {
			t.Errorf("%v: got %s want %s", c.results, got, c.want)
		}
	}
}

func TestBatch47WeeklyComeback(t *testing.T) {
	var in []RatedInput
	in = append(in, seq(0, 1, "x", "x", "x")...)
	in = append(in, seq(1, 10, "x", "x", "x", "y")...) // week counter 3 -> 5 -> full; y's comeback still counts
	if got := ratedPattern(t, in); got != "RRRRRwR" {
		t.Fatal(got)
	}
	// 7 server days later the first day has left the window.
	late := append(append([]RatedInput{}, in...), seq(7, 30, "x")...)
	if got := ratedPattern(t, late); got != "RRRRRwRR" {
		t.Fatal(got)
	}
}

// A comeback against a full counter costs the leader: a one-sided farm can't use it to gain.
func TestBatch47ComebackMovesRatingBack(t *testing.T) {
	ps, _ := Replay(seq(0, 1, "x", "x", "x", "y"))
	if !(ps["x"].Rating < 1000+3*20) || ps["x"].Rated != 4 {
		t.Fatalf("%+v", ps["x"])
	}
}

func TestBatch47CapNote(t *testing.T) {
	day := defaultServerDay(t0)
	mk := func(id int64, a, b string, sa, sb int) *Match {
		return &Match{ID: id, A: a, B: b, StartedAt: t0.Add(time.Duration(id) * time.Minute), Rated: true,
			Report: Report{State: StateFinal, Outcome: sc(sa, sb, 0)}}
	}
	finals := []*Match{mk(1, "x", "y", 1, 0), mk(2, "x", "y", 1, 0), mk(3, "x", "y", 1, 0)}
	a, b := RatedOnDay(finals, "x", day, defaultServerDay, 0), RatedOnDay(finals, "y", day, defaultServerDay, 0)
	if a.DayPairCount("y") != 3 {
		t.Fatal(a.DayPairCount("y"))
	}
	n := CapNote(a, b, "y", func(id string) string { return map[string]string{"x": noteNameA, "y": noteNameB}[id] })
	if !strings.Contains(n, "only a win by **"+noteNameB+"**") || strings.Contains(n, "Won't be rated") {
		t.Fatal(n)
	}
	if got := fillNoteNames(n, "Ann", "Bo_b"); !strings.Contains(got, `only a win by **Bo\_b**`) || strings.Contains(got, "\x00") {
		t.Fatal(got)
	}
	// Draws don't fill the limit: 1-1 and draws is no note.
	finals = []*Match{mk(1, "x", "y", 1, 0), mk(2, "x", "y", 0, 1), mk(3, "x", "y", 1, 1), mk(4, "x", "y", 1, 1), mk(5, "x", "y", 1, 1)}
	a, b = RatedOnDay(finals, "x", day, defaultServerDay, 0), RatedOnDay(finals, "y", day, defaultServerDay, 0)
	if n := CapNote(a, b, "y", func(string) string { return "" }); n != "" {
		t.Fatal(n)
	}
	// Full, and each is behind in a different tier: no names.
	tm := func(id int64, sa, sb int, tier string) *Match {
		m := mk(id, "x", "y", sa, sb)
		m.Report.Outcome = tc(sa, sb, 0, tier)
		return m
	}
	finals = []*Match{tm(1, 1, 0, "S"), tm(2, 0, 1, "A"), tm(3, 1, 0, "B")}
	a = RatedOnDay(finals, "x", day, defaultServerDay, 0)
	if n := CapNote(a, DayCount{}, "y", func(string) string { return "N" }); !strings.Contains(n, "whoever won fewer of today's matches in that tier") {
		t.Fatal(n)
	}
	// Not full: no note.
	a = RatedOnDay(finals[:1], "x", day, defaultServerDay, 0)
	if n := CapNote(a, b, "y", func(string) string { return "" }); n != "" {
		t.Fatal(n)
	}
}

// Ideas review 1.1: wins in one tier don't buy free matches in another (tier laundering).
func TestBatch47ComebackPerTier(t *testing.T) {
	win := func(id int64, w, tier string, minute int) RatedInput {
		if w == "x" {
			return ri44(id, "x", "y", tc(1, 0, 0, tier), minute)
		}
		return ri44(id, "x", "y", tc(0, 1, 0, tier), minute)
	}
	// x farms S-tier wins; y "comes back" with no tier picked: not a comeback (y leads 0-0 there), so the cap holds.
	in := []RatedInput{win(1, "x", "S", 0), win(2, "x", "S", 20), win(3, "x", "S", 40), win(4, "y", "", 60), win(5, "x", "S", 80)}
	if got := ratedPattern(t, in); got != "RRRdd" {
		t.Fatal(got)
	}
	// The same comeback in S tier counts.
	in[3] = win(4, "y", "S", 60)
	if got := ratedPattern(t, in); got != "RRRRR" {
		t.Fatal(got)
	}
	// The note names the tier.
	day := defaultServerDay(t0)
	var finals []*Match
	for k := int64(1); k <= 3; k++ {
		finals = append(finals, &Match{ID: k, A: "x", B: "y", StartedAt: t0.Add(time.Duration(k) * time.Minute), Rated: true,
			Report: Report{State: StateFinal, Outcome: tc(1, 0, 0, "S")}})
	}
	a := RatedOnDay(finals, "x", day, defaultServerDay, 0)
	if n := CapNote(a, DayCount{}, "y", func(string) string { return "Y" }); !strings.Contains(n, "only a win by **Y** (S tier) or a draw") {
		t.Fatal(n)
	}
}

// Audit B4: a late result is checked in every 7-day window that contains its day.
func TestBatch47LateResultWeekly(t *testing.T) {
	var in []RatedInput
	for d := 1; d <= 5; d++ { // one x win a day on days 1-5, already posted as rated
		m := b47(int64(d), "x", d*1440)
		m.Frozen, m.FrozenRated = true, true
		in = append(in, m)
	}
	late := b47(9, "x", 0) // started on day 0, finalized now
	_, ds := Replay(append(in, late))
	if ds[9].Rated || ds[9].CapKind != CapPairWeek {
		t.Fatalf("%+v", ds[9])
	}
	// A comeback by y on day 0 still counts.
	late = b47(9, "y", 0)
	if _, ds = Replay(append(in, late)); !ds[9].Rated {
		t.Fatalf("%+v", ds[9])
	}
}

// Audit B6: a frozen capped match keeps the reason it was posted with.
func TestBatch47FrozenCapReason(t *testing.T) {
	m := b47(1, "x", 0)
	m.Frozen, m.FrozenCap = true, CapPlayer
	if _, ds := Replay([]RatedInput{m}); ds[1].Rated || ds[1].CapKind != CapPlayer {
		t.Fatalf("%+v", ds[1])
	}
}
