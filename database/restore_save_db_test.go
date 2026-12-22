package database

import (
	"os"
	"sync"
	"testing"
	"time"

	"wwfc/common"
)

// Batch 24 (owner): one self-service restore per SAVE (user_id, gsbrcd), not per console; a per-console speed limit
// (default 3 per rolling 7 days) whose overflow becomes a pending mod review; already_restored_save for a save that
// already has its old friend code; new_gsbrcd backfilled idempotently. Live Postgres, skipped unless FFC_TEST_PG=1
// (address from FFC_TEST_PG_ADDR (host:port, required)).

func startRestoreTestDB(t *testing.T) Connection {
	t.Helper()
	if os.Getenv("FFC_TEST_PG") != "1" {
		t.Skip("FFC_TEST_PG != 1")
	}
	addr := testPGAddr(t)
	db := Start(common.Config{Username: "wwfc", Password: "CHANGEME", DatabaseAddress: addr, DatabaseName: "wwfc"})
	db.UpdateTables()
	if err := db.CreateMatchResultsTable(); err != nil {
		t.Fatal(err)
	}
	if err := db.CreateRestoreRequestsTable(); err != nil {
		t.Fatal(err)
	}
	return db
}

// restoreTestFixture inserts fresh throwaway profiles and cleans up every users / ffc_restore_requests row of the
// consoles it touched.
type restoreTestFixture struct {
	t     *testing.T
	db    *Connection
	users []uint64
}

func (f *restoreTestFixture) clean() {
	for _, uid := range f.users {
		f.db.pool.Exec(f.db.ctx, `DELETE FROM ffc_restore_requests WHERE new_user_id = $1`, int64(uid)) //nolint:errcheck
		f.db.pool.Exec(f.db.ctx, `DELETE FROM users WHERE user_id = $1`, int64(uid))                    //nolint:errcheck
	}
}

func (f *restoreTestFixture) user(pid uint32, uid uint64, gsbrcd, name string) {
	f.t.Helper()
	f.users = append(f.users, uid)
	if _, err := f.db.pool.Exec(f.db.ctx, `INSERT INTO users (profile_id, user_id, gsbrcd, password, email, unique_nick, last_ingamesn, created_at)
		VALUES ($1, $2, $3, '', '', '', $4, now())`, pid, uid, gsbrcd, name); err != nil {
		f.t.Fatal(err)
	}
}

func (f *restoreTestFixture) pidOf(uid uint64, gsbrcd string) uint32 {
	f.t.Helper()
	var pid uint32
	if err := f.db.pool.QueryRow(f.db.ctx, `SELECT profile_id FROM users WHERE user_id = $1 AND gsbrcd = $2`, int64(uid), gsbrcd).Scan(&pid); err != nil {
		f.t.Fatal(err)
	}
	return pid
}

func (f *restoreTestFixture) rowReason(id int64) (status, reason string) {
	f.t.Helper()
	if err := f.db.pool.QueryRow(f.db.ctx, `SELECT status, reason FROM ffc_restore_requests WHERE id = $1`, id).Scan(&status, &reason); err != nil {
		f.t.Fatal(err)
	}
	return status, reason
}

