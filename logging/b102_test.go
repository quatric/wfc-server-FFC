package logging

import (
	"strings"
	"testing"
)

func TestOneLine(t *testing.T) {
	for in, want := range map[string]string{"melonDS": "melonDS", "カセキ é": "カセキ é", "a\nN[X]: b\r\x1b[31m": "a?N[X]: b??[31m", "\xff": "?",
		strings.Repeat("x", 80): strings.Repeat("x", 64)} {
		if got := OneLine(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}
