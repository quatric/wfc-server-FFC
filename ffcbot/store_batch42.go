package main

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

// Batch 42 tables and columns (rules42.go). Idempotent, additive.
//
//	matches.same_origin   the game server flagged the session: same console or same home connection (one boolean;
//	                      which of the two is never stored or shown by the bot)
//	matches.new_side      "a" / "b": that player wasn't established, so the other's change was scaled down
//	matches.new_opps      that player's qualifying opponents before the session ("vs 3/5 different players")
//	matches.new_need      the opponents it took then (established_opponents)
//	ratings.opponents     different opponents in rated sessions of the established length
//	rating_allowed_pairs  pairs mods allowed to play rated from one console / home connection (a < b)
const schema42 = `
ALTER TABLE matches ADD COLUMN IF NOT EXISTS same_origin boolean NOT NULL DEFAULT false;
ALTER TABLE matches ADD COLUMN IF NOT EXISTS new_side text NOT NULL DEFAULT '';
ALTER TABLE matches ADD COLUMN IF NOT EXISTS new_opps int NOT NULL DEFAULT 0;
ALTER TABLE matches ADD COLUMN IF NOT EXISTS new_need int NOT NULL DEFAULT 0;
ALTER TABLE ratings ADD COLUMN IF NOT EXISTS opponents int NOT NULL DEFAULT 0;
CREATE TABLE IF NOT EXISTS rating_allowed_pairs (
	a text NOT NULL, b text NOT NULL,
	added_by text NOT NULL DEFAULT '', added_at timestamptz NOT NULL DEFAULT now(),
	PRIMARY KEY (a, b), CHECK (a < b)
);
`

// rules42ScaleFromKey: meta key of RatingRules.ScaleFrom (set at the first replay after the deploy).
const rules42ScaleFromKey = "rules42_scale_from"

func orderedPair(a, b string) (string, string) {
	if a > b {
		return b, a
	}
	return a, b
}

// AllowPair adds a and b to the allow-list; added=false when they were on it already.
func (s *Store) AllowPair(ctx context.Context, a, b, by string, at time.Time) (bool, error) {
	a, b = orderedPair(a, b)
	tag, err := s.pool.Exec(ctx, `INSERT INTO rating_allowed_pairs (a, b, added_by, added_at) VALUES ($1, $2, $3, $4)
		ON CONFLICT (a, b) DO NOTHING`, a, b, by, at)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}

// RemovePair takes a and b off the allow-list; removed=false when they weren't on it.
func (s *Store) RemovePair(ctx context.Context, a, b string) (bool, error) {
	a, b = orderedPair(a, b)
	tag, err := s.pool.Exec(ctx, `DELETE FROM rating_allowed_pairs WHERE a = $1 AND b = $2`, a, b)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}

// AllowedPairs: the allow-list as pairKey keys.
func (s *Store) AllowedPairs(ctx context.Context) (map[string]bool, error) {
	rows, err := s.pool.Query(ctx, `SELECT a, b FROM rating_allowed_pairs`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var a, b string
		if err := rows.Scan(&a, &b); err != nil {
			return nil, err
		}
		out[pairKey(a, b)] = true
	}
	return out, rows.Err()
}

func init() {
	// The allow-list follows a transfer; /forget-me drops the forgotten account's pairs.
	memberRewriteHooks = append(memberRewriteHooks, func(ctx context.Context, tx pgx.Tx, from, to string, forget bool) error {
		if !forget {
			if _, err := tx.Exec(ctx, `INSERT INTO rating_allowed_pairs (a, b, added_by, added_at)
				SELECT LEAST(CASE WHEN a = $1 THEN $2 ELSE a END, CASE WHEN b = $1 THEN $2 ELSE b END),
					GREATEST(CASE WHEN a = $1 THEN $2 ELSE a END, CASE WHEN b = $1 THEN $2 ELSE b END), added_by, added_at
				FROM rating_allowed_pairs WHERE (a = $1 OR b = $1) AND a <> $2 AND b <> $2
				ON CONFLICT (a, b) DO NOTHING`, from, to); err != nil {
				return err
			}
		}
		_, err := tx.Exec(ctx, `DELETE FROM rating_allowed_pairs WHERE a = $1 OR b = $1`, from)
		return err
	})
}
