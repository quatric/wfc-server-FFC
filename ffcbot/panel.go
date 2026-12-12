package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"time"

	"github.com/bwmarrin/discordgo"
)

// The "Get started" panel (batch 17a, owner): `/setup panel:#channel` (main-server admins) posts ONE message there,
// pinned when the bot may, with four buttons: Link my game (the friend-code form, then the /link flow), My friend
// code, Connection help, How it works. Every answer is ephemeral. The channel and message id are kept in meta
// (panel_channel:<guild>, panel_msg:<guild>); the minute loop checks every panelCheckEvery that the message still
// exists and posts (and pins) it again when it was deleted.

const (
	metaPanelChannel = "panel_channel:"
	metaPanelMsg     = "panel_msg:"
	panelCheckEvery  = 10 * time.Minute
)

var panelOption = &discordgo.ApplicationCommandOption{Type: discordgo.ApplicationCommandOptionChannel, Name: "panel",
	Description: "Main server: post the pinned \"Get started\" panel here", ChannelTypes: []discordgo.ChannelType{discordgo.ChannelTypeGuildText}}

// PanelMessage: the panel post (an embed, buttons, no pings).
func PanelMessage() *discordgo.MessageSend {
	return &discordgo.MessageSend{
		Embeds: []*discordgo.MessageEmbed{{
			Title: "👋 New here? Get started with FFC BOT",
			Description: "**1. Link** your game: press **Link my game** and type your friend code.\n" +
				"**2. Connect**: go online from the game's Wi-Fi menu. Trouble? Press **Connection help**.\n" +
				"**3. Battle** a linked friend for 2+ minutes, then report who won on the post.",
			Footer: &discordgo.MessageEmbedFooter{Text: "Only you see the answers to these buttons."},
		}},
		Components: []discordgo.MessageComponent{discordgo.ActionsRow{Components: []discordgo.MessageComponent{
			discordgo.Button{Label: "Link my game", Style: discordgo.SuccessButton, CustomID: uxPrefix + "p:link", Emoji: &discordgo.ComponentEmoji{Name: "🔗"}},
			discordgo.Button{Label: "My friend code", Style: discordgo.SecondaryButton, CustomID: uxPrefix + "p:code"},
			discordgo.Button{Label: "Connection help", Style: discordgo.SecondaryButton, CustomID: uxPrefix + "p:conn"},
			discordgo.Button{Label: "How it works", Style: discordgo.SecondaryButton, CustomID: uxPrefix + "p:how"},
		}}},
		AllowedMentions: noMentions(),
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
			text = "You haven't linked a profile yet. Press **Link my game** first."
		}
		b.editReply(i, text)
	case "conn":
		text := HelpTopic(g, HelpConnection) + "\n\n" + DNSText(b.cfg().DNSIP)
		if err := b.respondPrivate(i, &discordgo.InteractionResponseData{Embeds: []*discordgo.MessageEmbed{{Description: truncRunes(text, 4000)}}}); err != nil {
			log.Printf("panel connection help: %v", err)
		}
	case "how":
		if err := b.respondPrivate(i, b.helpCard(g, i.Member, "")); err != nil {
			log.Printf("panel help: %v", err)
		}
	}
}

// setupPanel (/setup panel, Manage Server already checked): main server only. Stores the channel, removes the old
// panel (best effort) and posts the new one. Returns a refusal text, "" when done.
func (b *Bot) setupPanel(g *GuildConfig, ch string) string {
	if !g.Main {
		return "The \"Get started\" panel is only for the main FFC server."
	}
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
	if note := b.postPanel(ctx, g.GuildID, ch); note != "" {
		return note
	}
	return ""
}

// postPanel posts (and pins) the panel in ch and stores its id. Returns a problem text, "" when it was posted.
func (b *Bot) postPanel(ctx context.Context, guildID, ch string) string {
	msg, err := b.s.ChannelMessageSendComplex(ch, PanelMessage())
	if err != nil {
		log.Printf("panel post in %s: %v", guildID, err)
		return "Couldn't post the panel in <#" + ch + "> (can I send messages there?)."
	}
	if err := b.uxKV().SetMeta(ctx, metaPanelMsg+guildID, msg.ID); err != nil {
		log.Printf("panel id: %v", err)
	}
	if err := b.s.ChannelMessagePin(ch, msg.ID); err != nil {
		log.Printf("panel pin in %s: %v", guildID, err)
	}
	return ""
}

// checkPanel: the main server's panel still exists; posted again when it was deleted (or never posted).
func (b *Bot) checkPanel(ctx context.Context) {
	store := b.uxKV()
	main := b.mainGuild()
	if store == nil || main == nil {
		return
	}
	b.ux.postMu.Lock()
	defer b.ux.postMu.Unlock()
	ch, err := store.Meta(ctx, metaPanelChannel+main.GuildID)
	if err != nil || ch == "" {
		return
	}
	msgID, _ := store.Meta(ctx, metaPanelMsg+main.GuildID)
	if msgID != "" {
		_, err := b.s.ChannelMessage(ch, msgID)
		var re *discordgo.RESTError
		if err == nil || !errors.As(err, &re) || re.Response == nil || re.Response.StatusCode != http.StatusNotFound {
			return // there (or Discord didn't answer: checked again later)
		}
		log.Printf("panel in %s was deleted: posting it again", main.GuildID)
	}
	b.postPanel(ctx, main.GuildID, ch)
}

// panelSetupLine: the /setup reply line for the panel (main server only).
func (b *Bot) panelSetupLine(g *GuildConfig) string {
	store := b.uxKV()
	if !g.Main || store == nil {
		return ""
	}
	ctx, cancel := b.ctx()
	defer cancel()
	if ch, _ := store.Meta(ctx, metaPanelChannel+g.GuildID); ch != "" {
		return "\nGet-started panel: <#" + ch + ">"
	}
	return "\nGet-started panel: not set"
}
