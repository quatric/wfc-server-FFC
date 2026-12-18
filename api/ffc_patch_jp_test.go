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

// The US slot (/ffc/patch) and the separate JP slot (/ffc/jp) follow the same rules, each from its own folder.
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
			footer := sourceFooterHTML()
			if s.footer != nil {
				footer = s.footer()
			}
			if !strings.Contains(body, footer) {
				t.Fatal("footer missing")
			}
			noFooter := strings.Replace(body, footer, "", 1)
			noFooter = withoutPatcherLinks(noFooter) // batch 66: the three approved patcher links only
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

// The slots never see each other's file; /ffc/jp[/...] goes to the JP slot only, the old /ffc/patch/jp is gone (404),
// and neither page links the other.
func TestFFCPatchSlotsRouting(t *testing.T) {
	usDir := ffcPatchSlotTestDir(t, ffcPatchUS)
	jpDir := ffcPatchSlotTestDir(t, ffcPatchJP)
	os.WriteFile(filepath.Join(usDir, "us.xdelta"), []byte("US"), 0o644)
	os.WriteFile(filepath.Join(jpDir, "jp.xdelta"), []byte("JP"), 0o644)
	mux := http.NewServeMux()
	RegisterHandlers(mux)
	get := func(path string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", path, nil)
		req.RemoteAddr = "10.1.0.2:1"
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}
	us := get("/ffc/patch")
	if us.Code != 200 || !strings.Contains(us.Body.String(), `href="/ffc/patch/us.xdelta"`) {
		t.Fatal("us page", us.Code)
	}
	for _, bad := range []string{"/ffc/jp", "日本語", "/ffc/patch/jp"} {
		if strings.Contains(us.Body.String(), bad) {
			t.Fatal("us page has", bad)
		}
	}
	jp := get("/ffc/jp")
	if jp.Code != 200 || !strings.Contains(jp.Body.String(), `href="/ffc/jp/jp.xdelta"`) ||
		!strings.Contains(jp.Body.String(), `<html lang="ja">`) {
		t.Fatal("jp page", jp.Code)
	}
	if strings.Contains(jp.Body.String(), `href="/ffc/patch`) {
		t.Fatal("jp page links the US page")
	}
	for path, want := range map[string]string{"/ffc/patch/us.xdelta": "US", "/ffc/jp/jp.xdelta": "JP"} {
		if rec := get(path); rec.Code != 200 || rec.Body.String() != want {
			t.Fatal(path, rec.Code, rec.Body.String())
		}
	}
	for _, path := range []string{"/ffc/patch/jp", "/ffc/patch/jp/", "/ffc/patch/jp/jp.xdelta", "/ffc/patch/jp.xdelta",
		"/ffc/jp/us.xdelta", "/ffc/jp/", "/ffc/jp/jp/jp.xdelta"} {
		if rec := get(path); rec.Code != 404 {
			t.Fatal(path, rec.Code)
		}
	}
	// JP 404s are in Japanese; US ones keep net/http's text.
	if rec := get("/ffc/jp/us.xdelta"); !strings.Contains(rec.Body.String(), ffcPatchJP404) {
		t.Fatal("jp 404 text", rec.Body.String())
	}
	if rec := get("/ffc/patch/jp"); rec.Body.String() != "404 page not found\n" {
		t.Fatalf("us 404 text %q", rec.Body.String())
	}
	// No JP file: the JP page is gone, the US page is not.
	os.Remove(filepath.Join(jpDir, "jp.xdelta"))
	if rec := get("/ffc/jp"); rec.Code != 404 || !strings.Contains(rec.Body.String(), ffcPatchJP404) {
		t.Fatal("jp page without file", rec.Code)
	}
	if rec := get("/ffc/patch"); rec.Code != 200 {
		t.Fatal("us page", rec.Code)
	}
}

