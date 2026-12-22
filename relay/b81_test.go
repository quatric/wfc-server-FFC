package relay

import (
	"net"
	"testing"
	"time"

	"wwfc/relay/gt2"
	"wwfc/relay/xplay"
)

// A resend of the same ClientChallenge is a duplicate, not a new connection: the handshake still completes.
func TestDuplicateChallengeKeepsLink(t *testing.T) {
	r := liveRelay(t)
	r.ExpectPair(100, xplay.US, 200, xplay.US)
	us := dialConsole(t, r.LocalAddr(), 100, 1)
	defer us.conn.Close()
	cc := gt2.GenChallenge(us.rng)
	first := gt2.BuildReliable(0, gt2.TypeClientChallenge, 0, 0, cc)
	_, _ = us.conn.Write(first)
	time.Sleep(50 * time.Millisecond)
	_, _ = us.conn.Write(first) // the console resends it (the answer was late)
	time.Sleep(50 * time.Millisecond)
	r.mu.Lock()
	n := len(r.links)
	var l *link
	for _, x := range r.links {
		l = x
	}
	r.mu.Unlock()
	if n != 1 || l == nil || string(l.firstChallenge) != string(cc) {
		t.Fatalf("links %d", n)
	}
}

// Anything but a ClientChallenge from an address with no link gets Closed (rate-limited), never a link; Closed
// itself is never answered.
func TestUnknownTrafficGetsClosed(t *testing.T) {
	r := NewRelay("")
	r.ExpectPair(1, 0, 2, 0)
	from := &net.UDPAddr{IP: net.IPv4(203, 0, 113, 5), Port: 7}
	out := r.dispatch(gt2.BuildReliable(0, gt2.TypeAppReliable, 5, 0, []byte("x")), from)
	if len(out) != 1 || !isGT2Type(out[0].data, gt2.TypeClosed) || len(r.links) != 0 {
		t.Fatalf("out %v links %d", out, len(r.links))
	}
	if out := r.dispatch(gt2.BuildAck(0, 3), from); len(out) != 0 {
		t.Fatal("Closed not rate-limited")
	}
	other := &net.UDPAddr{IP: net.IPv4(203, 0, 113, 6), Port: 7}
	if out := r.dispatch(gt2.BuildUnreliableControl(0, gt2.TypeClosed, nil), other); len(out) != 0 {
		t.Fatal("answered a Closed")
	}
	if out := r.dispatch(gt2.BuildReliable(0, gt2.TypeClientChallenge, 0, 0, gt2.GenChallenge(r.rng)), other); len(out) == 0 || len(r.links) != 1 {
		t.Fatal("a ClientChallenge must start a connection")
	}
}

// Handshake messages resend after 300 ms, app data after 1 s; a resend carries the current ack.
func TestHandshakeResendAndFreshAck(t *testing.T) {
	r := NewRelay("")
	l := newLink(r, &net.UDPAddr{IP: net.IPv4(10, 0, 0, 1), Port: 1}, "k")
	var out []outPacket
	l.enqueueReliable(&out, gt2.TypeServerChallenge, []byte("hs"))
	l.enqueueReliable(&out, gt2.TypeAppReliable, []byte("app"))
	l.recvInit, l.recvExpected = true, 42
	out = nil
	l.retransmit(&out, time.Now().Add(handshakeResend+time.Millisecond), r.timeout)
	if len(out) != 1 {
		t.Fatalf("%d resends at 300 ms, want only the handshake one", len(out))
	}
	f, _ := gt2.ParseControl(out[0].data, 0)
	if f.Type != gt2.TypeServerChallenge || f.Ack != 42 {
		t.Fatalf("resent %+v", f)
	}
	out = nil
	l.retransmit(&out, time.Now().Add(r.timeout+time.Millisecond), r.timeout)
	if len(out) != 2 {
		t.Fatalf("%d resends at 1 s", len(out))
	}
}

// The relay's own Ping comes back as a Pong and gives a true round-trip sample; keepalives are kept compactly;
// a Close is recorded as the end.
func TestPingKeepaliveAndEndReason(t *testing.T) {
	r := liveRelay(t)
	old := pingEvery
	pingEvery = 50 * time.Millisecond
	t.Cleanup(func() { pingEvery = old })
	r.ExpectPair(100, xplay.US, 200, xplay.US)
	us := dialConsole(t, r.LocalAddr(), 100, 1)
	jp := dialConsole(t, r.LocalAddr(), 200, 2)
	defer us.conn.Close()
	defer jp.conn.Close()
	us.handshake()
	jp.handshake()
	ping := us.waitFor(t, "the relay's Ping", isType(gt2.TypePing))
	_, _ = us.conn.Write(gt2.BuildUnreliableControl(0, gt2.TypePong, ping[3:]))
	us.sendApp([]byte{0x01, 0x01, 0x04, 0x00}) // the game keepalive
	jp.recvApp()
	us.sendReliable(gt2.TypeClose, nil)
	us.waitFor(t, "Closed", isType(gt2.TypeClosed))
	r.mu.Lock()
	var rc *recorder
	for p := range r.active {
		rc = p.rec
	}
	r.mu.Unlock()
	if rc == nil {
		t.Fatal("no recorder")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(rc.legs[0].pingMs) == 0 {
		t.Fatal("no ping sample")
	}
	if len(rc.legs[0].keepalives) != 1 {
		t.Fatalf("keepalives %d", len(rc.legs[0].keepalives))
	}
	for _, e := range rc.events {
		if string(e.raw) == "\x01\x01\x04\x00" {
			t.Fatal("keepalive stored as a full event")
		}
	}
	if rc.endWhy != "close" || rc.endLeg != 0 {
		t.Fatalf("end %q leg %d", rc.endWhy, rc.endLeg)
	}
}
