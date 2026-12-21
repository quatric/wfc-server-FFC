package natneg

import (
	"encoding/binary"
	"net"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"wwfc/battlebot"
	"wwfc/ffcmatch"
	"wwfc/relay"
)

type connectRec struct {
	fakeConn
	mu   sync.Mutex
	pkts [][]byte
}

func (c *connectRec) WriteTo(p []byte, a net.Addr) (int, error) {
	c.mu.Lock()
	c.pkts = append(c.pkts, append([]byte(nil), p...))
	c.mu.Unlock()
	return len(p), nil
}

// A battle bot cookie: the host's INIT is answered with CONNECT to the relay (the bot never negotiates), resent until
// the host acks, and a console other than the host cannot use the cookie.
func TestBattleBotConnectToRelay(t *testing.T) {
	// A team pool of its own: the default pool lives under /opt on the live host only (builder review of batch 84).
	pool := filepath.Join(t.TempDir(), "teams.json")
	if err := os.WriteFile(pool, []byte(`{"teams":[{"rows":[93,128,137],"kaseki":[904,904,904],"roster_rows":[93,128,137,53,69],"roster_kaseki":[904,904,904,904,904]}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	ffcmatch.SetConfigForTest(ffcmatch.Config{BattleBot: true, BattleBotProfiles: []uint32{999000001}, BattleBotTeams: []string{pool}})
	battlebot.ResetForTest()
	defer func() { ffcmatch.SetConfigForTest(ffcmatch.Default); battlebot.ResetForTest() }()
	if err := relay.Start("127.0.0.1:0", "127.0.0.1:27903"); err != nil {
		t.Fatal(err)
	}
	defer relay.Shutdown()
	rc := &connectRec{}
	oldConn, oldPID, oldCode := natnegConn, botProfileByAddr, botGameCodeOf
	natnegConn = rc
	botProfileByAddr = func(addr string) (string, bool) {
		if addr == "127.0.0.1:20000" {
			return "600000900", true
		}
		return "600000901", true
	}
	botGameCodeOf = func(string) string { return "VDEE" }
	defer func() { natnegConn, botProfileByAddr, botGameCodeOf = oldConn, oldPID, oldCode }()

	m, err := battlebot.Begin(600000900, 999000001)
	if err != nil {
		t.Fatal(err)
	}
	m.Negotiate(0x5151, net.IPv4(127, 0, 0, 1))

	// Someone else's console with the cookie: ignored.
	s := &NATNEGSession{Open: true, Version: 3, Cookie: 0x5151, Clients: map[byte]*NATNEGClient{}}
	other := &NATNEGClient{Cookie: 0x5151, Index: 0, ConnectingIndex: 0, Result: map[byte]byte{}, NegotiateIP: "127.0.0.1:10001", ServerIP: "127.0.0.1:20001"}
	s.mutex.Lock()
	s.botConnect("test", other, m)
	s.mutex.Unlock()
	if s.RelayEndpoint != "" {
		t.Fatal("a console that is not the host got the relay")
	}

	host := &NATNEGClient{Cookie: 0x5151, Index: 0, ConnectingIndex: 0, Result: map[byte]byte{}, NegotiateIP: "127.0.0.1:10000", ServerIP: "127.0.0.1:20000"}
	s.Clients[0] = host
	s.mutex.Lock()
	s.botConnect("test", host, m)
	s.botConnect("test", host, m) // a second INIT of the same console: no second registration
	s.mutex.Unlock()
	time.Sleep(450 * time.Millisecond)
	rc.mu.Lock()
	n := len(rc.pkts)
	first := rc.pkts[0]
	rc.mu.Unlock()
	if n < 2 || first[7] != NNConnectRequest || binary.BigEndian.Uint32(first[8:12]) != 0x5151 {
		t.Fatalf("%d packets, first %x", n, first)
	}
	if ip := net.IP(first[12:16]); !ip.Equal(net.IPv4(127, 0, 0, 1)) || binary.BigEndian.Uint16(first[16:18]) != 27903 {
		t.Fatalf("CONNECT points at %v:%d, want the relay", net.IP(first[12:16]), binary.BigEndian.Uint16(first[16:18]))
	}
	if b := s.Clients[1]; b == nil || b.isMapped() || host.ConnectingIndex != 1 {
		t.Fatal("no unmapped bot client / host not connecting to it")
	}
	s.mutex.Lock()
	host.ConnectAck = true
	s.mutex.Unlock()
	time.Sleep(300 * time.Millisecond)
	rc.mu.Lock()
	n2 := len(rc.pkts)
	rc.mu.Unlock()
	time.Sleep(300 * time.Millisecond)
	rc.mu.Lock()
	defer rc.mu.Unlock()
	if len(rc.pkts) != n2 {
		t.Fatal("CONNECT still resent after the host's ack")
	}
	// A failed report ends the match.
	botReport(0x5151, 0)
	if !m.Ended() {
		t.Fatal("failed NATNEG did not end the bot match")
	}
}
