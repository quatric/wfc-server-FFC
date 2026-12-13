package main

import (
	"fmt"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/bwmarrin/discordgo"
)

// Batch 22 (owner: a tier choice on the looking-for-battle board and a vivosaur tier list): the pure parts.

func TestBatch22TierLabels(t *testing.T) {
	c := &Config{}
	if fmt.Sprint(c.Tiers()) != "[Nigo S+ S A B C D D* E F]" { // batch 23
		t.Fatal(c.Tiers())
	}
	if l, ok := c.TierLabel(" a "); !ok || l != "A" {
		t.Fatal(l, ok)
	}
	if _, ok := c.TierLabel("Z"); ok {
		t.Fatal("Z is no label")
	}
	if errs := ValidTierLabels(DefaultTierLabels); len(errs) != 0 {
		t.Fatal(errs)
	}
	if errs := ValidTierLabels([]string{"S+", "Top", "Meta picks", "1234567890123456"}); len(errs) != 0 {
		t.Fatal(errs)
	}
	for _, bad := range [][]string{
		{"A", "B", "C", "D", "E", "F", "G", "H", "I", "J", "K"}, // 11
		{"12345678901234567"}, // 17 characters
		{"@everyone"}, {"<@1>"}, {""}, {" S"}, {"A", "a"},
	} {
		if errs := ValidTierLabels(bad); len(errs) == 0 {
			t.Errorf("%q accepted", bad)
		}
	}
	c = &Config{Batch22: Batch22{TierLabels: []string{"S", "S"}, VivosaurNames: []string{"Aeros", "<@1>"}}}
	if errs := c.validateBatch22(); len(errs) != 2 {
		t.Fatal(errs)
	}
	c.TierLabels, c.VivosaurNames = []string{"S+", "S"}, []string{"Aeros", "Spinax", "T-Rex"}
	if errs := c.validateBatch22(); len(errs) != 0 {
		t.Fatal(errs)
	}
	if l, ok := c.TierLabel("s+"); !ok || l != "S+" || fmt.Sprint(c.Tiers()) != "[S+ S]" {
		t.Fatal(l, ok)
	}
	// The example config loads with the new key.
	ex, err := LoadConfig("ffcbot.example.json")
	if err != nil || fmt.Sprint(ex.Tiers()) != "[Nigo S+ S A B C D D* E F]" {
		t.Fatal(err)
	}
}

func TestBatch22Sanitise(t *testing.T) {
	for in, want := range map[string]string{
		"  Mega   Ptera \n":                    "Mega Ptera",
		"<@123> Aeros":                         "123 Aeros",
		"@everyone":                            "everyone",
		"Spi​nax":                              "Spinax",
		"`T-Rex`":                              "T-Rex",
		"ABCDEFGHIJKLMNOPQRSTUVWXYZ abcdefghi": "ABCDEFGHIJKLMNOPQRSTUVWXYZ abcde",
		"   ":                                  "",
	} {
		if got := SanitizeVivoName(in); got != want || utf8.RuneCountInString(got) > vivoNameMax {
			t.Errorf("%q -> %q, want %q", in, got, want)
		}
	}
	if n := SanitizeVivoNote(strings.Repeat("ab ", 60)); utf8.RuneCountInString(n) > vivoNoteMax || strings.HasSuffix(n, " ") {
		t.Fatal(n)
	}
	for in, want := range map[string]string{
		"**Mono** <@222> fire\n": "Mono 222 fire",
		"@here S+ teams":         "here S+ teams",
		"__[x](http://y)__":      "xhttp://y",
		"  \t ":                  "",
		strings.Repeat("a", 50):  strings.Repeat("a", 40),
		"> # Big":                "Big",
	} {
		if got := SanitizeLFBTier(in); got != want {
			t.Errorf("%q -> %q, want %q", in, got, want)
		}
	}
}

