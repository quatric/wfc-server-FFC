package ffccollect

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/binary"
	"time"

	"wwfc/logging"

	"github.com/logrusorgru/aurora/v3"
)

// Batch 118: how steady a console's login form is (database/ffc_console_checks.go). The form comes in at NAS and the login
// is only complete at GPCM, so the check value waits here in between, under the one-time challenge of that NAS answer.

const (
	formWait = 2 * time.Minute
	maxForms = 2000
)

type formNote struct {
	userID uint64
	check  []byte
	kind   string
	at     time.Time
}

// consoleStore is the optional part of Store for this (database.Connection has it).
type consoleStore interface {
	NoteConsoleLogin(userID uint64, check []byte, kind string, at time.Time) (same bool, err error)
}

// NoteForm keeps the check value of a login form until its login completes. key is the server's own secret; without one
// nothing is kept. Neither the field nor its length is stored or logged.
func NoteForm(challenge string, userID uint64, field []byte, devname, key string) {
	c.noteForm(challenge, userID, field, devname, key)
}

func (cl *collector) noteForm(challenge string, userID uint64, field []byte, devname, key string) {
	if challenge == "" || len(field) == 0 || key == "" {
		return
	}
	h := hmac.New(sha256.New, []byte("console check:"+key))
	_ = binary.Write(h, binary.LittleEndian, userID) // the same field of two consoles gives two values
	h.Write(field)
	kind := "other"
	switch devname {
	case "melonDS", "Delta":
		kind = devname
	}
	cl.mu.Lock()
	defer cl.mu.Unlock()
	if !cl.enabled {
		return
	}
	now := cl.now()
	if len(cl.forms) >= maxForms {
		for k, f := range cl.forms {
			if now.Sub(f.at) > formWait {
				delete(cl.forms, k)
			}
		}
		if len(cl.forms) >= maxForms {
			return
		}
	}
	cl.forms[challenge] = formNote{userID: userID, check: h.Sum(nil)[:16], kind: kind, at: now}
}

// LoginDone: the login with this challenge is complete as profile pid of console userID.
func LoginDone(challenge string, userID uint64, pid uint32) { c.loginDone(challenge, userID, pid) }

func (cl *collector) loginDone(challenge string, userID uint64, pid uint32) {
	cl.mu.Lock()
	defer cl.mu.Unlock()
	f, ok := cl.forms[challenge]
	delete(cl.forms, challenge)
	if !cl.enabled || !ok || f.userID != userID || cl.now().Sub(f.at) > formWait {
		return
	}
	at := cl.now()
	cl.enqueue(func(st Store) {
		cs, ok := st.(consoleStore)
		if !ok {
			return
		}
		same, err := cs.NoteConsoleLogin(f.userID, f.check, f.kind, at)
		switch {
		case err != nil:
			logging.Error("FFCSTATS", "Console check write failed:", err)
		case !same:
			logging.Info("FFCSTATS", "Console check: another value for profile", aurora.Cyan(pid))
		}
	})
}
