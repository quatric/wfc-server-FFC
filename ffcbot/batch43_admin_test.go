package main

import (
	"bytes"
	"log"
	"strings"
	"sync"
	"testing"

	"github.com/bwmarrin/discordgo"
)

// Batch 43 (owner @totomam: "Let's overhaul the mod section ... Ease of use and understanding is key"; "Leave server
// stuff here between you and me, mods are only for moderation and basic troubleshooting").

// /admin: Administrator only in Discord, the moved subcommands, within Discord's limits; /mod keeps moderation only.
func TestBatch43AdminCommand(t *testing.T) {
	var admin, mod *discordgo.ApplicationCommand
	for _, c := range commands {
		switch c.Name {
		case "admin":
			admin = c
		case "mod":
			mod = c
		}
	}
	if admin == nil || admin.DefaultMemberPermissions == nil || *admin.DefaultMemberPermissions != discordgo.PermissionAdministrator {
		t.Fatal("/admin missing or not Administrator-only")
	}
	names := func(os []*discordgo.ApplicationCommandOption) map[string]*discordgo.ApplicationCommandOption {
		out := map[string]*discordgo.ApplicationCommandOption{}
		for _, o := range os {
			out[o.Name] = o
		}
		return out
	}
	a, m := names(admin.Options), names(mod.Options)
	for _, n := range []string{"export", "error-edit", "error-list", "stats", "transfer", "regulars", "setup"} {
		if a[n] == nil {
			t.Errorf("/admin lacks %s", n)
		}
		if m[n] != nil {
			t.Errorf("/mod still has %s", n)
		}
	}
	if s := a["setup"]; s == nil || s.Type != discordgo.ApplicationCommandOptionSubCommandGroup || len(s.Options) != 3 {
		t.Fatal("setup group")
	}
	for _, n := range []string{"match", "restore", "tournament", "rating", "tier-set", "tier-remove", "tier-image", "unlink-player"} {
		if m[n] == nil {
			t.Errorf("/mod lacks %s", n)
		}
	}
	if len(admin.Options) > 25 || len(mod.Options) > 25 {
		t.Fatal("over 25")
	}
	// The match subcommands say what they do.
	for _, s := range m["match"].Options {
		if want := map[string]string{"fix-score": "Fix a match's score", "cancel": "Cancel a match", "enter": "Enter a match the server missed"}[s.Name]; !strings.HasPrefix(s.Description, want) {
			t.Errorf("/mod match %s: %q", s.Name, s.Description)
		}
	}
}

// Who may use /admin: Administrator in the main server, or its owner. Mods, players and other servers' admins can't.
func TestBatch43IsOwnerAdmin(t *testing.T) {
	b, _, _ := restoreTestBot(t)
	g, off := b.guild(testMain), b.guild(testOff)
	adm := member("10")
	adm.Permissions = discordgo.PermissionAdministrator
	if !b.isOwnerAdmin(g, adm) {
		t.Fatal("main-server Administrator refused")
	}
	if b.isOwnerAdmin(off, adm) { // Administrator of the other server only (the fake Discord knows no roles of theirs)
		t.Fatal("another server's admin allowed")
	}
	mgr := member("11")
	mgr.Permissions = discordgo.PermissionManageGuild
	for _, x := range []*discordgo.Member{member(testMod, testModRole), member("1"), mgr} {
		if b.isOwnerAdmin(g, x) {
			t.Fatal("allowed:", x.User.ID)
		}
	}
	if err := b.s.State.GuildAdd(&discordgo.Guild{ID: testMain, OwnerID: "999"}); err != nil {
		t.Fatal(err)
	}
	if !b.isOwnerAdmin(off, member("999")) || !b.isOwnerAdmin(g, member("999")) {
		t.Fatal("the main server's owner refused")
	}
}

