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

// DayCount: a player's rated matches on one server day: in total and per opponent. Batch 42: Week = per opponent in
// the 7 server days ending with that day, WeekCap = the weekly pair cap (rules42.go; 0 = none).
type DayCount struct {
	Total   int
	Pair    map[string]int
	Week    map[string]int
	WeekCap int
}

// RatedOnDay: player id's rated matches (from finals, any order) that started on server day `day`, leaving out
// match skip (the match being posted); Week the same over that day and the 6 before (the default weekly cap).
func RatedOnDay(finals []*Match, id, day string, dayOf DayFunc, skip int64) DayCount {
	c := DayCount{Pair: map[string]int{}, Week: map[string]int{}, WeekCap: DefaultPairWeeklyRated}
	week := map[string]bool{}
	for _, d := range weekDays(day) {
		week[d] = true
	}
	for _, m := range finals {
		if m.ID == skip || !m.Rated || m.Report.State != StateFinal || (m.A != id && m.B != id) {
			continue
		}
		d := dayOf(m.StartedAt)
		if !week[d] {
			continue
		}
		opp := OtherPlayer(m, SideOf(m, id))
		c.Week[opp]++
		if d == day {
			c.Total++
			c.Pair[opp]++
		}
	}
	return c
}

// pairFull: no rated match left vs opp today (the daily or the weekly pair cap).
func (c DayCount) pairFull(opp string) bool {
	return c.Pair[opp] >= PairDailyRated || (c.WeekCap > 0 && c.Week[opp] >= c.WeekCap)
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
	seen := map[string]bool{}
	for _, m := range []map[string]int{c.Pair, c.Week} {
		for opp := range m {
			seen[opp] = true
		}
	}
	for opp := range seen {
		if c.pairFull(opp) && !IsTombstone(opp) {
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

// SameOriginNote (batch 42): the battle post's first line for a same console / same home connection session that
// mods haven't allowed. It never says which of the two it is.
func SameOriginNote() string {
	return iconPrefix("ui_warn") + "Note: **won't count for rating**: you two played from the same console or home connection. A mod can allow this pair."
}

// CapNote: the battle post's first line when a cap is already full for the match's day ("" = it can still count).
func CapNote(a, b DayCount, bID string) string {
	switch { // batch 20: the limits are explained in /help Rating only
	case a.Pair[bID] >= PairDailyRated:
		return iconPrefix("ui_warn") + "Note: **won't count for rating**: you two reached today's limit (" + HelpRef(HelpRating) + ")."
	case a.WeekCap > 0 && a.Week[bID] >= a.WeekCap: // batch 42
		return iconPrefix("ui_warn") + "Note: **won't count for rating**: you two reached this week's limit (" + HelpRef(HelpRating) + ")."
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
	if m.SameOrigin { // batch 42: rules42.go
		rules, err := b.ratingRules(ctx)
		if err == nil && !rules.allowed(m.A, m.B) {
			return SameOriginNote()
		}
	}
	dayOf := b.cfg().DayOf()
	day := dayOf(m.StartedAt)
	ca, cb := RatedOnDay(fa, m.A, day, dayOf, m.ID), RatedOnDay(fb, m.B, day, dayOf, m.ID)
	ca.WeekCap, cb.WeekCap = b.cfg().RatingRules().PairWeekly, b.cfg().RatingRules().PairWeekly
	return CapNote(ca, cb, m.B)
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
	c := RatedOnDay(fin, id, dayOf(b.now()), dayOf, 0)
	c.WeekCap = b.cfg().RatingRules().PairWeekly
	return CapsLeftText(c, func(o string) string { return b.displayName(guildID, o) })
}
