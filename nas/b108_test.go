package nas

import (
	"bytes"
	"log"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"wwfc/ffclimit"
	"wwfc/logging"
)

// The game's internet test leaves a line in the log at the normal log level, at most 10 in a row per address, and is
// answered every time.
func TestConnectionTestIsLogged(t *testing.T) {
	ffclimit.Reset()
	defer ffclimit.Reset()
	var buf bytes.Buffer
	log.SetOutput(&buf)
	defer log.SetOutput(os.Stderr)
	logging.SetLevel(4)
	defer logging.SetLevel(0)

	for i := 0; i < 15; i++ {
		r := httptest.NewRequest("GET", "http://conntest.nintendowifi.net/", nil)
		r.RemoteAddr = "192.0.2.7:4000"
		w := httptest.NewRecorder()
		handleConnectionTest(w, r)
		if w.Code != 200 || !strings.Contains(w.Body.String(), "This is test.html page") {
			t.Fatalf("test %d: code %d, body %q", i, w.Code, w.Body.String())
		}
	}
	r := httptest.NewRequest("GET", "http://conntest.nintendowifi.net/", nil)
	r.RemoteAddr = "127.0.0.1:4000" // the server's own watchdog
	w := httptest.NewRecorder()
	handleConnectionTest(w, r)
	if w.Code != 200 || strings.Contains(buf.String(), "127.0.0.1") {
		t.Fatalf("the watchdog's test: code %d, log %q", w.Code, buf.String())
	}
	if n := strings.Count(buf.String(), "Internet test from"); n != 10 {
		t.Fatalf("%d lines for 15 tests, want 10:\n%s", n, buf.String())
	}
}
