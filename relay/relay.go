package relay

import (
	"math/rand"
	"net"
	"sync"
	"time"

	"wwfc/logging"
	"wwfc/relay/xplay"
)

// Package relay is the server-side cross-region relay (docs/online/CROSS_REGION_RELAY.md). For a match
// between a stock US (VDEE) and JP (VDEJ) console, natneg rewrites each NN_CONNECT so both consoles aim
// their GT2 connection at this relay instead of each other. The relay terminates GT2 as the acceptor on
// each link (link.go / relay/gt2), pairs the two links by profile id, forwards application traffic
// between them, and transcodes the one battle packet whose layout differs (relay/xplay). Same-region
// matches never touch the relay. Nothing is ever sent to a console except standard GT2.

type netAddr = *net.UDPAddr

// pair is one registered cross-region match: the two profile ids, their regions, the two links as they
// connect, and any app payloads that arrived for a link before it finished its handshake.
type pair struct {
	pidA, pidB uint32
	regA, regB xplay.Region
	links      [2]*link
	pendingFor [2][]queuedMsg
	created    time.Time
	rec        *recorder // batch 75: timing + message log for this match
	judged     bool      // batch 76: counted once by the safety switch (connected or failed)
	superseded bool      // a newer registration for the same profiles replaced this one before it connected
}

// Batch 76 safety switch for relay_all. Same-region matches only go through the relay to be recorded, so if
// relayed matches stop connecting, same-region pairs go back to direct P2P by themselves: after breakerTrips
// relayed matches in a row fail to connect, same-region relaying pauses for breakerPause. Cross-region pairs
// always relay (direct, they crash). A success resets the count.
var (
	connectGrace = 90 * time.Second // a registered match not up (both consoles through the handshake and talking) by then failed
	breakerTrips = 3
	breakerPause = 30 * time.Minute
)

// Bounds for the public relay port. idleTimeout drops a link that has gone quiet (a live GT2 battle sends
// keepalives well within this); pairTTL forgets a registered match the consoles never connected for;
// maxLinks caps concurrent links so a spoofed-source flood cannot exhaust memory. FFC's real cross-region
// volume is a handful at once, so these never limit real play.
// vars (not consts) so tests can shrink them.
var (
	idleTimeout = 90 * time.Second
	pairTTL     = 5 * time.Minute
	maxLinks    = 4096
)

// Relay owns the UDP endpoint and all live links. A single mutex guards every map and all link state;
// network writes are collected while held and flushed after unlocking, so no I/O happens under the lock.
type Relay struct {
	mu    sync.Mutex
	conn  *net.UDPConn
	pairs map[uint32]*pair
	links map[string]*link
	rng   *rand.Rand

	active  map[*pair]bool // every registered match not yet finished, for recording (batch 75)
	arrival time.Time      // when the datagram being dispatched was read (relay processing time)

	fails      int       // relayed matches in a row that failed to connect (batch 76)
	pauseUntil time.Time // same-region relaying paused until then

	endpoint string // public ip:port natneg hands the consoles as the peer address
	timeout  time.Duration
	tickEvy  time.Duration
	stop     chan struct{}
	wg       sync.WaitGroup
}

// NewRelay creates a relay. publicEndpoint is the ip:port consoles will be told to connect to (what
// natneg substitutes into NN_CONNECT); it is informational to the relay itself.
func NewRelay(publicEndpoint string) *Relay {
	return &Relay{
		pairs:    map[uint32]*pair{},
		links:    map[string]*link{},
		active:   map[*pair]bool{},
		rng:      rand.New(rand.NewSource(time.Now().UnixNano())),
		endpoint: publicEndpoint,
		timeout:  250 * time.Millisecond,
		tickEvy:  100 * time.Millisecond,
		stop:     make(chan struct{}),
	}
}

// Endpoint is the ip:port natneg substitutes into NN_CONNECT for a relayed match.
func (r *Relay) Endpoint() string { return r.endpoint }

// ExpectPair registers a cross-region match so the relay will pair the two links when the consoles
// connect. natneg calls this when it marks a session for relay (both profiles resolved via
// qr2.GameCodeOf). Safe to call again for the same match.
func (r *Relay) ExpectPair(pidA uint32, regA xplay.Region, pidB uint32, regB xplay.Region) {
	p := &pair{pidA: pidA, pidB: pidB, regA: regA, regB: regB, created: time.Now()}
	p.rec = newRecorder(p)
	p.rec.sameRegion = regA == regB
	r.mu.Lock()
	for _, old := range []*pair{r.pairs[pidA], r.pairs[pidB]} {
		if old != nil && !old.judged && old.links[0] == nil && old.links[1] == nil {
			old.superseded = true // a retry of the same match: the old registration never counts as a failure
		}
	}
	r.active[p] = true
	r.pairs[pidA] = p
	r.pairs[pidB] = p
	r.mu.Unlock()
}

// SameRegionAllowed reports whether same-region pairs may be relayed now (the batch 76 safety switch is not
// paused).
func (r *Relay) SameRegionAllowed() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return !time.Now().Before(r.pauseUntil)
}