// One restore per save: the case of a console with several saves (two old saves on one console, each with its own old friend code) restores
// both; the same save can't restore twice and gets already_restored_save with an R-code; the old_profile_id check
// still refuses on its own; an undone restore frees the save again.
func TestSelfServiceRestorePerSavePostgres(t *testing.T) {
	db := startRestoreTestDB(t)
	defer db.Close()
	f := &restoreTestFixture{t: t, db: &db}

	const (
		console            = 7702401
		saveA, saveB       = "VDEE2401", "VDEE2402"
		pidA, pidB, pidA2  = 900002401, 900002402, 900002403
		oldA, oldB, oldA2  = 123462401, 123462402, 123462403
		legacyUID          = 7702409
		legacyPID          = 123462409 // a restored profile whose success row predates new_user_id (0) and new_gsbrcd ('')
		legacyThrowawayPID = 900002409
	)
	f.users = append(f.users, console, legacyUID)
	f.clean()
	defer f.clean()
	defer db.pool.Exec(db.ctx, `DELETE FROM ffc_restore_requests WHERE old_profile_id = $1 OR new_profile_id = $1`, legacyPID) //nolint:errcheck
	since := time.Now().Add(-time.Hour)

	f.user(pidA, console, saveA, "SaveOne")
	f.user(pidB, console, saveB, "SaveTwo")

	// The first save restores.
	r, err := db.SelfServiceRestore("SaveOne", since, common.CalcFriendCodeString(oldA, "VDEE"), "")
	if err != nil || !r.Success || r.OldProfileID != oldA || r.NewProfileID != pidA {
		t.Fatalf("first save: %+v %v", r, err)
	}
	// A second save on the same console restores too (no_matching_profile under the old per-console rule).
	r, err = db.SelfServiceRestore("SaveTwo", since, common.CalcFriendCodeString(oldB, "VDEE"), "")
	if err != nil || !r.Success || r.OldProfileID != oldB || r.NewProfileID != pidB {
		t.Fatalf("second save on the same console: %+v %v", r, err)
	}
	var gsbrcd string
	if err := db.pool.QueryRow(db.ctx, `SELECT new_gsbrcd FROM ffc_restore_requests WHERE new_profile_id = $1 AND status = 'success'`, pidB).Scan(&gsbrcd); err != nil || gsbrcd != saveB {
		t.Fatalf("success row's new_gsbrcd: %q %v", gsbrcd, err)
	}

	// The same save again (the restored row still matches the name for 24 h): already_restored_save, with the R-code
	// of the row this attempt wrote, whatever friend code is typed - and nothing moved.
	for _, fc := range []string{common.CalcFriendCodeString(oldA, "VDEE"), common.CalcFriendCodeString(oldA2, "VDEE"), "not a code"} {
		r, err = db.SelfServiceRestore("SaveOne", since, fc, "")
		if err != nil || r.Success || r.Reason != ReasonAlreadyRestoredSave || r.RequestID <= 0 || r.PendingReview {
			t.Fatalf("same save again (%q): %+v %v", fc, r, err)
		}
		if st, reason := f.rowReason(r.RequestID); st != "rejected" || reason != ReasonAlreadyRestoredSave {
			t.Fatalf("row %d: %s %s", r.RequestID, st, reason)
		}
	}
	if got := f.pidOf(console, saveA); got != oldA {
		t.Fatalf("save A moved to %d", got)
	}

	// The same save with a new throwaway profile (its restored profile deleted, the save logged in again): still
	// that save, so already_restored_save - the per-save check on its own, not the old_profile_id one.
	if _, err := db.pool.Exec(db.ctx, `DELETE FROM users WHERE profile_id = $1`, oldA); err != nil {
		t.Fatal(err)
	}
	f.user(pidA2, console, saveA, "SaveOneAgain")
	r, err = db.SelfServiceRestore("SaveOneAgain", since, common.CalcFriendCodeString(oldA2, "VDEE"), "")
	if err != nil || r.Reason != ReasonAlreadyRestoredSave || r.RequestID <= 0 || r.NewProfileID != pidA2 {
		t.Fatalf("same save, new throwaway: %+v %v", r, err)
	}
	if got := f.pidOf(console, saveA); got != pidA2 {
		t.Fatalf("save A's new throwaway moved to %d", got)
	}

	// The old_profile_id check still refuses: a success row from before new_user_id/new_gsbrcd (0 / '') whose old
	// profile id is this fresh profile's own id.
	f.user(legacyPID, legacyUID, "VDEE2409", "LegacySave")
	if _, err := db.pool.Exec(db.ctx, `INSERT INTO ffc_restore_requests (old_profile_id, new_profile_id, status) VALUES ($1, $2, 'success')`,
		legacyPID, legacyThrowawayPID); err != nil {
		t.Fatal(err)
	}
	r, err = db.SelfServiceRestore("LegacySave", since, common.CalcFriendCodeString(oldA2+1, "VDEE"), "")
	if err != nil || r.Success || r.Reason != ReasonAlreadyRestoredSave {
		t.Fatalf("old_profile_id already restored: %+v %v", r, err)
	}
	if got := f.pidOf(legacyUID, "VDEE2409"); got != legacyPID {
		t.Fatalf("legacy profile moved to %d", got)
	}

	// A name nobody has: still no_matching_profile with no row and no R-code (nothing about any friend code).
	if r, err := db.SelfServiceRestore("NobodyHere2401", since, common.CalcFriendCodeString(oldA, "VDEE"), ""); err != nil || r.Reason != "no_matching_profile" || r.RequestID != 0 {
		t.Fatalf("unknown name: %+v %v", r, err)
	}

	// Undo save B's restore: that save is restorable again.
	var idB int64
	if err := db.pool.QueryRow(db.ctx, `SELECT id FROM ffc_restore_requests WHERE new_profile_id = $1 AND status = 'success'`, pidB).Scan(&idB); err != nil {
		t.Fatal(err)
	}
	if _, _, err := db.UndoRestore(idB, false); err != nil {
		t.Fatal(err)
	}
	r, err = db.SelfServiceRestore("SaveTwo", since, common.CalcFriendCodeString(oldB, "VDEE"), "")
	if err != nil || !r.Success {
		t.Fatalf("save B after undo: %+v %v", r, err)
	}
}

