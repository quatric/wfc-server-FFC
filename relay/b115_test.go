package relay

import (
	"testing"
	"time"
)

// The record says when each console asked for a resend, apart from the relay's own requests.
func TestNackTimesRecorded(t *testing.T) {
	start := time.Now()
	rc := &recorder{start: start}
	rc.nackIn(1, start.Add(1500*time.Millisecond))
	rc.nackIn(1, start.Add(2*time.Second))
	rc.nackIn(2, start) // not a leg
	(*recorder)(nil).nackIn(0, start)
	if rc.legs[1].nacksIn != 2 || rc.legs[0].nacksIn != 0 {
		t.Fatalf("counts %d %d", rc.legs[0].nacksIn, rc.legs[1].nacksIn)
	}
	for _, tl := range rc.timelines() {
		switch {
		case tl.Series == "nack_in" && tl.Leg == 1:
			if len(tl.Times) != 2 || tl.Times[0] != 1500 || tl.Times[1] != 2000 {
				t.Fatalf("times %v", tl.Times)
			}
		case tl.Series == "nack_in" || tl.Series == "nack_out":
			if len(tl.Times) != 0 {
				t.Fatalf("leg %d %s: %v", tl.Leg, tl.Series, tl.Times)
			}
		}
	}
}
