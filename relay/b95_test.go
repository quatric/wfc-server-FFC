package relay

import (
	"net"
	"testing"
	"time"

	"wwfc/relay/gt2"
	"wwfc/relay/xplay"
)

func challengeFrom(r *Relay) []byte {
	return gt2.BuildReliable(0, gt2.TypeClientChallenge, 0, 0, gt2.GenChallenge(r.rng))
}

func udp(ip string, port int) *net.UDPAddr {
	return &net.UDPAddr{IP: net.ParseIP(ip).To4(), Port: port}
}

func registeredRelay() *Relay {
	r := NewRelay("")
	r.ExpectPairFrom(77, 100, net.ParseIP("198.51.100.1").To4(), xplay.US, 200, net.ParseIP("198.51.100.2").To4(), xplay.JP)
	return r
}

// Batch 95: only consoles of a registered match get a connection or an answer.
func TestOnlyRegisteredConnect(t *testing.T) {
	r := registeredRelay()
	stranger := udp("203.0.113.9", 4000)
	if out := r.dispatch(challengeFrom(r), stranger); len(out) != 0 || len(r.links) != 0 {
		t.Fatalf("a stranger's challenge: %d answers, %d links", len(out), len(r.links))
	}
	if out := r.dispatch(natPing(3, 1234, 0), stranger); len(out) != 0 || len(r.lastPingReply) != 0 {
		t.Fatalf("a ping for no match: %d answers, %d remembered", len(out), len(r.lastPingReply))
	}
	for _, a := range []*net.UDPAddr{udp("198.51.100.1", 5000), udp("198.51.100.2", 5001)} {
		if out := r.dispatch(natPing(3, 77, 0), a); len(out) != 1 {
			t.Fatalf("a console's ping: %d answers", len(out))
		}
		if out := r.dispatch(challengeFrom(r), a); len(out) == 0 {
			t.Fatal("a console's challenge was not answered")
		}
	}
	// A console whose game socket leaves through another address than its natneg packets: known by its ping.
	r = registeredRelay()
	other := udp("192.0.2.50", 6000)
	r.dispatch(natPing(3, 77, 0), other)
	if out := r.dispatch(challengeFrom(r), other); len(out) == 0 {
		t.Fatal("a console known only by its ping socket was not answered")
	}
}

func TestHandshakeLimits(t *testing.T) {
	r := registeredRelay()
	for p := 1; p <= maxLinksPerIP+10; p++ {
		r.dispatch(challengeFrom(r), udp("198.51.100.1", p))
	}
	if len(r.links) != maxLinksPerIP {
		t.Fatalf("%d links from one address", len(r.links))
	}
	if out := r.dispatch(challengeFrom(r), udp("198.51.100.2", 1)); len(out) == 0 {
		t.Fatal("the other console was shut out")
	}
	// Nothing is held for a connection that is not complete.
	a := udp("198.51.100.1", 1)
	for s := uint16(2); s < 60; s++ {
		r.dispatch(gt2.BuildReliable(0, gt2.TypeAppReliable, s, 0, make([]byte, 1400)), a)
	}
	if n := len(r.links[a.String()].ooo); n != 0 {
		t.Fatalf("%d messages held before the handshake", n)
	}
	// Unfinished handshakes stop being answered and are dropped.
	sent := 0
	for now, end := time.Now(), time.Now().Add(80*time.Second); now.Before(end); now = now.Add(100 * time.Millisecond) {
		for _, o := range r.tick(now) {
			if o.addr.String() == a.String() {
				sent++
			}
		}
	}
	if len(r.links) != 0 || sent > int(handshakeLimit/handshakeResend)+2 {
		t.Fatalf("%d links left, %d resends", len(r.links), sent)
	}
}
