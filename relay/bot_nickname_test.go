package relay

import (
	"testing"
	"time"

	"wwfc/battlebot"
)

// recordingSim records each request and answers nothing useful (the test looks only at what is asked).
type recordingSim struct{ reqs []map[string]any }

func (s *recordingSim) Do(req map[string]any, _ time.Duration) ([]battlebot.Line, error) {
	s.reqs = append(s.reqs, req)
	return []battlebot.Line{{"type": "done"}}, nil
}
func (s *recordingSim) Close() {}

// Batch 91 (owner): the AI's team request carries the tournament player's public name as the nickname, and the JP
// region for a JP host; no name, no nickname key.
func TestTeamRequestNickname(t *testing.T) {
	for _, tc := range []struct {
		credit string
		jp     bool
	}{{"Chris | Sparrow", false}, {"Bucket of Rainbows", true}, {"", false}} {
		sim := &recordingSim{}
		d := &aiDriver{team: battlebot.Team{Rows: [3]int{2, 138, 159}, Credit: tc.credit}, jp: tc.jp, name: "FFC Bot",
			timeout: time.Second, sim: sim}
		_, _, _ = d.teamRecords(d.team.Rows, [3]int{904, 904, 904}, 1)
		if len(sim.reqs) != 1 {
			t.Fatalf("%q: %d requests", tc.credit, len(sim.reqs))
		}
		r := sim.reqs[0]
		nick, has := r["nickname"]
		if tc.credit == "" && has || tc.credit != "" && nick != tc.credit {
			t.Fatalf("%q: nickname %v (present %v)", tc.credit, nick, has)
		}
		if reg, has := r["region"]; tc.jp != (has && reg == "JP") {
			t.Fatalf("%q jp %v: region %v", tc.credit, tc.jp, reg)
		}
	}
}
