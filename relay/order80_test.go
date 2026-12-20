package relay

import (
	"bytes"
	"encoding/binary"
	"testing"
	"time"

	"wwfc/relay/gt2"
	"wwfc/relay/xplay"
)

// Batch 80: a message that arrives ahead of a lost one is held, the gap is asked for with a Nack, and once the
// missing message arrives both go to the other console in order.
func TestOutOfOrderHeldAndNacked(t *testing.T) {
	r := liveRelay(t)
	r.ExpectPair(100, xplay.US, 200, xplay.US)
	us := dialConsole(t, r.LocalAddr(), 100, 1)
	jp := dialConsole(t, r.LocalAddr(), 200, 2)
	defer us.conn.Close()
	defer jp.conn.Close()
	us.handshake()
	jp.handshake()

	game := frame(0x34, []byte{7, 8, 9})
	hdr := make([]byte, 8)
	binary.LittleEndian.PutUint32(hdr[0:4], uint32(len(game)))
	binary.LittleEndian.PutUint16(hdr[4:6], 1)
	hdr[6], hdr[7] = 'D', 'T'
	s := us.sendSeq
	us.sendSeq += 2
	ack := us.recvExpected
	// The data chunk (seq s+1) arrives first: the header (seq s) was "lost".
	_, _ = us.conn.Write(gt2.BuildReliable(0, gt2.TypeAppReliable, s+1, ack, game))
	nack := us.waitFor(t, "a Nack for the gap", isType(gt2.TypeNack))
	if lo, hi := gt2.Order.Uint16(nack[3:]), gt2.Order.Uint16(nack[5:]); lo != s || hi != s {
		t.Fatalf("nack [%d,%d], want [%d,%d]", lo, hi, s, s)
	}
	_, _ = us.conn.Write(gt2.BuildReliable(0, gt2.TypeAppReliable, s, ack, hdr))
	if _, got := jp.recvApp(); !bytes.Equal(got, game) {
		t.Fatalf("peer got %x, want %x", got, game)
	}
}

// The relay resends after a second, as the DS does, not before the DS's delayed ack can arrive.
func TestRetransmitTimeoutMatchesDS(t *testing.T) {
	if r := NewRelay(""); r.timeout != time.Second {
		t.Fatalf("retransmit timeout %v", r.timeout)
	}
}

// The typical round trip leaves out the DS's 100 ms ack delay, but never drops below the measured minimum.
func TestNetRTT(t *testing.T) {
	rc := newRecorder(&pair{created: time.Now()})
	rc.legs[0].rttMs = []float64{50, 300, 300, 300, 300} // p50 300, min 50
	rc.legs[1].rttMs = []float64{60, 120, 120, 120, 120} // p50 120, min 60
	s := rc.summary(time.Now())
	if s.Legs[0].RTTP50Ms != 300 || s.Legs[0].RTTP50NetMs != 200 || s.Legs[1].RTTP50NetMs != 60 {
		t.Fatalf("net p50 %v / %v (raw %v / %v)", s.Legs[0].RTTP50NetMs, s.Legs[1].RTTP50NetMs, s.Legs[0].RTTP50Ms, s.Legs[1].RTTP50Ms)
	}
}
