package api

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// Red team 2026-12-14, batch 37: "Access-Control-Allow-Origin: *" only on the public routes; never on admin,
// loopback-only (/api/groups) or bot API answers, including their OPTIONS preflights.
func TestCORSOnlyOnPublicRoutes(t *testing.T) {
	withBot(t)
	oldSecret := apiSecret
	apiSecret = "s3cret"
	defer func() { apiSecret = oldSecret }()
	mux := http.NewServeMux()
	RegisterHandlers(mux)
	do := func(method, path string, hdr map[string]string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "http://localhost"+path, nil)
		req.RemoteAddr = "127.0.0.1:5000"
		for k, v := range hdr {
			req.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}
	if rec := do("GET", "/api/ffc/online", nil); rec.Header().Get("Access-Control-Allow-Origin") != "*" {
		t.Fatal("public route lost its CORS header", rec.Code)
	}
	for _, c := range []struct {
		method, path string
		hdr          map[string]string
	}{
		{"GET", "/api/groups", nil},
		{"OPTIONS", "/api/groups", nil},
		{"OPTIONS", "/api/ffc/admin/dashboard", nil},
		{"GET", "/api/ffc/admin/dashboard", map[string]string{SecretHeader: "wrong"}},
		{"OPTIONS", "/api/ban", nil},
		{"GET", "/api/ffc/bot/profiles?all=1", map[string]string{BotKeyHeader: testBotKey}},
	} {
		rec := do(c.method, c.path, c.hdr)
		if v := rec.Header().Get("Access-Control-Allow-Origin"); v != "" {
			t.Errorf("%s %s (%d): Access-Control-Allow-Origin %q", c.method, c.path, rec.Code, v)
		}
	}
}
