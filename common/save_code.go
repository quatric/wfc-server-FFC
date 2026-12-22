package common

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
)

// LogSaveCode is a save code (gsbrcd) as the server log shows it: the game code and a short keyed fingerprint. The console's
// user id and the whole save code together are what a login is made of, so the log never holds both (batch 116). The same
// save always gets the same fingerprint while the server keeps its apiSecret.
func LogSaveCode(gsbrcd string) string { return logSaveCode(gsbrcd, loadedAPISecret()) }

// loadedAPISecret is the apiSecret once config.xml has been read (always, in the running server); it never reads it itself.
func loadedAPISecret() string {
	cmutex.Lock()
	defer cmutex.Unlock()
	if !configLoaded {
		return ""
	}
	return config.APISecret
}

func logSaveCode(gsbrcd, key string) string {
	if len(gsbrcd) < 4 {
		return "?"
	}
	game := []byte(gsbrcd[:4])
	for i, c := range game {
		if (c < 'A' || c > 'Z') && (c < '0' || c > '9') {
			game[i] = '?'
		}
	}
	if key == "" {
		return string(game) + "-?"
	}
	h := hmac.New(sha256.New, []byte("log save code:"+key))
	h.Write([]byte(gsbrcd))
	return string(game) + "-" + hex.EncodeToString(h.Sum(nil))[:6]
}
