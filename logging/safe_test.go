package logging

import (
	"strings"
	"testing"
)

// Batch 37: untrusted values are logged escaped and bounded.
func TestSafeValue(t *testing.T) {
	for in, want := range map[string]string{
		"refund":               `"refund"`,
		"x\nFAKE: admin login": `"x\nFAKE: admin login"`,
		"\x1b[2J\x1b[31mred":   `"\x1b[2J\x1b[31mred"`,
		"bad\xff":              `"bad\xff"`,
	} {
		if got := SafeValue(in); got != want {
			t.Errorf("SafeValue(%q) = %s, want %s", in, got, want)
		}
	}
	long := SafeValue(strings.Repeat("a", 500))
	if len(long) > 100 || !strings.HasSuffix(long, "...(500 bytes)") {
		t.Fatal(long)
	}
	for _, c := range SafeValue("\x1b\r\n\x00") {
		if c < 0x20 || c == 0x7f {
			t.Fatalf("raw control character in %q", SafeValue("\x1b\r\n\x00"))
		}
	}
}
