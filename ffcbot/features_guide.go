package main

import (
	"strings"

	"github.com/bwmarrin/discordgo"
)

// Feature guides (owner 2026-12-15: "add a features section of the start here page? Then a separate one on the mod
// page for mod features"; batch 40: "it should be a button like the other ones"): shown privately by the panel's
// Features button (players) and the mod dashboard's How to mod button (mods only; batch 43). Plain text, no Unicode emoji (emoji_policy.go); each line names the command so it can be typed directly.

// PlayerFeaturesEmbed: what players can do, shown under the Get-started panel.
func PlayerFeaturesEmbed() *discordgo.MessageEmbed {
	return &discordgo.MessageEmbed{
		Title: "What else FFC BOT does",
		Description: "• **Battle reports:** battles between linked players post by themselves. Select ✓ **Agree** to confirm the score; it counts for your rating and level.\n" +
			"• `/profile`: your rating, record, level and last matches. Add a player for head-to-head.\n" +
			"• `/leaderboard`: the rating leaderboard (everyone or this server).\n" +
			"• **Tiers:** pick the tier when you report. Each tier has its own leaderboard: `/leaderboard tier:A`.\n" +
			"• **Looking for a battle:** the board in the battle channel. Get on it, or opt in to battle pings.\n" +
			"• `/tournament`: join, leave or drop out, and see the bracket.\n" +
			"• `/vivo`: stats, skills and tier of any vivosaur. `/tierlist`: the mods' tier list.\n" +
			"• `/code`: your friend code. `/help`: how it works, connecting, and error codes (`/help error`).\n" +
			"• `/settings`: hide from the leaderboard, unlink a game, or delete your data.\n" +
			"• Right-click a member: **Apps → " + ViewProfileMenu + "**. Right-click a message with an error code: **Apps → " + ExplainErrorMenu + "**.",
	}
}

// How to mod (batch 50, owner: "This is a giant wall of text and some stuff is worded poorly"; the rewrite and the
// menu approved with "Yes"): a short guide with a "What happened?" menu. Picking a situation shows only its answer,
// with the menu kept below so another can be picked. Situations, not commands. "Mod dashboard" is always named as
// the post in #mod (owner: "What dashboard?"). Server and bot matters are the owner's: "@totomam" as plain text.
// Shown privately, mods only.

// howToModPick: the menu's custom id (mod_dashboard.go routes it with the dashboard's other components).
const howToModPick = b17Prefix + "dh"

// howToModTopics: the menu, in order. Answer lines use {DNS} for the configured DNS.
var howToModTopics = []struct{ Value, Label, Answer string }{
	{"scores", "Players reported different scores",
		"On the **Mod dashboard** post in #mod, select **Decide score** and pick the right score."},
	{"fix", "A score or tier is wrong",
		"`/mod match fix-score`. Type a player's name to find the match.\nWrong tier: keep the score and pick the right tier."},
	{"missing", "A match is missing",
		"`/mod match enter` (head mods).\nMatches only post on their own when both players are linked."},
	{"cancel", "A match shouldn't count",
		"`/mod match cancel`."},
	{"tournament", "Tournament no-show or time ran out",
		"It shows on the **Mod dashboard** post in #mod. Select **Decide tournament**."},
	{"restore", "Someone lost their friend code",
		"Send them `/help error:60000` for the restore page, then select **Review** on the **Mod dashboard** post.\nNot sure the save is theirs? `/mod restore check`."},
	{"pair", "Two accounts, one console or Wi-Fi",
		"Siblings or housemates: `/mod rating allow-pair` so their matches count.\nOne person with two accounts: `/mod rating same-person`, then `/mod rating void-pair` (head mods) to remove their recent matches."},
	{"tiers", "Tier list changes",
		"One vivosaur: `/mod tier-set` or `/mod tier-remove`.\nNew picture: `/mod tier-image`."},
	{"connect", "Player can't connect or has an error code",
		"`/help` → **Connection help** has the DNS ({DNS}) and the steps for each system.\nError code: `/help error:<code>`, or right-click the message → **Apps → " + ExplainErrorMenu + "**."},
	{"link", "Player can't link",
		"They select **Link my game** (or `/link`), add the friend code the bot shows to their game's friend roster, then go online within 15 minutes.\nOnly a code the bot gave them works."},
	{"unlink", "Player wants to unlink",
		"`/mod unlink-player`."},
}

// HowToModIntro: the guide's text above the menu.
const HowToModIntro = "**How to mod**\nPick what happened. Most things also show on the **Mod dashboard** post in #mod, with a button.\nProblems with the server or the bot: ask @totomam."

// HowToModAnswer: the answer for a menu value (ok=false for an unknown one). dns: the configured DNS ("" = default).
func HowToModAnswer(value, dns string) (title, text string, ok bool) {
	for _, t := range howToModTopics {
		if t.Value == value {
			return t.Label, strings.ReplaceAll(t.Answer, "{DNS}", DNSPadded(dns)), true
		}
	}
	return "", "", false
}

// HowToModMenu: the "What happened?" menu (cur: the picked value, shown as selected).
func HowToModMenu(cur string) []discordgo.MessageComponent {
	var opts []discordgo.SelectMenuOption
	for _, t := range howToModTopics {
		opts = append(opts, discordgo.SelectMenuOption{Label: t.Label, Value: t.Value, Default: t.Value == cur})
	}
	return []discordgo.MessageComponent{discordgo.ActionsRow{Components: []discordgo.MessageComponent{
		discordgo.SelectMenu{CustomID: howToModPick, Placeholder: "What happened?", Options: opts},
	}}}
}

// HowToModPage: the guide's message: the intro, or the picked answer, with the menu below.
func HowToModPage(value, dns string) *discordgo.InteractionResponseData {
	text := HowToModIntro
	if title, ans, ok := HowToModAnswer(value, dns); ok {
		text = "**" + title + "**\n" + ans
	}
	comps := HowToModMenu(value)
	return &discordgo.InteractionResponseData{Content: text, Components: comps, Embeds: []*discordgo.MessageEmbed{}}
}
