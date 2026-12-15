package main

import (
	"context"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/bwmarrin/discordgo"
)

// rtHeadRole: b17cBot with a head-mod role in the main server, so the main server's mod role is a plain mod's.
func rtHeadRole(t *testing.T, b *Bot) {
	t.Helper()
	cfg := *b.cfg()
	cfg.Guilds = append([]GuildConfig(nil), cfg.Guilds...)
	cfg.Guilds[0].HeadModRole = "head"
	b.cfgp.Store(&cfg)
}

// RT (tournaments): a mod of server X (testMain) cannot touch server Y's (testOff) tournament through
// /tournament-admin set-result, but /match create in X between Y's two players attaches to Y's open set
// (tournamentForSession scans every server's running tournaments) and decides it. Batch 36: /match create is a
// head mod's.
func TestRTTournCrossServerMatchCreateDecidesSetPostgres(t *testing.T) {
	b, rd, _, s := b17cBot(t)
	rtHeadRole(t, b)
	ctx := context.Background()
	tr := b17Start(t, b, rd, s, FormatDoubleElim)
	ms, _ := s.TMatches(ctx, tr.ID)
	m0 := ms[0]
	if m0.State != TMPlayable {
		t.Fatal("setup", m0.State)
	}
	rd.take()
	xmod := member("555", testModRole) // a plain mod in testMain only
	// The intended gate holds: set-result in X sees no tournament.
	b.onInteraction(b.s, slash(testMain, xmod, "tournament-admin", subOpt("set-result", intOpt("match", 1), intOpt("a_wins", 2), intOpt("b_wins", 0))))
	if out := sent17(rd.take()); !strings.Contains(out, "no running tournament") {
		t.Fatal("set-result from X:", out)
	}
	// The bypass: /match create in X with Y's two players.
	b.onInteraction(b.s, slash(testMain, xmod, "match", subOpt("create", userOpt("a", m0.A), userOpt("b", m0.B), intOpt("a_wins", 0), intOpt("b_wins", 2))))
	if out := sent17(rd.take()); !strings.Contains(out, HeadModActionText) {
		t.Error(out)
	}
	ms, _ = s.TMatches(ctx, tr.ID)
	if ms[0].State == TMDone {
		t.Fatalf("BUG: a mod of %s decided %s's tournament set #1 via /match create: winner %s %d-%d (decided by %q)",
			testMain, testOff, ms[0].Winner, ms[0].AWins, ms[0].BWins, ms[0].DecidedBy)
	}
}

// Batch 36 (red team): /match set-score and void of a session attached to another server's tournament set need a
// head mod (the preview and the Confirm); a plain mod of the tournament's own server may still manage it.
func TestRTTournCrossServerSetScorePostgres(t *testing.T) {
	b, rd, _, s := b17cBot(t)
	rtHeadRole(t, b)
	ctx := context.Background()
	tr := b17Start(t, b, rd, s, FormatDoubleElim)
	ms, _ := s.TMatches(ctx, tr.ID)
	m0 := ms[0]
	at := m0.PlayableAt.Add(time.Second)
	if err := b.recordBattle(ctx, ServerBattle{ID: 961, HostDiscord: m0.A, GuestDiscord: m0.B, HostPID: 5, GuestPID: 6,
		StartedAt: at, EndedAt: at.Add(9 * time.Minute), DurationS: 540}); err != nil {
		t.Fatal(err)
	}
	if m, err := s.Match(ctx, 961); err != nil || m.TID != tr.ID {
		t.Fatal("setup: the session isn't attached to the set", err)
	}
	rd.take()
	xmod, ymod := member("555", testModRole), member("9", testModRole)
	for _, sub := range []*discordgo.ApplicationCommandInteractionDataOption{
		subOpt("set-score", intOpt("match", 961), intOpt("a_wins", 2), intOpt("b_wins", 0)),
		subOpt("void", intOpt("match", 961)),
	} {
		b.onInteraction(b.s, slash(testMain, xmod, "match", sub))
		if out := sent17(rd.take()); !strings.Contains(out, HeadModActionText) || strings.Contains(out, b17Prefix+"cf:") {
			t.Errorf("FINDING: %s from another server: %s", sub.Name, out)
		}
	}
	// A Confirm made up by hand: refused too.
	id := CorrectionButtons(CorrSetScore, "555", 961, sc(2, 0, 0), time.Now())[0].(discordgo.ActionsRow).Components[0].(discordgo.Button).CustomID
	b.onInteraction(b.s, button(testMain, xmod, id))
	if out := sent17(rd.take()); !strings.Contains(out, HeadModActionText) {
		t.Error("the Confirm:", out)
	}
	if m, _ := s.Match(ctx, 961); m.Report.State == StateFinal {
		t.Fatal("FINDING: a plain mod of another server decided a tournament set's session")
	}
	// The tournament's own server: the preview.
	b.onInteraction(b.s, slash(testOff, ymod, "match", subOpt("set-score", intOpt("match", 961), intOpt("a_wins", 2), intOpt("b_wins", 0))))
	if out := sent17(rd.take()); strings.Contains(out, HeadModActionText) || !strings.Contains(out, b17Prefix+"cf:") {
		t.Error("the tournament's own mod:", out)
	}
	// A head mod of X: the preview.
	b.onInteraction(b.s, slash(testMain, member("556", testModRole, "head"), "match", subOpt("void", intOpt("match", 961))))
	if out := sent17(rd.take()); !strings.Contains(out, b17Prefix+"cf:") {
		t.Error("a head mod:", out)
	}
}

func itoa64(n int64) string { return strconv.FormatInt(n, 10) }

// RT (tournaments): after /tournament-admin cancel, the pairing posts keep their Ready buttons (advance isn't run,
// so their components aren't cleared) and onReadyButton never checked the tournament's state: a player's press was
// stored on the cancelled tournament and the post re-edited, which unarchived the set thread closeTournamentThreads
// just archived. Batch 36: refused, nothing stored or edited.
func TestRTTournReadyAfterCancelPostgres(t *testing.T) {
	b, rd, _, s := b17cBot(t)
	ctx := context.Background()
	tr := b17Start(t, b, rd, s, FormatDoubleElim)
	ms, _ := s.TMatches(ctx, tr.ID)
	th, a := ms[0].MsgChannel, ms[0].A
	b.onInteraction(b.s, slash(testOff, member("9", testModRole), "tournament-admin", subOpt("cancel")))
	if got, ok, _ := s.TournamentThread(ctx, th); !ok || !got.Archived {
		t.Fatal("setup: thread not archived on cancel")
	}
	rd.take()
	rd.mu.Lock()
	rd.fail["PATCH /api/v9/channels/"+th+"/messages"] = true // Discord: "Thread is archived"
	rd.mu.Unlock()
	b.onInteraction(b.s, button(testOff, member(a), "trn:"+itoa64(tr.ID)+":0"))
	calls := rd.take()
	ms, _ = s.TMatches(ctx, tr.ID)
	got, _, _ := s.TournamentThread(ctx, th)
	if ms[0].ReadyA || !got.Archived {
		t.Fatalf("BUG: Ready on cancelled tournament accepted (ReadyA=%v), thread archived=%v; calls:\n%s", ms[0].ReadyA, got.Archived, sent17(calls))
	}
	if out := sent17(calls); !strings.Contains(out, "This tournament is over") || countCalls(calls, "PATCH", "/channels/"+th) != 0 {
		t.Fatal(out)
	}
}
