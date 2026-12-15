package main

import (
	"strings"
	"testing"
)

// Batch 38 (owner-approved, 2026-12-15). Database tests (…Postgres) need FFCBOT_TEST_PG.

func TestBatch38RestoreResolveHeadModOnly(t *testing.T) {
	b, fd, fs := restoreTestBot(t)
	fs.answers["/api/ffc/bot/restore_review"] = answer(200, `{"ref":"R-12","request_id":13,"throwaway_profile_id":1000000001,"restored_profile_id":123456789,"friend_code":"1234-5678-9012"}`)
	fs.answers["/api/ffc/bot/owner_checks"] = answer(200, `{"checks":[]}`)
	fs.answers["/api/ffc/bot/profiles"] = answer(200, `{"profiles":[]}`)
	plain := member("5151", testModRole) // a mod of the offshoot only (no roles in the main server)
	b.onInteraction(b.s, slash(testOff, plain, "restore", subOpt("resolve", strOpt("ref", "R-12"), intOpt("profile", 1000000001))))
	b.onInteraction(b.s, button(testOff, plain, rrvNow("rrv:resolve:12:1000000001:5151")))
	b.onInteraction(b.s, button(testOff, plain, b17Prefix+"rr:12:1000000001"))
	out := sentText(fd.take())
	if strings.Count(out, HeadModActionText) != 3 || strings.Contains(out, "rrv:resolve") {
		t.Fatal(out)
	}
	for _, r := range fs.take() {
		if strings.Contains(r, "/api/ffc/bot/restore_review") {
			t.Fatal("a plain mod's resolve reached the game server:", r)
		}
	}
	// Dismiss stays open to every mod.
	fs.answers["/api/ffc/bot/restore_review/dismiss"] = answer(200, `{}`)
	b.onInteraction(b.s, slash(testOff, plain, "restore", subOpt("dismiss", strOpt("ref", "R-14"))))
	if out := sentText(fd.take()); strings.Contains(out, HeadModActionText) {
		t.Fatal(out)
	}
	// A head mod gets the confirm and can resolve.
	head := member(testMod, testModRole)
	b.onInteraction(b.s, slash(testMain, head, "restore", subOpt("resolve", strOpt("ref", "R-12"), intOpt("profile", 1000000001))))
	if out := sentText(fd.take()); !strings.Contains(out, "rrv:resolve:12:1000000001:"+testMod) {
		t.Fatal(out)
	}
	fs.take()
	b.onInteraction(b.s, button(testMain, head, rrvNow("rrv:resolve:12:1000000001:"+testMod)))
	n := 0
	for _, r := range fs.take() {
		if strings.HasPrefix(r, "POST /api/ffc/bot/restore_review ") {
			n++
		}
	}
	if n != 1 {
		t.Fatal("head mod's resolve:", n)
	}
	fd.take()
}
