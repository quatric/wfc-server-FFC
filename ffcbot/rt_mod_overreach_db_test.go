package main

// Red team 2026-12-14: what a PLAIN mod of a secondary ("approved", not main) server can do to any player of the
// whole FFC community. CanModerate (equal21.go:151) = mod role or Administrator in the server the command runs in,
// so whoever runs a partner server (and can give themselves Administrator there) holds these powers globally.
// Run: FFCBOT_TEST_PG=<throwaway db url> go test -run Redteam ./...

import (
	"context"
	"strings"
	"testing"

	"github.com/bwmarrin/discordgo"
)

const (
	rtVictim   = "700000000000000001"
	rtRogueMod = "700000000000000666" // mod (or Administrator) of the partner server only
	rtAlt      = "700000000000000667" // the rogue mod's alt account
)

func rtBot(t *testing.T) (*Bot, *fakeDiscord, *fakeServer, *Store) {
	b, fd, fs, s := dbBot(t)
	// Main server has a head-mod role; the partner server "off" is just approved, with its own mod role.
	b.cfgp.Store(&Config{Guilds: []GuildConfig{
		{GuildID: testMain, Main: true, ModRole: testModRole, HeadModRole: "head", LogChannel: testModLog, BattleChannel: "battles"},
		{GuildID: testOff, ModRole: "partnermods", LogChannel: "offlog"},
	}})
	fs.answers["/api/ffc/bot/profiles"] = answer(200, `{"profiles":[]}`)
	fs.answers["/api/ffc/bot/transfer"] = answer(200, `{"moved":1}`)
	fs.answers["/api/ffc/bot/unlink"] = answer(200, `{"unlinked":true}`)
	return b, fd, fs, s
}

func rtModGroup(guild string, m *discordgo.Member, group, sub string, opts ...*discordgo.ApplicationCommandInteractionDataOption) *discordgo.InteractionCreate {
	return slash(guild, m, "mod", &discordgo.ApplicationCommandInteractionDataOption{Name: group,
		Type: discordgo.ApplicationCommandOptionSubCommandGroup, Options: []*discordgo.ApplicationCommandInteractionDataOption{subOpt(sub, opts...)}})
}

func rtUser(name, id string) *discordgo.ApplicationCommandInteractionDataOption {
	return &discordgo.ApplicationCommandInteractionDataOption{Name: name, Type: discordgo.ApplicationCommandOptionUser, Value: id}
}

func rtServerCalls(fs *fakeServer, path string) []string {
	var out []string
	for _, r := range fs.take() {
		if strings.Contains(r, path) {
			out = append(out, r)
		}
	}
	return out
}

// /mod transfer old:<victim> new:<me> from a partner server: the victim's game links, match history and rating move
// to the rogue mod's account. No head-mod or owner check, no second person.
func TestRedteamPartnerModTransfersVictimToSelfPostgres(t *testing.T) {
	b, fd, fs, _ := rtBot(t)
	rogue := member(rtRogueMod, "partnermods")
	b.onInteraction(b.s, slash(testOff, rogue, "mod", subOpt("transfer", rtUser("old", rtVictim), rtUser("new", rtRogueMod))))
	fd.take()
	b.onInteraction(b.s, button(testOff, rogue, transferPrefix+rtVictim+":"+rtRogueMod+":"+rtRogueMod))
	if got := rtServerCalls(fs, "/api/ffc/bot/transfer"); len(got) > 0 {
		t.Errorf("FINDING: a plain mod of a partner server moved another player's account to themselves: %v", got)
	}
}

// /mod unlink-player from a partner server unlinks anyone (mod=true: any owner).
func testRedteamPartnerModUnlinksAnyonePostgres(t *testing.T) {
	b, _, fs, _ := rtBot(t)
	fs.answers["/api/ffc/bot/profiles"] = answer(200, `{"profiles":[{"profile_id":5,"discord_id":"`+rtVictim+`","name":"Nate","friend_code":"123456789012"}]}`)
	b.onInteraction(b.s, slash(testOff, member(rtRogueMod, "partnermods"), "mod", subOpt("unlink-player", rtUser("user", rtVictim))))
	if got := rtServerCalls(fs, "/api/ffc/bot/unlink"); len(got) > 0 {
		t.Errorf("FINDING: a plain partner-server mod unlinked a player of any server: %v", got)
	}
}

// /mod match create from a partner server: a made-up, back-dated result between the mod's alt and a victim is
// final at once and rated (no head mod, no confirm, no player answer).
func testRedteamPartnerModFabricatesRatedMatchPostgres(t *testing.T) {
	b, _, _, s := rtBot(t)
	ctx := context.Background()
	before, _ := s.Ratings(ctx)
	b.onInteraction(b.s, rtModGroup(testOff, member(rtRogueMod, "partnermods"), "match", "create",
		rtUser("a", rtAlt), rtUser("b", rtVictim), intOpt("a_wins", 5), intOpt("b_wins", 0)))
	after, _ := s.Ratings(ctx)
	if after[rtVictim] != nil && (before[rtVictim] == nil || after[rtVictim].Rating != before[rtVictim].Rating) {
		t.Errorf("FINDING: a plain partner-server mod changed a victim's rating with an invented match: %+v", *after[rtVictim])
	}
}
