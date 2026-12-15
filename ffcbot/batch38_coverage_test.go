package main

import (
	"context"
	"encoding/json"
	"testing"
	"time"
)

// Batch 38 (owner-approved, 2026-12-15). Database tests (…Postgres) need FFCBOT_TEST_PG.

func TestBatch38LinkedCount(t *testing.T) {
	for _, c := range []struct {
		h, g string
		want int
	}{{"", "", 0}, {"1", "", 1}, {"", "2", 1}, {"1", "2", 2}, {"1", "1", 2}} {
		if got := LinkedCount(ServerBattle{HostDiscord: c.h, GuestDiscord: c.g}); got != c.want {
			t.Errorf("%+v: %d", c, got)
		}
	}
}

func TestBatch38CoveragePostgres(t *testing.T) {
	b, fd, fs, s := dbBot(t)
	b38Clean(t, s)
	ctx := context.Background()
	start := time.Now().Add(-20 * time.Minute).UTC()
	end := start.Add(10 * time.Minute)
	type sb = map[string]any
	battles := []sb{
		{"id": 501, "host_pid": 1, "guest_pid": 2, "started_at": start, "ended_at": end, "duration_s": 600},
		{"id": 502, "host_pid": 3, "guest_pid": 4, "started_at": start, "ended_at": end, "duration_s": 600},
		{"id": 503, "host_pid": 5, "guest_pid": 6, "host_discord": "111", "started_at": start, "ended_at": end, "duration_s": 600},
		{"id": 504, "host_pid": 5, "guest_pid": 7, "host_discord": "111", "guest_discord": "222", "started_at": start, "ended_at": end, "duration_s": 600},
	}
	raw, _ := json.Marshal(map[string]any{"battles": battles})
	fs.answers["/api/ffc/bot/battles"] = answer(200, string(raw))
	fs.answers["/api/ffc/bot/results"] = answer(200, `{"results":[]}`)
	b.pollBattles()
	day := b.cfg().DayOf()(start)
	if c, err := s.Coverage(ctx, day); err != nil || c != [3]int{2, 1, 1} {
		t.Fatal(c, err)
	}
	// The next poll returns nothing new (the server answers after the cursor): no double count.
	fs.answers["/api/ffc/bot/battles"] = answer(200, `{"battles":[]}`)
	b.pollBattles()
	if c, _ := s.Coverage(ctx, day); c != [3]int{2, 1, 1} {
		t.Fatal(c)
	}
	if m, err := s.Match(ctx, 501); err == nil && m != nil {
		t.Fatal("an unlinked session was stored")
	}
	fd.take()
}
