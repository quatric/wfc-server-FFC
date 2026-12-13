package main

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/bwmarrin/discordgo"
)

// Batch 22 database tests (FFCBOT_TEST_PG): the vivosaur tier list (store, /tierlist, /mod tier-set|tier-remove,
// autocomplete, paging, the mod gate and the mod-log fan-out) and the tier choice on the looking-for-battle board.

// lfbTierPick: the tier select's answer (value "any", "t:<label>" or "other").
func lfbTierPick(guild string, m *discordgo.Member, pid, value string) *discordgo.InteractionCreate {
	i := button(guild, m, "lfb:tier:"+pid)
	i.Data = discordgo.MessageComponentInteractionData{CustomID: "lfb:tier:" + pid, ComponentType: discordgo.SelectMenuComponent, Values: []string{value}}
	return i
}

// lfbJoin: I want to battle, then a tier (a player with one linked game, profile pid).
func lfbJoin(b *Bot, guild string, m *discordgo.Member, pid, value string) {
	b.onInteraction(b.s, button(guild, m, "lfb:on"))
	b.onInteraction(b.s, lfbTierPick(guild, m, pid, value))
}

func clearTiers(t *testing.T, s *Store) {
	t.Helper()
	if _, err := s.pool.Exec(context.Background(), "DELETE FROM vivosaur_tiers"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = s.pool.Exec(context.Background(), "DELETE FROM vivosaur_tiers") })
}

func TestBatch22TierStorePostgres(t *testing.T) {
	_, _, _, s := dbBot(t)
	clearTiers(t, s)
	ctx := context.Background()
	at := time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)
	if created, err := s.SetVivoTier(ctx, VivoTier{Name: "Aeros", Tier: "S", Note: "fast", UpdatedBy: "41", UpdatedAt: at}); err != nil || !created {
		t.Fatal(created, err)
	}
	// Unique ignoring case: the same row, the new spelling kept.
	if created, err := s.SetVivoTier(ctx, VivoTier{Name: "AEROS", Tier: "A", UpdatedBy: "42", UpdatedAt: at.Add(time.Hour)}); err != nil || created {
		t.Fatal(created, err)
	}
	_, _ = s.SetVivoTier(ctx, VivoTier{Name: "Spinax", Tier: "B", UpdatedBy: "42", UpdatedAt: at})
	rows, err := s.VivoTiers(ctx)
	if err != nil || len(rows) != 2 || rows[0].Name != "AEROS" || rows[0].Tier != "A" || rows[0].Note != "" || !rows[0].UpdatedAt.Equal(at.Add(time.Hour)) {
		t.Fatal(rows, err)
	}
	if v, ok, err := s.VivoTierByName(ctx, "aeros"); err != nil || !ok || v.UpdatedBy != "42" {
		t.Fatal(v, ok, err)
	}
	if _, ok, err := s.VivoTierByName(ctx, "nobody"); err != nil || ok {
		t.Fatal(ok, err)
	}
	// The editor follows a transfer (and becomes a tombstone after /forget-me).
	if err := s.RewriteMember(ctx, "42", "43", false); err != nil {
		t.Fatal(err)
	}
	if v, _, _ := s.VivoTierByName(ctx, "Spinax"); v.UpdatedBy != "43" {
		t.Fatal(v)
	}
	if v, ok, err := s.RemoveVivoTier(ctx, "spinax"); err != nil || !ok || v.Name != "Spinax" || v.Tier != "B" {
		t.Fatal(v, ok, err)
	}
	if _, ok, err := s.RemoveVivoTier(ctx, "spinax"); err != nil || ok {
		t.Fatal(ok, err)
	}
	// The schema runs again without harm (idempotent migrations).
	if _, err := s.pool.Exec(ctx, schema22); err != nil {
		t.Fatal(err)
	}
}

// modLogs22: the mod-log posts of both servers; each must ping nobody.
func modLogs22(t *testing.T, calls []discordCall) map[string][]string {
	t.Helper()
	out := map[string][]string{}
	for _, ch := range []string{testModLog, "offlog"} {
		for _, c := range callsTo(calls, "POST", "/channels/"+ch+"/messages") {
			parse, users, roles, ok := allowed(t, c.Body)
			if !ok || len(parse)+len(users)+len(roles) != 0 {
				t.Fatalf("mod log may ping: %s", c.Body)
			}
			out[ch] = append(out[ch], c.Body)
		}
	}
	return out
}

func autocomplete22(guild string, m *discordgo.Member, name string, opts ...*discordgo.ApplicationCommandInteractionDataOption) *discordgo.InteractionCreate {
	i := slash(guild, m, name, opts...)
	i.Type = discordgo.InteractionApplicationCommandAutocomplete
	return i
}

