package main

import (
	"context"
	"time"
)

// Batch 17c storage (mod and tournament tooling). New tables only, created by the idempotent batch17cSchema in
// OpenStore; nothing existing is altered.
const batch17cSchema = `
`

// RecentMatches: the sessions started since `since` (skipped ones left out), newest first, at most limit (the
// /match pickers).
func (s *Store) RecentMatches(ctx context.Context, since time.Time, limit int) ([]*Match, error) {
	return s.queryMatches(ctx, `WHERE state <> 'skipped' AND started_at >= $1 ORDER BY started_at DESC, id DESC LIMIT $2`, since, limit)
}

// GuildTournaments: a server's tournaments, newest first, at most limit (the tournament-name pickers).
func (s *Store) GuildTournaments(ctx context.Context, guildID string, limit int) ([]*Tournament, error) {
	return s.tournamentsWhere(ctx, `WHERE guild_id = $1 ORDER BY id DESC LIMIT $2`, guildID, limit)
}
