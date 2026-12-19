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
}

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
	r.mu.Lock()
	r.pairs[pidA] = p
	r.pairs[pidB] = p
	r.mu.Unlock()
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
}

func (r *Relay) readLoop() {
	defer r.wg.Done()
	buf := make([]byte, 2048)
	for {
		n, addr, err := r.conn.ReadFromUDP(buf)
		if err != nil {
			select {
			case <-r.stop:
				return
			default:
				return
			}
		}
		dgram := append([]byte(nil), buf[:n]...)
		r.flush(r.dispatch(dgram, addr))
	}
}

// dispatch handles one datagram under the relay lock, recovering from any panic so a malformed packet to
// the public port can never take down the backend. Returns the datagrams to send after the lock is dropped.
func (r *Relay) dispatch(dgram []byte, addr netAddr) (out []outPacket) {
	defer func() {
		if e := recover(); e != nil {
			logging.Error("RELAY", "recovered from a panic handling a datagram:", e)
			out = nil
		}
	}()
	r.mu.Lock()
	defer r.mu.Unlock()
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
	return out
}

func (r *Relay) flush(out []outPacket) {
	for _, p := range out {
		_, _ = r.conn.WriteToUDP(p.data, p.addr)
	}
}
