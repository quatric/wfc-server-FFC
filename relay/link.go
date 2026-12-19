package relay

import (
	"bytes"
	"encoding/binary"
	"strconv"
	"time"

	"wwfc/relay/gt2"
	"wwfc/relay/xplay"
)

// A link is one console's GT2 connection to the relay. The relay is always the acceptor (GT2 host) on
// every link: each console issues its own gt2Connect to the relay and sends a ClientChallenge, so the
// relay only ever runs the recv-challenge -> server-challenge -> recv-response -> accept half
// (GT2_WIRE_SPEC.md §6; topology confirmed from the decomp: both consoles are connectors). No
// connect-string / profile-id check runs on the consoles in a relayed match, so the relay accepts on
// correct challenge/response alone and owns pairing the two links itself (by the profile id the
// console puts in its own connect string).

type outPacket struct {
	data []byte
	addr netAddr
}

type outMsg struct {
	seq      uint16
	data     []byte
	lastSent time.Time
}

type link struct {
	r        *Relay
	addr     netAddr
	addrKey  string
	region   xplay.Region
	pr       *pair
	idx      int // index of this link within pr.links (0 or 1)
	pid      uint32
	bound    bool // paired to a match
	accepted bool // handshake complete (Accept sent)

	prefixLen   int
	prefixKnown bool

	// reliable transport (GT2_WIRE_SPEC.md §3): our outgoing seq, the next incoming seq we expect,
	// and the unacked messages we keep resending until the peer acks them.
	sendSeq      uint16
	recvExpected uint16
	recvInit     bool
	pending      []*outMsg

	serverChallenge []byte // the challenge we sent as host, to verify the console's response

	// app payloads to forward to the peer that arrived before the peer link was ready.
	queued [][]byte

	lastSeen time.Time // for idle eviction (the relay port is public)
}

// maxPending caps the unacked reliable queue per link, so a peer that never acks cannot grow memory
// without bound. FFC is turn-based and low-rate, so this is far above any real backlog.
const maxPending = 256

func newLink(r *Relay, addr netAddr, key string) *link {
	return &link{r: r, addr: addr, addrKey: key, sendSeq: 1, lastSeen: time.Now()}
}

func (l *link) ackField() uint16 {
	if l.recvInit {
		return l.recvExpected - 1
	}
	return 0
}

// enqueueReliable assigns a sequence number, frames the message, keeps it for retransmit, and queues it
// for immediate send.
func (l *link) enqueueReliable(out *[]outPacket, t byte, payload []byte) {
	seq := l.sendSeq
	l.sendSeq++
	data := gt2.BuildReliable(l.prefixLen, t, seq, l.ackField(), payload)
	if len(l.pending) >= maxPending {
		l.pending = l.pending[1:] // drop the oldest unacked rather than grow without bound
	}
	l.pending = append(l.pending, &outMsg{seq: seq, data: data, lastSent: time.Now()})
	*out = append(*out, outPacket{data: data, addr: l.addr})
}

func (l *link) sendUnreliable(out *[]outPacket, t byte, payload []byte) {
	*out = append(*out, outPacket{data: gt2.BuildUnreliableControl(l.prefixLen, t, payload), addr: l.addr})
}

// ack removes every pending message up to and including ackSeq (wrap-aware).
func (l *link) ack(ackSeq uint16) {
	kept := l.pending[:0]
	for _, m := range l.pending {
		if gt2.SNDiff(ackSeq, m.seq) < 0 {
			kept = append(kept, m) // ackSeq is behind this seq -> still unacked
		}
	}
	l.pending = kept
}

// detectPrefix sets the per-connection prefix length from the first datagram (GT2_WIRE_SPEC.md §2:
// 0 in the default configuration, 2 in ESN mode). Returns false if no GT2 magic is found.
func (l *link) detectPrefix(dgram []byte) bool {
	if len(dgram) >= 2 && dgram[0] == 0xfe && dgram[1] == 0xfe {
		l.prefixLen, l.prefixKnown = 0, true
		return true
	}
	if len(dgram) >= 4 && dgram[2] == 0xfe && dgram[3] == 0xfe {
		l.prefixLen, l.prefixKnown = 2, true
		return true
	}
	return false
}

