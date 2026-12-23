package database

import (
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

// DST audit 2026-12-15: wwfc's sessions are pinned to UTC (pinSessionUTC), independent of the server's TimeZone.
func TestPinSessionUTC(t *testing.T) {
	c, err := pgxpool.ParseConfig("postgres://u:p@127.0.0.1/db")
	if err != nil {
		t.Fatal(err)
	}
	Bounds{Statement: 1}.apply(c)
	pinSessionUTC(c)
	if got := c.ConnConfig.RuntimeParams["timezone"]; got != "UTC" {
		t.Fatalf("timezone %q", got)
	}
	if c.ConnConfig.RuntimeParams["statement_timeout"] == "" {
		t.Fatal("bounds lost")
	}
}
