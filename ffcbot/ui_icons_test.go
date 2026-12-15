package main

import (
	"context"
	"go/ast"
	"go/parser"
	"go/token"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/bwmarrin/discordgo"
)

// setUIIcons: only these icons uploaded, for one test.
func setUIIcons(t *testing.T, m map[string]string) {
	t.Helper()
	uiIconSet.Store(&m)
	t.Cleanup(func() { uiIconSet.Store(nil) })
}

// Each key works on its own; a missing icon leaves the text as it reads without it (no stray space). ui_check is
// the plain check mark ✓ (U+2713), always there, never an upload and never a button emoji.
func TestUIIconsPerKey(t *testing.T) {
	if uiIcon("ui_vs") != "" || iconText("ui_vs", "Agree") != "Agree" || iconPrefix("ui_warn") != "" || uiButtonEmoji("ui_vs") != nil {
		t.Fatal("icons without uploads")
	}
	if uiIcon("ui_check") != "✓" || iconText("ui_check", "**Agree**") != "✓ **Agree**" || iconPrefix("ui_check") != "✓ " ||
		uiButtonEmoji("ui_check") != nil || uiButtonLabel("ui_check", "Agree") != "✓ Agree" || uiButtonLabel("ui_vs", "Battle") != "Battle" {
		t.Fatal("check mark")
	}
	setUIIcons(t, map[string]string{"ui_vs": "<:ffc_ui_vs:11>", "ui_check": "<:ffc_ui_check:99>"})
	if iconText("ui_vs", "Agree") != "<:ffc_ui_vs:11> Agree" || iconText("ui_warn", "Note") != "Note" || iconPrefix("ui_vs") != "<:ffc_ui_vs:11> " ||
		iconText("", "x") != "x" || uiIcon("nope") != "" || uiIcon("ui_check") != "✓" {
		t.Fatal("per key")
	}
	if e := uiButtonEmoji("ui_vs"); e == nil || e.Name != "ffc_ui_vs" || e.ID != "11" || uiButtonEmoji("ui_cross") != nil || uiButtonEmoji("ui_check") != nil {
		t.Fatal(e)
	}
	if l := uiButtonLabel("ui_check", strings.Repeat("x", 100)); len([]rune(l)) != 80 || !strings.HasPrefix(l, "✓ x") {
		t.Fatal(l)
	}
}

// The battle post, its buttons, the status embed and a tournament pairing read well with and without the icons.
func TestUIIconsInText(t *testing.T) {
	m := &Match{ID: 7, A: "111", B: "222", StartedAt: t0, DurationS: 725, Report: Report{State: StatePending, EndedAt: t0}}
	m.Report.Answer(ClaimA, sc(3, 2, 1), t0)
	check := func(s string) {
		t.Helper()
		for _, l := range strings.Split(s, "\n") {
			if strings.HasPrefix(l, " ") || strings.Contains(l, "  ") {
				t.Fatalf("stray space: %q", s)
			}
		}
	}
	plain := BattleText(m)
	check(plain)
	if !strings.Contains(plain, "select ✓ **Agree**, or") || strings.Contains(plain, "<:") {
		t.Fatal(plain)
	}
	if b := BattleButtons(m, "Nate", "Tyra")[0].(discordgo.ActionsRow).Components[0].(discordgo.Button); b.Emoji != nil || b.Label != "✓ Agree: Nate 3–2 Tyra (1 draw)" {
		t.Fatal(b)
	}
	if e := StatusEmbed(ServerStatus{DB: true, Partial: true}, nil); e.Description != "✓ Game server: online" {
		t.Fatal(e.Description)
	}
	setUIIcons(t, map[string]string{"ui_vs": "<:ffc_ui_vs:12>", "ui_warn": "<:ffc_ui_warn:13>"})
	s := BattleText(m)
	check(s)
	if !strings.HasPrefix(s, "<:ffc_ui_vs:12> **<@111> vs <@222>**") || !strings.Contains(s, "select ✓ **Agree**, or") {
		t.Fatal(s)
	}
	if b := BattleButtons(m, "Nate", "Tyra")[0].(discordgo.ActionsRow).Components[0].(discordgo.Button); b.Emoji != nil || b.Label != "✓ Agree: Nate 3–2 Tyra (1 draw)" {
		t.Fatal(b)
	}
	m.Report = Report{State: StateFinal, Outcome: sc(3, 2, 1)}
	m.Rated = true
	if s := FinalLine(m, Score{A: 3, B: 2, D: 1}); !strings.HasPrefix(s, "<@111> won 3–2 vs <@222> (1 draw)") { // no inline banner
		t.Fatal(s)
	}
	if s := FinalLine(m, Score{A: 2, B: 2}); !strings.HasPrefix(s, "<@111> drew 2–2 vs <@222>") {
		t.Fatal(s)
	}
	if e := StatusEmbed(ServerStatus{DB: true, Partial: true}, nil); e.Description != "✓ Game server: online" {
		t.Fatal(e.Description)
	}
	if l := BadgesLine(map[string]bool{BadgeChampion: true, BadgeFirstMatch: true}); l != "Badges: First match · Tournament champion" {
		t.Fatal(l) // ui_trophy has no art
	}
}

