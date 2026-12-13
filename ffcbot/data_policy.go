package main

import "strings"

// What the bot keeps and for how long (batch 17c, owner-approved): the text of the /help topic "What the bot keeps" (batch 20), and of the
// README section the owner pastes into the rules post. Plain words for young players. Every period here is one the
// code really has: the bot itself deletes nothing on a timer (everything stays until /forget-me, /unlink or a mod);
// the game server clears IPs, device IDs, friend codes, last in-game names and raw battle reports after
// `personalDataRetentionDays` (default 365 days, wwfc `purge`), clears restore-request IPs after the same time,
// sweeps ownership checks after 30 days, and link codes expire after 15 minutes (wwfc FFC.md). If a period changes
// in the code, change it here too. Helper agents' new /help (batch 17a) can call DataPolicyText().

// DataPolicyText: "what the bot keeps and for how long" (batch 20: one short line per kind of data).
func DataPolicyText() string {
	return strings.Join([]string{
		"**What the bot keeps**",
		"• **Links** (profile, friend code, name): until `/unlink` or `/forget-me`. Link codes: 15 minutes.",
		"• **Matches and tournaments**: kept (ratings need them). After `/forget-me`: \"(deleted player)\".",
		"• **Rating, levels, season results, badges, settings, home server**: until `/forget-me`.",
		"• **Looking for battle**: 30 minutes at most. **Playtime** (game server): kept, even after `/forget-me`.",
		"• **Restore requests**: kept; IP addresses cleared after 1 year, ownership checks deleted after 30 days.",
		"• **Activity counts** (no message text) and the **mod log**: kept; mods delete old log posts.",
		"• **Game server**: IP addresses, device IDs, friend codes, names, raw battle reports: cleared after 1 year.",
		"**Never**: your chat (the bot can't read it), DMs (it never sends any), IP addresses or locations in the bot.",
	}, "\n")
}
