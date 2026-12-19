package gt2

import (
	"bytes"
	"math/rand"
	"testing"
)

// --- auth (GT2_WIRE_SPEC.md §7) ---

func TestGeneratedChallengesVerify(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	for i := 0; i < 5000; i++ {
		c := GenChallenge(r)
		if len(c) != ChallengeLen {
			t.Fatalf("challenge len %d", len(c))
		}
		if !VerifyChallenge(c) {
			t.Fatalf("generated challenge failed verify: %v", c)
		}
	}
}

func TestResponseRoundTrip(t *testing.T) {
	r := rand.New(rand.NewSource(2))
	for i := 0; i < 5000; i++ {
		c := GenChallenge(r)
		resp := GetResponse(c, r)
		if len(resp) != ChallengeLen {
			t.Fatalf("response len %d", len(resp))
		}
		if !CheckResponse(c, resp) {
			t.Fatalf("response did not check out for challenge %v", c)
		}
	}
}

func TestResponseDerivedBytesAreDeterministic(t *testing.T) {
	// Everything except positions 0 and 13 must be fixed by the challenge+key alone, independent of
	// the RNG — that is what lets the relay validate a console's response.
	r := rand.New(rand.NewSource(3))
	c := GenChallenge(r)
	a := GetResponse(c, rand.New(rand.NewSource(10)))
	b := GetResponse(c, rand.New(rand.NewSource(99)))
	for i := 0; i < ChallengeLen; i++ {
		if i == 0 || i == 13 {
			continue
		}
		if a[i] != b[i] {
			t.Fatalf("derived byte %d differs across RNG seeds: %d vs %d", i, a[i], b[i])
		}
	}
}

func TestCheckResponseRejectsTampered(t *testing.T) {
	r := rand.New(rand.NewSource(4))
	c := GenChallenge(r)
	resp := GetResponse(c, r)
	// Flip a derived byte (not 0 or 13) -> must be rejected.
	bad := append([]byte(nil), resp...)
	bad[7] ^= 0x01
	if CheckResponse(c, bad) {
		t.Fatal("tampered response accepted")
	}
	// Changing positions 0 and 13 must NOT matter (they are randomized).
	ok := append([]byte(nil), resp...)
	ok[0] ^= 0xff
	ok[13] ^= 0xff
	if !CheckResponse(c, ok) {
		t.Fatal("response rejected after touching only positions 0/13")
	}
}

func TestCheckResponseRejectsInvalidChallenge(t *testing.T) {
	bad := make([]byte, ChallengeLen) // all-zero: parity chain breaks immediately
	if VerifyChallenge(bad) {
		t.Fatal("all-zero challenge unexpectedly verified")
	}
	if CheckResponse(bad, make([]byte, ChallengeLen)) {
		t.Fatal("check against invalid challenge should fail")
	}
}

func TestAuthKeyLen(t *testing.T) {
	if len(authKey) != 32 {
		t.Fatalf("auth key len %d, want 32", len(authKey))
	}
}

// --- framing (GT2_WIRE_SPEC.md §1-§5) ---

func TestReliableRoundTrip(t *testing.T) {
	for _, prefixLen := range []int{0, 2} {
		payload := []byte{0xde, 0xad, 0xbe, 0xef}
		d := BuildReliable(prefixLen, TypeClientResponse, 0x1234, 0x00ab, payload)
		// layout: [prefix][fe fe][type][seq lo hi][ack lo hi][payload]
		if d[prefixLen] != 0xfe || d[prefixLen+1] != 0xfe {
			t.Fatalf("prefix %d: magic missing", prefixLen)
		}
		f, ok := ParseControl(d, prefixLen)
		if !ok || !f.Reliable {
			t.Fatalf("prefix %d: parse failed", prefixLen)
		}
		if f.Type != TypeClientResponse || f.Seq != 0x1234 || f.Ack != 0x00ab {
			t.Fatalf("prefix %d: header mismatch %+v", prefixLen, f)
		}
		if !bytes.Equal(f.Payload, payload) {
			t.Fatalf("prefix %d: payload mismatch %v", prefixLen, f.Payload)
		}
	}
}

func TestUnreliableControlHasNoSeq(t *testing.T) {
	d := BuildUnreliableControl(0, TypePing, nil)
	f, ok := ParseControl(d, 0)
	if !ok || f.Reliable {
		t.Fatalf("ping should parse as unreliable control: %+v ok=%v", f, ok)
	}
	if f.Type != TypePing {
		t.Fatalf("type %#x", f.Type)
	}
}

func TestBuildAckLayout(t *testing.T) {
	d := BuildAck(0, 0x0102)
	want := []byte{0xfe, 0xfe, TypeAck, 0x01, 0x02} // big-endian seq (batch 78, gt2Message.c)
	if !bytes.Equal(d, want) {
		t.Fatalf("ack layout %v, want %v", d, want)
	}
}

func TestRawAppDataHasNoMagic(t *testing.T) {
	// A datagram without fe fe at prefixLen is raw unreliable app data (§5) -> ok=false.
	raw := []byte{0xb4, 0x00, 0x01, 0x00, 0x05}
	if _, ok := ParseControl(raw, 0); ok {
		t.Fatal("raw app data misparsed as GT2 control")
	}
}

func TestSNDiffWraps(t *testing.T) {
	if SNDiff(1, 0xffff) != 2 {
		t.Fatalf("wrap diff = %d, want 2", SNDiff(1, 0xffff))
	}
	if SNDiff(0xffff, 1) != -2 {
		t.Fatalf("wrap diff = %d, want -2", SNDiff(0xffff, 1))
	}
}