// The per-console speed limit: 3 self-service restores per rolling 7 days; a 4th valid attempt becomes a pending mod
// review (same R-code on a retry) that a mod can resolve; a typo past the limit is still check_code; the window rolls.
func TestSelfServiceRestoreDeviceLimitPostgres(t *testing.T) {
	db := startRestoreTestDB(t)
	defer db.Close()
	f := &restoreTestFixture{t: t, db: &db}

	const console = 7702411
	f.users = append(f.users, console)
	f.clean()
	defer f.clean()
	since := time.Now().Add(-time.Hour)

	type save struct {
		gsbrcd, name string
		pid, old     uint32
	}
	saves := []save{
		{"VDEE2411", "Dev1", 900002411, 123462411},
		{"VDEE2412", "Dev2", 900002412, 123462412},
		{"VDEE2413", "Dev3", 900002413, 123462413},
		{"VDEE2414", "Dev4", 900002414, 123462414},
		{"VDEE2415", "Dev5", 900002415, 123462415},
	}
	for _, s := range saves {
		f.user(s.pid, console, s.gsbrcd, s.name)
	}
	fc := func(s save) string { return common.CalcFriendCodeString(s.old, "VDEE") }

	for _, s := range saves[:3] {
		if r, err := db.SelfServiceRestore(s.name, since, fc(s), ""); err != nil || !r.Success {
			t.Fatalf("%s: %+v %v", s.name, r, err)
		}
	}

	// The 4th: valid, so not refused - a pending review of this one candidate, nothing moved.
	fourth := saves[3]
	r, err := db.SelfServiceRestore(fourth.name, since, fc(fourth), "")
	if err != nil || r.Success || !r.PendingReview || !r.NewReview || r.Reason != ReasonDeviceLimit || r.RequestID <= 0 || r.Candidates != 1 {
		t.Fatalf("4th in 7 days: %+v %v", r, err)
	}
	ref := r.RequestID
	if st, reason := f.rowReason(ref); st != "pending_review" || reason != ReasonDeviceLimit {
		t.Fatalf("review row: %s %s", st, reason)
	}
	if got := f.pidOf(console, fourth.gsbrcd); got != fourth.pid {
		t.Fatalf("4th save moved to %d before review", got)
	}
	// A retry: the same review and R-code.
	if r, err := db.SelfServiceRestore(fourth.name, since, fc(fourth), ""); err != nil || !r.PendingReview || r.NewReview || r.RequestID != ref {
		t.Fatalf("4th retry: %+v %v", r, err)
	}
	// The mods' queue shows it, with its reason.
	reviews, err := db.ListRestoreReviews(200)
	if err != nil {
		t.Fatal(err)
	}
	listed := false
	for _, rv := range reviews {
		if rv.Ref == ref {
			listed = rv.Reason == ReasonDeviceLimit && len(rv.Candidates) == 1 && rv.Candidates[0].ThrowawayProfileID == fourth.pid
		}
	}
	if !listed {
		t.Fatalf("review %d not listed as a device_limit review: %+v", ref, reviews)
	}
	// A typo past the limit is still the player's to fix.
	fifth := saves[4]
	if r, err := db.SelfServiceRestore(fifth.name, since, "0000-0000-0001", ""); err != nil || r.Reason != "invalid_friend_code" || r.PendingReview {
		t.Fatalf("typo past the limit: %+v %v", r, err)
	}

	// A mod resolves it: not limited, and not counted.
	res, err := db.ResolveRestoreReview(ref, fourth.pid)
	if err != nil || !res.Success || res.OldProfileID != fourth.old {
		t.Fatalf("resolve: %+v %v", res, err)
	}
	// Still 3 self-service restores in the window: the 5th is a review too.
	if r, err := db.SelfServiceRestore(fifth.name, since, fc(fifth), ""); err != nil || !r.PendingReview || r.Reason != ReasonDeviceLimit {
		t.Fatalf("5th: %+v %v", r, err)
	}
	// The window rolls: the oldest restore is now 8 days old, so only 2 count and the 5th restores.
	if _, err := db.pool.Exec(db.ctx, `UPDATE ffc_restore_requests SET created_at = LOCALTIMESTAMP - interval '8 days'
		WHERE new_profile_id = $1 AND status = 'success'`, saves[0].pid); err != nil {
		t.Fatal(err)
	}
	if r, err := db.SelfServiceRestore(fifth.name, since, fc(fifth), ""); err != nil || !r.Success || r.OldProfileID != fifth.old {
		t.Fatalf("5th after the window rolled: %+v %v", r, err)
	}
	// ... and the next one in the window is over the limit again (restores 2, 3 and 5 count).
	var n int
	if err := db.pool.QueryRow(db.ctx, queryCountDeviceRestores, int64(console), DefaultRestoreDeviceWindow.Seconds()).Scan(&n); err != nil || n != 3 {
		t.Fatalf("restores in the window: %d %v", n, err)
	}
	// A pending review still open for the 5th (from before the window rolled) is left for the mods: its pick now
	// finds the save already restored.
	if r, err := db.ResolveRestoreReview(func() int64 {
		var id int64
		db.pool.QueryRow(db.ctx, `SELECT review_ref FROM ffc_restore_requests WHERE new_profile_id = $1 AND status = 'pending_review'`, fifth.pid).Scan(&id) //nolint:errcheck
		return id
	}(), fifth.pid); err != nil || r.Success || r.Reason != "candidate_gone" && r.Reason != "candidate_already_restored" {
		t.Fatalf("stale review pick: %+v %v", r, err)
	}

	// A configured limit is honored: raised to 10, this console (3 in the window) restores again.
	db.restoreLimit = RestoreDeviceLimit{Limit: 10}
	f.user(900002416, console, "VDEE2416", "Dev6")
	if r, err := db.SelfServiceRestore("Dev6", since, common.CalcFriendCodeString(123462416, "VDEE"), ""); err != nil || !r.Success {
		t.Fatalf("limit 10: %+v %v", r, err)
	}
}

