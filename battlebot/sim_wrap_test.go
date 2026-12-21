package battlebot

import (
	"path/filepath"
	"reflect"
	"testing"
)

// Batch 84 v2: the simulator starts already under nice 19 and the memory limit (prlimit -> nice -> sim), and falls
// back to the plain command when the tools are missing.
func TestWrapLimits(t *testing.T) {
	ok, p, a := wrapLimits("/sim", []string{"x"}, 1<<20)
	if !ok || p != prlimitPath || !reflect.DeepEqual(a, []string{"--as=1048576", "--", nicePath, "-n", "19", "/sim", "x"}) {
		t.Fatalf("%v %s %v", ok, p, a)
	}
	ok, p, a = wrapLimits("/sim", nil, 0)
	if !ok || p != nicePath || !reflect.DeepEqual(a, []string{"-n", "19", "/sim"}) {
		t.Fatalf("no limit: %v %s %v", ok, p, a)
	}
	old := nicePath
	nicePath = filepath.Join(t.TempDir(), "missing")
	defer func() { nicePath = old }()
	if ok, p, _ = wrapLimits("/sim", nil, 1); ok || p != "/sim" {
		t.Fatal("missing nice must fall back to the plain command")
	}
}
