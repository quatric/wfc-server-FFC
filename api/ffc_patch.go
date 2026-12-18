package api

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"html"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"wwfc/ffccollect"
	"wwfc/ffclimit"
	"wwfc/logging"

	"github.com/logrusorgru/aurora/v3"
)

// Player patch pages (rollout 2026-11-30; Japanese page 2026-12-17): unlisted, no login, like /ffc/restore_fc.
//   GET /ffc/patch          US page: file name, size, SHA-256, download link, short how-to
//   GET /ffc/patch/<name>   the US patch file itself (attachment)
//   GET /ffc/jp             separate Japanese page for the スーパーカセキホリダー cross-play patch (all text in Japanese,
//                           Japanese footer and error texts; ffc_patch_jp.go). The two pages do not link each other.
//   GET /ffc/jp/<name>      the JP patch file itself
// Each slot is an ffcPatchSlot with its own data folder outside git (config.xml <ffcPatchDir>, default "ffc_patch";
// <ffcPatchDirJP>, default "ffc_patch_jp", both in the server working dir). A folder must hold exactly ONE regular file
// named like a patch (*.xdelta, *.bps, *.ips, <= 64 chars) and at most ffcPatchMaxBytes; zero, several, a symlink or an
// oversized file = both routes of that slot 404 (logged once per change). An optional notes.txt (<= ffcPatchNotesMax
// bytes, shown as escaped plain text) carries release details such as the base ROM checksum. Stop serving = move the
// file out of the folder (no restart). Put a new file in with a temporary name that does not end in a patch extension,
// then rename it: the server re-reads and re-hashes the file whenever its name, size or mtime changes, and always
// serves the bytes it hashed. Both slots share the page and download rate limits.

const (
	ffcPatchMaxBytes = 16 << 20
	ffcPatchNotesMax = 4096
	ffcPatchCSP      = "default-src 'none'; style-src 'unsafe-inline'"
)

var (
	ffcPatchNameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)
	ffcPatchExts   = []string{".xdelta", ".bps", ".ips"}

	// ffcPatchUS is the original /ffc/patch slot (US game); main.go sets dir from config.
	ffcPatchUS = &ffcPatchSlot{name: "FFC patch page", route: "/ffc/patch", dir: "ffc_patch", pageItem: "page", page: ffcPatchPageHTML,
		dlLog: "FFC patch downloaded:"}
	// ffcPatchJP is the separate Japanese /ffc/jp slot (JP game, cross-play patch); main.go sets dir from config.
	ffcPatchJP = &ffcPatchSlot{name: "FFC JP patch page", route: "/ffc/jp", dir: "ffc_patch_jp", pageItem: "page_jp", page: ffcPatchJPPageHTML,
		dlLog: "FFC JP patch downloaded:", footer: sourceFooterHTMLJa, msg404: ffcPatchJP404, msg429: ffcPatchJP429}
)

// ffcPatchSlot is one patch page + its file: a data folder, the page route (the file is served under route + "/"),
// and the page's HTML. The cached file is guarded by mu.
type ffcPatchSlot struct {
	name     string // log prefix
	route    string
	dir      string
	pageItem string // ffccollect item for a page view
	dlLog    string // log text for a full download
	page     func(p ffcPatchFile, fileURL string) string
	footer   func() string // nil = sourceFooterHTML (English)
	msg404   string        // plain-text 404 body; "" = net/http's default
	msg429   string        // plain-text 429 body; "" = ffcPatchLimited's English text

	mu    sync.Mutex
	cache ffcPatchFile
	last  string // last logged problem (logged once per change)
}

type ffcPatchFile struct {
	name  string
	size  int64
	mtime time.Time
	data  []byte
	sum   string // hex SHA-256 of data
	notes string
}

func ffcPatchIsPatchName(name string) bool {
	if !ffcPatchNameRe.MatchString(name) {
		return false
	}
	low := strings.ToLower(name)
	for _, e := range ffcPatchExts {
		if strings.HasSuffix(low, e) && len(low) > len(e) {
			return true
		}
	}
	return false
}

func (s *ffcPatchSlot) problem(msg string) {
	if msg != s.last {
		s.last = msg
		logging.Error("API", s.name+":", msg)
	}
}

// reset drops the cached file (tests; a changed dir).
func (s *ffcPatchSlot) reset() {
	s.mu.Lock()
	s.cache, s.last = ffcPatchFile{}, ""
	s.mu.Unlock()
}

// fail clears the cache, logs msg once and reports no file.
func (s *ffcPatchSlot) fail(msg string) (ffcPatchFile, bool) {
	s.cache = ffcPatchFile{}
	s.problem(msg)
	return ffcPatchFile{}, false
}

