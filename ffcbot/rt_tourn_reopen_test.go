package main

import (
	"testing"
	"time"
)

// RT (tournaments): Reopen (a voided session reopens a set decided by play, onTournamentSession) kept the old
// Deadline, ReadyA/ReadyB and Flagged. When the void comes after the original deadline (void works up to 7 days after
// a result), the very next tournamentTick handed the set to whoever pressed Ready back then, as a "deadline" forfeit,
// with no time to replay: even when the other player had won the voided session. Batch 36: a reopened set gets a
// fresh deadline and no Ready presses.
func TestRTTournReopenAfterDeadlineInstantForfeit(t *testing.T) {
	open := t0
	m := &TMatch{A: "a", B: "b", State: TMPlayable, PlayableAt: open, Deadline: open.Add(48 * time.Hour)}
	m.ReadyA = true // A pressed Ready; B just played without pressing it
	// B wins by play before the deadline.
	SetResult(m, 0, 2, "play")
	m.Flagged, m.RemindHalf, m.RemindHour, m.NoShowFlagged = true, true, true, true
	// Three days later a mod voids that session: the set is reopened.
	now := open.Add(72 * time.Hour)
	Reopen(m, now, 48)
	if act := DeadlineAction(m, now, false); act != "" {
		t.Fatalf("BUG: a set reopened after its old deadline is decided at once by the tick: %q (A advances by forfeit)", act)
	}
	if !m.Deadline.Equal(now.Add(48*time.Hour)) || !m.PlayableAt.Equal(now) || m.ReadyA || m.ReadyB || m.Flagged || m.RemindHalf ||
		m.RemindHour || m.NoShowFlagged || ReminderStep(m, now) != 0 {
		t.Fatalf("%+v", m)
	}
	if act := DeadlineAction(m, now.Add(49*time.Hour), false); act != "flag" {
		t.Fatal("the new deadline still applies:", act)
	}
	// No round time: no deadline.
	Reopen(m, now, 0)
	if !m.Deadline.IsZero() {
		t.Fatal(m.Deadline)
	}
}
