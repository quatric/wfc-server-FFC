package sake

import (
	"math/rand"
	"testing"
	"time"

	"wwfc/common"
	"wwfc/database"
	"wwfc/logging"
)

func TestPickPVERecord(t *testing.T) {
	pveRand = func(n int) int { return n - 1 }
	defer func() { pveRand = rand.Intn }()
	recs := []database.SakeRecord{{OwnerId: 5, RecordId: 1}, {OwnerId: 7, RecordId: 2}, {OwnerId: pveServerOwner, RecordId: 3}}
	if r, ok := pickPVERecord(recs, 5); !ok || r.RecordId != 3 {
		t.Fatal("server team first", r)
	}
	if r, ok := pickPVERecord(recs[:2], 5); !ok || r.RecordId != 2 {
		t.Fatal("other player's team, never own", r)
	}
	if _, ok := pickPVERecord(recs[:1], 5); ok {
		t.Fatal("own team only -> none")
	}
	g := common.GameInfo{Name: pveGameName}
	if !isPVERequest(g, []int32{PVERecordID}) || isPVERequest(g, []int32{PVERecordID, 1}) || isPVERequest(common.GameInfo{Name: "x"}, []int32{PVERecordID}) {
		t.Fatal("isPVERequest")
	}
	b := ratePVERecord("t", 1, StorageRequestCommon{Rating: 100})
	if b.RateRecordResponse == nil || b.RateRecordResponse.RateRecordResult != ResultAlreadyRated {
		t.Fatal("rate answer", b)
	}
}

// Batch 37: every PvE record request logs one pve_started event with the kind of team offered.
func TestPVEStartedEvent(t *testing.T) {
	got := make(chan map[string]any, 8)
	logging.RegisterEventCallback([]string{"pve_started"}, func(_ string, d map[string]any) { got <- d })
	logPVEStarted(11, database.SakeRecord{OwnerId: pveServerOwner}, true)
	logPVEStarted(12, database.SakeRecord{OwnerId: 600000001}, true)
	logPVEStarted(13, database.SakeRecord{}, false)
	want := map[uint32]string{11: "server", 12: "player", 13: "none"}
	for i := 0; i < 3; i++ {
		select {
		case d := <-got:
			pid, _ := d["profile_id"].(uint32)
			if want[pid] == "" || d["team"] != want[pid] {
				t.Fatalf("event %v", d)
			}
			delete(want, pid)
		case <-time.After(2 * time.Second):
			t.Fatal("missing pve_started events", want)
		}
	}
}
