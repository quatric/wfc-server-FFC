package main

import (
	"context"
)

// afterTournamentChange: batch 17c follow-ups of every tournament change (renderTournament runs after each one):
// the temporary role follows who is still in, the Discord event follows the stage, and set threads are closed once
// the tournament is over.
func (b *Bot) afterTournamentChange(ctx context.Context, t *Tournament) {
	if b.store == nil {
		return
	}
	b.syncTournamentRole(ctx, t)
	b.syncTournamentEvent(ctx, t)
	if t.State == TStateFinished || t.State == TStateCancelled {
		b.closeTournamentThreads(ctx, t)
	}
}

// closeTournamentThreads archives every set thread of a tournament that is over.
func (b *Bot) closeTournamentThreads(ctx context.Context, t *Tournament) {
	ths, err := b.store.TournamentThreads(ctx, t.ID)
	if err != nil {
		return
	}
	for _, th := range ths {
		if !th.Archived {
			_ = b.setArchived(ctx, th.ThreadID, true)
		}
	}
}
