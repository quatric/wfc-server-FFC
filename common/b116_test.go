package common

import (
	"strings"
	"testing"
)

func TestLogSaveCode(t *testing.T) {
	const code = "VDEE1abcdef"
	a := logSaveCode(code, "key one")
	if len(a) != 11 || !strings.HasPrefix(a, "VDEE-") || strings.Contains(a, "1abcdef") {
		t.Fatalf("%q", a)
	}
	if logSaveCode(code, "key one") != a || logSaveCode("VDEE1abcdeg", "key one") == a || logSaveCode(code, "key two") == a {
		t.Fatal("not a keyed fingerprint of the code")
	}
	for in, want := range map[string]string{"": "?", "VDE": "?", "VD\nE12345": "VD?E-"} {
		if got := logSaveCode(in, "k"); !strings.HasPrefix(got, want) || strings.Contains(got, "\n") {
			t.Errorf("%q: %q", in, got)
		}
	}
	if got := logSaveCode(code, ""); got != "VDEE-?" {
		t.Errorf("no key: %q", got)
	}
}
