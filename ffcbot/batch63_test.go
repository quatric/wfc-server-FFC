package main

import (
	"strings"
	"testing"
)

// Batch 63: the feature-list card for the updates channel.
func TestBatch63FeatureList(t *testing.T) {
	e := featureListEmbed()
	if !strings.HasPrefix(e.Description, "Here is everything the FFC BOT can do.") || len(e.Description) > 4096 || len(e.Title) > 256 {
		t.Fatal(len(e.Description), e.Title)
	}
	if hasEmoji(e.Title + e.Description) {
		t.Fatal("emoji")
	}
	for _, want := range []string{"**Getting started**", "**Playing**", "**Your stats**", "**Tournaments**", "**Help and info**", "**Fair play**", "**For mods**",
		"`/link`", "**My matches**", "Challenge to a battle", "`/settings`", "FFC mod actions", "The bot never DMs you."} {
		if !strings.Contains(e.Description, want) {
			t.Errorf("missing %q", want)
		}
	}
	if featureListHash() == "" || len(featureListHash()) != 16 {
		t.Fatal(featureListHash())
	}
}

// The config accepts updates_channel as a Discord id only.
func TestBatch63UpdatesChannelConfig(t *testing.T) {
	c := &Config{Guilds: []GuildConfig{{GuildID: "1579260158918533210", UpdatesChannel: "not-an-id"}}}
	if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "updates_channel") {
		t.Fatal("bad updates_channel accepted")
	}
}

// Batch 64: the feature card names the Japanese cross-play patch.
func TestBatch64CrossPlayLine(t *testing.T) {
	if d := featureListEmbed().Description; !strings.Contains(d, "Playing the Japanese version? The cross-play patch at **66.42.113.101/ffc/jp** lets you battle English players too.") || len(d) > 4096 {
		t.Fatal(len(d))
	}
}
