package main

import (
	"context"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/bwmarrin/discordgo"
)

// Batch 29 database tests (FFCBOT_TEST_PG): /mod setup consolidate moves a nine-channel server to #start-here,
// #battles and #mod; the mod dashboard stays the last message of #mod; one sticky message per channel.

var ccxID = regexp.MustCompile(`ccx:(go|no):[0-9]+:[0-9]+`)

func TestBatch29ConsolidatePostgres(t *testing.T) {
	j := captureJournal(t) // batch 43: owner actions are journal lines
	b, fg, _, s := bot18(t)
	ctx := context.Background()
	// The old layout: every setting on its own channel (battle "battles" and log "modlog" come from the config).
	if err := s.SetGuildChannels(ctx, GuildSettings{GuildID: testMain, LinksChannel: "L", LeaderboardChannel: "LB", TournamentChannel: "T",
		ModQueueChannel: "MQ"}, "9"); err != nil {
		t.Fatal(err)
	}
	b.reloadGuilds(ctx)
	for k, v := range map[string]string{"status_channel:": "ST", "status_msg:": "STM", metaLiveChannel: "LIVE", metaLiveMsg: "LIVEM",
		metaPanelChannel: "L", metaPanelMsg: "PM", "dashboard_channel:": "DASH", "lfb_channel:": "LFB"} {
		if err := s.SetMeta(ctx, k+testMain, v); err != nil {
			t.Fatal(err)
		}
	}
	// Members can't; the preview is private and lists the moves and the old channels.
	b.onInteraction(b.s, slash(testMain, member("9"), "admin", groupOpt("setup", subOpt("consolidate"))))
	if out := sentText(fg.take()); !strings.Contains(out, OwnerAdminText) {
		t.Fatal(out)
	}
	b.onInteraction(b.s, slash(testMain, admin("9"), "admin", groupOpt("setup", subOpt("consolidate"))))
	calls := fg.take()
	out := unesc29(sentText(calls))
	for _, w := range []string{`"flags":64`, "Move this server to 3 channels?", "#start-here", "#battles", "#mod", "<#LB>",
		"<#ST>", "I never delete channels"} {
		if !strings.Contains(out, w) {
			t.Fatal(w, out)
		}
	}
	goID := ""
	for _, id := range ccxID.FindAllString(out, -1) {
		if strings.HasPrefix(id, "ccx:go:") {
			goID = id
		}
	}
	if goID == "" || len(fg.made()) != 0 {
		t.Fatal(out)
	}
	b.onInteraction(b.s, button(testMain, admin("8"), goID))
	if out := sentText(fg.take()); !strings.Contains(out, "isn't yours") {
		t.Fatal(out)
	}
	b.onInteraction(b.s, button(testMain, admin("9"), goID))
	calls = fg.take()
	noDMs(t, calls)
	var names []string
	for _, c := range fg.made() {
		names = append(names, c.Name)
	}
	if strings.Join(names, ",") != "FFC BOT,start-here,battles,mod" {
		t.Fatal(names)
	}
	start, battles, mod := fg.byName("start-here").ID, fg.byName("battles").ID, fg.byName("mod").ID
	g := b.guild(testMain)
	if g.LinksChannel != battles || g.BattleChannel != battles || g.LeaderboardChannel != battles || g.TournamentChannel != battles ||
		g.ModQueueChannel != mod || g.LogChannel != mod {
		t.Fatalf("%+v", g)
	}
	for key, want := range map[string]string{metaPanelChannel: start, "lfb_channel:": battles, "dashboard_channel:": mod,
		"status_channel:": "", metaLiveChannel: ""} {
		if v, _ := s.Meta(ctx, key+testMain); v != want {
			t.Fatalf("%s = %q, want %q", key, v, want)
		}
	}
	if countCalls(calls, "DELETE", "/channels/ST/messages/STM") != 1 || countCalls(calls, "DELETE", "/channels/LIVE/messages/LIVEM") != 1 ||
		countCalls(calls, "DELETE", "/channels/L/messages/PM") != 1 {
		t.Fatal("old status, live board or panel left", sentText(calls))
	}
	if countCalls(calls, "POST", "/channels/"+start+"/messages") != 1 || countCalls(calls, "POST", "/channels/"+battles+"/messages") < 1 {
		t.Fatal("panel or board not posted", sentText(calls))
	}
	waitMeta18(t, s, "dashboard_msg:"+testMain)
	final := unesc29(sentText(callsTo(calls, "PATCH", "/webhooks/app/tok2/messages/@original")))
	for _, w := range []string{"Moved.", "You can delete the old channels now", "<#L>", "<#LB>", "<#T>", "<#MQ>",
		"<#modlog>", "<#ST>", "<#LIVE>", "<#DASH>", "<#LFB>", "I never delete channels"} {
		if !strings.Contains(final, w) {
			t.Fatal(w, final)
		}
	}
	for _, c := range calls {
		if c.Method == "DELETE" && !strings.Contains(c.Path, "/messages/") {
			t.Fatal("a channel was deleted:", c.Path)
		}
	}
	if strings.Contains(sentText(callsTo(calls, "POST", "/channels/"+mod+"/messages")), "consolidate") || !strings.Contains(j.String(), "ran /admin setup consolidate") {
		t.Fatal("batch 43: the journal, not the mod log in #mod", sentText(calls))
	}
	for _, c := range calls {
		if c.Method == "POST" && strings.HasSuffix(c.Path, "/messages") {
			if parse, users, roles, ok := allowed(t, c.Body); ok && (len(parse) > 0 || len(users) > 0 || len(roles) > 0) {
				t.Fatal("ping:", c)
			}
		}
	}
	// Again, with the three channels there: reused, nothing created, no old channel left to list.
	fg.channels = `[{"id":"` + fg.byName("FFC BOT").ID + `","name":"FFC BOT","type":4},{"id":"` + start + `","name":"start-here","type":0,"parent_id":"` +
		fg.byName("FFC BOT").ID + `"},{"id":"` + battles + `","name":"battles","type":0,"parent_id":"` + fg.byName("FFC BOT").ID +
		`"},{"id":"` + mod + `","name":"mod","type":0,"parent_id":"` + fg.byName("FFC BOT").ID + `"}]`
	// Batch 52 (bot audit UX-11): a reused #mod that everyone can see is refused, nothing changed.
	fg.take()
	b.onInteraction(b.s, slash(testMain, admin("9"), "admin", groupOpt("setup", subOpt("consolidate"))))
	goID = ""
	for _, id := range ccxID.FindAllString(sentText(fg.take()), -1) {
		if strings.HasPrefix(id, "ccx:go:") {
			goID = id
		}
	}
	b.onInteraction(b.s, button(testMain, admin("9"), goID))
	if final = unesc29(sentText(callsTo(fg.take(), "PATCH", "/webhooks/app/tok2/messages/@original"))); !strings.Contains(final, "can be seen by everyone") {
		t.Fatal(final)
	}
	fg.channels = strings.Replace(fg.channels, `"name":"mod","type":0,`,
		`"name":"mod","type":0,"permission_overwrites":[{"id":"`+testMain+`","type":0,"allow":"0","deny":"1024"}],`, 1)
	fg.take()
	b.onInteraction(b.s, slash(testMain, admin("9"), "admin", groupOpt("setup", subOpt("consolidate"))))
	goID = ""
	for _, id := range ccxID.FindAllString(sentText(fg.take()), -1) {
		if strings.HasPrefix(id, "ccx:go:") {
			goID = id
		}
	}
	b.onInteraction(b.s, button(testMain, admin("9"), goID))
	final = unesc29(sentText(callsTo(fg.take(), "PATCH", "/webhooks/app/tok2/messages/@original")))
	if len(fg.made()) != 4 || !strings.Contains(final, "Moved.") || strings.Contains(final, "delete the old channels") {
		t.Fatal(len(fg.made()), final)
	}
}

