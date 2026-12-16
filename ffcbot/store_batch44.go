package main

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

// Batch 44 tables and columns (tiers44.go). Idempotent, additive.
//
//	matches.tier          the final outcome's tier ("" = none), a copy of the tier in matches.outcome for queries and
//	                      the export (written with the report; the claims carry each side's tier: "s3-1-0/A")
//	matches.board_tier    both players were on the looking-for-battle board for this tier when the session started:
//	                      the tier the report card starts with ("" = none)
//	matches.tier_delta_a/b, tier_after_a/b   a rated match with a tier: the change and the rating after it in that tier
//	ratings_tier          one row per player and tier they have rated matches in (the replay's PlayerRating.Tiers;
//	                      rebuilt with ratings by every replay)
//
// Why a separate table, not a tier column in the ratings key: every existing reader of ratings (the leaderboard,
// /profile, the rating-tier roles, the Beat #1 badge, tournaments seeding) keeps reading the combined rating by
// discord_id unchanged, and the replay writes both tables in one transaction.
const schema44 = `
ALTER TABLE matches ADD COLUMN IF NOT EXISTS tier text NOT NULL DEFAULT '';
ALTER TABLE matches ADD COLUMN IF NOT EXISTS board_tier text NOT NULL DEFAULT '';
ALTER TABLE matches ADD COLUMN IF NOT EXISTS tier_delta_a int NOT NULL DEFAULT 0;
ALTER TABLE matches ADD COLUMN IF NOT EXISTS tier_delta_b int NOT NULL DEFAULT 0;
ALTER TABLE matches ADD COLUMN IF NOT EXISTS tier_after_a double precision NOT NULL DEFAULT 0;
ALTER TABLE matches ADD COLUMN IF NOT EXISTS tier_after_b double precision NOT NULL DEFAULT 0;
CREATE TABLE IF NOT EXISTS ratings_tier (
	discord_id text NOT NULL, tier text NOT NULL,
	rating double precision NOT NULL, rated int NOT NULL,
	wins int NOT NULL DEFAULT 0, losses int NOT NULL DEFAULT 0, draws int NOT NULL DEFAULT 0,
	opponents int NOT NULL DEFAULT 0, last_rated_at timestamptz,
	PRIMARY KEY (discord_id, tier)
);
`

// saveTierRatings replaces ratings_tier with the replay's tier ratings (inside SaveReplay's transaction).
func saveTierRatings(ctx context.Context, tx pgx.Tx, players map[string]*PlayerRating) error {
	if _, err := tx.Exec(ctx, `DELETE FROM ratings_tier`); err != nil {
		return err
	}
	for _, p := range players {
		for t, tp := range p.Tiers {
			if _, err := tx.Exec(ctx, `INSERT INTO ratings_tier (discord_id, tier, rating, rated, wins, losses, draws, opponents,
				last_rated_at) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`, p.DiscordID, t, tp.Rating, tp.Rated, tp.Wins, tp.Losses,
				tp.Draws, tp.Opponents, nullTime(tp.LastRatedAt)); err != nil {
				return err
			}
		}
	}
	return nil
}

// loadTierRatings attaches ratings_tier to the combined ratings (Ratings).
func (s *Store) loadTierRatings(ctx context.Context, out map[string]*PlayerRating) error {
	rows, err := s.pool.Query(ctx, `SELECT discord_id, tier, rating, rated, wins, losses, draws, opponents, last_rated_at FROM ratings_tier`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var tp PlayerRating
		var t string
		var last *time.Time
		if err := rows.Scan(&tp.DiscordID, &t, &tp.Rating, &tp.Rated, &tp.Wins, &tp.Losses, &tp.Draws, &tp.Opponents, &last); err != nil {
			return err
		}
		if last != nil {
			tp.LastRatedAt = *last
		}
		p := out[tp.DiscordID]
		if p == nil { // never written by the replay (a tier rating implies a combined one); kept readable anyway
			p = &PlayerRating{DiscordID: tp.DiscordID, Rating: StartRating}
			out[tp.DiscordID] = p
		}
		if p.Tiers == nil {
			p.Tiers = map[string]*PlayerRating{}
		}
		p.Tiers[t] = &tp
	}
	return rows.Err()
}

// SetBoardTier stores the board prefill of a recorded session.
func (s *Store) SetBoardTier(ctx context.Context, id int64, tier string) error {
	_, err := s.pool.Exec(ctx, `UPDATE matches SET board_tier = $2 WHERE id = $1`, id, tier)
	return err
}

// LFBTiersAt: the board tier of each of ids whose entry was listed at t (made at or before t and not run out).
func (s *Store) LFBTiersAt(ctx context.Context, t time.Time, ids ...string) (map[string]string, error) {
	rows, err := s.pool.Query(ctx, `SELECT discord_id, tier FROM lfb_entries WHERE discord_id = ANY($1) AND since <= $2 AND expires_at > $2`,
		ids, t)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var id, tier string
		if err := rows.Scan(&id, &tier); err != nil {
			return nil, err
		}
		out[id] = tier
	}
	return out, rows.Err()
}

func init() {
	// A transfer or /forget-me drops the account's tier ratings (the next replay rebuilds them, like ratings).
	memberRewriteHooks = append(memberRewriteHooks, func(ctx context.Context, tx pgx.Tx, from, to string, forget bool) error {
		_, err := tx.Exec(ctx, `DELETE FROM ratings_tier WHERE discord_id = $1`, from)
		return err
	})
}
