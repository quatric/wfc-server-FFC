package relay

import (
	"testing"

	"wwfc/battlebot"
)

// Batch 122: the AI answers an error twice (a busy host): the bot asks again and plays on. After a third error it gives up.
func TestBattleBotAsksAgain(t *testing.T) {
	for i, tc := range []struct {
		busy   string
		giveUp bool
	}{{"1", false}, {"2", false}, {"1000", true}} {
		t.Run(tc.busy, func(t *testing.T) {
			setBotTimingForTest(t)
			botConfigForTest(t, 3, "FAKE_BUSY="+tc.busy, "FAKE_FIRST=1")
			r, m, ds := startBotMatch(t, 600000440+uint32(i))
			defer r.Close()
			defer ds.conn.Close()
			ds.dwcHandshake()
			ds.lobbySetup(true)
			ds.sendApp(dsf("sideReady"))
			if !tc.giveUp {
				ds.expect(idSideReady)
				ds.botCommand(idAction2)
				if m.Ended() || battlebot.SimsRunning() != 1 {
					t.Fatal("the match did not go on")
				}
				return
			}
			ds.sendApp(dsf("turnReady"))
			if f := ds.expectEventually(idEnd); u32at(f.body, 4) != 0 || f.body[8] != 1 {
				t.Fatalf("bot give-up %x: want host wins, gave up", f.body)
			}
		})
	}
}