// The upload: only keys with art, per key (one failing creation leaves only that key out), existing ones reused.
func TestPrepareUIIcons(t *testing.T) {
	art, err := vivoArt.ReadFile("data/vivo/icons/element_fire.png")
	if err != nil {
		t.Fatal(err)
	}
	old := uiIconArt
	t.Cleanup(func() { uiIconArt = old; uiIconSet.Store(nil); uiBannerSet.Store(nil) })
	uiIconArt = func(k string) []byte {
		if k == "ui_check" || k == "ui_vs" || k == "ui_warn" || k == "ui_cross" || k == "card_win" { // ui_check: a text glyph, never uploaded
			return art
		}
		return nil
	}
	b, _, _ := b17Bot(t)
	fe := &emojiDiscord{list: `{"items":[{"id":"601","name":"ffc_ui_warn"}]}`, failOn: "ffc_ui_cross"}
	b.s.Client = &http.Client{Transport: fe}
	b.s.MaxRestRetries = 0
	cfg := *b.cfg()
	cfg.AppID = "777"
	b.cfgp.Store(&cfg)
	b.prepareUIIcons(context.Background())
	if strings.Join(fe.created, ",") != "ffc_ui_vs,ffc_card_win" || uiIcon("ui_vs") != "<:ffc_ui_vs:91>" || uiIcon("ui_warn") != "<:ffc_ui_warn:601>" ||
		uiIcon("ui_cross") != "" || uiIcon("ui_timer") != "" || uiIcon("ui_check") != "✓" || uiIcon("card_win") != "" ||
		uiBannerURL("card_win") != "https://cdn.discordapp.com/emojis/92.png" || uiBannerURL("card_draw") != "" {
		t.Fatal(fe.created, *uiIconSet.Load())
	}
	// No art at all (the shipped state): no Discord call.
	uiIconArt = func(string) []byte { return nil }
	uiIconSet.Store(nil)
	fe2 := &emojiDiscord{list: `{"items":[]}`}
	b.s.Client = &http.Client{Transport: fe2}
	b.prepareUIIcons(context.Background())
	if uiIconSet.Load() != nil || len(fe2.created) != 0 {
		t.Fatal("uploaded without art")
	}
}

// data/ui holds only the README (which lists every key) and <key>.png files of known keys; every key the code uses
// is a known one.
func TestUIIconKeys(t *testing.T) {
	known := map[string]bool{}
	for _, k := range append(append([]string{}, uiIconKeys...), uiBannerKeys...) {
		known[k] = true
	}
	readme, err := os.ReadFile("data/ui/README.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range append(append([]string{}, uiIconKeys...), uiBannerKeys...) {
		if !strings.Contains(string(readme), "| "+k+" |") {
			t.Errorf("README misses %s", k)
		}
	}
	ents, _ := os.ReadDir("data/ui")
	for _, e := range ents {
		n := e.Name()
		k := strings.TrimSuffix(n, ".png")
		if n != "README.md" && !(strings.HasSuffix(n, ".png") && known[k]) {
			t.Errorf("data/ui/%s: not a known icon key", n)
		}
		if _, text := uiTextIcons[k]; text && n != "README.md" {
			t.Errorf("data/ui/%s: %s is a text glyph, never uploaded", n, k)
		}
		if raw, _ := os.ReadFile("data/ui/" + n); len(raw) > 256<<10 {
			t.Errorf("data/ui/%s: over Discord's 256 KB emoji limit", n)
		}
	}
	for _, bd := range Badges {
		if bd.Icon != "" && !known[bd.Icon] {
			t.Errorf("badge %s: unknown icon %s", bd.ID, bd.Icon)
		}
	}
	files, _ := filepath.Glob("*.go")
	fset := token.NewFileSet()
	uses := 0
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		af, err := parser.ParseFile(fset, f, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(af, func(n ast.Node) bool {
			c, ok := n.(*ast.CallExpr)
			if !ok || len(c.Args) == 0 {
				return true
			}
			id, ok := c.Fun.(*ast.Ident)
			if !ok || (id.Name != "uiIcon" && id.Name != "iconText" && id.Name != "iconPrefix" && id.Name != "uiButtonEmoji") {
				return true
			}
			if lit, ok := c.Args[0].(*ast.BasicLit); ok && lit.Kind == token.STRING {
				k, _ := strconv.Unquote(lit.Value)
				uses++
				if !known[k] {
					t.Errorf("%s: unknown icon key %q", fset.Position(lit.Pos()), k)
				}
			}
			return true
		})
	}
	if uses < 30 {
		t.Fatalf("only %d icon uses found", uses)
	}
}
