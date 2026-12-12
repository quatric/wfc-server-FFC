package main

import (
	"strings"
	"testing"

	"github.com/bwmarrin/discordgo"
)

// Batch 17a (player UX and onboarding) unit tests; the database parts: store_batch17a_db_test.go.

// b17Bot: the restore test bot with a links channel in the main server.
func b17Bot(t *testing.T) (*Bot, *fakeDiscord, *fakeServer) {
	t.Helper()
	b, fd, fs := restoreTestBot(t)
	cfg := *b.cfg()
	cfg.Guilds = append([]GuildConfig(nil), cfg.Guilds...)
	cfg.Guilds[0].LinksChannel = "links"
	b.cfgp.Store(&cfg)
	return b, fd, fs
}

// Item 6: /link works in any channel (no "please use /link in #links"), privately.
func TestLinkAnywhere(t *testing.T) {
	b, fd, _ := b17Bot(t)
	b.onInteraction(b.s, slash(testMain, member("1"), "link", strOpt("friend_code", "123456789012"))) // channel "public"
	out := sentText(fd.take())
	if strings.Contains(out, "Please use /link") || !strings.Contains(out, `"flags":64`) {
		t.Fatal(out)
	}
}

// Item 7: the friend code is read back (as the game shows it) with Confirm / Edit before the game server is asked;
// a code that isn't 12 digits is refused without a call; the form leads to the same card.
func TestFriendCodeReadBack(t *testing.T) {
	text, comps, ok := ReadBack("1234-5678-9012")
	if !ok || !strings.Contains(text, "# 123456 789012") || len(comps) != 1 {
		t.Fatal(text, comps)
	}
	if _, _, ok := ReadBack("12345"); ok {
		t.Fatal("short code accepted")
	}
	if f := LinkModal("123456789012"); f.CustomID != linkModalID || ModalValues(f.Components)[linkFCField] != "123456 789012" || len([]rune(f.Title)) > 45 {
		t.Fatal(f)
	}
	b, fd, fs := b17Bot(t)
	b.onInteraction(b.s, slash(testMain, member("1"), "link", strOpt("friend_code", "12 34")))
	if out := sentText(fd.take()); !strings.Contains(out, "isn't a valid friend code") || strings.Contains(out, "ux:fc:ok") || len(fs.take()) != 0 {
		t.Fatal(out)
	}
	// Edit opens the form prefilled; the form's answer is the card again (a new private message from a public post,
	// the same message updated from the private card).
	b.onInteraction(b.s, button(testMain, member("1"), "ux:fc:edit:123456789012"))
	if out := sentText(fd.take()); !strings.Contains(out, `"type":9`) || !strings.Contains(out, "123456 789012") {
		t.Fatal(out)
	}
	sub := modal(testMain, member("1"), linkModalID, map[string]string{linkFCField: "210987654321"})
	b.onInteraction(b.s, sub)
	if out := sentText(fd.take()); !strings.Contains(out, `"type":4`) || !strings.Contains(out, "210987 654321") || !strings.Contains(out, `"flags":64`) {
		t.Fatal(out)
	}
	sub.Message = &discordgo.Message{Flags: discordgo.MessageFlagsEphemeral}
	b.onInteraction(b.s, sub)
	if out := sentText(fd.take()); !strings.Contains(out, `"type":7`) {
		t.Fatal(out)
	}
	// Confirm: the server is asked for exactly that code; the steps replace the card (buttons gone).
	fs.answers["/api/ffc/bot/link/start"] = answer(200, `{"request_id":9,"profile_id":5,"name":"Nate","challenge_code":"999100000123"}`)
	b.onInteraction(b.s, button(testMain, member("1"), "ux:fc:ok:210987654321"))
	calls := fd.take()
	if reqs := strings.Join(fs.take(), "\n"); !strings.Contains(reqs, "210987654321") {
		t.Fatal(reqs)
	}
	if out := sentText(calls); !strings.Contains(out, "999100 000123") || !strings.Contains(out, `"components":[]`) {
		t.Fatal(out)
	}
}

// modal: a form of batch 17a coming back with the given values.
func modal(guild string, m *discordgo.Member, id string, vals map[string]string) *discordgo.InteractionCreate {
	var rows []discordgo.MessageComponent
	for k, v := range vals {
		rows = append(rows, &discordgo.ActionsRow{Components: []discordgo.MessageComponent{&discordgo.TextInput{CustomID: k, Value: v}}})
	}
	return &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{ID: "i4", AppID: "app", Token: "tok4", Type: discordgo.InteractionModalSubmit,
		GuildID: guild, ChannelID: "public", Member: m, Data: discordgo.ModalSubmitInteractionData{CustomID: id, Components: rows}}}
}
