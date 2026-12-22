package nas

import (
	"context"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"os"
	"testing"
	"time"
	"wwfc/common"
	"wwfc/database"
	"wwfc/ffcstats"

	"github.com/jackc/pgx/v4"
)

// clearGoldenPair deletes the golden pair's rows, so reruns stay under database.MatchPairCapPerHour (NET-11), and
// inserts the two users the golden report needs (userid 4242 owns profile 1000000101, userid 777 owns 1000000202),
// so the tests pass on a database with only schema.sql loaded. The users go again after the test: the ids are part of
// the golden report, and left behind they stand in the way of users_profile_id_seq after enough runs on one database.
func clearGoldenPair(t *testing.T) {
	c, err := pgx.Connect(context.Background(), "postgres://wwfc:CHANGEME@"+testPGAddr(t)+"/wwfc")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close(context.Background())
	if _, err := c.Exec(context.Background(), `DELETE FROM match_results WHERE pid_a = 1000000101 AND pid_b = 1000000202`); err != nil {
		t.Fatal(err)
	}
	for _, u := range []struct{ pid, user int64 }{{1000000101, 4242}, {1000000202, 777}} {
		if _, err := c.Exec(context.Background(), `INSERT INTO users (profile_id, user_id, gsbrcd, password, email, unique_nick)
			VALUES ($1, $2, $3, '', 'golden@test', $3)
			ON CONFLICT (profile_id) DO UPDATE SET user_id = EXCLUDED.user_id`, u.pid, u.user, fmt.Sprint("golden", u.pid)); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		c, err := pgx.Connect(context.Background(), "postgres://wwfc:CHANGEME@"+testPGAddr(t)+"/wwfc")
		if err != nil {
			t.Error(err)
			return
		}
		defer c.Close(context.Background())
		if _, err := c.Exec(context.Background(), `DELETE FROM users WHERE unique_nick IN ('golden1000000101', 'golden1000000202')`); err != nil {
			t.Error(err)
		}
	})
}

// Live Postgres check (skipped unless FFC_TEST_PG=1; db wwfc/CHANGEME@FFC_TEST_PG_ADDR, schema.sql loaded): the two
// consoles' reports of one match end in ONE row, status confirmed; a contradicting pair is flagged mismatch.
func TestResultPostgresPair(t *testing.T) {
	if os.Getenv("FFC_TEST_PG") != "1" {
		t.Skip("FFC_TEST_PG != 1")
	}
	db := database.Start(common.Config{Username: "wwfc", Password: "CHANGEME", DatabaseAddress: testPGAddr(t), DatabaseName: "wwfc"})
	defer db.Close()
	if err := db.CreateMatchResultsTable(); err != nil {
		t.Fatal(err)
	}
	clearGoldenPair(t)
	old := resultDB
	resultDB = &db
	defer func() { resultDB = old }()

	f := goldenFields(t)
	a := append(f["attr1"], f["attr2"]...) // reporter aid 0 (pid ...101) lost
	mirror := func(result byte) []byte {   // the same match seen from aid 1 (pid ...202)
		b := append([]byte{}, a...)
		b[1], b[3] = result, 1
		copy(b[4:8], a[8:12])
		copy(b[8:12], a[4:8])
		binary.LittleEndian.PutUint32(b[resultCrcOfs:], crc32.ChecksumIEEE(b[:resultCrcOfs]))
		return b
	}
	send := func(raw []byte, user string) string {
		return string(dlsResult(context.Background(), "t", map[string][]byte{"attr1": raw[:96], "attr2": raw[96:], "userid": []byte(user), "token": []byte(tok(user))}))
	}
	if r := send(a, "4242"); len(r) < 3 || r[:2] != "ok" || r[len(r)-6:] != "single" {
		t.Fatalf("first report: %q", r)
	}
	if r := send(mirror(0), "777"); r[len(r)-9:] != "confirmed" {
		t.Fatalf("second report: %q", r)
	}
	send(a, "4242")
	if r := send(mirror(1), "777"); r[len(r)-8:] != "mismatch" { // both claim to have lost
		t.Fatalf("contradicting report: %q", r)
	}
}

// s99 #35: the queue tag comes from the QR2 group at report time; a later report fills an unknown ("") queue.
func TestResultPostgresQueue(t *testing.T) {
	if os.Getenv("FFC_TEST_PG") != "1" {
		t.Skip("FFC_TEST_PG != 1")
	}
	db := database.Start(common.Config{Username: "wwfc", Password: "CHANGEME", DatabaseAddress: testPGAddr(t), DatabaseName: "wwfc"})
	defer db.Close()
	if err := db.CreateMatchResultsTable(); err != nil {
		t.Fatal(err)
	}
	clearGoldenPair(t)
	oldDB, oldQ := resultDB, matchQueueOf
	resultDB = &db
	defer func() { resultDB, matchQueueOf = oldDB, oldQ }()
	f := goldenFields(t)
	a := append(f["attr1"], f["attr2"]...)
	b := append([]byte{}, a...)
	b[1], b[3] = 0, 1
	copy(b[4:8], a[8:12])
	copy(b[8:12], a[4:8])
	binary.LittleEndian.PutUint32(b[resultCrcOfs:], crc32.ChecksumIEEE(b[:resultCrcOfs]))
	send := func(raw []byte, user string) string {
		return string(dlsResult(context.Background(), "t", map[string][]byte{"attr1": raw[:96], "attr2": raw[96:], "userid": []byte(user), "token": []byte(tok(user))}))
	}
	matchQueueOf = func(uint32, uint32) string { return "" } // first console: group already gone
	send(a, "4242")
	matchQueueOf = func(uint32, uint32) string { return "casual" }
	if r := send(b, "777"); r[len(r)-9:] != "confirmed" {
		t.Fatal(r)
	}
	ms, err := db.LoadMatches(time.Now().Add(-time.Hour), time.Time{}, 100000)
	if err != nil || len(ms) == 0 {
		t.Fatal(err)
	}
	var last *ffcstats.Match // the golden pair's row, not whatever row another test wrote last
	for i := range ms {
		if ms[i].PidA == 1000000101 && ms[i].PidB == 1000000202 {
			last = &ms[i]
		}
	}
	if last == nil || last.Queue != "casual" || last.Status != "confirmed" {
		t.Fatalf("%+v", last)
	}
}
