package main

import (
	"strings"
	"testing"
	"time"
)

// Red team (UX): escapeName keeps Unicode bidi/format controls. An in-game name (up to 32 UTF-16 units, arbitrary)
// or a Discord display name with U+202E (RIGHT-TO-LEFT OVERRIDE) reaches the global LFB board line unchanged, so the
// rest of that line (the friend code, "since …") renders reversed in every server. plainText (tier text, vivosaur
// names) already drops category Cf; escapeName does not.
func TestRTUXEscapeNameKeepsBidiControls(t *testing.T) {
	for _, r := range []rune{'‮', '‭', '⁦', '⁧', '⁨', '‏', '؜', '​'} {
		if out := escapeName("Nate" + string(r)); strings.ContainsRune(out, r) {
			t.Errorf("escapeName kept %U: %q", r, out)
		}
	}
	line := LFBLine(LFBEntry{DiscordID: "1", Name: "x‮", FriendCode: "999100000123", Since: time.Unix(0, 0)}, "Nate")
	if strings.ContainsRune(line, '‮') {
		t.Errorf("LFB board line carries an RLO from the in-game name: %q", line)
	}
	if ping := LFBPingText("Nate‮", "role", ""); strings.ContainsRune(ping, '‮') {
		t.Errorf("LFB ping carries an RLO from the display name: %q", ping)
	}
}
