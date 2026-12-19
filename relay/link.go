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
	seq       uint16
	data      []byte
	lastSent  time.Time
	firstSent time.Time // for round-trip samples (batch 75)
	resent    bool      // a resent message's ack is ambiguous, so it gives no sample (Karn)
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

	dwc    dwcReasm    // reassembles DWC reliable messages arriving from this link's console
	queued []queuedMsg // messages held for this link's console before it finished its handshake

	lastSeen time.Time // for idle eviction (the relay port is public)
}

// dwcChunk is the max DWC data chunk (DWCi_InitTransport = 0x5b9). Each reliable DWC message is sent as an
// 8-byte header GT2 message then the data in chunks of at most this many bytes.
const dwcChunk = 1465

// maxDWCMessage caps a reassembled DWC message. The header's total length is attacker-controllable on the
// public port, so an uncapped buffer could be grown without bound; real game messages are a few KB. maxQueued
// caps messages held for a peer still handshaking. Both are vars so tests can shrink them.
var (
	maxDWCMessage = 64 * 1024
	maxQueued     = 64
)

// dwcReasm reassembles one DWC reliable message from its GT2 pieces: an 8-byte header
// [u32 total data length LE][u16 kind LE]["DT"], then `total` bytes of data across following GT2 messages.
type dwcReasm struct {
	have  bool
	total int
	kind  uint16
	buf   []byte
}

// queuedMsg is a fully reassembled message (game buffer not yet transcoded) held for a peer link that has
// not finished its GT2 handshake yet.
type queuedMsg struct {
	reliable bool
	kind     uint16
	src      xplay.Region
	data     []byte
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
	now := time.Now()
	l.pending = append(l.pending, &outMsg{seq: seq, data: data, lastSent: now, firstSent: now})
	*out = append(*out, outPacket{data: data, addr: l.addr})
}

func (l *link) sendUnreliable(out *[]outPacket, t byte, payload []byte) {
	*out = append(*out, outPacket{data: gt2.BuildUnreliableControl(l.prefixLen, t, payload), addr: l.addr})
}

// ack removes every pending message up to and including ackSeq (wrap-aware).
// The newest message it acks, if it was sent only once, gives one round-trip sample for this leg.
func (l *link) ack(ackSeq uint16) {
	kept := l.pending[:0]
	var newest *outMsg
	for _, m := range l.pending {
		if gt2.SNDiff(ackSeq, m.seq) < 0 {
			kept = append(kept, m) // ackSeq is behind this seq -> still unacked
		} else if newest == nil || m.firstSent.After(newest.firstSent) {
			newest = m
		}
	}
	l.pending = kept
	if rc := l.rec(); rc != nil && newest != nil && !newest.resent {
		addSample(&rc.legs[l.idx].rttMs, float64(time.Since(newest.firstSent).Microseconds())/1000)
	}
}

// rec is this link's match recorder, or nil (unbound link, or tests without one).
func (l *link) rec() *recorder {
	if l.pr == nil || l.idx < 0 || l.idx > 1 {
		return nil
	}
	return l.pr.rec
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
		// Raw unreliable app data (§5: no DWC header): transcode and forward.
		l.recvUnreliable(dgram, out)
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
		if rc := l.rec(); rc != nil {
			rc.legs[l.idx].dupIn++
		}
	default:
		// Future seq: drop and let the sender retransmit in order.
		if rc := l.rec(); rc != nil {
			rc.legs[l.idx].futureIn++
		}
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
			l.dwcReceive(frame.Payload, out)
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
	p.rec.linkUp(l.idx, time.Now())
}

// peer returns the other link of this match, or nil if it is not up yet.
func (l *link) peer() *link {
	if l.pr == nil {
		return nil
	}
	return l.pr.links[1-l.idx]
}

// dwcReceive feeds one GT2 reliable app payload into the DWC reassembler. The stream alternates an 8-byte
// header (kind + total length) and `total` bytes of data across following GT2 messages; a complete message
// is forwarded to the peer. (GT2 delivers reliable messages in order, so the alternation is reliable.)
func (l *link) dwcReceive(p []byte, out *[]outPacket) {
	d := &l.dwc
	if !d.have {
		if len(p) < 8 || p[6] != 'D' || p[7] != 'T' {
			return // a DT header is expected here; ignore anything else (never happens in a healthy stream)
		}
		d.total = int(binary.LittleEndian.Uint32(p[0:4]))
		d.kind = binary.LittleEndian.Uint16(p[4:6])
		if d.total > maxDWCMessage {
			d.have = false
			return // reject a crafted/oversized length rather than buffer it
		}
		d.buf = d.buf[:0]
		d.have = true
		if d.total <= 0 {
			l.forwardMessage(true, d.kind, nil, out)
			d.have = false
		}
		return
	}
	if n := d.total - len(d.buf); len(p) > n {
		p = p[:n] // chunks align to the total, but never overrun
	}
	d.buf = append(d.buf, p...)
	if len(d.buf) >= d.total {
		msg := append([]byte(nil), d.buf...)
		kind := d.kind
		d.have, d.buf = false, d.buf[:0]
		l.forwardMessage(true, kind, msg, out)
	}
}

