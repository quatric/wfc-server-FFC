package main

import (
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/bwmarrin/discordgo"
)

// Batch 23 (owner: the official short and long names of every vivosaur, the community tier list as the start, and
// the mods' tier-list image on /tierlist): the pure parts.

func TestBatch23Roster(t *testing.T) {
	if len(roster.List) != 204 {
		t.Fatal(len(roster.List))
	}
	short, long, rows := map[string]bool{}, map[string]bool{}, map[int]bool{}
	labels := map[string]bool{}
	for _, l := range DefaultTierLabels {
		labels[l] = true
	}
	supers := 0
	for _, v := range roster.List {
		if short[strings.ToLower(v.Short)] || long[strings.ToLower(v.Long)] || rows[v.Row] {
			t.Fatal("duplicate", v)
		}
		short[strings.ToLower(v.Short)], long[strings.ToLower(v.Long)], rows[v.Row] = true, true, true
		if utf8.RuneCountInString(v.Long) > vivoNameMax || SanitizeVivoName(v.Short) != v.Short || v.ID <= 0 {
			t.Fatal(v)
		}
		if !labels[v.Tier] { // seeded tiers must be configured labels
			t.Fatalf("%s: tier %q not in DefaultTierLabels", v.Short, v.Tier)
		}
		if v.SuperEvolution() {
			supers++
			base, ok := roster.Lookup(strings.TrimPrefix(v.Form, "super evolution of "))
			if !ok || base.ID != v.ID || base.SuperEvolution() {
				t.Fatalf("%s: %s", v.Short, v.Form)
			}
		}
	}
	if supers != 30 {
		t.Fatal(supers)
	}
	// A bad file is refused (the bot would not start).
	head := "id\tshort name\tlong name\ttier\tform\trow\n"
	for _, bad := range []string{
		"",
		head + "1\tT-Rex\tTyrannosaurus\tA\tbase\n",                                         // 5 fields
		head + "1\tT-Rex\tTyrannosaurus\tA\tbase\t1\n2\tt-rex\tOther\tA\tbase\t2\n",         // short twice
		head + "1\tT-Rex\tTyrannosaurus\tA\tbase\t1\n2\tTyrannosaurus\tOther\tA\tbase\t2\n", // short = another's long
		head + "1\tT-Rex\tTyrannosaurus\tA\tbase\t1\n1\tLord\tT Lord\tA\tbase\t1\n",         // row twice
		head + "1\t<@1>\tTyrannosaurus\tA\tbase\t1\n",                                       // not a plain name
		head + "1\tT-Rex\tTyrannosaurus\tA\tmutant\t1\n",                                    // form
	} {
		if _, err := ParseRoster(bad); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	if r, err := ParseRoster(head + "1\tSquilk\tSquilk\tE\tbase\t1\r\n"); err != nil || len(r.List) != 1 {
		t.Fatal(err) // short = long of the same vivosaur is fine; CRLF is fine
	}
}

func TestBatch23Lookup(t *testing.T) {
	for in, want := range map[string]string{"T-Rex": "T-Rex", "tyrannosaurus": "T-Rex", "  TYRANNOSAURUS   lord ": "T-Rex Lord",
		"Aerosteon": "Aeros", "krypto": "Krypto", "Kryptops": "Krypto", "Squilk": "Squilk"} {
		if got, ok := roster.Canonical(in); !ok || got != want {
			t.Errorf("%q -> %q %v, want %q", in, got, ok, want)
		}
	}
	if got, ok := roster.Canonical("Tyranosaurus"); ok || got != "Tyranosaurus" {
		t.Fatal(got, ok)
	}
	if v, _ := roster.Lookup("T-Rex Lord"); v.ID != 1 || v.Long != "Tyrannosaurus Lord" || v.Form != "super evolution of T-Rex" || v.Tier != "A" {
		t.Fatal(v)
	}
	if v, _ := roster.Lookup("Krypto"); v.Tier != "D*" {
		t.Fatal(v)
	}
	// The answer line: short, long, number, tier; a super evolution's form; a name not in the roster.
	if s := VivoHead("tyrannosaurus", roster); s != `**T\-Rex** (Tyrannosaurus) · #1` {
		t.Fatal(s)
	}
	if s := VivoHead("Squilk", roster); s != "**Squilk** · #168" {
		t.Fatal(s)
	}
	if s := VivoHead("Mega Ptera", roster); s != "**Mega Ptera**" {
		t.Fatal(s)
	}
	e := VivoTierEmbed(VivoTier{Name: "T-Rex Lord", Tier: "A"}, roster)
	if !strings.HasPrefix(e.Description, "**T\\-Rex Lord** (Tyrannosaurus Lord) · #1 · **A** tier\nSuper evolution of T\\-Rex\n-# Updated") ||
		e.Footer.Text != tierCredit {
		t.Fatalf("%q", e.Description)
	}
	e = VivoTierEmbed(VivoTier{Name: "Krypto", Tier: "D*", Note: "Infection not counted"}, roster)
	if !strings.HasPrefix(e.Description, "**Krypto** (Kryptops) · #105 · **D\\*** tier\n**Note:** Infection not counted\n") {
		t.Fatalf("%q", e.Description)
	}
	// Autocomplete matches the long name too (the value stays the short name).
	cs := VivoMatches([]string{"T-Rex", "Spino", "T-Rex Lord"}, map[string]string{"T-Rex": "T-Rex (Tyrannosaurus) · #1 · A tier"},
		map[string]string{"T-Rex": "Tyrannosaurus", "Spino": "Spinosaurus", "T-Rex Lord": "Tyrannosaurus Lord"}, "tyranno")
	var got []string
	for _, c := range cs {
		got = append(got, c.Name+"="+fmt.Sprint(c.Value))
	}
	if fmt.Sprint(got) != "[T-Rex (Tyrannosaurus) · #1 · A tier=T-Rex T-Rex Lord=T-Rex Lord]" {
		t.Fatal(got)
	}
	if cs := VivoMatches([]string{"T-Rex", "Spino"}, nil, map[string]string{"Spino": "Spinosaurus"}, "saurus"); len(cs) != 1 || cs[0].Value != "Spino" {
		t.Fatal(cs)
	}
}

// Labels with "+" and "*" are valid and shown escaped (D* never italicises); a tier no label has goes under Other.
func TestBatch23Labels(t *testing.T) {
	if errs := ValidTierLabels(DefaultTierLabels); len(errs) != 0 || len(DefaultTierLabels) != maxTierLabels {
		t.Fatal(errs)
	}
	if errs := ValidTierLabels([]string{"S+", "D*", "S++", "*"}); len(errs) != 0 {
		t.Fatal(errs)
	}
	rows := []VivoTier{{Name: "E-Raptor", Tier: "D*"}, {Name: "Krypto", Tier: "D*"}, {Name: "O-Raptor Fiend", Tier: "S+"}, {Name: "Zino", Tier: "Nigo"}}
	pages := TierListPages(rows, DefaultTierLabels)
	if len(pages) != 1 || pages[0] != "**Nigo** · Zino\n**S+** · O\\-Raptor Fiend\n**D\\*** · E\\-Raptor, Krypto" {
		t.Fatalf("%q", pages)
	}
	// An older five-label config: the seeded tiers it lacks are still listed, under Other, with their tier.
	pages = TierListPages(rows, []string{"S", "A", "B", "C", "D"})
	if len(pages) != 1 || pages[0] != "**Other** · E\\-Raptor (D\\*), Krypto (D\\*), Zino (Nigo), O\\-Raptor Fiend (S+)" {
		t.Fatalf("%q", pages)
	}
	// The whole seeded roster: every vivosaur once, every page within the limit, nothing under Other.
	var all []VivoTier
	for _, v := range roster.List {
		all = append(all, VivoTier{Name: v.Short, Tier: v.Tier})
	}
	pages = TierListPages(all, DefaultTierLabels)
	text := strings.Join(pages, "\n")
	if strings.Contains(text, "**Other**") || len(pages) < 2 {
		t.Fatal(len(pages), text)
	}
	for _, p := range pages {
		if utf8.RuneCountInString(p) > tierPageRunes {
			t.Fatal(utf8.RuneCountInString(p))
		}
	}
	for _, v := range roster.List {
		if !strings.Contains(text, escapeName(v.Short)) {
			t.Fatal(v.Short)
		}
	}
}

// The credit and the image caption stay short (the batch 20 guards: an answer of at most 5 lines and 300 characters).
func TestBatch23Credit(t *testing.T) {
	for _, s := range []string{tierCredit, tierImageCaption + "\n" + tierCredit, tierOneHint + "\n" + tierCredit} {
		if n := strings.Count(s, "\n") + 1; n > 5 || utf8.RuneCountInString(s) > 300 {
			t.Fatalf("%d lines, %d characters: %s", n, utf8.RuneCountInString(s), s)
		}
	}
	for _, who := range []string{"HydraHQ", "Sydekic", "Charlie", "SurrealDestroyer", "boots", "EchoSpace", "Ponyboy", "kept by the mods"} {
		if !strings.Contains(tierCredit, who) {
			t.Fatal(who)
		}
	}
	e, _ := TierListEmbed([]string{"**S** · Aeros"}, 1, "1")
	if !strings.HasSuffix(e.Footer.Text, tierCredit) {
		t.Fatal(e.Footer.Text)
	}
	img := TierImageEmbed("image/webp")
	if img.Image.URL != "attachment://tierlist.webp" || img.Description != "Community tier list · `/tierlist vivosaur:<name>` for one vivosaur" ||
		img.Footer.Text != tierCredit || img.Title != tierListTitle {
		t.Fatal(img)
	}
}

func TestBatch23ImageChecks(t *testing.T) {
	ok := "https://cdn.discordapp.com/ephemeral-attachments/1/2/tier.png?ex=1"
	for _, c := range []struct {
		a    discordgo.MessageAttachment
		want string
	}{
		{discordgo.MessageAttachment{URL: ok, ContentType: "image/png", Size: 1000}, ""},
		{discordgo.MessageAttachment{URL: "https://media.discordapp.net/a.webp", ContentType: "image/webp", Size: tierImageMax}, ""},
		{discordgo.MessageAttachment{URL: ok, Size: 10}, ""}, // no declared type: the bytes decide
		{discordgo.MessageAttachment{URL: ok, ContentType: "image/png", Size: tierImageMax + 1}, "The limit is 8 MB"},
		{discordgo.MessageAttachment{URL: ok, ContentType: "image/svg+xml", Size: 10}, "isn't a PNG, JPEG, WEBP or GIF"},
		{discordgo.MessageAttachment{URL: ok, ContentType: "application/pdf", Size: 10}, "isn't a PNG, JPEG, WEBP or GIF"},
		{discordgo.MessageAttachment{URL: "http://cdn.discordapp.com/a.png", ContentType: "image/png", Size: 10}, "Couldn't read"},
		{discordgo.MessageAttachment{URL: "https://evil.example/a.png", ContentType: "image/png", Size: 10}, "Couldn't read"},
		{discordgo.MessageAttachment{URL: "https://cdn.discordapp.com:8443/a.png", ContentType: "image/png", Size: 10}, "Couldn't read"},
	} {
		if got := CheckTierImageAttachment(&c.a); (c.want == "") != (got == "") || !strings.Contains(got, c.want) {
			t.Errorf("%+v: %q", c.a, got)
		}
	}
	if sizeText(1536*1024) != "1.5 MB" || sizeText(2000) != "2 KB" {
		t.Fatal(sizeText(1536*1024), sizeText(2000))
	}
}

func TestBatch23Help(t *testing.T) {
	if s := HelpTopic(nil, HelpTierList); !strings.Contains(s, "short or long name") || !strings.Contains(s, "picture") {
		t.Fatal(s)
	}
	if s := HelpTopic(nil, HelpMods); !strings.Contains(s, "`/mod tier-image image:<file>`") || !strings.Contains(s, "`remove:True`") ||
		!strings.Contains(s, "`/mod tier-set|tier-remove`") {
		t.Fatal(s)
	}
}
