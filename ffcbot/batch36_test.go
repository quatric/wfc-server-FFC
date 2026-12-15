package main

import (
	"strings"
	"testing"
)

// Batch 36 (A3): the Agree buttons carry the plain check mark in the label (no button emoji) and stay within
// Discord's 80 characters with the longest names and claims.
func TestBatch36AgreeLabelCheck(t *testing.T) {
	n := strings.Repeat("N", 40)
	for _, both := range []bool{false, true} {
		l := AgreeLabel(sc(99, 98, 97), n, n, n, both)
		if !strings.HasPrefix(l, "✓ Agree") || len([]rune(l)) > 80 {
			t.Fatalf("%d %q", len([]rune(l)), l)
		}
	}
	if l := AgreeLabel(ClaimDNF, "Nate", "Tyra", "Tyra", true); l != "✓ Agree with Tyra: didn't finish" {
		t.Fatal(l)
	}
}

// Batch 36 (A4): "(new)" on the leaderboard (and its legend) and the profile's Provisional line become the game's
// NEW icon when it is uploaded; without it the words stay.
func TestBatch36NewMark(t *testing.T) {
	d := BoardData{Board: []*PlayerRating{{DiscordID: "p1", Rating: 1500, Rated: 3}, {DiscordID: "p2", Rating: 1490, Rated: 20}},
		Names: map[string]string{"p1": "Nate", "p2": "Tyra"}, Days: 30}
	s := BoardText(d, BoardQuery{Sort: SortRating, Page: 1}, "")
	if !strings.Contains(s, "1. Nate · 1500 · 0–0–0 (new)\n") || !strings.Contains(s, "-# (new) = under 10 rated matches") || strings.Contains(s, "Tyra · 1490 · 0–0–0 (new)") {
		t.Fatal(s)
	}
	c := ProfileCard{Name: "Nate", Level: 1, PlaytimeOK: true, Rating: 1500, Rated: 3}
	if h := c.Headline(); !strings.Contains(h, "\nProvisional (3/10 matches)") {
		t.Fatal(h)
	}
	setUIIcons(t, map[string]string{"ui_new": "<:ffc_ui_new:55>"})
	s = BoardText(d, BoardQuery{Sort: SortRating, Page: 1}, "")
	if !strings.Contains(s, "1. Nate · 1500 · 0–0–0 <:ffc_ui_new:55>\n") || !strings.Contains(s, "-# <:ffc_ui_new:55> = under 10 rated matches") || strings.Contains(s, "(new)") {
		t.Fatal(s)
	}
	if h := c.Headline(); !strings.Contains(h, "\n<:ffc_ui_new:55> Provisional (3/10 matches)") {
		t.Fatal(h)
	}
}

// Batch 36 (A5): the Win, Draw and Lose banners are no inline icons any more (the result card's thumbnail instead).
func TestBatch36NoInlineBanners(t *testing.T) {
	for _, k := range uiIconKeys {
		if k == "ui_win" || k == "ui_draw" || k == "ui_lose" {
			t.Fatal(k)
		}
	}
	setUIIcons(t, map[string]string{"ui_win": "<:ffc_ui_win:1>", "ui_draw": "<:ffc_ui_draw:2>"})
	m := &Match{ID: 7, A: "111", B: "222", Rated: true, Report: Report{State: StateFinal, Outcome: sc(3, 2, 0)}}
	if s := FinalLine(m, Score{A: 3, B: 2}) + FinalLine(m, Score{A: 2, B: 2}); strings.Contains(s, "<:") {
		t.Fatal(s)
	}
}
