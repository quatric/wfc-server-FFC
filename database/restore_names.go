package database

import (
	"context"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/jackc/pgx/v5"
	"golang.org/x/text/unicode/norm"

	"wwfc/common"
)

// Batch 112 (owner: "the name field should accept names EXACTLY how they show in game"): a player types the name as it
// looks on the DS, but a phone or PC writes some of it with other characters: the Japanese game stores Latin letters
// full-width, keyboards turn ' and - into other signs, and the DS's own symbols can't be typed at all. So the typed name is
// compared with the names of the recent profiles in steps, and the first step that finds any decides.
var restoreNameSteps = []func(string) string{
	func(s string) string { return s },
	func(s string) string { return strings.TrimSpace(norm.NFKC.String(s)) }, // letter width, composed kana
	restoreNameLook,
	func(s string) string { return strings.ToLower(restoreNameLook(s)) },
}

var restoreNameSigns = strings.NewReplacer("\u2018", "'", "\u2019", "'", "`", "'", "\u00b4", "'", "\u2032", "'", "\u201c", `"`, "\u201d", `"`,
	"\u301c", "~", "\u2010", "-", "\u2011", "-", "\u2013", "-", "\u2014", "-", "\u2212", "-", "\u30fc", "-")

// restoreNameLook drops what can't be typed or seen (symbols, the DS's private characters, spaces) and unites signs that
// look alike. A name made of symbols only keeps them.
func restoreNameLook(s string) string {
	s = restoreNameSigns.Replace(norm.NFKC.String(restoreNameSigns.Replace(s)))
	out := strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || unicode.In(r, unicode.So, unicode.Co, unicode.Cf, unicode.Cc, unicode.Mn) {
			return -1
		}
		return r
	}, s)
	if out == "" {
		return strings.TrimSpace(s)
	}
	return out
}

// matchRestoreNames returns the stored names that typed stands for.
func matchRestoreNames(typed string, stored []string) []string {
	for _, step := range restoreNameSteps {
		want := step(typed)
		if want == "" {
			continue
		}
		var out []string
		for _, s := range stored {
			if step(s) == want {
				out = append(out, s)
			}
		}
		if len(out) > 0 {
			return out
		}
	}
	return []string{}
}

// restoreNames returns the stored names that typed stands for, among the recent profiles that could still be restored.
// Batch 113: first only those of a game version the friend code belongs to, so a player of the other version with the same
// name is not taken for this one (games = that version's codes); if none of them matches, all of them (games = nil), and a
// mistyped code still gets its own answer.
func restoreNames(ctx context.Context, tx pgx.Tx, typed, friendCode string, since time.Time) (names, games []string, err error) {
	rows, err := tx.Query(ctx, `SELECT DISTINCT last_ingamesn, left(gsbrcd, 4) FROM users WHERE created_at >= $1 AND last_ingamesn IS NOT NULL
AND NOT EXISTS (SELECT 1 FROM match_results WHERE pid_a = users.profile_id OR pid_b = users.profile_id)`, since)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	var all, fits []string
	for rows.Next() {
		var name, game string
		if err := rows.Scan(&name, &game); err != nil {
			return nil, nil, err
		}
		if !slices.Contains(all, name) {
			all = append(all, name)
		}
		if len(game) != 4 {
			continue
		}
		if _, ok := common.FriendCodePID(friendCode, game); ok {
			fits = append(fits, name)
			if !slices.Contains(games, game) {
				games = append(games, game)
			}
		}
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	if names = matchRestoreNames(typed, slices.Compact(slices.Sorted(slices.Values(fits)))); len(names) > 0 {
		return names, games, nil
	}
	return matchRestoreNames(typed, all), nil, nil
}
