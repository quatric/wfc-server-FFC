package gpcm

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"net"
	"sync/atomic"
	"wwfc/logging"
)

// Batch 47 (owner @totomam): the same-network anti-alt rule also looks at the last 30 days. Each GP login stores a
// keyed hash of its network prefix (IPv4 /24, IPv6 /64) in ffc_net_history (database/ffc_net_history.go) and loads
// the profile's 30-day set into the session (GameSpySession.NetHistory); at reservation two sessions whose sets
// overlap count as same_network. The hash key is derived from the config's apiSecret, which is not in the database,
// so the table alone does not give the networks back. No address or prefix is stored or logged.

const netHashLen = 16

var netHistoryKey atomic.Pointer[[]byte]

// setNetHistoryKey derives the HMAC key from the API secret (empty = no history is recorded or compared).
func setNetHistoryKey(apiSecret string) {
	if apiSecret == "" {
		netHistoryKey.Store(nil)
		logging.Warn("GPCM", "network history off: no apiSecret in the config (the 30-day same-network check needs it)")
		return
	}
	k := sha256.Sum256([]byte("ffc-net-history-v1\x00" + apiSecret))
	b := k[:]
	netHistoryKey.Store(&b)
}

// netHash: the keyed hash of ip's network prefix (nil when there is no key or no address).
func netHash(ip net.IP) []byte {
	kp := netHistoryKey.Load()
	if kp == nil || ip == nil {
		return nil
	}
	var msg []byte
	if v4 := ip.To4(); v4 != nil {
		msg = append([]byte{4}, v4.Mask(net.CIDRMask(24, 32))...)
	} else if v6 := ip.To16(); v6 != nil {
		msg = append([]byte{6}, v6.Mask(net.CIDRMask(64, 128))...)
	} else {
		return nil
	}
	m := hmac.New(sha256.New, *kp)
	m.Write(msg)
	return m.Sum(nil)[:netHashLen]
}

// recordNetHistory stores this login's network for the profile and returns the profile's 30-day set (with this
// login's network in it even when the database fails, so the live check never gets weaker than before).
func recordNetHistory(pid uint32, remoteAddr string) [][]byte {
	h := netHash(parseHostIP(remoteAddr))
	if netHistoryKey.Load() == nil {
		return nil
	}
	set, err := db.RecordNetwork(pid, h)
	if err != nil {
		logging.Error("GPCM", "network history:", err)
		set = nil
	}
	if h != nil && !containsHash(set, h) {
		set = append(set, h)
	}
	return set
}

func containsHash(set [][]byte, h []byte) bool {
	for _, x := range set {
		if bytes.Equal(x, h) {
			return true
		}
	}
	return false
}

// netHistoryOverlap: the two sets share a network hash.
func netHistoryOverlap(a, b [][]byte) bool {
	for _, x := range a {
		if len(x) > 0 && containsHash(b, x) {
			return true
		}
	}
	return false
}
