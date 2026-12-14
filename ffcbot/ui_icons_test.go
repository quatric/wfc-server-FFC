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

// Each key works on its own; a missing icon leaves the text as it reads without it (no stray space).
func TestUIIconsPerKey(t *testing.T) {
	if uiIcon("ui_check") != "" || iconText("ui_check", "Agree") != "Agree" || iconPrefix("ui_warn") != "" || uiButtonEmoji("ui_check") != nil {
		t.Fatal("icons without uploads")
	}
	setUIIcons(t, map[string]string{"ui_check": "<:ffc_ui_check:11>"})
	if iconText("ui_check", "Agree") != "<:ffc_ui_check:11> Agree" || iconText("ui_warn", "Note") != "Note" || iconPrefix("ui_check") != "<:ffc_ui_check:11> " ||
		iconText("", "x") != "x" || uiIcon("nope") != "" {
		t.Fatal("per key")
	}
	if e := uiButtonEmoji("ui_check"); e == nil || e.Name != "ffc_ui_check" || e.ID != "11" || uiButtonEmoji("ui_cross") != nil {
		t.Fatal(e)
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
	if !strings.Contains(plain, "select **Agree**, or") || strings.Contains(plain, "<:") {
		t.Fatal(plain)
	}
	if b := BattleButtons(m, "Nate", "Tyra")[0].(discordgo.ActionsRow).Components[0].(discordgo.Button); b.Emoji != nil || b.Label != "Agree: Nate 3–2 Tyra (1 draw)" {
		t.Fatal(b)
	}
	if e := StatusEmbed(ServerStatus{DB: true, Partial: true}, nil); e.Fields[3].Value != "OK" {
		t.Fatal(e.Fields)
	}
	setUIIcons(t, map[string]string{"ui_check": "<:ffc_ui_check:11>", "ui_vs": "<:ffc_ui_vs:12>", "ui_win": "<:ffc_ui_win:13>"})
	s := BattleText(m)
	check(s)
	if !strings.HasPrefix(s, "<:ffc_ui_vs:12> **<@111> vs <@222>**") || !strings.Contains(s, "select <:ffc_ui_check:11> **Agree**, or") {
		t.Fatal(s)
	}
	if b := BattleButtons(m, "Nate", "Tyra")[0].(discordgo.ActionsRow).Components[0].(discordgo.Button); b.Emoji == nil || b.Emoji.ID != "11" || b.Label != "Agree: Nate 3–2 Tyra (1 draw)" {
		t.Fatal(b)
	}
	m.Report = Report{State: StateFinal, Outcome: sc(3, 2, 1)}
	m.Rated = true
	if s := FinalLine(m, Score{A: 3, B: 2, D: 1}); !strings.HasPrefix(s, "<:ffc_ui_win:13> <@111> won 3–2 vs <@222> (1 draw)") {
		t.Fatal(s)
	}
	if s := FinalLine(m, Score{A: 2, B: 2}); !strings.HasPrefix(s, "<@111> drew 2–2 vs <@222>") { // ui_draw has no art: plain
		t.Fatal(s)
	}
	if e := StatusEmbed(ServerStatus{DB: true, Partial: true}, nil); e.Fields[3].Value != "<:ffc_ui_check:11> OK" {
		t.Fatal(e.Fields)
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
	t.Cleanup(func() { uiIconArt = old; uiIconSet.Store(nil) })
	uiIconArt = func(k string) []byte {
		if k == "ui_check" || k == "ui_warn" || k == "ui_cross" {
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
	if strings.Join(fe.created, ",") != "ffc_ui_check" || uiIcon("ui_check") != "<:ffc_ui_check:91>" || uiIcon("ui_warn") != "<:ffc_ui_warn:601>" ||
		uiIcon("ui_cross") != "" || uiIcon("ui_timer") != "" {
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
	for _, k := range uiIconKeys {
		known[k] = true
	}
	readme, err := os.ReadFile("data/ui/README.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range uiIconKeys {
		if !strings.Contains(string(readme), "| "+k+" |") {
			t.Errorf("README misses %s", k)
		}
	}
	ents, _ := os.ReadDir("data/ui")
	for _, e := range ents {
		n := e.Name()
		if n != "README.md" && !(strings.HasSuffix(n, ".png") && known[strings.TrimSuffix(n, ".png")]) {
			t.Errorf("data/ui/%s: not a known icon key", n)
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
