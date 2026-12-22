package relay

import (
	"strings"
	"testing"
	"time"
)

// Batch 106: the AI's own limit stays below the bot's, with room for its fallback, and shrinks when matches share it.
func TestThinkTime(t *testing.T) {
	for _, c := range []struct {
		timeout time.Duration
		matches int
		want    time.Duration
	}{{8 * time.Second, 1, 5 * time.Second}, {8 * time.Second, 2, 2 * time.Second}, {8 * time.Second, 3, 2 * time.Second},
		{2 * time.Second, 3, 1250 * time.Millisecond}, {100 * time.Millisecond, 1, 500 * time.Millisecond}} {
		if got := thinkTime(c.timeout, c.matches); got != c.want {
			t.Errorf("%v, %d matches: %v, want %v", c.timeout, c.matches, got, c.want)
		}
	}
}

func TestAITrouble(t *testing.T) {
	fine := []Line{{"type": "choice"}, {"type": "bot_done", "how": "auto_end_turn"}, {"type": "done"}}
	if n := aiTrouble(fine); n != "" {
		t.Error(n)
	}
	if n := aiTrouble([]Line{{"type": "warning", "error": "search hung"}, {"type": "bot_done", "how": "attack"}}); !strings.Contains(n, "search hung") {
		t.Error(n)
	}
	if aiTrouble([]Line{{"type": "bot_done", "how": "fallback_end_turn"}}) == "" {
		t.Error("a fallback went unnoticed")
	}
}

func TestHowItEnded(t *testing.T) {
	giveUp := []byte{0xe5, 0, 1, 0, 1, 0, 0, 0, 1, 0, 0, 0}
	for want, c := range map[string]struct {
		b    botSession
		body []byte
	}{
		"give-up, winner side 1":                     {botSession{actorKnown: true}, giveUp},
		"knockout, winner side 1":                    {botSession{simOver: true, simWinner: 1}, nil},
		"knockout on the host's turn, winner side 0": {botSession{actorKnown: true}, nil},
		"draw":     {botSession{simOver: true, simWinner: -1}, nil},
		"knockout": {botSession{actorKnown: true, botActs: true}, nil},
	} {
		if got := c.b.howItEnded(c.body); got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
}
