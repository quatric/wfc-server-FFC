package main

import (
	"context"
	"strings"
	"testing"
	"time"
)

// Batch 31 against the throwaway Postgres (FFCBOT_TEST_PG).

// More stats for a player without a rival asks Discord for no member or user with an empty id (on Discord,
// "GET /guilds/{g}/members/" is List Members, a privileged-intent call).
func TestBatch31MoreStatsNoRivalLookupPostgres(t *testing.T) {
	b, fd, fs, _ := dbBot(t)
	fs.answers["/api/ffc/bot/playtime"] = answer(200, `{"all":{},"last_7_days":{},"days":{}}`)
	b.onInteraction(b.s, button(testMain, member("111"), morePrefix+"111"))
	calls := fd.take()
	out := sentText(calls)
	if !strings.Contains(out, "In-game names: Nate") {
		t.Fatal(out)
	}
	for _, c := range calls {
		if strings.HasSuffix(c.Path, "/members/") || strings.HasSuffix(c.Path, "/users/") {
			t.Fatal("lookup with an empty id:", out)
		}
	}
}

// Send to mods and the forget_me confirm update their private prompt in place (UpdateMessage): no live buttons
// left, no followup.
func TestBatch31PromptsUpdatedInPlacePostgres(t *testing.T) {
	b, fd, fs, s := dbBot(t)
	ctx := context.Background()
	b.cfgp.Store(&Config{Guilds: []GuildConfig{{GuildID: testMain, Main: true, ModRole: testModRole, LogChannel: testModLog,
		BattleChannel: "battles", ModQueueChannel: "mq"}}})
	now := time.Now()
	m := &Match{ID: 31, A: "111", B: "222", APID: 1, BPID: 2, StartedAt: now.Add(-time.Hour), EndedAt: now.Add(-50 * time.Minute), DurationS: 600}
	m.Report = Report{EndedAt: m.EndedAt, State: StatePending}
	_, _ = s.InsertMatch(ctx, m)
	_ = s.AddPost(ctx, Post{MatchID: 31, GuildID: testMain, Kind: "battle", ChannelID: "battles", MessageID: "p31"})
	b.onInteraction(b.s, modalSubmit(testMain, member("111"), 31, "3", "2", ""))
	b.onInteraction(b.s, modalSubmit(testMain, member("222"), 31, "3", "2", ""))
	fd.take()
	b.onInteraction(b.s, b31Prompt(testMain, member("222"), "rep:31:mods"))
	calls := fd.take()
	checkUpdatedInPlace(t, calls, "Sent to the mods.", false)
	if got, _ := s.Match(ctx, 31); got.Report.State != StateDisputed || len(callsTo(calls, "POST", "/channels/mq/messages")) != 1 {
		t.Fatal(got.Report.State, sentText(calls))
	}
	// Pressed again (an old copy of the prompt): told it is decided.
	b.onInteraction(b.s, b31Prompt(testMain, member("222"), "rep:31:mods"))
	if out := sentText(fd.take()); !strings.Contains(out, "already decided") {
		t.Fatal(out)
	}

	// forget_me, all the way.
	const gone = "731900000000000222"
	fs.answers["/api/ffc/bot/profiles"] = answer(200, `{"profiles":[{"profile_id":9,"discord_id":"`+gone+`","name":"Gone","friend_code":"123456789012"}]}`)
	fs.answers["/api/ffc/bot/unlink"] = answer(200, `{"unlinked":true}`)
	b.onInteraction(b.s, b31Prompt(testMain, member(gone), "forget:"+gone+":yes"))
	calls = fd.take()
	checkUpdatedInPlace(t, calls, "Done: your games are unlinked", false)
}
