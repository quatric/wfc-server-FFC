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
