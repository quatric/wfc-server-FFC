package main

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Batch 17a config keys (player UX and onboarding; all optional):
//
//	"level_names": ["Fossil Digger", ...]          top level: the names of Level 1..10 (exactly 10, each up to 32
//	                                                characters; missing = DefaultLevelNames). Level roles are called
//	                                                "Lv 3 · Bone Cleaner" and renamed in place by their stored id
//	                                                (members keep them); SIGHUP reloads the names, the next level
//	                                                sync renames the roles.
//	"guilds": [{..., "linked_role": "Linked ✅"}]   per server: a role every linked member gets (created when
//	                                                missing, never mentionable; linkedrole.go)
type Batch17A struct {
	LevelNames []string `json:"level_names,omitempty"`
}

// DefaultLevelNames: kid-friendly Fossil Fighters names for Level 1..10 (owner 2026-12-12: digging, cleaning,
// vivosaurs, fighters, Caliosteo), from the first dig to champion.
var DefaultLevelNames = [MaxRank]string{
	"Fossil Digger",    // 1: every linked player
	"Rock Breaker",     // 2: breaking the rock off a fossil
	"Bone Cleaner",     // 3: cleaning fossils
	"Vivosaur Reviver", // 4: reviving them
	"Vivosaur Trainer", // 5
	"Fossil Battler",   // 6
	"Ace Fighter",      // 7
	"Master Digger",    // 8
	"Caliosteo Hero",   // 9: the islands of Champions
	"Fossil Champion",  // 10
}

const (
	maxLevelName     = 32 // one name in "level_names"
	maxLevelRoleName = 40 // a longer "Lv N · name" drops the number
)

// LevelName: the name of level rank (1..MaxRank): level_names, else the default.
func (c *Config) LevelName(rank int) string {
	if rank < 1 || rank > MaxRank {
		return ""
	}
	if len(c.LevelNames) == MaxRank {
		return strings.TrimSpace(c.LevelNames[rank-1])
	}
	return DefaultLevelNames[rank-1]
}

// LevelRoleName: the level role's name, "Lv 3 · Bone Cleaner".
func (c *Config) LevelRoleName(rank int) string { return LevelRoleNameOf(rank, c.LevelName(rank)) }

// LevelRoleNameOf: "Lv <rank> · <name>", or the name alone when that would be longer than maxLevelRoleName.
func LevelRoleNameOf(rank int, name string) string {
	full := "Lv " + strconv.Itoa(rank) + " · " + name
	if utf8.RuneCountInString(full) > maxLevelRoleName {
		return name
	}
	return full
}

// LevelLabel: "Level 3 · Bone Cleaner", for texts.
func (c *Config) LevelLabel(rank int) string {
	return "Level " + strconv.Itoa(rank) + " · " + c.LevelName(rank)
}

// GuildUX: per-server batch 17a keys, embedded in GuildConfig.
type GuildUX struct {
	LinkedRole string `json:"linked_role,omitempty"`
}

const maxLinkedRole = 100

func (c *Config) validateBatch17A() []error {
	var errs []error
	if n := len(c.LevelNames); n != 0 && n != MaxRank {
		errs = append(errs, fmt.Errorf("level_names needs %d names (Level 1..%d), got %d", MaxRank, MaxRank, n))
	}
	seen := map[string]bool{}
	for k, n := range c.LevelNames {
		if msg := roleNameProblem(n, maxLevelName); msg != "" {
			errs = append(errs, fmt.Errorf("level_names[%d]: %s", k, msg))
		}
		key := strings.ToLower(strings.TrimSpace(n))
		if seen[key] {
			errs = append(errs, fmt.Errorf("level_names[%d]: %q twice", k, n))
		}
		seen[key] = true
	}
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
