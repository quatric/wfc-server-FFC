package ffcresults

import (
	"strings"
	"testing"
)

const teams102 = `{"type":"battle","sides":[{"side":0,"vivosaurs":[{"slot":0,"row":1},{"slot":1,"row":2},{"slot":2,"row":3}]},{"side":1,"vivosaurs":[{"slot":0,"row":4},{"slot":1,"row":5},{"slot":2,"row":6}]}]}
`

// Batch 102: KOs the simulator doesn't log are counted from the vivosaurs that are gone, never more than were fielded.
func TestKOsFromMissingVivosaurs(t *testing.T) {
	hit := `{"type":"hit","attacker":[1,0],"target":[0,1],"damage":10,"ko":true}` + "\n"
	state := `{"type":"turn_end","state":{"vivosaurs":[[{"slot":2,"lp":368}],[{"slot":0,"lp":0},{"slot":1,"lp":5},{"slot":2,"lp":9}]]}}` + "\n"
	for name, c := range map[string]struct {
		lines string
		want  [2]int32
	}{
		"give up":            {state + `{"type":"end","reason":"give_up"}`, [2]int32{1, 2}},
		"ko":                 {state + `{"type":"end","reason":"ko","winner":1}`, [2]int32{1, 3}},
		"logged too often":   {strings.Repeat(hit, 4) + `{"type":"end","reason":"give_up"}`, [2]int32{0, 3}},
		"logged after state": {state + hit + hit + hit + `{"type":"end","reason":"recording_end"}`, [2]int32{1, 3}},
		"no state":           {hit + `{"type":"end","reason":"give_up"}`, [2]int32{0, 1}},
		"draw":               {state + `{"type":"end","reason":"draw"}`, [2]int32{1, 2}},
	} {
		d := parseDetails(strings.NewReader(teams102 + c.lines))
		if len(d) != 1 || d[0].kos != c.want {
			t.Errorf("%s: %+v, want %v", name, d, c.want)
		}
	}
}
