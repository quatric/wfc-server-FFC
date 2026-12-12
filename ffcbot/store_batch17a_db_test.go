package main

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/bwmarrin/discordgo"
)

// Batch 17a database tests (FFCBOT_TEST_PG, a THROWAWAY database: its tables are wiped).

// b17Match stores a pending match a vs b that ended a minute ago.
func b17Match(t *testing.T, s *Store, id int64, a, b string, at time.Time) *Match {
	t.Helper()
	m := &Match{ID: id, A: a, B: b, APID: 1, BPID: 2, StartedAt: at, EndedAt: at.Add(10 * time.Minute), DurationS: 600}
	m.Report = Report{EndedAt: m.EndedAt, State: StatePending}
	if _, err := s.InsertMatch(context.Background(), m); err != nil {
		t.Fatal(err)
	}
	return m
}

// Item 3: Report score opens the who-won card; a pick is saved, the card offers battle counts; the other player's
// pick for the same winner takes the first answer and the result counts. Tournament sets get the form at once.
func TestWhoWonFlowPostgres(t *testing.T) {
	b, fd, _, s := dbBot(t)
	ctx := context.Background()
	now := time.Now()
	b17Match(t, s, 41, "111", "222", now.Add(-time.Hour))
	b.onInteraction(b.s, button(testMain, member("111"), "rep:41:score"))
	if out := sentText(fd.take()); !strings.Contains(out, `"type":4`) || !strings.Contains(out, "ux:q:41:won") || !strings.Contains(out, `"flags":64`) {
		t.Fatal(out)
	}
	b.onInteraction(b.s, button(testMain, member("333"), "ux:q:41:won"))
	if out := sentText(fd.take()); !strings.Contains(out, "isn't your match") {
		t.Fatal(out)
	}
	b.onInteraction(b.s, button(testMain, member("111"), "ux:q:41:won"))
	out := sentText(fd.take())
	if !strings.Contains(out, "Saved: you won.") || !strings.Contains(out, "ux:q:41:counts") {
		t.Fatal(out)
	}
	if got, _ := s.Match(ctx, 41); got.Report.ClaimA != sc(1, 0, 0) || got.Report.State != StateWaiting {
		t.Fatalf("%+v", got.Report)
	}
	// Add battle counts: the usual form, prefilled from the pick.
	b.onInteraction(b.s, button(testMain, member("111"), "ux:q:41:counts"))
	if out := sentText(fd.take()); !strings.Contains(out, `"type":9`) || !strings.Contains(out, "score:41") {
		t.Fatal(out)
	}
	b.onInteraction(b.s, modalSubmit(testMain, member("111"), 41, "3", "1", ""))
	fd.take()
	// The other player says they lost: that takes 111's counts, the result counts at once.
	b.onInteraction(b.s, button(testMain, member("222"), "ux:q:41:lost"))
	out = sentText(fd.take())
	if !strings.Contains(out, "the same as") || !strings.Contains(out, "result counts now") || strings.Contains(out, "ux:q:41:counts") {
		t.Fatal(out)
	}
	if got, _ := s.Match(ctx, 41); got.Report.State != StateFinal || got.Report.Outcome != sc(3, 1, 0) || !got.Rated {
		t.Fatalf("%+v", got)
	}
	// Didn't finish from the card; a decided match refuses.
	b17Match(t, s, 42, "111", "222", now.Add(-time.Hour))
	b.onInteraction(b.s, button(testMain, member("222"), "ux:q:42:dnf"))
	if out := sentText(fd.take()); !strings.Contains(out, "didn't finish") {
		t.Fatal(out)
	}
	b.onInteraction(b.s, button(testMain, member("111"), "ux:q:41:won"))
	if out := sentText(fd.take()); !strings.Contains(out, "already decided") {
		t.Fatal(out)
	}
	// A tournament set's session: the form at once.
	m := b17Match(t, s, 43, "111", "222", now.Add(-time.Hour))
	m.TID, m.TKey = 5, 1
	if _, err := s.pool.Exec(ctx, `UPDATE matches SET t_id = 5, t_key = 1 WHERE id = 43`); err != nil {
		t.Fatal(err)
	}
	b.onInteraction(b.s, button(testMain, member("111"), "rep:43:score"))
	if out := sentText(fd.take()); !strings.Contains(out, `"type":9`) || strings.Contains(out, "ux:q:") {
		t.Fatal(out)
	}
}

// Item 10: /reports lists the waiting matches with a Report button each; the button opens the who-won card.
func TestReportsButtonsPostgres(t *testing.T) {
	b, fd, _, s := dbBot(t)
	now := time.Now()
	b17Match(t, s, 51, "111", "222", now.Add(-time.Hour))
	b.onInteraction(b.s, slash(testMain, member("111"), "reports"))
	if out := sentText(fd.take()); !strings.Contains(out, "ux:q:51:card") || !strings.Contains(out, "Report #51") {
		t.Fatal(out)
	}
	// From the private list: the card is a NEW private message (the list stays).
	fromList := button(testMain, member("111"), "ux:q:51:card")
	fromList.Message = &discordgo.Message{Flags: discordgo.MessageFlagsEphemeral}
	b.onInteraction(b.s, fromList)
	if out := sentText(fd.take()); !strings.Contains(out, "ux:q:51:won") || !strings.Contains(out, `"type":4`) || !strings.Contains(out, `"flags":64`) {
		t.Fatal(out)
	}
	b.onInteraction(b.s, button(testMain, member("333"), "ux:q:51:card"))
	if out := sentText(fd.take()); !strings.Contains(out, "isn't your match") {
		t.Fatal(out)
	}
}

