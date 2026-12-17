package main

import (
	"context"
	"log"
	"time"

	"github.com/bwmarrin/discordgo"
)

// Rating-tier roles (batch 17b, owner): OPTIONAL twice over. A server gives them only when the config says so
// (rating_tiers.guilds; off everywhere by default), and a player only gets one after `/settings rating_tier:on`
// (off by default; table rating_tier_optin). The tier is the highest band of rating_tiers.tiers (default Bronze 0,
// Silver 1000, Gold 1100, Platinum 1200) whose min the player's shown rating reaches, once they are established
// (batch 42, rules42.go: like the leaderboard). Banned and deleted players get none. The roles ("FFC Bronze", ...) are
// created when missing, never mentionable and never hoisted, and found again by their stored id (tier_roles), never
// deleted. Checked every tierSyncEvery and right after /settings. `rating_tier:off` (or /forget-me, or /admin transfer
// for the old account) removes the role at the next check.

const tierSyncEvery = 15 * time.Minute

// TierFor: the tier index for a rating (-1 = none: not established yet, rules42.go).
func TierFor(tiers []Tier, p *PlayerRating, r RatingRules) int {
	if !r.EstablishedPlayer(p) {
		return -1
	}
	best := -1
	for k, t := range tiers {
		if Shown(p.Rating) >= t.Min {
			best = k
		}
	}
	return best
}

var tierSettingOption = &discordgo.ApplicationCommandOption{Type: discordgo.ApplicationCommandOptionString, Name: "rating_tier",
	Description: "A role for your rating tier (Bronze, Silver, ...) in servers that use them",
	Choices:     []*discordgo.ApplicationCommandOptionChoice{{Name: "on", Value: "on"}, {Name: "off", Value: "off"}}}

// settingsTier17b: the /settings hook. Saves rating_tier when given and returns the reply line for it.
func (b *Bot) settingsTier17b(ctx context.Context, user string, opts []*discordgo.ApplicationCommandInteractionDataOption) string {
	if b.store == nil {
		return ""
	}
	if v := optString(opts, "rating_tier"); v == "on" || v == "off" {
		if err := b.store.SetTierOptIn(ctx, user, v == "on"); err != nil {
			log.Printf("tier opt-in: %v", err)
			return "\n· rating tier role: couldn't save that. Try again."
		}
		b.goTiers() // the role follows within seconds (and at every check)
	}
	on, err := b.store.TierOptIn(ctx, user)
	if err != nil {
		return ""
	}
	anyServer := false
	for _, g := range b.guildList() {
		anyServer = anyServer || b.cfg().TiersIn(g.GuildID)
	}
	switch {
	case !on:
		return "\n· rating tier role: off (`/settings rating_tier:on` for a Bronze/Silver/Gold/… role)"
	case !anyServer:
		return "\n· rating tier role: on (no server uses tier roles yet)"
	}
	return "\n· rating tier role: on (where a server uses them, after 5 rated matches)"
}

// tierTick: start a tier check every tierSyncEvery (in the background: role changes are paced).
func (b *Bot) tierTick() {
	b.b17.mu.Lock()
	due := b.now().Sub(b.b17.tierAt) >= tierSyncEvery
	if due {
		b.b17.tierAt = b.now()
	}
	b.b17.mu.Unlock()
	if due {
		b.goTiers()
	}
}

// goTiers runs a tier check in the background (at once in tests).
func (b *Bot) goTiers() {
	if b.b17.sync {
		b.syncTiers()
		return
	}
	go safely("tier roles sync", b.syncTiers)
}

// syncTiers gives every opted-in member of each tier server exactly their tier's role and takes tier roles from
// members who opted out. One run at a time. Batch 52 (bot audit R11): a request while a run is going is not dropped:
// it marks a rerun, and the running sync goes once more when it is done (a /settings rating_tier change made during
// a sync waited for the next 15-minute one).
func (b *Bot) syncTiers() {
	b.b17.tierRerun.Store(true)
	for b.b17.tierRerun.Load() && b.b17.tierMu.TryLock() {
		b.b17.tierRerun.Store(false)
		func() {
			defer b.b17.tierMu.Unlock()
			b.syncTiersOnce()
		}()
	}
}

