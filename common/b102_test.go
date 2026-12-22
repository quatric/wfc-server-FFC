package common

import (
	"bytes"
	"testing"
)

// Batch 102: a RESV_DENY that is only its reason keeps it when it is passed on.
func TestResvDenyKeepsReason(t *testing.T) {
	for _, in := range [][]byte{{}, {0x10, 0, 0, 0}, {0x10, 0, 0, 0, 1, 2, 3, 4}} {
		d, ok := DecodeMatchCommand(MatchResvDeny, in, 90)
		if !ok {
			t.Fatalf("%x not decoded", in)
		}
		if out, ok := EncodeMatchCommand(MatchResvDeny, d); !ok || !bytes.Equal(out, in) {
			t.Fatalf("in %x out %x", in, out)
		}
	}
}
