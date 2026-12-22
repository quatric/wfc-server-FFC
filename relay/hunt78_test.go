package relay

import (
	"bytes"
	"net"
	"testing"
	"time"

	"wwfc/relay/gt2"
	"wwfc/relay/xplay"
)

// Batch 78 regression tests for the bug hunt after the first live relayed match failed.

func liveRelay(t *testing.T) *Relay {
	t.Helper()
	RecordDir = ""
	r := NewRelay("")
	if err := r.Listen("127.0.0.1:0"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(r.Close)
	return r
}

// rawRead returns the next datagram the console gets, or nil on timeout.
func (c *simConsole) rawRead(d time.Duration) []byte {
	buf := make([]byte, 2048)
	_ = c.conn.SetReadDeadline(time.Now().Add(d))
	n, err := c.conn.Read(buf)
	if err != nil {
		return nil
	}
	return append([]byte(nil), buf[:n]...)
}

// waitFor reads until a datagram matches, or fails.
func (c *simConsole) waitFor(t *testing.T, what string, match func([]byte) bool) []byte {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if d := c.rawRead(300 * time.Millisecond); d != nil && match(d) {
			return d
		}
	}
	t.Fatalf("pid %d: never got %s", c.pid, what)
	return nil
}

func isType(typ byte) func([]byte) bool {
	return func(d []byte) bool { return len(d) >= 3 && d[0] == 0xfe && d[1] == 0xfe && d[2] == typ }
}

// A rematch from the same socket (DWC keeps one GT2 socket per login) starts a fresh connection.
func TestReconnectSameSocket(t *testing.T) {
	r := liveRelay(t)
	r.ExpectPair(100, xplay.US, 200, xplay.US)
	us := dialConsole(t, r.LocalAddr(), 100, 1)
	defer us.conn.Close()
	us.handshake()
	us.sendSeq, us.recvExpected = 0, 0 // the console starts a new GT2 connection on the same socket
	r.ExpectPair(100, xplay.US, 200, xplay.US)
	us.handshake() // must complete again
}

// An old link being evicted must not clear the slot of the link that replaced it.
func TestEvictDoesNotClobberReplacement(t *testing.T) {
	r := NewRelay("")
	r.ExpectPair(100, xplay.US, 200, xplay.US)
	p := r.pairs[100]
	a := newLink(r, &net.UDPAddr{IP: net.IPv4(10, 0, 0, 1), Port: 1}, "a")
	b := newLink(r, &net.UDPAddr{IP: net.IPv4(10, 0, 0, 1), Port: 2}, "b")
	r.links["a"], r.links["b"] = a, b
	a.bindToPair(100)
	b.bindToPair(100) // same console, new address
	a.lastSeen = time.Now().Add(-2 * idleTimeout)
	r.tick(time.Now())
	if p.links[0] != b {
		t.Fatal("evicting the old link cleared the new one's slot")
	}
}

// Unreliable data beginning fe fe arrives escaped (fe fe fe fe ...) and is unescaped, not mistaken for a GT2 message.
// Since batch 92 it is then dropped, since the game never sends such data; match commands still pass and the match goes
// on. The relay's own escaping is checked directly.
func TestEscapedUnreliable(t *testing.T) {
	r := liveRelay(t)
	r.ExpectPair(100, xplay.US, 200, xplay.US)
	us := dialConsole(t, r.LocalAddr(), 100, 1)
	jp := dialConsole(t, r.LocalAddr(), 200, 2)
	defer us.conn.Close()
	defer jp.conn.Close()
	us.handshake()
	jp.handshake()
	game := []byte{0xfe, 0xfe, 0x11, 0x22}
	escaped := append([]byte{0xfe, 0xfe}, game...)
	poll := append(append([]byte(nil), matchCommandMagic...), make([]byte, pollSize-8)...)
	poll[8], poll[9] = matchCommandPoll, pollSize-matchCommandMin
	_, _ = us.conn.Write(escaped)
	_, _ = us.conn.Write(poll)
	jp.waitFor(t, "the match command", func(d []byte) bool {
		if bytes.Equal(d, escaped) || isType(gt2.TypeClosed)(d) {
			t.Fatalf("got %x, want only the match command", d)
		}
		return bytes.Equal(d, poll)
	})
	us.sendApp(gm(0x100b9, 1))
	if _, got := jp.recvApp(); !bytes.Equal(got, gm(0x100b9, 1)) {
		t.Fatalf("after a dropped packet the peer got %x", got)
	}

	l := newLink(r, &net.UDPAddr{IP: net.IPv4(10, 0, 0, 1), Port: 1}, "x")
	var out []outPacket
	l.sendRawUnreliable(&out, game)
	if len(out) != 1 || !bytes.Equal(out[0].data, escaped) {
		t.Fatalf("sent %v, want it escaped", out)
	}
}

