package main

import "github.com/bwmarrin/discordgo"

// Batch 29 (owner: "I like all your suggestions, but keep code and tierlist"): five mod commands become one. /mod gets
// subcommand groups for what were separate commands:
//
//	/mod match create|set-score|void          (was /match)
//	/mod restore list|resolve|dismiss|undo|check (was /restore)
//	/mod tournament create|start|...          (was /tournament-admin)
//	/mod setup channels|create_channels|consolidate (was /setup; consolidate is new, setup_channels.go)
//
// next to the existing /mod subcommands. Discord allows 25 subcommands and groups per command and 25 per group; the
// default member permission stays Manage Messages, and the bot's own checks stay the real gate (CanModerate,
// CanRunTournament, and CanSetup = Manage Server for every setup subcommand).
//
// unwrapModGroup turns an interaction of a group back into the shape the old command had (name and options), before
// anything else reads it, so the handlers, the cooldowns and the autocomplete keys (pickers.go "restore resolve ref")
// stay as they were.
//
// This file's init must run after the other files' inits that add options (hooks17b.go adds setup options,
// tierlist.go and errorcodes_db.go add /mod subcommands): Go runs a package's init functions in file-name order, hence
// the "z" name.

// modGroupOld: a group's name and the old command it stands for.
var modGroupOld = map[string]string{"match": "match", "restore": "restore", "tournament": "tournament-admin", "setup": "setup"}

// setupSubcommands: /mod setup's subcommands (the old /setup options, create_channels:True and the new consolidate).
const (
	setupSubChannels    = "channels"
	setupSubCreate      = "create_channels"
	setupSubConsolidate = "consolidate"
)

func init() {
	group := func(name, desc string, subs []*discordgo.ApplicationCommandOption) *discordgo.ApplicationCommandOption {
		return &discordgo.ApplicationCommandOption{Type: discordgo.ApplicationCommandOptionSubCommandGroup, Name: name, Description: desc,
			Options: subs}
	}
	setupSubs := []*discordgo.ApplicationCommandOption{
		{Type: discordgo.ApplicationCommandOptionSubCommand, Name: setupSubChannels,
			Description: "Admins: set channels, mod role, panel and boards", Options: setupCommand.Options},
		{Type: discordgo.ApplicationCommandOptionSubCommand, Name: setupSubCreate,
			Description: "Admins: create #start-here, #battles and #mod (preview first)"},
		{Type: discordgo.ApplicationCommandOptionSubCommand, Name: setupSubConsolidate,
			Description: "Admins: move every setting to the 3 channels (preview first)"},
	}
	modCommand.Description = "Mods: matches, restores, tournaments, setup, accounts, rating, errors and tiers"
	modCommand.Options = append(modCommand.Options,
		group("match", "Enter, correct or void a match result (final ones: head mods)", matchCommand.Options),
		group("restore", "Friend-code restore reviews (R-codes)", restoreCommand.Options),
		group("tournament", "Run this server's tournament", tournamentAdminCommand.Options),
		group("setup", "Server admins (Manage Server): channels and settings", setupSubs),
	)
}

// unwrapModGroup: for "/mod <group> <sub> ..." the data the old command had; ok = it was a group.
func unwrapModGroup(d discordgo.ApplicationCommandInteractionData) (discordgo.ApplicationCommandInteractionData, bool) {
	if d.Name != "mod" || len(d.Options) != 1 || d.Options[0].Type != discordgo.ApplicationCommandOptionSubCommandGroup {
		return d, false
	}
	g := d.Options[0]
	old, ok := modGroupOld[g.Name]
	if !ok {
		return d, false
	}
	nd := d
	nd.Name = old
	nd.Options = g.Options
	if g.Name == "setup" { // the old /setup had options, not subcommands
		nd.Options = nil
		if len(g.Options) == 1 {
			switch sub := g.Options[0]; sub.Name {
			case setupSubChannels:
				nd.Options = sub.Options
			case setupSubCreate, setupSubConsolidate:
				nd.Options = []*discordgo.ApplicationCommandInteractionDataOption{{Name: sub.Name, Type: discordgo.ApplicationCommandOptionBoolean, Value: true}}
			}
		}
	}
	return nd, true
}

// unwrapInteraction rewrites a /mod group command or autocomplete in place (onInteraction calls it first).
func unwrapInteraction(i *discordgo.InteractionCreate) {
	if i.Type != discordgo.InteractionApplicationCommand && i.Type != discordgo.InteractionApplicationCommandAutocomplete {
		return
	}
	if nd, ok := unwrapModGroup(i.ApplicationCommandData()); ok {
		i.Data = nd
	}
}
