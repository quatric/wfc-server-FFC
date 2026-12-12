package main

import (
	"strings"
	"testing"
	"unicode/utf8"
)

// Batch 20 (owner: "way wordy and just a wall of text"; rules approved "Yes"): every player-facing help topic and
// panel answer is short: at most 8 lines (title included) and 600 characters. The data policy is the one exception
// (each period must stay listed): at most 10 lines and 850 characters.
func TestBatch20ShortHelp(t *testing.T) {
	check := func(name, s string, maxLines, maxChars int) {
		t.Helper()
		if n := strings.Count(s, "\n") + 1; n > maxLines {
			t.Errorf("%s: %d lines (max %d):\n%s", name, n, maxLines, s)
		}
		if n := utf8.RuneCountInString(s); n > maxChars {
			t.Errorf("%s: %d characters (max %d):\n%s", name, n, maxChars, s)
		}
	}
	for _, g := range []*GuildConfig{{Main: true}, {}} {
		for _, tp := range helpTopics {
			s := HelpTopic(g, tp.Value)
			switch tp.Value {
			case HelpMods: // mod-only: clarity over line counts
				continue
			case HelpPolicy:
				check(tp.Value, s, 10, 850)
			default:
				check(tp.Value, s, 8, 600)
			}
			if strings.Contains(strings.ToLower(s), "session") {
				t.Errorf("%s says session: %s", tp.Value, s)
			}
		}
	}
	check("index", HelpIndex(false), 8, 600)
	check("index (mods)", HelpIndex(true), 8, 600)
	check("dns", DNSText("66.42.113.101"), 8, 600)
	check("panel", PanelMessage().Embeds[0].Description, 5, 300)
	rb, _, _ := ReadBack("123456789012")
	check("read-back", rb, 5, 300)
	main := &GuildConfig{GuildID: "m", Main: true, LinksChannel: "L", BattleChannel: "B"}
	check("link steps", LinkStepsText(main, main, "Nate", "999100000123", true, ""), 8, 600)
	check("rules more", rulesMore(), 5, 300)
}

// Each rule is explained in one topic only (batch 20 rule 3).
func TestBatch20OneHome(t *testing.T) {
	homes := map[string]string{
		"**24 h**":                HelpDeadlines,
		"**7 days**":              HelpDeadlines,
		"**Dispute**":             HelpDeadlines,
		"**2+ minute**":           HelpBattles,
		"6 AM Eastern":            HelpRating,
		"36 XP":                   HelpLevels,
		"never** change":          HelpTournaments,
		"I want to battle":        HelpFinding,
		"R-code":                  HelpConnection,
		"Nintendo DS Connections": HelpDNS,
		"never DMs":               HelpData,
		"(it never sends any)":    HelpPolicy,
	}
	g := &GuildConfig{Main: true}
	for phrase, home := range homes {
		for _, tp := range helpTopics {
			s := HelpTopic(g, tp.Value)
			if tp.Value == HelpMods {
				continue
			}
			if has := strings.Contains(s, phrase); has != (tp.Value == home) {
				t.Errorf("%q: in %s = %v (its home is %s)", phrase, tp.Value, has, home)
			}
		}
	}
	// The owner rules stay true in the text.
	if !strings.Contains(HelpText(g), "never DMs") || !strings.Contains(DataPolicyText(), "locations") {
		t.Error("owner rules")
	}
	if !strings.Contains(HelpTopic(&GuildConfig{}, HelpBattles), "a copy without pings") {
		t.Error("offshoot copies ping nobody")
	}
}

// The topic buttons open their topic privately (a new private card under a public post, the same card turned on a
// private one).
func TestBatch20HelpButtons(t *testing.T) {
	b, fd, _ := b17Bot(t)
	b.onInteraction(b.s, button(testMain, member("1"), "ux:ht:"+HelpDeadlines))
	out := sentText(fd.take())
	if !strings.Contains(out, `"type":4`) || !strings.Contains(out, `"flags":64`) || !strings.Contains(out, "Report deadlines") ||
		!strings.Contains(out, "ux:ht:"+HelpBattles) {
		t.Fatal(out)
	}
	b.onInteraction(b.s, button(testMain, member("1"), "ux:ht:"+HelpMods))
	if out := sentText(fd.take()); strings.Contains(out, "/mod unlink-player") || !strings.Contains(out, "How it works") {
		t.Fatal(out)
	}
	if e := topicEmbed(HelpTopic(nil, HelpRating)); e.Title != "Rating" || strings.HasPrefix(e.Description, "**") {
		t.Fatal(e)
	}
	if n := len(RulesEmbeds(&GuildConfig{Main: true})); n != len(rulesTopics)+1 {
		t.Fatal(n)
	}
	total := 0
	for _, e := range RulesEmbeds(&GuildConfig{}) {
		total += utf8.RuneCountInString(e.Title + e.Description)
	}
	if total > 6000 {
		t.Fatal("rules post over Discord's 6000 characters:", total)
	}
}
