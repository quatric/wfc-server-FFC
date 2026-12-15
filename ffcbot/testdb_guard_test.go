package main

import (
	"fmt"
	"net"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
)

// The database tests DELETE whole tables in the database FFCBOT_TEST_PG names. testPGURL is the only way they
// get that URL, and it refuses (t.Fatal) any database that does not look like a throwaway one, so a slip such as
// FFCBOT_TEST_PG=<the live bot's URL> fails loudly instead of wiping the live tables.

// testPGURL returns FFCBOT_TEST_PG, skips the test when it is unset, and fails it when the URL is not a
// throwaway database (see checkThrowawayPG).
func testPGURL(t *testing.T) string {
	t.Helper()
	u := strings.TrimSpace(os.Getenv("FFCBOT_TEST_PG"))
	if u == "" {
		t.Skip("FFCBOT_TEST_PG not set")
	}
	if err := checkThrowawayPG(u); err != nil {
		t.Fatalf("REFUSING TO RUN: FFCBOT_TEST_PG does not look like a throwaway database and these tests DELETE "+
			"whole tables: %v", err)
	}
	return u
}

// checkThrowawayPG accepts a Postgres URL (or keyword/value DSN) only when every host it may connect to
//   - is not on port 5432 (the live cluster's port; the default port counts), and
//   - is a unix-socket directory (starts with "/") or a loopback address, or the database name contains "test".
//
// The URL is parsed the way pgx will connect, so PGHOST/PGPORT/PGDATABASE defaults and fallback hosts count.
func checkThrowawayPG(dsn string) error {
	cfg, err := pgconn.ParseConfig(dsn)
	if err != nil {
		return fmt.Errorf("cannot parse it: %v", err)
	}
	type hp struct {
		host string
		port uint16
	}
	hosts := []hp{{cfg.Host, cfg.Port}}
	for _, fb := range cfg.Fallbacks {
		hosts = append(hosts, hp{fb.Host, fb.Port})
	}
	testDB := strings.Contains(strings.ToLower(cfg.Database), "test")
	for _, h := range hosts {
		if h.port == 5432 {
			return fmt.Errorf("host %q uses port 5432 (database %q); use a throwaway Postgres on another port",
				h.host, cfg.Database)
		}
		if testDB || strings.HasPrefix(h.host, "/") || isLoopbackHost(h.host) {
			continue
		}
		return fmt.Errorf("host %q is neither a unix socket nor loopback and database %q has no \"test\" in its name",
			h.host, cfg.Database)
	}
	return nil
}

func isLoopbackHost(h string) bool {
	if strings.EqualFold(h, "localhost") {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}

func TestThrowawayPGGuard(t *testing.T) {
	for _, k := range []string{"PGHOST", "PGPORT", "PGDATABASE", "PGUSER", "PGSERVICE", "PGSERVICEFILE"} {
		t.Setenv(k, "")
	}
	for _, c := range []struct {
		dsn string
		ok  bool
	}{
		// The local setups in use: a scratch unix socket on a high port, db "postgres" or "ffcbot".
		{"postgres://t@/postgres?host=/home/ops/batch41/pg&port=55580", true},
		{"postgres://wwfc@127.0.0.1:55570/ffcbot?sslmode=disable", true},
		{"postgres://wwfc@[::1]:55570/ffcbot", true},
		{"host=/tmp/pgsock port=55580 dbname=postgres user=t", true},
		{"postgres://u@db.example.com:5433/ffcbot_test", true},
		// Port 5432, explicit or default, is always refused.
		{"postgres://ffcbot@127.0.0.1:5432/ffcbot", false},
		{"postgres://ffcbot@localhost/ffcbot", false},
		{"postgres://u@127.0.0.1:5432/ffcbot_test", false},
		{"postgres://t@/postgres?host=/var/run/postgresql", false},
		{"host=/tmp/pgsock dbname=postgres", false},
		{"postgres://u@127.0.0.1:55580,127.0.0.1:5432/x", false},
		// A remote host needs "test" in the database name.
		{"postgres://u@db.example.com:5433/ffcbot", false},
		{"postgres://u@10.0.0.5:55580/postgres", false},
		// Unparsable.
		{"postgres://u@127.0.0.1:notaport/x", false},
	} {
		err := checkThrowawayPG(c.dsn)
		if (err == nil) != c.ok {
			t.Errorf("checkThrowawayPG(%q) = %v, want ok=%v", c.dsn, err, c.ok)
		}
	}
	// PGPORT counts when the URL names no port.
	t.Setenv("PGPORT", "5432")
	if checkThrowawayPG("postgres://t@/postgres?host=/tmp/pgsock") == nil {
		t.Error("PGPORT=5432 accepted")
	}
	t.Setenv("PGPORT", "55580")
	if err := checkThrowawayPG("postgres://t@/postgres?host=/tmp/pgsock"); err != nil {
		t.Error("PGPORT=55580 refused:", err)
	}
}
