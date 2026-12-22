package relay

import (
	"bytes"
	"testing"

	"wwfc/relay/gt2"
	"wwfc/relay/xplay"
)

// Batch 94: DWC's own handshake passes unchanged; a kind 4 that does not start with 0 ends the match, not forwarded.
func TestDWCKind4(t *testing.T) {
	good, bad := []byte{0, 0, 0, 0, 0x14, 0x89, 0x77, 0xcf}, []byte{2, 0, 0, 0, 0x14, 0x89, 0x77, 0xcf}
	r := liveRelay(t)
	r.ExpectPair(100, xplay.US, 200, xplay.US)
	host, guest := dialConsole(t, r.LocalAddr(), 100, 1), dialConsole(t, r.LocalAddr(), 200, 2)
	defer host.conn.Close()
	defer guest.conn.Close()
	host.handshake()
	guest.handshake()
	pass := func(from, to *simConsole, kind uint16, body []byte) {
		t.Helper()
		from.sendAppKind(kind, body)
		if k, got := to.recvApp(); k != kind || !bytes.Equal(got, body) {
			t.Fatalf("kind %d arrived as kind %d, %x", kind, k, got)
		}
	}
	pass(host, guest, 2, []byte{1, 0, 0, 0})
	pass(guest, host, 3, []byte{9, 0, 0x34, 0x12})
	pass(host, guest, 4, good)
	host.sendAppKind(4, bad)
	guest.waitFor(t, "Closed (match ended)", func(d []byte) bool {
		if bytes.Contains(d, bad) {
			t.Fatalf("forwarded %x", d)
		}
		return isType(gt2.TypeClosed)(d)
	})
	r.mu.Lock()
	defer r.mu.Unlock()
	for p := range r.active {
		if len(p.checks.hits) != 1 || p.checks.hits["leg0 transport 0x4"] != 1 {
			t.Fatalf("check hits %v", p.checks.hits)
		}
	}
}

func TestDWCRole(t *testing.T) {
	p := &pair{}
	for _, m := range []struct {
		idx  int
		kind uint16
	}{{0, 2}, {1, 3}, {0, 4}, {0, 1}, {1, 1}, {1, 2}, {0, 3}, {1, 4}} { // the second connection swaps the roles
		p.checkDWCRole(m.idx, m.kind)
	}
	if len(p.checks.hits) != 0 {
		t.Fatalf("a stock handshake broke %v", p.checks.hits)
	}
	p.checkDWCRole(1, 3)
	p.checkDWCRole(0, 4)
	if p.checks.hits["leg1 dwc_role 0x3"] != 1 || p.checks.hits["leg0 dwc_role 0x4"] != 1 {
		t.Fatalf("hits %v", p.checks.hits)
	}
}
