package main

import (
	"errors"
	"strings"
	"unicode/utf8"
)

// Batch 27 config keys (optional, embedded in Config, so they sit at the top level of ffcbot.json):
//
//	"owner_contact_name": "@totomam"   who the player texts tell to message about friend-code restores, error 60000,
//	                                   lost or new profiles and other 23xxx errors (/dns, /error, /help, the panel, the
//	                                   rules post). Plain text, never a <@id> mention (owner: "My username is @totomam
//	                                   not @toto": a mention would show the server nickname); every reply still has
//	                                   empty allowed_mentions. The bot never DMs. Default: DefaultOwnerContactName.
type Batch27 struct {
	OwnerContactName string `json:"owner_contact_name,omitempty"`
}

// DefaultOwnerContactName: the owner's Discord username (owner, batch 27).
const DefaultOwnerContactName = "@totomam"

// ownerContactToken: where the owner's name goes in a stored text (the /error table: mods may keep it).
const ownerContactToken = "{owner_contact}"

func (c *Config) validateBatch27() []error {
	n := c.OwnerContactName
	if n != "" && (utf8.RuneCountInString(n) > 40 || strings.ContainsAny(n, "<>`*_~|\n") || plainText(n, "", 40) != n) {
		return []error{errors.New("owner_contact_name must be plain text of at most 40 characters (no <, >, backticks or markdown)")}
	}
	return nil
}

// OwnerContact: the owner's name as the player texts show it ("@totomam").
func (c *Config) OwnerContact() string {
	if c.OwnerContactName != "" {
		return c.OwnerContactName
	}
	return DefaultOwnerContactName
}
