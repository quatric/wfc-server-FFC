package qr2

import (
	"net"
	"testing"
)

func TestCookieLink(t *testing.T) {
	const a, b, c = 0x120000000001, 0x120000000002, 0x120000000003
	at := func(ip string, id uint64) *Session {
		return &Session{Authenticated: true, SearchID: id, Addr: net.UDPAddr{IP: net.ParseIP(ip), Port: 5000}}
	}
	host, guest, other := at("203.0.113.10", a), at("203.0.113.20", b), at("203.0.113.30", c)
	mutex.Lock()
	sessions[a], sessions[b], sessions[c] = host, guest, other
	mutex.Unlock()
	defer func() {
		mutex.Lock()
		delete(sessions, a)
		delete(sessions, b)
		delete(sessions, c)
		mutex.Unlock()
	}()
	check := func(step, from, want string) {
		t.Helper()
		if got := cookieLink(from, host); got != want {
			t.Errorf("%s, from %s: %q, want %q", step, from, got, want)
		}
	}
	check("nothing yet", "203.0.113.20:4000", "session")
	check("nothing yet", "203.0.113.99:4000", "none")
	check("the receiver itself", "203.0.113.10:4000", "none")
	check("no port", "203.0.113.20", "session")
	check("not an address", "x", "none")
	guest.ReservationID = host.SearchID
	check("guest reserved", "203.0.113.20:4000", "reservation")
	check("guest reserved", "203.0.113.30:4000", "session")
	guest.ReservationID, host.ReservationID = 0, guest.SearchID
	check("host reserved", "203.0.113.20:4000", "reservation")
	host.ReservationID = 0
	g := &Group{}
	guest.groupPointer, host.groupPointer = g, g
	check("same group", "203.0.113.20:4000", "group")
	check("same group", "203.0.113.30:4000", "session")
	guest.ReservationID = host.SearchID
	check("group and reservation", "203.0.113.20:4000", "group")
	guest.ReservationID = 0
	// Two consoles behind one address: the one in the match counts.
	other.Addr.IP = guest.Addr.IP
	check("shared address", "203.0.113.20:4000", "group")
	guest.Authenticated = false
	check("not authenticated", "203.0.113.20:4000", "session")
	guest.Authenticated, guest.groupPointer = true, nil
	guest.ReservationID = host.SearchID
	check("shared address, one reserved", "203.0.113.20:4000", "reservation")
}
