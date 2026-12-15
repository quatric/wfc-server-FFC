package api

// Red team 2026-12-14 tests (batch 37: copied in as regression tests; the limiter finding is fixed).

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

var rtBotRoutes = []string{"/api/ffc/bot/link/start", "/api/ffc/bot/link/status?id=1", "/api/ffc/bot/unlink", "/api/ffc/bot/profiles?all=1",
	"/api/ffc/bot/battles", "/api/ffc/bot/playtime?discord_id=1", "/api/ffc/bot/banned", "/api/ffc/bot/transfer", "/api/ffc/bot/results",
	"/api/ffc/bot/restore_reviews", "/api/ffc/bot/restore_review", "/api/ffc/bot/restore_review/undo", "/api/ffc/bot/status",
	"/api/ffc/bot/owner_check/start", "/api/ffc/bot/owner_check/status?id=1", "/api/ffc/bot/owner_checks", "/api/groups"}

// HOLDS: from a public address nothing under /api/ffc/bot/ (or /api/groups) answers, whatever headers claim, even
// with the right key, and path spellings don't route around the guard.
func TestRedteamBotAPINotReachableFromInternet(t *testing.T) {
	withBot(t)
	mux := http.NewServeMux()
	RegisterHandlers(mux)
	for _, route := range rtBotRoutes {
		for _, path := range []string{route, strings.Replace(route, "/bot/", "/bot//", 1), strings.Replace(route, "/bot/", "/bot/./", 1),
			strings.Replace(route, "/api/", "//api/", 1), strings.Replace(route, "/ffc/", "/x/../ffc/", 1)} {
			for _, method := range []string{"GET", "POST"} {
				req := httptest.NewRequest(method, "http://localhost"+path, strings.NewReader(`{"discord_id":"1","from":"1","to":"2"}`))
				req.RemoteAddr = "203.0.113.9:4444"
				req.Host = "127.0.0.1"
				req.Header.Set(BotKeyHeader, testBotKey)
				req.Header.Set("X-Forwarded-For", "127.0.0.1")
				req.Header.Set("X-Real-IP", "127.0.0.1")
				req.Header.Set("Forwarded", "for=127.0.0.1")
				rec := httptest.NewRecorder()
				mux.ServeHTTP(rec, req)
				if rec.Code/100 == 2 {
					t.Errorf("%s %s answered %d from a public address: %s", method, path, rec.Code, rec.Body.String())
				}
				// A redirect (path cleaning) must point back into the guard, never answer.
				if rec.Code/100 == 3 && !strings.Contains(rec.Header().Get("Location"), "/api/") {
					t.Errorf("%s %s odd redirect %s", method, path, rec.Header().Get("Location"))
				}
			}
		}
	}
}

// FINDING (low): the failed-key limit is keyed by IP only, so ANY local process (any user on the host, or anything
// that can make the server itself fetch a loopback URL) locks the bot out of its own API with 10 bad keys a minute.
func TestRedteamBotKeyLimiterSharedOnLoopback(t *testing.T) {
	withBot(t)
	oldMax := authFailMax
	authFailMax = 10
	defer func() { authFailMax = oldMax }()
	for i := 0; i < authFailMax; i++ {
		botReq(t, "GET", "/api/ffc/bot/status", "", "nope", "127.0.0.1:40000")
	}
	if rec := botReq(t, "GET", "/api/ffc/bot/battles", "", testBotKey, "127.0.0.1:41000"); rec.Code == http.StatusTooManyRequests {
		t.Errorf("FINDING: the real bot (right key, another local port) is locked out: %d", rec.Code)
	}
}
