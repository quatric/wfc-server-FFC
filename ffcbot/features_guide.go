package main

import "github.com/bwmarrin/discordgo"

// Feature guides (owner 2026-12-15: "add a features section of the start here page? Then a separate one on the mod
// page for mod features"; batch 40: "it should be a button like the other ones"): shown privately by the panel's
// Features button (players) and the mod dashboard's Mod features button (mods only). Plain text, no Unicode emoji (emoji_policy.go); each line names the command so it can be typed directly.

// PlayerFeaturesEmbed: what players can do, shown under the Get-started panel.
func PlayerFeaturesEmbed() *discordgo.MessageEmbed {
	return &discordgo.MessageEmbed{
		Title: "What else FFC BOT does",
		Description: "• **Battle reports:** battles between linked players post by themselves. Select ✓ **Agree** to confirm the score; it counts for your rating and level.\n" +
			"• `/profile`: your rating, record, level and last matches. Add a player for head-to-head.\n" +
			"• `/leaderboard`: the rating leaderboard (everyone or this server).\n" +
			"• **Looking for a battle:** the board in the battle channel. Get on it, or opt in to battle pings.\n" +
			"• `/tournament`: join, leave or drop out, and see the bracket.\n" +
			"• `/vivo`: stats, skills and tier of any vivosaur. `/tierlist`: the mods' tier list.\n" +
			"• `/code`: your friend code. `/help`: how it works, connecting, and error codes (`/help error`).\n" +
			"• `/settings`: hide from the leaderboard, unlink a game, or delete your data.\n" +
			"• Right-click a member: **Apps → " + ViewProfileMenu + "**. Right-click a message with an error code: **Apps → " + ExplainErrorMenu + "**.",
	}
}

// ModFeaturesEmbed: what mods can do, shown under the mod dashboard. "(head mods)" marks the head-mod-only actions
// (batch 36/38 rules; with no head mod role set, the main server's mod role counts as head mod).
func ModFeaturesEmbed() *discordgo.MessageEmbed {
	return &discordgo.MessageEmbed{
		Title: "Mod features",
		Description: "• **Disputes and results:** the dashboard list. `/mod match set-score` decides or corrects a score, `/mod match void` cancels one, `/mod match create` enters a missed match (head mods).\n" +
			"• **Friend-code restores (R-codes):** `/mod restore list`, `check` (the player proves their console), `dismiss`, `undo`. `resolve`: head mods.\n" +
			"• **Tournaments:** `/mod tournament create`, `start`, `next-round`, `set-result`, `forfeit`, `cancel`, `export`.\n" +
			"• **Players:** `/mod unlink-player` (others: head mods), `/mod transfer` (head mods), `/mod regulars`: regulars not seen 5+ days (head mods).\n" +
			"• **Numbers:** `/mod stats` (last 7 days). `/mod export`: ratings and matches as CSV (head mods).\n" +
			"• **Tier list and errors:** `/mod tier-set`, `tier-remove`, `tier-image`. `/mod error-list`; `/mod error-edit` (head mods).\n" +
			"• **Server setup:** `/mod setup channels`, `create_channels`, `consolidate` (Manage Server).\n" +
			"Every answer here is private to you. The bot never DMs anyone.",
	}
}
