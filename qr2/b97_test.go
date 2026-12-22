package qr2

import (
	"net"
	"sync/atomic"
	"testing"
	"time"

	"github.com/linkdata/deadlock"
	"gvisor.dev/gvisor/pkg/sleep"
)

func session97(ip string, port int, pid string, sid uint32) *Session {
	s := &Session{SessionID: sid, SearchID: uint64(port), Authenticated: true, LastKeepAlive: time.Now().Unix(),
		Data: map[string]string{"gamename": "dental2ds", "dwc_pid": pid, "dwc_mtype": "0"},
		Addr: net.UDPAddr{IP: net.ParseIP(ip).To4(), Port: port}, messageMutex: &deadlock.Mutex{}, messageAckWaker: &sleep.Waker{}, messageAckKey: &atomic.Uint64{}}
	p := parsePid(pid)
	l := &LoginInfo{ProfileID: p, GameCode: "VDEE", FriendKeyGame: "VDEE", GPPublicIP: ip + ":1", DeviceAuthenticated: true, session: s}
	s.login = l
	logins[p] = l
	sessions[makeLookupAddr(s.Addr.String())] = s
	sessionBySearchID[s.SearchID] = s
	sessionsByIP[ip]++
	return s
}
func pair97(a, b *Session, name string) {
	g := &Group{GroupName: name, GameName: "dental2ds", CreateTime: time.Now(), server: a, players: map[*Session]bool{a: true, b: true}}
	groups[name] = g
	a.groupPointer, b.groupPointer, a.GroupName, b.GroupName = g, g, name, name
	a.Data["+joinindex"], b.Data["+joinindex"] = "0", "1"
	a.Data["+conn_1"], b.Data["+conn_0"] = "2", "2"
}
func udp97(t *testing.T) net.PacketConn {
	c, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func drop97(t *testing.T, ss ...*Session) {
	t.Cleanup(func() {
		mutex.Lock()
		defer mutex.Unlock()
		for _, s := range ss {
			removeSession(makeLookupAddr(s.Addr.String()), false)
			delete(logins, parsePid(s.Data["dwc_pid"]))
		}
	})
}

// Batch 97: a new address that names a player's profile gets it only once it has answered its challenge.
func TestClaimAfterChallenge(t *testing.T) {
	v, o := session97("127.0.0.1", 40001, "7001", 1), session97("198.51.100.9", 40002, "7002", 2)
	drop97(t, v, o)
	pair97(v, o, "EVICT")
	login := v.login
	pkt := append([]byte{3, 9, 9, 9, 9}, []byte("gamename\x00dental2ds\x00dwc_pid\x007001\x00publicip\x001\x00")...)
	buf := make([]byte, 1024)
	copy(buf, pkt)
	from := net.UDPAddr{IP: net.ParseIP("127.0.0.1").To4(), Port: 50999}
	waitGroup.Add(1)
	handleConnection(udp97(t), from, buf, len(pkt))

	mutex.Lock()
	defer mutex.Unlock()
	n := sessions[makeLookupAddr(from.String())]
	if n == nil || login.session != v || v.groupPointer == nil || n.login != login {
		t.Fatalf("before the answer: new session %v, player's session kept %v, in its group %v", n != nil, login.session == v, v.groupPointer != nil)
	}
	n.Authenticated = true
	n.claimProfile("TEST")
	if login.session != n || sessions[makeLookupAddr(v.Addr.String())] != nil {
		t.Fatal("after the answer the new session must replace the old one")
	}
	removeSession(makeLookupAddr(from.String()), false)
	if login.session != nil {
		t.Fatal("removed session still attached")
	}
}

// A claim that is never proven leaves the player's session attached when it is dropped.
func TestUnprovenClaimDropped(t *testing.T) {
	v := session97("127.0.0.1", 40011, "7011", 1)
	drop97(t, v)
	mutex.Lock()
	defer mutex.Unlock()
	c := &Session{Data: map[string]string{"gamename": "dental2ds"}, Addr: net.UDPAddr{IP: net.ParseIP("127.0.0.1").To4(), Port: 40012},
		messageMutex: &deadlock.Mutex{}, messageAckWaker: &sleep.Waker{}, messageAckKey: &atomic.Uint64{}}
	sessions[makeLookupAddr(c.Addr.String())] = c
	sessionsByIP["127.0.0.1"]++
	if !c.setProfileID("TEST", "7011", "127.0.0.1") {
		t.Fatal("claim refused")
	}
	login := v.login
	removeSession(makeLookupAddr(c.Addr.String()), false)
	if login.session != v || v.login != login {
		t.Fatal("dropping the claim detached the player's session")
	}
}

// A status takes only the player's own session out of its group, whatever address the client gave before.
func TestGPStatusOwnSessionOnly(t *testing.T) {
	v, a := session97("198.51.100.29", 42001, "7201", 1), session97("198.51.100.30", 42002, "7202", 2)
	drop97(t, v, a)
	pair97(v, a, "GPST")
	ProcessGPStatusUpdate(7202, makeLookupAddr(v.Addr.String()), "1")
	if v.groupPointer == nil || a.groupPointer == nil {
		t.Fatal("another player's session left its group")
	}
	ProcessGPStatusUpdate(7202, makeLookupAddr(a.Addr.String()), "1")
	if a.groupPointer != nil || v.groupPointer == nil {
		t.Fatal("the player's own status must take it out, and only it")
	}
}
