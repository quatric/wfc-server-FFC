package main

import "strings"

// What the bot keeps and for how long (batch 17c, owner-approved): the text of `/help topic:Your data`, and of the
// README section the owner pastes into the rules post. Plain words for young players. Every period here is one the
// code really has: the bot itself deletes nothing on a timer (everything stays until /forget-me, /unlink or a mod);
// the game server clears IPs, device IDs, friend codes, last in-game names and raw battle reports after
// `personalDataRetentionDays` (default 365 days, wwfc `purge`), clears restore-request IPs after the same time,
// sweeps ownership checks after 30 days, and link codes expire after 15 minutes (wwfc FFC.md). If a period changes
// in the code, change it here too. Helper agents' new /help (batch 17a) can call DataPolicyText().

// DataPolicyText: "what the bot keeps and for how long".
func DataPolicyText() string {
	return strings.Join([]string{
		"**What the bot keeps, and for how long**",
		"• **Links** (your profile, friend code, in-game name): until `/unlink` or `/forget-me`. `/link` codes last 15 minutes.",
		"• **Matches, scores and tournaments**: no end date (ratings need them). After `/forget-me` you show as \"(deleted player)\".",
		"• **Rating, levels, season results, settings**: until `/forget-me` deletes them.",
		"• **Playtime** per day (game server): no end date; `/forget-me` doesn't remove it.",
		"• **Restore requests** (R-codes, game server): kept; their IP address is cleared after 1 year, ownership checks are deleted after 30 days.",
		"• **Bot activity counts** (never message text) and the **mod log** (what mods did): no end date; mods delete old log posts by hand.",
		"• **Game server**: IP addresses, device IDs, friend codes, last names and raw battle reports are cleared after 1 year.",
		"**Never**: your chat (the bot can't read it), DMs (it never sends any), IP addresses or locations in the bot.",
	}, "\n")
}

// rulesTopic: a help topic for the rules post (an embed of at most 4096 characters): the data topic points to
// /help instead of carrying the whole policy.
func rulesTopic(g *GuildConfig, topic string) string {
	s := HelpTopic(g, topic)
	if topic == HelpData {
		s = strings.Replace(s, "\n\n"+DataPolicyText(), "\n`/help topic:Your data` shows what the bot keeps and for how long.", 1)
	}
	return s
}
