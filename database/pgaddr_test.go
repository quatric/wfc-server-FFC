package database

import (
	"net"
	"os"
	"testing"
)

// testPGAddr: host:port of the throwaway Postgres the live tests (FFC_TEST_PG=1) use, from FFC_TEST_PG_ADDR. There is
// no default: an address without a port would go to PGPORT or 5432, which on the production host is the live database.
func testPGAddr(t testing.TB) string {
	t.Helper()
	addr := os.Getenv("FFC_TEST_PG_ADDR")
	if _, port, err := net.SplitHostPort(addr); err != nil || port == "" {
		t.Fatalf("FFC_TEST_PG=1 needs FFC_TEST_PG_ADDR=host:port of a throwaway Postgres (got %q)", addr)
	}
	return addr
}
