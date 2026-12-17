package ffcmatch

import "testing"

// Filter as DWC builds it for FFC Battle with Anyone: game part from DinoMain_BuildStr ("%s = '%s'").
func anyFilter(pid, ct string) string {
	return "dwc_mver = 90 and dwc_pid != " + pid + " and maxplayers = 2 and numplayers < 2 and dwc_mtype = 0 and dwc_mresv != dwc_pid and (ConnectType = '" + ct + "')"
}

func TestCrossPlayJPRewrite(t *testing.T) {
	on := Default
	on.XplayJP = true
	SetConfigForTest(on)
	defer SetConfigForTest(Default)
	pre := "dwc_mver = 90 and dwc_pid != 7 and maxplayers = 2 and numplayers < 2 and dwc_mtype = 0 and dwc_mresv != dwc_pid and "
	for ct, want := range map[string]string{
		"Anybody_Noa": pre + "((ConnectType = 'Anybody_Noa' or ConnectType = 'AnyXPJ'))",
		"Anybody":     pre + "((ConnectType = 'Anybody' or ConnectType = 'AnyXPJ'))",
		"AnyXPJ":      pre + "((ConnectType = 'AnyXPJ' or ConnectType = 'Anybody_Noa' or ConnectType = 'Anybody'))",
	} {
		if got := CrossPlayJP(anyFilter("7", ct)); got != want {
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
		if got := CrossPlayJP(f); got != f {
			t.Fatalf("%q rewritten to %q", f, got)
		}
	}
	SetConfigForTest(Default)
	if f := anyFilter("7", "Anybody_Noa"); CrossPlayJP(f) != f {
		t.Fatal("rewritten with xplay_jp off")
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
