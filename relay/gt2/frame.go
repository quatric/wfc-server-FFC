package gt2

import "encoding/binary"

// Order is the byte order of GT2's seq and ack fields and of the Ack payload. Batch 78: big-endian, as the
// GameSpy SDK writes them (gti2UShortToBuffer puts the high byte first; gt2Message.c). Batches 67-77 used
// little-endian, which the simulated consoles in the tests shared, so it was never caught before a real
// console connected. Pending confirmation from the DS decomp; one place to change if that disagrees.
var Order binary.ByteOrder = binary.BigEndian

// GT2 datagram framing, from docs/online/GT2_WIRE_SPEC.md §1-§5. The relay terminates GT2 per link:
// it parses each incoming datagram, runs the handshake (auth.go), and forwards app data. Only the
// 0x100b4 app payload is transcoded; everything else passes through.
//
// GT2's own integers (seq, ack) use Order (big-endian); the DWC transport inside app data is little-endian.
// The prefix length (§2) is 0 on the DS (the 2-byte form is Xbox VDP only); callers pass prefixLen anyway.

var (
	// NatnegMagic precedes every NAT-negotiation packet (§1).
	NatnegMagic = []byte{0xfd, 0xfc, 0x1e, 0x66, 0x6a, 0xb2}
	// GT2Magic marks a GT2 control/framed datagram (§1). Its absence at prefixLen means raw app data.
	GT2Magic = []byte{0xfe, 0xfe}
)

// Message types (§4). Reliable: type < 0x08 (seq/ack apply). Unreliable control: type >= 0x08.
const (
	TypeAppReliable     = 0x00
	TypeClientChallenge = 0x01
	TypeServerChallenge = 0x02
	TypeClientResponse  = 0x03
	TypeAccept          = 0x04
	TypeReject          = 0x05
	TypeClose           = 0x06

	TypeAck    = 0x64
	TypeNack   = 0x65
	TypePing   = 0x66
	TypePong   = 0x67
	TypeClosed = 0x68
)

// Frame is a parsed GT2 control datagram. For unreliable control (Type >= 0x08) Seq/Ack are unused.
type Frame struct {
	Reliable bool
	Type     byte
	Seq      uint16
	Ack      uint16
	Payload  []byte
}

// SNDiff is the 16-bit wrap-aware sequence difference (gti2SNDiff): >0 when a is ahead of b.
func SNDiff(a, b uint16) int { return int(int16(a - b)) }

// ParseControl parses a GT2 control/framed datagram, given the connection's detected prefix length.
// ok is false when the GT2 magic is absent at prefixLen — the caller then treats the datagram as raw
// unreliable app data (§5) and forwards it verbatim. Payload aliases the input slice.
func ParseControl(dgram []byte, prefixLen int) (Frame, bool) {
	if prefixLen < 0 || len(dgram) < prefixLen+3 {
		return Frame{}, false
	}
	if dgram[prefixLen] != 0xfe || dgram[prefixLen+1] != 0xfe {
		return Frame{}, false
	}
	t := dgram[prefixLen+2]
	if t < 0x08 {
		if len(dgram) < prefixLen+7 {
			return Frame{}, false
		}
		return Frame{
			Reliable: true,
			Type:     t,
			Seq:      Order.Uint16(dgram[prefixLen+3:]),
			Ack:      Order.Uint16(dgram[prefixLen+5:]),
			Payload:  dgram[prefixLen+7:],
		}, true
	}
	return Frame{Reliable: false, Type: t, Payload: dgram[prefixLen+3:]}, true
}

// prefix returns prefixLen leading bytes. ESN mode (len 2) prefix content is not yet confirmed from a
// capture (§2); until then it is zero-filled, which is correct for the default (len 0) configuration.
func prefix(prefixLen int) []byte { return make([]byte, prefixLen) }

// BuildReliable frames a reliable message: [prefix][fe fe][type][seq][ack][payload] (§3).
func BuildReliable(prefixLen int, t byte, seq, ack uint16, payload []byte) []byte {
	out := prefix(prefixLen)
	out = append(out, GT2Magic...)
	out = append(out, t)
	out = Order.(binary.AppendByteOrder).AppendUint16(out, seq)
	out = Order.(binary.AppendByteOrder).AppendUint16(out, ack)
	return append(out, payload...)
}

// BuildUnreliableControl frames an unreliable control message: [prefix][fe fe][type][payload] (§4).
func BuildUnreliableControl(prefixLen int, t byte, payload []byte) []byte {
	out := prefix(prefixLen)
	out = append(out, GT2Magic...)
	out = append(out, t)
	return append(out, payload...)
}

// BuildAck is gti2SendAck: [prefix][fe fe][0x64][u16 seq] (§4).
func BuildAck(prefixLen int, seq uint16) []byte {
	return BuildUnreliableControl(prefixLen, TypeAck, Order.(binary.AppendByteOrder).AppendUint16(nil, seq))
}
