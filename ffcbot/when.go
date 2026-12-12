package main

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Tournament dates (batch 17c, owner: "pickers instead of typed dates"). The date options offer presets by
// autocomplete ("in 1 hour", "tonight 8 PM ET", "tomorrow 8 PM ET", "Saturday 2 PM ET" ...); a picked preset sends
// the canonical "YYYY-MM-DD HH:MM" (Eastern), which ParseWhen reads back. Free text still works: the old
// "YYYY-MM-DD HH:MM" and a few plain forms ("in 2 hours", "tonight", "tomorrow 7pm", "saturday 2 pm", "9:30pm").
// The reply shows the time as a Discord timestamp, so the mod sees it in their own time zone to confirm. Pure.

// whenLayout: the canonical value of a picked preset (Eastern, the bot's zone).
const whenLayout = "2006-01-02 15:04"

var (
	reIn      = regexp.MustCompile(`^in (\d{1,3}) ?(m|min|mins|minute|minutes|h|hr|hrs|hour|hours|d|day|days)$`)
	reClock   = regexp.MustCompile(`^(\d{1,2})(?::(\d{2}))? ?(am|pm|a\.m\.|p\.m\.)?$`)
	weekdayOf = map[string]time.Weekday{"sunday": time.Sunday, "sun": time.Sunday, "monday": time.Monday, "mon": time.Monday,
		"tuesday": time.Tuesday, "tue": time.Tuesday, "tues": time.Tuesday, "wednesday": time.Wednesday, "wed": time.Wednesday,
		"thursday": time.Thursday, "thu": time.Thursday, "thurs": time.Thursday, "friday": time.Friday, "fri": time.Friday,
		"saturday": time.Saturday, "sat": time.Saturday}
)

// parseClock: "8", "8pm", "8 pm", "20:00", "8:30 pm" -> hour, minute. A bare hour 1-11 is PM (tournaments are in the
// evening for most players; "8" means 8 PM), 12 is noon.
func parseClock(s string) (int, int, bool) {
	m := reClock.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return 0, 0, false
	}
	h, _ := strconv.Atoi(m[1])
	mi := 0
	if m[2] != "" {
		mi, _ = strconv.Atoi(m[2])
	}
	if mi > 59 || h > 23 {
		return 0, 0, false
	}
	switch strings.ReplaceAll(m[3], ".", "") {
	case "am":
		if h > 12 || h == 0 {
			return 0, 0, false
		}
		if h == 12 {
			h = 0
		}
	case "pm":
		if h > 12 || h == 0 {
			return 0, 0, false
		}
		if h != 12 {
			h += 12
		}
	default:
		if m[2] == "" && h >= 1 && h <= 11 {
			h += 12
		}
	}
	return h, mi, true
}

// ParseWhen reads a tournament time typed or picked by a mod, in loc (Eastern), relative to now. ok=false when it
// can't be read. The result may be in the past: the caller checks that.
func ParseWhen(raw string, now time.Time, loc *time.Location) (time.Time, bool) {
	s := strings.ToLower(strings.TrimSpace(raw))
	for _, suf := range []string{" eastern", " et", " est", " edt"} {
		s = strings.TrimSpace(strings.TrimSuffix(s, suf))
	}
	s = strings.Join(strings.Fields(s), " ")
	if s == "" {
		return time.Time{}, false
	}
	if t, err := time.ParseInLocation(whenLayout, s, loc); err == nil {
		return t, true
	}
	now = now.In(loc)
	if m := reIn.FindStringSubmatch(s); m != nil {
		n, _ := strconv.Atoi(m[1])
		unit := time.Minute
		switch m[2][0] {
		case 'h':
			unit = time.Hour
		case 'd':
			unit = 24 * time.Hour
		}
		return now.Add(time.Duration(n) * unit).Truncate(time.Minute), true
	}
	day := func(offset int, h, mi int) time.Time {
		return time.Date(now.Year(), now.Month(), now.Day()+offset, h, mi, 0, 0, loc)
	}
	first, rest, _ := strings.Cut(s, " ")
	clock := func(def int) (int, int, bool) {
		if rest == "" {
			return def, 0, true
		}
		return parseClock(strings.TrimPrefix(strings.TrimPrefix(rest, "at "), "@ "))
	}
	switch first {
	case "tonight":
		h, mi, ok := clock(20)
		if !ok || h < 12 {
			return time.Time{}, false
		}
		return day(0, h, mi), true
	case "today":
		if h, mi, ok := clock(20); ok {
			return day(0, h, mi), true
		}
		return time.Time{}, false
	case "tomorrow":
		if h, mi, ok := clock(20); ok {
			return day(1, h, mi), true
		}
		return time.Time{}, false
	case "next":
		first, rest, _ = strings.Cut(rest, " ")
	}
	if wd, ok := weekdayOf[first]; ok {
		h, mi, ok := clock(20)
		if !ok {
			return time.Time{}, false
		}
		off := (int(wd) - int(now.Weekday()) + 7) % 7
		t := day(off, h, mi)
		if !t.After(now) {
			t = day(off+7, h, mi)
		}
		return t, true
	}
	if h, mi, ok := parseClock(s); ok { // a time alone: today, or tomorrow when it has passed
		t := day(0, h, mi)
		if !t.After(now) {
			t = day(1, h, mi)
		}
		return t, true
	}
	return time.Time{}, false
}

