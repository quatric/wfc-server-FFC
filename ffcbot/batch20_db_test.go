package main

import (
	"context"
	"net/http"
	"testing"
	"time"
)

// Batch 20: a recorded session gets the 48 h window when a player isn't in the main server (stored at insert), so
// nobody reporting expires it after 48 h, not 24 h; with both players in the main server it is 24 h.
func TestBatch20ExpiryWindowPostgres(t *testing.T) {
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
	if err != nil || !got.Report.LongWindow || got.Report.State != StatePending {
		t.Fatalf("%v %+v", err, got)
	}
	if got.Report.Tick(got.EndedAt.Add(25*time.Hour)) || !got.Report.Tick(got.EndedAt.Add(48*time.Hour)) || got.Report.State != StateExpired {
		t.Fatalf("%+v", got.Report)
	}
	if err := b.recordBattle(ctx, ServerBattle{ID: 802, HostDiscord: "111", GuestDiscord: "333", HostPID: 5, GuestPID: 7,
		StartedAt: now.Add(-10 * time.Minute), EndedAt: now.Add(-time.Minute), DurationS: 540}); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Match(ctx, 802); err != nil || got.Report.LongWindow || !got.Report.Tick(got.EndedAt.Add(24*time.Hour)) {
		t.Fatalf("%v %+v", err, got)
	}
}
