package main

import (
	"context"
	"fmt"
	"log"

	"github.com/bwmarrin/discordgo"
)

// /mod rating allow-pair|remove-pair (batch 42, rules42.go): the allow-list for the same console / same home
// connection rule (siblings, friends on one Wi-Fi). Any mod; every change goes to the mod log. It only lifts that
// rule: the daily and weekly caps still apply. Sessions already final keep their rated status (elo.go: frozen).

const (
	ratingGroup     = "rating"
	ratingAllowSub  = "allow-pair"
	ratingRemoveSub = "remove-pair"
)

func init() {
	pairOpts := func() []*discordgo.ApplicationCommandOption {
		return []*discordgo.ApplicationCommandOption{
			{Type: discordgo.ApplicationCommandOptionUser, Name: "a", Description: "One player", Required: true},
			{Type: discordgo.ApplicationCommandOptionUser, Name: "b", Description: "The other player", Required: true},
		}
	}
	modCommand.Options = append(modCommand.Options, &discordgo.ApplicationCommandOption{
		Type: discordgo.ApplicationCommandOptionSubCommandGroup, Name: ratingGroup,
		Description: "Siblings or housemates: let a pair's matches on one console or connection count",
		Options: []*discordgo.ApplicationCommandOption{
			{Type: discordgo.ApplicationCommandOptionSubCommand, Name: ratingAllowSub,
				Description: "Let two players' matches count from one console or home connection", Options: pairOpts()},
			{Type: discordgo.ApplicationCommandOptionSubCommand, Name: ratingRemoveSub,
				Description: "Take a pair off that list again", Options: pairOpts()},
		}})
}

// RatingPairReply: the mod's reply (at most 2 lines). allow: allow-pair; changed: the list changed.
func RatingPairReply(a, b string, allow, changed bool) string {
	switch {
	case allow && changed:
		return fmt.Sprintf("%s and %s can now play rated from one console or home connection.\nThe daily and weekly limits still apply.", mention(a), mention(b))
	case allow:
		return fmt.Sprintf("%s and %s were already allowed.", mention(a), mention(b))
	case changed:
		return fmt.Sprintf("Removed: matches of %s and %s from one console or home connection won't count for rating again.", mention(a), mention(b))
	}
	return fmt.Sprintf("%s and %s weren't on the list.", mention(a), mention(b))
}

// cmdRatingPair: /mod rating <sub> a b.
func (b *Bot) cmdRatingPair(i *discordgo.InteractionCreate, g *GuildConfig, opts []*discordgo.ApplicationCommandInteractionDataOption) {
	if !CanModerate(g, i.Member) {
		b.replyEphemeral(i, onlyModsText(g))
		return
	}
	if len(opts) != 1 || (opts[0].Name != ratingAllowSub && opts[0].Name != ratingRemoveSub) {
		return
	}
	allow := opts[0].Name == ratingAllowSub
	pa, pb := optUserID(opts[0].Options, "a"), optUserID(opts[0].Options, "b")
	if pa == "" || pb == "" || pa == pb {
		b.replyEphemeral(i, "Pick two different players.")
		return
	}
	if b.store == nil {
		b.replyEphemeral(i, "Couldn't save that. Try again.")
		return
	}
	ctx, cancel := b.ctx()
	defer cancel()
	mod := i.Member.User.ID
	var changed bool
	var err error
	if allow {
		changed, err = b.store.AllowPair(ctx, pa, pb, mod, b.now())
	} else {
		changed, err = b.store.RemovePair(ctx, pa, pb)
	}
	if err != nil {
		log.Printf("rating pair: %v", err)
		b.replyEphemeral(i, "Couldn't save that. Try again.")
		return
	}
	if changed {
		verb := "allowed %s and %s to play rated from one console or home connection"
		if !allow {
			verb = "removed %s and %s from the same console / connection allow-list"
		}
		b.modLogAll(ctx, fmt.Sprintf("%s "+verb+" (in %s).", mention(mod), mention(pa), mention(pb), b.serverLabel(g.GuildID)))
		b.rerenderPair(ctx, pa, pb) // the open posts' note follows the list
	}
	b.replyEphemeral(i, RatingPairReply(pa, pb, allow, changed))
}

// rerenderPair edits the open posts of the pair (their "won't count" note).
func (b *Bot) rerenderPair(ctx context.Context, pa, pb string) {
	open, err := b.store.OpenMatches(ctx)
	if err != nil {
		return
	}
	for _, m := range open {
		if pairKey(m.A, m.B) == pairKey(pa, pb) && m.SameOrigin {
			b.render(ctx, m)
		}
	}
}
