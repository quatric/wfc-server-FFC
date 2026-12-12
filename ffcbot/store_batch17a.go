package main

import (
	"context"
	"time"
)

// Batch 17a queries. No schema change: they read the existing matches and member_ranks tables.

// ShortMatchesSince: player id's sessions since `since` that were too short to post (skipped, skip_reason "short";
// rows from before skip_reason existed have ”). The bot only stores sessions between two linked players, so
// these are the short ones against linked players.
func (s *Store) ShortMatchesSince(ctx context.Context, id string, since time.Time) (int, error) {
	var n int
	err := s.pool.QueryRow(ctx, `SELECT count(*) FROM matches WHERE state = 'skipped' AND skip_reason IN ('', 'short')
		AND (a_discord = $1 OR b_discord = $1) AND started_at >= $2`, id, since).Scan(&n)
	return n, err
}
