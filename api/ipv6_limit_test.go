package api

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
)

// Red team 2026-12-14 S5, batch 37: the public /api/ffc/* limit and the admin failed-auth limit count an IPv6 client
// by its /64, so rotating the host part of the address doesn't get fresh tokens. IPv4 stays per address.
func TestIPv6LimitsPer64(t *testing.T) {
	ffcBucketsMu.Lock()
	ffcBuckets = map[string]*ffcBucket{}
	ffcBucketsMu.Unlock()
	h := ffcLimited(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) })
	limited := false
	for i := 0; i < ffcRateBurst+5; i++ {
		req := httptest.NewRequest("GET", "/api/ffc/online", nil)
		req.RemoteAddr = "[2001:db8:1:2::" + strconv.FormatInt(int64(i+1), 16) + "]:4000" // a new host part each time
		rec := httptest.NewRecorder()
		h(rec, req)
		limited = limited || rec.Code == http.StatusTooManyRequests
	}
	if !limited {
		t.Fatal("rotating the IPv6 host part bypassed the public limit")
	}

	authFailMu.Lock()
	authFails = map[string]*authFailEntry{}
	authFailMu.Unlock()
	oldMax, oldSecret := authFailMax, apiSecret
	authFailMax, apiSecret = 10, "s3cret"
	defer func() { authFailMax, apiSecret = oldMax, oldSecret }()
	for i := 0; i < authFailMax; i++ {
		req := httptest.NewRequest("GET", "/api/ffc/admin/flagged", nil)
		req.RemoteAddr = "[2001:db8:9:9::" + strconv.Itoa(i+1) + "]:4000"
		req.Header.Set(SecretHeader, "wrong")
		parseGet(req, httptest.NewRecorder(), RoleAdmin) //nolint:errcheck
	}
	req := httptest.NewRequest("GET", "/api/ffc/admin/flagged", nil)
	req.RemoteAddr = "[2001:db8:9:9::ff]:4000"
	req.Header.Set(SecretHeader, "wrong")
	rec := httptest.NewRecorder()
	parseGet(req, rec, RoleAdmin) //nolint:errcheck
	if rec.Code != http.StatusTooManyRequests {
		t.Fatal("rotating the IPv6 host part bypassed the admin failure limit:", rec.Code)
	}
}
