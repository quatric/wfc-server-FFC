package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"sort"
	"sync"
	"time"

	"github.com/bwmarrin/discordgo"
)

// Batch 38 item 7 (owner-approved): "Busiest: 9–11 PM ET" in the weekly post. The bot can't read an hourly history
// from the game server (its bot API has the live counts only; the hourly data is behind the admin API), so it keeps
// its own: the status poll's online count (every minute) is averaged per hour of the day in America/New_York and kept
// in meta `online_hourly` (counts only: per date and hour, the sum and number of samples; 14 days kept, written once an
// hour). The line uses the last 7 days and is shown only when every hour of the day was sampled on at least
// bestTimeMinDays of them and the busiest two hours average at least one player online.

const (
	onlineMetaKey   = "online_hourly"
	onlineKeepDays  = 14
	bestTimeDays    = 7
	bestTimeMinDays = 5
	bestTimeZone    = "America/New_York"
)

var bestTimeLoc = func() *time.Location {
	l, err := time.LoadLocation(bestTimeZone)
	if err != nil {
		panic(err)
	}
	return l
}()

// HourBucket: one hour's samples (sum of online counts, number of samples).
type HourBucket struct {
	Sum int `json:"s"`
	N   int `json:"n"`
}

type onlineState struct {
	mu      sync.Mutex
	loaded  bool
	buckets map[string]HourBucket // "2006-01-02T15" (New York time) -> samples
	hour    string                // the hour being filled
}

func onlineHourKey(t time.Time) string { return t.In(bestTimeLoc).Format("2006-01-02T15") }

// onlineSample adds one status-poll count (ok false: the game server didn't answer, nothing is added). When the hour
// changes, the profile is saved (and days older than onlineKeepDays dropped).
func (b *Bot) onlineSample(n int, ok bool) {
	if !ok || n < 0 || b.store == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	st := &b.online
	st.mu.Lock()
	defer st.mu.Unlock()
	if !b.loadOnline(ctx) {
		return // tried again at the next sample
	}
	now := b.now()
	key := onlineHourKey(now)
	hb := st.buckets[key]
	hb.Sum, hb.N = hb.Sum+n, hb.N+1
	st.buckets[key] = hb
	if st.hour != key {
		st.hour = key
		PruneHourBuckets(st.buckets, now)
		raw, _ := json.Marshal(st.buckets)
		if err := b.store.SetMeta(ctx, onlineMetaKey, string(raw)); err != nil {
			log.Printf("online profile save: %v", err)
		}
	}
}

// loadOnline reads the saved profile once (caller holds b.online.mu); false = the database didn't answer.
func (b *Bot) loadOnline(ctx context.Context) bool {
	st := &b.online
	if st.loaded {
		return true
	}
	if b.store == nil {
		return false
	}
	v, err := b.store.Meta(ctx, onlineMetaKey)
	if err != nil {
		log.Printf("online profile: %v", err)
		return false
	}
	st.buckets = map[string]HourBucket{}
	if v != "" {
		if err := json.Unmarshal([]byte(v), &st.buckets); err != nil {
			log.Printf("online profile: %v (starting over)", err)
			st.buckets = map[string]HourBucket{}
		}
	}
	st.loaded = true
	return true
}

// PruneHourBuckets drops the buckets of days older than onlineKeepDays before now's date.
func PruneHourBuckets(m map[string]HourBucket, now time.Time) {
	oldest := now.In(bestTimeLoc).AddDate(0, 0, -(onlineKeepDays - 1)).Format("2006-01-02")
	for k := range m {
		if len(k) < 10 || k[:10] < oldest {
			delete(m, k)
		}
	}
}

