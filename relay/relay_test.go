package relay

import (
	"encoding/binary"
	"fmt"
	"math/rand"
	"net"
	"testing"
	"time"

	"wwfc/relay/gt2"
	"wwfc/relay/xplay"
)

// simConsole is a stand-in for a stock console acting as a GT2 connector toward the relay: it sends its
// own ClientChallenge, completes the handshake, then exchanges reliable app data. It uses the real
// relay/gt2 codec, so the test exercises the relay against a faithful peer (loopback, prefix mode 0).
type simConsole struct {
	t            *testing.T
	conn         *net.UDPConn
	rng          *rand.Rand
	pid          uint32
	sendSeq      uint16
	recvExpected uint16
	recvInit     bool
	seen         map[uint16]bool
}

func dialConsole(t *testing.T, relayAddr net.Addr, pid uint32, seed int64) *simConsole {
	c, err := net.DialUDP("udp", nil, relayAddr.(*net.UDPAddr))
	if err != nil {
		t.Fatal(err)
	}
	return &simConsole{t: t, conn: c, rng: rand.New(rand.NewSource(seed)), pid: pid, sendSeq: 1, seen: map[uint16]bool{}}
}

func (c *simConsole) sendReliable(typ byte, payload []byte) {
	ack := uint16(0)
	if c.recvInit {
		ack = c.recvExpected - 1
	}
	_, _ = c.conn.Write(gt2.BuildReliable(0, typ, c.sendSeq, ack, payload))
	c.sendSeq++
}

func (c *simConsole) sendAck(seq uint16) {
	_, _ = c.conn.Write(gt2.BuildAck(0, seq))
}

// readFrame returns the next reliable control frame, acking and de-duplicating as it goes. Unreliable
// control (acks the relay sends us) is consumed and skipped.
func (c *simConsole) readFrame() (gt2.Frame, bool) {
	buf := make([]byte, 2048)
	_ = c.conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	for {
		n, err := c.conn.Read(buf)
		if err != nil {
			return gt2.Frame{}, false
		}
		f, ok := gt2.ParseControl(buf[:n], 0)
		if !ok || !f.Reliable {
			continue
		}
		if !c.recvInit {
			c.recvExpected, c.recvInit = f.Seq, true
		}
		c.sendAck(f.Seq)
		if c.seen[f.Seq] {
			continue // retransmit of something already handled
		}
		c.seen[f.Seq] = true
		if f.Seq == c.recvExpected {
			c.recvExpected++
		}
		return f, true
	}
}

func (c *simConsole) handshake() {
	cc := gt2.GenChallenge(c.rng)
	c.sendReliable(gt2.TypeClientChallenge, cc)

	for {
		f, ok := c.readFrame()
		if !ok {
			c.t.Fatalf("pid %d: timed out waiting for ServerChallenge", c.pid)
		}
		if f.Type != gt2.TypeServerChallenge {
			continue
		}
		if len(f.Payload) < 2*gt2.ChallengeLen {
			c.t.Fatalf("pid %d: short ServerChallenge", c.pid)
		}
		if !gt2.CheckResponse(cc, f.Payload[:gt2.ChallengeLen]) {
			c.t.Fatalf("pid %d: relay's response to our challenge did not verify", c.pid)
		}
		cs := f.Payload[gt2.ChallengeLen : 2*gt2.ChallengeLen]
		resp := gt2.GetResponse(cs, c.rng)
		connStr := append(resp, []byte(fmt.Sprintf("%d\x00", c.pid))...)
		c.sendReliable(gt2.TypeClientResponse, connStr)
		break
	}
	for {
		f, ok := c.readFrame()
		if !ok {
			c.t.Fatalf("pid %d: timed out waiting for Accept", c.pid)
		}
		if f.Type == gt2.TypeAccept {
			return
		}
	}
}

func (c *simConsole) sendApp(payload []byte) { c.sendReliable(gt2.TypeAppReliable, payload) }

func (c *simConsole) recvApp() []byte {
	for {
		f, ok := c.readFrame()
		if !ok {
			c.t.Fatalf("pid %d: timed out waiting for app data", c.pid)
		}
		if f.Type == gt2.TypeAppReliable {
			return append([]byte(nil), f.Payload...)
		}
	}
}

// frame wraps an app body in the MMultiplayerMessageHub framing the relay parses.
func frame(mask uint16, body []byte) []byte {
	out := binary.LittleEndian.AppendUint16(nil, uint16(len(body)))
	out = binary.LittleEndian.AppendUint16(out, mask)
	return append(out, body...)
}

