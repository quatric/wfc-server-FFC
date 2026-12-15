package main

import (
	"regexp"
	"strings"
	"testing"

	"github.com/bwmarrin/discordgo"
)

// The feature guides stay short, emoji-free, and only name commands that exist.
func TestFeatureGuides(t *testing.T) {
	top := map[string]bool{}
	for _, c := range commands {
		top[c.Name] = true
	}
	modSubs := map[string]bool{}
	var walk func(prefix string, os []*discordgo.ApplicationCommandOption)
	walk = func(prefix string, os []*discordgo.ApplicationCommandOption) {
		for _, o := range os {
			switch o.Type {
			case discordgo.ApplicationCommandOptionSubCommandGroup:
				modSubs[o.Name] = true
				walk(o.Name+" ", o.Options)
			case discordgo.ApplicationCommandOptionSubCommand:
				modSubs[prefix+o.Name] = true
				modSubs[o.Name] = true
			}
		}
	}
	walk("", modCommand.Options)
	cmd := regexp.MustCompile("`/([a-z]+)((?: [a-z_-]+)*)`")
	sub := regexp.MustCompile("`([a-z_-]+)`")
	for _, e := range []*discordgo.MessageEmbed{PlayerFeaturesEmbed(), ModFeaturesEmbed()} {
		if n := len(e.Title) + len(e.Description); n > 3500 {
			t.Fatalf("%s: %d chars", e.Title, n)
		}
		if hasEmoji(e.Title + e.Description) {
			t.Fatalf("%s: emoji", e.Title)
		}
		for _, m := range cmd.FindAllStringSubmatch(e.Description, -1) {
			if !top[m[1]] {
				t.Errorf("%s: /%s is not a command", e.Title, m[1])
			}
			if m[1] == "mod" && strings.TrimSpace(m[2]) != "" && !modSubs[strings.TrimSpace(m[2])] {
				t.Errorf("%s: /mod%s is not a subcommand", e.Title, m[2])
			}
		}
		if e.Title == "Mod features" {
			for _, m := range sub.FindAllStringSubmatch(e.Description, -1) {
				if !modSubs[m[1]] {
					t.Errorf("mod features: `%s` is not a /mod subcommand", m[1])
				}
			}
		}
	}
	if p := PanelMessage("x"); len(p.Embeds) != 2 || p.Embeds[1].Title != "What else FFC BOT does" {
		t.Fatal("panel has no features embed")
	}
}
