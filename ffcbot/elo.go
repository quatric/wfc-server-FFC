package main

import (
	"math"
	"sort"
	"time"
)

// Elo (owner decisions 2026-12-06/07): one rating per Discord account, start 1000. One Elo update per SESSION: the
// session's result is whoever won more battles in its final score (score.go); equal wins (including only draws) is a
// drawn session (0.5). So 3-2 counts as one win. K = 40 for a player's first 10 rated sessions, then 20 (each side
// uses its own K, so the two changes can differ). "Didn't finish" changes nothing. Daily caps, per SERVER day of the
// session's start (serverday.go: 06:00 America/New_York by default), in session order: a pair gets at most PairDailyRated rated sessions, and one player at most
// PlayerDailyRated rated sessions in total; a session over either cap is recorded (its battles still count in the
// battle W-L-D) but not rated, and does not use up either budget. The same Discord account on both sides is never
// rated (the bot never posts such a session). Ratings are a chronological replay of every final session, so a mod
// void simply drops a session and replays.
//
// Frozen rated status (owner-approved ops rule, 2026-12-09): once a session has been posted as final, its rated /
// capped status is FROZEN (RatedInput.Frozen). A later replay never flips it: a frozen-rated session stays rated
// (its Elo change can still move with the ratings before it), a frozen-capped one stays unrated. A session that
// becomes final later (a dispute settled days afterwards, a mod's /match create) is checked against what is LEFT of
// that day's budgets after every frozen-rated session of the same server day, so it is the late one that goes over
// the cap, never a result players already saw.
const (
	StartRating      = 1000.0
	KNew             = 40.0
	KSettled         = 20.0
	ProvisionalN     = 10
	PairDailyRated   = 3  // rated sessions per pair per server day (serverday.go)
	PlayerDailyRated = 20 // rated sessions per player per server day (all opponents)
	LeaderboardMinN  = 5  // legacy (batch 42: the board needs an established player, rules42.go)
	ActiveWindow     = 30 * 24 * time.Hour
)

// ratedInputs: the replay input for final sessions (tournament sets unrated; frozen rated status, see above).
func ratedInputs(finals []*Match) []RatedInput {
	in := make([]RatedInput, 0, len(finals))
	for _, m := range finals {
		in = append(in, RatedInput{ID: m.ID, A: m.A, B: m.B, Outcome: m.Report.Outcome, StartedAt: m.StartedAt,
			Unrated: m.TID != 0 && !m.TRated, NoCap: m.TID != 0 && m.TRated, Frozen: m.Frozen, FrozenRated: m.Rated,
			DurationS: m.DurationS, SameOrigin: m.SameOrigin})
	}
	return in
}

// RatedInput is one final session for the replay.
type RatedInput struct {
	ID        int64
	A, B      string // Discord ids
	Outcome   string // a score claim (score.go); anything else (dnf) is skipped
	StartedAt time.Time
	// Tournament sets (tournament.go): Unrated = the tournament doesn't count for Elo (battles still count in the
	// battle record); NoCap = a rated tournament set, outside the daily caps (and not using up their budget).
	Unrated, NoCap bool
	// Frozen: the session's rated status was fixed when it was posted as final; FrozenRated is that status.
	Frozen, FrozenRated bool
	// Batch 42: the session's length (established players, rules42.go) and the game server's same console /
	// same network flag (unrated unless mods allowed the pair).
	DurationS  int
	SameOrigin bool
}

// Which daily cap stopped a session from being rated (MatchDelta.CapKind; shown to players, batch 16).
const (
	CapPair   = "pair"   // the pair already had PairDailyRated rated sessions that server day
	CapPlayer = "player" // one of them already had PlayerDailyRated rated sessions that server day
	// Batch 42 (rules42.go):
	CapPairWeek = "pair_week" // the pair already had RatingRules.PairWeekly rated sessions in the last 7 server days
	CapOrigin   = "origin"    // same console or same home connection, and mods haven't allowed the pair
)

// capKind: the cap that is full for this pair/day ("" = none). pairWeekN: the pair's rated sessions in the 7 server
// days up to this one (batch 42).
func (r RatingRules) capKind(pairN, pairWeekN, aN, bN int) string {
	switch {
	case pairN >= PairDailyRated:
		return CapPair
	case r.PairWeekly > 0 && pairWeekN >= r.PairWeekly:
		return CapPairWeek
	case aN >= PlayerDailyRated || bN >= PlayerDailyRated:
		return CapPlayer
	}
	return ""
}

