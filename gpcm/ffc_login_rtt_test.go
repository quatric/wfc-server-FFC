package gpcm

import "testing"

// Batch 37 (data review "Login round-trip time"): the frontend's RTT bucket for the login packet ends up in the
// logged_in event as rtt_bucket; only the four bucket names are accepted, never a raw time.
func TestLoginRTTBucketInLoggedInEvent(t *testing.T) {
	startFakeFrontend(t)
	const idx = 800371
	NewConnection(idx, "203.0.113.92:1")
	defer CloseConnection(idx)
	takeSent(idx)
	mutex.Lock()
	g := sessionsByConnIndex[idx]
	mutex.Unlock()

	if _, ok := g.loggedInEventData()["rtt_bucket"]; ok {
		t.Fatal("rtt_bucket without a measurement")
	}
	NoteLoginRTT(idx, "37ms")
	if _, ok := g.loggedInEventData()["rtt_bucket"]; ok {
		t.Fatal("a raw value was accepted")
	}
	NoteLoginRTT(idx, "100-200")
	NoteLoginRTT(999999999, "<50") // unknown connection: ignored
	if got := g.loggedInEventData()["rtt_bucket"]; got != "100-200" {
		t.Fatalf("rtt_bucket %v", got)
	}
}
