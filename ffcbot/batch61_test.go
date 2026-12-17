package main

import (
	"strings"
	"testing"
)

// Batch 61: the other version's friend code for the same account.
func TestBatch61OtherVersionCode(t *testing.T) {
	// Known value from the game server (common/friend_code.go): VDEE pid 1000000000 -> 2243-3829-9392.
	if c := friendCodeFor(1000000000, gameEnglish); c != "224338299392" {
		t.Fatal(c)
	}
	jp := friendCodeFor(1000000000, gameJapanese)
	if jp == "" || jp == "224338299392" || len(jp) != 12 {
		t.Fatal(jp)
	}
	if o, v := otherVersionCode(1000000000, "2243-3829-9392"); o != jp || v != "Japanese" {
		t.Fatal(o, v)
	}
	if o, v := otherVersionCode(1000000000, jp); o != "224338299392" || v != "English" {
		t.Fatal(o, v)
	}
	if o, _ := otherVersionCode(1000000000, "111111111111"); o != "" {
		t.Fatal("unknown code")
	}
	txt, ok := CodeText([]Profile{{ProfileID: 1000000000, Name: "Nate", FriendCode: "224338299392"}}, "")
	if !ok || !strings.Contains(txt, "**Nate**: `224338 299392`") || !strings.Contains(txt, "-# For players with the Japanese version: `"+fmtFC(jp)+"`") {
		t.Fatal(txt)
	}
}
