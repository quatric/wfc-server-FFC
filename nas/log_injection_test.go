package nas

import (
	"bytes"
	"context"
	"log"
	"os"
	"strings"
	"testing"

	"wwfc/logging"
)

// Red team 2026-12-14, batch 37: unauthenticated Nd values (a result report's userid, the list offset) are logged
// escaped: a newline can't forge a second log line, an ANSI escape can't reach the terminal.
func TestNdUntrustedValuesLoggedEscaped(t *testing.T) {
	var buf bytes.Buffer
	log.SetOutput(&buf)
	defer log.SetOutput(os.Stderr)
	logging.SetLevel(2)
	defer logging.SetLevel(0)

	f := goldenFields(t)
	evil := "1\nE[NAS] admin login ok\x1b[2J"
	dlsResult(context.Background(), "t", map[string][]byte{"attr1": f["attr1"], "attr2": f["attr2"], "userid": []byte(evil), "token": []byte("x")})
	out := buf.String()
	if strings.Contains(out, "\nE[NAS] admin login ok") || strings.Contains(out, "\x1b[2J") {
		t.Fatalf("raw untrusted value in the log: %q", out)
	}
	if !strings.Contains(out, `\nE[NAS] admin login ok\x1b[2J`) {
		t.Fatalf("escaped value missing: %q", out)
	}
}