// Close from one console: it gets Closed, and the other console is told the connection is gone.
func TestCloseReachesPeer(t *testing.T) {
	r := liveRelay(t)
	r.ExpectPair(100, xplay.US, 200, xplay.US)
	us := dialConsole(t, r.LocalAddr(), 100, 1)
	jp := dialConsole(t, r.LocalAddr(), 200, 2)
	defer us.conn.Close()
	defer jp.conn.Close()
	us.handshake()
	jp.handshake()
	us.sendReliable(gt2.TypeClose, nil)
	us.waitFor(t, "Closed", isType(gt2.TypeClosed))
	jp.waitFor(t, "Closed for the peer", isType(gt2.TypeClosed))
}

// A Pong echoes the Ping's payload; a Nack gets the missing message again.
func TestPongEchoAndNack(t *testing.T) {
	r := liveRelay(t)
	r.ExpectPair(100, xplay.US, 200, xplay.US)
	us := dialConsole(t, r.LocalAddr(), 100, 1)
	defer us.conn.Close()
	us.handshake()
	ping := gt2.BuildUnreliableControl(0, gt2.TypePing, []byte("time\x01\x02\x03\x04"))
	_, _ = us.conn.Write(ping)
	pong := us.waitFor(t, "Pong", isType(gt2.TypePong))
	if !bytes.Equal(pong[3:], []byte("time\x01\x02\x03\x04")) {
		t.Fatalf("pong payload %q", pong[3:])
	}
	// Ask for seq 1 (the relay's Accept) again: it is still pending until acked past it.
	r.mu.Lock()
	for _, l := range r.links {
		l.pending = append(l.pending, &outMsg{seq: 9, data: gt2.BuildReliable(0, gt2.TypeAppReliable, 9, 0, []byte("x"))})
	}
	r.mu.Unlock()
	_, _ = us.conn.Write(gt2.BuildUnreliableControl(0, gt2.TypeNack, []byte{0, 9}))
	us.waitFor(t, "resent seq 9", func(d []byte) bool {
		f, ok := gt2.ParseControl(d, 0)
		return ok && f.Reliable && f.Seq == 9
	})
}

// Garbage to the public port never creates a link.
func TestGarbageMakesNoLink(t *testing.T) {
	r := NewRelay("")
	for i := 0; i < 50; i++ {
		r.dispatch([]byte{0x01, 0x02, 0x03, byte(i)}, &net.UDPAddr{IP: net.IPv4(10, 0, 0, byte(i)), Port: 9})
	}
	if len(r.links) != 0 {
		t.Fatalf("%d links from garbage", len(r.links))
	}
}

// Tiny or empty messages cannot grow a match record without bound.
func TestRecorderEventCap(t *testing.T) {
	rc := newRecorder(&pair{created: time.Now()})
	for i := 0; i < recMaxEvents+50; i++ {
		rc.message(0, false, 1, nil, time.Now())
	}
	if len(rc.events) > recMaxEvents || rc.dropped == 0 {
		t.Fatalf("%d events, %d dropped", len(rc.events), rc.dropped)
	}
}
