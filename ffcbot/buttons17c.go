package main

import (
	"strings"

	"github.com/bwmarrin/discordgo"
)

// b17Prefix: every batch 17c button ("x17:<kind>:..."), routed here from onInteraction.
const b17Prefix = "x17:"

func (b *Bot) onB17Button(i *discordgo.InteractionCreate, g *GuildConfig, customID string) {
	rest := strings.TrimPrefix(customID, b17Prefix)
	switch {
	case strings.HasPrefix(rest, "cf:"), strings.HasPrefix(rest, "cx:"):
		b.onCorrectionButton(i, g, customID)
	case strings.HasPrefix(rest, "sj:"), strings.HasPrefix(rest, "sl:"):
		b.onSignupButton(i, g, rest)
	case rest == "di" || rest == "df" || strings.HasPrefix(rest, "dd:") || strings.HasPrefix(rest, "ds:") || strings.HasPrefix(rest, "dt:") || strings.HasPrefix(rest, "ta:") ||
		strings.HasPrefix(rest, "dr:") || strings.HasPrefix(rest, "rr:") || strings.HasPrefix(rest, "rd:"): // batch 43: rd = "Not theirs"
		b.onDashboardButton(i, g, rest)
	}
}
