package main

import (
	"context"
	"strings"
	"testing"
	"time"
)

// Batch 17c database tests (FFCBOT_TEST_PG: a THROWAWAY database; skipped without it).

// b17Tournament: a running double-elimination tournament of 4 in the offshoot, seeded 1..4.
func b17Tournament(t *testing.T, b *Bot, s *Store, guild string, ids ...string) *Tournament {
	t.Helper()
	ctx := context.Background()
	tr := &Tournament{GuildID: guild, Name: "Winter Cup", Format: FormatDoubleElim, BestOf: 3, Seeding: "elo", CreatedBy: testMod}
	if err := s.CreateTournament(ctx, tr); err != nil {
		t.Fatal(err)
	}
	for k, id := range ids {
		if _, err := s.AddPlayer(ctx, tr.ID, id, 1000-float64(k)); err != nil {
			t.Fatal(err)
		}
	}
	return tr
}

func TestPickersPostgres(t *testing.T) {
	b, fd, _, s := dbBot(t)
	ctx := context.Background()
	now := time.Now()
	b.names["main:1"] = nameEntry{name: "Alice", at: now}
	b.names["main:2"] = nameEntry{name: "Bob", at: now}
	mk := func(id int64, at time.Time, state string) {
		m := &Match{ID: id, A: "1", B: "2", APID: 1, BPID: 2, MType: 3, StartedAt: at, EndedAt: at.Add(10 * time.Minute), DurationS: 600}
		if _, err := s.InsertMatch(ctx, m); err != nil {
			t.Fatal(err)
		}
		m.Report = Report{EndedAt: m.EndedAt, State: state, Outcome: Score{2, 1, 0}.Claim(), FinalAt: at.Add(time.Hour)}
		if err := s.SaveReport(ctx, m); err != nil {
			t.Fatal(err)
		}
	}
	mk(101, now.Add(-2*time.Hour), StateFinal)
	mk(102, now.Add(-10*24*time.Hour), StateFinal) // past the 7-day void window
	mk(103, now.Add(-time.Hour), StateVoid)
	mk(104, now.Add(-30*24*time.Hour), StateFinal) // older than the picker looks
	mod := member(testMod, testModRole)
	b.onInteraction(b.s, autocomplete(testMain, mod, "match", subOpt("set-score", focused(typedInt("match", "")))))
	cs := choicesOf(t, fd.take())
	if len(cs) != 2 || cs[0][1] != "101" || cs[1][1] != "102" || !strings.Contains(cs[0][0], "#101 · Alice vs Bob · ") || !strings.HasSuffix(cs[0][0], "final 2–1") {
		t.Fatal(cs)
	}
	b.onInteraction(b.s, autocomplete(testMain, mod, "match", subOpt("void", focused(typedInt("match", "")))))
	if cs := choicesOf(t, fd.take()); len(cs) != 1 || cs[0][1] != "101" {
		t.Fatal(cs)
	}
	b.onInteraction(b.s, autocomplete(testMain, mod, "match", subOpt("set-score", focused(typedInt("match", "102")))))
	if cs := choicesOf(t, fd.take()); len(cs) != 1 || cs[0][1] != "102" {
		t.Fatal(cs)
	}
	// Tournament pickers in the offshoot (its own mods).
	tr := b17Tournament(t, b, s, testOff, "1", "2", "3", "4")
	omod := member("9", testModRole)
	b.onInteraction(b.s, autocomplete(testOff, omod, "tournament", subOpt("bracket", focused(strOpt("tournament", "win")))))
	if cs := choicesOf(t, fd.take()); len(cs) != 1 || !strings.HasPrefix(cs[0][0], "Winter Cup · sign-ups open · ") {
		t.Fatal(cs)
	}
	b.onInteraction(b.s, autocomplete(testOff, omod, "tournament-admin", subOpt("forfeit", focused(strOpt("player", "")))))
	if cs := choicesOf(t, fd.take()); len(cs) != 4 {
		t.Fatal(cs)
	}
	ps, _ := s.Players(ctx, tr.ID)
	tr.State, tr.Round = TStateRunning, 1
	_ = s.SavePlayers(ctx, tr.ID, SeedPlayers(ps, "elo", nil))
	ms := NewDoubleElim(4, false)
	ResolveDoubleElim(ms, []string{"1", "2", "3", "4"}, nil)
	_ = s.SaveTMatches(ctx, tr.ID, ms)
	_ = s.SaveTournament(ctx, tr)
	b.onInteraction(b.s, autocomplete(testOff, omod, "tournament-admin", subOpt("set-result", focused(typedInt("match", "")))))
	cs = choicesOf(t, fd.take())
	if len(cs) != 2 || !strings.HasSuffix(cs[0][0], "· open") || !strings.Contains(cs[0][0], "Winners R1") {
		t.Fatal(cs)
	}
	// Regular members get no set or player suggestions.
	b.onInteraction(b.s, autocomplete(testOff, member("1"), "tournament-admin", subOpt("forfeit", focused(strOpt("player", "")))))
	if cs := choicesOf(t, fd.take()); len(cs) != 0 {
		t.Fatal(cs)
	}
}

// sent17: sentText with JSON's \u003c / \u003e / \u0026 turned back into < > &.
func sent17(calls []discordCall) string {
	return strings.NewReplacer(`\u003c`, "<", `\u003e`, ">", `\u0026`, "&").Replace(sentText(calls))
}