// Every moved handler refuses a mod, even when reached without /admin (an old /mod registration, a button, a form).
func TestBatch43AdminHandlersRefuseMods(t *testing.T) {
	b, fd, fs := restoreTestBot(t)
	g := b.guild(testMain)
	mod := member(testMod, testModRole)
	head := member("4343", testModRole) // the main server's mod role = head mod by default
	for name, run := range map[string]func(i *discordgo.InteractionCreate){
		"export":   func(i *discordgo.InteractionCreate) { b.cmdExport(i, g) },
		"stats":    func(i *discordgo.InteractionCreate) { b.cmdStats(i, g) },
		"regulars": func(i *discordgo.InteractionCreate) { b.cmdRegulars(i, g) },
		"transfer": func(i *discordgo.InteractionCreate) {
			b.cmdTransfer(i, g, []*discordgo.ApplicationCommandInteractionDataOption{userOpt("old", "1"), userOpt("new", "2")})
		},
		"xfer button": func(i *discordgo.InteractionCreate) {
			b.onTransferConfirm(i, g, transferPrefix+"1:2:"+i.Member.User.ID)
		},
		"error-list": func(i *discordgo.InteractionCreate) { b.onErrorCommand(i, g, "error-list", nil) },
		"error-edit": func(i *discordgo.InteractionCreate) {
			b.onErrorCommand(i, g, "error-edit", []*discordgo.ApplicationCommandInteractionDataOption{intOpt("code", 60000)})
		},
		"error form": func(i *discordgo.InteractionCreate) {
			b.onErrorModal(i, g, discordgo.ModalSubmitInteractionData{CustomID: errModalPrefix + "60000:60000"})
		},
		"setup": func(i *discordgo.InteractionCreate) { b.cmdSetup(i, g, nil) },
		"consolidate": func(i *discordgo.InteractionCreate) {
			b.onConsolidateButton(i, g, consolidatePrefix+"go:"+i.Member.User.ID+":1")
		},
		"create chans": func(i *discordgo.InteractionCreate) {
			b.onCreateChannelsButton(i, g, createChannelsPrefix+"go:"+i.Member.User.ID+":1")
		},
	} {
		for _, m := range []*discordgo.Member{mod, head, member("1")} {
			run(slash(testMain, m, "mod"))
			calls := fd.take()
			if len(calls) != 1 || !strings.Contains(calls[0].Body, OwnerAdminText) || !strings.Contains(calls[0].Body, `"flags":64`) {
				t.Fatalf("%s by %s: %s", name, m.User.ID, sentText(calls))
			}
		}
	}
	if r := fs.take(); len(r) != 0 {
		t.Fatal("the game server was asked:", r)
	}
	// Through onInteraction: /admin is refused before anything reads it, autocomplete included.
	b.onInteraction(b.s, slash(testMain, mod, "admin", groupOpt("setup", subOpt("channels"))))
	if out := sentText(fd.take()); !strings.Contains(out, OwnerAdminText) {
		t.Fatal(out)
	}
	ac := slash(testMain, mod, "admin", subOpt("error-edit", focused(intOpt("code", 6))))
	ac.Type = discordgo.InteractionApplicationCommandAutocomplete
	b.onInteraction(b.s, ac)
	if cs := choicesOf(t, fd.take()); len(cs) != 0 {
		t.Fatal(cs)
	}
}

// /admin reaches the old handlers: an admin's /admin stats is answered by the stats handler (here: no database).
func TestBatch43AdminRoutes(t *testing.T) {
	for _, c := range []struct {
		in   discordgo.ApplicationCommandInteractionData
		name string
		sub  string
	}{
		{discordgo.ApplicationCommandInteractionData{Name: "admin", Options: []*discordgo.ApplicationCommandInteractionDataOption{subOpt("export")}}, "mod", "export"},
		{discordgo.ApplicationCommandInteractionData{Name: "admin", Options: []*discordgo.ApplicationCommandInteractionDataOption{subOpt("error-edit", intOpt("code", 1))}}, "mod", "error-edit"},
		{discordgo.ApplicationCommandInteractionData{Name: "admin", Options: []*discordgo.ApplicationCommandInteractionDataOption{groupOpt("setup", subOpt("consolidate"))}}, "setup", "consolidate"},
		{discordgo.ApplicationCommandInteractionData{Name: "admin", Options: []*discordgo.ApplicationCommandInteractionDataOption{groupOpt("setup", subOpt("channels", chanOpt("links_channel", "L")))}}, "setup", "links_channel"},
	} {
		d, ok := unwrapAdmin(c.in)
		if !ok || d.Name != c.name || len(d.Options) == 0 || d.Options[0].Name != c.sub {
			t.Fatalf("%+v -> %+v %v", c.in, d, ok)
		}
	}
	if _, ok := unwrapAdmin(discordgo.ApplicationCommandInteractionData{Name: "admin", Options: []*discordgo.ApplicationCommandInteractionDataOption{subOpt("tier-set")}}); ok {
		t.Fatal("/admin tier-set is not an /admin subcommand")
	}
}

// journal: what the bot logs (log.Printf) while a test runs (owner actions go there, batch 43).
type journal struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (j *journal) Write(p []byte) (int, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.buf.Write(p)
}

func (j *journal) String() string {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.buf.String()
}

func captureJournal(t *testing.T) *journal {
	t.Helper()
	j := &journal{}
	old, flags := log.Writer(), log.Flags()
	log.SetOutput(j)
	t.Cleanup(func() { log.SetOutput(old); log.SetFlags(flags) })
	return j
}
