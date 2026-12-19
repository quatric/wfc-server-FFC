package ffcmatch

import (
	"regexp"
	"strconv"
)

// Battle with Anyone cross-region matchmaking (the JP ROM patch is retired; this is relay-only now).
//
// Each game advertises a QR2 key ConnectType and searches for the same value ("ConnectType = '%s'" in its
// server-browser filter, main DinoAnybodyMatchTask_vf3): the US game (VDEE) uses 'Anybody_Noa', the Japanese
// game (VDEJ) 'Anybody'. The two layouts differ on the wire, so stock JP and stock US must not meet UNLESS
// the server relays between them and transcodes the differing messages (CROSS_REGION_RELAY.md). CrossPlay
// widens a Battle-with-Anyone query's ConnectType term so stock US 'Anybody_Noa' and stock JP 'Anybody' meet
// when relay_cross_region is on and the relay endpoint is running. Any other filter (friend battles, self
// lookups, other match types) and queries with the relay off are returned unchanged; the natneg side only
// relays a pair it can confirm is cross-region, and same-region matches stay direct P2P.
const (
	ConnectTypeUS = "Anybody_Noa"
	ConnectTypeJP = "Anybody"
)

var reConnectType = regexp.MustCompile(`\bConnectType\s*=\s*'(` + ConnectTypeUS + `|` + ConnectTypeJP + `)'`)

// relayCounterpart: the other stock region a relayed cross-region match pairs with.
var relayCounterpart = map[string]string{ConnectTypeUS: ConnectTypeJP, ConnectTypeJP: ConnectTypeUS}

// CrossPlay widens a Battle-with-Anyone filter's ConnectType term to the cross-region counterpart when the
// relay is on. relayUp is whether the relay endpoint is actually running (the caller passes
// relay.Default() != nil): the widening engages ONLY when the relay is up, so widened matches are always
// relayed and never meet directly (which would crash). When relay_test_profiles is set, only a searcher on
// that list is widened — matching the engagement gate in natneg, so a non-test searcher is never paired
// cross-region.
func CrossPlay(filter string, relayUp bool) string {
	pid, ok := SearcherPid(filter)
	if !ok {
		return filter
	}
	c := GetConfig()
	if !relayUp || !c.RelayCrossRegion {
		return filter
	}
	if len(c.RelayTestProfiles) > 0 {
		n, err := strconv.ParseUint(pid, 10, 32)
		if err != nil || !containsU32(c.RelayTestProfiles, uint32(n)) {
			return filter // searcher off the test allowlist: do not pair it cross-region
		}
	}
	return reConnectType.ReplaceAllStringFunc(filter, func(m string) string {
		own := reConnectType.FindStringSubmatch(m)[1]
		cp := relayCounterpart[own]
		return "(ConnectType = '" + own + "' or ConnectType = '" + cp + "')"
	})
}
