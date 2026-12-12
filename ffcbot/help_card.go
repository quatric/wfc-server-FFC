package main

import (
	"log"

	"github.com/bwmarrin/discordgo"
)

// The /help card (batch 17a, owner): three numbered steps (HelpIndex) and a topic select under it. Every answer is
// ephemeral; picking a topic turns the same private card to that topic. The mods topic is offered to mods only (and
// refused to anyone else who sends it).

const helpSelectID = uxPrefix + "help"

// helpTopics: the select's entries, in order (the mods one last, for mods only).
var helpTopics = []struct{ Value, Label, Desc string }{
	{HelpLinking, "Linking your game", "/link, /code, /unlink"},
	{HelpBattles, "Battles and reports", "Who won, battle counts, agreeing"},
	{HelpRating, "Rating and levels", "Elo, daily limits, XP, seasons"},
	{HelpTournaments, "Tournaments", "Join, play your sets"},
	{HelpConnection, "Connection help", "Error codes, DNS, restore"},
	{HelpData, "Your data", "Profile, settings, delete"},
	{HelpMods, "For mods", "Mod tools"},
}

// HelpSelect: the topic select (mods = include the mods topic); current = the topic shown (marked as default).
func HelpSelect(mods bool, current string) []discordgo.MessageComponent {
	var opts []discordgo.SelectMenuOption
	for _, t := range helpTopics {
		if t.Value == HelpMods && !mods {
			continue
		}
		opts = append(opts, discordgo.SelectMenuOption{Label: t.Label, Value: t.Value, Description: t.Desc, Default: t.Value == current})
	}
	return []discordgo.MessageComponent{discordgo.ActionsRow{Components: []discordgo.MessageComponent{discordgo.SelectMenu{
		MenuType: discordgo.StringSelectMenu, CustomID: helpSelectID, Placeholder: "More about…", Options: opts,
	}}}}
}

// helpCard: the private help card for member: the steps (topic ""), or one topic, with the select.
func (b *Bot) helpCard(g *GuildConfig, member *discordgo.Member, topic string) *discordgo.InteractionResponseData {
	mods := IsMod(g, member) || CanSetup(member)
	text := HelpIndex(mods)
	if topic != "" {
		if t := HelpTopic(g, topic); t != "" && (topic != HelpMods || mods) {
			text = t
		} else {
			topic = ""
		}
	}
	return &discordgo.InteractionResponseData{Embeds: []*discordgo.MessageEmbed{{Description: truncRunes(text, 4000)}},
		Components: HelpSelect(mods, topic)}
}

// onHelpSelect: a topic picked on a help card.
func (b *Bot) onHelpSelect(i *discordgo.InteractionCreate, g *GuildConfig) {
	topic := ""
	if v := i.MessageComponentData().Values; len(v) > 0 {
		topic = v[0]
	}
	if err := b.respondPrivate(i, b.helpCard(g, i.Member, topic)); err != nil {
		log.Printf("help topic: %v", err)
	}
}
