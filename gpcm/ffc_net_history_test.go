package gpcm

import (
	"bytes"
	"net"
	"testing"
)

// Batch 47: the 30-day network history compares keyed hashes of the /24 (IPv4) or /64 (IPv6) prefix.
func TestNetHash(t *testing.T) {
	setNetHistoryKey("")
	if netHash(net.ParseIP("198.51.100.7")) != nil {
		t.Fatal("no key: no hash")
	}
	setNetHistoryKey("secret-one")
	defer setNetHistoryKey("")
	a := netHash(net.ParseIP("198.51.100.7"))
	b := netHash(net.ParseIP("198.51.100.200"))
	c := netHash(net.ParseIP("198.51.101.7"))
	if len(a) != netHashLen || !bytes.Equal(a, b) || bytes.Equal(a, c) {
		t.Fatalf("v4 /24: a=%x b=%x c=%x", a, b, c)
	}
	if bytes.Contains(a, []byte{198, 51, 100}) {
		t.Fatal("hash leaks the prefix")
	}
	if !bytes.Equal(netHash(net.ParseIP("::ffff:198.51.100.9")), a) {
		t.Fatal("v4-mapped v6 counts as v4")
	}
	v6a := netHash(net.ParseIP("2001:db8:1:2::1"))
	v6b := netHash(net.ParseIP("2001:db8:1:2:ffff::9"))
	v6c := netHash(net.ParseIP("2001:db8:1:3::1"))
	if !bytes.Equal(v6a, v6b) || bytes.Equal(v6a, v6c) {
		t.Fatal("v6 /64")
	}
	if netHash(nil) != nil {
		t.Fatal("nil address")
	}
	setNetHistoryKey("secret-two")
	if bytes.Equal(netHash(net.ParseIP("198.51.100.7")), a) {
		t.Fatal("another key gives another hash")
	}
}

func TestSameNetworkHistory(t *testing.T) {
	h1, h2, h3 := []byte("aaaaaaaaaaaaaaaa"), []byte("bbbbbbbbbbbbbbbb"), []byte("cccccccccccccccc")
	a := &GameSpySession{RemoteAddr: "198.51.100.7:1", NetHistory: [][]byte{h1, h2}}
	b := &GameSpySession{RemoteAddr: "203.0.113.9:1", NetHistory: [][]byte{h3, h2}}
	if !sameNetwork(a, b) {
		t.Fatal("shared a network in 30 days: same network")
	}
	b.NetHistory = [][]byte{h3}
	if sameNetwork(a, b) {
		t.Fatal("no shared network")
	}
	b.NetHistory = nil
	b.RemoteAddr = "198.51.100.99:2"
	if !sameNetwork(a, b) {
		t.Fatal("live /24 check still works without history")
	}
	if netHistoryOverlap([][]byte{{}}, [][]byte{{}}) {
		t.Fatal("empty hashes never match")
	}
}
