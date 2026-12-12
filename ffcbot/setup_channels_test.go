package main

import (
	"reflect"
	"strings"
	"testing"

	"github.com/bwmarrin/discordgo"
)

// Batch 18: /setup create_channels, the parts that need no database (plan, overwrites, permissions, preview).

func planNames(p ChannelPlan) []string {
	var out []string
	for _, c := range p.Create {
		out = append(out, c.Name)
	}
	return out
}

func planKeys(p ChannelPlan, name string) []string {
	for _, c := range p.Create {
		if c.Name == name {
			return c.Keys
		}
	}
	return nil
}

// The main server gets every channel; an offshoot no panel, status embed or mod dashboard.
func TestPlanChannelsMainOffshoot(t *testing.T) {
	main := PlanChannels(true, map[string]string{})
	if got, want := planNames(main), []string{"links", "battle-reports", "leaderboard", "status", "tournaments", "looking-for-battle",
		"mod-queue", "mod-log", "mod-dashboard"}; !reflect.DeepEqual(got, want) {
		t.Fatal(got)
	}
	if k := planKeys(main, "links"); !reflect.DeepEqual(k, []string{"links_channel", "panel"}) {
		t.Fatal(k)
	}
	if k := planKeys(main, "leaderboard"); !reflect.DeepEqual(k, []string{"leaderboard_channel", "leaderboard_live"}) {
		t.Fatal(k)
	}
	for _, c := range main.Create {
		if c.Mod != strings.HasPrefix(c.Name, "mod-") {
			t.Fatal("privacy", c)
		}
	}
	off := PlanChannels(false, map[string]string{})
	if got, want := planNames(off), []string{"links", "battle-reports", "leaderboard", "tournaments", "looking-for-battle",
		"mod-queue", "mod-log"}; !reflect.DeepEqual(got, want) {
		t.Fatal(got)
	}
	for _, c := range off.Create {
		for _, k := range c.Keys {
			if k == "panel" || k == "status_channel" || k == "mod_dashboard" {
				t.Fatal("main-only setting in an offshoot:", k)
			}
		}
	}
}

// Only unset settings get a channel; a set one is kept, and the panel and live board share an existing channel.
func TestPlanChannelsOnlyUnset(t *testing.T) {
	p := PlanChannels(true, map[string]string{"links_channel": "L", "log_channel": "LOG", "leaderboard_live": "LIVE", "status_channel": "ST"})
	if got, want := planNames(p), []string{"battle-reports", "leaderboard", "tournaments", "looking-for-battle", "mod-queue", "mod-dashboard"}; !reflect.DeepEqual(got, want) {
		t.Fatal(got)
	}
	if k := planKeys(p, "leaderboard"); !reflect.DeepEqual(k, []string{"leaderboard_channel"}) {
		t.Fatal(k)
	}
	if !reflect.DeepEqual(p.Reuse, []ChannelAssign{{"panel", "L"}}) {
		t.Fatal(p.Reuse)
	}
	if len(p.Kept) != 4 {
		t.Fatal(p.Kept)
	}
	all := map[string]string{}
	for _, s := range createSlots {
		all[s.Key] = "x"
	}
	if p := PlanChannels(true, all); !p.Empty() {
		t.Fatal(p)
	}
}

func overwriteOf(os []*discordgo.PermissionOverwrite, id string) *discordgo.PermissionOverwrite {
	for _, o := range os {
		if o.ID == id {
			return o
		}
	}
	return nil
}

// Public channels are read-only for @everyone (view inherited, no messages or threads), the bot can post; mod-only
// channels hide from @everyone and open to the mod role and the bot.
func TestChannelOverwrites(t *testing.T) {
	const basic = discordgo.PermissionViewChannel | discordgo.PermissionSendMessages | discordgo.PermissionEmbedLinks | discordgo.PermissionReadMessageHistory
	pub := ChannelOverwrites("links", false, "G", "BOT", "MOD", true, basic)
	if len(pub) != 2 {
		t.Fatal(pub)
	}
	ev := overwriteOf(pub, "G")
	if ev.Type != discordgo.PermissionOverwriteTypeRole || ev.Allow != 0 || ev.Deny&discordgo.PermissionSendMessages == 0 ||
		ev.Deny&discordgo.PermissionViewChannel != 0 || ev.Deny&(discordgo.PermissionCreatePublicThreads|discordgo.PermissionCreatePrivateThreads) == 0 {
		t.Fatalf("@everyone %+v", ev)
	}
	bot := overwriteOf(pub, "BOT")
	if bot.Type != discordgo.PermissionOverwriteTypeMember || bot.Deny != 0 || bot.Allow&basic != basic ||
		bot.Allow&discordgo.PermissionManageMessages != 0 || bot.Allow&discordgo.PermissionMentionEveryone != 0 {
		t.Fatalf("bot %+v", bot)
	}
	if overwriteOf(pub, "MOD") != nil {
		t.Fatal("mod role in a public channel")
	}
	// Pins when the bot may; threads in #tournaments; the role ping in #looking-for-battle only where it pings.
	if o := overwriteOf(ChannelOverwrites("links", false, "G", "BOT", "", false, basic|discordgo.PermissionManageMessages), "BOT"); o.Allow&discordgo.PermissionManageMessages == 0 {
		t.Fatal(o)
	}
	trn := ChannelOverwrites("tournaments", false, "G", "BOT", "", false, basic)
	if o := overwriteOf(trn, "BOT"); o.Allow&(discordgo.PermissionCreatePrivateThreads|discordgo.PermissionSendMessagesInThreads) !=
		discordgo.PermissionCreatePrivateThreads|discordgo.PermissionSendMessagesInThreads {
		t.Fatal(o)
	}
	if o := overwriteOf(trn, "G"); o.Deny&discordgo.PermissionSendMessagesInThreads != 0 {
		t.Fatal("players must be able to write in their set threads", o)
	}
	if o := overwriteOf(ChannelOverwrites("looking-for-battle", false, "G", "BOT", "", true, basic), "BOT"); o.Allow&discordgo.PermissionMentionEveryone == 0 {
		t.Fatal(o)
	}
	if o := overwriteOf(ChannelOverwrites("looking-for-battle", false, "G", "BOT", "", false, basic), "BOT"); o.Allow&discordgo.PermissionMentionEveryone != 0 {
		t.Fatal(o)
	}
	mod := ChannelOverwrites("mod-queue", true, "G", "BOT", "MOD", true, basic)
	if len(mod) != 3 {
		t.Fatal(mod)
	}
	if o := overwriteOf(mod, "G"); o.Deny != discordgo.PermissionViewChannel || o.Allow != 0 {
		t.Fatalf("@everyone %+v", o)
	}
	if o := overwriteOf(mod, "MOD"); o.Type != discordgo.PermissionOverwriteTypeRole || o.Allow&(discordgo.PermissionViewChannel|discordgo.PermissionSendMessages) !=
		discordgo.PermissionViewChannel|discordgo.PermissionSendMessages || o.Deny != 0 {
		t.Fatalf("mod %+v", o)
	}
	if o := overwriteOf(mod, "BOT"); o.Allow&discordgo.PermissionViewChannel == 0 {
		t.Fatalf("bot %+v", o)
	}
	// No mod role: admins only (they see it through their own permissions), the bot still can.
	if nm := ChannelOverwrites("mod-log", true, "G", "BOT", "", true, basic); len(nm) != 2 || overwriteOf(nm, "BOT") == nil {
		t.Fatal(nm)
	}
}

