package natneg

import (
	"testing"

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
