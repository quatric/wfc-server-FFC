package database

import (
	"os"
	"testing"
	"time"

	"wwfc/common"
)

// Red team 2026-12-14 B4 (rt_challenge_pool_db_test.go), batch 37: one Discord account used to reserve 288 challenge
// ids a day (each held 30 days) with /link alone. Now /link is capped at MaxLinkRequestsPerDay starts per account per
// 24 h, and an id that was never added is released when its request expires (still held for the same profile, and
// held for good once added).
func TestChallengePoolDrainPostgres(t *testing.T) {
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
	const pid, other = 900003761, 900003762
	const burner = "666000000000000777"
	clean := func() {
		db.pool.Exec(db.ctx, `DELETE FROM ffc_discord_link_requests WHERE discord_id = $1`, burner) //nolint:errcheck
		db.pool.Exec(db.ctx, `DELETE FROM users WHERE profile_id IN (900003761, 900003762)`)        //nolint:errcheck
	}
	clean()
	defer clean()
	if _, err := db.pool.Exec(db.ctx, `INSERT INTO users (profile_id, user_id, gsbrcd, password, email, unique_nick, last_ingamesn, created_at)
		VALUES ($1, 8803761, 'VDEEJ761', '', '', '', 'Burner', now())`, pid); err != nil {
		t.Fatal(err)
	}
	fc := common.CalcFriendCodeString(pid, "VDEE")
	now := time.Now().UTC()
	start := now
	got := 0
	for win := 0; win < 96; win++ { // one day of 15-minute windows, 3 requests each
		for k := 0; k < 3; k++ {
			if _, err := db.StartDiscordLink(burner, fc, now); err == nil {
				got++
			} else if err != ErrLinkTooManyRequests {
				t.Fatal(err)
			}
		}
		now = now.Add(ChallengeTTL + time.Second)
	}
	if got != MaxLinkRequestsPerDay {
		t.Fatalf("one account started %d links in a day, want the cap %d", got, MaxLinkRequestsPerDay)
	}
	// Every expired, never-added id is free again for another profile (but not for the same one).
	rows, err := db.pool.Query(db.ctx, `SELECT challenge_pid FROM ffc_discord_link_requests WHERE discord_id = $1`, burner)
	if err != nil {
		t.Fatal(err)
	}
	var ids []int64
	for rows.Next() {
		var id int64
		rows.Scan(&id) //nolint:errcheck
		ids = append(ids, id)
	}
	rows.Close()
	for _, id := range ids {
		if free, err := db.challengeFree(id, now, other); err != nil || !free {
			t.Fatalf("expired, never-added id %d still held for another profile: %v %v", id, free, err)
		}
		if free, _ := db.challengeFree(id, now, pid); free {
			t.Fatalf("id %d may be reissued to the profile it was issued to", id)
		}
	}
	// An id that was added (request done) stays held for everyone; an open one too.
	if _, err := db.pool.Exec(db.ctx, `UPDATE ffc_discord_link_requests SET done_at = $2 WHERE challenge_pid = $1`, ids[0], start.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if free, _ := db.challengeFree(ids[0], now, other); free {
		t.Fatal("an added id was released")
	}
	if free, _ := db.challengeFree(ids[1], start.Add(time.Minute), other); free {
		t.Fatal("an open request's id was handed out")
	}
}
