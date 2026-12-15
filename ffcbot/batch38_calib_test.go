package main

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

// Batch 38 (owner-approved, 2026-12-15). Database tests (…Postgres) need FFCBOT_TEST_PG.

func TestBatch38CalibrationPostgres(t *testing.T) {
	b, g, _, s := b21Bot(t)
	b38Clean(t, s)
	ctx := context.Background()
	record21(t, b, 941, "111", "222")
	b.onInteraction(b.s, modalSubmit(testMain, member("111"), 941, "2", "1", "1"))
	b.onInteraction(b.s, modalSubmit(testMain, member("222"), 941, "1", "2", "1"))
	g.take()
	if m, _ := s.Match(ctx, 941); m.Report.State != StateFinal {
		t.Fatal(m.Report.State)
	}
	// A mod's later correction adds a newer row; the query keeps the latest per match.
	b.mu.Lock()
	m, _ := s.Match(ctx, 941)
	m.Report.Outcome = sc(3, 1, 0)
	_ = s.SaveReport(ctx, m)
	b.afterChangeForce(ctx, m, StateFinal, true)
	b.mu.Unlock()
	g.take()
	rows, err := s.pool.Query(ctx, CalibQuery)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var got []string
	for rows.Next() {
		var id int64
		var games, dur int
		if err := rows.Scan(&id, &games, &dur); err != nil {
			t.Fatal(err)
		}
		got = append(got, fmt.Sprintf("%d:%d:%d", id, games, dur))
	}
	if strings.Join(got, ",") != "941:4:540" {
		t.Fatal(got)
	}
	var n int
	_ = s.pool.QueryRow(ctx, `SELECT count(*) FROM bot_events WHERE kind = 'calib'`).Scan(&n)
	if n != 2 {
		t.Fatal(n)
	}
}
