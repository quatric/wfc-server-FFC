package ffcmatch

import (
	"os"
	"testing"
	"time"
)

// Batch 102: a mistake in the settings file keeps the settings and is reported once per change of the file.
func TestBadConfigReportedOnce(t *testing.T) {
	n, old := 0, logConfigError
	logConfigError = func(error) { n++ }
	t.Cleanup(func() { logConfigError = old })
	loadFile(t, `{"rank_window": 7}`)
	read := func() Config {
		mu.Lock()
		cfgCheck = time.Time{}
		mu.Unlock()
		return GetConfig()
	}
	at := time.Now()
	write := func(s string) {
		at = at.Add(time.Minute)
		if err := os.WriteFile(ConfigPath, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(ConfigPath, at, at); err != nil {
			t.Fatal(err)
		}
	}
	write(`{"rank_window": 9,}`)
	for i := 0; i < 3; i++ {
		if c := read(); c.RankWindow != 7 || n != 1 {
			t.Fatalf("window %d, reported %d times", c.RankWindow, n)
		}
	}
	write(`{"rank_window": "9"}`)
	if c := read(); c.RankWindow != 7 || n != 2 {
		t.Fatalf("window %d, reported %d times", c.RankWindow, n)
	}
	write(`{"rank_window": 9}`)
	if c := read(); c.RankWindow != 9 || n != 2 {
		t.Fatalf("window %d, reported %d times", c.RankWindow, n)
	}
}