func TestBatch22TierListPages(t *testing.T) {
	labels := []string{"S", "A", "B"}
	if p := TierListPages(nil, labels); p != nil {
		t.Fatal(p)
	}
	rows := []VivoTier{{Name: "Aeros", Tier: "A"}, {Name: "Igno", Tier: "Z"}, {Name: "Spinax", Tier: "S"}, {Name: "T-Rex", Tier: "s"}}
	gs := TierGroups(rows, labels)
	if fmt.Sprint(gs) != "[{S [Spinax T-Rex] false []} {A [Aeros] false []} {Other [Igno] true [Z]}]" {
		t.Fatal(gs) // labels' order, an empty tier left out, a removed label last (batch 23: under "Other")
	}
	pages := TierListPages(rows, labels)
	if len(pages) != 1 || pages[0] != "**S** · Spinax, T\\-Rex\n**A** · Aeros\n**Other** · Igno (Z)" {
		t.Fatalf("%q", pages)
	}
	e, comps := TierListEmbed(pages, 1, "9")
	if comps != nil || e.Title != "Vivosaur tier list" || strings.Contains(e.Footer.Text, "Page") {
		t.Fatal(e, comps)
	}
	// A long list: pages of at most tierPageRunes, every name once, ◀ ▶ with the right ends disabled.
	rows = nil
	for k := 0; k < 300; k++ {
		rows = append(rows, VivoTier{Name: fmt.Sprintf("Vivosaur%03d", k), Tier: labels[k%3]})
	}
	pages = TierListPages(rows, labels)
	if len(pages) < 3 {
		t.Fatal(len(pages))
	}
	all := strings.Join(pages, "\n")
	for _, r := range rows {
		if strings.Count(all, r.Name) != 1 {
			t.Fatal(r.Name)
		}
	}
	for _, p := range pages {
		if utf8.RuneCountInString(p) > tierPageRunes {
			t.Fatal(utf8.RuneCountInString(p))
		}
	}
	if !strings.Contains(all, "**S** (more) · ") {
		t.Fatal("a tier longer than a page goes on")
	}
	e, comps = TierListEmbed(pages, 1, "9")
	row := comps[0].(discordgo.ActionsRow).Components
	prev, next := row[0].(discordgo.Button), row[1].(discordgo.Button)
	if !prev.Disabled || next.Disabled || next.CustomID != "tl:1:9:next" || !strings.HasPrefix(e.Footer.Text, fmt.Sprintf("Page 1/%d · ", len(pages))) {
		t.Fatal(prev, next, e.Footer.Text)
	}
	_, comps = TierListEmbed(pages, 99, "9") // clamped to the last page
	row = comps[0].(discordgo.ActionsRow).Components
	if row[0].(discordgo.Button).Disabled || !row[1].(discordgo.Button).Disabled || row[1].(discordgo.Button).CustomID != fmt.Sprintf("tl:%d:9:next", len(pages)) {
		t.Fatal(row)
	}
	// One entry.
	v := VivoTierEmbed(VivoTier{Name: "Aeros", Tier: "A", Note: "Fast opener", UpdatedAt: time.Unix(1765569600, 0)}, roster)
	if v.Title != tierListTitle || v.Description != "**Aeros** (Aerosteon) · #101 · **A** tier\n**Note:** Fast opener\n-# Updated <t:1765569600:R>" { // batch 23
		t.Fatalf("%q", v.Description)
	}
}

func TestBatch22VivoMatches(t *testing.T) {
	names := []string{"Spinax", "Aeros", "Raeros", "Aerosaur"}
	cs := VivoMatches(names, map[string]string{"Aeros": "Aeros · S tier"}, nil, " AE")
	var got []string
	for _, c := range cs {
		got = append(got, c.Name+"="+fmt.Sprint(c.Value))
	}
	if fmt.Sprint(got) != "[Aeros · S tier=Aeros Aerosaur=Aerosaur Raeros=Raeros]" {
		t.Fatal(got)
	}
	var many []string
	for k := 0; k < 40; k++ {
		many = append(many, fmt.Sprintf("V%d", k))
	}
	if len(VivoMatches(many, nil, nil, "")) != 25 {
		t.Fatal("at most 25")
	}
}

