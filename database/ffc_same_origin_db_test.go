package database

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"wwfc/common"
)

// Batch 42 (live Postgres, FFC_TEST_PG=1): the same-console / same-network booleans are stored on the battle row
// once and served by BattlesSince; the served JSON has no address or device id.
func TestBattleSameOriginPostgres(t *testing.T) {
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
	const pidA, pidB = 900000421, 900000422
	clean := func() {
		db.pool.Exec(db.ctx, `DELETE FROM ffc_battles WHERE host_pid IN (900000421, 900000422)`) //nolint:errcheck
		db.pool.Exec(db.ctx, `DELETE FROM users WHERE profile_id IN (900000421, 900000422)`)     //nolint:errcheck
	}
	clean()
	defer clean()
	for i, pid := range []int64{pidA, pidB} {
		if _, err := db.pool.Exec(db.ctx, `INSERT INTO users (profile_id, user_id, gsbrcd, password, email, unique_nick, last_ingamesn,
			last_ip_address, ng_device_id, created_at) VALUES ($1, $2, 'VDEEJ', '', '', '', 'P', '198.51.100.7', '{123456}', now())`,
			pid, 8804200+i); err != nil {
			t.Fatal(err)
		}
	}
	at := time.Now().UTC().Add(-30 * time.Minute)
	end := at.Add(15 * time.Minute)
	for _, o := range []BattleOrigin{{SameConsole: true}, {SameNetwork: true}, {}} {
		if _, err := db.InsertBattle(Battle{HostPID: pidA, GuestPID: pidB, MType: 3, ReservedAt: at, NatnegAt: &at, Connected: true,
			EndedAt: &end, EndReason: "left_match", SameConsole: o.SameConsole, SameNetwork: o.SameNetwork}); err != nil {
			t.Fatal(err)
		}
	}
	bs, err := db.BattlesSince(0, 500)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, b := range bs {
		if b.HostPID != pidA {
			continue
		}
		got = append(got, map[[2]bool]string{{true, false}: "console", {false, true}: "network", {false, false}: "none"}[[2]bool{b.SameConsole, b.SameNetwork}])
		raw, _ := json.Marshal(b)
		for _, bad := range []string{"198.51", "123456", "ip", "device"} {
			if strings.Contains(string(raw), bad) {
				t.Fatalf("served %q: %s", bad, raw)
			}
		}
	}
	if strings.Join(got, ",") != "console,network,none" {
		t.Fatal(got)
	}
}
