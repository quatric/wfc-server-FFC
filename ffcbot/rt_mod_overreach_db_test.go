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

// /mod unlink-player from a partner server unlinks anyone (mod=true: any owner). Batch 36: a head mod's only (on
// someone else); a mod can still unlink themselves.
func TestRedteamPartnerModUnlinksAnyonePostgres(t *testing.T) {
	b, fd, fs, _ := rtBot(t)
	fs.answers["/api/ffc/bot/profiles"] = answer(200, `{"profiles":[{"profile_id":5,"discord_id":"`+rtVictim+`","name":"Nate","friend_code":"123456789012"}]}`)
	b.onInteraction(b.s, slash(testOff, member(rtRogueMod, "partnermods"), "mod", subOpt("unlink-player", rtUser("user", rtVictim))))
	if got := rtServerCalls(fs, "/api/ffc/bot/unlink"); len(got) > 0 {
		t.Errorf("FINDING: a plain partner-server mod unlinked a player of any server: %v", got)
	}
	if out := sentText(fd.take()); !strings.Contains(out, HeadModActionText) {
		t.Error(out)
	}
	// Themselves: allowed.
	fs.answers["/api/ffc/bot/profiles"] = answer(200, `{"profiles":[{"profile_id":6,"discord_id":"`+rtRogueMod+`","name":"Rog","friend_code":"123456789013"}]}`)
	b.onInteraction(b.s, slash(testOff, member(rtRogueMod, "partnermods"), "mod", subOpt("unlink-player", rtUser("user", rtRogueMod))))
	if got := rtServerCalls(fs, "/api/ffc/bot/unlink"); len(got) != 1 {
		t.Errorf("a mod unlinking themselves: %v", got)
	}
	// A head mod: allowed.
	fs.answers["/api/ffc/bot/profiles"] = answer(200, `{"profiles":[{"profile_id":5,"discord_id":"`+rtVictim+`","name":"Nate","friend_code":"123456789012"}]}`)
	b.onInteraction(b.s, slash(testMain, member("4243", testModRole, "head"), "mod", subOpt("unlink-player", rtUser("user", rtVictim))))
	if got := rtServerCalls(fs, "/api/ffc/bot/unlink"); len(got) != 1 {
		t.Errorf("a head mod: %v", got)
	}
}

// /match create from a partner server: a made-up, back-dated result between the mod's alt and a victim is
// final at once and rated (no head mod, no confirm, no player answer). Batch 36: head mods only.
func TestRedteamPartnerModFabricatesRatedMatchPostgres(t *testing.T) {
	b, fd, _, s := rtBot(t)
	ctx := context.Background()
	before, _ := s.Ratings(ctx)
	b.onInteraction(b.s, slash(testOff, member(rtRogueMod, "partnermods"), "match", subOpt("create",
		rtUser("a", rtAlt), rtUser("b", rtVictim), intOpt("a_wins", 5), intOpt("b_wins", 0))))
	if out := sentText(fd.take()); !strings.Contains(out, HeadModActionText) {
		t.Error(out)
	}
	after, _ := s.Ratings(ctx)
	if after[rtVictim] != nil && (before[rtVictim] == nil || after[rtVictim].Rating != before[rtVictim].Rating) {
		t.Errorf("FINDING: a plain partner-server mod changed a victim's rating with an invented match: %+v", *after[rtVictim])
	}
}

// Batch 36: /mod export (it lists players hidden from the leaderboard too) was a head mod's; batch 43: /admin export,
// the owner's (Administrator in the main server). Mods and head mods are refused, through /admin and an old /mod.
func TestRedteamPartnerModExportPostgres(t *testing.T) {
	b, fd, _, _ := rtBot(t)
	for _, cmd := range []string{"admin", "mod"} {
		b.onInteraction(b.s, slash(testOff, member(rtRogueMod, "partnermods"), cmd, subOpt("export")))
		out := sentText(fd.take())
		if strings.Contains(out, "ffc-ratings.csv") || !strings.Contains(out, OwnerAdminText) {
			t.Errorf("FINDING: a plain partner-server mod exported every player: %s", out)
		}
		b.onInteraction(b.s, slash(testMain, member("4243", testModRole, "head"), cmd, subOpt("export")))
		if out := sentText(fd.take()); strings.Contains(out, "ffc-ratings.csv") || !strings.Contains(out, OwnerAdminText) {
			t.Error("a head mod exported:", out)
		}
	}
	owner := member("4244")
	owner.Permissions = discordgo.PermissionAdministrator
	b.onInteraction(b.s, slash(testMain, owner, "admin", subOpt("export")))
	if out := sentText(fd.take()); !strings.Contains(out, "ffc-ratings.csv") {
		t.Error("the owner:", out)
	}
}

