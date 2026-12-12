package main

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// Batch 17a config keys (player UX and onboarding; all optional):
//
//	"guilds": [{..., "linked_role": "Linked ✅"}]   per server: a role every linked member gets (created when
//	                                                missing, never mentionable; linkedrole.go)
type Batch17A struct{}

// GuildUX: per-server batch 17a keys, embedded in GuildConfig.
type GuildUX struct {
	LinkedRole string `json:"linked_role,omitempty"`
}

const maxLinkedRole = 100

func (c *Config) validateBatch17A() []error {
	var errs []error
	for k, g := range c.Guilds {
		if g.LinkedRole == "" {
			continue
		}
		if msg := roleNameProblem(g.LinkedRole, maxLinkedRole); msg != "" {
			errs = append(errs, fmt.Errorf("guilds[%d].linked_role: %s", k, msg))
		}
	}
	return errs
}

// roleNameProblem: why name can't be a role name ("" = fine): empty, too long, a line break, or something that
// looks like a mention (@everyone, <@...>).
func roleNameProblem(name string, max int) string {
	t := strings.TrimSpace(name)
	switch {
	case t == "":
		return "empty"
	case utf8.RuneCountInString(t) > max:
		return fmt.Sprintf("longer than %d characters", max)
	case strings.ContainsAny(t, "\n\r"):
		return "has a line break"
	case strings.Contains(t, "@") || strings.Contains(t, "<"):
		return "has @ or < (it could look like a mention)"
	}
	return ""
}
