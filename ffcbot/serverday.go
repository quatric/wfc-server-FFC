package main

import (
	"fmt"
	"sync/atomic"
	"time"
	_ "time/tzdata" // zone data inside the binary: the systemd sandbox may not expose /usr/share/zoneinfo
)

// Server day (owner decision 2026-12-07): the rating caps (PairDailyRated, PlayerDailyRated) count per SERVER day,
// which starts at ResetHour:00 local time in Zone (default 06:00 America/New_York: 11:00 UTC in winter, 10:00 UTC in
// summer, following daylight saving). A session belongs to the server day in which it STARTED.
//
// The rating caps use it here. The playtime-XP cap (XPPerDayCap) follows the game server's ffc_playtime_daily rows,
// which use the same server day (config.xml <discordBot><dayResetZone>/<dayResetHour>; rows from before that change
// are UTC days). The weekly post has its own zone setting (weekly_post.zone, default America/New_York). Times shown in
// posts are Discord timestamps, which every viewer sees in their own time zone.

const (
	DefaultDayZone      = "America/New_York"
	DefaultDayResetHour = 6
)

// DayFunc maps a session start to its server-day key ("2006-01-02" of the day it belongs to).
type DayFunc func(time.Time) string

// ServerDay returns the DayFunc for a reset at resetHour:00 in zone.
func ServerDay(zone string, resetHour int) (DayFunc, error) {
	if resetHour < 0 || resetHour > 23 {
		return nil, fmt.Errorf("reset hour %d must be 0..23", resetHour)
	}
	loc, err := time.LoadLocation(zone)
	if err != nil {
		return nil, fmt.Errorf("time zone %q: %w", zone, err)
	}
	return func(t time.Time) string {
		l := t.In(loc)
		day := time.Date(l.Year(), l.Month(), l.Day(), 0, 0, 0, 0, loc)
		if l.Hour() < resetHour {
			day = day.AddDate(0, 0, -1) // before today's reset: still yesterday's server day
		}
		return day.Format("2006-01-02")
	}, nil
}

// NextReset: the first ResetHour:00 in zone after now (batch 52, bot audit R9); zero when zone can't be loaded.
func NextReset(now time.Time, zone string, resetHour int) time.Time {
	loc, err := time.LoadLocation(zone)
	if err != nil {
		return time.Time{}
	}
	l := now.In(loc)
	r := time.Date(l.Year(), l.Month(), l.Day(), resetHour, 0, 0, 0, loc)
	if !r.After(l) {
		r = time.Date(l.Year(), l.Month(), l.Day()+1, resetHour, 0, 0, 0, loc)
	}
	return r
}

// NextDayReset: the next server-day reset of the configured rating_day after now (batch 52, bot audit R9).
func (c *Config) NextDayReset(now time.Time) time.Time {
	zone, hour := c.RatingDay.Zone, DefaultDayResetHour
	if zone == "" {
		zone = DefaultDayZone
	}
	if c.RatingDay.ResetHour != nil {
		hour = *c.RatingDay.ResetHour
	}
	return NextReset(now, zone, hour)
}

// defaultServerDay: 06:00 America/New_York (the embedded zone data makes this infallible).
var defaultServerDay = func() DayFunc {
	f, err := ServerDay(DefaultDayZone, DefaultDayResetHour)
	if err != nil {
		panic(err)
	}
	return f
}()

// helpDayCfg: the config whose rating_day the help text names (batch 55, U22); set where the bot stores its config.
var helpDayCfg atomic.Pointer[Config]

// DailyResetText: "new day at <t:…:t>" (the configured server-day reset as a Discord time, so each player reads it
// in their own time zone; batch 55, U22: was "resets 6 AM Eastern").
func DailyResetText(now time.Time) string {
	r := NextReset(now, DefaultDayZone, DefaultDayResetHour)
	if c := helpDayCfg.Load(); c != nil {
		r = c.NextDayReset(now)
	}
	if r.IsZero() {
		return "new day every day"
	}
	return "new day at " + ts(r, "t")
}
