package natneg

import (
	"testing"
	"time"

	"wwfc/ffcmatch"
)

// Batch 77: A/B assignment of same-region battles.
func TestABArm(t *testing.T) {
	if abArm(false, 50, 0) != "direct_paused" {
		t.Fatal("safety switch paused must go direct")
	}
	if abArm(true, 100, 99) != "relay" {
		t.Fatal("100% must always relay")
	}
	if abArm(true, 50, 49) != "relay" || abArm(true, 50, 50) != "direct" {
		t.Fatal("50% split boundary")
	}
	relay := 0
	for roll := 0; roll < 100; roll++ {
		if abArm(true, 30, roll) == "relay" {
			relay++
		}
	}
	if relay != 30 {
		t.Fatalf("30%% share relayed %d of 100 rolls", relay)
	}
	for i := 0; i < 1000; i++ {
		if r := abRoll(); r < 0 || r > 99 {
			t.Fatal(r)
		}
	}
}

func TestRelayAllShare(t *testing.T) {
	for in, want := range map[int]int{0: 100, -5: 100, 100: 100, 250: 100, 50: 50, 1: 1, 99: 99} {
		if got := (ffcmatch.Config{RelayAllPercent: in}).RelayAllShare(); got != want {
			t.Fatalf("%d -> %d, want %d", in, got, want)
		}
	}
}

// Builder review: a pair keeps its group across re-runs and retries, is logged once, and is re-decided only
// after the hold expires.
func TestABArmSticksPerPair(t *testing.T) {
	abMu.Lock()
	abByPair = map[[2]uint32]abEntry{} // fresh: the map is package state (fails with -count=2 otherwise; builder nit)
	abMu.Unlock()
	now := time.Now()
	n := 0
	decide := func() string { n++; return []string{"direct", "relay"}[n%2] }
	arm, fresh := abArmForPair(900001, 900002, now, decide)
	if !fresh || arm != "relay" {
		t.Fatalf("first: %s %v", arm, fresh)
	}
	for i := 0; i < 5; i++ { // re-runs and retries, either order of the pair
		if got, f := abArmForPair(900002, 900001, now.Add(time.Duration(i)*time.Minute), decide); got != arm || f {
			t.Fatalf("re-run %d changed group: %s %v", i, got, f)
		}
	}
	if n != 1 {
		t.Fatalf("decided %d times", n)
	}
	if _, f := abArmForPair(900001, 900002, now.Add(4*time.Minute+abStick+time.Second), decide); !f {
		t.Fatal("not re-decided after the hold expired")
	}
}