// The JP page's visible text is Japanese only: no English sentence or footer word left.
func TestFFCPatchJPPageNoEnglish(t *testing.T) {
	for _, onRequest := range []bool{false, true} {
		old := sourceRepoURL
		if onRequest {
			sourceRepoURL = "request"
		}
		dir := ffcPatchSlotTestDir(t, ffcPatchJP)
		os.WriteFile(filepath.Join(dir, "jp.xdelta"), []byte("JP"), 0o644)
		body := slotPage(ffcPatchJP, "GET", "/ffc/jp").Body.String()
		sourceRepoURL = old
		for _, bad := range []string{"English", "Privacy", "Source code", "Download", "download the", "bytes", "version ",
			"US patch", "lang=\"en\"", "on request", "ask in our"} {
			if strings.Contains(body, bad) {
				t.Fatalf("on request %v: has %q", onRequest, bad)
			}
		}
		for _, want := range []string{"<title>スーパーカセキホリダー", "バイト）", "SHA-256：", "パッチをダウンロード",
			`href="/ffc/privacy"`, ">プライバシー</a>（英語）", "ソースコード (AGPL-3.0)", "バージョン "} {
			if !strings.Contains(body, want) {
				t.Fatalf("on request %v: missing %q", onRequest, want)
			}
		}
	}
	// Rate-limited answer in Japanese too.
	rec := httptest.NewRecorder()
	ffcPatchJP.limited(rec)
	if rec.Code != 429 || !strings.Contains(rec.Body.String(), ffcPatchJP429) || rec.Header().Get("Retry-After") != "60" {
		t.Fatal("jp 429", rec.Code, rec.Body.String())
	}
}

func TestFFCPatchJPPageContent(t *testing.T) {
	dir := ffcPatchSlotTestDir(t, ffcPatchJP)
	os.WriteFile(filepath.Join(dir, "ffc_xplay_jp.xdelta"), []byte("VCD\xd6 jp"), 0o644)
	body := slotPage(ffcPatchJP, "GET", "/ffc/jp").Body.String()
	for _, want := range []string{"スーパーカセキホリダー", "「ともだちと Wi-Fi たいせん」や「だれとでも Wi-Fi たいせん」", "海外版",
		"日本版どうしの対戦も楽しめます", "北米版", "「DNS自動取得」を「いいえ」", "「プライマリーDNS」に このサーバーのアドレス を入力", "Rev 1", "VDEJ", "未改造",
		"Rom Patcher JS", "xdelta UI", "Delta Patcher", "DS モード", "DSi モードには対応していません", "フラッシュカート", "短縮されます",
		"つながらない場合は", `href="/ffc/errors"`, "パッチをダウンロード", "<b>パソコン：</b>", "<b>起動モード：</b>"} {
		if !strings.Contains(body, want) {
			t.Fatal("missing", want)
		}
	}
	if strings.Contains(body, "<pre>") || strings.Contains(body, "SHA-1") {
		t.Fatal("notes box / SHA-1 hint shown without notes.txt")
	}
	os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("パッチ前の SHA-1：0123abcd\nプライマリー DNS：66.42.113.101\n"), 0o644)
	body = slotPage(ffcPatchJP, "GET", "/ffc/jp").Body.String()
	for _, want := range []string{`<div class="mut">リリース情報</div>`, "パッチ前の SHA-1：0123abcd", "上のリリース情報の SHA-1 と一致するか",
		"「プライマリーDNS」に <code>66.42.113.101</code> を入力"} {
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
	slotPage(ffcPatchJP, "GET", "/ffc/jp")
	slotFile(ffcPatchJP, "GET", "jp.xdelta")
	if strings.Join(got, "|") != "patch page_jp|patch jp.xdelta" {
		t.Fatalf("counted %q", got)
	}
}

func TestFFCCommaInt(t *testing.T) {
	for n, w := range map[int64]string{0: "0", 999: "999", 1000: "1,000", 352470: "352,470", 16777216: "16,777,216"} {
		if g := ffcCommaInt(n); g != w {
			t.Errorf("%d: %s", n, g)
		}
	}
}

// Batch 65: the DNS address is read from the notes' DNS line only.
func TestFFCNotesDNS(t *testing.T) {
	for notes, want := range map[string]string{"プライマリー DNS：66.42.113.101": "66.42.113.101", "接続先（プライマリーDNS）：1.2.3.4\n": "1.2.3.4",
		"SHA-1：66.42.113.101": "", "": ""} {
		if got := ffcNotesDNS(notes); got != want {
			t.Fatal(notes, got)
		}
	}
}
