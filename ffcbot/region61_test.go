package main

import "testing"

// A US player's /code must offer the JP-format code (same profile, JP checksum) and vice versa, so
// cross-region friends can add each other.
func TestOtherVersionCode(t *testing.T) {
	const pid = uint32(1234567)
	us := friendCodeFor(pid, gameEnglish)
	jp := friendCodeFor(pid, gameJapanese)
	if us == "" || jp == "" || us == jp {
		t.Fatalf("bad codes us=%q jp=%q", us, jp)
	}
	if other, ver := otherVersionCode(pid, us); other != jp || ver != "Japanese" {
		t.Fatalf("from US: got %q %q, want %q Japanese", other, ver, jp)
	}
	if other, ver := otherVersionCode(pid, jp); other != us || ver != "English" {
		t.Fatalf("from JP: got %q %q, want %q English", other, ver, us)
	}
	if other, _ := otherVersionCode(pid, "999999999999"); other != "" {
		t.Fatalf("an unrelated code should yield no other version, got %q", other)
	}
}
