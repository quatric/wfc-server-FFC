package relay

import (
	"net"
	"testing"
	"time"

	"wwfc/relay/xplay"
)

// Batch 102: the endpoint natneg writes into CONNECT must be an IPv4 address and port.
func TestStartRefusesBadEndpoint(t *testing.T) {
	Shutdown()
	for _, ep := range []string{"relay.example.org:27903", "[::1]:27903", "192.0.2.1", "192.0.2.1:0", ""} {
		if err := Start("127.0.0.1:0", ep); err == nil || Default() != nil {
			Shutdown()
			t.Errorf("%q was accepted", ep)
		}
	}
}

// Batch 102: once a match is over nobody can join it; a match registered since keeps its place.
func TestFinishedMatchTakesNoConnection(t *testing.T) {
	r := NewRelay("")
	addr := net.IPv4(127, 0, 0, 1)
	r.ExpectPairFrom(77, 1, addr, xplay.US, 2, addr, xplay.US)
	r.mu.Lock()
	var p *pair
	for q := range r.active {
		p = q
	}
	p.rec.connected = true // both played and left
	p.rec.done = true
	r.mu.Unlock()
	r.ExpectPairFrom(78, 1, addr, xplay.US, 3, addr, xplay.US)
	r.tick(time.Now())
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.pairs[2] != nil || r.pairs[1] == nil || r.pairs[1] == p || r.pairs[3] == nil {
		t.Fatalf("pairs left: %v", r.pairs)
	}
}

// Batch 102: a read error doesn't stop the relay; closing it does.
func TestReadLoopSurvivesError(t *testing.T) {
	r := NewRelay("")
	if err := r.Listen("127.0.0.1:0"); err != nil {
		t.Fatal(err)
	}
	if err := r.conn.SetReadDeadline(time.Now()); err != nil { // reads fail now
		t.Fatal(err)
	}
	time.Sleep(150 * time.Millisecond)
	if err := r.conn.SetReadDeadline(time.Time{}); err != nil {
		t.Fatal(err)
	}
	c, err := net.Dial("udp4", r.LocalAddr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	r.mu.Lock()
	before := r.unknownLogged
	r.mu.Unlock()
	if _, err := c.Write([]byte("hello")); err != nil {
		t.Fatal(err)
	}
	for i := 0; ; i++ {
		r.mu.Lock()
		got := r.unknownLogged
		r.mu.Unlock()
		if got != before {
			break
		}
		if i > 100 {
			t.Fatal("the relay stopped reading")
		}
		time.Sleep(20 * time.Millisecond)
	}
	done := make(chan struct{})
	go func() { r.Close(); close(done) }()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("Close hangs")
	}
}
