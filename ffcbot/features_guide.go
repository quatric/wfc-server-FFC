package main

import "github.com/bwmarrin/discordgo"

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

// HowToModEmbed: the mod dashboard's "How to mod" guide (batch 43, owner: "A lot of mod stuff is weird and confusing
// for them ... Ease of use and understanding is key"; replaces the batch 40 "Mod features" list). By situation, not
// by command: each line is what happened, then the one thing to do. dns: the configured DNS ("" = the default).
// Server and bot matters are the owner's: "@totomam" as plain text, never a mention. Shown privately, mods only.
func HowToModEmbed(dns ...string) *discordgo.MessageEmbed {
	ip := ""
	if len(dns) > 0 {
		ip = dns[0]
	}
	return &discordgo.MessageEmbed{
		Title: "How to mod",
		Description: "**When something needs you**\n" +
			"• Two players reported different scores → select **Decide** on the dashboard and pick the right score.\n" +
			"• A score was wrong after it counted → `/mod match fix-score` (type a name to find the match).\n" +
			"• A match has the wrong tier → `/mod match fix-score` with the same score and the right tier.\n" +
			"• A match should count but the server missed it → `/mod match enter` (head mods).\n" +
			"• A match shouldn't count at all → `/mod match cancel`.\n" +
			"• A tournament player didn't show up, or time ran out → the dashboard shows it: select **Decide**.\n" +
			"• Someone lost their friend code (new save) → select **Review** on the dashboard. Not sure which save is theirs? `/mod restore check`.\n" +
			"• Siblings or housemates on one console or connection → `/mod rating allow-pair` so their matches count.\n" +
			"• A vivosaur's tier changes → `/mod tier-set` (or `/mod tier-remove`). New tier-list picture → `/mod tier-image`.\n" +
			"• A player asks to unlink their game → `/mod unlink-player`.\n" +
			"**Helping players**\n" +
			"• Can't connect → " + HelpRef(HelpConnection) + ": DNS " + DNSPadded(ip) + " and the steps for each system.\n" +
			"• An error code → `/help error:<code>`, or right-click the message → **Apps → " + ExplainErrorMenu + "**.\n" +
			"• Can't link → the **Link my game** button. The code works for 15 minutes. Only add a code `/link` gave them.\n" +
			"• Wrong or missing match post → both players must be linked. Matches waiting for a score are on `/profile`.\n" +
			"• Lost friend code → `/help error:60000` links the restore page; you then **Review** it on the dashboard.\n" +
			"**Ask @totomam**\n" +
			"• The server is down, bans, or anything about the server or the bot itself.\n" +
			"Everything here answers only you. The bot never DMs anyone.",
	}
}
