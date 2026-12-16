package main

import (
	"sort"
	"time"
)

// Batch 47 (owner @totomam, 2026-12-16): pair caps of 3 a server day (PairDailyRated, unchanged) and 5 in 7 server
// days (DefaultPairWeeklyRated, was 8), and a comeback lowers the counter: "if one wins and then the other wins that
// brings the counter down"; draws don't count against the limits ("don't count draws against the 3 limit"). Farming with a second account only works when the same side keeps winning, so a back-and-forth
// rivalry keeps counting and a one-sided streak stops.
//
// The pair counter of a window (the server day, or the 7 server days) is a fold over the pair's rated matches in it,
// in start order: a win by the player with fewer wins against the other in that window so far, in the same tier
// ("" = no tier is a tier of its own here, so wins in one tier can't buy free matches in another), a comeback, takes
// the counter down by 1 (never below 0); any other win (by the leader, or with wins level) adds 1; a draw changes
// nothing. A win is held back by a full window (counter >= cap) unless it is a comeback in that window; a comeback or
// a draw always counts for rating. The per-player cap (PlayerDailyRated) is unchanged and has no comeback rule.
//
// The weekly cap is checked in every 7-day window that contains the match's day (audit B4: a result finalized late
// or out of order could otherwise go over the cap in a window ending after its day). Frozen rated matches (elo.go)
// are in the pair's list from the start, whatever their order, so a late result is checked against them.

// pairEvent: one rated match of a pair. Winner/Loser: Discord ids ("" for both when drawn).
type pairEvent struct {
	At            time.Time
	ID            int64
	Day           string
	Winner, Loser string
	Tier          string // the match's format tier ("" = none)
}

// pairWindow: the counter and the wins per player of a pair's rated matches on the given days.
type pairWindow struct {
	Count int
	Wins  map[string]int
}

func foldPair(evs []pairEvent, days map[string]bool) pairWindow {
	in := make([]pairEvent, 0, len(evs))
	for _, e := range evs {
		if days[e.Day] {
			in = append(in, e)
		}
	}
	sort.Slice(in, func(i, j int) bool {
		if !in[i].At.Equal(in[j].At) {
			return in[i].At.Before(in[j].At)
		}
		return in[i].ID < in[j].ID
	})
	w := pairWindow{Wins: map[string]int{}}
	for _, e := range in {
		switch {
		case e.Winner == "": // a draw: no change
		case w.comeback(e.Winner, e.Loser, e.Tier):
			if w.Count > 0 {
				w.Count--
			}
		default:
			w.Count++
		}
		if e.Winner != "" {
			w.Wins[e.Winner+"|"+e.Tier]++
		}
	}
	return w
}

// comeback: a win by the player behind in this window, in this tier ("" winner = a draw, never one).
func (w pairWindow) comeback(winner, loser, tier string) bool {
	return winner != "" && w.Wins[winner+"|"+tier] < w.Wins[loser+"|"+tier]
}

func daySet(days ...string) map[string]bool {
	m := map[string]bool{}
	for _, d := range days {
		m[d] = true
	}
	return m
}

// pairWindows: the pair's window for server day `day`, and its 7-day windows that contain `day` (the one ending
// with it first, then those ending 1..6 days later).
func pairWindows(evs []pairEvent, day string) (dayW pairWindow, weekWs []pairWindow) {
	dayW = foldPair(evs, daySet(day))
	for _, end := range daysFrom(day, 7) {
		weekWs = append(weekWs, foldPair(evs, daySet(weekDays(end)...)))
	}
	return dayW, weekWs
}

// daysFrom: day and the n-1 server days after it.
func daysFrom(day string, n int) []string {
	t, err := time.Parse("2006-01-02", day)
	if err != nil {
		return []string{day}
	}
	out := make([]string, n)
	for i := range out {
		out[i] = t.AddDate(0, 0, i).Format("2006-01-02")
	}
	return out
}

// pairCapKind: the pair cap that holds back a match with this result ("" = none; never a draw). weekly: the weekly
// cap (0 = none).
func pairCapKind(dayW pairWindow, weekWs []pairWindow, weekly int, winner, loser, tier string) string {
	if winner == "" {
		return ""
	}
	if dayW.Count >= PairDailyRated && !dayW.comeback(winner, loser, tier) {
		return CapPair
	}
	for _, w := range weekWs {
		if weekly > 0 && w.Count >= weekly && !w.comeback(winner, loser, tier) {
			return CapPairWeek
		}
	}
	return ""
}

// winnerLoser: the session's winner and loser ids ("", "" when drawn).
func winnerLoser(m RatedInput, sa float64) (string, string) {
	switch {
	case sa > 0.5:
		return m.A, m.B
	case sa < 0.5:
		return m.B, m.A
	}
	return "", ""
}

// pairTier: the tier key of the comeback rule (an unknown tier counts as none, like the replay's tier ratings).
func pairTier(t string) string {
	if ValidFormatTier(t) {
		return t
	}
	return ""
}