// Two saves of one console restored at once, right below the limit: the console's advisory lock makes exactly one
// of them the 3rd restore and the other a review - never 4 restores.
func TestSelfServiceRestoreDeviceLimitConcurrentPostgres(t *testing.T) {
	db := startRestoreTestDB(t)
	defer db.Close()
	f := &restoreTestFixture{t: t, db: &db}

	const console = 7702421
	f.users = append(f.users, console)
	f.clean()
	defer f.clean()
	since := time.Now().Add(-time.Hour)

	for i := uint32(0); i < 4; i++ {
		f.user(900002421+i, console, "VDEE242"+string(rune('1'+i)), "Con"+string(rune('1'+i)))
	}
	for i := uint32(0); i < 2; i++ {
		if r, err := db.SelfServiceRestore("Con"+string(rune('1'+i)), since, common.CalcFriendCodeString(123462421+i, "VDEE"), ""); err != nil || !r.Success {
			t.Fatalf("setup %d: %+v %v", i, r, err)
		}
	}

	results := make([]SelfServiceRestoreResult, 2)
	errs := make([]error, 2)
	var wg sync.WaitGroup
	for i := uint32(0); i < 2; i++ {
		wg.Add(1)
		go func(i uint32) {
			defer wg.Done()
			results[i], errs[i] = db.SelfServiceRestore("Con"+string(rune('3'+i)), since, common.CalcFriendCodeString(123462423+i, "VDEE"), "")
		}(i)
	}
	wg.Wait()
	successes, reviews := 0, 0
	for i, r := range results {
		if errs[i] != nil {
			t.Fatal(errs[i])
		}
		switch {
		case r.Success:
			successes++
		case r.PendingReview && r.Reason == ReasonDeviceLimit:
			reviews++
		default:
			t.Fatalf("unexpected: %+v", r)
		}
	}
	if successes != 1 || reviews != 1 {
		t.Fatalf("want one restore and one review, got %+v", results)
	}
}