func usTeamPacket(idx uint32, w14 uint32) []byte {
	b := make([]byte, xplay.PacketSize(xplay.US))
	binary.LittleEndian.PutUint32(b[0:4], xplay.TeamPacketID)
	binary.LittleEndian.PutUint32(b[4:8], idx)
	binary.LittleEndian.PutUint32(b[8+0x14:], w14) // Data w14 (US) -> JP 0x0c
	return b
}

func TestRelayEndToEnd(t *testing.T) {
	r := NewRelay("")
	if err := r.Listen("127.0.0.1:0"); err != nil {
		t.Fatal(err)
	}
	defer r.Close()

	const pidUS, pidJP = uint32(100), uint32(200)
	r.ExpectPair(pidUS, xplay.US, pidJP, xplay.JP)

	us := dialConsole(t, r.LocalAddr(), pidUS, 1)
	jp := dialConsole(t, r.LocalAddr(), pidJP, 2)
	defer us.conn.Close()
	defer jp.conn.Close()

	us.handshake()
	jp.handshake()

	// US console sends a team packet (to be transcoded to JP) and a non-team frame (to pass through).
	other := frame(0xabcd, []byte{0x00, 0x02, 0x00, 0x00, 0xde, 0xad}) // id 0x200, not a team packet
	payload := append(frame(0x1234, usTeamPacket(3, 0xA1B2C3D4)), other...)
	us.sendApp(payload)

	got := jp.recvApp()

	// First frame: transcoded to JP layout.
	flen := int(binary.LittleEndian.Uint16(got[0:]))
	if flen != xplay.PacketSize(xplay.JP) {
		t.Fatalf("transcoded frame len %#x, want JP %#x", flen, xplay.PacketSize(xplay.JP))
	}
	if binary.LittleEndian.Uint16(got[2:]) != 0x1234 {
		t.Fatalf("mask not preserved: %#x", binary.LittleEndian.Uint16(got[2:]))
	}
	body := got[4 : 4+flen]
	if binary.LittleEndian.Uint32(body[0:]) != xplay.TeamPacketID {
		t.Fatalf("not a team packet after transcode")
	}
	if binary.LittleEndian.Uint32(body[4:]) != 3 {
		t.Fatalf("idx not preserved: %d", binary.LittleEndian.Uint32(body[4:]))
	}
	if got := binary.LittleEndian.Uint32(body[8+0x0c:]); got != 0xA1B2C3D4 {
		t.Fatalf("w14 did not move to JP offset: %#x", got)
	}

	// Second frame: non-team, byte-for-byte unchanged.
	rest := got[4+flen:]
	if want := other; len(rest) != len(want) || binary.LittleEndian.Uint16(rest[0:]) != uint16(len(want)-4) {
		t.Fatalf("passthrough frame mangled: %v", rest)
	}
}

func TestRelayReverseDirectionTranscodes(t *testing.T) {
	r := NewRelay("")
	if err := r.Listen("127.0.0.1:0"); err != nil {
		t.Fatal(err)
	}
	defer r.Close()

	const pidUS, pidJP = uint32(11), uint32(22)
	r.ExpectPair(pidUS, xplay.US, pidJP, xplay.JP)

	us := dialConsole(t, r.LocalAddr(), pidUS, 3)
	jp := dialConsole(t, r.LocalAddr(), pidJP, 4)
	defer us.conn.Close()
	defer jp.conn.Close()
	us.handshake()
	jp.handshake()

	// JP sends a JP-layout team packet; US must receive a US-layout one.
	jpBody := make([]byte, xplay.PacketSize(xplay.JP))
	binary.LittleEndian.PutUint32(jpBody[0:4], xplay.TeamPacketID)
	binary.LittleEndian.PutUint32(jpBody[4:8], 1)
	binary.LittleEndian.PutUint32(jpBody[8+0x0c:], 0x0BADF00D) // JP w14 -> US 0x14
	jp.sendApp(frame(0x1, jpBody))

	got := us.recvApp()
	flen := int(binary.LittleEndian.Uint16(got[0:]))
	if flen != xplay.PacketSize(xplay.US) {
		t.Fatalf("reverse transcode len %#x, want US %#x", flen, xplay.PacketSize(xplay.US))
	}
	body := got[4 : 4+flen]
	if v := binary.LittleEndian.Uint32(body[8+0x14:]); v != 0x0BADF00D {
		t.Fatalf("JP w14 did not move to US offset: %#x", v)
	}
}
