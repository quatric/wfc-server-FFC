package relay

import (
	"math/rand"
	"net"
	"testing"
	"time"

	"wwfc/relay/gt2"
)

func addr(i int) *net.UDPAddr { return &net.UDPAddr{IP: net.IPv4(10, 0, 0, byte(i)), Port: 20000 + i} }

// A malformed datagram to the public port must never crash the backend, and the relay must keep working
// afterward. dispatch recovers from any panic; this drives a pile of garbage through it.
func TestRelaySurvivesGarbageDatagrams(t *testing.T) {
	r := NewRelay("")
	r.ExpectPair(1, 0, 2, 0)
	rng := rand.New(rand.NewSource(1))
	junk := [][]byte{
		nil, {}, {0xfe}, {0xfe, 0xfe}, {0xfe, 0xfe, 0x01}, {0xfe, 0xfe, 0x03, 0x00},
		{0x00, 0x00}, {0xfd, 0xfc, 0x1e, 0x66, 0x6a, 0xb2}, // natneg magic, no GT2
	}
	for i := 0; i < 200; i++ {
		b := make([]byte, rng.Intn(64))
		rng.Read(b)
		junk = append(junk, b)
	}
	for i, g := range junk {
		r.dispatch(g, addr(i%250+1)) // must not panic
	}
	// A real ClientChallenge still produces a ServerChallenge: the relay is still healthy.
	cc := gt2.GenChallenge(rng)
	out := r.dispatch(gt2.BuildReliable(0, gt2.TypeClientChallenge, 1, 0, cc), addr(251))
	if len(out) == 0 {
		t.Fatal("relay did not respond to a valid ClientChallenge after the garbage")
	}
}

func TestLinkCap(t *testing.T) {
	old := maxLinks
	defer func() { maxLinks = old }()
	maxLinks = 2

	r := NewRelay("")
	r.ExpectPair(1, 0, 2, 0)
	rng := rand.New(rand.NewSource(2))
	for i := 1; i <= 5; i++ {
		r.dispatch(gt2.BuildReliable(0, gt2.TypeClientChallenge, 1, 0, gt2.GenChallenge(rng)), addr(i))
	}
	r.mu.Lock()
	n := len(r.links)
	r.mu.Unlock()
	if n != 2 {
		t.Fatalf("link table grew past the cap: %d, want 2", n)
	}
}

func TestIdleEvictionAndPairExpiry(t *testing.T) {
	oldIdle, oldTTL := idleTimeout, pairTTL
	defer func() { idleTimeout, pairTTL = oldIdle, oldTTL }()
	idleTimeout, pairTTL = 1*time.Millisecond, 1*time.Millisecond

	r := NewRelay("")
	rng := rand.New(rand.NewSource(3))
	r.ExpectPair(1, 0, 2, 1)
	r.dispatch(gt2.BuildReliable(0, gt2.TypeClientChallenge, 1, 0, gt2.GenChallenge(rng)), addr(1))

	r.mu.Lock()
	haveLink := len(r.links)
	r.mu.Unlock()
	if haveLink != 1 {
		t.Fatalf("expected 1 link, got %d", haveLink)
	}

	time.Sleep(3 * time.Millisecond)
	r.tick(time.Now())

	r.mu.Lock()
	gotLinks, gotPairs := len(r.links), len(r.pairs)
	r.mu.Unlock()
	if gotLinks != 0 {
		t.Fatalf("idle link not evicted: %d remain", gotLinks)
	}
	if gotPairs != 0 {
		t.Fatalf("never-connected pair not expired: %d remain", gotPairs)
	}
}
