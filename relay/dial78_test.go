package relay

import (
	"bytes"
	"testing"
	"time"

	"wwfc/relay/gt2"
	"wwfc/relay/xplay"
)

// hostAccept plays a console that only listens: it answers the relay's ClientChallenge, checks the relay's
// response and the connect string (the opponent's profile id), and accepts.
func (c *simConsole) hostAccept(t *testing.T, wantPeer string) {
	t.Helper()
	f, ok := c.readFrame()
	if !ok || f.Type != gt2.TypeClientChallenge {
		t.Fatalf("host: no ClientChallenge from the relay (%+v)", f)
	}
	cs := gt2.GenChallenge(c.rng)
	c.sendReliable(gt2.TypeServerChallenge, append(gt2.GetResponse(f.Payload[:gt2.ChallengeLen], c.rng), cs...))
	f, ok = c.readFrame()
	if !ok || f.Type != gt2.TypeClientResponse {
		t.Fatalf("host: no ClientResponse (%+v)", f)
	}
	if !gt2.CheckResponse(cs, f.Payload[:gt2.ChallengeLen]) {
		t.Fatal("host: relay's response to our challenge is wrong")
	}
	if got := string(bytes.TrimRight(f.Payload[gt2.ChallengeLen:], "\x00")); got != wantPeer {
		t.Fatalf("host: connect string %q, want the opponent's pid %q", got, wantPeer)
	}
	c.sendReliable(gt2.TypeAccept, nil)
}

// Batch 78 dial fallback: one console connects, the other (the host) only pinged and waits; the relay connects to
// it, and game data flows both ways.
func TestDialFallbackReachesListeningHost(t *testing.T) {
	old := dialDelay
	dialDelay = 200 * time.Millisecond
	t.Cleanup(func() { dialDelay = old }) // runs after the relay is closed (cleanups run last-in first-out)
	r := liveRelay(t)
	const cookie = 0x0BADF00D
	r.ExpectPairCookie(cookie, 100, xplay.US, 200, xplay.US)
	client := dialConsole(t, r.LocalAddr(), 100, 1)
	host := dialConsole(t, r.LocalAddr(), 200, 2)
	defer client.conn.Close()
	defer host.conn.Close()

	// Both consoles natneg-ping the relay from their game sockets.
	for _, c := range []*simConsole{client, host} {
		_, _ = c.conn.Write(natPing(3, cookie, 0))
		c.waitFor(t, "ping reply", func(d []byte) bool { return isNatneg(d) })
	}
	client.handshake()                           // the joining console connects
	client.sendApp(frame(0x34, []byte{1, 2, 3})) // queued for the host until it is reached
	host.hostAccept(t, "100")                    // the relay connects to the waiting host
	if _, got := host.recvApp(); !bytes.Equal(got, frame(0x34, []byte{1, 2, 3})) {
		t.Fatalf("host got %x", got)
	}
	host.sendApp(frame(0x35, []byte{9}))
	if _, got := client.recvApp(); !bytes.Equal(got, frame(0x35, []byte{9})) {
		t.Fatalf("client got %x", got)
	}
}

// When both consoles connect themselves, the relay never connects out.
func TestDialFallbackNotUsedWhenBothConnect(t *testing.T) {
	old := dialDelay
	dialDelay = 100 * time.Millisecond
	t.Cleanup(func() { dialDelay = old })
	r := liveRelay(t)
	const cookie = 0x01020304
	r.ExpectPairCookie(cookie, 100, xplay.US, 200, xplay.US)
	a := dialConsole(t, r.LocalAddr(), 100, 1)
	b := dialConsole(t, r.LocalAddr(), 200, 2)
	defer a.conn.Close()
	defer b.conn.Close()
	for _, c := range []*simConsole{a, b} {
		_, _ = c.conn.Write(natPing(3, cookie, 0))
		c.waitFor(t, "ping reply", func(d []byte) bool { return isNatneg(d) })
	}
	a.handshake()
	b.handshake()
	time.Sleep(400 * time.Millisecond)
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, l := range r.links {
		if l.outbound {
			t.Fatal("relay connected out although both consoles connected")
		}
	}
}
