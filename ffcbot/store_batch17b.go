package main

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

// Batch 17b tables (social features). Idempotent: created on every start by OpenStore, like the rest of the schema.
// Board message ids, ping times and the like are meta rows (lfb_channel:<guild>, ...), not tables.
const schema17b = `
-- 2026-12-12 batch 17b: who is looking for a battle right now (lfb.go). One row per Discord account, global.
CREATE TABLE IF NOT EXISTS lfb_entries (
	discord_id text PRIMARY KEY,
	profile_id bigint NOT NULL,
	name text NOT NULL DEFAULT '',          -- in-game name of that profile when they pressed the button
	friend_code text NOT NULL DEFAULT '',
	since timestamptz NOT NULL,
	expires_at timestamptz NOT NULL
);
-- Rematch? presses, one per battle post (rematch.go).
CREATE TABLE IF NOT EXISTS rematches (
	match_id bigint NOT NULL, guild_id text NOT NULL, by_discord text NOT NULL, at timestamptz NOT NULL,
	PRIMARY KEY (match_id, guild_id)
);
`

// memberRewriteHooks run inside RewriteMember's transaction (/forget-me: forget=true, to is a tombstone; /mod
// transfer: forget=false). Each batch 17b table that holds a member's Discord id registers one, so store.go only
// carries the loop.
var memberRewriteHooks = []func(ctx context.Context, tx pgx.Tx, from, to string, forget bool) error{
	// Looking-for-battle entries are short-lived: dropped either way (the new account presses the button again).
	func(ctx context.Context, tx pgx.Tx, from, _ string, _ bool) error {
		_, err := tx.Exec(ctx, `DELETE FROM lfb_entries WHERE discord_id = $1`, from)
		return err
	},
	// Who pressed Rematch?: follows the account (a tombstone after /forget-me).
	func(ctx context.Context, tx pgx.Tx, from, to string, _ bool) error {
		_, err := tx.Exec(ctx, `UPDATE rematches SET by_discord = $2 WHERE by_discord = $1`, from, to)
		return err
	},
}

// LFBEntry is one lfb_entries row.
type LFBEntry struct {
	DiscordID  string
	ProfileID  uint32
	Name       string
	FriendCode string
	Since      time.Time
	ExpiresAt  time.Time
}

// SetLFB adds or refreshes a member's entry (a refresh keeps "since" and restarts the time). fresh=true when they
// weren't looking before (an expired entry not yet swept counts as gone), so the board may ping.
func (s *Store) SetLFB(ctx context.Context, e LFBEntry) (fresh bool, err error) {
	if _, err := s.pool.Exec(ctx, `DELETE FROM lfb_entries WHERE discord_id = $1 AND expires_at <= $2`, e.DiscordID, e.Since); err != nil {
		return false, err
	}
	err = s.pool.QueryRow(ctx, `INSERT INTO lfb_entries (discord_id, profile_id, name, friend_code, since, expires_at)
		VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT (discord_id) DO UPDATE SET profile_id = EXCLUDED.profile_id, name = EXCLUDED.name,
			friend_code = EXCLUDED.friend_code, expires_at = EXCLUDED.expires_at
		RETURNING (xmax = 0)`, e.DiscordID, int64(e.ProfileID), e.Name, e.FriendCode, e.Since, e.ExpiresAt).Scan(&fresh)
	return fresh, err
}

// RemoveLFB drops the entries of the given members; n = how many were there.
func (s *Store) RemoveLFB(ctx context.Context, ids ...string) (int, error) {
	tag, err := s.pool.Exec(ctx, `DELETE FROM lfb_entries WHERE discord_id = ANY($1)`, ids)
	if err != nil {
		return 0, err
	}
	return int(tag.RowsAffected()), nil
}

// RemoveLFBBefore drops the entries of the given members made before t; n = how many.
func (s *Store) RemoveLFBBefore(ctx context.Context, t time.Time, ids ...string) (int, error) {
	tag, err := s.pool.Exec(ctx, `DELETE FROM lfb_entries WHERE discord_id = ANY($1) AND since < $2`, ids, t)
	if err != nil {
		return 0, err
	}
	return int(tag.RowsAffected()), nil
}

// ExpireLFB drops entries that ran out at now; n = how many.
func (s *Store) ExpireLFB(ctx context.Context, now time.Time) (int, error) {
	tag, err := s.pool.Exec(ctx, `DELETE FROM lfb_entries WHERE expires_at <= $1`, now)
	if err != nil {
		return 0, err
	}
	return int(tag.RowsAffected()), nil
}

// LFBEntries: everyone looking at now, longest waiting first.
func (s *Store) LFBEntries(ctx context.Context, now time.Time) ([]LFBEntry, error) {
	rows, err := s.pool.Query(ctx, `SELECT discord_id, profile_id, name, friend_code, since, expires_at FROM lfb_entries
		WHERE expires_at > $1 ORDER BY since, discord_id`, now)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []LFBEntry
	for rows.Next() {
		var e LFBEntry
		var pid int64
		if err := rows.Scan(&e.DiscordID, &pid, &e.Name, &e.FriendCode, &e.Since, &e.ExpiresAt); err != nil {
			return nil, err
		}
		e.ProfileID = uint32(pid)
		out = append(out, e)
	}
	return out, rows.Err()
}

// RematchUsed: Rematch? was pressed on match id's post in guild.
func (s *Store) RematchUsed(ctx context.Context, id int64, guild string) (bool, error) {
	var n int
	err := s.pool.QueryRow(ctx, `SELECT count(*) FROM rematches WHERE match_id = $1 AND guild_id = $2`, id, guild).Scan(&n)
	return n > 0, err
}

// AddRematch records a press; ok=false when that post already had one.
func (s *Store) AddRematch(ctx context.Context, id int64, guild, by string, at time.Time) (bool, error) {
	tag, err := s.pool.Exec(ctx, `INSERT INTO rematches (match_id, guild_id, by_discord, at) VALUES ($1, $2, $3, $4)
		ON CONFLICT (match_id, guild_id) DO NOTHING`, id, guild, by, at)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}
