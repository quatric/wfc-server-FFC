package main

import (
	"bytes"
	"log"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Batch 36 (red team): a panic in one run of a background loop (one bad row) is logged with its stack and the loop
// runs on; before, it crashed the whole bot (and systemd restarted it into the same row).
func TestLoopRecoversFromPanic(t *testing.T) {
	var buf syncBuffer
	old := log.Writer()
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(old) })
	var runs atomic.Int32
	again := make(chan struct{})
	b := &Bot{}
	go b.loop(5*time.Millisecond, func() {
		switch runs.Add(1) {
		case 1:
			var m map[string]*Match
			_ = m["x"].ID // a nil row
		case 2:
			close(again)
		}
	})
	select {
	case <-again:
	case <-time.After(5 * time.Second):
		t.Fatal("the loop stopped after a panic")
	}
	if out := buf.String(); !strings.Contains(out, "panic in ") || !strings.Contains(out, "recovered, the bot runs on") || !strings.Contains(out, "goroutine") {
		t.Fatal(out)
	}
	if funcName(b.pollBattles) != "pollBattles" {
		t.Fatal(funcName(b.pollBattles))
	}
}

// syncBuffer: a bytes.Buffer safe for the logger and the test at once.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}
func (s *syncBuffer) String() string { s.mu.Lock(); defer s.mu.Unlock(); return s.b.String() }
