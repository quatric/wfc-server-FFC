package main

import (
	"strings"
	"testing"
)

// Batch 38 (owner-approved, 2026-12-15). Database tests (…Postgres) need FFCBOT_TEST_PG.

func TestBatch38DataPolicy(t *testing.T) {
	p := DataPolicyText()
	for _, want := range []string{"**Usage stats** (commands", "board/tournament steps", "online/hour", "never by whom"} {
		if !strings.Contains(p, want) {
			t.Fatal(want, p)
		}
	}
}
