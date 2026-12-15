package gpcm

import (
	"net"
	"testing"
	"wwfc/database"
)

// Batch 42: same network = the same IPv4 /24 or IPv6 /64 (live address first, else users.last_ip_address).
func TestSameNetworkAddr(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"203.0.113.5", "203.0.113.200", true},
		{"203.0.113.5", "203.0.114.5", false},
		{"2001:db8:1:2::1", "2001:db8:1:2:ffff::9", true},
		{"2001:db8:1:2::1", "2001:db8:1:3::1", false},
		{"::ffff:203.0.113.5", "203.0.113.9", true},
		{"203.0.113.5", "2001:db8::1", false},
		{"", "203.0.113.5", false},
	} {
		if got := SameNetworkAddr(net.ParseIP(c.a), net.ParseIP(c.b)); got != c.want {
			t.Fatalf("%s %s: %v", c.a, c.b, got)
		}
	}
	s := func(remote, last string) *GameSpySession {
		return &GameSpySession{RemoteAddr: remote, User: database.User{LastIPAddress: last}}
	}
	if !sameNetwork(s("203.0.113.5:29900", ""), s("203.0.113.77:1024", "")) || sameNetwork(s("203.0.113.5:1", ""), s("198.51.100.5:1", "")) {
		t.Fatal("live addresses")
	}
	if !sameNetwork(s("", "203.0.113.5"), s("[::ffff:203.0.113.6]:5", "")) || sameNetwork(s("", ""), s("203.0.113.5:1", "")) {
		t.Fatal("last_ip_address fallback")
	}
}

// Batch 42: same console = a shared device id (the login's or any in users.ng_device_id); shared default ids never count.
func TestSameConsole(t *testing.T) {
	s := func(dev uint32, ng ...uint32) *GameSpySession {
		return &GameSpySession{DeviceId: dev, User: database.User{NgDeviceId: ng}}
	}
	if !sameConsole(s(0x11111111), s(0x11111111)) {
		t.Fatal("same live device")
	}
	if !sameConsole(s(0x22222222, 0x22222222, 0x11111111), s(0x11111111)) {
		t.Fatal("device in ng_device_id")
	}
	if sameConsole(s(0x11111111), s(0x22222222)) || sameConsole(s(0), s(0)) {
		t.Fatal("different consoles")
	}
	if sameConsole(s(0x0403ac68), s(0x0403ac68)) || sameConsole(s(0x02000001, 0x0a305428), s(0x0a305428)) {
		t.Fatal("shared default ids must not count")
	}
	if o := battleOrigin(s(0x11111111), s(0x11111111)); !o.SameConsole || o.SameNetwork {
		t.Fatalf("%+v", o)
	}
}
