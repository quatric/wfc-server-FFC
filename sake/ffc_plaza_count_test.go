package sake

import (
	"testing"
	"wwfc/common"
)

// Batch 37 (data review "Team Plaza activity"): an authenticated FFC Sake request counts once per operation in the
// daily stats (kind plaza, player = profile id); other games do not.
func TestCountPlaza(t *testing.T) {
	var got []string
	old := plazaCount
	plazaCount = func(kind, item string, player []byte) { got = append(got, kind+" "+item+" "+string(player)) }
	defer func() { plazaCount = old }()
	countPlaza(common.GameInfo{Name: "dental2ds"}, "SearchForRecords", 600000001)
	countPlaza(common.GameInfo{Name: "mariokartwii"}, "SearchForRecords", 600000002)
	if len(got) != 1 || got[0] != "plaza SearchForRecords 600000001" {
		t.Fatal(got)
	}
}
