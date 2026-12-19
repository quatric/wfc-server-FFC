package ffcmatch

import (
	"regexp"
	"strconv"
	"strings"
)

// Battle with Anyone cross-region matchmaking.
//
// Each game advertises a QR2 key ConnectType and searches for the same value ("ConnectType = '%s'" in its
// server-browser filter, main DinoAnybodyMatchTask_vf3): the US game (VDEE) uses 'Anybody_Noa', the Japanese
// game (VDEJ) 'Anybody'. The two layouts differ on the wire, so stock JP and stock US must not meet UNLESS
// the server relays between them and transcodes the differing messages (CROSS_REGION_RELAY.md). CrossPlay
// widens a Battle-with-Anyone query's ConnectType term so the right games meet, from the live config:
//
//	relay_cross_region on -> stock US 'Anybody_Noa' <-> stock JP 'Anybody' (the relay fixes the wire)
//	xplay_jp on (legacy, retiring with the ROM patch) -> the patch's 'AnyXPJ' bridge
//
// With both off, or for any other filter (friend battles, self lookups, other match types), the filter is
// returned unchanged. When relay_cross_region is on, a stock JP and stock US game meet and are relayed; the
// natneg side only relays a pair it can confirm is cross-region, and same-region matches stay direct P2P.
const (
	ConnectTypeUS  = "Anybody_Noa"
	ConnectTypeJP  = "Anybody"
	ConnectTypeXPJ = "AnyXPJ" // legacy JP ROM patch; retires with the patch
)

var reConnectType = regexp.MustCompile(`\bConnectType\s*=\s*'(` + ConnectTypeUS + `|` + ConnectTypeJP + `|` + ConnectTypeXPJ + `)'`)

// relayCounterpart: the other stock region a relayed cross-region match pairs with.
var relayCounterpart = map[string]string{ConnectTypeUS: ConnectTypeJP, ConnectTypeJP: ConnectTypeUS}

// CrossPlay widens a Battle-with-Anyone filter's ConnectType term per the active cross-region config.
// relayUp is whether the relay endpoint is actually running (the caller passes relay.Default() != nil): the
// stock US<->JP widening engages ONLY when the relay is up, so widened matches are always relayed and never
// meet directly (which would crash). When relay_test_profiles is set, only a searcher on that list is
// widened — matching the engagement gate in natneg, so a non-test searcher is never paired cross-region.
func CrossPlay(filter string, relayUp bool) string {
	pid, ok := SearcherPid(filter)
	if !ok {
		return filter
	}
	c := GetConfig()
	relay := relayUp && c.RelayCrossRegion
	if relay && len(c.RelayTestProfiles) > 0 {
		n, err := strconv.ParseUint(pid, 10, 32)
		if err != nil || !containsU32(c.RelayTestProfiles, uint32(n)) {
			relay = false // searcher off the test allowlist: do not pair it cross-region
		}
	}
	xpj := c.XplayJP
	if !relay && !xpj {
		return filter
	}
	return reConnectType.ReplaceAllStringFunc(filter, func(m string) string {
		own := reConnectType.FindStringSubmatch(m)[1]
		types := []string{own}
		if relay {
			if cp, ok := relayCounterpart[own]; ok {
				types = appendUnique(types, cp)
			}
		}
		if xpj {
			switch own {
			case ConnectTypeUS, ConnectTypeJP:
				types = appendUnique(types, ConnectTypeXPJ)
			case ConnectTypeXPJ:
				types = appendUnique(types, ConnectTypeUS, ConnectTypeJP)
			}
		}
		parts := make([]string, len(types))
		for i, t := range types {
			parts[i] = "ConnectType = '" + t + "'"
		}
		return "(" + strings.Join(parts, " or ") + ")"
	})
}

func appendUnique(xs []string, vs ...string) []string {
	for _, v := range vs {
		dup := false
		for _, x := range xs {
			if x == v {
				dup = true
				break
			}
		}
		if !dup {
			xs = append(xs, v)
		}
	}
	return xs
}