// recvUnreliable forwards a raw unreliable app datagram (no DWC header), transcoded, to the peer.
func (l *link) recvUnreliable(p []byte, out *[]outPacket) {
	if !l.accepted {
		return
	}
	l.forwardMessage(false, 1, append([]byte(nil), p...), out)
}

// forwardMessage hands a complete message to the peer link, or holds it if the peer is not up yet. kind 1 is
// game data (transcoded); DWC kinds 2-4 are the console's own matchmaking traffic (passed through). For an
// unreliable message kind is 1 (always game data).
func (l *link) forwardMessage(reliable bool, kind uint16, msg []byte, out *[]outPacket) {
	m := queuedMsg{reliable: reliable, kind: kind, src: l.region, data: msg}
	now := time.Now()
	l.rec().message(l.idx, reliable, kind, msg, now)
	pe := l.peer()
	if pe == nil {
		if l.pr != nil && len(l.pr.pendingFor[1-l.idx]) < maxQueued {
			l.pr.pendingFor[1-l.idx] = append(l.pr.pendingFor[1-l.idx], m)
		}
		return
	}
	if !pe.accepted {
		if len(pe.queued) < maxQueued {
			pe.queued = append(pe.queued, m)
		}
		return
	}
	pe.sendMessage(out, m)
	if rc := l.rec(); rc != nil && !l.r.arrival.IsZero() {
		addSample(&rc.procUs, float64(time.Since(l.r.arrival).Nanoseconds())/1000)
	}
}

// sendMessage delivers one message to this link's console, transcoding game data from the source region to
// this link's region, and framing it the way the console expects (DWC reliable, or raw unreliable).
func (l *link) sendMessage(out *[]outPacket, m queuedMsg) {
	data := m.data
	if m.kind == 1 { // game data; DWC kinds 2-4 pass through untouched
		data = transcodeAppPayload(m.data, m.src, l.region)
	}
	if m.reliable {
		l.sendDWC(out, m.kind, data)
	} else {
		l.sendRawUnreliable(out, data)
	}
}

// sendDWC frames a reliable message the DWC way: an 8-byte header with the NEW total length, then the data in
// chunks of at most dwcChunk, each its own GT2 reliable message.
func (l *link) sendDWC(out *[]outPacket, kind uint16, data []byte) {
	hdr := make([]byte, 8)
	binary.LittleEndian.PutUint32(hdr[0:4], uint32(len(data)))
	binary.LittleEndian.PutUint16(hdr[4:6], kind)
	hdr[6], hdr[7] = 'D', 'T'
	l.enqueueReliable(out, gt2.TypeAppReliable, hdr)
	for i := 0; i < len(data); i += dwcChunk {
		end := i + dwcChunk
		if end > len(data) {
			end = len(data)
		}
		l.enqueueReliable(out, gt2.TypeAppReliable, append([]byte(nil), data[i:end]...))
	}
}

// sendRawUnreliable sends a raw unreliable datagram (§5: no GT2 header; a leading fe fe is escaped).
func (l *link) sendRawUnreliable(out *[]outPacket, data []byte) {
	if len(data) >= 2 && data[0] == 0xfe && data[1] == 0xfe {
		data = append([]byte{0xfe, 0xfe}, data...)
	}
	*out = append(*out, outPacket{data: append([]byte(nil), data...), addr: l.addr})
}

// flushQueued sends everything held for this link's console once it finishes its handshake.
func (l *link) flushQueued(out *[]outPacket) {
	if l.pr != nil {
		l.queued = append(l.pr.pendingFor[l.idx], l.queued...)
		l.pr.pendingFor[l.idx] = nil
	}
	q := l.queued
	l.queued = nil
	for _, m := range q {
		l.sendMessage(out, m)
	}
}

// retransmit resends unacked reliable messages older than the timeout.
func (l *link) retransmit(out *[]outPacket, now time.Time, timeout time.Duration) {
	for _, m := range l.pending {
		if now.Sub(m.lastSent) >= timeout {
			m.lastSent = now
			m.resent = true
			if rc := l.rec(); rc != nil {
				rc.legs[l.idx].retransmits++
			}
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
