package main

import (
	"strings"

	"github.com/bwmarrin/discordgo"
)

// Batch 17a (owner, 2026-12-12): player UX and onboarding. Every new button, select and form of this batch has a
// custom id starting with uxPrefix, so the interaction router needs one line for each kind; the handlers are in
// their own files (linkflow.go, ...). No DMs: every answer is ephemeral, a channel post or an edit.

const uxPrefix = "ux:"

// onUXComponent: a button or select of batch 17a ("ux:<kind>:...").
func (b *Bot) onUXComponent(i *discordgo.InteractionCreate, g *GuildConfig, id string) {
	kind, rest, _ := strings.Cut(strings.TrimPrefix(id, uxPrefix), ":")
	switch kind {
	case "fc":
		b.onFCButton(i, g, rest)
	}
}

// onUXModal: a form of batch 17a.
func (b *Bot) onUXModal(i *discordgo.InteractionCreate, g *GuildConfig, d discordgo.ModalSubmitInteractionData) {
	switch d.CustomID {
	case linkModalID:
		b.onLinkModal(i, g, d)
	}
}

// fromEphemeral: the interaction came from a component on an ephemeral message (it can be updated in place).
func fromEphemeral(i *discordgo.InteractionCreate) bool {
	return i.Message != nil && i.Message.Flags&discordgo.MessageFlagsEphemeral != 0
}

// respondPrivate answers with an ephemeral message: it replaces the ephemeral message the component is on, else it
// is a new ephemeral message (a button on a public post never changes that post).
func (b *Bot) respondPrivate(i *discordgo.InteractionCreate, data *discordgo.InteractionResponseData) error {
	typ := discordgo.InteractionResponseChannelMessageWithSource
	if fromEphemeral(i) {
		typ = discordgo.InteractionResponseUpdateMessage
	}
	data.Flags |= discordgo.MessageFlagsEphemeral
	if data.AllowedMentions == nil {
		data.AllowedMentions = noMentions()
	}
	return b.s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{Type: typ, Data: data})
}

// deferPrivate: a deferred private answer to a component: the ephemeral message it is on is updated later, else a
// new ephemeral message follows (editReply fills it in either case).
func (b *Bot) deferPrivate(i *discordgo.InteractionCreate) {
	if fromEphemeral(i) {
		b.ackUpdate(i)
		return
	}
	b.defer_(i, true)
}
