package relay

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"net"
	"time"

	"wwfc/logging"
	"wwfc/relay/gt2"
)

// Batch 78: answer natneg's connect ping as the peer would.
//
// After the natneg server sends NN_CONNECT (natneg/connect.go: header + peer ip + peer port + 2 bytes), each console
// checks the peer address it was given by sending NN_CONNECT_PING (type 0x07) from its game socket to that address,
// and reports natneg success only once it has both received a ping from that address and seen the peer say it got
// its ping (the "gotyourdata" byte). For a relayed match that address is this relay, and the relay used to speak
// only GT2, so the pings were dropped and both consoles reported failure (first live relayed match, 2026-12-19
// 19:25Z: NN_REPORT result 0 from both after ~6 s). The relay now replies to every ping from the address it came
// from, with the same version and cookie, as a peer that has received the console's data. GT2 then starts on the
// same socket as before.
//
// Wire layout (same body as NN_CONNECT, the natneg ConnectPacket):
//
//	0  fd fc 1e 66 6a b2  magic
//	6  version
//	7  type (0x07 = NN_CONNECT_PING)
//	8  cookie (4 bytes, echoed)
//	12 remote ip (4) + remote port (2, big-endian): the address the sender sees for its peer
//	18 gotyourdata (1 = I have received your ping)
//	19 finished (1 = this side is done; pings marked finished get no reply)

var natnegMagic = []byte{0xfd, 0xfc, 0x1e, 0x66, 0x6a, 0xb2}

const (
	nnConnectPing  = 0x07
	natPingLen     = 20
	natGotYourData = 1
	natFinished    = 1 // batch 78: the relay is a peer that has already finished (see natPingReply)
)

// isNatneg reports whether a datagram is a natneg packet (by its magic). GT2 datagrams start fe fe (or a 2-byte
// prefix then fe fe) and raw game data never starts with this magic in practice; it is checked before any GT2
// handling either way.
func isNatneg(dgram []byte) bool {
	return len(dgram) >= 12 && bytes.Equal(dgram[:6], natnegMagic)
}

// natPingReply builds the relay's answer to a console's NN_CONNECT_PING, or nil for any other natneg packet (or a
// malformed ping). from is where the ping came from: the reply tells the console that is the address its "peer"
// sees for it, which is what a real peer would put there.
func natPingReply(dgram []byte, from *net.UDPAddr) []byte {
	if !isNatneg(dgram) || len(dgram) < natPingLen || dgram[7] != nnConnectPing {
		return nil
	}
	if dgram[19] != 0 {
		// Batch 78 (natneg.c): a finished peer only answers pings marked not-finished. Answering a finished ping
		// would make the console ping back, and every ping it sends pushes its own finish deadline out, so the
		// two would ping each other forever and the console would never report success.
		return nil
	}
	out := make([]byte, 0, natPingLen)
	out = append(out, natnegMagic...)
	out = append(out, dgram[6], nnConnectPing) // version echoed
	out = append(out, dgram[8:12]...)          // cookie echoed
	ip4 := net.IPv4zero.To4()
	port := uint16(0)
	if from != nil {
		if v4 := from.IP.To4(); v4 != nil {
			ip4 = v4
		}
		port = uint16(from.Port)
	}
	out = append(out, ip4...)
	out = binary.BigEndian.AppendUint16(out, port)
	out = append(out, natGotYourData, natFinished)
	return out
}

// noteUnknown logs a datagram the relay could not recognise (not natneg, not GT2) from an address with no
// handshake yet: its length and first 16 bytes, no address. The first live relayed match failed on exactly such
// packets (natneg pings) being dropped in silence. At most unknownPerMin lines a minute. Called under the lock.
const unknownPerMin = 20

func (r *Relay) noteUnknown(dgram []byte) {
	now := time.Now()
	if now.Sub(r.unknownWindow) > time.Minute {
		r.unknownWindow, r.unknownLogged = now, 0
	}
	if r.unknownLogged >= unknownPerMin {
		return
	}
	r.unknownLogged++
	n := len(dgram)
	if n > 16 {
		n = 16
	}
	logging.Warn("RELAY", "unrecognised datagram before handshake, len", len(dgram), "starts", hex.EncodeToString(dgram[:n]))
}

// isNatPing reports whether a natneg packet is a connect ping with a cookie (the dial fallback uses its source).
func isNatPing(dgram []byte) bool {
	return isNatneg(dgram) && len(dgram) >= natPingLen && dgram[7] == nnConnectPing
}

// Dial fallback (batch 78). The DWC side that hosts a 2-player match may only listen for its opponent's GT2
// connection rather than connect itself (unconfirmed: the decomp spec says both connect, the GameSpy SDK suggests
// only the joining side does). The relay only accepted, so a host that only listens would never be reached. So
// when one console of a match has connected and the other has not started any GT2 connection within dialDelay,
// the relay connects to the other one itself, at the game socket its natneg pings came from, as that console's
// opponent. If both consoles connect themselves, this never fires.
var dialDelay = 1500 * time.Millisecond

const maxPingCookies = 4096

// notePingAddr remembers a console's game socket for a natneg session (at most two per cookie).
func (r *Relay) notePingAddr(cookie uint32, addr *net.UDPAddr) {
	as := r.pingAddrs[cookie]
	for _, a := range as {
		if a.String() == addr.String() {
			return
		}
	}
	if len(as) >= 2 || (as == nil && len(r.pingAddrs) >= maxPingCookies) {
		return
	}
	r.pingAddrs[cookie] = append(as, &net.UDPAddr{IP: append(net.IP(nil), addr.IP...), Port: addr.Port})
}

// maybeDial connects out to the console of p that has not connected, when the fallback applies. Under the lock.
func (r *Relay) maybeDial(p *pair, now time.Time, out *[]outPacket) {
	if p.dialed || !p.hasCookie || p.firstAccept.IsZero() || now.Sub(p.firstAccept) < dialDelay {
		return
	}
	var have *link
	missing := -1
	for i, l := range p.links {
		switch {
		case l != nil && l.accepted:
			have = l
		case l == nil:
			missing = i
		}
	}
	if have == nil || missing < 0 {
		return
	}
	for _, a := range r.pingAddrs[p.cookie] {
		key := a.String()
		if key == have.addrKey || r.links[key] != nil {
			continue // the connected console itself, or the other one has started connecting
		}
		p.dialed = true
		l := newLink(r, a, key)
		l.prefixKnown, l.outbound = true, true
		r.links[key] = l
		pid := p.pidA
		if missing == 1 {
			pid = p.pidB
		}
		l.bindToPair(pid)
		l.clientChallenge = gt2.GenChallenge(r.rng)
		l.enqueueReliable(out, gt2.TypeClientChallenge, l.clientChallenge)
		logging.Notice("RELAY", "a console did not connect; the relay is connecting to it")
		return
	}
}