// handle processes one datagram from this console. The relay mutex is held; network sends are collected
// into out and flushed by the caller after unlocking.
func (l *link) handle(dgram []byte, out *[]outPacket) {
	l.lastSeen = time.Now()
	if !l.prefixKnown && !l.detectPrefix(dgram) {
		return // not a GT2 control datagram and no handshake yet: ignore
	}

	frame, ok := gt2.ParseControl(dgram, l.prefixLen)
	if !ok {
		// Raw unreliable app data (§5): forward verbatim once the battle is up.
		if l.accepted {
			l.forward(dgram, out)
		}
		return
	}

	if !frame.Reliable {
		switch frame.Type {
		case gt2.TypeAck:
			if len(frame.Payload) >= 2 {
				l.ack(binary.LittleEndian.Uint16(frame.Payload))
			}
		case gt2.TypePing:
			l.sendUnreliable(out, gt2.TypePong, nil)
		}
		return
	}

	// Reliable message: piggybacked ack first, then ordered delivery.
	l.ack(frame.Ack)
	if !l.recvInit {
		l.recvExpected, l.recvInit = frame.Seq, true
	}
	// Always ack the highest in-order seq so the sender can advance.
	switch {
	case frame.Seq == l.recvExpected:
		l.recvExpected++
		l.sendUnreliable(out, gt2.TypeAck, le16(l.recvExpected-1))
		l.deliver(frame, out)
	case gt2.SNDiff(frame.Seq, l.recvExpected) < 0:
		// Already delivered; re-ack so a stuck sender moves on.
		l.sendUnreliable(out, gt2.TypeAck, le16(l.recvExpected-1))
	default:
		// Future seq: drop and let the sender retransmit in order.
	}
}

// deliver acts on an in-order reliable message.
func (l *link) deliver(frame gt2.Frame, out *[]outPacket) {
	switch frame.Type {
	case gt2.TypeClientChallenge:
		if len(frame.Payload) < gt2.ChallengeLen {
			return
		}
		cc := frame.Payload[:gt2.ChallengeLen]
		resp := gt2.GetResponse(cc, l.r.rng)
		cs := gt2.GenChallenge(l.r.rng)
		l.serverChallenge = cs
		l.enqueueReliable(out, gt2.TypeServerChallenge, append(append([]byte{}, resp...), cs...))

	case gt2.TypeClientResponse:
		if l.serverChallenge == nil || len(frame.Payload) < gt2.ChallengeLen {
			return
		}
		if !gt2.CheckResponse(l.serverChallenge, frame.Payload[:gt2.ChallengeLen]) {
			return // bad response: do not accept
		}
		if pid, ok := parsePID(frame.Payload[gt2.ChallengeLen:]); ok {
			l.bindToPair(pid)
		}
		l.enqueueReliable(out, gt2.TypeAccept, nil)
		l.accepted = true
		l.flushQueued(out)

	case gt2.TypeAppReliable:
		if l.accepted {
			l.forward(frame.Payload, out)
		}
	}
}

// bindToPair attaches this link to its match by the profile id from the console's connect string, and
// takes this link's region from the registration.
func (l *link) bindToPair(pid uint32) {
	p := l.r.pairs[pid]
	if p == nil {
		return // no cross-region match registered for this profile: left unbound, nothing forwards
	}
	l.pid = pid
	l.pr = p
	if pid == p.pidB {
		l.idx, l.region = 1, p.regB
	} else {
		l.idx, l.region = 0, p.regA
	}
	l.bound = true
	p.links[l.idx] = l
}

// peer returns the other link of this match, or nil if it is not up yet.
func (l *link) peer() *link {
	if l.pr == nil {
		return nil
	}
	return l.pr.links[1-l.idx]
}