// current returns the one patch file in the slot's folder (cached by name/size/mtime), or false.
func (s *ffcPatchSlot) current() (ffcPatchFile, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return s.fail("no folder " + s.dir)
	}
	var found []os.DirEntry
	for _, e := range entries {
		if ffcPatchIsPatchName(e.Name()) {
			found = append(found, e)
		}
	}
	if len(found) != 1 {
		return s.fail(strconv.Itoa(len(found)) + " patch files in " + s.dir + " (need exactly 1)")
	}
	name := found[0].Name()
	path := filepath.Join(s.dir, name)
	st, err := os.Lstat(path)
	if err != nil || !st.Mode().IsRegular() {
		return s.fail(name + " is not a regular file")
	}
	if st.Size() <= 0 || st.Size() > ffcPatchMaxBytes {
		return s.fail(name + " is empty or over " + strconv.Itoa(ffcPatchMaxBytes) + " bytes")
	}

	c := s.cache
	if c.data == nil || c.name != name || c.size != st.Size() || !c.mtime.Equal(st.ModTime()) {
		f, err := os.Open(path)
		if err != nil {
			return s.fail("cannot open " + name)
		}
		data, err := io.ReadAll(io.LimitReader(f, ffcPatchMaxBytes+1))
		f.Close()
		if err != nil || len(data) == 0 || len(data) > ffcPatchMaxBytes {
			return s.fail("cannot read " + name)
		}
		sum := sha256.Sum256(data)
		c = ffcPatchFile{name: name, size: st.Size(), mtime: st.ModTime(), data: data, sum: hex.EncodeToString(sum[:])}
		logging.Notice("API", s.name, "serves", aurora.Cyan(name), aurora.Cyan(len(data)), "bytes, SHA-256", aurora.Cyan(c.sum))
		s.last = ""
	}
	c.notes = ""
	notes := filepath.Join(s.dir, "notes.txt")
	if nst, err := os.Lstat(notes); err == nil && nst.Mode().IsRegular() && nst.Size() <= ffcPatchNotesMax {
		if b, err := os.ReadFile(notes); err == nil && len(b) <= ffcPatchNotesMax {
			c.notes = string(b)
		}
	}
	s.cache = c
	return c, true
}

func ffcPatchMethodOK(w http.ResponseWriter, r *http.Request) bool {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		w.WriteHeader(http.StatusMethodNotAllowed)
		return false
	}
	return true
}

func ffcPatchLimited(w http.ResponseWriter) {
	w.Header().Set("Retry-After", "60")
	http.Error(w, "Too many requests. Try again later.", http.StatusTooManyRequests)
}

