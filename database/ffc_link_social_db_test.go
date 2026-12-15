package database

import (
	"errors"
	"os"
	"testing"
	"time"

	"wwfc/common"
)

// Red team 2026-12-14 B3 (rt_link_social_db_test.go), batch 37: anyone can start /link with someone else's friend
// code and hand the challenge to the victim as "my friend code". Server-side mitigation: a console that already
// belongs to one Discord account (another of its saves is linked there) is never linked to a different account by a
// challenge; the request closes as failed. The first link of a console stays possible to trick (documented in FFC.md:
// only a bot/game-side confirmation can close that), so that case is pinned here as still linking.
func TestLinkSocialEngineeringConsoleGuardPostgres(t *testing.T) {
	if os.Getenv("FFC_TEST_PG") != "1" {
		t.Skip("FFC_TEST_PG != 1")
	}
	addr := os.Getenv("FFC_TEST_PG_ADDR")
	if addr == "" {
		addr = "127.0.0.1"
	}
	db := Start(common.Config{Username: "wwfc", Password: "CHANGEME", DatabaseAddress: addr, DatabaseName: "wwfc"})
	defer db.Close()
	db.UpdateTables()
	const (
		victimMain, victimNew = 900003751, 900003752
		victim, attacker      = "666000000000000751", "666000000000000666"
	)
	clean := func() {
		db.pool.Exec(db.ctx, `DELETE FROM ffc_discord_links WHERE profile_id IN (900003751, 900003752)`)                              //nolint:errcheck
		db.pool.Exec(db.ctx, `DELETE FROM ffc_discord_link_requests WHERE discord_id IN ('666000000000000751','666000000000000666')`) //nolint:errcheck
		db.pool.Exec(db.ctx, `DELETE FROM users WHERE profile_id IN (900003751, 900003752)`)                                          //nolint:errcheck
	}
	clean()
	defer clean()
	for _, p := range []struct {
		pid    uint32
		gsbrcd string
	}{{victimMain, "VDEEJ751"}, {victimNew, "VDEEJ752"}} {
		if _, err := db.pool.Exec(db.ctx, `INSERT INTO users (profile_id, user_id, gsbrcd, password, email, unique_nick, last_ingamesn, created_at)
			VALUES ($1, 8803751, $2, '', '', '', 'Victim', now())`, p.pid, p.gsbrcd); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now().UTC()
	link := func(who string, pid uint32) (bool, error) {
		ls, err := db.StartDiscordLink(who, common.CalcFriendCodeString(pid, "VDEE"), now)
		if err != nil {
			t.Fatal(who, err)
		}
		ch, _ := common.FriendCodePID(ls.ChallengeCode, "VDEE")
		ok, _, err := db.CompleteDiscordLink(pid, ch, "DS", now.Add(time.Minute))
		return ok, err
	}
	// The victim links their main save themselves.
	if ok, err := link(victim, victimMain); !ok || err != nil {
		t.Fatal("victim's own link", ok, err)
	}
	// The attacker tricks the victim into adding a challenge for the victim's new save on the same console: refused.
	ok, err := link(attacker, victimNew)
	if ok || !errors.Is(err, ErrLinkConsoleOtherAccount) {
		t.Fatalf("the victim's second save was linked to the attacker: %v %v", ok, err)
	}
	var n int
	db.pool.QueryRow(db.ctx, `SELECT count(*) FROM ffc_discord_links WHERE profile_id = $1`, victimNew).Scan(&n) //nolint:errcheck
	if n != 0 {
		t.Fatal("link row written")
	}
	// The victim's own second link works.
	if ok, err := link(victim, victimNew); !ok || err != nil {
		t.Fatal("victim's second save", ok, err)
	}
}
