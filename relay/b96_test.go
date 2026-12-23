package relay

import (
	"bufio"
	"compress/gzip"
	"encoding/hex"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"wwfc/battlebot"
	"wwfc/ffcmatch"
	"wwfc/relay/gt2"
	"wwfc/relay/xplay"
)

// Batch 96: a socket at one player's address never claims the other player's place, even when it sent the pings.
func TestClaimOtherPlayer(t *testing.T) {
	r := registeredRelay() // 100 at .1, 200 at .2
	var p *pair
	for p = range r.active {
	}
	a2, b, third := udp("198.51.100.1", 9), udp("198.51.100.2", 1), udp("192.0.2.7", 1)
	r.dispatch(natPing(3, 77, 0), a2)
	r.dispatch(natPing(3, 77, 0), third)
	for _, tc := range []struct {
		pid  uint32
		addr *net.UDPAddr
		ok   bool
	}{{100, a2, true}, {200, a2, false}, {200, b, true}, {100, b, false}, {100, third, true}, {200, third, true}} {
		if got := r.mayClaim(p, tc.pid, tc.addr); got != tc.ok {
			t.Errorf("%d from %v: %v", tc.pid, tc.addr, got)
		}
	}
}

func TestKind2FirstWord(t *testing.T) {
	long := make([]byte, 28)
	longBad := append([]byte{1}, long[1:]...)
	for _, tc := range []struct {
		body []byte
		ok   bool
	}{{[]byte{1, 0, 0, 0}, true}, {[]byte{0, 0, 0, 0}, false}, {[]byte{2, 0, 0, 0}, false}, {long, true}, {longBad, false}} {
		if dwcBodyOK(2, tc.body) != tc.ok {
			t.Errorf("%x: want %v", tc.body, tc.ok)
		}
	}
}

// The safety switch needs three failures among different players.
func TestBreakerDifferentPlayers(t *testing.T) {
	t.Cleanup(func() { ffcmatch.SetConfigForTest(ffcmatch.Default) })
	fail := func(r *Relay, a, b uint32) {
		r.ExpectPair(a, xplay.US, b, xplay.US)
		for p := range r.active {
			if p.pidA == a && p.pidB == b {
				p.created = time.Now().Add(-connectGrace - time.Second)
				r.judge(p, time.Now())
			}
		}
	}
	r := NewRelay("")
	for i := 0; i < 5; i++ {
		fail(r, 1, uint32(2+i))
	}
	if !r.SameRegionAllowed() || r.fails != 1 {
		t.Fatalf("one player's failures: allowed %v, fails %d", r.SameRegionAllowed(), r.fails)
	}
	fail(r, 20, 21)
	fail(r, 30, 31)
	if r.SameRegionAllowed() {
		t.Fatal("three failures among different players did not pause")
	}
}

// With "server" a report is judged only after the other console had time to reach the relay.
func TestReportJudgedLater(t *testing.T) {
	old := fallbackSettle
	fallbackSettle = 50 * time.Millisecond
	t.Cleanup(func() { fallbackSettle = old; resetFallback(); ffcmatch.SetConfigForTest(ffcmatch.Default) })
	c := ffcmatch.Default
	c.RelayFallback = "server"
	ffcmatch.SetConfigForTest(c)
	resetFallback()
	r := liveRelay(t)
	r.ExpectPairCookie(77, 100, xplay.US, 200, xplay.US)
	ReportFailed(77, 100, 200, "test")
	if DirectFallback(100, 200) {
		t.Fatal("judged at once")
	}
	r.dispatch(natPing(3, 77, 0), udp("198.51.100.2", 1)) // the other console's ping arrives a moment later
	time.Sleep(150 * time.Millisecond)
	if Default() == r && DirectFallback(100, 200) {
		t.Fatal("marked although a console was heard")
	}
	ReportFailed(78, 300, 400, "test") // nobody heard
	time.Sleep(150 * time.Millisecond)
	if !DirectFallback(300, 400) {
		t.Fatal("a silent failure was not marked")
	}
}

