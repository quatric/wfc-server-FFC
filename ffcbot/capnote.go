package main

import (
	"context"
	"fmt"
	"log"
	"sort"
	"strings"
)

// Daily-limit warnings before a match counts (batch 17a, owner). /profile (your own) shows how many rated matches
// are left today and the players you can't play a rated match against any more today; a battle post says up front
// that the match won't count for rating when a cap is already full for that server day (elo.go: PairDailyRated per
// pair, PlayerDailyRated per player). Counted from the rated final matches of the same server day; the replay stays
// the authority (a mod's void can free a cap, a later dispute result can take one).

// DayCount: a player's rated matches on one server day: in total and per opponent.
type DayCount struct {
	Total int
	Pair  map[string]int
}

// RatedOnDay: player id's rated matches (from finals, any order) that started on server day `day`, leaving out
// match skip (the match being posted).
func RatedOnDay(finals []*Match, id, day string, dayOf DayFunc, skip int64) DayCount {
	c := DayCount{Pair: map[string]int{}}
	for _, m := range finals {
		if m.ID == skip || !m.Rated || m.Report.State != StateFinal || (m.A != id && m.B != id) || dayOf(m.StartedAt) != day {
			continue
		}
		c.Total++
		c.Pair[OtherPlayer(m, SideOf(m, id))]++
	}
	return c
}

// CapsLeftText: "Rated matches left today: 17 (none left vs Tyra, Max)". names = display names of opponents.
func CapsLeftText(c DayCount, names func(id string) string) string {
	left := PlayerDailyRated - c.Total
	if left < 0 {
		left = 0
	}
	t := fmt.Sprintf("Rated matches left today: %d", left)
	if left == 0 {
		return t + " (new day at 6 AM Eastern)"
	}
	var full []string
	for opp, n := range c.Pair {
		if n >= PairDailyRated && !IsTombstone(opp) {
			full = append(full, opp)
		}
	}
	sort.Strings(full)
	if len(full) > 0 {
		var ns []string
		for _, id := range full {
			ns = append(ns, escapeName(names(id)))
		}
		t += " (none left vs " + strings.Join(ns, ", ") + ")"
	}
	return t
}

// CapNote: the battle post's first line when a cap is already full for the match's day ("" = it can still count).
func CapNote(a, b DayCount, bID string) string {
	switch { // batch 20: the limits are explained in /help Rating only
	case a.Pair[bID] >= PairDailyRated:
		return iconPrefix("ui_warn") + "Note: **won't count for rating**: you two reached today's limit (" + HelpRef(HelpRating) + ")."
	case a.Total >= PlayerDailyRated || b.Total >= PlayerDailyRated:
		return iconPrefix("ui_warn") + "Note: **won't count for rating**: one of you reached today's limit (" + HelpRef(HelpRating) + ")."
	}
	return ""
}

// capNote: CapNote for an open, non-tournament match m ("" otherwise; a tournament match has its own label instead).
func (b *Bot) capNote(ctx context.Context, m *Match) string {
	if b.store == nil || m.TID != 0 || !m.Report.Open() {
		return ""
	}
	fa, err := b.store.FinalOf(ctx, m.A)
	if err != nil {
		log.Printf("cap note %d: %v", m.ID, err)
		return ""
	}
	fb, err := b.store.FinalOf(ctx, m.B)
	if err != nil {
		log.Printf("cap note %d: %v", m.ID, err)
		return ""
	}
	dayOf := b.cfg().DayOf()
	day := dayOf(m.StartedAt)
	return CapNote(RatedOnDay(fa, m.A, day, dayOf, m.ID), RatedOnDay(fb, m.B, day, dayOf, m.ID), m.B)
}

// capsLine: the /profile line for player id today ("" without data).
func (b *Bot) capsLine(ctx context.Context, guildID, id string) string {
	if b.store == nil {
		return ""
	}
	fin, err := b.store.FinalOf(ctx, id)
	if err != nil {
		return ""
	}
	dayOf := b.cfg().DayOf()
	return CapsLeftText(RatedOnDay(fin, id, dayOf(b.now()), dayOf, 0), func(o string) string { return b.displayName(guildID, o) })
}
