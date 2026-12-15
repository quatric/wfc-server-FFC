package database

import (
	"os"
	"strconv"
	"testing"
	"time"

	"wwfc/common"
)

// TestCountRestoreRejectionReasons (code audit of release 2dcfbc3, tier 3 item 8): "I can't tell why a restore
// was rejected" - this is the query behind the new admin endpoint that answers "how many of each reason". Each
// rejected row (status='rejected') must be counted under its own reason, success rows must not be counted at
// all, and a row older than "since" must not be counted.
func TestCountRestoreRejectionReasons(t *testing.T) {
	if os.Getenv("FFC_TEST_PG") != "1" {
		t.Skip("FFC_TEST_PG != 1")
	}
	db := Start(common.Config{Username: "wwfc", Password: "CHANGEME", DatabaseAddress: testPGAddr(t), DatabaseName: "wwfc"})
	defer db.Close()
	// ffc_restore_requests is not in schema.sql; the migration creates it. Without this the test passed only when
	// another test (api's, or a later one here) had created the table first.
	if err := db.CreateRestoreRequestsTable(); err != nil {
		t.Fatal(err)
	}

	const newPID1, newPID2, newPID3, oldSuccessPID, tooOldPID = 900000950, 900000951, 900000952, 900000953, 900000954

	clean := func() {
		for _, pid := range []uint32{newPID1, newPID2, newPID3, oldSuccessPID, tooOldPID} {
			db.pool.Exec(db.ctx, `DELETE FROM ffc_restore_requests WHERE new_profile_id = $1`, pid) //nolint:errcheck
		}
	}
	clean()
	defer clean()

	insert := func(newPID uint32, status, reason string, createdAt time.Time) {
		if _, err := db.pool.Exec(db.ctx,
			`INSERT INTO ffc_restore_requests (old_profile_id, new_profile_id, new_user_id, status, reason, ip, ingame_name, friend_code, created_at)
VALUES (0, $1, $1, $2, $3, '', 'Nate', '0000-0000-0001', $4)`,
			newPID, status, reason, createdAt); err != nil {
			t.Fatal(err)
		}
	}

	now := time.Now()
	since := now.Add(-24 * time.Hour)

	// The table is shared with other tests (and other packages' tests when go test runs packages in parallel), and
	// any of them can write rejected rows while this test runs, so the rows here carry reasons no other code
	// writes, and the counts for those reasons are exact.
	tag := strconv.FormatInt(now.UnixNano(), 36)
	reasonFC, reasonAmb, reasonOK := "test_fc_"+tag, "test_amb_"+tag, "test_ok_"+tag

	insert(newPID1, "rejected", reasonFC, now.Add(-time.Hour))
	insert(newPID2, "rejected", reasonFC, now.Add(-2*time.Hour))
	insert(newPID3, "rejected", reasonAmb, now.Add(-time.Hour))
	insert(oldSuccessPID, "success", reasonOK, now.Add(-time.Hour)) // must not be counted at all
	insert(tooOldPID, "rejected", reasonFC, now.Add(-48*time.Hour))

	after, err := db.CountRestoreRejectionReasons(since)
	if err != nil {
		t.Fatalf("CountRestoreRejectionReasons: %v", err)
	}

	if got := after[reasonFC]; got != 2 {
		t.Fatalf("expected 2 %s (the 48h-old row must be excluded), got %d", reasonFC, got)
	}
	if got := after[reasonAmb]; got != 1 {
		t.Fatalf("expected 1 %s, got %d", reasonAmb, got)
	}
	if _, ok := after[reasonOK]; ok {
		t.Fatalf("a success row must never be counted as a rejection reason: %v", after)
	}
	if _, ok := after["success"]; ok {
		t.Fatalf("a success row must never be counted as a rejection reason: %v", after)
	}
}
