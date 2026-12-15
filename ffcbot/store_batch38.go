package main

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// Batch 38 (owner-approved, 2026-12-15; data-ideas report "New data to collect / BOT"): counts for the ops
// dashboard. Nothing here holds a Discord id, a name, a friend code or any text a player typed:
//
//   - usage_daily: interactions per server day, by kind ('command', 'button', 'modal', 'error_code') and name
//     (a command's fixed name and subcommand path, a button's fixed custom-id prefix, a /help error code).
//   - coverage_daily: every server session the battle poller sees (linked or not), by how many of its two players
//     were linked (0, 1, 2), per server day of its start.
//   - bot_events.data: small JSON details on an event (looking-for-battle wait minutes and tier kind, tournament
//     id/set/games, a final session's games and duration). Batch 38 kinds: see the Event* constants below.
//
// Days are server days (Config.DayOf: 06:00 America/New_York by default), the same days as the rating caps.
const schema38 = `
CREATE TABLE IF NOT EXISTS usage_daily (
	day date NOT NULL, kind text NOT NULL, name text NOT NULL, n int NOT NULL DEFAULT 0,
	PRIMARY KEY (day, kind, name)
);
CREATE TABLE IF NOT EXISTS coverage_daily (
	day date PRIMARY KEY,
	linked0 int NOT NULL DEFAULT 0, linked1 int NOT NULL DEFAULT 0, linked2 int NOT NULL DEFAULT 0
);
ALTER TABLE bot_events ADD COLUMN IF NOT EXISTS data jsonb;
CREATE INDEX IF NOT EXISTS bot_events_kind_at_idx ON bot_events (kind, at);
`

// Batch 38 event kinds (bot_events, with data).
const (
	EventLFBJoined   = "lfb_joined"  // data: {"tier": "any" | "<label> tier" | "other"} (typed text is never stored)
	EventLFBStopped  = "lfb_stopped" // Stop looking; data: {"wait_min": n}
	EventLFBExpired  = "lfb_expired" // ran out after LFBFor; data: {"wait_min": 30}
	EventLFBBattle   = "lfb_battle"  // a battle took them off; data: {"wait_min": n} (joining -> the session's start)
	EventTSignup     = "t_signup"    // data: {"tournament": id}
	EventTCheckIn    = "t_checkin"   // data: {"tournament": id}
	EventTNoShow     = "t_noshow"    // data: {"tournament": id, "set": key, "double": bool}
	EventTSetStarted = "t_set_start" // data: {"tournament": id, "set": key, "round": n, "bracket": "W"}
	EventTSetDone    = "t_set_done"  // decided by play; data: {"tournament", "set", "games", "sessions", "play_s", "open_min"}
	EventCalib       = "calib"       // a session became final; match_id; data: {"games": n, "duration_s": n}
	UsageCommand     = "command"     // usage_daily kinds
	UsageButton      = "button"      //
	UsageModal       = "modal"       //
	UsageErrorCode   = "error_code"  //
	usageMaxName     = 60            // names are fixed strings; this only bounds a bug
)

// AddEventData records one event with its details (matchID 0 = none; data nil = none).
func (s *Store) AddEventData(ctx context.Context, kind string, matchID int64, guildID string, data map[string]any) error {
	var mid *int64
	if matchID != 0 {
		mid = &matchID
	}
	var raw []byte
	if data != nil {
		var err error
		if raw, err = json.Marshal(data); err != nil {
			return err
		}
	}
	_, err := s.pool.Exec(ctx, `INSERT INTO bot_events (at, kind, match_id, guild_id, data) VALUES ($1, $2, $3, $4, $5)`,
		time.Now().UTC(), kind, mid, guildID, raw)
	return err
}

