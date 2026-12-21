package relay

import (
	"net"
	"testing"
	"time"

	"wwfc/relay/gt2"
	"wwfc/relay/xplay"
)

// A profile can only be claimed from the IP natneg saw for it, or from a socket that sent this session's pings.
func TestClaimPinnedToAddress(t *testing.T) {
	r := NewRelay("")
	r.ExpectPairFrom(77, 100, net.IPv4(198, 51, 100, 1), xplay.US, 200, net.IPv4(198, 51, 100, 2), xplay.US)
	p := r.pairs[100]
	attacker := newLink(r, &net.UDPAddr{IP: net.IPv4(203, 0, 113, 66), Port: 5000}, "x")
	attacker.bindToPair(100)
	if attacker.bound || p.links[0] != nil {
		t.Fatal("a stranger claimed a player's profile by its public id")
	}
	real := newLink(r, &net.UDPAddr{IP: net.IPv4(198, 51, 100, 1), Port: 6000}, "a")
	real.bindToPair(100)
	if !real.bound || p.links[0] != real {
		t.Fatal("the real player's address was refused")
	}
	// A socket that sent this session's natneg pings may claim too (e.g. a different public IP for the game socket).
	pinged := &net.UDPAddr{IP: net.IPv4(192, 0, 2, 9), Port: 7000}
	r.notePingAddr(77, pinged)
	other := newLink(r, pinged, "b")
	other.bindToPair(200)
	if !other.bound {
		t.Fatal("a socket that pinged in this session was refused")
	}
}

// A live connection cannot be taken over by a second socket; after it has gone silent, a reconnect may replace it.
func TestNoLiveTakeover(t *testing.T) {
	r := NewRelay("")
	r.ExpectPairFrom(1, 100, net.IPv4(198, 51, 100, 1), xplay.US, 200, net.IPv4(198, 51, 100, 2), xplay.US)
	p := r.pairs[100]
	live := newLink(r, &net.UDPAddr{IP: net.IPv4(198, 51, 100, 1), Port: 1}, "a")
	live.bindToPair(100)
	live.accepted = true
	second := newLink(r, &net.UDPAddr{IP: net.IPv4(198, 51, 100, 1), Port: 2}, "b")
	second.bindToPair(100)
	if second.bound || p.links[0] != live {
		t.Fatal("a second socket took over a live connection")
	}
	live.lastSeen = time.Now().Add(-liveTakeover - time.Second)
	second.bindToPair(100)
	if !second.bound || p.links[0] != second {
		t.Fatal("a reconnect after the old socket went silent was refused")
	}
}

// A malformed known message in a same-region match ends the match for both consoles instead of being passed on.
func TestMalformedSameRegionEndsMatch(t *testing.T) {
	r := liveRelay(t)
	r.ExpectPair(100, xplay.US, 200, xplay.US)
	us := dialConsole(t, r.LocalAddr(), 100, 1)
	jp := dialConsole(t, r.LocalAddr(), 200, 2)
	defer us.conn.Close()
	defer jp.conn.Close()
	us.handshake()
	jp.handshake()
	us.sendApp(frame(0x12, usTeamPacket(9, 0))) // 0x100b4 with entry index 9 (SEC-175)
	jp.waitFor(t, "Closed (match ended)", isType(gt2.TypeClosed))
	us.waitFor(t, "Closed (match ended)", isType(gt2.TypeClosed))
}
