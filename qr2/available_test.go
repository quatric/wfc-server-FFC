package qr2

import (
	"net"
	"os"
	"sync"
	"testing"
	"time"
)

type availConn struct {
	net.PacketConn
	mu  sync.Mutex
	out [][]byte
	at  []time.Time
}

func (c *availConn) WriteTo(p []byte, a net.Addr) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.out = append(c.out, append([]byte{}, p...))
	c.at = append(c.at, time.Now())
	return len(p), nil
}

// TestAvailableRepliedTwice: a valid AVAILABLE gets the same 7-byte reply twice, ~100 ms apart (the second from
// a timer: the handler returns at once); an unknown game gets none.
func TestAvailableRepliedTwice(t *testing.T) {
	wd, _ := os.Getwd()
	if err := os.Chdir(".."); err != nil { // game_list.tsv
		t.Fatal(err)
	}
	defer func() { _ = os.Chdir(wd) }()

	addr := net.UDPAddr{IP: net.ParseIP("127.0.0.1"), Port: 1}
	for _, tc := range []struct {
		game string
		want int
	}{{"dental2ds", 2}, {"nosuchgame", 0}} {
		c := &availConn{}
		pkt := append([]byte{AvailableRequest, 0, 0, 0, 0}, append([]byte(tc.game), 0)...)
		waitGroup.Add(1)
		start := time.Now()
		handleConnection(c, addr, pkt, len(pkt))
		e := time.Since(start)
		c.mu.Lock()
		n := len(c.out)
		c.mu.Unlock()
		// A handler that waits has sent both replies when it returns. On a busy machine it may only be slow.
		if tc.want == 2 && n != 1 && e < 2*availableRepeat {
			t.Fatalf("%s: %d replies when the handler returned after %v (the second must be a timer)", tc.game, n, e)
		}
		for end := time.Now().Add(3 * time.Second); tc.want == 2 && time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
			c.mu.Lock()
			n = len(c.out)
			c.mu.Unlock()
			if n >= 2 {
				break
			}
		}
		time.Sleep(150 * time.Millisecond) // no third reply, and none for an unknown game
		c.mu.Lock()
		defer c.mu.Unlock()
		if len(c.out) != tc.want {
			t.Fatalf("%s: %d replies, want %d", tc.game, len(c.out), tc.want)
		}
		if tc.want == 2 {
			want := []byte{0xfe, 0xfd, AvailableRequest, 0, 0, 0, 0}
			for _, o := range c.out {
				if string(o) != string(want) {
					t.Fatalf("reply % X", o)
				}
			}
			if g := c.at[1].Sub(c.at[0]); g < 80*time.Millisecond || g > 3*time.Second {
				t.Fatalf("gap %v", g)
			}
		}
	}
}
