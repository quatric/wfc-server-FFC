package main

import (
	"context"
	"log"
	"time"
)

// Batch 38 items 3-5 (owner-approved): looking-for-battle, tournament and calibration events in bot_events with a
// small JSON data column (store_batch38.go). No Discord id, name or typed text goes into data.

// eventData records a bot event with details; a failure is only logged.
func (b *Bot) eventData(ctx context.Context, kind string, matchID int64, guildID string, data map[string]any) {
	if b.store == nil {
		return
	}
	if err := b.store.AddEventData(ctx, kind, matchID, guildID, data); err != nil {
		log.Printf("event %s: %v", kind, err)
	}
}

// waitMinutes: whole minutes from since to until, never below 0.
func waitMinutes(since, until time.Time) int {
	if !until.After(since) {
		return 0
	}
	return int(until.Sub(since) / time.Minute)
}

// LFBTierKind: what a board entry's tier counts as: "any", one of the configured "<label> tier" choices as is, or
// "other" for a typed tier (the text itself is never stored).
func LFBTierKind(labels []string, tier string) string {
	if tier == "" {
		return "any"
	}
	for _, l := range labels {
		if tier == LFBTierText(l) {
			return tier
		}
	}
	return "other"
}

// calibEvent (item 5): a session became final: (games in its score, session seconds) for the dashboard's
// minutes-per-battle estimate. A later score correction adds a newer row for the same match_id (use the latest).
func (b *Bot) calibEvent(ctx context.Context, m *Match) {
	sc, ok := ParseClaim(m.Report.Outcome)
	if !ok || sc.Total() == 0 {
		return
	}
	b.eventData(ctx, EventCalib, m.ID, "", map[string]any{"games": sc.Total(), "duration_s": m.DurationS})
}

// CalibQuery: the dashboard's (games, duration_s) pairs, one per match that is final now, from its latest calib
// event (a mod's correction adds a newer one). Minutes per battle = sum(duration_s) / sum(games) / 60.
const CalibQuery = `SELECT DISTINCT ON (e.match_id) e.match_id, (e.data->>'games')::int, (e.data->>'duration_s')::int
FROM bot_events e JOIN matches m ON m.id = e.match_id
WHERE e.kind = 'calib' AND m.state = 'final'
ORDER BY e.match_id, e.id DESC`
