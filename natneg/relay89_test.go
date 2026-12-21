package natneg

import (
	"testing"
	"wwfc/database"
	"wwfc/relay"
)

// Batch 89: with no relay running the pair goes direct and its battle record says relay_state none; consoles whose
// profiles do not resolve leave the battle record alone.
func TestRelayStateNoneAndUnresolved(t *testing.T) {
	if relay.Default() != nil {
		t.Skip("a relay is running in this test binary")
	}
	a := &NATNEGClient{ServerIP: "192.0.2.1:5000"}
	b := &NATNEGClient{ServerIP: "192.0.2.2:5000"}
	ep, state, why := relayEndpointFor("TEST", a, b)
	if ep != "" || state != database.RelayStateNone || why != "" {
		t.Fatal(ep, state, why)
	}
	saved := battleRelayNoted
	called := false
	battleRelayNoted = func(_, _, _ uint32, _, _ string) { called = true }
	t.Cleanup(func() { battleRelayNoted = saved })
	noteBattleRelay(0x1234, a, b, state, why)
	if called {
		t.Fatal("unresolved profiles noted")
	}
}
