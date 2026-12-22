package relay

import (
	"testing"
	"time"
)

// Batch 104: resends to a console that has gone silent are counted apart.
func TestResendsToSilentConsole(t *testing.T) {
	t0 := time.Now()
	rc := newRecorder(&pair{created: t0})
	rc.legs[1].lastHeard = t0
	rc.resent(1, t0.Add(time.Second))
	rc.resent(1, t0.Add(silentAfter))
	for i := 1; i <= 30; i++ {
		rc.resent(1, t0.Add(silentAfter+time.Duration(i)*time.Second))
	}
	rc.resent(0, t0.Add(time.Minute)) // never heard: counted as before
	s := rc.summary(t0.Add(time.Minute))
	if s.Legs[1].Retransmits != 2 || s.Legs[1].RetransmitsSilent != 30 || s.Legs[0].Retransmits != 1 || s.Legs[0].RetransmitsSilent != 0 {
		t.Fatalf("%+v", s.Legs)
	}
}
