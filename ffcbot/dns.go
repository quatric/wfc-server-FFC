package main

import (
	"strings"

	"github.com/bwmarrin/discordgo"
)

// /dns (batch 14): our DNS value (config dns_ip) and connection tips, as a public help reply. With no dns_ip in the
// config the value line says to ask a mod.

var dnsCommand = &discordgo.ApplicationCommand{Name: "dns", Description: "The DNS to enter in the game, and connection tips"}

// DNSText: the /dns reply and the /help topic "DNS and Wi-Fi" (batch 20: one short line per kind of console).
func DNSText(dnsIP string) string {
	value := "• Our DNS: **ask a mod** (it isn't set in the bot yet)."
	if dnsIP != "" {
		value = "• Our DNS: `" + dnsIP + "` in **Primary DNS and Secondary DNS both**."
	}
	return strings.Join([]string{
		"**DNS and Wi-Fi**",
		value,
		"• Where: Wi-Fi menu > Nintendo WFC Settings > your connection. Auto-obtain DNS: **No**. Save and test.",
		"• DS, DS Lite, DSi: only **Open** or **WEP** Wi-Fi (no WPA/WPA2, also on a 3DS).",
		"• 3DS / 2DS: System Settings > Internet Settings > **Nintendo DS Connections**. Your normal one stays on Auto.",
		"• Hotspot: Open or WEP, power saving off, phone awake.",
		"• melonDS / Delta: set it in the game, not your PC (or in Delta's DNS setting). melonDS: no Wi-Fi password.",
		"• Error code? `/error code:<number>`",
	}, "\n")
}

func (b *Bot) cmdDNS(i *discordgo.InteractionCreate) { b.replyPublic(i, DNSText(b.cfg().DNSIP)) }
