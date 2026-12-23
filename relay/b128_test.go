package relay

import (
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf16"

	"wwfc/battlebot"
	"wwfc/ffcmatch"
)

// The side to move has no command left and the AI names none: it ends its turn. Any other answer without a command stays
// an error.
func TestOnlyEndTurnLeft(t *testing.T) {
	legal := func(side int, pass bool, commands ...any) Line {
		return Line{"type": "legal", "side": float64(side), "pass": pass, "commands": append([]any{}, commands...)}
	}
	end := func(waiting int) Line {
		return Line{"type": "end", "reason": "recording_end", "waiting_side": float64(waiting)}
	}
	a, err := parseChoose([]Line{legal(botSide, true), end(botSide)}, botSide)
	if err != nil || len(a.wires) != 1 || binary.LittleEndian.Uint32(a.wires[0]) != idEndTurn || len(a.wires[0]) != 4 || a.end != "" || a.how != onlyEndTurn {
		t.Fatalf("nothing left to do: %+v, %v", a, err)
	}
	for name, ls := range map[string][]Line{
		"a command is left":    {legal(botSide, true, map[string]any{}), end(botSide)},
		"it may not pass":      {legal(botSide, false), end(botSide)},
		"the other side's":     {legal(1-botSide, true), end(botSide)},
		"no list of commands":  {end(botSide)},
		"commands are missing": {{"type": "legal", "side": float64(botSide), "pass": true}, end(botSide)},
	} {
		if a, err := parseChoose(ls, botSide); err == nil {
			t.Errorf("%s: accepted as %+v", name, a)
		}
	}
	if a, err := parseChoose([]Line{legal(1-botSide, true), end(1 - botSide)}, botSide); err != nil || a.end != "turn" || len(a.wires) != 0 {
		t.Errorf("the host's turn: %+v, %v", a, err)
	}
}

// The test battle in which the real AI named no command (skipped when it is not on this host): the end turn is accepted
// and the host is to move.
func TestOnlyEndTurnLeftRealAI(t *testing.T) {
	sim, pack := ffcmatch.DefaultBattleBotSim, ffcmatch.DefaultBattleBotPack
	if v := os.Getenv("FFC_BOT_TEST_SIM"); v != "" {
		sim, pack = v, os.Getenv("FFC_BOT_TEST_PACK")
	}
	if _, err := os.Stat(sim); err != nil || testing.Short() {
		t.Skip("no simulator on this host")
	}
	defer ffcmatch.SetConfigForTest(ffcmatch.Default)
	ffcmatch.SetConfigForTest(ffcmatch.Config{BattleBot: true, BattleBotSim: sim, BattleBotPack: pack})
	s, err := battlebot.StartSim()
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	do := func(r map[string]any) []Line {
		t.Helper()
		ls, err := s.Do(r, 20*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		return ls
	}
	msg := func(side int, hex string) {
		t.Helper()
		if l := do(map[string]any{"op": "msg", "from": side, "hex": hex}); l[0].Type() != "ok" {
			t.Fatalf("message refused: %v", l)
		}
	}
	b, err := os.ReadFile("testdata/bot_only_end_turn.txt")
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		var side int
		var hex string
		if _, err := fmt.Sscanf(l, "%d %s", &side, &hex); err != nil {
			t.Fatal(err)
		}
		msg(side, hex)
	}
	a, err := parseChoose(do(map[string]any{"op": "choose", "side": botSide, "level": "hard"}), botSide)
	if err != nil || len(a.wires) != 1 || binary.LittleEndian.Uint32(a.wires[0]) != idEndTurn {
		t.Fatalf("the bot's answer: %+v, %v", a, err)
	}
	msg(botSide, fmt.Sprintf("%x", a.wires[0]))
	if h, err := parseChoose(do(map[string]any{"op": "choose", "side": 0, "level": "easy"}), 0); err != nil || len(h.wires) == 0 {
		t.Fatalf("the host after it: %+v, %v", h, err)
	}
}

// Recorded battles in testdata carry only made-up names: the bot's vivosaurs are nicknamed after tournament players, so a
// new recording must have its names replaced first.
func TestTestdataHasNoPlayerNames(t *testing.T) {
	files, err := filepath.Glob("testdata/*.txt")
	if err != nil || len(files) == 0 {
		t.Fatalf("no recorded battles: %v", err)
	}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		vivosaurs := 0
		for i, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
			_, h, _ := strings.Cut(l, " ")
			m, err := hex.DecodeString(h)
			if err != nil || len(m) < 4 {
				t.Fatalf("%s:%d is not a message", f, i+1)
			}
			// The names are not printed: they could be real.
			switch binary.LittleEndian.Uint32(m) {
			case idVivosaur: // the nickname, UTF-16, at 64
				vivosaurs++
				if len(m) != 120 {
					t.Fatalf("%s:%d: %d bytes", f, i+1, len(m))
				}
				u := make([]uint16, 16)
				for k := range u {
					u[k] = binary.LittleEndian.Uint16(m[64+2*k:])
				}
				if name := strings.TrimRight(string(utf16.Decode(u)), "\x00"); name != "" && name != "Test" {
					t.Errorf("%s:%d: a vivosaur has a nickname that is not \"Test\"", f, i+1)
				}
			case idSetup: // the player's name, at 12
				if name := strings.TrimRight(string(m[12:36]), "\x00"); !slices.Contains([]string{"TestDS", "FFC Bot"}, name) {
					t.Errorf("%s:%d: the player's name is not a made-up one", f, i+1)
				}
			}
		}
		if vivosaurs == 0 {
			t.Errorf("%s: no vivosaurs found", f)
		}
	}
}
