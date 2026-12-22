package relay

import (
	"encoding/binary"
	"net"
	"sync"
	"testing"
	"time"
)

// Batch 107: packets queued by two busy loops leave in the order they were made.
func TestSendOrder(t *testing.T) {
	r := NewRelay("")
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	r.conn = conn
	console, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer console.Close()
	_ = console.SetReadBuffer(4 << 20)
	to := console.LocalAddr().(*net.UDPAddr)
	const loops, each = 2, 1500
	seq := uint32(0)
	var wg sync.WaitGroup
	for l := 0; l < loops; l++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < each; i++ {
				r.mu.Lock()
				for k := 0; k < 2; k++ {
					r.outq = append(r.outq, outPacket{data: binary.BigEndian.AppendUint32(nil, seq), addr: to})
					seq++
				}
				r.mu.Unlock()
				r.flush()
			}
		}()
	}
	buf := make([]byte, 16)
	last, got := -1, 0
	for got < 2*loops*each {
		_ = console.SetReadDeadline(time.Now().Add(2 * time.Second))
		if _, _, err := console.ReadFromUDP(buf); err != nil {
			break // a full socket buffer may drop some; the order is what counts
		}
		n := int(binary.BigEndian.Uint32(buf))
		if n <= last {
			t.Fatalf("packet %d after %d", n, last)
		}
		last = n
		got++
	}
	wg.Wait()
	if got < loops*each {
		t.Fatalf("only %d packets arrived", got)
	}
}