func ffcPatchPageHTML(p ffcPatchFile, fileURL string) string {
	name := html.EscapeString(p.name)
	var b strings.Builder
	b.WriteString(`<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<meta name="robots" content="noindex,nofollow">
<title>FFC modded battles patch</title>
<style>
:root{--bg:#fff;--fg:#1b1b1b;--mut:#666;--line:#ddd;--acc:#2a7a3b}
@media (prefers-color-scheme:dark){:root{--bg:#16181c;--fg:#eee;--mut:#9a9a9a;--line:#333;--acc:#5fc46f}}
body{margin:0;padding:16px;background:var(--bg);color:var(--fg);font:14px/1.45 system-ui,sans-serif;max-width:560px}
h1{font-size:17px;margin:0 0 8px}h2{font-size:14px;margin:18px 0 4px}
p,li{font-size:13px}.mut{color:var(--mut)}
code,pre{font:12px/1.4 ui-monospace,monospace;word-break:break-all;white-space:pre-wrap}
.box{border:1px solid var(--line);border-radius:8px;padding:10px 12px;margin:10px 0}
a.btn{display:inline-block;margin-top:6px;padding:8px 16px;border-radius:6px;background:var(--acc);color:#fff;text-decoration:none}
</style></head><body>
<h1>Fossil Fighters: Champions: modded battles patch</h1>
<p class="mut">Optional. Without it you can still battle online with your own unmodified game and the server's DNS.
The patch adds modded battles (you choose modded or original rules before each battle) and Team Plaza.</p>
<div class="box">
<div>File: <code>`)
	b.WriteString(name)
	b.WriteString(`</code> (`)
	b.WriteString(strconv.FormatInt(p.size, 10))
	b.WriteString(` bytes)</div>
<div>SHA-256: <code>`)
	b.WriteString(p.sum)
	b.WriteString(`</code></div>
<a class="btn" href="`)
	b.WriteString(html.EscapeString(fileURL))
	b.WriteString(`" download>Download the patch</a>
</div>
`)
	if strings.TrimSpace(p.notes) != "" {
		b.WriteString(`<div class="box"><pre>`)
		b.WriteString(html.EscapeString(p.notes))
		b.WriteString("</pre></div>\n")
	}
	b.WriteString(`<h2>What you need</h2>
<p>Your own copy of Fossil Fighters: Champions (USA) as an unmodified .nds file. This is a patch, not a game: it does
nothing without your own copy.</p>
<h2>PC (Windows, macOS, Linux)</h2>
<ul><li>Use an xdelta patcher such as <a href="https://github.com/marco-calautti/DeltaPatcher/releases" target="_blank" rel="noopener noreferrer">Delta Patcher</a>: original file = your .nds, patch = the file above, then Apply.</li>
<li>Or on the command line: <code>xdelta3 -d -s original.nds patch.xdelta patched.nds</code></li></ul>
<h2>Phone</h2>
<ul><li>Android: <a href="https://play.google.com/store/apps/details?id=org.emunix.unipatcher" target="_blank" rel="noopener noreferrer">UniPatcher</a> from Google Play (ROM = your .nds, patch = the file above).</li>
<li>iPhone and iPad (or any browser): <a href="https://www.marcrobledo.com/RomPatcher.js/" target="_blank" rel="noopener noreferrer">Rom Patcher JS</a> in Safari, no app needed (choose your .nds and the patch, then Apply patch).</li></ul>
<h2>Console</h2>
<p>A game card can't be patched. Patch your .nds on a PC or phone first, then copy the patched file to your
flashcart or to the SD card used by TWiLight Menu++ (DSi or 3DS) and set the DNS on the console.</p>
<h2>Emulator</h2>
<p>Load the patched .nds in melonDS (or another emulator with Wi-Fi) and set its DNS to the server.</p>
<p class="mut">If the patcher reports a checksum error, your copy is a different version or already modified.</p>
</body></html>
`)
	return b.String()
}

// HandleFFCPatchPage: GET /ffc/patch.
func HandleFFCPatchPage(w http.ResponseWriter, r *http.Request) { ffcPatchUS.handlePage(w, r) }

// HandleFFCPatchFile: GET /ffc/patch/<name> (the current file's name only).
func HandleFFCPatchFile(w http.ResponseWriter, r *http.Request) { ffcPatchUS.handleFile(w, r) }

// HandleFFCPatchJPPage: GET /ffc/jp (separate Japanese page).
func HandleFFCPatchJPPage(w http.ResponseWriter, r *http.Request) { ffcPatchJP.handlePage(w, r) }

// HandleFFCPatchJPFile: GET /ffc/jp/<name> (the current JP file's name only).
func HandleFFCPatchJPFile(w http.ResponseWriter, r *http.Request) { ffcPatchJP.handleFile(w, r) }

// notFound answers 404 in the slot's language.
func (s *ffcPatchSlot) notFound(w http.ResponseWriter, r *http.Request) {
	if s.msg404 == "" {
		http.NotFound(w, r)
		return
	}
	http.Error(w, s.msg404, http.StatusNotFound)
}

// limited answers 429 in the slot's language.
func (s *ffcPatchSlot) limited(w http.ResponseWriter) {
	if s.msg429 == "" {
		ffcPatchLimited(w)
		return
	}
	w.Header().Set("Retry-After", "60")
	http.Error(w, s.msg429, http.StatusTooManyRequests)
}

// html adds the slot's footer to a page.
func (s *ffcPatchSlot) html(page string) string {
	if s.footer == nil {
		return withSourceFooter(page)
	}
	return withFooter(page, s.footer())
}

func (s *ffcPatchSlot) handlePage(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != s.route {
		s.notFound(w, r)
		return
	}
	if !ffcPatchMethodOK(w, r) {
		return
	}
	if !ffclimit.Allow(ffclimit.FFCPatchPage, ffclimit.IPv6KeyBy64(ffcClientIP(r))) {
		s.limited(w)
		return
	}
	p, ok := s.current()
	if !ok {
		s.notFound(w, r)
		return
	}
	if r.Method == http.MethodGet { // batch 37: patch funnel (page views per day; distinct visitors counted in memory)
		ffcPatchCount(ffccollect.KindPatch, s.pageItem, []byte(ffclimit.IPv6KeyBy64(ffcClientIP(r))))
	}
	body := []byte(s.html(s.page(p, s.route+"/"+p.name)))
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Content-Security-Policy", ffcPatchCSP)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Frame-Options", "DENY")
	h.Set("X-Robots-Tag", "noindex, nofollow")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Cache-Control", "no-cache")
	h.Set("Content-Length", strconv.Itoa(len(body)))
	if r.Method == http.MethodHead {
		return
	}
	_, _ = w.Write(body)
}