// A connection answers its challenge once, a dead one takes nothing, and a match that ends takes the half-open dial with
// it, so an immediate retry is dialled.
func TestRetryAfterUnansweredDial(t *testing.T) {
	RecordDir = ""
	r := registeredRelay()
	defer r.finishing.Wait()
	host, guest := udp("198.51.100.1", 1), udp("198.51.100.2", 1)
	attempt := func() (dialled bool) {
		r.dispatch(natPing(3, 77, 0), host)
		r.dispatch(natPing(3, 77, 0), guest)
		out := r.dispatch(challengeFrom(r), host)
		f, ok := gt2.ParseControl(out[0].data, 0)
		if !ok || f.Type != gt2.TypeServerChallenge {
			t.Fatalf("no ServerChallenge: %x", out[0].data)
		}
		resp := gt2.GetResponse(f.Payload[gt2.ChallengeLen:2*gt2.ChallengeLen], r.rng)
		r.dispatch(gt2.BuildReliable(0, gt2.TypeClientResponse, 1, 1, append(resp, "100\x00"...)), host)
		l := r.links[host.String()]
		if l == nil || !l.accepted {
			t.Fatal("the host was not accepted")
		}
		for _, o := range r.tick(time.Now()) {
			dialled = dialled || o.addr.String() == guest.String()
		}
		return dialled
	}
	if !attempt() {
		t.Fatal("the waiting console was not dialled")
	}
	r.dispatch(gt2.BuildReliable(0, gt2.TypeClose, 2, 2, nil), host)
	if l := r.links[guest.String()]; l != nil && !l.dead {
		t.Fatal("the half-open dial outlived its match")
	}
	r.tick(time.Now())
	r.ExpectPairFrom(77, 100, host.IP, xplay.US, 200, guest.IP, xplay.JP)
	if !attempt() {
		t.Fatal("the retry was not dialled")
	}
}

// With real relay records (FFC_RELAY_RECORDS, see TestMessageChecksOnRecords): every preview a US console sent is read,
// and the three vivosaurs it then fields are in it.
func TestLobbyRowsOnRecords(t *testing.T) {
	dir := os.Getenv("FFC_RELAY_RECORDS")
	if dir == "" {
		t.Skip("FFC_RELAY_RECORDS not set")
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*.jsonl.gz"))
	previews, setups := 0, 0
	for _, f := range files {
		fh, err := os.Open(f)
		if err != nil {
			t.Fatal(err)
		}
		zr, err := gzip.NewReader(fh)
		if err != nil {
			t.Fatal(err)
		}
		var rows [2][5]int
		var regs [2]xplay.Region
		sc := bufio.NewScanner(zr)
		sc.Buffer(nil, 16<<20)
		for sc.Scan() {
			var l struct {
				Summary *Summary `json:"summary"`
				From    int      `json:"from"`
				Kind    int      `json:"kind"`
				Rel     bool     `json:"rel"`
				Hex     string   `json:"hex"`
			}
			bad := json.Unmarshal(sc.Bytes(), &l) != nil
			if !bad && l.Summary != nil {
				for i := range regs {
					if l.Summary.Legs[i].Region == "JP" {
						regs[i] = xplay.JP
					}
				}
			}
			if bad || l.Kind != 1 || !l.Rel || strings.Contains(f, "_999") && l.From == 1 {
				continue
			}
			b, _ := hex.DecodeString(l.Hex)
			b, bad = transcodeAppPayload(b, true, regs[l.From], xplay.US) // as the bot reads it
			if bad {
				t.Error("a message could not be converted")
			}
			for _, g := range gameFrames(b) {
				switch g.id {
				case idTeam:
					r, ok := battlebot.LobbyRows(g.body)
					if !ok {
						t.Errorf("a preview was not readable: %v", r)
					}
					rows[l.From] = r
					previews++
				case idVivosaur:
					if v := int(g.body[0x10+0x58]); !slices.Contains(rows[l.From][:], v) {
						t.Errorf("fielded %d, preview %v", v, rows[l.From])
					}
					setups++
				}
			}
		}
		fh.Close()
	}
	t.Logf("%d previews, %d fielded vivosaurs", previews, setups)
}

// Batch 97: the dial for a new match replaces an old outbound link only when that one is not in use.
func TestDialKeepsLiveLink(t *testing.T) {
	for _, tc := range []struct {
		name              string
		accepted, replace bool
		silent            time.Duration
	}{{"half-open", false, true, 0}, {"in use", true, false, 0}, {"silent", true, true, liveTakeover + time.Second}} {
		r := registeredRelay()
		host, guest := udp("198.51.100.1", 1), udp("198.51.100.2", 1)
		r.dispatch(natPing(3, 77, 0), guest)
		var p *pair
		for p = range r.active {
		}
		old := newLink(r, guest, guest.String())
		old.outbound, old.prefixKnown, old.accepted = true, true, tc.accepted
		old.lastSeen = time.Now().Add(-tc.silent)
		old.pr, old.idx = &pair{}, 0
		r.links[guest.String()] = old
		h := newLink(r, host, host.String())
		h.accepted, h.pr, h.idx = true, p, 0
		p.links[0], p.firstAccept = h, time.Now().Add(-time.Second)
		var out []outPacket
		r.maybeDial(p, time.Now(), &out)
		if got := r.links[guest.String()] != old; got != tc.replace {
			t.Errorf("%s: replaced %v, want %v", tc.name, got, tc.replace)
		}
	}
}
