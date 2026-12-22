package relay

import (
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"os"
	"testing"
	"time"

	"wwfc/battlebot"
	"wwfc/ffcmatch"
)

// Whole battles of the real AI with teams that confuse a lot (skipped when it is not on this host): with the clause the bot
// never has two opponents confused by its own moves at the start of the opponent's turn, every answer can be sent, and the
// message it builds for an attack is the AI's own.
func TestConfusionClauseRealAI(t *testing.T) {
	sim, pack := ffcmatch.DefaultBattleBotSim, ffcmatch.DefaultBattleBotPack
	if v := os.Getenv("FFC_BOT_TEST_SIM"); v != "" {
		sim, pack = v, os.Getenv("FFC_BOT_TEST_PACK")
	}
	if _, err := os.Stat(sim); err != nil || testing.Short() {
		t.Skip("no simulator on this host")
	}
	defer ffcmatch.SetConfigForTest(ffcmatch.Default)
	run := func(off bool, seed int, level string) (broken, replaced, decisions int) {
		ffcmatch.SetConfigForTest(ffcmatch.Config{BattleBot: true, BattleBotSim: sim, BattleBotPack: pack, BattleBotClauseOff: off})
		s, err := battlebot.StartSim()
		if err != nil {
			t.Fatal(err)
		}
		defer s.Close()
		do := func(r map[string]any) []Line {
			ls, err := s.Do(r, 20*time.Second)
			if err != nil {
				t.Fatal(err)
			}
			return ls
		}
		send := func(side int, b []byte) {
			if l := do(map[string]any{"op": "msg", "from": side, "hex": hex.EncodeToString(b)}); l[0].Type() != "ok" {
				t.Fatalf("message refused: %v", l)
			}
		}
		for side, rows := range [][]int{{33, 140, 53}, {61, 132, 140}} { // the bot: Hypsilophodon, Metridiochoerus, Coelacanth
			for _, l := range do(map[string]any{"op": "team", "side": side, "rows": rows, "rank": 20, "formation": 0, "name": "T", "seed": seed, "team_skill": 1}) {
				if l.Type() != "team" {
					continue
				}
				for _, m := range l["messages"].([]any) {
					if b, _ := hex.DecodeString(m.(map[string]any)["hex"].(string)); len(b) < 400 {
						send(side, b)
					}
				}
			}
		}
		d := &aiDriver{sim: s, level: level, timeout: 20 * time.Second}
		turn := 0
		for step := 0; step < 400; step++ {
			lv := "easy"
			if turn == botSide {
				lv = level
			}
			ls := do(map[string]any{"op": "choose", "side": turn, "level": lv})
			a, err := parseChoose(ls, turn)
			if err != nil {
				t.Fatal(err)
			}
			if a.end == "turn" {
				turn = a.waiting
				continue
			}
			if a.end != "" {
				return
			}
			if m, ok := battlebot.ChosenMove(ls); ok && binary.LittleEndian.Uint32(a.wires[len(a.wires)-1]) == idAction {
				if got, want := hex.EncodeToString(battlebot.AttackMessage(m)), hex.EncodeToString(a.wires[len(a.wires)-1]); got != want {
					t.Fatalf("own message %s, the AI's %s", got, want)
				}
			}
			if turn == botSide {
				decisions++
				b, err := d.keepClause(a, ls)
				if err != nil {
					t.Fatal(err)
				}
				if b != a {
					replaced++
				}
				a = b
			}
			for _, w := range a.wires {
				send(turn, w)
				if binary.LittleEndian.Uint32(w) == idEndTurn {
					turn = 1 - turn
				}
			}
			if turn == 0 {
				if opp, ok := battlebot.Opponents(do(map[string]any{"op": "state"}), botSide); ok {
					n := 0
					for _, c := range opp {
						if c {
							n++
						}
					}
					if n > 1 {
						broken++
					}
				}
			}
		}
		t.Fatal("the battle does not end")
		return
	}
	// Seeds whose battle breaks the clause without the check (ffc_replay 1.13, level hard, as live); FFC_BOT_TEST_SEEDS tries
	// others. Another version may play them differently, so only the battles with the check must be clean.
	seeds := []int{8, 10}
	if v := os.Getenv("FFC_BOT_TEST_SEEDS"); v != "" {
		if err := json.Unmarshal([]byte("["+v+"]"), &seeds); err != nil {
			t.Fatal(err)
		}
	}
	for _, seed := range seeds {
		b0, _, n0 := run(true, seed, "hard")
		b1, r1, n1 := run(false, seed, "hard")
		t.Logf("seed %d: without the check broken at %d turns (%d moves); with it at %d (%d of %d moves replaced)", seed, b0, n0, b1, r1, n1)
		if b1 != 0 {
			t.Errorf("seed %d: the clause was broken", seed)
		}
	}
}
