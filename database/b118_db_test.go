package database

import (
	"testing"
	"time"
)

func TestConsoleChecksPostgres(t *testing.T) {
	db := startRestoreTestDB(t)
	defer db.Close()
	if err := db.CreateConsoleChecksTable(); err != nil {
		t.Fatal(err)
	}
	const user = 7711801
	clean := func() { _, _ = db.pool.Exec(db.ctx, `DELETE FROM ffc_console_checks WHERE user_id = $1`, user) }
	clean()
	defer clean()
	at := time.Now().UTC().Truncate(time.Second)
	for i, c := range []struct {
		value string
		same  bool
	}{{"aaaa", true}, {"aaaa", true}, {"bbbb", false}, {"bbbb", false}, {"aaaa", true}} {
		same, err := db.NoteConsoleLogin(user, []byte(c.value), "melonDS", at.Add(time.Duration(i)*time.Minute))
		if err != nil || same != c.same {
			t.Fatalf("login %d: %v %v", i, same, err)
		}
	}
	var same, other int
	var value []byte
	var first, last, lastOther time.Time
	if err := db.pool.QueryRow(db.ctx, `SELECT check_value, same_logins, other_logins, first_seen, last_seen, last_other FROM ffc_console_checks WHERE user_id = $1`,
		user).Scan(&value, &same, &other, &first, &last, &lastOther); err != nil {
		t.Fatal(err)
	}
	if string(value) != "aaaa" || same != 3 || other != 2 || !first.Equal(at) || !last.Equal(at.Add(4*time.Minute)) || !lastOther.Equal(at.Add(3*time.Minute)) {
		t.Fatalf("%q %d %d %v %v %v", value, same, other, first, last, lastOther)
	}
	if _, err := db.PurgeConsoleChecks(30); err != nil {
		t.Fatal(err)
	}
	var n int
	count := func() int {
		_ = db.pool.QueryRow(db.ctx, `SELECT count(*) FROM ffc_console_checks WHERE user_id = $1`, user).Scan(&n)
		return n
	}
	if count() != 1 {
		t.Fatal("a recent row was purged")
	}
	_, _ = db.pool.Exec(db.ctx, `UPDATE ffc_console_checks SET last_seen = now() - interval '40 days' WHERE user_id = $1`, user)
	if k, err := db.PurgeConsoleChecks(30); err != nil || k < 1 || count() != 0 {
		t.Fatalf("purge: %d %v, %d left", k, err, n)
	}

	// A player's deletion request, by profile id: that console's row only.
	const pid, other2 = 771180101, 7711802
	cleanUsers := func() {
		_, _ = db.pool.Exec(db.ctx, `DELETE FROM users WHERE profile_id = $1`, pid)
		_, _ = db.pool.Exec(db.ctx, `DELETE FROM ffc_console_checks WHERE user_id = $1`, other2)
	}
	cleanUsers()
	defer cleanUsers()
	if _, err := db.pool.Exec(db.ctx, `INSERT INTO users (profile_id, user_id, gsbrcd, password, email, unique_nick, firstname, lastname) VALUES ($1, $2, 'VDEEtest118', '', '', 'b118', '', '')`, pid, user); err != nil {
		t.Fatal(err)
	}
	for _, u := range []uint64{user, other2} {
		if _, err := db.NoteConsoleLogin(u, []byte("aaaa"), "", at); err != nil {
			t.Fatal(err)
		}
	}
	if k, err := db.DeleteConsoleCheck(pid); err != nil || k != 1 || count() != 0 {
		t.Fatalf("delete: %d %v, %d left", k, err, n)
	}
	if k, err := db.DeleteConsoleCheck(pid); err != nil || k != 0 {
		t.Fatalf("delete again: %d %v", k, err)
	}
	if err := db.pool.QueryRow(db.ctx, `SELECT count(*) FROM ffc_console_checks WHERE user_id = $1`, other2).Scan(&n); err != nil || n != 1 {
		t.Fatalf("another console's row: %d %v", n, err)
	}
}