// EventData: the details of the events of kind since since, oldest first (tests and the docs' queries).
func (s *Store) EventData(ctx context.Context, kind string, since time.Time) ([]map[string]any, error) {
	rows, err := s.pool.Query(ctx, `SELECT COALESCE(data, '{}'::jsonb) FROM bot_events WHERE kind = $1 AND at >= $2 ORDER BY id`, kind, since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []map[string]any
	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		m := map[string]any{}
		if err := json.Unmarshal(raw, &m); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// UsageKey: one usage_daily counter.
type UsageKey struct{ Day, Kind, Name string }

// AddUsage adds the counts (one statement per key, in one transaction).
func (s *Store) AddUsage(ctx context.Context, counts map[UsageKey]int) error {
	if len(counts) == 0 {
		return nil
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	for k, n := range counts {
		if _, err := tx.Exec(ctx, `INSERT INTO usage_daily (day, kind, name, n) VALUES ($1::date, $2, $3, $4)
			ON CONFLICT (day, kind, name) DO UPDATE SET n = usage_daily.n + EXCLUDED.n`, k.Day, k.Kind, k.Name, n); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

// Usage: the counts of day (tests).
func (s *Store) Usage(ctx context.Context, day string) (map[UsageKey]int, error) {
	rows, err := s.pool.Query(ctx, `SELECT to_char(day, 'YYYY-MM-DD'), kind, name, n FROM usage_daily WHERE day = $1::date`, day)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[UsageKey]int{}
	for rows.Next() {
		var k UsageKey
		var n int
		if err := rows.Scan(&k.Day, &k.Kind, &k.Name, &n); err != nil {
			return nil, err
		}
		out[k] = n
	}
	return out, rows.Err()
}

// AddCoverage counts one server session with linked (0..2) linked players on day.
func (s *Store) AddCoverage(ctx context.Context, day string, linked int) error {
	if linked < 0 || linked > 2 {
		linked = 0
	}
	c := [3]int{}
	c[linked] = 1
	_, err := s.pool.Exec(ctx, `INSERT INTO coverage_daily (day, linked0, linked1, linked2) VALUES ($1::date, $2, $3, $4)
		ON CONFLICT (day) DO UPDATE SET linked0 = coverage_daily.linked0 + EXCLUDED.linked0,
			linked1 = coverage_daily.linked1 + EXCLUDED.linked1, linked2 = coverage_daily.linked2 + EXCLUDED.linked2`,
		day, c[0], c[1], c[2])
	return err
}

// Coverage: day's counts (linked0, linked1, linked2).
func (s *Store) Coverage(ctx context.Context, day string) ([3]int, error) {
	var c [3]int
	err := s.pool.QueryRow(ctx, `SELECT linked0, linked1, linked2 FROM coverage_daily WHERE day = $1::date`, day).Scan(&c[0], &c[1], &c[2])
	if errors.Is(err, pgx.ErrNoRows) {
		return c, nil
	}
	return c, err
}

// RemoveLFBBeforeSince is RemoveLFBBefore returning when each removed entry was made (batch 38: the wait time).
func (s *Store) RemoveLFBBeforeSince(ctx context.Context, t time.Time, ids ...string) ([]time.Time, error) {
	rows, err := s.pool.Query(ctx, `DELETE FROM lfb_entries WHERE discord_id = ANY($1) AND since < $2 RETURNING since`, ids, t)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []time.Time
	for rows.Next() {
		var at time.Time
		if err := rows.Scan(&at); err != nil {
			return nil, err
		}
		out = append(out, at)
	}
	return out, rows.Err()
}

// RemoveLFBSince is RemoveLFB returning when each removed entry was made.
func (s *Store) RemoveLFBSince(ctx context.Context, ids ...string) ([]time.Time, error) {
	rows, err := s.pool.Query(ctx, `DELETE FROM lfb_entries WHERE discord_id = ANY($1) RETURNING since`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []time.Time
	for rows.Next() {
		var at time.Time
		if err := rows.Scan(&at); err != nil {
			return nil, err
		}
		out = append(out, at)
	}
	return out, rows.Err()
}

// ExpireLFBSince is ExpireLFB returning when each expired entry was made.
func (s *Store) ExpireLFBSince(ctx context.Context, now time.Time) ([]time.Time, error) {
	rows, err := s.pool.Query(ctx, `DELETE FROM lfb_entries WHERE expires_at <= $1 RETURNING since`, now)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []time.Time
	for rows.Next() {
		var at time.Time
		if err := rows.Scan(&at); err != nil {
			return nil, err
		}
		out = append(out, at)
	}
	return out, rows.Err()
}
