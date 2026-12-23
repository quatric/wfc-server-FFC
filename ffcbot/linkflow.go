package main

import (
	"errors"
	"fmt"
	"log"
	"strings"

	"github.com/bwmarrin/discordgo"
)

// Friend-code read-back (batch 17a, owner): /link and the "Link my game" form first show the friend code the way the
// game does ("123456 789012", fmtFC) with Confirm / Edit buttons; only Confirm asks the game server. A code that
// isn't 12 digits is refused at once, without a call. The answer is private wherever it is asked.

const (
	linkModalID = uxPrefix + "lm"
	linkFCField = "fc"
)

// fcDigits: the digits of a typed friend code.
func fcDigits(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, s)
}

// ReadBack: the read-back card for a typed friend code; ok=false when it isn't 12 digits (text = why, no buttons).
func ReadBack(typed string) (string, []discordgo.MessageComponent, bool) {
	d := fcDigits(typed)
	if len(d) != 12 {
		return linkErrors["bad_friend_code"], nil, false
	}
	return "**Is this your friend code?**\n# " + fmtFC(d) + "\nCheck it in your game, then select **Confirm**. Wrong? Select **Edit**.",
		[]discordgo.MessageComponent{discordgo.ActionsRow{Components: []discordgo.MessageComponent{
			discordgo.Button{Label: "Confirm", Style: discordgo.SuccessButton, CustomID: uxPrefix + "fc:ok:" + d},
			discordgo.Button{Label: "Edit", Style: discordgo.SecondaryButton, CustomID: uxPrefix + "fc:edit:" + d},
		}}}, true
}

// LinkModal: the "Link my game" form (one box: the friend code), prefilled with prev.
func LinkModal(prev string) *discordgo.InteractionResponseData {
	if d := fcDigits(prev); len(d) == 12 {
		prev = fmtFC(d)
	} else {
		prev = ""
	}
	return &discordgo.InteractionResponseData{CustomID: linkModalID, Title: "Link my game",
		Components: []discordgo.MessageComponent{discordgo.ActionsRow{Components: []discordgo.MessageComponent{discordgo.TextInput{
			CustomID: linkFCField, Label: "Your friend code (12 digits)", Style: discordgo.TextInputShort,
			Placeholder: "123456 789012", Value: prev, Required: true, MinLength: 12, MaxLength: 20,
		}}}}}
}

// cmdLink: /link friend_code shows the read-back card. It works in any channel (owner: no "please use /link in
// #links"); the answer is private wherever it is used, and the public link post still goes to the links channel when one
// is set (announceLink).
func (b *Bot) cmdLink(i *discordgo.InteractionCreate, g *GuildConfig, opts []*discordgo.ApplicationCommandInteractionDataOption) {
	text, comps, _ := ReadBack(optString(opts, "friend_code"))
	b.replyReadBack(i, text, comps)
}

func (b *Bot) replyReadBack(i *discordgo.InteractionCreate, text string, comps []discordgo.MessageComponent) {
	if comps == nil {
		comps = []discordgo.MessageComponent{}
	}
	if err := b.respondPrivate(i, &discordgo.InteractionResponseData{Content: text, Components: comps}); err != nil {
		log.Printf("link read-back: %v", err)
	}
}

// onLinkModal: the "Link my game" form came back: the read-back card.
func (b *Bot) onLinkModal(i *discordgo.InteractionCreate, g *GuildConfig, d discordgo.ModalSubmitInteractionData) {
	text, comps, _ := ReadBack(ModalValues(d.Components)[linkFCField])
	b.replyReadBack(i, text, comps)
}

// openLinkModal: the "Link my game" form (a modal must be the first answer).
func (b *Bot) openLinkModal(i *discordgo.InteractionCreate, prev string) {
	if err := b.s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{Type: discordgo.InteractionResponseModal,
		Data: LinkModal(prev)}); err != nil {
		log.Printf("link form: %v", err)
	}
}

// onFCButton: "ok:<digits>" (Confirm: start the link) or "edit:<digits>" (the form again) on the read-back card.
// The card is ephemeral, so only its owner sees the buttons.
func (b *Bot) onFCButton(i *discordgo.InteractionCreate, g *GuildConfig, rest string) {
	act, code, _ := strings.Cut(rest, ":")
	if len(fcDigits(code)) != 12 || fcDigits(code) != code {
		b.replyEphemeral(i, StaleButtonText) // Batch 52 (bot audit M14): was no answer
		return
	}
	switch act {
	case "edit":
		b.openLinkModal(i, code)
	case "ok":
		// Batch 52 (bot audit B12): the card's buttons go at once, so a second Confirm press during a slow game
		// server can't start a second link challenge.
		if fromEphemeral(i) {
			b.updateComponentMessage(i, "Starting your link…", nil)
		} else {
			b.defer_(i, true)
		}
		b.startLink(i, g, code)
	default:
		b.replyEphemeral(i, StaleButtonText)
	}
}

// startLink asks the game server for a link challenge for code and fills in the (deferred) private answer: the
// three steps, or why not. The buttons of the read-back card go.
func (b *Bot) startLink(i *discordgo.InteractionCreate, g *GuildConfig, code string) {
	none := []discordgo.MessageComponent{}
	user := i.Member.User.ID
	ctx, cancel := b.ctx()
	defer cancel()
	res, err := b.api.LinkStart(ctx, user, code)
	if err != nil {
		var ae *APIError
		if errors.As(err, &ae) && linkErrors[ae.Code] != "" {
			b.editReplyComps(i, linkErrors[ae.Code], none)
			return
		}
		log.Printf("link start: %v", err)
		b.editReplyComps(i, "The game server didn't answer. Try again in a minute.", none)
		return
	}
	if res.AlreadyYours {
		text := fmt.Sprintf("**%s** is already linked to you.", escapeName(res.Name))
		if w := b.waitingLine(ctx, i.GuildID, user); w != "" {
			text += "\n" + w
		}
		b.editReplyComps(i, text, LinkedNextButtons(b.cfg().RatingModes)) // batch 56 (P46): what next
		return
	}
	if b.store != nil { // nil in tests without a database
		if err := b.store.AddLinkRequest(ctx, LinkRequest{RequestID: res.RequestID, DiscordID: user, GuildID: i.GuildID, ProfileID: res.ProfileID, CreatedAt: b.now()}); err != nil {
			log.Printf("store link request: %v", err)
		}
		b.event(ctx, EventLinkStarted, 0, i.GuildID)
	}
	text := LinkStepsText(g, res.Name, res.ChallengeCode, b.cfg().AnnounceLinks)
	if w := b.waitingLine(ctx, i.GuildID, user); w != "" {
		text += "\n" + w
	}
	// Batch 56 (P43, M14): Check again (how long is left, or linked) and New code (when it ran out or was mistyped).
	exp := res.ExpiresAt
	if exp.IsZero() {
		exp = b.now().Add(linkCodeTTL)
	}
	b.editReplyComps(i, truncRunes(text, 1990), LinkStepsButtons(user, res.RequestID, exp, res.ChallengeCode, code))
}
