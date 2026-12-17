package ffcmatch

import "regexp"

// Battle with Anyone cross-play for patched Japanese games (FFC decomp work/xplay_anyone, on top of the JP-side
// translator work/xplay_jp).
//
// Each game advertises a QR2 key ConnectType and searches for the same value ("ConnectType = '%s'" in its
// server-browser filter, main DinoAnybodyMatchTask_vf3): the US game (VDEE) uses 'Anybody_Noa', the Japanese
// game (VDEJ) 'Anybody'. The two layouts differ on the wire, so a stock JP game must never meet a stock US game
// (it crashes). A JP game with the xplay_jp translator patch talks to both, and its add-on patch changes the value
// to ConnectTypeXPJ (in place of the 'Anybody' string, one pool reference in the whole ROM).
//
// With xplay_jp on, CrossPlayJP widens a Battle with Anyone query's ConnectType term:
//
//	stock US  'Anybody_Noa' -> Anybody_Noa or AnyXPJ
//	stock JP  'Anybody'     -> Anybody or AnyXPJ
//	patched   'AnyXPJ'      -> AnyXPJ or Anybody_Noa or Anybody
//
// so a patched JP game meets everybody and stock JP vs stock US stays impossible. A game reporting AnyXPJ without
// the translator only gets itself into the battles it cannot play (the same as any other modified ROM).
const (
	ConnectTypeUS  = "Anybody_Noa"
	ConnectTypeJP  = "Anybody"
	ConnectTypeXPJ = "AnyXPJ"
)

var reConnectType = regexp.MustCompile(`\bConnectType\s*=\s*'(` + ConnectTypeUS + `|` + ConnectTypeJP + `|` + ConnectTypeXPJ + `)'`)

var crossPlayTerm = map[string]string{
	ConnectTypeUS:  "(ConnectType = '" + ConnectTypeUS + "' or ConnectType = '" + ConnectTypeXPJ + "')",
	ConnectTypeJP:  "(ConnectType = '" + ConnectTypeJP + "' or ConnectType = '" + ConnectTypeXPJ + "')",
	ConnectTypeXPJ: "(ConnectType = '" + ConnectTypeXPJ + "' or ConnectType = '" + ConnectTypeUS + "' or ConnectType = '" + ConnectTypeJP + "')",
}

// CrossPlayJP rewrites a Battle with Anyone filter's ConnectType term as above when xplay_jp is on. Other filters
// (friend battles 'Friends', self lookups, other match types) and every filter with the key off are returned as is.
func CrossPlayJP(filter string) string {
	if _, ok := SearcherPid(filter); !ok || !GetConfig().XplayJP {
		return filter
	}
	return reConnectType.ReplaceAllStringFunc(filter, func(m string) string {
		return crossPlayTerm[reConnectType.FindStringSubmatch(m)[1]]
	})
}
