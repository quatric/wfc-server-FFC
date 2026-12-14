package main

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"
)

// Batch 19 against the throwaway Postgres (FFCBOT_TEST_PG): the looking-for-battle board stays the channel's last
// message. The "is looking" ping post moves it; the new copy shows the current list, never pings, and later edits go
// to it.
func TestStickyBoardMovesAfterPingPostgres(t *testing.T) {
	b, _, _, s := bot17b(t)
	sd := newStickyDiscord()
	sd.routes["GET /guilds/"+testMain+"/roles"] = `[{"id":"pingrole","name":"Battle pings"}]`
	b.s.Client = &http.Client{Transport: sd}
	ctx := context.Background()
	clk := &stickyClock{t: time.Date(2026, 12, 12, 20, 0, 0, 0, time.UTC)}
	b.now = clk.now
	b.lfbSetOnline(7, true)

	b.onInteraction(b.s, slash(testMain, admin("9"), "setup", chanOpt("lfb_channel", "lfbch")))
	calls := sd.take()
	if p := callsTo(calls, "POST", "/channels/lfbch/messages"); len(p) != 1 || strings.Contains(sentText(calls), "/pins/") {
		t.Fatal(sentText(calls))
	}
	old, _ := s.Meta(ctx, "lfb_msg:"+testMain)
	if old == "" || old != sd.lastOf("lfbch") {
		t.Fatal(old)
	}
	// The board's own post doesn't mark the channel.
	clk.add(2 * time.Minute)
	b.stickyDue()
	if c := sd.take(); len(c) != 0 {
		t.Fatal(sentText(c))
	}

	// Player 111 starts looking: the board is edited, the role pinged in a separate post (which lands below the board).
	lfbJoin(b, testMain, member("111"), "5", "t:A") // batch 22: with a tier
	calls = sd.take()
	noDMs(t, calls)
	if len(callsTo(calls, "PATCH", "/channels/lfbch/messages/"+old)) != 1 || len(callsTo(calls, "POST", "/channels/lfbch/messages")) != 1 {
		t.Fatal(sentText(calls))
	}
	// batch 32: the role ping is a normal message (it must notify the role); the board moves below are silent.
	if ping := callsTo(calls, "POST", "/channels/lfbch/messages")[0].Body; strings.Contains(ping, `"flags"`) {
		t.Fatal("the role ping is silent:", ping)
	}
	clk.add(61 * time.Second)
	b.stickyDue()
	calls = sd.take()
	noDMs(t, calls)
	posts := callsTo(calls, "POST", "/channels/lfbch/messages")
	post, del := indexOf(calls, "POST", "/channels/lfbch/messages"), indexOf(calls, "DELETE", "/channels/lfbch/messages/"+old)
	if len(posts) != 1 || post < 0 || del < 0 || post > del {
		t.Fatal(sentText(calls))
	}
	body := posts[0].Body
	if !strings.Contains(body, `"flags":4096`) {
		t.Fatal("the board move isn't a silent message:", body)
	}
	for _, want := range []string{"1 player looking", "123456 789012", "7 online", "lfb:on", "lfb:ping", "wants: A tier"} {
		if !strings.Contains(body, want) {
			t.Fatal(want, body)
		}
	}
	if parse, users, roles, ok := allowed(t, body); !ok || len(parse)+len(users)+len(roles) != 0 || strings.Contains(body, "pingrole") {
		t.Fatal("the re-posted board may ping:", body)
	}
	if strings.Contains(sentText(calls), "/pins/") {
		t.Fatal("pinned", sentText(calls))
	}
	cur, _ := s.Meta(ctx, "lfb_msg:"+testMain)
	if cur == old || cur != sd.lastOf("lfbch") {
		t.Fatal(cur)
	}

	// Later changes edit the new copy in place (no post, no ping).
	b.onInteraction(b.s, button(testMain, member("111"), "lfb:off"))
	calls = sd.take()
	if e := callsTo(calls, "PATCH", "/channels/lfbch/messages/"+cur); len(e) != 1 || !strings.Contains(e[0].Body, "Nobody is looking") {
		t.Fatal(sentText(calls))
	}
	if len(callsTo(calls, "POST", "/channels/lfbch/messages")) != 0 {
		t.Fatal(sentText(calls))
	}
	b.lfbSetOnline(9, true)
	if e := callsTo(sd.take(), "PATCH", "/channels/lfbch/messages/"+cur); len(e) != 1 || !strings.Contains(e[0].Body, "9 online") {
		t.Fatal(e)
	}
	// Nothing else posted there: no move.
	clk.add(2 * time.Minute)
	b.stickyDue()
	if c := sd.take(); len(c) != 0 {
		t.Fatal(sentText(c))
	}
}

// The start-up check for the board (a member's message below it after a restart), with a failed delete: the new
// board is stored and edited, the old id kept for the next move.
func TestStickyBoardStartupFailedDeletePostgres(t *testing.T) {
	b, _, _, s := bot17b(t)
	sd := newStickyDiscord()
	b.s.Client = &http.Client{Transport: sd}
	ctx := context.Background()
	clk := &stickyClock{t: time.Date(2026, 12, 12, 20, 0, 0, 0, time.UTC)}
	b.now = clk.now
	cfg := *b.cfg()
	cfg.LFB.Pings = map[string]bool{testMain: false}
	b.cfgp.Store(&cfg)
	b.lfbSetOnline(3, true)
	b.onInteraction(b.s, slash(testMain, admin("9"), "setup", chanOpt("lfb_channel", "lfbch")))
	sd.take()
	old, _ := s.Meta(ctx, "lfb_msg:"+testMain)

	sd.memberPosts("lfbch", "999")
	sd.failDelete = true
	b.stickyLoop()
	calls := sd.take()
	if len(callsTo(calls, "POST", "/channels/lfbch/messages")) != 1 || len(callsTo(calls, "DELETE", "/channels/lfbch/messages/"+old)) != 1 {
		t.Fatal(sentText(calls))
	}
	cur, _ := s.Meta(ctx, "lfb_msg:"+testMain)
	if cur == old || cur != sd.lastOf("lfbch") {
		t.Fatal(cur)
	}
	if v, _ := s.Meta(ctx, metaStickyOld+"lfbch"); v != old {
		t.Fatal(v)
	}
	b.lfbSetOnline(4, true)
	if e := callsTo(sd.take(), "PATCH", "/channels/lfbch/messages/"+cur); len(e) != 1 || !strings.Contains(e[0].Body, "4 online") {
		t.Fatal(e)
	}
}