func TestBatch22LFBTierText(t *testing.T) {
	since := time.Unix(1765569600, 0)
	e := LFBEntry{DiscordID: "1", Name: "Nate", FriendCode: "999100000123", Since: since, Tier: "A tier"}
	if got := LFBLine(e, "Nate"); got != "• **Nate** · `999100 000123` · wants: A tier · since <t:1765569600:R>\n" {
		t.Fatalf("%q", got)
	}
	e.Tier = ""
	if got := LFBLine(e, "Nate"); got != "• **Nate** · `999100 000123` · since <t:1765569600:R>\n" {
		t.Fatalf("%q", got)
	}
	if got := LFBPingText("Nate", "77", "A tier"); got != "🎮 **Nate** wants to battle (A tier)! <@&77> · friend code on the board" {
		t.Fatalf("%q", got)
	}
	if got := LFBPingText("Nate", "77", ""); got != "🎮 **Nate** wants to battle! <@&77> · friend code on the board" {
		t.Fatalf("%q", got)
	}
	// No user mention gets into the ping line, whatever the name or the typed tier.
	for _, s := range []string{LFBPingText("<@123>", "77", SanitizeLFBTier("<@456> @everyone")), LFBPingText("@here", "77", "<@789>")} {
		if strings.Contains(s, "<@1") || strings.Contains(s, "<@4") || strings.Contains(s, "<@7") || strings.Contains(s, "@everyone") ||
			strings.Contains(s, "@here") && !strings.Contains(s, `\@here`) {
			t.Fatalf("%q", s)
		}
	}
	// A full board of long tiers stays under Discord's limit with its footer.
	var es []LFBEntry
	for k := 0; k < 40; k++ {
		es = append(es, LFBEntry{DiscordID: fmt.Sprint(k), Name: "Someone with a long name", FriendCode: "123456789012", Since: since,
			Tier: strings.Repeat("x", lfbTierMax)})
	}
	out := LFBBoardText(es, nil, 3)
	if utf8.RuneCountInString(out) > 1990 || !strings.Contains(out, "more\n") || !strings.HasSuffix(out, HelpRef(HelpFinding)) ||
		!strings.Contains(out, "wants: "+strings.Repeat("x", lfbTierMax)) {
		t.Fatal(utf8.RuneCountInString(out), out)
	}
	// The select: Any tier, one per label, Other….
	sel := LFBTierSelect([]string{"S", "A"}, 5, "A tier")[0].(discordgo.ActionsRow).Components[0].(discordgo.SelectMenu)
	var opts []string
	for _, o := range sel.Options {
		opts = append(opts, fmt.Sprintf("%s=%s:%v", o.Label, o.Value, o.Default))
	}
	if sel.CustomID != "lfb:tier:5" || fmt.Sprint(opts) != "[Any tier=any:false S tier=t:S:false A tier=t:A:true Other…=other:false]" {
		t.Fatal(sel.CustomID, opts)
	}
	sel = LFBTierSelect([]string{"S"}, 5, "Mono fire")[0].(discordgo.ActionsRow).Components[0].(discordgo.SelectMenu)
	if !sel.Options[2].Default || sel.Options[0].Default {
		t.Fatal(sel.Options)
	}
	m := LFBTierModal("5")
	in := m.Components[0].(discordgo.ActionsRow).Components[0].(discordgo.TextInput)
	if m.CustomID != "lfbtier:5" || in.MaxLength != 40 || !in.Required || in.Style != discordgo.TextInputShort {
		t.Fatal(m)
	}
}

// The help text: the tier choice in "Finding a battle", the tier list in its own topic, the mods topic.
func TestBatch22Help(t *testing.T) {
	if s := HelpTopic(nil, HelpFinding); !strings.Contains(s, "**Other…**") || !strings.Contains(s, "pick a tier") {
		t.Fatal(s)
	}
	if s := HelpTopic(nil, HelpTierList); !strings.Contains(s, "`/tierlist`") || !strings.Contains(s, "`/tierlist vivosaur:<name>`") {
		t.Fatal(s)
	}
	if s := HelpTopic(nil, HelpMods); !strings.Contains(s, "`/mod tier-set|tier-remove`") {
		t.Fatal(s)
	}
	if helpLabel(HelpTierList) == "" || len(helpTopics) > 25 {
		t.Fatal("topic list")
	}
}
