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

// CrossRegionCodes: the two game codes are both FFC and are different regions, so a direct battle would crash and the
// match needs the relay. Unknown codes (anything but the two FFC releases) are never relayed.
func CrossRegionCodes(a, b string) bool {
	return knownFFCRegion(a) && knownFFCRegion(b) && a != b
}

// RelayWanted: this pairing should be relayed: the feature is on and the two sides are different FFC regions. The
// caller resolves each profile id to its live game code (qr2.GameCodeOf) and passes them here.
func RelayWanted(codeA, codeB string) bool {
	return GetConfig().RelayCrossRegion && CrossRegionCodes(codeA, codeB)
}
