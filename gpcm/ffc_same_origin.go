package gpcm

import (
	"net"
	"wwfc/database"
)

// Batch 42 (owner, anti-alt rating rule): when a battle is reserved (RESV_OK), the server works out two booleans for
// the FFC battle record (ffcplay), so the Discord bot can leave the session unrated: same_console (the two profiles
// share a console device id) and same_network (their live GP login addresses share an IPv4 /24 or an IPv6 /64, or,
// batch 47, they used the same network in the last 30 days).
// Only the booleans are stored and served (api/ffc_bot.go); no address, prefix or device id leaves this file (the
// 30-day history stores keyed hashes only, ffc_net_history.go).

// sameConsole: the two sessions' device ids overlap: the device each logged in with (DeviceId) or any device the
// profile ever logged in from (users.ng_device_id). The publicly shared default ids (commonDeviceIds: emulator and
// dumped keys used by many people) and 0 never count.
func sameConsole(a, b *GameSpySession) bool {
	ids := func(s *GameSpySession) map[uint32]bool {
		m := map[uint32]bool{}
		for _, id := range append([]uint32{s.DeviceId}, s.User.NgDeviceId...) {
			if id != 0 && !isCommonDeviceID(id) {
				m[id] = true
			}
		}
		return m
	}
	ia := ids(a)
	for id := range ids(b) {
		if ia[id] {
			return true
		}
	}
	return false
}

func isCommonDeviceID(id uint32) bool {
	for _, c := range commonDeviceIds {
		if c == id {
			return true
		}
	}
	return false
}

// sameNetwork: the sessions' live login addresses (RemoteAddr) share a /24 (IPv4) or /64 (IPv6); when a live
// address can't be read, the profile's users.last_ip_address stands in. Batch 47: or the two profiles used the same
// network in the last 30 days (their NetHistory hashes overlap, ffc_net_history.go).
func sameNetwork(a, b *GameSpySession) bool {
	return SameNetworkAddr(sessionIP(a), sessionIP(b)) || netHistoryOverlap(a.NetHistory, b.NetHistory)
}

func sessionIP(s *GameSpySession) net.IP {
	if ip := parseHostIP(s.RemoteAddr); ip != nil {
		return ip
	}
	return parseHostIP(s.User.LastIPAddress)
}

// parseHostIP reads "1.2.3.4:5", "[::1]:5" or a bare address (nil when it is none of those).
func parseHostIP(s string) net.IP {
	if s == "" {
		return nil
	}
	if host, _, err := net.SplitHostPort(s); err == nil {
		s = host
	}
	return net.ParseIP(s)
}

// SameNetworkAddr: a and b (nil = unknown, never the same) share an IPv4 /24 or an IPv6 /64. An IPv4-mapped IPv6
// address counts as IPv4; an IPv4 and an IPv6 address are never the same network.
func SameNetworkAddr(a, b net.IP) bool {
	if a == nil || b == nil {
		return false
	}
	a4, b4 := a.To4(), b.To4()
	switch {
	case a4 != nil && b4 != nil:
		m := net.CIDRMask(24, 32)
		return a4.Mask(m).Equal(b4.Mask(m))
	case a4 == nil && b4 == nil:
		m := net.CIDRMask(64, 128)
		return a.To16().Mask(m).Equal(b.To16().Mask(m))
	}
	return false
}

// battleOrigin: the flags for a battle between sessions a and b.
func battleOrigin(a, b *GameSpySession) database.BattleOrigin {
	return database.BattleOrigin{SameConsole: sameConsole(a, b), SameNetwork: sameNetwork(a, b)}
}

// battleOriginPIDs (batch 89): battleOrigin for two profiles by id, for a Battle with Anyone reservation (made over QR2,
// where no GP session is at hand). A profile with no logged-in GP session gives no flags. Takes the gpcm lock: never
// call it holding the qr2 lock (ffcplay.ReservedAnyone runs on its own goroutine).
func battleOriginPIDs(a, b uint32) database.BattleOrigin {
	mutex.Lock()
	defer mutex.Unlock()
	sa, okA := sessions[a]
	sb, okB := sessions[b]
	if !okA || !okB || !sa.LoggedIn || !sb.LoggedIn {
		return database.BattleOrigin{}
	}
	return battleOrigin(sa, sb)
}
