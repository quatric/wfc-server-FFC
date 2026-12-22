package relay

import (
	"bytes"
	"encoding/binary"
	"net"
	"testing"
	"time"

	"wwfc/relay/xplay"
)

func natPing(version byte, cookie uint32, got byte) []byte {
	p := append([]byte{}, natnegMagic...)
	p = append(p, version, nnConnectPing)
	p = binary.BigEndian.AppendUint32(p, cookie)
	p = append(p, 66, 42, 113, 101, 0x6c, 0xff) // the relay address the console was given
	return append(p, got, 0)
}

// Batch 78: a console's NN_CONNECT_PING gets a ping back with its version and cookie and gotyourdata set.
func TestNatPingReply(t *testing.T) {
	from := &net.UDPAddr{IP: net.IPv4(203, 0, 113, 7), Port: 50123}
	got := natPingReply(natPing(3, 0xA1B2C3D4, 0), from)
	if len(got) != natPingLen || !bytes.Equal(got[:6], natnegMagic) || got[6] != 3 || got[7] != nnConnectPing {
		t.Fatalf("header %x", got)
	}
	if binary.BigEndian.Uint32(got[8:12]) != 0xA1B2C3D4 {
		t.Fatal("cookie not echoed")
	}
	if !bytes.Equal(got[12:16], []byte{203, 0, 113, 7}) || binary.BigEndian.Uint16(got[16:18]) != 50123 {
		t.Fatalf("peer-seen address %x", got[12:18])
	}
	if got[18] != 1 || got[19] != 1 {
		t.Fatalf("gotyourdata/finished %x", got[18:20])
	}
	// Not a ping, short, or not natneg at all: no reply.
	other := natPing(3, 1, 0)
	other[7] = 0x05
	for _, p := range [][]byte{other, natPing(3, 1, 0)[:15], {0xfe, 0xfe, 0, 0}, nil} {
		if natPingReply(p, from) != nil {
			t.Fatalf("replied to %x", p)
		}
	}
}

// End to end through a live relay: the ping is answered from the relay's own socket, creates no link, and a GT2
// handshake on the same socket afterwards still works.
func TestRelayAnswersNatPingThenGT2(t *testing.T) {
	RecordDir = ""
	r := NewRelay("")
	if err := r.Listen("127.0.0.1:0"); err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	r.ExpectPairFrom(0x01020304, 100, net.IPv4(127, 0, 0, 1), xplay.US, 200, net.IPv4(127, 0, 0, 1), xplay.US)
	us := dialConsole(t, r.LocalAddr(), 100, 1)
	defer us.conn.Close()

	if _, err := us.conn.Write(natPing(3, 0x01020304, 0)); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 64)
	_ = us.conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	n, err := us.conn.Read(buf)
	if err != nil {
		t.Fatal("no ping reply:", err)
	}
	if n != natPingLen || buf[7] != nnConnectPing || binary.BigEndian.Uint32(buf[8:12]) != 0x01020304 || buf[18] != 1 {
		t.Fatalf("reply %x", buf[:n])
	}
	r.mu.Lock()
	links, pings := len(r.links), r.natPings
	r.mu.Unlock()
	if links != 0 || pings != 1 {
		t.Fatalf("links %d pings %d", links, pings)
	}
	us.handshake() // GT2 on the same socket still completes
}

// Unrecognised pre-handshake datagrams are logged at most unknownPerMin times a minute.
func TestNoteUnknownRateLimit(t *testing.T) {
	r := NewRelay("")
	for i := 0; i < 100; i++ {
		r.noteUnknown([]byte{1, 2, 3})
	}
	if r.unknownLogged != unknownPerMin {
		t.Fatal(r.unknownLogged)
	}
	r.unknownWindow = time.Now().Add(-2 * time.Minute)
	r.noteUnknown([]byte{1})
	if r.unknownLogged != 1 {
		t.Fatal("window did not reset")
	}
}

// The DS answers every ping (decomp), so the relay must not answer the console's echo of its own reply: at most one
// reply per socket per pingReplyGap, while the console's own 700 ms pings are all answered.
func TestPingEchoLoopBroken(t *testing.T) {
	r := NewRelay("")
	r.ExpectPairCookie(7, 1, 0, 2, 0)
	from := &net.UDPAddr{IP: net.IPv4(203, 0, 113, 9), Port: 4000}
	replies := 0
	for i := 0; i < 5; i++ { // the console echoes within a round trip
		if out := r.dispatch(natPing(3, 7, 0), from); len(out) > 0 {
			replies++
		}
	}
	if replies != 1 {
		t.Fatalf("%d replies to an echo burst, want 1", replies)
	}
	r.mu.Lock()
	r.lastPingReply[from.String()] = time.Now().Add(-pingReplyGap - time.Millisecond) // next 700 ms ping
	r.mu.Unlock()
	if out := r.dispatch(natPing(3, 7, 0), from); len(out) != 1 {
		t.Fatal("the console's next own ping was not answered")
	}
}
