package ffcmatch

import "testing"

// Filter as DWC builds it for FFC Battle with Anyone: game part from DinoMain_BuildStr ("%s = '%s'").
func anyFilter(pid, ct string) string {
	return "dwc_mver = 90 and dwc_pid != " + pid + " and maxplayers = 2 and numplayers < 2 and dwc_mtype = 0 and dwc_mresv != dwc_pid and (ConnectType = '" + ct + "')"
}

func TestCrossPlayLegacyXplayJP(t *testing.T) {
	on := Default
	on.XplayJP = true // relay off: identical to the old CrossPlayJP (AnyXPJ bridge)
	SetConfigForTest(on)
	defer SetConfigForTest(Default)
	pre := "dwc_mver = 90 and dwc_pid != 7 and maxplayers = 2 and numplayers < 2 and dwc_mtype = 0 and dwc_mresv != dwc_pid and "
	for ct, want := range map[string]string{
		"Anybody_Noa": pre + "((ConnectType = 'Anybody_Noa' or ConnectType = 'AnyXPJ'))",
		"Anybody":     pre + "((ConnectType = 'Anybody' or ConnectType = 'AnyXPJ'))",
		"AnyXPJ":      pre + "((ConnectType = 'AnyXPJ' or ConnectType = 'Anybody_Noa' or ConnectType = 'Anybody'))",
	} {
		if got := CrossPlay(anyFilter("7", ct), false); got != want { // relayUp false: xplay_jp still bridges
			t.Fatalf("%s: got %q", ct, got)
		}
	}
	// untouched: friend battles, the server-hosted mode, other values, friend match type, self lookups
	for _, f := range []string{
		anyFilter("7", "Friends"),
		anyFilter("7", "Server"),
		anyFilter("7", "AnybodyX"),
		anyFilter("7", "Anybody_No"),
		"dwc_mver = 90 and dwc_pid != 7 and dwc_mtype = 2 and (ConnectType = 'Anybody')",
		"dwc_pid = 7",
	} {
		if got := CrossPlay(f, false); got != f {
			t.Fatalf("%q rewritten to %q", f, got)
		}
	}
	SetConfigForTest(Default)
	if f := anyFilter("7", "Anybody_Noa"); CrossPlay(f, true) != f {
		t.Fatal("rewritten with both flags off")
	}
}

func TestCrossPlayRelayStockToStock(t *testing.T) {
	on := Default
	on.RelayCrossRegion = true // relay on, xplay_jp off: stock US <-> stock JP, no AnyXPJ
	SetConfigForTest(on)
	defer SetConfigForTest(Default)
	pre := "dwc_mver = 90 and dwc_pid != 7 and maxplayers = 2 and numplayers < 2 and dwc_mtype = 0 and dwc_mresv != dwc_pid and "
	for ct, want := range map[string]string{
		"Anybody_Noa": pre + "((ConnectType = 'Anybody_Noa' or ConnectType = 'Anybody'))",
		"Anybody":     pre + "((ConnectType = 'Anybody' or ConnectType = 'Anybody_Noa'))",
	} {
		if got := CrossPlay(anyFilter("7", ct), true); got != want {
			t.Fatalf("%s: got %q", ct, got)
		}
	}
	// Friend battles and self lookups stay direct even with the relay on.
	if f := anyFilter("7", "Friends"); CrossPlay(f, true) != f {
		t.Fatal("friend battle rewritten by the relay")
	}
	if f := "dwc_pid = 7"; CrossPlay(f, true) != f {
		t.Fatal("self lookup rewritten by the relay")
	}
	// Relay configured on but not actually running (relayUp=false): must NOT widen -> no direct crash.
	if f := anyFilter("7", "Anybody_Noa"); CrossPlay(f, false) != f {
		t.Fatal("widened while the relay endpoint is not running")
	}
}

func TestCrossPlayTestAllowlist(t *testing.T) {
	on := Default
	on.RelayCrossRegion = true
	on.RelayTestProfiles = []uint32{100, 200}
	SetConfigForTest(on)
	defer SetConfigForTest(Default)
	// A searcher on the list is widened for the relay.
	if got := CrossPlay(anyFilter("100", "Anybody_Noa"), true); got == anyFilter("100", "Anybody_Noa") {
		t.Fatal("listed searcher not widened")
	}
	// A searcher not on the list is left direct (would otherwise meet an unrelayed console).
	if f := anyFilter("999", "Anybody_Noa"); CrossPlay(f, true) != f {
		t.Fatal("unlisted searcher widened under the test allowlist")
	}
}

func TestCrossPlayJPKeyFromFile(t *testing.T) {
	if c := loadFile(t, `{"enabled": false}`); c.XplayJP {
		t.Fatal("xplay_jp on without its key")
	}
	if c := loadFile(t, `{"xplay_jp": true}`); !c.XplayJP {
		t.Fatal("xplay_jp key not read")
	}
}
