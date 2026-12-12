package main

import (
	"log"
	"strconv"
	"strings"

	"github.com/bwmarrin/discordgo"
)

// "Who won?" (batch 17a, owner): Report score (and Fix mine, and the Report buttons of /reports) first shows a
// private card with I won / They won / Even / Didn't finish; after a pick, an optional "Add battle counts" opens the
// usual score form. Tournament sets skip the card (their battle wins decide the set), so they get the form as before.
//
// A pick is an ordinary score claim, so the report state machine (report.go: answers, ✅ Agree, mismatch, Send to
// mods, the 24/48 h window) is unchanged. The rating only uses who won MORE battles (elo.go SessionResult), so:
// I won = 1–0, They won = 0–1, Even = one draw (0.5, like an equal score). When the other player's answer already
// names the same winner (or both say even), the pick takes their claim with its battle counts, so the two answers
// agree at once. Without counts a pick also adds that one battle to the battle record.

const (
	pickWon    = "won"
	pickLost   = "lost"
	pickEven   = "even"
	pickDNF    = "dnf"
	pickCounts = "counts"
	pickCard   = "card" // /reports: open the card as a new private message (the list stays)
)

// winner: 1 = A won more, -1 = B won more, 0 = even; ok=false for no score (none, didn't finish).
func winner(claim string) (int, bool) {
	sc, ok := ParseClaim(claim)
	if !ok {
		return 0, false
	}
	switch r := SessionResult(sc); r {
	case 1:
		return 1, true
	case 0:
		return -1, true
	}
	return 0, true
}

// SameWinner: two score claims name the same winner (or both even), whatever the battle counts.
func SameWinner(x, y string) bool {
	wx, okx := winner(x)
	wy, oky := winner(y)
	return okx && oky && wx == wy
}

// QuickClaim: the claim (A/B frame) for side's pick (pickWon, pickLost, pickEven), given the other player's claim
// (ClaimNone when they haven't answered). adopted = the other player's claim was taken.
func QuickClaim(side, pick, other string) (claim string, adopted bool) {
	switch pick {
	case pickWon:
		claim = ScoreClaim(side, 1, 0, 0)
	case pickLost:
		claim = ScoreClaim(side, 0, 1, 0)
	case pickEven:
		claim = ScoreClaim(side, 0, 0, 1)
	default:
		return "", false
	}
	if other != claim && SameWinner(claim, other) {
		return other, true
	}
	return claim, false
}

// ResultPicker: the private who-won card for match m.
func ResultPicker(m *Match) (string, []discordgo.MessageComponent) {
	id := strconv.FormatInt(m.ID, 10)
	btn := func(label, pick string, style discordgo.ButtonStyle) discordgo.MessageComponent {
		return discordgo.Button{Label: label, Style: style, CustomID: uxPrefix + "q:" + id + ":" + pick}
	}
	return "**Who won match `#" + id + "`?** Count every battle you two played before disconnecting: whoever won more battles " +
			"won the match. You can add the battle counts afterwards.",
		[]discordgo.MessageComponent{discordgo.ActionsRow{Components: []discordgo.MessageComponent{
			btn("I won", pickWon, discordgo.SuccessButton),
			btn("They won", pickLost, discordgo.PrimaryButton),
			btn("Even", pickEven, discordgo.SecondaryButton),
			btn("Didn't finish", pickDNF, discordgo.SecondaryButton),
		}}}
}

// countsButton: "Add battle counts" for match id (opens the score form).
func countsButton(id int64) discordgo.MessageComponent {
	return discordgo.Button{Label: "Add battle counts", Style: discordgo.SecondaryButton, CustomID: uxPrefix + "q:" + strconv.FormatInt(id, 10) + ":" + pickCounts}
}