func (s *ffcPatchSlot) handleFile(w http.ResponseWriter, r *http.Request) {
	name, ok := strings.CutPrefix(r.URL.Path, s.route+"/")
	if !ok || !ffcPatchIsPatchName(name) {
		s.notFound(w, r)
		return
	}
	if !ffcPatchMethodOK(w, r) {
		return
	}
	p, ok := s.current()
	if !ok || p.name != name {
		s.notFound(w, r)
		return
	}
	h := w.Header()
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Robots-Tag", "noindex, nofollow")
	h.Set("Cache-Control", "no-cache")
	h.Set("ETag", `"`+p.sum+`"`)
	h.Set("Content-Type", "application/octet-stream")
	cw := &ffcCountWriter{ResponseWriter: w, slot: s}
	if r.Method != http.MethodHead {
		// Ops re-review 2026-12-03: the token is taken on the status ServeContent actually sends (WriteHeader), so only
		// a real 304 is free; guessing from the request headers missed cases ServeContent answers 200 (If-None-Match
		// "foo, <etag>", "W/x, *", an If-Modified-Since against an epoch mtime).
		ip := ffclimit.IPv6KeyBy64(ffcClientIP(r))
		cw.gate = func(code int) bool {
			return code == http.StatusNotModified ||
				(ffclimit.Allow(ffclimit.FFCPatchDownload, ip) && ffclimit.Allow(ffclimit.FFCPatchGlobal, "global"))
		}
		h.Set("Content-Disposition", `attachment; filename="`+p.name+`"`)
		// The file is ~1 MB: a slow link needs more than the server-wide WriteTimeout. Only this response gets the
		// longer deadline; an unsupported writer (tests) is fine without it.
		_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(ffcPatchWriteTimeout))
	}
	// ServeContent: Range, If-Range, If-None-Match (the ETag above) and If-Modified-Since for free.
	http.ServeContent(cw, r, p.name, p.mtime, bytes.NewReader(p.data))
	if r.Method == http.MethodGet && cw.status == http.StatusOK && cw.err == nil {
		logging.Info("API", s.dlLog, aurora.Cyan(p.name))
		ffcPatchCount(ffccollect.KindPatch, p.name, []byte(ffclimit.IPv6KeyBy64(ffcClientIP(r)))) // batch 37: full downloads
	}
}

// ffcPatchCount is ffccollect.Download (a test replaces it). A no-op unless <ffcStats><enabled>.
var ffcPatchCount = ffccollect.Download

// ffcPatchWriteTimeout replaces the server WriteTimeout for the patch download.
const ffcPatchWriteTimeout = 5 * time.Minute

// ffcCountWriter records the status and the first write error of a response (to log full downloads only). gate, when
// set, is asked once with the status about to be sent; false = the limiter refused: a 429 goes out instead and the
// body is dropped (Write fails, so ServeContent stops copying).
type ffcCountWriter struct {
	http.ResponseWriter
	slot    *ffcPatchSlot // for the 429 text (nil = English)
	gate    func(code int) bool
	status  int
	err     error
	limited bool
}

var errFFCPatchLimited = errors.New("ffc patch: rate limited")

func (c *ffcCountWriter) WriteHeader(code int) {
	if c.status != 0 {
		return
	}
	if c.gate != nil && !c.gate(code) {
		c.status, c.limited = http.StatusTooManyRequests, true
		h := c.ResponseWriter.Header()
		for _, k := range []string{"Content-Disposition", "Content-Range", "Content-Length", "Accept-Ranges", "Last-Modified", "ETag"} {
			h.Del(k)
		}
		if c.slot != nil {
			c.slot.limited(c.ResponseWriter)
		} else {
			ffcPatchLimited(c.ResponseWriter)
		}
		return
	}
	c.status = code
	c.ResponseWriter.WriteHeader(code)
}

func (c *ffcCountWriter) Write(b []byte) (int, error) {
	if c.status == 0 {
		c.WriteHeader(http.StatusOK)
	}
	if c.limited {
		return 0, errFFCPatchLimited
	}
	n, err := c.ResponseWriter.Write(b)
	if err != nil && c.err == nil {
		c.err = err
	}
	return n, err
}

// Unwrap lets http.ResponseController reach the real writer.
func (c *ffcCountWriter) Unwrap() http.ResponseWriter { return c.ResponseWriter }
