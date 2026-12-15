package api

import (
	"net/http/httptest"
	"testing"
)

// Red team 2026-12-14, batch 37: /api/baninfo?q=NG<device id> (alt-account linkage, an expensive recursive query) is
// refused from a public address before any database work; loopback may still ask.
func TestBanInfoDeviceIDLookupNotPublic(t *testing.T) {
	req := httptest.NewRequest("GET", "/api/baninfo?q=NG0123abcd", nil)
	req.RemoteAddr = "203.0.113.5:4000"
	rec := httptest.NewRecorder()
	HandleBanInfo(rec, req)
	if rec.Code != 403 {
		t.Fatalf("public device-id lookup answered %d %s", rec.Code, rec.Body.String())
	}
	// A malformed NG query from loopback still reaches the parser (400, no database needed).
	req = httptest.NewRequest("GET", "/api/baninfo?q=NGzz", nil)
	req.RemoteAddr = "127.0.0.1:4000"
	rec = httptest.NewRecorder()
	HandleBanInfo(rec, req)
	if rec.Code != 400 {
		t.Fatalf("loopback NG parse: %d", rec.Code)
	}
}
