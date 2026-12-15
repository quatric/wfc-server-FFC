package database

import (
	"fmt"
	"net"
	"os"
	"testing"

	"wwfc/common"
)

// TestMain brings a database with only schema.sql loaded up to the current schema before any test runs, as wwfc
// does at startup (gpcm runs UpdateTables, nas creates match_results). Several live tests (FFC_TEST_PG=1) insert
// columns that only the migration adds (users.created_at, last_ingamesn, ...); they passed only when another test
// had run UpdateTables earlier in the same run, so the order of tests (-shuffle) decided whether they failed.
func TestMain(m *testing.M) {
	if os.Getenv("FFC_TEST_PG") == "1" {
		addr := os.Getenv("FFC_TEST_PG_ADDR")
		if _, _, err := net.SplitHostPort(addr); err != nil {
			fmt.Fprintf(os.Stderr, "FFC_TEST_PG=1 needs FFC_TEST_PG_ADDR=host:port of a throwaway Postgres (got %q)\n", addr)
			os.Exit(2)
		}
		db := Start(common.Config{Username: "wwfc", Password: "CHANGEME", DatabaseAddress: addr, DatabaseName: "wwfc"})
		db.UpdateTables()
		if err := db.CreateMatchResultsTable(); err != nil {
			fmt.Fprintln(os.Stderr, "CreateMatchResultsTable:", err)
			os.Exit(2)
		}
		db.Close()
	}
	os.Exit(m.Run())
}
