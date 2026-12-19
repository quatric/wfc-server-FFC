package relay

import (
	"testing"
	"time"

	"wwfc/relay/xplay"
)

// Batch 76: after 3 relayed matches in a row fail to connect, same-region relaying pauses; it comes back by itself.
func TestSafetySwitch(t *testing.T) {
	r := NewRelay("")
	now := time.Now()
	if !r.SameRegionAllowed() {
		t.Fatal("paused at start")
	}
	// A retry of the same match replaces the first registration: that is not a failure.
	r.ExpectPair(1, xplay.US, 2, xplay.US)
	r.ExpectPair(1, xplay.US, 2, xplay.US)
	r.ExpectPair(3, xplay.US, 4, xplay.US)
	r.tick(now.Add(connectGrace + time.Second))
	if r.fails != 2 || !r.SameRegionAllowed() {
		t.Fatalf("fails %d (want 2: the superseded one does not count)", r.fails)
	}
	// A match that connects resets the count.
	r.ExpectPair(5, xplay.US, 6, xplay.US)
	for p := range r.active {
		if p.pidA == 5 {
			p.rec.message(0, true, 1, []byte{1}, now)
			p.rec.message(1, true, 1, []byte{1}, now)
		}
	}
	r.tick(now)
	if r.fails != 0 {
		t.Fatalf("success did not reset: %d", r.fails)
	}
	for i := uint32(10); i < 16; i += 2 {
		r.ExpectPair(i, xplay.JP, i+1, xplay.JP)
	}
	r.tick(now.Add(connectGrace + time.Second))
	if r.SameRegionAllowed() {
		t.Fatal("3 failures in a row did not pause same-region relaying")
	}
	r.mu.Lock()
	r.pauseUntil = time.Now().Add(-time.Second) // pause over
	r.mu.Unlock()
	if !r.SameRegionAllowed() {
		t.Fatal("did not come back after the pause")
	}
}