// MatchDelta is the replay result for one session.
type MatchDelta struct {
	Rated          bool    // the session was rated
	Capped         bool    // not rated because a daily cap was reached
	CapKind        string  // batch 16: which cap (CapPair or CapPlayer; "" = not capped or unknown), for the post
	DeltaA, DeltaB int     // rounded change shown to players
	AfterA, AfterB float64 // ratings after the session
	// Batch 42 (rules42.go): NewSide = the side ("a" / "b") whose player was not established yet, so the other,
	// established player's change was scaled down; NewOpps = that player's qualifying opponents before the session.
	NewSide          string
	NewOpps, NewNeed int // NewNeed: the opponents it takes (the rule at the time)
}

// PlayerRating is a player's state after the replay.
type PlayerRating struct {
	DiscordID string
	Rating    float64
	Rated     int // rated sessions
	// Session record over rated sessions (what Elo saw).
	Wins, Losses, Draws int
	// Battle record over every final session score, rated or not.
	BattleWins, BattleLosses, BattleDraws int
	LastRatedAt                           time.Time
	// Batch 42: different opponents in rated sessions of at least the established length (rules42.go Established).
	Opponents int
}

func expected(ra, rb float64) float64 { return 1 / (1 + math.Pow(10, (rb-ra)/400)) }

func kFor(rated int) float64 {
	if rated < ProvisionalN {
		return KNew
	}
	return KSettled
}

func pairKey(a, b string) string {
	if a > b {
		a, b = b, a
	}
	return a + ":" + b
}

// SessionResult: 1 when A won more battles, 0 when B did, 0.5 when wins are equal.
func SessionResult(sc Score) float64 {
	switch {
	case sc.A > sc.B:
		return 1
	case sc.B > sc.A:
		return 0
	}
	return 0.5
}

// Replay rates sessions in start order (ties by id), with the default server day.
func Replay(in []RatedInput) (map[string]*PlayerRating, map[int64]MatchDelta) {
	return ReplayWith(in, defaultServerDay)
}

// ReplayWith is Replay with the server-day function from the config (the other batch 42 rules at their defaults).
func ReplayWith(in []RatedInput, dayOf DayFunc) (map[string]*PlayerRating, map[int64]MatchDelta) {
	return ReplayRules(in, DefaultRatingRules(dayOf))
}

