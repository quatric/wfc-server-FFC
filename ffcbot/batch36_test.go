package main

import (
	"net/http"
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

// setBanners: only these result-card banners uploaded (key -> emoji id), for one test.
func setBanners(t *testing.T, m map[string]string) {
	t.Helper()
	uiBannerSet.Store(&m)
	t.Cleanup(func() { uiBannerSet.Store(nil) })
}

// Batch 36 (B): a final win is a card: title "#7 · rated", the result and the rating line, the Win banner as the
// thumbnail when it is uploaded and none without it; a draw uses the Draw banner; the content is the head line
// (both mentions, so the same pings); open, disputed, voided, expired and didn't-finish posts stay text.
func TestBatch36ResultCard(t *testing.T) {
	m := &Match{ID: 7, A: "111", B: "222", StartedAt: t0, DurationS: 725, Rated: true, AfterA: 1512, AfterB: 1488, DeltaA: 12, DeltaB: -12,
		Report: Report{State: StateFinal, Outcome: sc(3, 2, 0)}}
	content, card := BattlePost(m, "Nate", "Tyra")
	if content != battleHead(m) || !strings.Contains(content, "**<@111> vs <@222>**") || strings.Contains(content, "won") || card == nil {
		t.Fatal(content, card)
	}
	if card.Title != "#7 · rated" || card.Description != "<@111> won **3–2** vs <@222>\nNate 1512 ↑12 · Tyra 1488 ↓12" || card.Thumbnail != nil {
		t.Fatalf("%q %q %v", card.Title, card.Description, card.Thumbnail)
	}
	setBanners(t, map[string]string{"card_win": "501", "card_draw": "502"})
	setUIIcons(t, map[string]string{"ui_up": "<:ffc_ui_up:61>", "ui_down": "<:ffc_ui_down:62>"})
	_, card = BattlePost(m, "Nate", "Tyra")
	if card.Thumbnail == nil || card.Thumbnail.URL != "https://cdn.discordapp.com/emojis/501.png" ||
		!strings.HasSuffix(card.Description, "\nNate 1512 <:ffc_ui_up:61>12 · Tyra 1488 <:ffc_ui_down:62>12") {
		t.Fatal(card.Thumbnail, card.Description)
	}
	// B won: B's side first.
	m.Report.Outcome, m.AfterA, m.AfterB, m.DeltaA, m.DeltaB = sc(1, 3, 1), 1490, 1510, -10, 10
	if _, card = BattlePost(m, "Nate", "**Ty**"); !strings.HasPrefix(card.Description, "<@222> won **3–1** vs <@111> (1 draw)\n\\*\\*Ty\\*\\* 1510 ") ||
		card.Thumbnail.URL != "https://cdn.discordapp.com/emojis/501.png" {
		t.Fatal(card.Description)
	}
	// A draw: the Draw banner.
	m.Report.Outcome, m.DeltaA, m.DeltaB = sc(2, 2, 0), 0, 0
	if _, card = BattlePost(m, "Nate", "Tyra"); card.Thumbnail == nil || card.Thumbnail.URL != "https://cdn.discordapp.com/emojis/502.png" ||
		!strings.HasPrefix(card.Description, "<@111> drew **2–2** vs <@222>\n") || !strings.Contains(card.Description, "±0") {
		t.Fatal(card.Thumbnail, card.Description)
	}
	setBanners(t, map[string]string{"card_win": "501"}) // no Draw banner uploaded: no thumbnail
	if _, card = BattlePost(m, "Nate", "Tyra"); card.Thumbnail != nil {
		t.Fatal(card.Thumbnail)
	}
	// Not rated: why, in words; the modded ROM's Dispute line stays on the card.
	m.Rated, m.TID, m.TRated = false, 3, false
	m.Report.Outcome, m.Report.FinalBy, m.Report.FinalAt = sc(2, 0, 0), FinalByModded, t0
	if _, card = BattlePost(m, "Nate", "Tyra"); card.Title != "#7 · tournament" || !strings.Contains(card.Description, "Tournament match: ratings don't change.") ||
		!strings.Contains(card.Description, "Select **Dispute** by") {
		t.Fatal(card.Title, card.Description)
	}
	// Text states: no card.
	for _, r := range []Report{{State: StatePending}, {State: StateDisputed}, {State: StateVoid}, {State: StateExpired}, {State: StateFinal, Outcome: ClaimDNF}} {
		m.Report = r
		if content, card := BattlePost(m, "Nate", "Tyra"); card != nil || content != BattleText(m) {
			t.Fatal(r.State, card)
		}
	}
	if len(postEmbeds(nil)) != 0 || postEmbeds(nil) == nil {
		t.Fatal("an edit without a card must clear the embeds")
	}
}

// Batch 36 (red team): forget_me unlinks as the player (mod=false: only while each link is still theirs), not with a
// mod's any-owner unlink.
func TestBatch36ForgetMeOwnUnlink(t *testing.T) {
	_ = captureLog(t)
	api := &b31API{profiles: `{"profiles":[` + b31Profile("1000000004", "Toto", "123456789012") + `]}`,
		fail: map[uint32]func(http.ResponseWriter){1000000004: answer(500, `{"error":"database_error"}`)}}
	b, fd := b31Bot(t, api)
	b.onInteraction(b.s, b31Prompt(testMain, member(b31Owner), "forget:"+b31Owner+":yes"))
	fd.take()
	got := api.got()
	if len(got) != 1 || got[0]["mod"] != false || got[0]["discord_id"] != b31Owner {
		t.Fatal(got)
	}
}
