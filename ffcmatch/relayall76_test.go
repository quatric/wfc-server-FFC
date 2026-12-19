package ffcmatch

import "testing"

// Batch 76: relay_all also relays same-region FFC pairs, only with the master switch on.
func TestRelayAllSameRegion(t *testing.T) {
	old := GetConfig()
	defer SetConfigForTest(old)
	c := old
	c.RelayCrossRegion, c.RelayAll, c.RelayTestProfiles = true, true, nil
	SetConfigForTest(c)
	for _, p := range [][2]string{{"VDEE", "VDEE"}, {"VDEJ", "VDEJ"}, {"VDEE", "VDEJ"}} {
		if !RelayAllowedForPair(p[0], p[1], 1, 2) {
			t.Fatalf("%v not relayed with relay_all", p)
		}
	}
	if RelayAllowedForPair("VDEE", "XXXX", 1, 2) || RelayAllowedForPair("", "VDEE", 1, 2) {
		t.Fatal("unknown game code relayed")
	}
	c.RelayTestProfiles = []uint32{1, 2}
	SetConfigForTest(c)
	if !RelayAllowedForPair("VDEE", "VDEE", 1, 2) || RelayAllowedForPair("VDEE", "VDEE", 1, 3) {
		t.Fatal("test allowlist not applied to same-region pairs")
	}
	c.RelayTestProfiles = nil
	c.RelayCrossRegion = false
	SetConfigForTest(c)
	if RelayAllowedForPair("VDEE", "VDEE", 1, 2) || RelayAllowedForPair("VDEE", "VDEJ", 1, 2) {
		t.Fatal("relay_cross_region off must stop everything")
	}
	c.RelayCrossRegion, c.RelayAll = true, false
	SetConfigForTest(c)
	if RelayAllowedForPair("VDEE", "VDEE", 1, 2) {
		t.Fatal("same region relayed with relay_all off")
	}
}
