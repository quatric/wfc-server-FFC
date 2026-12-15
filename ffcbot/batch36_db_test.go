package main

import (
	"context"
	"reflect"
	"strings"
	"testing"
)

// Batch 36 (B) against the throwaway Postgres: a battle that is final when posted (modded ROM) goes out with its
// result card; the pings are the same as before (each player in their home server only, from the head line); a
// match made final by the players' answers gets the card on the edit; a void afterwards removes it.
func TestBatch36ResultCardPostsPostgres(t *testing.T) {
	b, g, fs, s := b21Bot(t)
	ctx := context.Background()
	if err := s.SetHome(ctx, "111", testOff, HomeFromUser); err != nil {
		t.Fatal(err)
	}
	setBanners(t, map[string]string{"card_win": "501", "card_draw": "502"})
	win := `{"results":[{"id":1,"pid_a":5,"pid_b":6,"winner_pid":5},{"id":2,"pid_a":5,"pid_b":6,"winner_pid":5}]}`
	draw := `{"results":[{"id":3,"pid_a":5,"pid_b":6,"draw":true}]}`

	g.take()
	fs.answers["/api/ffc/bot/results"] = answer(200, win)
	record21(t, b, 931, "111", "222")
	calls := g.calls21()
	if got := battlePings(t, calls, "battles", "offb"); !reflect.DeepEqual(got, map[string][]string{"battles": {"222"}, "offb": {"111"}}) {
		t.Fatalf("pings changed: %v", got)
	}
	for _, ch := range []string{"battles", "offb"} {
		cs := callsTo(calls, "POST", "/channels/"+ch+"/messages")
		if len(cs) != 1 {
			t.Fatal(ch, len(cs))
		}
		body := cs[0].Body
		if !strings.Contains(body, `"content":"**<@111> vs <@222>**`) || !strings.Contains(body, `"title":"#931 · rated"`) ||
			!strings.Contains(body, `<@111> won **2–0** vs <@222>\n<@111> 1020 ↑20 · <@222> 980 ↓20\nScore filled in by your games.`) || !strings.Contains(body, `"thumbnail":{"url":"https://cdn.discordapp.com/emojis/501.png"`) {
			t.Fatal(body)
		}
	}

	// The Draw banner for a draw.
	fs.answers["/api/ffc/bot/results"] = answer(200, draw)
	record21(t, b, 932, "111", "222")
	for _, c := range callsTo(g.calls21(), "POST", "/channels/battles/messages") {
		if !strings.Contains(c.Body, `drew **0–0** vs <@222> (1 draw)`) || !strings.Contains(c.Body, "/emojis/502.png") {
			t.Fatal(c.Body)
		}
	}

	// No banner uploaded: the card without a thumbnail.
	uiBannerSet.Store(nil)
	fs.answers["/api/ffc/bot/results"] = answer(200, win)
	record21(t, b, 933, "111", "222")
	for _, c := range callsTo(g.calls21(), "POST", "/channels/battles/messages") {
		if !strings.Contains(c.Body, `"embeds":[{`) || strings.Contains(c.Body, "thumbnail") {
			t.Fatal(c.Body)
		}
	}

	// Reported by the players: posted as text, the card comes with the edit that makes it final.
	setBanners(t, map[string]string{"card_win": "501", "card_draw": "502"})
	fs.answers["/api/ffc/bot/results"] = answer(200, `{"results":[]}`)
	record21(t, b, 934, "111", "222")
	for _, c := range callsTo(g.calls21(), "POST", "/channels/battles/messages") {
		if strings.Contains(c.Body, `"embeds":[{`) {
			t.Fatal("a pending post has no card", c.Body)
		}
	}
	b.onInteraction(b.s, modalSubmit(testMain, member("111"), 934, "2", "1", ""))
	b.onInteraction(b.s, modalSubmit(testMain, member("222"), 934, "1", "2", ""))
	m, err := s.Match(ctx, 934)
	if err != nil || m.Report.State != StateFinal {
		t.Fatal(err, m.Report.State)
	}
	edited := false
	for _, c := range g.calls21() {
		if c.Method == "PATCH" && strings.Contains(c.Body, `<@111> won **2–1** vs <@222>`) {
			edited = true
			if !strings.Contains(c.Body, "/emojis/501.png") || !strings.Contains(c.Body, `"allowed_mentions":{"parse":[],`) {
				t.Fatal(c.Body)
			}
		}
	}
	if !edited {
		t.Fatal("no edit with the card")
	}
	// A void removes the card again (text state).
	m.Report.State, m.Report.VoidedBy = StateVoid, "4242"
	b.render(ctx, m)
	voided := 0
	for _, c := range g.calls21() {
		if c.Method == "PATCH" && strings.Contains(c.Body, "cancelled by a mod") {
			voided++
			if !strings.Contains(c.Body, `"embeds":[]`) {
				t.Fatal(c.Body)
			}
		}
	}
	if voided == 0 {
		t.Fatal("no edit after the void")
	}
}
