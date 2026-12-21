package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Batch 89: import-battle-results arguments: files and/or -dir; nothing given is a usage error, an empty dir is a no-op.
func TestImportBattleResultsArgs(t *testing.T) {
	dir := t.TempDir()
	for _, n := range []string{"b.summary.json", "a.summary.json", "a.jsonl"} {
		_ = os.WriteFile(filepath.Join(dir, n), []byte("{}"), 0o600)
	}
	var out bytes.Buffer
	if _, code := importBattleResultsArgs(nil, &out); code != 2 || !strings.Contains(out.String(), "usage") {
		t.Fatal(code, out.String())
	}
	paths, code := importBattleResultsArgs([]string{"-dir", dir, "x.summary.json"}, &out)
	if code != -1 || len(paths) != 3 || filepath.Base(paths[0]) != "a.summary.json" || filepath.Base(paths[1]) != "b.summary.json" || paths[2] != "x.summary.json" {
		t.Fatal(paths, code)
	}
	if _, code := importBattleResultsArgs([]string{"-dir", t.TempDir()}, &out); code != 0 {
		t.Fatal("empty dir:", code)
	}
	if _, code := importBattleResultsArgs([]string{"-bogus"}, &out); code != 2 {
		t.Fatal("bad flag:", code)
	}
}
