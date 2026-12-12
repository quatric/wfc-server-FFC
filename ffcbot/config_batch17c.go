package main

import (
	"errors"
	"strings"
)

// Batch 17c config keys (all optional; embedded in Config, so they sit at the top level of ffcbot.json):
//
//	"tournament_role": "In tournament"   the temporary role tournament players hold until they are out or the
//	                                     event ends (not mentionable); "off" = no role (default "In tournament")
//	"tournament_threads": true           each tournament set gets a private thread with its two players (default
//	                                     true; false = pairing posts in the tournament channel as before)
//	"tournament_events": true            each tournament gets a Discord scheduled event (default true)
type Batch17C struct {
	TournamentRole    string `json:"tournament_role,omitempty"`
	TournamentThreads *bool  `json:"tournament_threads,omitempty"`
	TournamentEvents  *bool  `json:"tournament_events,omitempty"`
}

// DefaultTournamentRole: the name of the temporary tournament role.
const DefaultTournamentRole = "In tournament"

func (c *Config) validateBatch17C() []error {
	var errs []error
	if r := strings.TrimSpace(c.TournamentRole); len([]rune(r)) > 100 || strings.EqualFold(r, "@everyone") || strings.HasPrefix(r, "FFC Level ") ||
		strings.EqualFold(r, ChampionRoleName) {
		errs = append(errs, errors.New("tournament_role must be a role name of at most 100 characters, not @everyone, a level role or the champion role"))
	}
	return errs
}

// TournamentRoleName: the temporary role's name ("" = off).
func (c *Config) TournamentRoleName() string {
	switch r := strings.TrimSpace(c.TournamentRole); {
	case r == "":
		return DefaultTournamentRole
	case strings.EqualFold(r, "off"):
		return ""
	default:
		return r
	}
}

// ThreadsOn: tournament sets get threads.
func (c *Config) ThreadsOn() bool { return c.TournamentThreads == nil || *c.TournamentThreads }

// EventsOn: tournaments get a Discord scheduled event.
func (c *Config) EventsOn() bool { return c.TournamentEvents == nil || *c.TournamentEvents }
