package main

import (
	"log"

	"github.com/bwmarrin/discordgo"
)

// /admin (batch 43, owner @totomam: "Leave server stuff here between you and me, mods are only for moderation and
// basic troubleshooting"). The server and bot tools moved out of /mod:
//
//	/admin export | stats | transfer | regulars | error-edit | error-list
//	/admin setup channels | create_channels | consolidate
//
// Discord shows /admin only to members with Administrator (DefaultMemberPermissions); that is only what Discord
// SHOWS, so the bot checks again (isOwnerAdmin): Administrator in the main server, or that server's owner. The main
// server is the legacy "main" guild of the config (config.go pickMain; with none flagged, the first configured
// guild). The /admin interaction is checked before anything reads it (adminGate), and every moved handler checks
// again (requireOwnerAdmin), so an old /mod registration can't reach them either.
//
// The handlers are the old ones: unwrapAdmin turns "/admin <sub>" into "/mod <sub>" and "/admin setup <sub>" into the
// old /setup, the same way zmod_groups.go unwraps the /mod groups.

var permAdminOnly int64 = discordgo.PermissionAdministrator

var adminCommand = &discordgo.ApplicationCommand{
	Name: "admin", Description: "Owner: server setup, exports, stats and bot texts", DefaultMemberPermissions: &permAdminOnly,
	Options: []*discordgo.ApplicationCommandOption{
		{Type: discordgo.ApplicationCommandOptionSubCommand, Name: "export", Description: "Download all ratings and matches as CSV files"},
		{Type: discordgo.ApplicationCommandOptionSubCommand, Name: "stats", Description: "What the bot did in the last 7 days"},
		{Type: discordgo.ApplicationCommandOptionSubCommand, Name: "transfer", Description: "Move a player's games and history to a new Discord account",
			Options: []*discordgo.ApplicationCommandOption{
				{Type: discordgo.ApplicationCommandOptionUser, Name: "old", Description: "The old account", Required: true},
				{Type: discordgo.ApplicationCommandOptionUser, Name: "new", Description: "The new account", Required: true},
			}},
	},
}

// adminSubs: the /admin subcommands that run as "/mod <sub>" (every one but the setup group).
var adminSubs = map[string]bool{"export": true, "stats": true, "transfer": true, "regulars": true, "error-edit": true, "error-list": true}

// OwnerAdminText: the refusal for /admin and its buttons.
const OwnerAdminText = "Only the FFC owner (or an admin of the main server) can use /admin."

// adminHome: the server whose Administrators may use /admin: the legacy main server, else the first configured one.
func (b *Bot) adminHome() *GuildConfig {
	if m := b.legacyMain(); m != nil {
		return m
	}
	if gs := b.guildList(); len(gs) > 0 {
		return &gs[0]
	}
	return nil
}

// isOwnerAdmin: member (acting in server g) has Administrator in the main server or owns it. Unknown = no.
func (b *Bot) isOwnerAdmin(g *GuildConfig, member *discordgo.Member) bool {
	if g == nil || member == nil || member.User == nil || member.User.ID == "" {
		return false
	}
	home := b.adminHome()
	if home == nil {
		return false
	}
	if g.GuildID == home.GuildID && member.Permissions&discordgo.PermissionAdministrator != 0 {
		return true
	}
	if b.s == nil || b.s.State == nil {
		return false
	}
	if hg, err := b.s.State.Guild(home.GuildID); err == nil && hg != nil && hg.OwnerID != "" && hg.OwnerID == member.User.ID {
		return true
	}
	if g.GuildID == home.GuildID {
		return false // the interaction's own permissions said no
	}
	return b.adminIn(home.GuildID, member.User.ID)
}

// adminIn: user holds a role with Administrator in guild (read from Discord; any failure = no).
func (b *Bot) adminIn(guild, user string) bool {
	m, err := b.s.GuildMember(guild, user)
	if err != nil || m == nil {
		return false
	}
	var roles []*discordgo.Role
	if hg, err := b.s.State.Guild(guild); err == nil && hg != nil && len(hg.Roles) > 0 {
		roles = hg.Roles
	} else if rs, err := b.s.GuildRoles(guild); err == nil {
		roles = rs
	}
	has := map[string]bool{}
	for _, r := range m.Roles {
		has[r] = true
	}
	for _, r := range roles {
		if r != nil && (has[r.ID] || r.ID == guild) && r.Permissions&discordgo.PermissionAdministrator != 0 {
			return true // r.ID == guild: @everyone
		}
	}
	return false
}

// ownerLog: an /admin action (export, transfer, error-edit, setup) for the journal only (batch 43, owner: "Leave
// server stuff here between you and me"); it was a mod-log line. Moderation actions stay in the mod log. The
// dashboard still refreshes, as after a mod-log line.
func (b *Bot) ownerLog(text string) {
	log.Printf("owner action: %s", text)
	b.pokeDashboard()
}

// requireOwnerAdmin: true when the member may use /admin; otherwise answers OwnerAdminText privately.
func (b *Bot) requireOwnerAdmin(i *discordgo.InteractionCreate, g *GuildConfig) bool {
	if b.isOwnerAdmin(g, i.Member) {
		return true
	}
	b.replyEphemeral(i, OwnerAdminText)
	return false
}

// adminGate (onInteraction, before the unwrap): an /admin command or autocomplete from someone who may not use it is
// answered here (refusal, or no choices); true = handled.
func (b *Bot) adminGate(i *discordgo.InteractionCreate, g *GuildConfig) bool {
	if i.Type != discordgo.InteractionApplicationCommand && i.Type != discordgo.InteractionApplicationCommandAutocomplete {
		return false
	}
	if i.ApplicationCommandData().Name != adminCommand.Name || b.isOwnerAdmin(g, i.Member) {
		return false
	}
	log.Printf("/admin refused for %s in %s", i.Member.User.ID, i.GuildID)
	if i.Type == discordgo.InteractionApplicationCommandAutocomplete {
		b.respondChoices(i, nil)
	} else {
		b.replyEphemeral(i, OwnerAdminText)
	}
	return true
}

// unwrapAdmin: for "/admin ..." the data the old command had (ok = it was /admin): "/mod <sub>" or the old /setup.
func unwrapAdmin(d discordgo.ApplicationCommandInteractionData) (discordgo.ApplicationCommandInteractionData, bool) {
	if d.Name != adminCommand.Name || len(d.Options) != 1 {
		return d, false
	}
	switch o := d.Options[0]; {
	case o.Type == discordgo.ApplicationCommandOptionSubCommandGroup && o.Name == "setup":
		nd := d
		nd.Name = "mod"
		return unwrapModGroup(nd) // the setup group unwraps as it did under /mod (zmod_groups.go)
	case o.Type == discordgo.ApplicationCommandOptionSubCommand && adminSubs[o.Name]:
		nd := d
		nd.Name = "mod"
		return nd, true
	}
	return d, false
}
