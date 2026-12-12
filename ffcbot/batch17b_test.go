package main

import (
	"strings"
	"testing"
	"time"
)

// Batch 17b unit tests (no database).

func TestLFBBoardText(t *testing.T) {
	since := time.Date(2026, 12, 12, 20, 0, 0, 0, time.UTC)
	es := []LFBEntry{{DiscordID: "1", Name: "Nate", FriendCode: "123456789012", Since: since},
		{DiscordID: "2", Name: "Tyra", FriendCode: "000000000001", Since: since}}
	out := LFBBoardText(es, map[string]string{"1": "Nate", "2": "tyra_*"}, 4)
	for _, want := range []string{"4 online", "2 players looking", "**Nate** · `123456 789012`", "tyra\\_\\* (Tyra)", "<t:1797105600:R>"} {
		if !strings.Contains(out, want) {
			t.Fatalf("%q missing: %s", want, out)
		}
	}
	if strings.Contains(LFBBoardText(nil, nil, -1), "online**") || !strings.Contains(LFBBoardText(nil, nil, -1), "Nobody is looking") {
		t.Fatal(LFBBoardText(nil, nil, -1))
	}
	var many []LFBEntry
	for k := 0; k < 40; k++ {
		many = append(many, LFBEntry{DiscordID: "x", FriendCode: "123456789012", Since: since})
	}
	if out := LFBBoardText(many, nil, 1); !strings.Contains(out, "and 15 more") || len([]rune(out)) > 2000 {
		t.Fatal(out)
	}
	if len(LFBButtons(false)) != 1 || strings.Contains(LFBPingText("a", "r"), "@everyone") {
		t.Fatal("buttons/ping text")
	}
}

func TestLFBConfig(t *testing.T) {
	c := &Config{Guilds: []GuildConfig{{GuildID: "100000000000000001", Main: true}, {GuildID: "100000000000000002"}}}
	if !c.LFBPings(&c.Guilds[0]) || c.LFBPings(&c.Guilds[1]) || c.LFBPingRole() != "Battle pings" {
		t.Fatal("defaults")
	}
	c.LFB = LFBConfig{PingRole: "Pings", Pings: map[string]bool{"100000000000000001": false, "100000000000000002": true}}
	if c.LFBPings(&c.Guilds[0]) || !c.LFBPings(&c.Guilds[1]) || c.LFBPingRole() != "Pings" || len(c.validateBatch17b()) != 0 {
		t.Fatal("overrides")
	}
	c.LFB = LFBConfig{PingRole: "@everyone", Pings: map[string]bool{"999": true}}
	if len(c.validateBatch17b()) != 2 {
		t.Fatal(c.validateBatch17b())
	}
}
