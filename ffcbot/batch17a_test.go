package main

import (
	"strings"
	"testing"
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