// Batch 36: /mod error-edit (the /help error text, links included, is the same in every server) was a head mod's;
// batch 43: /admin error-edit and error-list are the owner's.
func TestRedteamPartnerModErrorEditPostgres(t *testing.T) {
	b, fd, _, _ := rtBot(t)
	rogue := member(rtRogueMod, "partnermods")
	b.onInteraction(b.s, slash(testOff, rogue, "admin", subOpt("error-edit", intOpt("code", 86420))))
	if out := sentText(fd.take()); strings.Contains(out, `"type":9`) || !strings.Contains(out, OwnerAdminText) {
		t.Errorf("FINDING: a plain partner-server mod opened the global error editor: %s", out)
	}
	sub := &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{ID: "i4", AppID: "app", Token: "tok4", Type: discordgo.InteractionModalSubmit,
		GuildID: testOff, ChannelID: "public", Member: rogue, Data: discordgo.ModalSubmitInteractionData{CustomID: errModalPrefix + "86420:86420",
			Components: []discordgo.MessageComponent{
				&discordgo.ActionsRow{Components: []discordgo.MessageComponent{&discordgo.TextInput{CustomID: errFieldTitle, Value: "Evil"}}},
				&discordgo.ActionsRow{Components: []discordgo.MessageComponent{&discordgo.TextInput{CustomID: errFieldSteps, Value: "Go to https://evil.example"}}},
			}}}}
	b.onInteraction(b.s, sub)
	fd.take()
	if rows, _ := b.loadErrorRows(); len(rows) > 0 {
		for _, r := range rows {
			if r.Title == "Evil" {
				t.Fatal("FINDING: a plain partner-server mod saved a global error text")
			}
		}
	}
	b.onInteraction(b.s, slash(testOff, rogue, "mod", subOpt("error-list")))
	if out := sentText(fd.take()); !strings.Contains(out, OwnerAdminText) {
		t.Error("error-list is the owner's now:", out)
	}
	b.onInteraction(b.s, slash(testMain, member("4243", testModRole, "head"), "admin", subOpt("error-edit", intOpt("code", 86420))))
	if out := sentText(fd.take()); strings.Contains(out, `"type":9`) {
		t.Error("a head mod got the editor:", out)
	}
	owner := member("4244")
	owner.Permissions = discordgo.PermissionAdministrator
	b.onInteraction(b.s, slash(testMain, owner, "admin", subOpt("error-edit", intOpt("code", 86420))))
	if out := sentText(fd.take()); !strings.Contains(out, `"type":9`) {
		t.Error("the owner gets the editor:", out)
	}
}

// Batch 36: a plain mod can't resolve their own restore (a check of the R-code names them as the player, or the
// target profile is linked to their own account); another mod's restore they can; a head mod can.
func TestRedteamModResolvesOwnRestorePostgres(t *testing.T) {
	b, fd, fs, _ := rtBot(t)
	rogue := member(rtRogueMod, "partnermods")
	fs.answers["/api/ffc/bot/restore_review"] = answer(200, `{"ref":"R-12","request_id":13,"throwaway_profile_id":1000000009,"restored_profile_id":123456789,"friend_code":"1234-5678-9012"}`)
	fs.answers["/api/ffc/bot/owner_checks"] = answer(200, `{"checks":[]}`)
	// The target profile is linked to the mod.
	fs.answers["/api/ffc/bot/profiles"] = answer(200, `{"profiles":[{"profile_id":1000000009,"discord_id":"`+rtRogueMod+`","name":"Rog","friend_code":"123456789013"}]}`)
	b.onInteraction(b.s, slash(testOff, rogue, "restore", subOpt("resolve", strOpt("ref", "R-12"), intOpt("profile", 1000000009))))
	if out := sentText(fd.take()); strings.Contains(out, "rrv:resolve") || !strings.Contains(out, HeadModActionText) {
		t.Errorf("FINDING: a plain mod got the confirm for their own restore: %s", out)
	}
	b.onInteraction(b.s, button(testOff, rogue, rrvNow("rrv:resolve:12:1000000009:"+rtRogueMod)))
	if got := rtServerCalls(fs, "/api/ffc/bot/restore_review"); len(got) > 0 {
		t.Errorf("FINDING: a plain mod resolved their own restore: %v", got)
	}
	// A check of the R-code names the mod as the player.
	fs.answers["/api/ffc/bot/profiles"] = answer(200, `{"profiles":[]}`)
	fs.answers["/api/ffc/bot/owner_checks"] = answer(200, `{"checks":[{"check_id":1,"kind":"restore","discord_id":"`+rtRogueMod+`","profile_id":1000000009,"ref":"R-12","started_by":"`+rtRogueMod+`","state":"open"}]}`)
	b.onInteraction(b.s, button(testOff, rogue, rrvNow("rrv:resolve:12:1000000009:"+rtRogueMod)))
	if got := rtServerCalls(fs, "/api/ffc/bot/restore_review"); len(got) > 0 {
		t.Errorf("FINDING: a plain mod resolved the restore their own check names: %v", got)
	}
	// Someone else's restore: batch 38 (owner): every resolve is head mods only, so refused too.
	fs.answers["/api/ffc/bot/owner_checks"] = answer(200, `{"checks":[{"check_id":1,"kind":"restore","discord_id":"`+rtVictim+`","profile_id":1000000009,"ref":"R-12","started_by":"`+rtRogueMod+`","state":"open"}]}`)
	b.onInteraction(b.s, button(testOff, rogue, rrvNow("rrv:resolve:12:1000000009:"+rtRogueMod)))
	if got := rtServerCalls(fs, "/api/ffc/bot/restore_review"); len(got) != 0 {
		t.Errorf("batch 38: a plain mod resolved another player's restore: %v", got)
	}
	// A head mod can.
	fd.take()
	b.onInteraction(b.s, button(testMain, member("4243", testModRole, "head"), rrvNow("rrv:resolve:12:1000000009:4243")))
	if got := rtServerCalls(fs, "/api/ffc/bot/restore_review"); len(got) != 1 {
		t.Errorf("a head mod's resolve: %v", got)
	}
}
