package main

import "testing"

// Batch 103: labels show a name as it is.
func TestPlainLabel(t *testing.T) {
	for _, n := range []string{"Mr_X-1", "a*b`c", `back\slash`, `end\`, "[x](y)", "カセキ", "plain"} {
		if got := label(escapeName(n)); got != n {
			t.Errorf("%q: %q", n, got)
		}
	}
}