// judge counts a match's outcome once for the safety switch. Called under the lock from tick.
func (r *Relay) judge(p *pair, now time.Time) {
	if p.judged || p.superseded {
		return
	}
	rc := p.rec
	up := rc != nil && rc.legs[0].msgsIn > 0 && rc.legs[1].msgsIn > 0
	if up {
		p.judged = true
		r.fails = 0
		return
	}
	if now.Sub(p.created) < connectGrace {
		return
	}
	p.judged = true
	r.fails++
	logging.Warn("RELAY", "a relayed match did not connect", r.fails, "in a row")
	if r.fails >= breakerTrips {
		r.fails = 0
		r.pauseUntil = now.Add(breakerPause)
		logging.Error("RELAY", "safety switch: relayed matches keep failing; same-region matches go direct for", breakerPause)
	}
}

// Listen binds the UDP endpoint and starts the read and retransmit loops.
func (r *Relay) Listen(listenAddr string) error {
	ua, err := net.ResolveUDPAddr("udp", listenAddr)
	if err != nil {
		return err
	}
	c, err := net.ListenUDP("udp", ua)
	if err != nil {
		return err
	}
	r.conn = c
	r.wg.Add(2)
	go r.readLoop()
	go r.tickLoop()
	return nil
}

// LocalAddr is the address actually bound (useful when listening on :0).
func (r *Relay) LocalAddr() net.Addr {
	if r.conn == nil {
		return nil
	}
	return r.conn.LocalAddr()
}

// Close stops the loops and the socket.
func (r *Relay) Close() {
	select {
	case <-r.stop:
	default:
		close(r.stop)
	}
	if r.conn != nil {
		_ = r.conn.Close()
	}
	r.wg.Wait()
	// Write out any match still in progress (a restart happens only on an empty server, so this is rare).
	r.mu.Lock()
	var left []*recorder
	for p := range r.active {
		if p.rec != nil && p.rec.connected && !p.rec.done {
			p.rec.done = true
			left = append(left, p.rec)
		}
		p.rec = nil
		delete(r.active, p)
	}
	r.mu.Unlock()
	now := time.Now()
	for _, rc := range left {
		rc.finish(now)
	}
}

func (r *Relay) readLoop() {
	defer r.wg.Done()
	buf := make([]byte, 2048)
	for {
		n, addr, err := r.conn.ReadFromUDP(buf)
		got := time.Now()
		if err != nil {
			select {
			case <-r.stop:
				return
			default:
				return
			}
		}
		dgram := append([]byte(nil), buf[:n]...)
		r.flush(r.dispatchAt(dgram, addr, got))
	}
}

// dispatch handles one datagram under the relay lock, recovering from any panic so a malformed packet to
// the public port can never take down the backend. Returns the datagrams to send after the lock is dropped.
func (r *Relay) dispatch(dgram []byte, addr netAddr) (out []outPacket) {
	return r.dispatchAt(dgram, addr, time.Time{})
}

// dispatchAt is dispatch with the time the datagram was read, so the relay's own processing time is measured.
func (r *Relay) dispatchAt(dgram []byte, addr netAddr, got time.Time) (out []outPacket) {
	defer func() {
		if e := recover(); e != nil {
			logging.Error("RELAY", "recovered from a panic handling a datagram:", e)
			out = nil
		}
	}()
	r.mu.Lock()
	defer r.mu.Unlock()
	r.arrival = got
	defer func() { r.arrival = time.Time{} }()
	key := addr.String()
	l := r.links[key]
	if l == nil {
		if len(r.links) >= maxLinks {
			return nil // at capacity: drop rather than grow unbounded
		}
		l = newLink(r, addr, key)
		r.links[key] = l
	}
	l.handle(dgram, &out)
	return out
}

func (r *Relay) tickLoop() {
	defer r.wg.Done()
	t := time.NewTicker(r.tickEvy)
	defer t.Stop()
	for {
		select {
		case <-r.stop:
			return
		case now := <-t.C:
			r.flush(r.tick(now))
		}
	}
}

// tick retransmits unacked reliable messages and evicts idle links and expired, never-connected pairs,
// under the lock and recovering from any panic. Returns datagrams to send after the lock is dropped.
func (r *Relay) tick(now time.Time) (out []outPacket) {
	defer func() {
		if e := recover(); e != nil {
			logging.Error("RELAY", "recovered from a panic in the tick loop:", e)
			out = nil
		}
	}()
	r.mu.Lock()
	defer r.mu.Unlock()
	for key, l := range r.links {
		if now.Sub(l.lastSeen) > idleTimeout {
			delete(r.links, key)
			if l.pr != nil && l.idx >= 0 && l.idx < 2 {
				l.pr.links[l.idx] = nil
			}
			continue
		}
		l.retransmit(&out, now, r.timeout)
	}
	for pid, p := range r.pairs {
		if now.Sub(p.created) > pairTTL && p.links[0] == nil && p.links[1] == nil {
			delete(r.pairs, pid)
		}
	}
	// A match is over once both its consoles have gone (idle-evicted above), or it never connected at all.
	for p := range r.active {
		r.judge(p, now)
		if p.links[0] != nil || p.links[1] != nil {
			continue
		}
		if (p.rec != nil && p.rec.connected) || now.Sub(p.created) > pairTTL {
			delete(r.active, p)
			rc := p.rec
			p.rec = nil // no link can reach it now; write it off the lock
			if rc != nil && rc.connected && !rc.done {
				rc.done = true
				go rc.finish(now)
			}
		}
	}
	return out
}

func (r *Relay) flush(out []outPacket) {
	for _, p := range out {
		_, _ = r.conn.WriteToUDP(p.data, p.addr)
	}
}
