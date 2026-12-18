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
