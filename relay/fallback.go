package relay

import (
	"sync"
	"time"

	"wwfc/logging"
)

// Batch 79 (owner 2026-12-19: "have it be automatic and be as fast as possible so they can immediately retry and
// connect"): per-pair fallback to direct. When a relayed same-region match fails, that pair's next attempt goes
// straight to the other console, so a retry connects. A failure is marked as soon as it is known:
//   - natneg: a console reports NN_REPORT result != 1 for a relayed session (about 6 s in), natneg/report.go;
//   - relay: natneg succeeded but the two GT2 links are not both up within fallbackGTWait (tick).
// The mark lasts fallbackFor, then that pair is relayed again. Cross-region pairs never fall back: direct, they
// crash. Kept at package level so natneg can read it whatever relay instance is running.

var (
	fallbackFor    = 30 * time.Minute
	fallbackGTWait = 12 * time.Second // DWC drops a connection after 20 s with nothing received
	fallbackMax    = 4096
)

var (
	fallbackMu    sync.Mutex
	fallbackUntil = map[[2]uint32]time.Time{}
	fallbackWhy   = map[[2]uint32]string{} // batch 89: the why of the pair's mark, for its next battle record (FallbackWhy)
)

func pairKey(a, b uint32) [2]uint32 {
	if a > b {
		a, b = b, a
	}
	return [2]uint32{a, b}
}

// MarkDirect sends this pair's next same-region attempts direct for fallbackFor. why is logged (no addresses).
func MarkDirect(a, b uint32, why string) {
	if a == 0 || b == 0 || a == b {
		return
	}
	now := time.Now()
	fallbackMu.Lock()
	k := pairKey(a, b)
	_, already := fallbackUntil[k]
	if len(fallbackUntil) >= fallbackMax {
		for key, until := range fallbackUntil {
			if now.After(until) {
				delete(fallbackUntil, key)
				delete(fallbackWhy, key)
			}
		}
	}
	if len(fallbackUntil) < fallbackMax || already {
		fallbackUntil[k] = now.Add(fallbackFor)
		fallbackWhy[k] = why
	}
	fallbackMu.Unlock()
	if !already {
		logging.Notice("RELAY", "fallback: the next attempt for this pair goes direct:", why)
	}
}

// DirectFallback reports whether this pair is marked to go direct now.
func DirectFallback(a, b uint32) bool {
	fallbackMu.Lock()
	defer fallbackMu.Unlock()
	until, ok := fallbackUntil[pairKey(a, b)]
	if ok && time.Now().After(until) {
		delete(fallbackUntil, pairKey(a, b))
		delete(fallbackWhy, pairKey(a, b))
		return false
	}
	return ok
}

// FallbackWhy (batch 89): why this pair was last marked to go direct ("" if it is not marked). No addresses.
func FallbackWhy(a, b uint32) string {
	fallbackMu.Lock()
	defer fallbackMu.Unlock()
	if _, ok := fallbackUntil[pairKey(a, b)]; !ok {
		return ""
	}
	return fallbackWhy[pairKey(a, b)]
}

// checkGTUp marks a same-region pair for fallback when natneg handed both consoles the relay but the GT2
// connection is not up on both links within fallbackGTWait. Called from tick under the relay lock.
func (r *Relay) checkGTUp(p *pair, now time.Time) {
	if p.fellBack || p.regA != p.regB || p.superseded || p.bot != nil || now.Sub(p.created) < fallbackGTWait {
		return
	}
	if p.links[0] != nil && p.links[0].accepted && p.links[1] != nil && p.links[1].accepted {
		return
	}
	if p.rec != nil && p.rec.legs[0].msgsIn > 0 && p.rec.legs[1].msgsIn > 0 {
		return // it did connect (links may since have closed)
	}
	p.fellBack = true
	go MarkDirect(p.pidA, p.pidB, "relay connection not up in time")
}
