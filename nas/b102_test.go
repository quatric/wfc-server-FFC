package nas

import "testing"

// Batch 102: a login with an empty unitcd is answered, not a crash.
func TestEmptyUnitCode(t *testing.T) {
	f := lockdownLoginFields("1234567890123")
	f["unitcd"] = []byte{}
	if p := login("NAS", f); p["returncd"] != "103" {
		t.Fatal(p)
	}
}
