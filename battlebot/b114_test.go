package battlebot

import (
	"os"
	"testing"
)

func TestTeamOrder(t *testing.T) {
	teams, bad, err := ParsePool("t", []byte(`{"teams":[{"rows":[5,2,9],"roster_rows":[5,2,9,7,1],
"best_threes":[{"rows":[9,2,5]},{"rows":[7,1,2]},{"rows":[7,7,2]},{"rows":[1]}]},{"rows":[5,2,9]}]}`), nil)
	if err != nil || bad != 0 || len(teams) != 2 {
		t.Fatal(teams, bad, err)
	}
	for _, c := range [][2][3]int{{{2, 5, 9}, {9, 2, 5}}, {{1, 2, 7}, {7, 1, 2}}, {{1, 5, 9}, {1, 5, 9}}} {
		if got := teams[0].Order(c[0]); got != c[1] {
			t.Errorf("%v: %v, want %v", c[0], got, c[1])
		}
	}
	if got := teams[1].Order([3]int{9, 5, 2}); got != [3]int{9, 5, 2} {
		t.Errorf("no best_threes: %v", got)
	}
}

// The real pool: every one of a roster's ten threes has an order, and the listed three is in it as listed.
func TestRealPoolOrders(t *testing.T) {
	b, err := os.ReadFile("/opt/ffc-replay/repo/replay/tournament_teams_150.json")
	if err != nil {
		t.Skip("no team pool on this host")
	}
	teams, bad, err := ParsePool("t", b, nil)
	if err != nil || bad != 0 || len(teams) != 150 {
		t.Fatal(len(teams), bad, err)
	}
	for _, x := range teams {
		if len(x.Orders) == 0 {
			t.Skip("an older pool file")
		}
		if len(x.Orders) != 10 || x.Order(x.Rows) != x.Rows {
			t.Errorf("%s: %d orders, listed %v, best %v", x.ID, len(x.Orders), x.Rows, x.Order(x.Rows))
		}
	}
}
