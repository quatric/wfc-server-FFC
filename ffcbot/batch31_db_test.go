package main

import (
	"strings"
	"testing"
)

// Batch 31 against the throwaway Postgres (FFCBOT_TEST_PG).

// More stats for a player without a rival asks Discord for no member or user with an empty id (on Discord,
// "GET /guilds/{g}/members/" is List Members, a privileged-intent call).
func TestBatch31MoreStatsNoRivalLookupPostgres(t *testing.T) {
	b, fd, fs, _ := dbBot(t)
	fs.answers["/api/ffc/bot/playtime"] = answer(200, `{"all":{},"last_7_days":{},"days":{}}`)
	b.onInteraction(b.s, button(testMain, member("111"), morePrefix+"111"))
	calls := fd.take()
	out := sentText(calls)
	if !strings.Contains(out, "In-game names: Nate") {
		t.Fatal(out)
	}
	for _, c := range calls {
		if strings.HasSuffix(c.Path, "/members/") || strings.HasSuffix(c.Path, "/users/") {
			t.Fatal("lookup with an empty id:", out)
		}
	}
}
