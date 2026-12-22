package main

import (
	"net"
	"testing"
	"time"
)

// Batch 97: a client that does not read holds up its own packets only.
func TestSendPacketStuckClient(t *testing.T) {
	stuck, stuckPeer := net.Pipe()
	ok, okPeer := net.Pipe()
	defer stuckPeer.Close()
	defer okPeer.Close()
	got := make(chan string, 4)
	go func() {
		b := make([]byte, 64)
		for {
			n, err := okPeer.Read(b)
			if err != nil {
				return
			}
			got <- string(b[:n])
		}
	}()
	connMutex.Lock()
	old := connections
	connections = map[string]map[uint64]*net.Conn{"serverbrowser": {1: &stuck}, "gpcm": {2: &ok}}
	connMutex.Unlock()
	done := make(chan error, 1)
	go func() {
		done <- (&RPCFrontendPacket{}).SendPacket(RPCFrontendPacket{Server: "serverbrowser", Index: 1, Data: []byte("x")}, nil)
	}()
	time.Sleep(50 * time.Millisecond)
	start := time.Now()
	for _, m := range []string{"one", "two"} {
		if err := (&RPCFrontendPacket{}).SendPacket(RPCFrontendPacket{Server: "gpcm", Index: 2, Data: []byte(m)}, nil); err != nil {
			t.Fatal(err)
		}
		if g := <-got; g != m {
			t.Fatalf("got %q, want %q", g, m)
		}
	}
	if d := time.Since(start); d > time.Second {
		t.Fatalf("another player's packets took %v", d)
	}
	_ = stuckPeer.Close()
	if err := <-done; err == nil {
		t.Fatal("the stuck write reported no error")
	}
	connMutex.Lock()
	connections = old
	connMutex.Unlock()
}