// forward sends an app payload to the peer link, transcoding any 0x100b4 body for the peer's region.
func (l *link) forward(payload []byte, out *[]outPacket) {
	pe := l.peer()
	if pe == nil || !pe.accepted {
		// Hold until the peer link is ready (handshakes can finish in either order).
		if pe != nil {
			pe.queued = append(pe.queued, append([]byte{}, payload...))
		} else if l.pr != nil {
			l.pr.pendingFor[1-l.idx] = append(l.pr.pendingFor[1-l.idx], append([]byte{}, payload...))
		}
		return
	}
	pe.enqueueReliable(out, gt2.TypeAppReliable, transcodeAppPayload(payload, l.region, pe.region))
}

// flushQueued sends anything that arrived for this link before it was ready.
func (l *link) flushQueued(out *[]outPacket) {
	if l.pr != nil {
		l.queued = append(l.pr.pendingFor[l.idx], l.queued...)
		l.pr.pendingFor[l.idx] = nil
	}
	src := l.peer()
	for _, p := range l.queued {
		if src != nil {
			l.enqueueReliable(out, gt2.TypeAppReliable, transcodeAppPayload(p, src.region, l.region))
		}
	}
	l.queued = nil
}

// retransmit resends unacked reliable messages older than the timeout.
func (l *link) retransmit(out *[]outPacket, now time.Time, timeout time.Duration) {
	for _, m := range l.pending {
		if now.Sub(m.lastSent) >= timeout {
			m.lastSent = now
			*out = append(*out, outPacket{data: m.data, addr: l.addr})
		}
	}
}

// frameKindApp marks a MMultiplayerMessageHub app message. The retired JP patch's receive loop
// (xplay_core.c xp_recv) read each message as [u8 kind=1][u8 type][u16 len incl. the 4-byte header][u32 id]
// [...]. CAPTURE-CONFIRM: the patch hooked the game's receive callback; a melonDS capture confirms whether
// the GameSpy library prepends anything before this header at the point the relay sees it (and the u16's
// endianness). Until then this is the best-known framing (the one that worked live).
const frameKindApp = 1

// transcodeAppPayload walks the app framing and converts each message for the peer's region via
// xplay.TranscodeMessage: a message whose layout differs US<->JP is re-laid, a same-layout message is
// forwarded unchanged, and a known message that is malformed (or a 0x100b4 with an out-of-range index) is
// dropped rather than forwarded corrupt. A non-app frame is forwarded verbatim, and anything whose framing
// cannot be parsed is passed through untouched. The length written back includes the 4-byte header.
func transcodeAppPayload(payload []byte, from, to xplay.Region) []byte {
	if from == to {
		return payload
	}
	out := make([]byte, 0, len(payload))
	i := 0
	for i+4 <= len(payload) {
		kind, typ := payload[i], payload[i+1]
		flen := int(binary.LittleEndian.Uint16(payload[i+2:])) // includes the 4-byte header
		if flen < 4 || i+flen > len(payload) {
			break // unknown/truncated framing: pass the remainder through untouched
		}
		frameEnd := i + flen
		if kind != frameKindApp {
			out = append(out, payload[i:frameEnd]...) // not an app message: verbatim
			i = frameEnd
			continue
		}
		body := payload[i+4 : frameEnd] // [u32 id][...]
		nb, ok := xplay.TranscodeMessage(body, from, to)
		if !ok {
			i = frameEnd // known message, malformed or out-of-range index: drop this frame
			continue
		}
		nlen := len(nb) + 4 // length field includes the header
		out = append(out, kind, typ, byte(nlen), byte(nlen>>8))
		out = append(out, nb...)
		i = frameEnd
	}
	if i < len(payload) {
		out = append(out, payload[i:]...)
	}
	return out
}

func le16(v uint16) []byte { return []byte{byte(v), byte(v >> 8)} }

// parsePID reads the decimal profile id a console puts in its connect string (NUL-terminated text).
func parsePID(b []byte) (uint32, bool) {
	if end := bytes.IndexByte(b, 0); end >= 0 {
		b = b[:end]
	}
	n, err := strconv.ParseUint(string(bytes.TrimSpace(b)), 10, 32)
	if err != nil {
		return 0, false
	}
	return uint32(n), true
}
