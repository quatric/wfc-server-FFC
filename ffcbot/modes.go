package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"
	"github.com/jackc/pgx/v5"
)

// Batch 125 (bot overhaul step 6, owner 2026-12-21): Ranked or Casual. Each player picks one with a button on the settings
// card (Casual until they do). A match counts for ratings only if both were Ranked when it started. Any other match is
// casual: not posted, no score asked, no rating or match XP; the players see it in their match list with what the game server saw
// (serverresults.go). A set of a running tournament is never casual. Off until "rating_modes" is true in ffcbot.json;
// while it is off, every match counts as before.

type Batch125 struct {
	RatingModes bool `json:"rating_modes,omitempty"`
}

// schema125: every choice with its time, so a match goes by the choice at its start, whatever was pressed since.
const schema125 = `
CREATE TABLE IF NOT EXISTS member_modes (
	discord_id text NOT NULL,
	at timestamptz NOT NULL,
	ranked boolean NOT NULL,
	PRIMARY KEY (discord_id, at)
);
`

const (
	SkipCasual     = "casual" // matches.skip_reason of a casual match
	RankedRoleName = "Ranked"
)

// SetMode records player id's choice from at on.
func (s *Store) SetMode(ctx context.Context, id string, ranked bool, at time.Time) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO member_modes (discord_id, at, ranked) VALUES ($1, $2, $3)
		ON CONFLICT (discord_id, at) DO UPDATE SET ranked = EXCLUDED.ranked`, id, at, ranked)
	return err
}

// RankedAt: whether player id was Ranked at t (false = Casual, also when they never chose).
func (s *Store) RankedAt(ctx context.Context, id string, t time.Time) (bool, error) {
	var r bool
	err := s.pool.QueryRow(ctx, `SELECT ranked FROM member_modes WHERE discord_id = $1 AND at <= $2 ORDER BY at DESC LIMIT 1`, id, t).Scan(&r)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return r, err
}

func init() {
	// /forget-me deletes the choices; a transfer moves them (the new account's own ones win).
	memberRewriteHooks = append(memberRewriteHooks, func(ctx context.Context, tx pgx.Tx, from, to string, forget bool) error {
		if !forget {
			if _, err := tx.Exec(ctx, `INSERT INTO member_modes (discord_id, at, ranked) SELECT $2, at, ranked FROM member_modes
				WHERE discord_id = $1 AND NOT EXISTS (SELECT 1 FROM member_modes WHERE discord_id = $2)`, from, to); err != nil {
				return err
			}
		}
		_, err := tx.Exec(ctx, `DELETE FROM member_modes WHERE discord_id = $1`, from)
		return err
	})
}

// isCasual: m is a casual match (see the top of this file). An error means it can't be told yet: the caller tries again.
func (b *Bot) isCasual(ctx context.Context, m *Match) (bool, error) {
	if !b.cfg().RatingModes {
		return false, nil
	}
	for _, id := range []string{m.A, m.B} {
		ranked, err := b.store.RankedAt(ctx, id, m.StartedAt)
		if err != nil {
			return false, err
		}
		if ranked {
			continue
		}
		set, err := b.inTournamentSet(ctx, m)
		return !set, err
	}
	return false, nil
}

// inTournamentSet: m's players have an open set in a running tournament (looks only; postMatch attaches it).
func (b *Bot) inTournamentSet(ctx context.Context, m *Match) (bool, error) {
	ts, err := b.store.RunningTournaments(ctx)
	if err != nil {
		return false, err
	}
	for _, t := range ts {
		ms, err := b.store.TMatches(ctx, t.ID)
		if err != nil {
			return false, err
		}
		if FindSetForPair(ms, m.A, m.B, m.StartedAt) != nil {
			return true, nil
		}
	}
	return false, nil
}

// CasualLine: a casual match in who's match list: what the game server saw, from who's side.
func CasualLine(m *Match, who string) string {
	s, ok := ParseServerSaw(m.ServerSaw)
	if !ok {
		return "casual"
	}
	if m.A != who {
		s.A, s.B, s.GA, s.GB = s.B, s.A, s.GB, s.GA
	}
	line := "casual"
	if s.Total() > 0 {
		line += fmt.Sprintf(" · battles %d–%d", s.A, s.B)
		if s.D > 0 {
			line += ", " + plural(s.D, "draw", "draws")
		}
	}
	if n := s.GA + s.GB + s.Unclear; n > 0 {
		line += fmt.Sprintf(" · %d without a sure winner", n)
	}
	return line
}

// CasualRecord: player id's battles in casual matches as the game server saw them; only sure results.
func (s *Store) CasualRecord(ctx context.Context, id string) (Score, error) {
	var r Score
	err := s.pool.QueryRow(ctx, `SELECT count(*) FILTER (WHERE (m.a_discord = $1) = (g.winner = 'a') AND g.winner IN ('a', 'b')),
		count(*) FILTER (WHERE (m.a_discord = $1) <> (g.winner = 'a') AND g.winner IN ('a', 'b')), count(*) FILTER (WHERE g.winner = 'd')
		FROM server_games g JOIN matches m ON m.id = g.match_id
		WHERE m.skip_reason = $2 AND NOT g.guessed AND (m.a_discord = $1 OR m.b_discord = $1)`, id, SkipCasual).Scan(&r.A, &r.B, &r.D)
	return r, err
}

// CasualRecordLine for the profile ("" = no casual battle with a sure result).
func CasualRecordLine(r Score) string {
	if r.Total() == 0 {
		return ""
	}
	line := fmt.Sprintf("Casual battles: %d won, %d lost", r.A, r.B)
	if r.D > 0 {
		line += ", " + plural(r.D, "draw", "draws")
	}
	return line
}

// ModeLine and modeButton: the player's choice on the settings card.
func ModeLine(ranked bool) string {
	if ranked {
		return "Matches: **Ranked** (rated when your opponent is Ranked too)"
	}
	return "Matches: **Casual** (not rated, not posted, no score to report)"
}

func modeButton(ranked bool, user string) discordgo.MessageComponent {
	if ranked {
		return discordgo.Button{Label: "Switch to Casual", Style: discordgo.SecondaryButton, CustomID: settingsID("casual", user)}
	}
	return discordgo.Button{Label: "Switch to Ranked", Style: discordgo.SuccessButton, CustomID: settingsID("ranked", user)}
}

// setMode saves the choice and gives or takes the Ranked role in server gid: the settings card's first line.
func (b *Bot) setMode(ctx context.Context, gid string, member *discordgo.Member, ranked bool) string {
	if !b.cfg().RatingModes {
		return StaleButtonText
	}
	if err := b.store.SetMode(ctx, member.User.ID, ranked, b.now()); err != nil {
		log.Printf("mode %s: %v", member.User.ID, err)
		return "Couldn't save that. Try again."
	}
	head := "**Saved.** It counts from your next match."
	if !b.setRankedRole(ctx, gid, member.User.ID, ranked) {
		head += " The bot couldn't change your Ranked role here (it needs Manage Roles); your choice counts anyway."
	}
	return head
}

// setRankedRole: the Ranked role only shows the choice; the saved one decides. false = the role couldn't be changed.
func (b *Bot) setRankedRole(ctx context.Context, gid, user string, on bool) bool {
	key := "ranked_role:" + gid
	id, err := b.store.Meta(ctx, key)
	if err != nil {
		log.Printf("ranked role in %s: %v", gid, err)
		return false
	}
	if id != "" {
		if roles, err := b.s.GuildRoles(gid); err == nil {
			found := false
			for _, r := range roles {
				found = found || r.ID == id
			}
			if !found { // deleted by hand
				id = ""
			}
		}
	}
	if id == "" {
		if !on {
			return true
		}
		no, none := false, int64(0)
		r, err := b.s.GuildRoleCreate(gid, &discordgo.RoleParams{Name: RankedRoleName, Hoist: &no, Mentionable: &no, Permissions: &none})
		if err != nil {
			b.modLogOnce(ctx, gid, "ranked:role", fmt.Sprintf("Couldn't create the \"%s\" role (%s). Give the bot **Manage Roles**.", RankedRoleName, discordReason(err)))
			return false
		}
		if err := b.store.SetMeta(ctx, key, r.ID); err != nil {
			log.Printf("ranked role id: %v", err)
		}
		id = r.ID
	}
	if on {
		err = b.s.GuildMemberRoleAdd(gid, user, id)
	} else {
		err = b.s.GuildMemberRoleRemove(gid, user, id)
	}
	if err != nil {
		log.Printf("ranked role %s %s: %v", gid, user, err)
	}
	return err == nil
}

// FeatureList is the pinned feature list; with the modes on, its first Playing line says what is posted.
func FeatureList(modes bool) string {
	if !modes {
		return FeatureListText
	}
	return strings.Replace(FeatureListText, featureListPlaying,
		"• **Ranked or Casual**: pick one in `/settings`. When both players are Ranked, the match is posted and rated. Any other match is casual: no post, no score to report.\n"+
			"• After a ranked match, just select **Agree**, or **Report score** if it's off.\n", 1)
}

const featureListPlaying = "• Battles between linked players post by themselves. Just select **Agree**, or **Report score** if it's off.\n"
