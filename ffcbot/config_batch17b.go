package main

import (
	"errors"
	"fmt"
	"strings"
)

// Batch 17b config keys (social features; all optional, embedded in Config, so they sit at the top level of
// ffcbot.json). They are read at start: a change needs a restart (SIGHUP reloads only the keys reloadConfig names).
//
//	"lfb": {                          the "Looking for battle" board (lfb.go)
//	  "ping_role": "Battle pings",    the opt-in role the board pings (created if missing; never mentionable)
//	  "pings": {"<guild id>": true}   which servers ping that role; missing = on (batch 21: every server)
//	}
//	"rating_tiers": {                 optional tier roles by rating (tiers.go); off in every server by default
//	  "guilds": {"<guild id>": true}, the servers that give them
//	  "tiers": [{"name": "FFC Bronze", "min": 0}, ...]   role names and the lowest rating of each, ascending
//	}                                                    (missing = DefaultTiers)
type Batch17b struct {
	LFB         LFBConfig   `json:"lfb"`
	RatingTiers TiersConfig `json:"rating_tiers"`
}

// TiersConfig: the optional rating-tier roles.
type TiersConfig struct {
	Guilds map[string]bool `json:"guilds,omitempty"`
	Tiers  []Tier          `json:"tiers,omitempty"`
}

// Tier is one rating band: players rated Min or more (and below the next tier's Min) get the role Name.
type Tier struct {
	Name string `json:"name"`
	Min  int    `json:"min"`
}

// DefaultTiers: the bands when rating_tiers.tiers is empty (everyone starts at 1000).
var DefaultTiers = []Tier{{"FFC Bronze", 0}, {"FFC Silver", 1000}, {"FFC Gold", 1100}, {"FFC Platinum", 1200}}

// TierList: the configured bands, else DefaultTiers.
func (c *Config) TierList() []Tier {
	if len(c.RatingTiers.Tiers) > 0 {
		return c.RatingTiers.Tiers
	}
	return DefaultTiers
}

// TiersIn: whether guild gives tier roles (off unless rating_tiers.guilds says so).
func (c *Config) TiersIn(guildID string) bool { return c.RatingTiers.Guilds[guildID] }

// LFBConfig: the looking-for-battle board's settings.
type LFBConfig struct {
	PingRole string          `json:"ping_role,omitempty"`
	Pings    map[string]bool `json:"pings,omitempty"`
}

// DefaultLFBPingRole: the opt-in ping role's name when lfb.ping_role is empty.
const DefaultLFBPingRole = "Battle pings"

func (c *Config) validateBatch17b() []error {
	var errs []error
	if n := c.LFB.PingRole; n != "" && (len([]rune(n)) > 100 || strings.TrimSpace(n) != n || strings.ContainsAny(n, "@#:`")) {
		errs = append(errs, errors.New("lfb.ping_role must be a plain role name of at most 100 characters"))
	}
	for id := range c.LFB.Pings {
		if c.Guild(id) == nil {
			errs = append(errs, fmt.Errorf("lfb.pings: %s is not in guilds", id))
		}
	}
	for id := range c.RatingTiers.Guilds {
		if c.Guild(id) == nil {
			errs = append(errs, fmt.Errorf("rating_tiers.guilds: %s is not in guilds", id))
		}
	}
	if len(c.RatingTiers.Tiers) > 10 {
		errs = append(errs, errors.New("rating_tiers.tiers: at most 10 tiers"))
	}
	seen := map[string]bool{}
	for k, t := range c.RatingTiers.Tiers {
		if t.Name == "" || len([]rune(t.Name)) > 100 || strings.TrimSpace(t.Name) != t.Name || strings.ContainsAny(t.Name, "@#:`") || seen[t.Name] {
			errs = append(errs, fmt.Errorf("rating_tiers.tiers[%d]: name must be a unique plain role name of at most 100 characters", k))
		}
		seen[t.Name] = true
		if k > 0 && t.Min <= c.RatingTiers.Tiers[k-1].Min {
			errs = append(errs, fmt.Errorf("rating_tiers.tiers[%d]: min must be higher than the tier before", k))
		}
	}
	return errs
}

// LFBPingRole: the ping role's name.
func (c *Config) LFBPingRole() string {
	if c.LFB.PingRole != "" {
		return c.LFB.PingRole
	}
	return DefaultLFBPingRole
}

// LFBPings: whether g pings the role when someone starts looking (lfb.pings; batch 21: default on in every server,
// was the main server only). Members still opt in to the role.
func (c *Config) LFBPings(g *GuildConfig) bool {
	if g == nil {
		return false
	}
	if v, ok := c.LFB.Pings[g.GuildID]; ok {
		return v
	}
	return true
}
