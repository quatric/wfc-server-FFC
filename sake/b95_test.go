package sake

import (
	"strings"
	"testing"

	"wwfc/common"
	"wwfc/filter"
)

// Batch 95: with allowedGameCodes set, storage serves those games only; long filters are refused before any work.
func TestServedGames(t *testing.T) {
	t.Cleanup(func() { setServedGames("") })
	for list, want := range map[string][2]bool{"": {true, true}, "VDE": {true, false}, " vdee ,": {true, false}, "VDE,RMC": {true, true}} {
		setServedGames(list)
		if got := [2]bool{gameServed("dental2ds"), gameServed("mariokartwii")}; got != want {
			t.Errorf("%q: %v, want %v", list, got, want)
		}
	}
}

func TestIdentityLimits(t *testing.T) {
	common.ReadGameList()
	g := common.GetGameInfoByName("dental2ds")
	if g == nil {
		t.Skip("game_list.tsv not found from here")
	}
	for name, req := range map[string]StorageRequestCommon{
		"filter": {Filter: strings.Repeat("a", filter.MaxLength+1)},
		"target": {TargetFilter: strings.Repeat("a", filter.MaxLength+1)},
		"sort":   {Sort: strings.Repeat("a", maxSortLen+1)},
	} {
		req.GameID, req.SecretKey = int32(g.GameID), g.SecretKey
		if _, _, res := getRequestIdentity("TEST", req); res != ResultFilterInvalid {
			t.Errorf("%s: %v", name, res)
		}
	}
}
