package battlebot

import (
	"fmt"
	"math/rand"
	"testing"
)

// Batch 105 (owner): every team comes once before any comes again, whoever plays, and never twice in a row.
func TestTeamsRotate(t *testing.T) {
	ResetPoolForTest()
	t.Cleanup(ResetPoolForTest)
	var teams []Team
	for i := 0; i < 150; i++ {
		teams = append(teams, Team{ID: fmt.Sprint(i), WinPct: float64(i)})
	}
	rng := rand.New(rand.NewSource(3))
	last := ""
	for round := 0; round < 4; round++ {
		seen := map[string]bool{}
		for i := 0; i < 150; i++ {
			tm := nextTeam(strongest(teams, 0), rng)
			if seen[tm.ID] || tm.ID == last {
				t.Fatalf("round %d: team %s again after %d", round, tm.ID, i)
			}
			seen[tm.ID], last = true, tm.ID
		}
	}
	one := []Team{{ID: "only"}}
	for i := 0; i < 3; i++ {
		if nextTeam(one, rng).ID != "only" {
			t.Fatal("a pool of one")
		}
	}
}
