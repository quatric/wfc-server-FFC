package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"time"

	"github.com/bwmarrin/discordgo"
)

// The "Get started" panel (batch 17a, owner): `/setup panel:#channel` (admins, Manage Server; batch 21: in any approved server) posts ONE message there
// (batch 19: not pinned; it is kept the channel's last message, sticky.go) with four buttons: Link my game (the
// friend-code form, then the /link flow), My friend code, Connection help, How it works. Every answer is ephemeral. The
// channel and message id are kept in meta (panel_channel:<guild>, panel_msg:<guild>); the minute loop checks every
// panelCheckEvery that the message still exists and posts it again when it was deleted.

const (
	metaPanelChannel = "panel_channel:"
	metaPanelMsg     = "panel_msg:"
	panelCheckEvery  = 10 * time.Minute
)

var panelOption = &discordgo.ApplicationCommandOption{Type: discordgo.ApplicationCommandOptionChannel, Name: "panel",
	Description: "Post the \"Get started\" panel here", ChannelTypes: []discordgo.ChannelType{discordgo.ChannelTypeGuildText}}

// PanelMessage: the panel post (an embed, buttons, no pings). Batch 29 (owner: "I like all your suggestions"): the
// panel lives in #start-here and carries the live status line ("N online · M battling", the separate status embed is
// optional now) and a Leaderboard button; no emoji. statusLine "" = not known yet (left out).
func PanelMessage(statusLine string) *discordgo.MessageSend {
	// Batch 53 (wording audit W1): step 2 names the key step (adding the bot's code); "friend" suggested they must
	// already be friends.
	desc := "1. Select **Link my game**\n" +
		"2. Add the code it gives you in the game, then go online\n" +
		"3. Battle a linked player and report who won"
	if statusLine != "" {
		desc = "**" + statusLine + "**\n" + desc
	}
	return &discordgo.MessageSend{
		Embeds: []*discordgo.MessageEmbed{{
			Title:       "New here? Get started",
			Description: desc,
			Footer:      &discordgo.MessageEmbedFooter{Text: "Only you see the answers to these buttons."},
		}},
		Components: []discordgo.MessageComponent{discordgo.ActionsRow{Components: []discordgo.MessageComponent{
			discordgo.Button{Label: "Link my game", Style: discordgo.SuccessButton, CustomID: uxPrefix + "p:link"},
			discordgo.Button{Label: "My friend code", Style: discordgo.SecondaryButton, CustomID: uxPrefix + "p:code"},
			discordgo.Button{Label: "Connection help", Style: discordgo.SecondaryButton, CustomID: uxPrefix + "p:conn"},
			discordgo.Button{Label: "How it works", Style: discordgo.SecondaryButton, CustomID: uxPrefix + "p:how"},
			discordgo.Button{Label: "Leaderboard", Style: discordgo.SecondaryButton, CustomID: uxPrefix + "p:lb"},
		}}, discordgo.ActionsRow{Components: []discordgo.MessageComponent{
			// batch 40 (owner: "it should be a button like the other ones"): the feature list, privately
			discordgo.Button{Label: "What else?", Style: discordgo.SecondaryButton, CustomID: uxPrefix + "p:feat"},
		}}},
		AllowedMentions: noMentions(),
	}
}

// panelStatusLine: the status line the panel shows now ("" before the first status round).
func (b *Bot) panelStatusLine() string {
	b.status.mu.Lock()
	defer b.status.mu.Unlock()
	return b.status.panelLine
}

// refreshPanels: every server's panel edited in place to the new status line (batch 29; statusTick calls it only
// when the line changed). A panel that is gone is re-posted by checkPanel.
func (b *Bot) refreshPanels(ctx context.Context, line string) {
	store := b.uxKV()
	if store == nil {
		return
	}
	b.ux.postMu.Lock()
	defer b.ux.postMu.Unlock()
	m := PanelMessage(line)
	for _, g := range b.guildList() {
		ch, _ := store.Meta(ctx, metaPanelChannel+g.GuildID)
		id, _ := store.Meta(ctx, metaPanelMsg+g.GuildID)
		if ch == "" || id == "" {
			continue
		}
		if _, err := b.s.ChannelMessageEditComplex(&discordgo.MessageEdit{ID: id, Channel: ch, Embeds: &m.Embeds, Components: &m.Components,
			AllowedMentions: noMentions()}); err != nil {
			log.Printf("panel status in %s: %v", g.GuildID, err)
		}
	}
}

