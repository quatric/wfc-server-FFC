package relay

import (
	"testing"

	"wwfc/relay/xplay"
)

func TestDefaultLifecycle(t *testing.T) {
	if Default() != nil {
		t.Fatal("relay should be off (nil) before Start")
	}
	if err := Start("127.0.0.1:0", "66.42.113.101:27903"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(Shutdown)

	r := Default()
	if r == nil {
		t.Fatal("relay nil after Start")
	}
	if r.Endpoint() != "66.42.113.101:27903" {
		t.Fatalf("endpoint %q", r.Endpoint())
	}
	// A second Start is a no-op (same instance).
	if err := Start("127.0.0.1:0", "x"); err != nil {
		t.Fatal(err)
	}
	if Default() != r {
		t.Fatal("second Start replaced the instance")
	}

	r.ExpectPair(1, xplay.US, 2, xplay.JP)
	r.mu.Lock()
	_, okA := r.pairs[1]
	_, okB := r.pairs[2]
	r.mu.Unlock()
	if !okA || !okB {
		t.Fatal("ExpectPair did not register both profile ids")
	}

	Shutdown()
	if Default() != nil {
		t.Fatal("relay not nil after Shutdown")
	}
}