// syncTiersOnce is one tier-role sync (caller holds tierMu).
func (b *Bot) syncTiersOnce() {
	cfg := b.cfg()
	var guilds []GuildConfig
	for _, g := range b.guildList() {
		if cfg.TiersIn(g.GuildID) {
			guilds = append(guilds, g)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	rows, err := b.store.TierOptIns(ctx)
	if err != nil || len(rows) == 0 {
		return
	}
	ratings, err := b.store.Ratings(ctx)
	if err != nil {
		return
	}
	banned := b.bannedSet(ctx)
	tiers := cfg.TierList()
	done := true
	for _, g := range guilds {
		roles, err := b.ensureTierRoles(ctx, g.GuildID, tiers)
		if err != nil {
			log.Printf("tier roles in %s: %v", g.GuildID, err)
			done = false
			continue
		}
		for _, r := range rows {
			want := -1
			if r.On && !r.Gone && !banned[r.ID] && !IsTombstone(r.ID) {
				want = TierFor(tiers, ratings[r.ID], b.cfg().RatingRules())
			}
			mem, err := b.s.GuildMember(g.GuildID, r.ID)
			if err != nil {
				continue // not in this server
			}
			if !b.applyTier(g.GuildID, mem, roles, want) {
				done = false
			}
		}
	}
	if done {
		_ = b.store.DropGoneTierOptIns(ctx) // their roles are off everywhere now
	}
}

// ensureTierRoles: the role id of each tier in guild (index = tier), creating missing ones (never mentionable) and
// making existing ones unmentionable.
func (b *Bot) ensureTierRoles(ctx context.Context, guildID string, tiers []Tier) ([]string, error) {
	existing, err := b.s.GuildRoles(guildID)
	if err != nil {
		return nil, err
	}
	stored, err := b.store.TierRoles(ctx, guildID)
	if err != nil {
		return nil, err
	}
	byID := map[string]*discordgo.Role{}
	for _, r := range existing {
		byID[r.ID] = r
	}
	out := make([]string, len(tiers))
	for k, t := range tiers {
		if id := stored[t.Name]; id != "" && byID[id] != nil {
			if byID[id].Mentionable {
				no := false
				if _, err := b.s.GuildRoleEdit(guildID, id, &discordgo.RoleParams{Mentionable: &no}); err != nil {
					log.Printf("tier role %s unmentionable: %v", id, err)
				}
			}
			out[k] = id
			continue
		}
		hoist, mentionable := false, false
		r, err := b.s.GuildRoleCreate(guildID, &discordgo.RoleParams{Name: t.Name, Hoist: &hoist, Mentionable: &mentionable})
		if err != nil {
			return nil, err
		}
		if err := b.store.SetTierRole(ctx, guildID, t.Name, r.ID); err != nil {
			// Batch 52 (bot audit R12): the new role isn't remembered, so it is deleted (each sync made another).
			if derr := b.s.GuildRoleDelete(guildID, r.ID); derr != nil {
				log.Printf("delete unsaved tier role %s in %s: %v", r.ID, guildID, derr)
			}
			return nil, err
		}
		out[k] = r.ID
	}
	return out, nil
}

// applyTier: the member ends up with exactly the role of tier want among the tier roles (-1 = none). ok=false when a
// change failed (retried at the next check).
func (b *Bot) applyTier(guildID string, mem *discordgo.Member, roles []string, want int) bool {
	has := map[string]bool{}
	for _, r := range mem.Roles {
		has[r] = true
	}
	ok := true
	for k, rid := range roles {
		switch {
		case k == want && !has[rid]:
			if err := b.s.GuildMemberRoleAdd(guildID, mem.User.ID, rid); err != nil {
				log.Printf("add tier role: %v", err)
				ok = false
			}
			b.tierPace()
		case k != want && has[rid]:
			if err := b.s.GuildMemberRoleRemove(guildID, mem.User.ID, rid); err != nil {
				log.Printf("remove tier role: %v", err)
				ok = false
			}
			b.tierPace()
		}
	}
	return ok
}

func (b *Bot) tierPace() {
	if !b.noPace {
		time.Sleep(rolePace)
	}
}