// Item 8: existing level roles are renamed in place by their stored id (members keep them), never re-created.
func TestLevelRolesRenamedPostgres(t *testing.T) {
	b, _, _, s := dbBot(t)
	ctx := context.Background()
	rd := &routeDiscord{routes: map[string]string{}, gone: map[string]bool{}}
	b.s.Client = &http.Client{Transport: rd}
	var roles []string
	for r := 1; r <= MaxRank; r++ {
		id := "r" + strconv.Itoa(r)
		if err := s.SetRankRole(ctx, testMain, r, id); err != nil {
			t.Fatal(err)
		}
		roles = append(roles, `{"id":"`+id+`","name":"FFC Level `+strconv.Itoa(r)+`","position":`+strconv.Itoa(r)+`}`)
	}
	rd.set("GET /guilds/main/roles", "["+strings.Join(roles, ",")+"]")
	if _, err := b.ensureRankRoles(ctx, testMain); err != nil {
		t.Fatal(err)
	}
	out := sentText(rd.take())
	if !strings.Contains(out, `PATCH /api/v9/guilds/main/roles/r3 {"name":"Lv 3 · Bone Cleaner"}`) ||
		!strings.Contains(out, `PATCH /api/v9/guilds/main/roles/r10 {"name":"Lv 10 · Fossil Champion"}`) || strings.Contains(out, "POST /api/v9/guilds/main/roles") {
		t.Fatal(out)
	}
}

// Item 2: /profile counts the player's short (unposted) matches of the last 30 days; /reports says which battles
// show up.
func TestShortMatchesPostgres(t *testing.T) {
	b, fd, fs, s := dbBot(t)
	ctx := context.Background()
	fs.answers["/api/ffc/bot/playtime"] = answer(200, `{"all":{},"last_7_days":{},"days":{}}`)
	now := time.Now()
	for k, ago := range []time.Duration{time.Hour, 2 * time.Hour, 40 * 24 * time.Hour} {
		sb := ServerBattle{ID: int64(60 + k), HostDiscord: "111", GuestDiscord: "222", HostPID: 1, GuestPID: 2,
			StartedAt: now.Add(-ago), EndedAt: now.Add(-ago + 30*time.Second), DurationS: 30}
		if _, err := s.InsertMatch(ctx, NewMatch(sb)); err != nil {
			t.Fatal(err)
		}
	}
	b17Match(t, s, 70, "111", "222", now.Add(-time.Hour)) // a posted one doesn't count
	if n, err := s.ShortMatchesSince(ctx, "111", now.Add(-shortWindow)); err != nil || n != 2 {
		t.Fatal(n, err)
	}
	b.onInteraction(b.s, slash(testMain, member("111"), "profile"))
	if out := sentText(fd.take()); !strings.Contains(out, "2 short matches (under 2 minutes)") || !strings.Contains(out, "Only battles of 2+ minutes") {
		t.Fatal(out)
	}
	b.onInteraction(b.s, slash(testMain, member("333"), "reports"))
	if out := sentText(fd.take()); !strings.Contains(out, "Only battles of 2+ minutes") {
		t.Fatal(out)
	}
}

// Item 5: a battle post says up front that it won't count when the pair's daily cap is full; /profile shows the
// rated matches left today.
func TestCapWarningsPostgres(t *testing.T) {
	b, fd, fs, s := dbBot(t)
	ctx := context.Background()
	fs.answers["/api/ffc/bot/playtime"] = answer(200, `{"all":{},"last_7_days":{},"days":{}}`)
	now := time.Now()
	for k := int64(1); k <= 3; k++ {
		m := b17Match(t, s, 80+k, "111", "222", now.Add(-time.Duration(k)*time.Minute))
		m.Report.Answer(ClaimA, sc(1, 0, 0), now)
		m.Report.Answer(ClaimB, sc(1, 0, 0), now)
		_ = s.SaveReport(ctx, m)
	}
	b.replay(ctx)
	m := b17Match(t, s, 90, "111", "222", now)
	_ = s.AddPost(ctx, Post{MatchID: 90, GuildID: testMain, Kind: "battle", ChannelID: "battles", MessageID: "p90"})
	b.render(ctx, m)
	if out := sentText(fd.take()); !strings.Contains(out, "Won't count for rating") {
		t.Fatal(out)
	}
	if b.dayIsToday(now) {
		b.onInteraction(b.s, slash(testMain, member("111"), "profile"))
		if out := sentText(fd.take()); !strings.Contains(out, "Rated matches left today: 17") || !strings.Contains(out, "none left vs") {
			t.Fatal(out)
		}
	}
	// Another pair the same day: no note.
	o := b17Match(t, s, 91, "111", "333", now)
	_ = s.AddPost(ctx, Post{MatchID: 91, GuildID: testMain, Kind: "battle", ChannelID: "battles", MessageID: "p91"})
	b.render(ctx, o)
	if out := sentText(fd.take()); strings.Contains(out, "Won't count") {
		t.Fatal(out)
	}
}

// dayIsToday: t is on today's server day (a test near the 06:00 reset could straddle it).
func (b *Bot) dayIsToday(t time.Time) bool { return b.cfg().DayOf()(t) == b.cfg().DayOf()(b.now()) }
