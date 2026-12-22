package ffcmatch

// Batch 67 (owner 2026-12-18): cross-region relay groundwork. The decision of which matches to relay is here; the
// relay and transcoder themselves are built later from the decomp design doc. No code is ever sent to a console.
//
// The relay exists so a stock Japanese console (VDEJ) and a stock US console (VDEE) can battle: the two layouts
// differ on the wire (the 0x100b4 team packet), so a direct battle crashes. The server converges both consoles on
// its own address, speaks GT2 to each, relays, and transcodes that one packet between layouts. Same-region matches
// stay direct P2P, so nobody's ping gets worse unless they actually need the relay.

// FFC game codes (the game id's first 4 bytes; qr2.GameCodeOf gives a profile's live one).
const (
	GameCodeUS = "VDEE"
	GameCodeJP = "VDEJ"
)

// knownFFCRegion: the code is one of the two FFC releases.
func knownFFCRegion(code string) bool { return code == GameCodeUS || code == GameCodeJP }

// BattleBotPlays: the battle bot plays consoles with this game code (batch 111: both versions, see BattleBotUSOnly).
func BattleBotPlays(code string) bool {
	return code == GameCodeUS || code == GameCodeJP && !GetConfig().BattleBotUSOnly
}

// CrossRegionCodes: the two game codes are both FFC and are different regions, so a direct battle would crash and the
// match needs the relay. Unknown codes (anything but the two FFC releases) are never relayed.
func CrossRegionCodes(a, b string) bool {
	return knownFFCRegion(a) && knownFFCRegion(b) && a != b
}

// RelayWanted: the feature is on and the two sides are different FFC regions (ignores the test allowlist).
// The caller resolves each profile id to its live game code (qr2.GameCodeOf) and passes them here.
func RelayWanted(codeA, codeB string) bool {
	return GetConfig().RelayCrossRegion && CrossRegionCodes(codeA, codeB)
}

// RelayAllowedForPair decides whether this specific pair should relay now. It is RelayWanted plus the test
// allowlist: when relay_test_profiles is set, ONLY matches where both profile ids are in that list relay, so
// a cross-region pair can be validated on chosen consoles before global rollout (empty list = all
// cross-region pairs). Read live (every ~5s), so the allowlist and the on/off flag both change with no restart.
//
// Batch 76: with relay_all on, a same-region FFC pair (both codes known) relays too, for measurement and
// recording. The caller (natneg) also checks the relay's safety switch for same-region pairs.
func RelayAllowedForPair(codeA, codeB string, pidA, pidB uint32) bool {
	c := GetConfig()
	if !c.RelayCrossRegion {
		return false
	}
	if !CrossRegionCodes(codeA, codeB) && !(c.RelayAll && knownFFCRegion(codeA) && knownFFCRegion(codeB)) {
		return false
	}
	// Batch 78: a cross-region pair always relays when the relay is on: matchmaking can pair a listed searcher
	// with an unlisted host, and direct it would crash. The test list only scopes same-region relaying.
	if len(c.RelayTestProfiles) == 0 || CrossRegionCodes(codeA, codeB) {
		return true
	}
	return containsU32(c.RelayTestProfiles, pidA) && containsU32(c.RelayTestProfiles, pidB)
}

func containsU32(xs []uint32, v uint32) bool {
	for _, x := range xs {
		if x == v {
			return true
		}
	}
	return false
}