// ReplayRules is Replay with every configurable rule (rules42.go).
func ReplayRules(in []RatedInput, r RatingRules) (map[string]*PlayerRating, map[int64]MatchDelta) {
	dayOf := r.DayOf
	if dayOf == nil {
		dayOf = defaultServerDay
	}
	ms := append([]RatedInput(nil), in...)
	sort.Slice(ms, func(i, j int) bool {
		if !ms[i].StartedAt.Equal(ms[j].StartedAt) {
			return ms[i].StartedAt.Before(ms[j].StartedAt)
		}
		return ms[i].ID < ms[j].ID
	})
	players := map[string]*PlayerRating{}
	get := func(id string) *PlayerRating {
		p := players[id]
		if p == nil {
			p = &PlayerRating{DiscordID: id, Rating: StartRating}
			players[id] = p
		}
		return p
	}
	perPairDay := map[string]int{}
	perPlayerDay := map[string]int{}
	// pairWeek: the pair's rated sessions in the 7 server days ending with day (batch 42; days as dayOf gives them).
	pairWeek := func(pair, day string) int {
		n := 0
		for _, d := range weekDays(day) {
			n += perPairDay[pair+"@"+d]
		}
		return n
	}
	// Frozen rated sessions use up their day's budgets first (whenever they started that day).
	for _, m := range ms {
		if _, ok := ParseClaim(m.Outcome); !ok || m.A == m.B || m.Unrated || m.NoCap || !m.Frozen || !m.FrozenRated {
			continue
		}
		day := "@" + dayOf(m.StartedAt)
		perPairDay[pairKey(m.A, m.B)+day]++
		perPlayerDay[m.A+day]++
		perPlayerDay[m.B+day]++
	}
	opps := OpponentSet{}
	deltas := map[int64]MatchDelta{}
	for _, m := range ms {
		sc, ok := ParseClaim(m.Outcome)
		if m.A == m.B || !ok {
			continue
		}
		dayKey := dayOf(m.StartedAt)
		day := "@" + dayKey
		pair := pairKey(m.A, m.B)
		pairDay, aDay, bDay := pair+day, m.A+day, m.B+day
		pa, pb := get(m.A), get(m.B)
		pa.BattleWins += sc.A
		pa.BattleLosses += sc.B
		pa.BattleDraws += sc.D
		pb.BattleWins += sc.B
		pb.BattleLosses += sc.A
		pb.BattleDraws += sc.D
		if m.Unrated {
			deltas[m.ID] = MatchDelta{AfterA: pa.Rating, AfterB: pb.Rating}
			continue
		}
		capped := func(kind string) {
			deltas[m.ID] = MatchDelta{Capped: true, CapKind: kind, AfterA: pa.Rating, AfterB: pb.Rating}
		}
		// Batch 42: same console / same home connection: unrated unless mods allowed the pair (never a rated tournament
		// set, and never a session already shown as rated).
		if m.SameOrigin && !m.NoCap && !(m.Frozen && m.FrozenRated) && (m.Frozen || !r.allowed(m.A, m.B)) {
			capped(CapOrigin)
			continue
		}
		switch {
		case m.Frozen && !m.NoCap:
			if !m.FrozenRated {
				// The cap that is full now (every frozen-rated session of the day counted) is the likely reason.
				capped(r.capKind(perPairDay[pairDay], pairWeek(pair, dayKey), perPlayerDay[aDay], perPlayerDay[bDay]))
				continue
			}
			// Frozen rated: rated, its budget already counted above.
		case m.NoCap:
		case r.capKind(perPairDay[pairDay], pairWeek(pair, dayKey), perPlayerDay[aDay], perPlayerDay[bDay]) != "":
			capped(r.capKind(perPairDay[pairDay], pairWeek(pair, dayKey), perPlayerDay[aDay], perPlayerDay[bDay]))
			continue
		default:
			perPairDay[pairDay]++
			perPlayerDay[aDay]++
			perPlayerDay[bDay]++
		}
		sa := SessionResult(sc)
		ea := expected(pa.Rating, pb.Rating)
		da := kFor(pa.Rated) * (sa - ea)
		db := kFor(pb.Rated) * ((1 - sa) - (1 - ea))
		// Batch 42 (option 1): an established player's change against a player who isn't established yet is scaled
		// down (gains and losses alike); the new player's own change stays whole.
		d := MatchDelta{Rated: true}
		if r.scales(m.StartedAt) {
			estA, estB := r.Established(opps.Count(m.A)), r.Established(opps.Count(m.B))
			switch {
			case estA && !estB:
				da *= r.NewFactor
				d.NewSide, d.NewOpps, d.NewNeed = "b", opps.Count(m.B), r.EstOpponents
			case estB && !estA:
				db *= r.NewFactor
				d.NewSide, d.NewOpps, d.NewNeed = "a", opps.Count(m.A), r.EstOpponents
			}
		}
		pa.Rating += da
		pb.Rating += db
		pa.Rated++
		pb.Rated++
		switch sa {
		case 1:
			pa.Wins++
			pb.Losses++
		case 0:
			pb.Wins++
			pa.Losses++
		default:
			pa.Draws++
			pb.Draws++
		}
		pa.LastRatedAt, pb.LastRatedAt = m.StartedAt, m.StartedAt
		if r.Counts(m.DurationS) {
			opps.Add(m.A, m.B)
		}
		d.DeltaA, d.DeltaB, d.AfterA, d.AfterB = int(math.Round(da)), int(math.Round(db)), pa.Rating, pb.Rating
		deltas[m.ID] = d
	}
	for id, p := range players {
		p.Opponents = opps.Count(id)
	}
	return players, deltas
}

// Board is the leaderboard order: established players (batch 42: rated sessions vs EstablishedOpponents different
// players, rules42.go) with one rated session in the last ActiveWindow, by rating.
func Board(players map[string]*PlayerRating, now time.Time) []*PlayerRating {
	return BoardWindow(players, now, ActiveWindow)
}

// BoardWindow is Board with the configured inactivity window (batch 14: leaderboard_inactive_days). Players outside
// it keep their rating and are back on the board with their next rated session.
func BoardWindow(players map[string]*PlayerRating, now time.Time, window time.Duration) []*PlayerRating {
	return BoardRules(players, now, window, DefaultRatingRules(nil))
}

// BoardRules is BoardWindow with the configured established rule (batch 42).
func BoardRules(players map[string]*PlayerRating, now time.Time, window time.Duration, r RatingRules) []*PlayerRating {
	var out []*PlayerRating
	for _, p := range players {
		if r.EstablishedPlayer(p) && now.Sub(p.LastRatedAt) <= window {
			out = append(out, p)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Rating != out[j].Rating {
			return out[i].Rating > out[j].Rating
		}
		return out[i].DiscordID < out[j].DiscordID
	})
	return out
}

// RankOf: 1-based board rank, 0 when not on the board.
func RankOf(board []*PlayerRating, id string) int {
	for i, p := range board {
		if p.DiscordID == id {
			return i + 1
		}
	}
	return 0
}

// Shown: a rating as players see it (rounded to the nearest point; the same rounding everywhere).
func Shown(r float64) int { return int(math.Round(r)) }
