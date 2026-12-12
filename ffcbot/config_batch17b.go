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
//	  "pings": {"<guild id>": true}   which servers ping that role; missing = on in the main server, off in offshoots
//	}
type Batch17b struct {
	LFB LFBConfig `json:"lfb"`
}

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
	return errs
}

// LFBPingRole: the ping role's name.
func (c *Config) LFBPingRole() string {
	if c.LFB.PingRole != "" {
		return c.LFB.PingRole
	}
	return DefaultLFBPingRole
}

// LFBPings: whether g pings the role when someone starts looking (lfb.pings; default on in the main server only).
func (c *Config) LFBPings(g *GuildConfig) bool {
	if g == nil {
		return false
	}
	if v, ok := c.LFB.Pings[g.GuildID]; ok {
		return v
	}
	return g.Main
}
