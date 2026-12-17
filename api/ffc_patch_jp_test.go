package api

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The US slot (/ffc/patch) and the JP slot (/ffc/patch/jp) follow the same rules, each from its own folder.
var ffcPatchSlotsUnderTest = []struct {
	name string
	slot *ffcPatchSlot
}{{"us", ffcPatchUS}, {"jp", ffcPatchJP}}

func slotPage(s *ffcPatchSlot, method, path string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, nil)
	req.RemoteAddr = "10.1.0.1:1234"
	rec := httptest.NewRecorder()
	s.handlePage(rec, req)
	return rec
}

func slotFile(s *ffcPatchSlot, method, name string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, s.route+"/"+name, nil)
	req.RemoteAddr = "10.1.0.1:1234"
	rec := httptest.NewRecorder()
	s.handleFile(rec, req)
	return rec
}

func TestFFCPatchSlotsBadFolder404(t *testing.T) {
	for _, tc := range ffcPatchSlotsUnderTest {
		t.Run(tc.name, func(t *testing.T) {
			s := tc.slot
			dir := ffcPatchSlotTestDir(t, s)
			if rec := slotPage(s, "GET", s.route); rec.Code != 404 {
				t.Fatal("empty dir", rec.Code)
			}
			// Two patch files: ambiguous.
			os.WriteFile(filepath.Join(dir, "a.xdelta"), []byte("a"), 0o644)
			os.WriteFile(filepath.Join(dir, "b.bps"), []byte("b"), 0o644)
			if rec := slotPage(s, "GET", s.route); rec.Code != 404 {
				t.Fatal("two files page", rec.Code)
			}
			if rec := slotFile(s, "GET", "a.xdelta"); rec.Code != 404 {
				t.Fatal("two files download", rec.Code)
			}
			os.Remove(filepath.Join(dir, "a.xdelta"))
			os.Remove(filepath.Join(dir, "b.bps"))
			// Oversized.
			f, _ := os.Create(filepath.Join(dir, "big.xdelta"))
			f.Truncate(ffcPatchMaxBytes + 1)
			f.Close()
			if rec := slotPage(s, "GET", s.route); rec.Code != 404 {
				t.Fatal("oversize", rec.Code)
			}
			if rec := slotFile(s, "GET", "big.xdelta"); rec.Code != 404 {
				t.Fatal("oversize download", rec.Code)
			}
			os.Remove(filepath.Join(dir, "big.xdelta"))
			// Symlink.
			target := filepath.Join(t.TempDir(), "secret")
			os.WriteFile(target, []byte("secret"), 0o644)
			if err := os.Symlink(target, filepath.Join(dir, "link.xdelta")); err == nil {
				if rec := slotPage(s, "GET", s.route); rec.Code != 404 {
					t.Fatal("symlink page", rec.Code)
				}
				if rec := slotFile(s, "GET", "link.xdelta"); rec.Code != 404 {
					t.Fatal("symlink served", rec.Code)
				}
			}
			// Missing folder.
			s.dir = filepath.Join(dir, "missing")
			if rec := slotPage(s, "GET", s.route); rec.Code != 404 {
				t.Fatal("missing dir", rec.Code)
			}
		})
	}
}

