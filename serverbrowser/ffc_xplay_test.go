package serverbrowser

import (
	"sort"
	"strings"
	"testing"
	"wwfc/ffcmatch"
)

// Who sees whom in Battle with Anyone with xplay_jp on/off: stock US 'Anybody_Noa', stock JP 'Anybody',
// patched JP 'AnyXPJ'. Stock US and stock JP must never see each other.
func TestCrossPlayJPMatrix(t *testing.T) {
	host := func(pid, ct string) map[string]string {
		return map[string]string{"gamename": "dental2ds", "+deviceauth": "1", "dwc_mver": "90", "dwc_pid": pid,
			"maxplayers": "2", "numplayers": "1", "dwc_mtype": "0", "dwc_hoststate": "2", "dwc_suspend": "0",
			"dwc_mresv": "0", "ConnectType": ct}
	}
	all := []map[string]string{host("1", "Anybody_Noa"), host("2", "Anybody"), host("3", "AnyXPJ"),
		host("4", "Friends"), host("5", "Anybody_Noa"), host("6", "Anybody"), host("7", "AnyXPJ")}
	old := sessionServers
	sessionServers = func() []map[string]string { return all }
	defer func() { sessionServers = old }()
	filter := func(pid, ct string) string {
		return "dwc_mver = 90 and dwc_pid != " + pid + " and maxplayers = 2 and numplayers < 2 and dwc_mtype = 0 and dwc_mresv != dwc_pid and (ConnectType = '" + ct + "')"
	}
	pids := func(s []map[string]string) string {
		var p []string
		for _, h := range s {
			p = append(p, h["dwc_pid"])
		}
		sort.Strings(p)
		return strings.Join(p, ",")
	}
	run := func(label string, c ffcmatch.Config, relayUp bool, want map[string]string) {
		ffcmatch.SetConfigForTest(c)
		defer ffcmatch.SetConfigForTest(ffcmatch.Default)
		for q, w := range want {
			me, ct, _ := strings.Cut(q, ":")
			if got := pids(ffcSearch("test", ffcmatch.CrossPlay(filter(me, ct), relayUp))); got != w {
				t.Fatalf("%s %s searching: got [%s], want [%s]", label, q, got, w)
			}
		}
	}
	off := ffcmatch.Default
	off.Enabled = false

	run("both off", off, false, map[string]string{"1:Anybody_Noa": "5", "2:Anybody": "6", "3:AnyXPJ": "7", "4:Friends": ""})

	xpj := off
	xpj.XplayJP = true
	run("xplay_jp", xpj, false, map[string]string{
		"1:Anybody_Noa": "3,5,7",     // stock US: US + patched JP, never stock JP (2, 6)
		"2:Anybody":     "3,6,7",     // stock JP: JP + patched JP, never stock US (1, 5)
		"3:AnyXPJ":      "1,2,5,6,7", // patched JP: everybody (not friend-battle hosts)
		"4:Friends":     "",
	})

	relay := off
	relay.RelayCrossRegion = true // patch retired: stock US and stock JP now meet (relayed), no AnyXPJ bridge
	run("relay", relay, true, map[string]string{
		"1:Anybody_Noa": "2,5,6", // stock US: US + stock JP (relayed), not AnyXPJ (3, 7)
		"2:Anybody":     "1,5,6", // stock JP: JP + stock US (relayed)
		"3:AnyXPJ":      "7",     // a stray AnyXPJ only meets another AnyXPJ
		"4:Friends":     "",
	})

	// Relay configured on but the endpoint is not running (relayUp=false): no widening, stock stays apart.
	run("relay down", relay, false, map[string]string{"1:Anybody_Noa": "5", "2:Anybody": "6"})
}