// customIDs: every button custom_id in the calls, in order.
func customIDs(calls []discordCall) []string {
	var out []string
	for _, c := range calls {
		rest := c.Body
		for {
			k := strings.Index(rest, `"custom_id":"`)
			if k < 0 {
				break
			}
			rest = rest[k+len(`"custom_id":"`):]
			out = append(out, rest[:strings.Index(rest, `"`)])
		}
	}
	return out
}

// Batch 17c: /match void and set-score show the rating effect first; only the asking mod's Confirm changes anything.
func TestCorrectionPreviewPostgres(t *testing.T) {
	b, fd, _, s := dbBot(t)
	ctx := context.Background()
	at := time.Now().Add(-3 * time.Hour)
	for k, pair := range [][2]string{{"1", "2"}, {"2", "3"}} {
		m := &Match{ID: int64(20 + k), A: pair[0], B: pair[1], APID: 1, BPID: 2, MType: 3, StartedAt: at.Add(time.Duration(k) * time.Minute),
			EndedAt: at.Add(10 * time.Minute), DurationS: 600}
		_, _ = s.InsertMatch(ctx, m)
		m.Report = Report{EndedAt: m.EndedAt, State: StatePending}
		m.Report.SetScore(sc(2, 0, 0), "9", at.Add(time.Hour))
		_ = s.SaveReport(ctx, m)
	}
	b.replay(ctx)
	before, _ := s.Ratings(ctx)
	mod, other := member(testMod, testModRole), member("777", testModRole)
	b.onInteraction(b.s, slash(testMain, mod, "match", subOpt("void", intOpt("match", 20))))
	calls := fd.take()
	out := sent17(calls)
	if !strings.Contains(out, "Void match `#20`") || !strings.Contains(out, "This changes 3 players' ratings: ") || !strings.Contains(out, "<@1> 1020→1000") ||
		!strings.Contains(out, "Nothing changes until you press **Confirm**") || !strings.Contains(out, `"flags":64`) {
		t.Fatal(out)
	}
	ids := customIDs(calls)
	if len(ids) != 2 || !strings.HasPrefix(ids[0], "x17:cf:v:"+testMod+":") || ids[1] != "x17:cx:"+testMod {
		t.Fatal(ids)
	}
	if m, _ := s.Match(ctx, 20); m.Report.State != StateFinal {
		t.Fatal("changed before Confirm")
	}
	// Another mod, or a non-mod, can't press it.
	b.onInteraction(b.s, button(testMain, other, ids[0]))
	if out := sent17(fd.take()); !strings.Contains(out, "That button isn't yours.") {
		t.Fatal(out)
	}
	b.onInteraction(b.s, button(testMain, member(testMod), ids[0]))
	if out := sent17(fd.take()); !strings.Contains(out, "Only mods") {
		t.Fatal(out)
	}
	if m, _ := s.Match(ctx, 20); m.Report.State != StateFinal {
		t.Fatal("changed by someone else's press")
	}
	// Cancel: nothing changes, the buttons go.
	b.onInteraction(b.s, button(testMain, mod, ids[1]))
	if out := sent17(fd.take()); !strings.Contains(out, "Cancelled: nothing changed.") || !strings.Contains(out, `"components":[]`) {
		t.Fatal(out)
	}
	// Confirm voids and replays.
	b.onInteraction(b.s, button(testMain, mod, ids[0]))
	out = sent17(fd.take())
	if !strings.Contains(out, "Match `#20` voided; ratings recalculated.") || !strings.Contains(out, "voided match `#20`") {
		t.Fatal(out)
	}
	if m, _ := s.Match(ctx, 20); m.Report.State != StateVoid {
		t.Fatal(m.Report.State)
	}
	after, _ := s.Ratings(ctx)
	if Shown(before["1"].Rating) != 1020 || after["1"] != nil && Shown(after["1"].Rating) != 1000 {
		t.Fatal(before["1"], after["1"])
	}
	// set-score: the preview names the new score; an expired preview changes nothing.
	b.onInteraction(b.s, slash(testMain, mod, "match", subOpt("set-score", intOpt("match", 21), intOpt("a_wins", 0), intOpt("b_wins", 2))))
	calls = fd.take()
	if out := sent17(calls); !strings.Contains(out, "Set match `#21`") || !strings.Contains(out, "<@3> 2–0") && !strings.Contains(out, "0–2") {
		t.Fatal(out)
	}
	ids = customIDs(calls)
	real := b.now
	b.now = func() time.Time { return real().Add(20 * time.Minute) }
	b.onInteraction(b.s, button(testMain, mod, ids[0]))
	if out := sent17(fd.take()); !strings.Contains(out, "expired") {
		t.Fatal(out)
	}
	b.now = real
	if m, _ := s.Match(ctx, 21); m.Report.Outcome != sc(2, 0, 0) {
		t.Fatal(m.Report.Outcome)
	}
	b.onInteraction(b.s, button(testMain, mod, ids[0]))
	if out := sent17(fd.take()); !strings.Contains(out, "Match `#21` set to") {
		t.Fatal(out)
	}
	if m, _ := s.Match(ctx, 21); m.Report.Outcome != sc(0, 2, 0) {
		t.Fatal(m.Report.Outcome)
	}
}