func TestFFCPatchSlotsServe(t *testing.T) {
	for _, tc := range ffcPatchSlotsUnderTest {
		t.Run(tc.name, func(t *testing.T) {
			s := tc.slot
			dir := ffcPatchSlotTestDir(t, s)
			data := []byte("VCD\xd6 " + tc.name + " body")
			os.WriteFile(filepath.Join(dir, "xp_"+tc.name+".xdelta"), data, 0o644)
			os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("Base SHA-1: 1234 <script>alert(1)</script> & \"q\""), 0o644)
			sum := sha256.Sum256(data)
			hexsum := hex.EncodeToString(sum[:])
			name := "xp_" + tc.name + ".xdelta"

			rec := slotPage(s, "GET", s.route)
			body := rec.Body.String()
			if rec.Code != 200 || rec.Header().Get("Content-Type") != "text/html; charset=utf-8" {
				t.Fatal(rec.Code, rec.Header())
			}
			h := rec.Header()
			for k, v := range map[string]string{"Content-Security-Policy": ffcPatchCSP, "X-Frame-Options": "DENY",
				"X-Content-Type-Options": "nosniff", "X-Robots-Tag": "noindex, nofollow", "Referrer-Policy": "no-referrer",
				"Cache-Control": "no-cache"} {
				if h.Get(k) != v {
					t.Fatalf("%s = %q", k, h.Get(k))
				}
			}
			for _, want := range []string{hexsum, name, `href="` + s.route + "/" + name + `" download`,
				"Base SHA-1: 1234 &lt;script&gt;alert(1)&lt;/script&gt; &amp; &#34;q&#34;", "noindex"} {
				if !strings.Contains(body, want) {
					t.Fatal("missing", want)
				}
			}
			noFooter := strings.Replace(body, sourceFooterHTML(), "", 1)
			for _, bad := range []string{"<script", "http://", "https://", "<img", "<link", "<iframe"} {
				if strings.Contains(noFooter, bad) {
					t.Fatal("has", bad)
				}
			}
			if rec := slotPage(s, "HEAD", s.route); rec.Code != 200 || rec.Body.Len() != 0 {
				t.Fatal("head", rec.Code)
			}
			if rec := slotPage(s, "POST", s.route); rec.Code != 405 || rec.Header().Get("Allow") != "GET, HEAD" {
				t.Fatal("post", rec.Code)
			}
			if rec := slotPage(s, "GET", s.route+"/"); rec.Code != 404 {
				t.Fatal("trailing slash page", rec.Code)
			}

			rec = slotFile(s, "GET", name)
			fh := rec.Header()
			if rec.Code != 200 || rec.Body.String() != string(data) || fh.Get("Content-Type") != "application/octet-stream" ||
				fh.Get("Content-Disposition") != `attachment; filename="`+name+`"` || fh.Get("ETag") != `"`+hexsum+`"` ||
				fh.Get("X-Content-Type-Options") != "nosniff" || fh.Get("X-Robots-Tag") != "noindex, nofollow" {
				t.Fatal(rec.Code, fh)
			}
			for _, bad := range []string{"other.xdelta", "../" + name, "notes.txt", "jp", "jp/" + name, ""} {
				if rec := slotFile(s, "GET", bad); rec.Code != 404 {
					t.Fatal(bad, rec.Code)
				}
			}
		})
	}
}