// HourProfile: the average online count per hour of the day (New York time) over the bestTimeDays days up to now's
// date, and on how many of those days each hour was sampled.
func HourProfile(m map[string]HourBucket, now time.Time) (avg [24]float64, days [24]int) {
	from := now.In(bestTimeLoc).AddDate(0, 0, -(bestTimeDays - 1)).Format("2006-01-02")
	var sum [24]float64
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		b := m[k]
		if len(k) != 13 || k[:10] < from || b.N == 0 {
			continue
		}
		var h int
		if _, err := fmt.Sscanf(k[11:], "%d", &h); err != nil || h < 0 || h > 23 {
			continue
		}
		sum[h] += float64(b.Sum) / float64(b.N)
		days[h]++
	}
	for h := range sum {
		if days[h] > 0 {
			avg[h] = sum[h] / float64(days[h])
		}
	}
	return avg, days
}

// BestTime: "9–11 PM ET", the two consecutive hours with the most players online on average; ok false when there
// isn't enough data (an hour sampled on fewer than bestTimeMinDays of the last bestTimeDays days) or nobody is
// usually on (under one player on average).
func BestTime(m map[string]HourBucket, now time.Time) (string, bool) {
	best, ok := BestHour(m, now)
	if !ok {
		return "", false
	}
	return HourRange(best, (best+2)%24) + " ET", true
}

// BestHour: the New York hour that starts BestTime's two hours.
func BestHour(m map[string]HourBucket, now time.Time) (int, bool) {
	avg, days := HourProfile(m, now)
	for _, d := range days {
		if d < bestTimeMinDays {
			return 0, false
		}
	}
	best, bestScore := 0, -1.0
	for h := 0; h < 24; h++ {
		if s := avg[h] + avg[(h+1)%24]; s > bestScore {
			best, bestScore = h, s
		}
	}
	if bestScore/2 < 1 {
		return 0, false
	}
	return best, true
}

// BestTimeLocal: BestTime's two hours as Discord times ("<t:…:t>–<t:…:t>"), the next time they come round after now,
// so each player reads them in their own time zone (batch 55, U22: was "9–11 PM ET").
func BestTimeLocal(hour int, now time.Time) string {
	l := now.In(bestTimeLoc)
	from := time.Date(l.Year(), l.Month(), l.Day(), hour, 0, 0, 0, bestTimeLoc)
	if from.Before(l) {
		from = time.Date(l.Year(), l.Month(), l.Day()+1, hour, 0, 0, 0, bestTimeLoc)
	}
	return ts(from, "t") + "–" + ts(from.Add(2*time.Hour), "t")
}

// HourRange: "9–11 PM", "11 PM–1 AM", "12–2 PM".
func HourRange(from, to int) string {
	f, fs := hour12(from)
	t, ts := hour12(to)
	if fs == ts {
		return fmt.Sprintf("%d–%d %s", f, t, ts)
	}
	return fmt.Sprintf("%d %s–%d %s", f, fs, t, ts)
}

func hour12(h int) (int, string) {
	suffix := "AM"
	if h >= 12 {
		suffix = "PM"
	}
	h %= 12
	if h == 0 {
		h = 12
	}
	return h, suffix
}

// bestTimeLine: the weekly post's line ("" = not enough data yet).
func (b *Bot) bestTimeLine() string {
	st := &b.online
	st.mu.Lock()
	defer st.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if !b.loadOnline(ctx) {
		return ""
	}
	if h, ok := BestHour(st.buckets, b.now()); ok {
		return "**Busiest time:** " + BestTimeLocal(h, b.now()) + " (last 7 days)"
	}
	return ""
}

// WithBestTime adds the "Busiest" line to the weekly highlights embed (a new embed when the week had no highlights).
func WithBestTime(e *discordgo.MessageEmbed, line string) *discordgo.MessageEmbed {
	if line == "" {
		return e
	}
	if e == nil {
		return &discordgo.MessageEmbed{Title: "This week's highlights", Color: 0x2a7a3b, Description: line}
	}
	cp := *e
	cp.Description = truncRunes(cp.Description, 4000-len([]rune(line))-1) + "\n" + line
	return &cp
}
