package main

import (
	"context"
	"errors"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"
)

// Batch 43 (owner @totomam: "Let's overhaul the mod section ... Ease of use and understanding is key"; "Leave server
// stuff here between you and me, mods are only for moderation and basic troubleshooting").

// No status or system message reaches Discord: the start line, the health alert and recovery, a refused config
// reload and the bot-permission notes go to the journal only; the player-facing status shows online/offline only.
func TestBatch43NoSystemPosts(t *testing.T) {
	b, fd, fs := restoreTestBot(t)
	now := t0
	b.now = func() time.Time { return now }
	b.startupMessage() // the API doesn't answer here: still nothing in Discord
	b.healthFail(context.Background(), "game server API", errors.New("connection refused"))
	now = now.Add(HealthAlertAfter + time.Minute)
	b.healthFail(context.Background(), "game server API", errors.New("connection refused"))
	if !b.health.alerted {
		t.Fatal("no alert raised")
	}
	b.healthOK(context.Background())
	b.healthFail(context.Background(), "bot database", errors.New("db down"))
	now = now.Add(HealthAlertAfter + time.Minute)
	b.healthFail(context.Background(), "bot database", errors.New("db down"))
	b.healthOK(context.Background())
	b.cfgPath = "/nonexistent/ffcbot.json"
	b.reloadConfig()
	b.modLogOnce(context.Background(), testMain, "43:event", "no Discord event was made")
	if c := fd.take(); len(c) != 0 {
		t.Fatal("system posts:", sentText(c))
	}
	fs.take()
	// The status embed (player-facing) while the game server doesn't answer: offline, nothing else.
	kvs := &memKV{m: map[string]string{"status_channel:" + testMain: "statusch"}}
	b.status.meta = kvs
	b.statusTick()
	out := sentText(fd.take())
	if !strings.Contains(out, "Game server: offline") {
		t.Fatal(out)
	}
	for _, bad := range []string{"database", "answering", "API", "failing", "Version", "Rooms"} {
		if strings.Contains(out, bad) {
			t.Fatalf("%q shown: %s", bad, out)
		}
	}
	for _, c := range fd.take() {
		if strings.Contains(c.Path, "/channels/"+testModLog) {
			t.Fatal("mod log post:", c.Body)
		}
	}
}

// The sources: no mod-log or channel post carries a start, health, reload or permission message any more.
func TestBatch43NoSystemPostsInSource(t *testing.T) {
	ents, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	post := regexp.MustCompile(`\b(modLogAll|modLog|modQueueNote|sendTo|postMessage)\(`)
	bad := regexp.MustCompile(`(?i)FFC BOT started|answering again|not answering|has been failing|Config reload|Config reloaded|Give the bot \*\*|couldn't create|upload|/admin|exported the ratings`) // batch 54: error edits and transfers are mod actions again (the mod log)
	for _, e := range ents {
		n := e.Name()
		if !strings.HasSuffix(n, ".go") || strings.HasSuffix(n, "_test.go") {
			continue
		}
		src, err := os.ReadFile(n)
		if err != nil {
			t.Fatal(err)
		}
		for k, line := range strings.Split(string(src), "\n") {
			if post.MatchString(line) && bad.MatchString(line) {
				t.Errorf("%s:%d posts a system message: %s", n, k+1, strings.TrimSpace(line))
			}
		}
	}
}
