package main

import (
	"strings"
	"testing"
)

// Batch 43 (owner @totomam: "Let's overhaul the mod section ... Ease of use and understanding is key"; "Leave server
// stuff here between you and me, mods are only for moderation and basic troubleshooting").

// "New" means one thing: not established (rules42.go Established), on /profile and on the leaderboard (mark and
// legend), with the configured number of opponents.
func TestBatch43NewMarkFollowsEstablished(t *testing.T) {
	r := RatingRules{EstOpponents: 3}
	d := BoardData{Board: []*PlayerRating{{DiscordID: "a", Rating: 1500, Rated: 40, Opponents: 2}, {DiscordID: "b", Rating: 1490, Rated: 2, Opponents: 3}},
		Names: map[string]string{"a": "Ann", "b": "Bea"}, Days: 30, Rules: r}
	s := BoardText(d, BoardQuery{Sort: SortRating, Page: 1}, "")
	if !strings.Contains(s, "1. Ann · 1500 · 0–0–0 (new)\n") || strings.Contains(s, "Bea · 1490 · 0–0–0 (new)") ||
		!strings.Contains(s, "-# (new) = not yet rated vs 3 different players.") {
		t.Fatal(s)
	}
	for _, p := range d.Board {
		marked := strings.Contains(s, d.Names[p.DiscordID]+" · "+strings.Split(strings.SplitN(s, d.Names[p.DiscordID]+" · ", 2)[1], "\n")[0]) &&
			strings.Contains(strings.Split(strings.SplitN(s, d.Names[p.DiscordID]+" · ", 2)[1], "\n")[0], "(new)")
		if marked == r.EstablishedPlayer(p) {
			t.Fatalf("%s: mark %v, established %v", p.DiscordID, marked, r.EstablishedPlayer(p))
		}
		if (NewPlayerLine(p.Opponents, r.EstOpponents) != "") != !r.Established(p.Opponents) {
			t.Fatal("profile line disagrees for", p.DiscordID)
		}
	}
	// Without configured rules: the batch 42 defaults (5 opponents).
	d.Rules = RatingRules{}
	if s := BoardText(d, BoardQuery{Sort: SortRating, Page: 1}, ""); !strings.Contains(s, "not yet rated vs 5 different players") || !strings.Contains(s, "Bea · 1490 · 0–0–0 (new)") {
		t.Fatal(s)
	}
}