// onPanelButton: one of the panel's buttons; every answer is private.
func (b *Bot) onPanelButton(i *discordgo.InteractionCreate, g *GuildConfig, act string) {
	switch act {
	case "link":
		b.openLinkModal(i, "")
	case "code":
		b.deferPrivate(i)
		ctx, cancel := b.ctx()
		defer cancel()
		ps, err := b.api.Profiles(ctx, i.Member.User.ID)
		if err != nil {
			b.editReply(i, "The game server didn't answer. Try again in a minute.")
			return
		}
		text, _ := CodeText(ps, "")
		if len(ps) == 0 {
			text = "No game linked yet. Select **Link my game** first."
		}
		b.editReply(i, text)
	case "conn": // batch 20: the connection topic; DNS and Wi-Fi tips behind its button
		if err := b.respondPrivate(i, b.helpCard(g, i.Member, HelpConnection)); err != nil {
			log.Printf("panel connection help: %v", err)
		}
	case "how":
		if err := b.respondPrivate(i, b.helpCard(g, i.Member, "")); err != nil {
			log.Printf("panel help: %v", err)
		}
	case "feat": // batch 40: what else the bot does, privately
		if err := b.respondPrivate(i, &discordgo.InteractionResponseData{Embeds: []*discordgo.MessageEmbed{PlayerFeaturesEmbed()}}); err != nil {
			log.Printf("panel features: %v", err)
		}
	case "lb": // batch 29: the leaderboard, privately (the leaderboard channel is gone from the default layout)
		b.deferPrivate(i)
		ctx, cancel := b.ctx()
		defer cancel()
		text, comps, err := b.boardMessage(ctx, g.GuildID, BoardQuery{Scope: scopeAll, Sort: SortRating, Page: 1, Owner: i.Member.User.ID},
			i.Member.User.ID, false)
		if err != nil {
			b.editReply(i, "Couldn't read the leaderboard. Try again in a minute.")
			return
		}
		b.editReplyComps(i, text, comps)
	}
}

// setupPanel (/setup panel, Manage Server already checked): any approved server (batch 21). Stores the channel,
// removes the old panel (best effort) and posts the new one. Returns a refusal text, "" when done.
func (b *Bot) setupPanel(g *GuildConfig, ch string) string {
	store := b.uxKV()
	if ch == "" || store == nil {
		return "Pick a text channel."
	}
	ctx, cancel := b.ctx()
	defer cancel()
	b.ux.postMu.Lock() // the minute loop's check: one panel
	defer b.ux.postMu.Unlock()
	oldCh, _ := store.Meta(ctx, metaPanelChannel+g.GuildID)
	oldMsg, _ := store.Meta(ctx, metaPanelMsg+g.GuildID)
	if oldCh != "" && oldMsg != "" {
		_ = b.s.ChannelMessageDelete(oldCh, oldMsg)
	}
	if err := store.SetMeta(ctx, metaPanelMsg+g.GuildID, ""); err != nil {
		return "Couldn't save that. Try again."
	}
	if err := store.SetMeta(ctx, metaPanelChannel+g.GuildID, ch); err != nil {
		return "Couldn't save that. Try again."
	}
	b.stickyChannelsChanged() // batch 52 (bot audit UX-14)
	if note := b.postPanel(ctx, g.GuildID, ch); note != "" {
		return note
	}
	return ""
}

// postPanel posts the panel in ch and stores its id. Returns a problem text, "" when it was posted.
func (b *Bot) postPanel(ctx context.Context, guildID, ch string) string {
	msg, err := b.s.ChannelMessageSendComplex(ch, silent(PanelMessage(b.panelStatusLine())))
	if err != nil {
		log.Printf("panel post in %s: %v", guildID, err)
		b.forgetChannelIfGone(ctx, b.uxKV(), metaPanelChannel+guildID, err) // batch 52 (bot audit UX-10)
		return "Couldn't post the panel in <#" + ch + "> (can I send messages there?)."
	}
	if err := b.uxKV().SetMeta(ctx, metaPanelMsg+guildID, msg.ID); err != nil {
		log.Printf("panel id: %v", err)
	}
	return ""
}

// checkPanel: every server's panel still exists; posted again when it was deleted (or never posted).
func (b *Bot) checkPanel(ctx context.Context) {
	store := b.uxKV()
	if store == nil {
		return
	}
	b.ux.postMu.Lock()
	defer b.ux.postMu.Unlock()
	for _, g := range b.guildList() {
		ch, err := store.Meta(ctx, metaPanelChannel+g.GuildID)
		if err != nil || ch == "" {
			continue
		}
		msgID, _ := store.Meta(ctx, metaPanelMsg+g.GuildID)
		if msgID != "" {
			_, err := b.s.ChannelMessage(ch, msgID)
			var re *discordgo.RESTError
			if err == nil || !errors.As(err, &re) || re.Response == nil || re.Response.StatusCode != http.StatusNotFound {
				continue // there (or Discord didn't answer: checked again later)
			}
			log.Printf("panel in %s was deleted: posting it again", g.GuildID)
		}
		b.postPanel(ctx, g.GuildID, ch)
	}
}

// panelSetupLine: the /setup reply line for the panel.
func (b *Bot) panelSetupLine(g *GuildConfig) string {
	store := b.uxKV()
	if store == nil {
		return ""
	}
	ctx, cancel := b.ctx()
	defer cancel()
	if ch, _ := store.Meta(ctx, metaPanelChannel+g.GuildID); ch != "" {
		return "\nGet-started panel: <#" + ch + ">"
	}
	return "\nGet-started panel: not set"
}
