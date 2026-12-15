package api

import (
	"context"
	"testing"
	"wwfc/database"

	"github.com/jackc/pgx/v4"
)

// Profile ids of the api live tests' own match rows (900000800-899: no other test uses this range).
const (
	fixPidA, fixPidB         = 900000801, 900000802 // one confirmed vanilla match, B won
	fixMismatchA, fixMisMatB = 900000803, 900000804 // a contradicting pair: mismatch
)

// seedFFCMatches gives the live handler tests (TestFFCHandlersPostgres, TestFFCDashboardPostgres) their own rows:
// one confirmed match and one mismatch, written through StoreMatchReport within the last hour. Before, the tests
// read rows the database package's live tests had left behind, and failed on a database with only schema.sql.
func seedFFCMatches(t *testing.T, db *database.Connection) {
	t.Helper()
	if err := db.CreateMatchResultsTable(); err != nil {
		t.Fatal(err)
	}
	clear := func() {
		c, err := pgx.Connect(context.Background(), "postgres://wwfc:CHANGEME@"+testPGAddr(t)+"/wwfc")
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close(context.Background())
		if _, err := c.Exec(context.Background(), `DELETE FROM match_results WHERE pid_a >= 900000800 AND pid_a < 900000900`); err != nil {
			t.Fatal(err)
		}
	}
	clear()
	t.Cleanup(clear)
	team := []byte(`[{"slot":0,"creature":102,"rank_index":2},{"slot":1,"creature":53,"rank_index":19}]`)
	r := database.MatchReport{PidA: fixPidA, PidB: fixPidB, WinnerPid: fixPidB, NameA: "Dina", NameB: "Rex",
		TeamA: team, TeamB: team, ReporterIsA: true, Raw: []byte{1}}
	if _, st, err := db.StoreMatchReport(r); err != nil || st != "single" {
		t.Fatal(st, err)
	}
	r.ReporterIsA, r.Raw = false, []byte{2}
	if _, st, err := db.StoreMatchReport(r); err != nil || st != "confirmed" {
		t.Fatal(st, err)
	}
	m := database.MatchReport{PidA: fixMismatchA, PidB: fixMisMatB, WinnerPid: fixMismatchA, NameA: "Liar", NameB: "Honest",
		TeamA: team, TeamB: team, ReporterIsA: true, Raw: []byte{3}}
	if _, _, err := db.StoreMatchReport(m); err != nil {
		t.Fatal(err)
	}
	m.ReporterIsA, m.Raw, m.WinnerPid = false, []byte{4}, fixMisMatB
	if _, st, err := db.StoreMatchReport(m); err != nil || st != "mismatch" {
		t.Fatal(st, err)
	}
}
