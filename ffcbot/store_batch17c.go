package main

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// Batch 17c storage (mod and tournament tooling). New tables only, created by the idempotent batch17cSchema in
// OpenStore; nothing existing is altered.
const batch17cSchema = `
-- 2026-12-12 batch 17c: a private thread per tournament set (the set's pairing post is in it).
CREATE TABLE IF NOT EXISTS tournament_threads (
	thread_id text PRIMARY KEY,
	tournament_id bigint NOT NULL REFERENCES tournaments(id) ON DELETE CASCADE, key int NOT NULL,
	guild_id text NOT NULL, private boolean NOT NULL DEFAULT true, archived boolean NOT NULL DEFAULT false,
	created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS tournament_threads_set_idx ON tournament_threads (tournament_id, key);
-- Who holds a server's temporary "In tournament" role (so it is taken back from exactly them).
CREATE TABLE IF NOT EXISTS tournament_role_holders (
	guild_id text NOT NULL, discord_id text NOT NULL, tournament_id bigint NOT NULL,
	PRIMARY KEY (guild_id, discord_id)
);
-- The Discord scheduled event of a tournament (and its start time, the create option starts_at).
CREATE TABLE IF NOT EXISTS tournament_events (
	tournament_id bigint PRIMARY KEY REFERENCES tournaments(id) ON DELETE CASCADE,
	starts_at timestamptz, event_id text NOT NULL DEFAULT '', hash text NOT NULL DEFAULT '', status int NOT NULL DEFAULT 0,
	gone boolean NOT NULL DEFAULT false
);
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

// TThread is a tournament_threads row.
type TThread struct {
	ThreadID, GuildID string
	TID               int64
	Key               int
	Private, Archived bool
}

// AddTournamentThread records the thread of set key of tournament tid.
func (s *Store) AddTournamentThread(ctx context.Context, th TThread) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO tournament_threads (thread_id, tournament_id, key, guild_id, private, archived)
		VALUES ($1, $2, $3, $4, $5, $6) ON CONFLICT (thread_id) DO UPDATE SET tournament_id = EXCLUDED.tournament_id, key = EXCLUDED.key,
		archived = EXCLUDED.archived`, th.ThreadID, th.TID, th.Key, th.GuildID, th.Private, th.Archived)
	return err
}

// TournamentThread: the thread with that id (ok=false when it isn't a set thread).
func (s *Store) TournamentThread(ctx context.Context, threadID string) (TThread, bool, error) {
	var th TThread
	err := s.pool.QueryRow(ctx, `SELECT thread_id, guild_id, tournament_id, key, private, archived FROM tournament_threads WHERE thread_id = $1`,
		threadID).Scan(&th.ThreadID, &th.GuildID, &th.TID, &th.Key, &th.Private, &th.Archived)
	if errors.Is(err, pgx.ErrNoRows) {
		return th, false, nil
	}
	return th, err == nil, err
}

// SetThreadArchived stores whether the bot archived a set thread.
func (s *Store) SetThreadArchived(ctx context.Context, threadID string, archived bool) error {
	_, err := s.pool.Exec(ctx, `UPDATE tournament_threads SET archived = $2 WHERE thread_id = $1`, threadID, archived)
	return err
}

// TournamentThreads: every thread of tournament tid, oldest first.
func (s *Store) TournamentThreads(ctx context.Context, tid int64) ([]TThread, error) {
	rows, err := s.pool.Query(ctx, `SELECT thread_id, guild_id, tournament_id, key, private, archived FROM tournament_threads
		WHERE tournament_id = $1 ORDER BY created_at, thread_id`, tid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []TThread
	for rows.Next() {
		var th TThread
		if err := rows.Scan(&th.ThreadID, &th.GuildID, &th.TID, &th.Key, &th.Private, &th.Archived); err != nil {
			return nil, err
		}
		out = append(out, th)
	}
	return out, rows.Err()
}

// RoleHolders: the members of guild holding its temporary tournament role (Discord id -> tournament id).
func (s *Store) RoleHolders(ctx context.Context, guildID string) (map[string]int64, error) {
	rows, err := s.pool.Query(ctx, `SELECT discord_id, tournament_id FROM tournament_role_holders WHERE guild_id = $1`, guildID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int64{}
	for rows.Next() {
		var id string
		var tid int64
		if err := rows.Scan(&id, &tid); err != nil {
			return nil, err
		}
		out[id] = tid
	}
	return out, rows.Err()
}

// SetRoleHolder records (held) or forgets (!held) that a member holds the role.
func (s *Store) SetRoleHolder(ctx context.Context, guildID, id string, tid int64, held bool) error {
	if !held {
		_, err := s.pool.Exec(ctx, `DELETE FROM tournament_role_holders WHERE guild_id = $1 AND discord_id = $2`, guildID, id)
		return err
	}
	_, err := s.pool.Exec(ctx, `INSERT INTO tournament_role_holders (guild_id, discord_id, tournament_id) VALUES ($1, $2, $3)
		ON CONFLICT (guild_id, discord_id) DO UPDATE SET tournament_id = EXCLUDED.tournament_id`, guildID, id, tid)
	return err
}

// RoleHeldBy: the servers where member id holds the temporary tournament role.
func (s *Store) RoleHeldBy(ctx context.Context, id string) ([]string, error) {
	rows, err := s.pool.Query(ctx, `SELECT guild_id FROM tournament_role_holders WHERE discord_id = $1`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var g string
		if err := rows.Scan(&g); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

// TournamentEvent: tournament tid's event row (an empty one when there is none).
func (s *Store) TournamentEvent(ctx context.Context, tid int64) (TEvent, error) {
	e := TEvent{TID: tid}
	var st *time.Time
	err := s.pool.QueryRow(ctx, `SELECT starts_at, event_id, hash, status, gone FROM tournament_events WHERE tournament_id = $1`, tid).
		Scan(&st, &e.EventID, &e.Hash, &e.Status, &e.Gone)
	if errors.Is(err, pgx.ErrNoRows) {
		return e, nil
	}
	if st != nil {
		e.StartsAt = *st
	}
	return e, err
}

// SaveTournamentEvent writes tournament e.TID's event row.
func (s *Store) SaveTournamentEvent(ctx context.Context, e TEvent) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO tournament_events (tournament_id, starts_at, event_id, hash, status, gone) VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT (tournament_id) DO UPDATE SET starts_at = EXCLUDED.starts_at, event_id = EXCLUDED.event_id, hash = EXCLUDED.hash,
		status = EXCLUDED.status, gone = EXCLUDED.gone`, e.TID, nullTime(e.StartsAt), e.EventID, e.Hash, e.Status, e.Gone)
	return err
}
