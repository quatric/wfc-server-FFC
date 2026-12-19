package ffcmatch

import "testing"

func TestCrossRegionCodes(t *testing.T) {
	if !CrossRegionCodes("VDEE", "VDEJ") || !CrossRegionCodes("VDEJ", "VDEE") {
		t.Fatal("US vs JP is cross-region")
	}
	for _, p := range [][2]string{{"VDEE", "VDEE"}, {"VDEJ", "VDEJ"}, {"VDEE", "RMCE"}, {"VDEE", ""}, {"", ""}} {
		if CrossRegionCodes(p[0], p[1]) {
			t.Fatalf("not cross-region: %v", p)
		}
	}
}

func TestRelayWantedGate(t *testing.T) {
	old := GetConfig()
	defer SetConfigForTest(old)
	off := old
	off.RelayCrossRegion = false
	SetConfigForTest(off)
	if RelayWanted("VDEE", "VDEJ") {
		t.Fatal("off by default")
	}
	on := off
	on.RelayCrossRegion = true
	SetConfigForTest(on)
	if !RelayWanted("VDEE", "VDEJ") {
		t.Fatal("on when enabled and cross-region")
	}
	if RelayWanted("VDEE", "VDEE") {
		t.Fatal("same region never relays")
	}
}

func TestRelayAllowedForPair(t *testing.T) {
	old := GetConfig()
	defer SetConfigForTest(old)

	on := old
	on.RelayCrossRegion = true
	on.RelayTestProfiles = nil
	SetConfigForTest(on)
	if !RelayAllowedForPair("VDEE", "VDEJ", 100, 200) {
		t.Fatal("empty allowlist: every cross-region pair relays")
	}
	if RelayAllowedForPair("VDEE", "VDEE", 100, 200) {
		t.Fatal("same region never relays")
	}

	// With an allowlist, only pairs whose BOTH ids are listed relay.
	restricted := on
	restricted.RelayTestProfiles = []uint32{100, 200}
	SetConfigForTest(restricted)
	if !RelayAllowedForPair("VDEE", "VDEJ", 100, 200) {
		t.Fatal("both ids listed: should relay")
	}
	// Batch 78: a cross-region pair relays even when not listed (direct, it would crash); the list scopes
	// same-region relaying only.
	if !RelayAllowedForPair("VDEE", "VDEJ", 100, 999) || !RelayAllowedForPair("VDEE", "VDEJ", 1, 2) {
		t.Fatal("cross-region pair not relayed under a test list")
	}
	allOn := restricted
	allOn.RelayAll = true
	SetConfigForTest(allOn)
	if !RelayAllowedForPair("VDEE", "VDEE", 100, 200) || RelayAllowedForPair("VDEE", "VDEE", 100, 999) {
		t.Fatal("test list must scope same-region relaying")
	}
	SetConfigForTest(restricted)

	off := restricted
	off.RelayCrossRegion = false
	SetConfigForTest(off)
	if RelayAllowedForPair("VDEE", "VDEJ", 100, 200) {
		t.Fatal("feature off: never relays even if listed")
	}
}