// What the bot must have: Manage Channels, Manage Roles and every bit it sets in an overwrite.
func TestMissingCreatePerms(t *testing.T) {
	main := PlanChannels(true, map[string]string{})
	all := int64(discordgo.PermissionManageChannels | discordgo.PermissionManageRoles | discordgo.PermissionViewChannel |
		discordgo.PermissionSendMessages | discordgo.PermissionEmbedLinks | discordgo.PermissionReadMessageHistory |
		discordgo.PermissionCreatePublicThreads | discordgo.PermissionCreatePrivateThreads | discordgo.PermissionSendMessagesInThreads |
		discordgo.PermissionMentionEveryone)
	if m := MissingCreatePerms(main, all, "G", "BOT", "MOD", true); m != nil {
		t.Fatal(m)
	}
	if m := MissingCreatePerms(main, discordgo.PermissionAdministrator, "G", "BOT", "", true); m != nil {
		t.Fatal("administrator", m)
	}
	m := MissingCreatePerms(main, all&^(discordgo.PermissionManageRoles|discordgo.PermissionMentionEveryone), "G", "BOT", "MOD", true)
	if !reflect.DeepEqual(m, []string{"Manage Roles", "Mention @everyone, @here, and All Roles"}) {
		t.Fatal(m)
	}
	// An offshoot doesn't ping from its board: no Mention All Roles needed.
	if m := MissingCreatePerms(PlanChannels(false, nil), all&^discordgo.PermissionMentionEveryone, "G", "BOT", "", false); m != nil {
		t.Fatal(m)
	}
	if m := MissingCreatePerms(main, 0, "G", "BOT", "", true); len(m) < 2 || m[0] != "Manage Channels" || m[1] != "Manage Roles" {
		t.Fatal(m)
	}
	if txt := MissingPermsText([]string{"Manage Channels"}); !strings.Contains(txt, "**Manage Channels**") || !strings.Contains(txt, "Nothing was created") {
		t.Fatal(txt)
	}
}

// The preview lists only what is missing, what stays, and says when no mod role is set.
func TestCreatePreviewText(t *testing.T) {
	p := PlanChannels(true, map[string]string{"battle_channel": "B", "log_channel": "LOG", "links_channel": "L"})
	txt := CreatePreviewText(p, "", false, true)
	for _, want := range []string{"a new category **FFC BOT**", "#leaderboard: weekly leaderboard, live leaderboard", "#status", "#mod-queue",
		"#mod-dashboard", "Get started panel: uses the existing <#L>", "battle reports <#B>", "mod log <#LOG>", "No mod role is set",
		"only admins", "15 minutes", "Battle pings"} {
		if !strings.Contains(txt, want) {
			t.Fatalf("%q missing:\n%s", want, txt)
		}
	}
	for _, not := range []string{"#battle-reports", "#mod-log", "#links"} {
		if strings.Contains(txt, not) {
			t.Fatalf("%q listed:\n%s", not, txt)
		}
	}
	txt = CreatePreviewText(PlanChannels(false, nil), "MOD", true, false)
	if !strings.Contains(txt, "the existing category") || !strings.Contains(txt, "<@&MOD>") || strings.Contains(txt, "No mod role") ||
		strings.Contains(txt, "#status") || strings.Contains(txt, "Battle pings") {
		t.Fatal(txt)
	}
}

// /help For mods names the command and still fits a message.
func TestHelpModsCreateChannels(t *testing.T) {
	h := HelpTopic(nil, HelpMods)
	if !strings.Contains(h, "/setup create_channels:True") || len([]rune(h)) > 1900 {
		t.Fatal(len([]rune(h)), h)
	}
}
