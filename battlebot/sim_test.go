package battlebot

import (
	"os"
	"strings"
	"testing"
	"time"

	"wwfc/battlebot/fakesim"
	"wwfc/ffcmatch"
)

// TestMain lets the test binary run as the fake serve process (fakesim).
func TestMain(m *testing.M) {
	fakesim.Main()
	os.Exit(m.Run())
}

// useFake runs the fake serve process. The config must set BattleBotMemMB -1: a Go program cannot start under an
// address-space limit (the real simulator, a small static i386 binary, can).
func useFake(t *testing.T, env ...string) {
	t.Helper()
	if c := ffcmatch.GetConfig(); c.BattleBotMemMB >= 0 {
		c.BattleBotMemMB = -1
		ffcmatch.SetConfigForTest(c)
	}
	saved := SimCommand
	SimCommand = func(ffcmatch.Config) (string, []string, []string) { return fakesim.Command("TestMain", env...) }
	t.Cleanup(func() {
		SimCommand = saved
		waitNoSims(t)
	})
}

func waitNoSims(t *testing.T) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for SimsRunning() != 0 {
		if time.Now().After(deadline) {
			t.Fatalf("%d AI processes left", SimsRunning())
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// A request round trip with the fake serve process, then Close kills it and frees its slot.
func TestSimRoundTrip(t *testing.T) {
	setConfig(t, ffcmatch.Config{BattleBotMax: 2})
	useFake(t)
	s, err := StartSim()
	if err != nil {
		t.Fatal(err)
	}
	lines, err := s.Do(map[string]any{"op": "team", "side": 1, "rows": []int{1, 2, 3}, "name": "FFC Bot"}, 2*time.Second)
	if err != nil || len(lines) != 2 || lines[0].Type() != "team" || lines[1].Type() != "done" {
		t.Fatalf("team: %v %v", lines, err)
	}
	if SimsRunning() != 1 {
		t.Fatalf("running %d", SimsRunning())
	}
	s.Close()
	s.Close()
	if _, err := s.Do(map[string]any{"op": "state"}, time.Second); err == nil {
		t.Fatal("Do after Close")
	}
}

// At most battle_bot_max processes run at once.
func TestSimCap(t *testing.T) {
	setConfig(t, ffcmatch.Config{BattleBotMax: 1})
	useFake(t)
	a, err := StartSim()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := StartSim(); err != ErrSimFull {
		t.Fatalf("second process: %v", err)
	}
	a.Close()
	waitNoSims(t)
	b, err := StartSim()
	if err != nil {
		t.Fatal(err)
	}
	b.Close()
}

// A process that dies, hangs or answers garbage fails the request (never blocks past the timeout) and is gone after.
func TestSimFailures(t *testing.T) {
	for _, mode := range []string{"die_on_choose", "hang_on_choose", "garbage_on_choose"} {
		t.Run(mode, func(t *testing.T) {
			setConfig(t, ffcmatch.Config{})
			useFake(t, "FAKE_MODE="+mode)
			s, err := StartSim()
			if err != nil {
				t.Fatal(err)
			}
			start := time.Now()
			_, err = s.Do(map[string]any{"op": "choose", "side": 1, "level": "hard"}, 300*time.Millisecond)
			if err == nil {
				t.Fatal("no error")
			}
			if time.Since(start) > 2*time.Second {
				t.Fatalf("took %v", time.Since(start))
			}
			s.Close()
		})
	}
	setConfig(t, ffcmatch.Config{})
	useFake(t, "FAKE_MODE=die_on_start")
	if _, err := StartSim(); err == nil || !strings.Contains(err.Error(), "did not start") {
		t.Fatalf("die on start: %v", err)
	}
}

// Batch 85: one team/state/choose request at a time across all bot matches; msg requests skip the queue, and a
// request gives up after aiQueueWait.
func TestAISlotOneAtATime(t *testing.T) {
	setConfig(t, ffcmatch.Config{BattleBotMax: 2})
	useFake(t)
	s, err := StartSim()
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	old := aiQueueWait
	aiQueueWait = 100 * time.Millisecond
	defer func() { aiQueueWait = old }()
	aiSlot <- struct{}{} // another match's request is running
	start := time.Now()
	if _, err := s.Do(map[string]any{"op": "state"}, time.Second); err == nil || time.Since(start) < 90*time.Millisecond {
		t.Fatalf("state ran while the slot was taken: %v", err)
	}
	<-aiSlot // that request finished
	if _, err := s.Do(map[string]any{"op": "team", "side": 1, "rows": []int{1, 2, 3}, "name": "FFC Bot"}, 2*time.Second); err != nil {
		t.Fatalf("team after the slot freed: %v", err)
	}
	if len(aiSlot) != 0 {
		t.Fatal("slot not released after a request")
	}
}