// WhenPreset is one suggestion of the date pickers.
type WhenPreset struct {
	Label string
	At    time.Time
}

// WhenPresets: the suggestions at now (loc = Eastern): in 1 and 2 hours (rounded up to 5 minutes), tonight 8 PM
// (until 7:30 PM), tomorrow 8 PM, then the coming Friday 8 PM, Saturday 2 PM and 8 PM and Sunday 2 PM (each only
// once, and never the same time as an earlier preset).
func WhenPresets(now time.Time, loc *time.Location) []WhenPreset {
	now = now.In(loc)
	r := now.Truncate(5 * time.Minute)
	if r.Before(now) {
		r = r.Add(5 * time.Minute)
	}
	out := []WhenPreset{{"In 1 hour", r.Add(time.Hour)}, {"In 2 hours", r.Add(2 * time.Hour)}}
	day := func(offset, h int) time.Time {
		return time.Date(now.Year(), now.Month(), now.Day()+offset, h, 0, 0, 0, loc)
	}
	if t := day(0, 20); t.Sub(now) >= 30*time.Minute {
		out = append(out, WhenPreset{"Tonight 8 PM ET", t})
	}
	out = append(out, WhenPreset{"Tomorrow 8 PM ET", day(1, 20)})
	seen := map[int64]bool{}
	for _, p := range out {
		seen[p.At.Unix()] = true
	}
	for _, w := range []struct {
		wd   time.Weekday
		h    int
		name string
	}{{time.Friday, 20, "Friday 8 PM ET"}, {time.Saturday, 14, "Saturday 2 PM ET"}, {time.Saturday, 20, "Saturday 8 PM ET"}, {time.Sunday, 14, "Sunday 2 PM ET"}} {
		off := (int(w.wd) - int(now.Weekday()) + 7) % 7
		t := day(off, w.h)
		if !t.After(now.Add(30 * time.Minute)) {
			t = day(off+7, w.h)
		}
		if seen[t.Unix()] {
			continue
		}
		seen[t.Unix()] = true
		out = append(out, WhenPreset{w.name, t})
	}
	return out
}

// whenShort: "Sat Dec 12, 8:00 PM ET" (the zone is the bot's, always Eastern in practice).
func whenShort(t time.Time, loc *time.Location) string {
	return t.In(loc).Format("Mon Jan 2, 3:04 PM") + " ET"
}

// WhenChoices: the autocomplete suggestions for a typed date: what the typed text means (when it reads as a future
// time), then the presets that match it (all of them when none does). Values are canonical (whenLayout).
func WhenChoices(typed string, now time.Time, loc *time.Location) [][2]string {
	var out [][2]string
	typed = strings.TrimSpace(typed)
	if t, ok := ParseWhen(typed, now, loc); ok && t.After(now) {
		out = append(out, [2]string{truncRunes(fmt.Sprintf("%s → %s", typed, whenShort(t, loc)), 100), t.In(loc).Format(whenLayout)})
	}
	ps := WhenPresets(now, loc)
	low := strings.ToLower(typed)
	var match [][2]string
	for _, p := range ps {
		if low == "" || strings.Contains(strings.ToLower(p.Label), low) {
			match = append(match, [2]string{p.Label + " · " + whenShort(p.At, loc), p.At.Format(whenLayout)})
		}
	}
	if len(match) == 0 {
		for _, p := range ps {
			match = append(match, [2]string{p.Label + " · " + whenShort(p.At, loc), p.At.Format(whenLayout)})
		}
	}
	return append(out, match...)
}

// WhenConfirm: how a stored tournament time is shown back to the mod: "<t:..:F> (<t:..:R>)".
func WhenConfirm(t time.Time) string { return ts(t, "F") + " (" + ts(t, "R") + ")" }