// The new_gsbrcd migration: old rows are backfilled from the users row on the same console (throwaway for
// rejected/undone rows, restored profile for a standing success), others keep it empty; re-running changes nothing; the
// per-console unique index is gone and the per-save one is there. A legacy success row with an empty one doesn't block another save
// of its console.
func TestRestoreRequestsGsbrcdBackfillPostgres(t *testing.T) {
	db := startRestoreTestDB(t)
	defer db.Close()
	f := &restoreTestFixture{t: t, db: &db}

	const (
		uidA, uidB, uidC = 7702431, 7702432, 7702433
		throwawayA       = 900002431 // rejected row's profile, still a throwaway
		restoredB        = 123462432 // success row's restored profile
		throwawayB       = 900002432
		otherConsolePID  = 900002433 // new_profile_id names a profile on another console: no backfill
		goneThrowaway    = 900002434 // no users row at all: no backfill
		freshB2          = 900002435 // another save of console B
	)
	f.users = append(f.users, uidA, uidB, uidC)
	f.clean()
	defer f.clean()

	f.user(throwawayA, uidA, "VDEE2431", "BackA")
	f.user(restoredB, uidB, "VDEE2432", "BackB")
	f.user(otherConsolePID, uidC, "VDEE2433", "BackC")

	insert := func(old, newPID uint32, uid uint64, status string) int64 {
		t.Helper()
		var id int64
		if err := db.pool.QueryRow(db.ctx, `INSERT INTO ffc_restore_requests (old_profile_id, new_profile_id, new_user_id, status)
			VALUES ($1, $2, $3, $4) RETURNING id`, old, newPID, int64(uid), status).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	idRejected := insert(0, throwawayA, uidA, "rejected")
	idSuccess := insert(restoredB, throwawayB, uidB, "success")
	idOther := insert(0, otherConsolePID, uidA, "rejected") // uidA's row naming uidC's profile
	idGone := insert(0, goneThrowaway, uidA, "rejected")

	gsbrcdOf := func(id int64) string {
		t.Helper()
		var g string
		if err := db.pool.QueryRow(db.ctx, `SELECT new_gsbrcd FROM ffc_restore_requests WHERE id = $1`, id).Scan(&g); err != nil {
			t.Fatal(err)
		}
		return g
	}
	want := map[int64]string{idRejected: "VDEE2431", idSuccess: "VDEE2432", idOther: "", idGone: ""}
	for run := 1; run <= 2; run++ {
		if err := db.CreateRestoreRequestsTable(); err != nil {
			t.Fatalf("migration run %d: %v", run, err)
		}
		for id, g := range want {
			if got := gsbrcdOf(id); got != g {
				t.Fatalf("run %d: row %d new_gsbrcd %q, want %q", run, id, got, g)
			}
		}
	}

	var oldIdx, newIdx bool
	if err := db.pool.QueryRow(db.ctx, `SELECT to_regclass('public.ffc_restore_requests_user_success_idx') IS NOT NULL,
		to_regclass('public.ffc_restore_requests_save_success_idx') IS NOT NULL`).Scan(&oldIdx, &newIdx); err != nil {
		t.Fatal(err)
	}
	if oldIdx || !newIdx {
		t.Fatalf("indexes: per-console %v (want gone), per-save %v (want there)", oldIdx, newIdx)
	}

	// A legacy success row left at '' (here forced back) counts only for its own save: console B's other save restores.
	if _, err := db.pool.Exec(db.ctx, `UPDATE ffc_restore_requests SET new_gsbrcd = '' WHERE id = $1`, idSuccess); err != nil {
		t.Fatal(err)
	}
	f.user(freshB2, uidB, "VDEE2435", "BackB2")
	since := time.Now().Add(-time.Hour)
	if r, err := db.SelfServiceRestore("BackB2", since, common.CalcFriendCodeString(123462435, "VDEE"), ""); err != nil || !r.Success {
		t.Fatalf("other save of a console with a legacy row: %+v %v", r, err)
	}
	if r, err := db.SelfServiceRestore("BackB", since, common.CalcFriendCodeString(123462436, "VDEE"), ""); err != nil || r.Reason != ReasonAlreadyRestoredSave {
		t.Fatalf("the legacy row's own save: %+v %v", r, err)
	}
}

// Batch 37 (red team "restore squatting"): a valid self-service restore of a friend code whose profile was active
// here in the last 30 days (a login as it, another console's save asking for it, or a restore to it) is not done
// automatically: it becomes a pending mod review (reason old_profile_recently_active). The candidate's own console
// asking for the id (the normal error-60000 case) and old activity do not count.
func TestSelfServiceRestoreRecentlyActivePostgres(t *testing.T) {
	db := startRestoreTestDB(t)
	defer db.Close()
	f := &restoreTestFixture{t: t, db: &db}
	const (
		console, other = 7703701, 7703702
		old1, old2     = 123463701, 123463702
		old3, old4     = 123463703, 123463704
	)
	f.users = append(f.users, console, other)
	f.clean()
	defer f.clean()
	events := func(q string, args ...any) {
		t.Helper()
		if _, err := db.pool.Exec(db.ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	cleanEvents := func() {
		db.pool.Exec(db.ctx, `DELETE FROM events WHERE event_data->>'profile_id' IN ('123463701','123463702','123463703','123463704')
			OR event_data->>'requested_profile_id' IN ('123463701','123463702','123463703','123463704')`) //nolint:errcheck
		db.pool.Exec(db.ctx, `DELETE FROM ffc_restore_requests WHERE old_profile_id IN (123463701,123463702,123463703,123463704)`) //nolint:errcheck
	}
	cleanEvents()
	defer cleanEvents()
	since := time.Now().Add(-time.Hour)

	// old1: logged in here 3 days ago (its profile has since moved away) -> review.
	events(`INSERT INTO events (event_type, event_data, event_time) VALUES ('logged_in', jsonb_build_object('profile_id', $1::bigint), LOCALTIMESTAMP - interval '3 days')`, old1)
	f.user(900003701, console, "VDEE3701", "Squat1")
	r, err := db.SelfServiceRestore("Squat1", since, common.CalcFriendCodeString(old1, "VDEE"), "")
	if err != nil || r.Success || !r.PendingReview || r.Reason != ReasonRecentlyActive {
		t.Fatalf("recently logged-in code: %+v %v", r, err)
	}
	if got := f.pidOf(console, "VDEE3701"); got != 900003701 {
		t.Fatal("moved before review", got)
	}

	// old2: ANOTHER console's save asked for it yesterday (its owner hitting 60000) -> review.
	events(`INSERT INTO events (event_type, event_data, event_time) VALUES ('ffc_profile_id_mismatch',
		jsonb_build_object('requested_profile_id', $1::bigint, 'user_id', $2::bigint, 'reason', 'in_use'), LOCALTIMESTAMP - interval '1 day')`, old2, other)
	f.user(900003702, console, "VDEE3702", "Squat2")
	if r, err := db.SelfServiceRestore("Squat2", since, common.CalcFriendCodeString(old2, "VDEE"), ""); err != nil || !r.PendingReview || r.Reason != ReasonRecentlyActive {
		t.Fatalf("another console asking for the code: %+v %v", r, err)
	}

	// old3: only the candidate's own console asked for it, and a login 40 days ago -> restored as before.
	events(`INSERT INTO events (event_type, event_data, event_time) VALUES ('ffc_profile_id_mismatch',
		jsonb_build_object('requested_profile_id', $1::bigint, 'user_id', $2::bigint, 'reason', 'in_use'), LOCALTIMESTAMP - interval '1 hour')`, old3, console)
	events(`INSERT INTO events (event_type, event_data, event_time) VALUES ('logged_in', jsonb_build_object('profile_id', $1::bigint), LOCALTIMESTAMP - interval '40 days')`, old3)
	f.user(900003703, console, "VDEE3703", "Owner3")
	if r, err := db.SelfServiceRestore("Owner3", since, common.CalcFriendCodeString(old3, "VDEE"), ""); err != nil || !r.Success || r.OldProfileID != old3 {
		t.Fatalf("own console only: %+v %v", r, err)
	}

	// old4: an earlier restore to it this month (since undone) -> review.
	events(`INSERT INTO ffc_restore_requests (old_profile_id, new_profile_id, new_user_id, status, reason, ip, ingame_name, friend_code, new_gsbrcd, undone)
		VALUES ($1, 900003799, $2, 'success', '', '', 'x', 'x', 'VDEE3799', true)`, old4, other)
	f.user(900003704, console, "VDEE3704", "Squat4")
	if r, err := db.SelfServiceRestore("Squat4", since, common.CalcFriendCodeString(old4, "VDEE"), ""); err != nil || !r.PendingReview || r.Reason != ReasonRecentlyActive {
		t.Fatalf("restored to recently: %+v %v", r, err)
	}
}

// Batch 37 (C2b, owner): several fresh profiles under the typed name, exactly one of them logged in to GPCM: the
// restore goes to that save (all the single-candidate checks still apply). Two online, or none: the review as before;
// none online is flagged so the page can say "go online with your new save and submit again".
func TestSelfServiceRestorePicksTheOnlineCandidatePostgres(t *testing.T) {
	db := startRestoreTestDB(t)
	defer db.Close()
	f := &restoreTestFixture{t: t, db: &db}
	const c1, c2, c3 = 7703711, 7703712, 7703713
	f.users = append(f.users, c1, c2, c3)
	f.clean()
	defer f.clean()
	defer db.pool.Exec(db.ctx, `DELETE FROM ffc_restore_requests WHERE old_profile_id IN (123463711, 123463712, 123463713)`) //nolint:errcheck
	old := ProfileOnline
	defer func() { ProfileOnline = old }()
	online := map[uint32]bool{}
	ProfileOnline = func(pid uint32) bool { return online[pid] }
	since := time.Now().Add(-time.Hour)

	// Three saves named "Retry1" (one player making a new save each try); the newest is online.
	f.user(900003711, c1, "VDEE3711", "Retry1")
	f.user(900003712, c1, "VDEE3712", "Retry1")
	f.user(900003713, c1, "VDEE3713", "Retry1")
	online[900003713] = true
	r, err := db.SelfServiceRestore("Retry1", since, common.CalcFriendCodeString(123463711, "VDEE"), "")
	if err != nil || !r.Success || r.NewProfileID != 900003713 || r.OldProfileID != 123463711 {
		t.Fatalf("3 candidates, 1 online: %+v %v", r, err)
	}
	if got := f.pidOf(c1, "VDEE3713"); got != 123463711 {
		t.Fatal("the online save was not restored", got)
	}

	// Two online (two consoles): review, not flagged as "go online".
	f.user(900003714, c2, "VDEE3714", "Retry2")
	f.user(900003715, c3, "VDEE3715", "Retry2")
	online[900003714], online[900003715] = true, true
	r, err = db.SelfServiceRestore("Retry2", since, common.CalcFriendCodeString(123463712, "VDEE"), "")
	if err != nil || r.Success || !r.PendingReview || r.Reason != "ambiguous_profile" || r.NoCandidateOnline {
		t.Fatalf("2 online: %+v %v", r, err)
	}

	// None online: review, flagged.
	f.user(900003716, c2, "VDEE3716", "Retry3")
	f.user(900003717, c3, "VDEE3717", "Retry3")
	r, err = db.SelfServiceRestore("Retry3", since, common.CalcFriendCodeString(123463713, "VDEE"), "")
	if err != nil || r.Success || !r.PendingReview || r.Reason != "ambiguous_profile" || !r.NoCandidateOnline {
		t.Fatalf("0 online: %+v %v", r, err)
	}
}

// Batch 96: a fresh profile that has already searched, battled or played goes to a mod review and is not moved; a
// login that never got any further is restored as before. A mod can still approve the review.
func TestSelfServiceRestoreAlreadyPlayingPostgres(t *testing.T) {
	db := startRestoreTestDB(t)
	defer db.Close()
	f := &restoreTestFixture{t: t, db: &db}
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.pool.Exec(db.ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	const first = 900009600
	clean := func() {
		f.clean()
		exec(`DELETE FROM ffc_searches WHERE profile_id BETWEEN $1 AND $1 + 9`, first)
		exec(`DELETE FROM ffc_battles WHERE host_pid BETWEEN $1 AND $1 + 9 OR guest_pid BETWEEN $1 AND $1 + 9`, first)
		exec(`DELETE FROM ffc_playtime_daily WHERE profile_id BETWEEN $1 AND $1 + 9`, first)
		exec(`DELETE FROM ffc_playtime_daily WHERE profile_id BETWEEN $1 AND $1 + 9`, 123469600) // it follows the restore
	}
	f.users = append(f.users, 7709600, 7709601, 7709602, 7709603, 7709604)
	clean()
	defer clean()
	since := time.Now().Add(-time.Hour)
	for i, tc := range []struct {
		name, row string
		review    bool
	}{
		{"Fresh96", `INSERT INTO ffc_playtime_daily (profile_id, day) VALUES ($1, now()::date)`, false}, // connected, never active
		{"Search96", `INSERT INTO ffc_searches (profile_id, started_at, ended_at, outcome) VALUES ($1, now(), now(), 'timeout')`, true},
		{"Host96", `INSERT INTO ffc_battles (host_pid, guest_pid, mtype, reserved_at) VALUES ($1, 1, 0, now())`, true},
		{"Guest96", `INSERT INTO ffc_battles (host_pid, guest_pid, mtype, reserved_at) VALUES (1, $1, 0, now())`, true},
		{"Play96", `INSERT INTO ffc_playtime_daily (profile_id, day, active_s) VALUES ($1, now()::date, 60)`, true},
	} {
		pid, uid, gsbrcd, old := uint32(first+i), uint64(7709600+i), "VDEE960"+string(rune('0'+i)), uint32(123469600+i)
		f.user(pid, uid, gsbrcd, tc.name)
		exec(tc.row, int64(pid))
		r, err := db.SelfServiceRestore(tc.name, since, common.CalcFriendCodeString(old, "VDEE"), "")
		if err != nil {
			t.Fatal(tc.name, err)
		}
		if tc.review && (r.Success || !r.PendingReview || r.Reason != ReasonAlreadyPlaying || f.pidOf(uid, gsbrcd) != pid) {
			t.Errorf("%s: %+v, want a review and the profile left alone", tc.name, r)
		}
		if !tc.review && (!r.Success || f.pidOf(uid, gsbrcd) != old) {
			t.Errorf("%s: %+v, want it restored", tc.name, r)
		}
	}
}
