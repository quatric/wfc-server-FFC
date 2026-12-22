package filter

import (
	"errors"
	"strings"
	"testing"
	"time"
)

// Batch 95: length and nesting limits, and an evaluation error costs nothing extra to report.
func TestLimits(t *testing.T) {
	nested := func(n int) string { return "f(" + strings.Repeat("(", n) + "1" + strings.Repeat(")", n) + ") = 1" }
	for _, s := range []string{strings.Repeat("a", MaxLength+1), nested(MaxNesting), strings.Repeat("(", 500)} {
		if _, err := Parse(s); !errors.Is(err, ErrTooComplex) {
			t.Errorf("%.20s...: %v", s, err)
		}
	}
	start := time.Now()
	tree, err := Parse(nested(MaxNesting - 1))
	if err == nil {
		_, _ = Eval(tree, map[string]string{}, "dental2ds")
	}
	if d := time.Since(start); d > 200*time.Millisecond {
		t.Fatalf("the deepest accepted filter took %v", d)
	}
	real := "dwc_mver = 90 and dwc_pid != 43 and maxplayers = 11 and numplayers < 11 and dwc_mtype = 0 and dwc_hoststate = 2 and dwc_suspend = 0 and (rk = 'vs' and ev >= 4250 and ev <= 5750 and p = 0)"
	if _, err := Parse(real); err != nil {
		t.Fatalf("a console's filter: %v", err)
	}
}
