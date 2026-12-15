package main

import (
	"os"
	"path/filepath"
	"testing"
)

// Batch 37 (deploy markers): backend_started carries the running commit and, once, the reason ops left in
// state/start_reason (cleaned to printable ASCII, cut, then the file is removed so a crash restart has none).
func TestBackendStartedData(t *testing.T) {
	p := filepath.Join(t.TempDir(), "start_reason")
	data := backendStartedData(p)
	if c, ok := data["commit"].(string); !ok || c == "" {
		t.Fatalf("no commit: %v", data)
	}
	if _, ok := data["reason"]; ok {
		t.Fatalf("reason without a file: %v", data)
	}
	long := "batch 37 install\n\x1b[31mred\x1b[0m " + string(make([]byte, 0)) + "é"
	for len(long) < 300 {
		long += "x"
	}
	if err := os.WriteFile(p, []byte(long), 0o600); err != nil {
		t.Fatal(err)
	}
	data = backendStartedData(p)
	r, _ := data["reason"].(string)
	if len(r) != startReasonMaxLen || r[:22] != "batch 37 install [31mr" {
		t.Fatalf("reason %q", r)
	}
	if _, err := os.Stat(p); !os.IsNotExist(err) {
		t.Fatal("start_reason not removed")
	}
	if _, ok := backendStartedData(p)["reason"]; ok {
		t.Fatal("reason reused on the next start")
	}
}