// openResultPicker: the who-won card, privately (it replaces the private message it was opened from, e.g. Fix mine).
func (b *Bot) openResultPicker(i *discordgo.InteractionCreate, m *Match) {
	text, comps := ResultPicker(m)
	if err := b.respondPrivate(i, &discordgo.InteractionResponseData{Content: text, Components: comps}); err != nil {
		log.Printf("who-won card %d: %v", m.ID, err)
	}
}

// onQuickPick: "ux:q:<match>:<pick>" from the who-won card.
func (b *Bot) onQuickPick(i *discordgo.InteractionCreate, rest string) {
	ids, pick, _ := strings.Cut(rest, ":")
	id, err := strconv.ParseInt(ids, 10, 64)
	if err != nil {
		return
	}
	switch pick {
	case pickWon, pickLost, pickEven, pickDNF, pickCounts, pickCard:
	default:
		return
	}
	ctx, cancel := b.ctx()
	defer cancel()
	m, err := b.store.Match(ctx, id)
	if err != nil {
		b.replyEphemeral(i, "I can't find that match.")
		return
	}
	side := SideOf(m, i.Member.User.ID)
	if side == "" {
		b.replyEphemeral(i, "This isn't your match.")
		return
	}
	if !m.Report.Open() {
		b.replyEphemeral(i, "This match is already decided.")
		return
	}
	mine, other := m.Report.ClaimA, m.Report.ClaimB
	if side == ClaimB {
		mine, other = other, mine
	}
	if pick == pickCard && m.TID == 0 {
		text, comps := ResultPicker(m)
		if err := b.s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{Content: text, Components: comps, Flags: discordgo.MessageFlagsEphemeral, AllowedMentions: noMentions()},
		}); err != nil {
			log.Printf("who-won card %d: %v", m.ID, err)
		}
		return
	}
	if pick == pickCounts || pick == pickCard { // a tournament set's card: the form at once
		prev := mine
		if _, ok := ParseClaim(prev); !ok {
			prev = b.moddedSuggestion(m)
		}
		if err := b.s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseModal, Data: ScoreModal(m.ID, side, prev),
		}); err != nil {
			log.Printf("score form %d: %v", id, err)
		}
		return
	}
	claim, adopted := ClaimDNF, false
	if pick != pickDNF {
		claim, adopted = QuickClaim(side, pick, other)
	}
	b.ackUpdate(i) // the card is updated with the result below
	if !b.applyClaim(ctx, i, id, side, claim) {
		return
	}
	text, comps := b.answerReply(ctx, id, side, QuickSavedText(side, pick, claim, adopted, mention(OtherPlayer(m, side))))
	if fresh, err := b.store.Match(ctx, id); err == nil && fresh.Report.Open() && claim != ClaimDNF {
		comps = withButton(comps, countsButton(id))
	}
	if comps == nil {
		comps = []discordgo.MessageComponent{}
	}
	b.editReplyComps(i, text, comps)
}

// QuickSavedText: what was saved for a pick.
func QuickSavedText(side, pick, claim string, adopted bool, otherName string) string {
	if adopted {
		return "Saved: " + claimFromSide(side, claim) + " (the same as " + otherName + "'s answer)."
	}
	switch pick {
	case pickWon:
		return "Saved: you won."
	case pickLost:
		return "Saved: they won."
	case pickEven:
		return "Saved: even (the same number of wins)."
	}
	return "Saved: it didn't finish."
}

// withButton adds a button to the first row (a new row when there is none).
func withButton(comps []discordgo.MessageComponent, btn discordgo.MessageComponent) []discordgo.MessageComponent {
	if len(comps) > 0 {
		if row, ok := comps[0].(discordgo.ActionsRow); ok && len(row.Components) < 5 {
			row.Components = append(append([]discordgo.MessageComponent(nil), row.Components...), btn)
			return append([]discordgo.MessageComponent{row}, comps[1:]...)
		}
	}
	return append(comps, discordgo.ActionsRow{Components: []discordgo.MessageComponent{btn}})
}
