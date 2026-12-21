package api

import (
	"encoding/json"
	"net/http"
	"testing"
	"wwfc/database"
)

func (f *fakeBotDB) BattleResultsSince(after int64, limit int) ([]database.BattleResult, error) {
	f.brQ = [2]int64{after, int64(limit)}
	if after >= 10 {
		return []database.BattleResult{}, nil
	}
	w := uint32(600000001)
	return []database.BattleResult{{Seq: after + 1, RecordFile: "20261220-040123_600000001_600000002.jsonl.gz", Idx: 1, HostPID: 600000001,
		GuestPID: 600000002, WinnerPID: &w, EndType: database.EndKO, Flags: []string{}}}, nil
}

// Batch 89: GET /api/ffc/bot/battle_results pages by seq behind the bot key, limit capped.
func TestBotAPIBattleResults(t *testing.T) {
	f := withBot(t)
	lo := "127.0.0.1:9"
	rec := botReq(t, "GET", "/api/ffc/bot/battle_results?after=4&limit=2", "", testBotKey, lo)
	var body struct {
		Results   []database.BattleResult `json:"results"`
		NextAfter int64                   `json:"next_after"`
	}
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &body) != nil || len(body.Results) != 1 || body.Results[0].Seq != 5 ||
		body.NextAfter != 5 || body.Results[0].WinnerPID == nil || *body.Results[0].WinnerPID != 600000001 || f.brQ != [2]int64{4, 2} {
		t.Fatal(rec.Code, rec.Body.String(), f.brQ)
	}
	if rec = botReq(t, "GET", "/api/ffc/bot/battle_results?limit=100000", "", testBotKey, lo); rec.Code != http.StatusOK || f.brQ != [2]int64{0, database.MaxBattleResultsPage} {
		t.Fatal("cap:", rec.Code, f.brQ)
	}
	if rec = botReq(t, "GET", "/api/ffc/bot/battle_results?after=10", "", testBotKey, lo); rec.Code != http.StatusOK ||
		json.Unmarshal(rec.Body.Bytes(), &body) != nil || len(body.Results) != 0 || body.NextAfter != 10 {
		t.Fatal("empty page:", rec.Code, rec.Body.String())
	}
	for _, bad := range []string{"after=x", "after=-1", "limit=-3", "limit=y"} {
		if rec = botReq(t, "GET", "/api/ffc/bot/battle_results?"+bad, "", testBotKey, lo); rec.Code != http.StatusBadRequest {
			t.Fatal(bad, rec.Code)
		}
	}
	if rec = botReq(t, "POST", "/api/ffc/bot/battle_results", "", testBotKey, lo); rec.Code != http.StatusMethodNotAllowed {
		t.Fatal("post:", rec.Code)
	}
	// Same guard as the other bot routes: no key, wrong key, public address.
	if rec = botReq(t, "GET", "/api/ffc/bot/battle_results", "", "", lo); rec.Code != http.StatusUnauthorized {
		t.Fatal("no key:", rec.Code)
	}
	if rec = botReq(t, "GET", "/api/ffc/bot/battle_results", "", testBotKey, "203.0.113.5:5"); rec.Code != http.StatusNotFound {
		t.Fatal("public:", rec.Code)
	}
}
