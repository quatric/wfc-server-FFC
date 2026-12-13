package main

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// Batch 22 (owner: "let players choose what tier they are looking for opponents for ... Can you also add a tier list
// command?"; tier = team/vivosaur tier). Idempotent schema, run on every start (OpenStore).
const schema22 = `
-- vivosaur_tiers: the vivosaur tier list (/tierlist; mods set it with /mod tier-set, tierlist.go). One row per name,
-- unique ignoring case; tier is one of the configured tier_labels when it was set.
CREATE TABLE IF NOT EXISTS vivosaur_tiers (
	name text NOT NULL,
	tier text NOT NULL,
	note text NOT NULL DEFAULT '',
	updated_by text NOT NULL DEFAULT '',
	updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX IF NOT EXISTS vivosaur_tiers_name_ci ON vivosaur_tiers (lower(name));
-- tier: what a player on the looking-for-battle board wants to battle ("" = any tier; "A tier"; or their own words).
ALTER TABLE lfb_entries ADD COLUMN IF NOT EXISTS tier text NOT NULL DEFAULT '';
`

func init() {
	// The mod named as the last editor of a tier-list row follows the account, like error_codes.edited_by.
	memberRewriteHooks = append(memberRewriteHooks, func(ctx context.Context, tx pgx.Tx, from, to string, _ bool) error {
		_, err := tx.Exec(ctx, `UPDATE vivosaur_tiers SET updated_by = $2 WHERE updated_by = $1`, from, to)
		return err
	})
}

// VivoTier is one vivosaur_tiers row.
type VivoTier struct {
	Name, Tier, Note string
	UpdatedBy        string
	UpdatedAt        time.Time
}

// SetVivoTier adds or replaces the row of name (ignoring case; the new spelling is kept). created = it was new.
func (s *Store) SetVivoTier(ctx context.Context, v VivoTier) (created bool, err error) {
	err = s.pool.QueryRow(ctx, `INSERT INTO vivosaur_tiers (name, tier, note, updated_by, updated_at) VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT ((lower(name))) DO UPDATE SET name = EXCLUDED.name, tier = EXCLUDED.tier, note = EXCLUDED.note,
			updated_by = EXCLUDED.updated_by, updated_at = EXCLUDED.updated_at
		RETURNING (xmax = 0)`, v.Name, v.Tier, v.Note, v.UpdatedBy, v.UpdatedAt).Scan(&created)
	return created, err
}

// RemoveVivoTier deletes the row of name (ignoring case); ok=false when there was none.
func (s *Store) RemoveVivoTier(ctx context.Context, name string) (VivoTier, bool, error) {
	var v VivoTier
	err := s.pool.QueryRow(ctx, `DELETE FROM vivosaur_tiers WHERE lower(name) = lower($1)
		RETURNING name, tier, note, updated_by, updated_at`, name).Scan(&v.Name, &v.Tier, &v.Note, &v.UpdatedBy, &v.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return v, false, nil
	}
	return v, err == nil, err
}

// VivoTierByName: the row of name (ignoring case).
func (s *Store) VivoTierByName(ctx context.Context, name string) (VivoTier, bool, error) {
	var v VivoTier
	err := s.pool.QueryRow(ctx, `SELECT name, tier, note, updated_by, updated_at FROM vivosaur_tiers WHERE lower(name) = lower($1)`,
		name).Scan(&v.Name, &v.Tier, &v.Note, &v.UpdatedBy, &v.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return v, false, nil
	}
	return v, err == nil, err
}

// VivoTiers: every row, by name.
func (s *Store) VivoTiers(ctx context.Context) ([]VivoTier, error) {
	rows, err := s.pool.Query(ctx, `SELECT name, tier, note, updated_by, updated_at FROM vivosaur_tiers ORDER BY lower(name), name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []VivoTier
	for rows.Next() {
		var v VivoTier
		if err := rows.Scan(&v.Name, &v.Tier, &v.Note, &v.UpdatedBy, &v.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
