package main

import (
	"context"
	"net/http"
	"testing"
	"time"
)

// Batch 21: a new session never gets long_window (everyone is pinged in their home server: 24 h), even when a player
// isn't in the legacy main server; a session recorded with long_window before batch 21 keeps its 48 h, also after the
// first answer (Answer keeps the stored window).
func TestBatch21ReportWindowPostgres(t *testing.T) {
	b, fd, fs, s := dbBot(t)
	ctx := context.Background()
	b.s.Client = &http.Client{Transport: &notMember{fakeDiscord: fd, out: map[string]bool{"222": true}}}
	fs.answers["/api/ffc/bot/results"] = answer(200, `{"results":[]}`)
	now := time.Now()
	if err := b.recordBattle(ctx, ServerBattle{ID: 801, HostDiscord: "111", GuestDiscord: "222", HostPID: 5, GuestPID: 6,
		StartedAt: now.Add(-10 * time.Minute), EndedAt: now.Add(-time.Minute), DurationS: 540}); err != nil {
		t.Fatal(err)
	}
	got, err := s.Match(ctx, 801)
	if err != nil || got.Report.LongWindow || got.Report.State != StatePending {
		t.Fatalf("%v %+v", err, got)
	}
	if got.Report.Tick(got.EndedAt.Add(23*time.Hour)) || !got.Report.Tick(got.EndedAt.Add(24*time.Hour)) || got.Report.State != StateExpired {
		t.Fatalf("new match: 24 h for everyone: %+v", got.Report)
	}
	// One answer on a new match: it counts 24 h later, and the window stays 24 h.
	if err := b.recordBattle(ctx, ServerBattle{ID: 803, HostDiscord: "111", GuestDiscord: "222", HostPID: 5, GuestPID: 6,
		StartedAt: now.Add(-10 * time.Minute), EndedAt: now.Add(-time.Minute), DurationS: 540}); err != nil {
		t.Fatal(err)
	}
	b.onInteraction(b.s, button(testMain, member("111"), "rep:803:dnf"))
	if got, err := s.Match(ctx, 803); err != nil || got.Report.LongWindow || got.Report.State != StateWaiting ||
		!got.Report.Tick(got.Report.FirstAt.Add(24*time.Hour)) || got.Report.State != StateFinal {
		t.Fatalf("%v %+v", err, got)
	}
	// A legacy session recorded with long_window: 48 h, kept through the first answer.
	legacy := &Match{ID: 802, A: "111", B: "333", APID: 5, BPID: 7, StartedAt: now.Add(-10 * time.Minute), EndedAt: now.Add(-time.Minute),
		DurationS: 540, Posted: true}
	legacy.Report = Report{EndedAt: legacy.EndedAt, State: StatePending, LongWindow: true}
	if _, err := s.InsertMatch(ctx, legacy); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Match(ctx, 802); err != nil || !got.Report.LongWindow || got.Report.Tick(got.EndedAt.Add(25*time.Hour)) ||
		!got.Report.Tick(got.EndedAt.Add(48*time.Hour)) {
		t.Fatalf("legacy unreported: 48 h: %v %+v", err, got)
	}
	b.onInteraction(b.s, button(testMain, member("111"), "rep:802:dnf"))
	got, err = s.Match(ctx, 802)
	if err != nil || !got.Report.LongWindow || got.Report.State != StateWaiting {
		t.Fatalf("legacy answered: %v %+v", err, got)
	}
	if got.Report.Tick(got.Report.FirstAt.Add(25*time.Hour)) || !got.Report.Tick(got.Report.FirstAt.Add(48*time.Hour)) {
		t.Fatalf("legacy one-sided: 48 h: %+v", got.Report)
	}
}
