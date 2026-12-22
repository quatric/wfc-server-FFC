package relay

import (
	"testing"
	"time"

	"wwfc/relay/xplay"
)

func resetFallback() {
	fallbackMu.Lock()
	fallbackUntil = map[[2]uint32]time.Time{}
	fallbackWhy = map[[2]uint32]string{}
	fallbackMu.Unlock()
}

// Batch 79: a marked pair goes direct in either order until the mark expires.
func TestMarkDirect(t *testing.T) {
	resetFallback()
	t.Cleanup(resetFallback)
	if DirectFallback(1, 2) {
		t.Fatal("unmarked pair falls back")
	}
	MarkDirect(2, 1, "test")
	if !DirectFallback(1, 2) || !DirectFallback(2, 1) {
		t.Fatal("marked pair does not fall back")
	}
	fallbackMu.Lock()
	fallbackUntil[pairKey(1, 2)] = time.Now().Add(-time.Second)
	fallbackMu.Unlock()
	if DirectFallback(1, 2) {
		t.Fatal("expired mark still applies")
	}
	MarkDirect(0, 5, "bad")
	MarkDirect(5, 5, "bad")
	if DirectFallback(0, 5) || DirectFallback(5, 5) {
		t.Fatal("invalid pair marked")
	}
}

// A same-region relayed match whose GT2 connection is not up in time sends the pair direct; a cross-region one
// never does, and one that connected does not.
func TestCheckGTUp(t *testing.T) {
	resetFallback()
	t.Cleanup(resetFallback)
	r := NewRelay("")
	r.ExpectPair(10, xplay.US, 11, xplay.US)
	r.ExpectPair(20, xplay.US, 21, xplay.JP)
	r.ExpectPair(30, xplay.JP, 31, xplay.JP)
	for p := range r.active {
		if p.pidA == 30 { // this one connected and talked
			p.rec.message(0, true, 1, []byte{1}, time.Now())
			p.rec.message(1, true, 1, []byte{1}, time.Now())
		}
	}
	r.tick(time.Now().Add(fallbackGTWait + time.Second))
	deadline := time.Now().Add(time.Second)
	for !DirectFallback(10, 11) && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if !DirectFallback(10, 11) {
		t.Fatal("same-region pair not sent direct after the connection failed to come up")
	}
	time.Sleep(50 * time.Millisecond)
	if DirectFallback(20, 21) {
		t.Fatal("cross-region pair sent direct (it would crash)")
	}
	if DirectFallback(30, 31) {
		t.Fatal("a match that connected was sent direct")
	}
}
