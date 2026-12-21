package serverbrowser

import (
	"testing"
	"wwfc/ffcmatch"
)

// Batch 84: a Battle with Anyone answer with no host at all offers the searcher to the battle bot (qr2 decides
// whether it joins); an answer with a host, or a friend-battle lookup, does not.
func TestBattleBotAnyoneHook(t *testing.T) {
	ffcmatch.SetConfigForTest(ffcmatch.Config{OpenAfterSec: 60})
	defer ffcmatch.SetConfigForTest(ffcmatch.Default)
	var offered []string
	oldHook, oldServers := botAnyone, sessionServers
	botAnyone = func(pid string) { offered = append(offered, pid) }
	defer func() { botAnyone, sessionServers = oldHook, oldServers }()

	host := map[string]string{"gamename": "dental2ds", "+deviceauth": "1", "dwc_mver": "3", "dwc_pid": "2",
		"maxplayers": "2", "numplayers": "1", "dwc_mtype": "0", "dwc_hoststate": "2", "dwc_suspend": "0"}
	anyone := "dwc_mver = 3 and dwc_pid != 1 and maxplayers = 2 and numplayers < 2 and dwc_mtype = 0 and dwc_hoststate = 2 and dwc_suspend = 0 and (1 = 1)"

	sessionServers = func() []map[string]string { return nil }
	ffcSearch("test", anyone)
	if len(offered) != 1 || offered[0] != "1" {
		t.Fatalf("empty answer: offered %v", offered)
	}
	sessionServers = func() []map[string]string { return []map[string]string{host} }
	offered = nil
	ffcSearch("test", anyone)
	if len(offered) != 0 {
		t.Fatalf("a host was there: offered %v", offered)
	}
	sessionServers = func() []map[string]string { return nil }
	ffcSearch("test", "dwc_mver = 3 and dwc_pid != 1 and dwc_mtype = 2")
	if len(offered) != 0 {
		t.Fatalf("not a Battle with Anyone query: offered %v", offered)
	}
}