func TestBatch22TierListCommandsPostgres(t *testing.T) {
	b, g, _, s := b21Bot(t)
	clearTiers(t, s)
	b.cool.Reset()
	ctx := context.Background()
	mod := member(testMod, testModRole)

	// Empty: one private line pointing mods to the command.
	b.onInteraction(b.s, slash(testMain, member("1"), "tierlist"))
	if out := g.out21(); !strings.Contains(out, tierListEmpty) || !strings.Contains(out, `"flags":64`) {
		t.Fatal(out)
	}
	// The mod gate: a member is refused in either server, nothing stored.
	b.onInteraction(b.s, slash(testOff, member("1"), "mod", subOpt("tier-set", strOpt("vivosaur", "Aeros"), strOpt("tier", "S"))))
	if out := g.out21(); !strings.Contains(out, "Only mods") {
		t.Fatal(out)
	}
	if rows, _ := s.VivoTiers(ctx); len(rows) != 0 {
		t.Fatal(rows)
	}
	// A mod of the other server sets one: sanitised note, every mod log, no pings.
	b.onInteraction(b.s, slash(testOff, mod, "mod", subOpt("tier-set", strOpt("vivosaur", "  Aeros "), strOpt("tier", "s"),
		strOpt("note", "<@1> fast\nopener @everyone"))))
	calls, out := g.take21()
	logs := modLogs22(t, calls)
	if len(logs[testModLog]) != 1 || len(logs["offlog"]) != 1 || !strings.Contains(logs[testModLog][0], "<@"+testMod+"> added **Aeros** to tier **S**") ||
		!strings.Contains(logs[testModLog][0], "in **Offshoot**") {
		t.Fatal(out)
	}
	if !strings.Contains(out, "Saved: **Aeros** (Aerosteon) · #101 is tier **S**") || !strings.Contains(out, `"flags":64`) {
		t.Fatal(out)
	}
	if v, ok, _ := s.VivoTierByName(ctx, "aeros"); !ok || v.Tier != "S" || v.Note != "1 fast opener everyone" || v.UpdatedBy != testMod {
		t.Fatal(v)
	}
	// A tier that isn't a label is refused; a name is sanitised (no mentions).
	b.onInteraction(b.s, slash(testMain, mod, "mod", subOpt("tier-set", strOpt("vivosaur", "Spinax"), strOpt("tier", "Q"))))
	if out := g.out21(); !strings.Contains(out, `Pick a tier from the list: Nigo, S+, S, A, B, C, D, D\\*, E, F.`) {
		t.Fatal(out)
	}
	b.onInteraction(b.s, slash(testMain, mod, "mod", subOpt("tier-set", strOpt("vivosaur", "<@99>  Spi   nax"), strOpt("tier", "B"))))
	g.take21()
	if _, ok, _ := s.VivoTierByName(ctx, "99 Spi nax"); !ok {
		t.Fatal("sanitised name")
	}
	// Moving one: "moved" in the logs.
	b.onInteraction(b.s, slash(testMain, mod, "mod", subOpt("tier-set", strOpt("vivosaur", "99 spi nax"), strOpt("tier", "A"))))
	if logs := modLogs22(t, g.calls21()); len(logs["offlog"]) != 1 || !strings.Contains(logs["offlog"][0], "moved **99 spi nax** to tier **A**") {
		t.Fatal(logs)
	}

	// /tierlist: public, grouped by tier; a second use within the cooldown is refused privately.
	b.cool.Reset()
	b.onInteraction(b.s, slash(testMain, member("1"), "tierlist"))
	out = g.out21()
	if strings.Contains(out, `"flags":64`) || !strings.Contains(out, `**S** · Aeros\n**A** · 99 spi nax`) || !strings.Contains(out, tierListTitle) ||
		!strings.Contains(out, `"parse":[]`) {
		t.Fatal(out)
	}
	b.onInteraction(b.s, slash(testMain, member("1"), "tierlist"))
	if out := g.out21(); !strings.Contains(out, "You just used /tierlist") {
		t.Fatal(out)
	}
	// One vivosaur.
	b.onInteraction(b.s, slash(testMain, member("2"), "tierlist", strOpt("vivosaur", "AEROS")))
	if out := g.out21(); !strings.Contains(out, `"title":"Vivosaur tier list"`) || !strings.Contains(out, `**Aeros** (Aerosteon) · #101 · **S** tier\n**Note:** 1 fast opener everyone`) ||
		strings.Contains(out, `"flags":64`) {
		t.Fatal(out)
	}
	b.onInteraction(b.s, slash(testMain, member("3"), "tierlist", strOpt("vivosaur", "Nobody")))
	if out := g.out21(); !strings.Contains(out, "isn't on the tier list yet") || !strings.Contains(out, `"flags":64`) {
		t.Fatal(out)
	}

	// Autocomplete: the names on the list (with their tier), plus the config's known names for tier-set; the labels.
	cfg := *b.cfg()
	cfg.VivosaurNames = []string{"Aerosaur", "Aeros", "Tricera"}
	b.cfgp.Store(&cfg)
	b.onInteraction(b.s, autocomplete22(testMain, member("1"), "tierlist", focused(strOpt("vivosaur", "ae"))))
	if cs := choicesOf(t, g.calls21()); fmt.Sprint(cs) != "[[Aeros (Aerosteon) · #101 · S tier Aeros]]" { // batch 23: with the roster's long name and number
		t.Fatal(cs)
	}
	b.onInteraction(b.s, autocomplete22(testMain, mod, "mod", subOpt("tier-set", focused(strOpt("vivosaur", "ae")))))
	if cs := choicesOf(t, g.calls21()); fmt.Sprint(cs) != "[[Aeros (Aerosteon) · #101 · S tier Aeros] [Aerosaur Aerosaur] "+
		"[Aopteryx (Archaeopteryx) · #31 Aopteryx] [Nasaur (Leaellynasaurus) · #62 Nasaur] [Archaeo (Archaeoceratops) · #106 Archaeo]]" { // batch 23: + the roster
		t.Fatal(cs)
	}
	b.onInteraction(b.s, autocomplete22(testMain, mod, "mod", subOpt("tier-set", strOpt("vivosaur", "x"), focused(strOpt("tier", "")))))
	if cs := choicesOf(t, g.calls21()); len(cs) != 10 || cs[0] != [2]string{"Nigo tier", "Nigo"} || cs[7] != [2]string{"D* tier", "D*"} {
		t.Fatal(cs)
	}

	// A long list: pages with ◀ ▶; the owner turns their message, anyone else gets a private copy.
	for k := 0; k < 200; k++ {
		if _, err := s.SetVivoTier(ctx, VivoTier{Name: fmt.Sprintf("Vivosaur %03d", k), Tier: DefaultTierLabels[k%5], UpdatedAt: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	b.cool.Reset()
	b.onInteraction(b.s, slash(testMain, member("1"), "tierlist"))
	if out := g.out21(); !strings.Contains(out, "tl:1:1:next") || !strings.Contains(out, "Page 1/") {
		t.Fatal(out)
	}
	b.onInteraction(b.s, button(testMain, member("1"), "tl:1:1:next"))
	out = g.out21()
	if !strings.Contains(out, `"type":6`) || !strings.Contains(out, "Page 2/") || !strings.Contains(out, "tl:2:1:prev") {
		t.Fatal(out)
	}
	b.onInteraction(b.s, button(testMain, member("2"), "tl:1:1:next"))
	out = g.out21()
	if !strings.Contains(out, `"type":5`) || !strings.Contains(out, `"flags":64`) || !strings.Contains(out, "tl:2:2:") {
		t.Fatal(out)
	}

	// Remove: every mod log, no pings; again: not on the list.
	b.onInteraction(b.s, slash(testMain, mod, "mod", subOpt("tier-remove", strOpt("vivosaur", "aeros"))))
	calls, out = g.take21()
	if logs := modLogs22(t, calls); len(logs[testModLog]) != 1 || len(logs["offlog"]) != 1 ||
		!strings.Contains(logs["offlog"][0], "<@"+testMod+"> removed **Aeros** (tier S) from the tier list (in **FFC Main**)") {
		t.Fatal(out)
	}
	b.onInteraction(b.s, slash(testMain, mod, "mod", subOpt("tier-remove", strOpt("vivosaur", "aeros"))))
	if out := g.out21(); !strings.Contains(out, "isn't on the tier list.") {
		t.Fatal(out)
	}
	noDMs(t, g.calls21())
}

// The looking-for-battle board: the tier select comes first, "Other…" opens the form, typed text is sanitised and
// shown on the board and in the ping line (no user mentions), a listed player changes their tier without a new ping.
func TestBatch22LFBTierPostgres(t *testing.T) {
	b, rd, _, s := bot17b(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 13, 20, 0, 0, 0, time.UTC)
	b.now = func() time.Time { return now }
	rd.set("GET /api/v9/guilds/"+testMain+"/roles", 200, `[{"id":"pingrole","name":"Battle pings"}]`)
	b.onInteraction(b.s, slash(testMain, admin("9"), "setup", chanOpt("lfb_channel", "lfbch")))
	rd.take()

	// I want to battle: the select (nothing listed yet).
	b.onInteraction(b.s, button(testMain, member("111"), "lfb:on"))
	out := sentText(rd.take())
	for _, want := range []string{"lfb:tier:5", "Any tier", "S tier", "D tier", "Other…", "Which tier are you looking for opponents for?"} {
		if !strings.Contains(out, want) {
			t.Fatal(want, out)
		}
	}
	if es, _ := s.LFBEntries(ctx, now); len(es) != 0 {
		t.Fatal("listed before picking a tier", es)
	}
	// Other…: the form, as the first answer.
	b.onInteraction(b.s, lfbTierPick(testMain, member("111"), "5", "other"))
	calls := rd.take()
	if len(calls) != 1 || !strings.Contains(calls[0].Body, `"type":9`) || !strings.Contains(calls[0].Body, "lfbtier:5") {
		t.Fatal(sentText(calls))
	}
	// Empty text is refused.
	b.onInteraction(b.s, errForm(testMain, member("111"), "lfbtier:5", map[string]string{"tier": " **  ** "}))
	if out := sentText(rd.take()); !strings.Contains(out, "Type what you're looking for") {
		t.Fatal(out)
	}
	if es, _ := s.LFBEntries(ctx, now); len(es) != 0 {
		t.Fatal(es)
	}
	// Typed text: sanitised, stored, on the board and in the ping (which mentions only the role).
	b.onInteraction(b.s, errForm(testMain, member("111"), "lfbtier:5", map[string]string{"tier": "**Mono** <@222> fire\n"}))
	calls = rd.take()
	noDMs(t, calls)
	if es, _ := s.LFBEntries(ctx, now); len(es) != 1 || es[0].Tier != "Mono 222 fire" {
		t.Fatal(es)
	}
	if e := callsTo(calls, "PATCH", "/channels/lfbch/messages/1"); len(e) != 1 || !strings.Contains(e[0].Body, "· wants: Mono 222 fire · since") {
		t.Fatal(sentText(calls))
	}
	pings := callsTo(calls, "POST", "/channels/lfbch/messages")
	if len(pings) != 1 || !strings.Contains(pings[0].Body, "wants to battle (Mono 222 fire)!") || strings.Contains(pings[0].Body, `<@2`) {
		t.Fatal(sentText(calls))
	}
	if parse, users, roles, ok := allowed(t, pings[0].Body); !ok || len(parse)+len(users) != 0 || len(roles) != 1 || roles[0] != "pingrole" {
		t.Fatal(pings[0].Body)
	}
	if !strings.Contains(sentText(calls), "wants: Mono 222 fire) for 30 minutes") {
		t.Fatal(sentText(calls))
	}
	// Listed: the same flow changes the tier, no new ping.
	now = now.Add(20 * time.Minute) // past the ping limit: a change still doesn't ping
	b.onInteraction(b.s, button(testMain, member("111"), "lfb:on"))
	if out := sentText(rd.take()); !strings.Contains(out, "You're on the board (wants: Mono 222 fire). Pick a tier to change it") {
		t.Fatal(out)
	}
	b.onInteraction(b.s, lfbTierPick(testMain, member("111"), "5", "t:A"))
	calls = rd.take()
	if len(callsTo(calls, "POST", "/channels/lfbch/messages")) != 0 {
		t.Fatal("a tier change pinged", sentText(calls))
	}
	if e := callsTo(calls, "PATCH", "/channels/lfbch/messages/1"); len(e) != 1 || !strings.Contains(e[0].Body, "· wants: A tier · since") {
		t.Fatal(sentText(calls))
	}
	// Any tier: no "wants" on the board.
	b.onInteraction(b.s, lfbTierPick(testMain, member("111"), "5", "any"))
	calls = rd.take()
	if e := callsTo(calls, "PATCH", "/channels/lfbch/messages/1"); len(e) != 1 || strings.Contains(e[0].Body, "wants:") || !strings.Contains(e[0].Body, "1 player looking") {
		t.Fatal(sentText(calls))
	}
	// A label taken out of the config is refused.
	cfg := *b.cfg()
	cfg.TierLabels = []string{"Top", "Mid"}
	b.cfgp.Store(&cfg)
	b.onInteraction(b.s, lfbTierPick(testMain, member("111"), "5", "t:A"))
	if out := sentText(rd.take()); !strings.Contains(out, "That tier isn't offered any more") {
		t.Fatal(out)
	}
	b.onInteraction(b.s, button(testMain, member("111"), "lfb:on"))
	if out := sentText(rd.take()); !strings.Contains(out, "Top tier") || strings.Contains(out, "S tier") {
		t.Fatal(out)
	}
	// Stop looking still works.
	b.onInteraction(b.s, button(testMain, member("111"), "lfb:off"))
	if es, _ := s.LFBEntries(ctx, now); len(es) != 0 {
		t.Fatal(es)
	}
	if out := sentText(rd.take()); !strings.Contains(out, "You're off the board") {
		t.Fatal(out)
	}
}