// The slots never see each other's file, and the mux sends /ffc/patch/jp[/...] to the JP slot only.
func TestFFCPatchSlotsRouting(t *testing.T) {
	usDir := ffcPatchSlotTestDir(t, ffcPatchUS)
	jpDir := ffcPatchSlotTestDir(t, ffcPatchJP)
	os.WriteFile(filepath.Join(usDir, "us.xdelta"), []byte("US"), 0o644)
	os.WriteFile(filepath.Join(jpDir, "jp.xdelta"), []byte("JP"), 0o644)
	mux := http.NewServeMux()
	mux.HandleFunc("/ffc/patch", HandleFFCPatchPage)
	mux.HandleFunc("/ffc/patch/", HandleFFCPatchFile)
	mux.HandleFunc("/ffc/patch/jp", HandleFFCPatchJPPage)
	mux.HandleFunc("/ffc/patch/jp/", HandleFFCPatchJPFile)
	get := func(path string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", path, nil)
		req.RemoteAddr = "10.1.0.2:1"
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}
	if rec := get("/ffc/patch"); rec.Code != 200 || !strings.Contains(rec.Body.String(), `href="/ffc/patch/us.xdelta"`) ||
		!strings.Contains(rec.Body.String(), `<a href="/ffc/patch/jp" lang="ja">日本語版</a> / Japanese version`) {
		t.Fatal("us page", rec.Code)
	}
	if rec := get("/ffc/patch/jp"); rec.Code != 200 || !strings.Contains(rec.Body.String(), `href="/ffc/patch/jp/jp.xdelta"`) ||
		!strings.Contains(rec.Body.String(), `<html lang="ja">`) {
		t.Fatal("jp page", rec.Code)
	}
	for path, want := range map[string]string{"/ffc/patch/us.xdelta": "US", "/ffc/patch/jp/jp.xdelta": "JP"} {
		if rec := get(path); rec.Code != 200 || rec.Body.String() != want {
			t.Fatal(path, rec.Code, rec.Body.String())
		}
	}
	for _, path := range []string{"/ffc/patch/jp.xdelta", "/ffc/patch/jp/us.xdelta", "/ffc/patch/jp/", "/ffc/patch/jp/jp/jp.xdelta"} {
		if rec := get(path); rec.Code != 404 {
			t.Fatal(path, rec.Code)
		}
	}
	// No JP file: the JP page is gone, the US page is not.
	os.Remove(filepath.Join(jpDir, "jp.xdelta"))
	if rec := get("/ffc/patch/jp"); rec.Code != 404 {
		t.Fatal("jp page without file", rec.Code)
	}
	if rec := get("/ffc/patch"); rec.Code != 200 {
		t.Fatal("us page", rec.Code)
	}
}

func TestFFCPatchJPPageContent(t *testing.T) {
	dir := ffcPatchSlotTestDir(t, ffcPatchJP)
	os.WriteFile(filepath.Join(dir, "ffc_xplay_jp.xdelta"), []byte("VCD\xd6 jp"), 0o644)
	body := slotPage(ffcPatchJP, "GET", "/ffc/patch/jp").Body.String()
	for _, want := range []string{"スーパーカセキホリダー", "「ともだちと」と「だれとでも」", "海外版", "日本のプレイヤーとは、これまでどおり",
		"Rev 1", "VDEJ", "Rom Patcher JS", "xdelta UI", "DS モード", "DSi モードにしないで", "フラッシュカート",
		"短く省略", "DNS", `href="/ffc/errors"`, `lang="en">English:`, `href="/ffc/patch"`, "パッチをダウンロード"} {
		if !strings.Contains(body, want) {
			t.Fatal("missing", want)
		}
	}
	if strings.Contains(body, "リリース情報") || strings.Contains(body, "SHA-1") {
		t.Fatal("notes box / SHA-1 hint shown without notes.txt")
	}
	os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("元ROM SHA-1: 0123abcd"), 0o644)
	body = slotPage(ffcPatchJP, "GET", "/ffc/patch/jp").Body.String()
	for _, want := range []string{"リリース情報", "元ROM SHA-1: 0123abcd", "SHA-1 は上のリリース情報"} {
		if !strings.Contains(body, want) {
			t.Fatal("missing", want)
		}
	}
}

// The JP page view is counted as its own funnel item; downloads by file name as before.
func TestFFCPatchJPFunnel(t *testing.T) {
	dir := ffcPatchSlotTestDir(t, ffcPatchJP)
	os.WriteFile(filepath.Join(dir, "jp.xdelta"), []byte("JP"), 0o644)
	var got []string
	old := ffcPatchCount
	ffcPatchCount = func(kind, item string, player []byte) { got = append(got, kind+" "+item) }
	defer func() { ffcPatchCount = old }()
	slotPage(ffcPatchJP, "GET", "/ffc/patch/jp")
	slotFile(ffcPatchJP, "GET", "jp.xdelta")
	if strings.Join(got, "|") != "patch page_jp|patch jp.xdelta" {
		t.Fatalf("counted %q", got)
	}
}