// The mod dashboard is the sticky message of #mod: a dispute or mod-log post there moves it to the bottom; the panel,
// the board and the dashboard each hold their own channel.
func TestBatch29DashboardStickyPostgres(t *testing.T) {
	b, _, _, s := bot17b(t)
	sd := newStickyDiscord()
	b.s.Client = &http.Client{Transport: sd}
	ctx := context.Background()
	clk := &stickyClock{t: time.Date(2026, 12, 12, 20, 0, 0, 0, time.UTC)}
	b.now = clk.now
	t.Cleanup(func() { b.dash.run.Lock(); b.dash.run.Unlock() })
	b.dash.run.Lock()
	if msg := b.setupDashboard(b.guild(testMain), "modch"); msg != "" {
		t.Fatal(msg)
	}
	b.dash.run.Unlock()
	waitMeta18(t, s, "dashboard_msg:"+testMain)
	b.dash.run.Lock() // the background refresh is done
	b.dash.run.Unlock()
	old, _ := s.Meta(ctx, "dashboard_msg:"+testMain)
	if old != sd.lastOf("modch") {
		t.Fatal(old, sd.lastOf("modch"))
	}
	_ = s.SetMeta(ctx, "lfb_channel:"+testMain, "battlesch")
	_ = s.SetMeta(ctx, "lfb_msg:"+testMain, "B1")
	refs := b.stickyRefs(ctx, "")
	per := map[string]int{}
	for _, r := range refs {
		if r.guildID == testMain {
			per[r.channel]++
		}
	}
	if per["modch"] != 1 || per["battlesch"] != 1 {
		t.Fatal(per)
	}
	sd.take()
	// A mod-log line in #mod: the dashboard moves after the quiet time.
	if _, err := b.postMessage("modch", &discordgo.MessageSend{Content: "x mod log line", AllowedMentions: noMentions()}); err != nil {
		t.Fatal(err)
	}
	clk.add(61 * time.Second)
	b.stickyDue()
	calls := sd.take()
	posts := callsTo(calls, "POST", "/channels/modch/messages")
	del := indexOf(calls, "DELETE", "/channels/modch/messages/"+old)
	if len(posts) != 2 || del < 0 || indexOf(calls, "GET", "/channels/modch") > del {
		t.Fatal(sentText(calls))
	}
	cur, _ := s.Meta(ctx, "dashboard_msg:"+testMain)
	// Batch 52 (bot audit UX-8): the moved dashboard has no "Updated" line (batch 43 dropped it).
	if cur == old || cur != sd.lastOf("modch") || strings.Contains(callsTo(calls, "POST", "/channels/modch/messages")[1].Body, "Updated") {
		t.Fatal(cur, old, sd.lastOf("modch"), sentText(calls))
	}
	// Already last: nothing moves.
	clk.add(2 * time.Minute)
	b.stickyMove(ctx, "modch", clk.now())
	if c := callsTo(sd.take(), "POST", "/channels/modch/messages"); len(c) != 0 {
		t.Fatal(sentText(c))
	}
}

// unesc29: Discord's JSON escapes of < > & undone.
func unesc29(s string) string {
	return strings.NewReplacer(`\u003c`, "<", `\u003e`, ">", `\u0026`, "&").Replace(s)
}
