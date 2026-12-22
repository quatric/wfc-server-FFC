package qr2

import (
	"net"
	"testing"
	"time"
	"wwfc/common"
)

// Batch 102: heartbeats of a session that hasn't answered yet don't each start their own resends.
func TestOneChallengeLoopPerSession(t *testing.T) {
	srv, console := udp97(t), udp97(t)
	addr := *console.LocalAddr().(*net.UDPAddr)
	key := makeLookupAddr(addr.String())
	t.Cleanup(func() {
		mutex.Lock()
		removeSession(key, false)
		mutex.Unlock()
	})
	const n = 20
	for i := 0; i < n; i++ {
		buf := make([]byte, 1024)
		buf[0], buf[4] = 3, 9
		waitGroup.Add(1)
		handleConnection(srv, addr, buf, 5)
	}
	got, b := 0, make([]byte, 512)
	_ = console.SetReadDeadline(time.Now().Add(3500 * time.Millisecond))
	for {
		if _, _, err := console.ReadFrom(b); err != nil {
			break
		}
		got++
	}
	if got < n+2 || got > n+5 { // one answer each, and one loop sending once a second
		t.Fatalf("%d packets sent for %d heartbeats", got, n)
	}
}

// Batch 102: a player who joins another match leaves the old one with the join index it had there.
func TestMoveBetweenGroupsClearsOldIndex(t *testing.T) {
	mutex.Lock()
	host, guest := session97("198.51.100.1", 41001, "9101", 1), session97("198.51.100.2", 41002, "9102", 2)
	other := session97("198.51.100.3", 41003, "9103", 3)
	drop97(t, host, guest, other)
	pair97(host, guest, "OLD102")
	processResvOK("T", 90, common.MatchCommandDataReservation{}, common.MatchCommandDataResvOK{GroupID: 5}, other, guest)
	defer mutex.Unlock()
	if guest.groupPointer != other.groupPointer || host.groupPointer == guest.groupPointer {
		t.Fatal("the guest did not move")
	}
	if _, left := host.Data["+conn_1"]; left {
		t.Fatal("the old host still has the guest's connection mark")
	}
	if guest.Data["+joinindex"] == "" || other.Data["+conn_"+guest.Data["+joinindex"]] != "1" {
		t.Fatal("the new match has no connection mark")
	}
	for _, s := range []*Session{host, guest, other} {
		s.removeFromGroup(false)
	}
}

// Batch 103: first heartbeats that arrive together all get the session's one challenge, also from the resends.
func TestFirstHeartbeatsShareOneChallenge(t *testing.T) {
	srv, console := udp97(t), udp97(t)
	addr := *console.LocalAddr().(*net.UDPAddr)
	key := makeLookupAddr(addr.String())
	mutex.Lock()
	s := session97("127.0.0.1", addr.Port, "9201", 7)
	s.Authenticated = false
	early := *s // both heartbeats saw the session before it had a challenge
	mutex.Unlock()
	drop97(t, s)
	sendChallenge(srv, addr, early, key)
	sendChallenge(srv, addr, early, key)
	mutex.Lock()
	want := string(challengeRequest(7, s.Challenge))
	mutex.Unlock()
	b := make([]byte, 512)
	_ = console.SetReadDeadline(time.Now().Add(2500 * time.Millisecond))
	got := 0
	for {
		n, _, err := console.ReadFrom(b)
		if err != nil {
			break
		}
		if got++; string(b[:n]) != want {
			t.Fatalf("packet %d: %q, want %q", got, b[:n], want)
		}
	}
	if got < 3 {
		t.Fatalf("%d packets", got)
	}
}
