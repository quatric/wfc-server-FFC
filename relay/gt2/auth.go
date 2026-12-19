package gt2

import "math/rand"

// GT2 challenge/response, reproduced from the decomp source (docs/online/GT2_WIRE_SPEC.md §7).
// The relay needs this so it can stand in as the GT2 peer for each console: it generates valid
// challenges and computes the responses the console will accept. The one auth key is identical in
// US and JP (verified in both overlays), so this layer is region-agnostic.

// authKey is gti2GetResponse_Data (ov001 0x021919f8): a 32-char ASCII string, keylen 32.
const authKey = "3b8dd8995f7c40a9a5c5b7dd5b481341"

// ChallengeLen is the fixed challenge/response length.
const ChallengeLen = 32

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

// VerifyChallenge reproduces gti2VerifyChallenge (0x0217fc20): the low-bit parity chain over bytes
// 1..31. Returns false at the first byte whose low bit breaks the chain. acc is always a single bit.
func VerifyChallenge(p []byte) bool {
	if len(p) < ChallengeLen {
		return false
	}
	a := int(p[0])
	acc := 0
	for i := 1; i < ChallengeLen; i++ {
		prev := int(p[i-1])
		c7 := b2i(prev < a)
		c6 := b2i(a < 0x4f)
		t := (a & 1) ^ (acc ^ ((i ^ prev) & 1)) ^ c6
		acc = t ^ c7
		if (int(p[i]) & 1) != acc {
			return false
		}
	}
	return true
}

// GenChallenge builds a 32-byte challenge that VerifyChallenge accepts, matching gti2GetChallenge
// (0x0217fc84): each byte starts in [0x21,0x7d] and is bumped by one when its low bit must flip to
// satisfy the parity chain (the bump can reach 0x7e, exactly as the game does; verify checks the low
// bit only, not the range).
func GenChallenge(r *rand.Rand) []byte {
	p := make([]byte, ChallengeLen)
	p[0] = byte(r.Intn(0x5d) + 0x21)
	a := int(p[0])
	acc := 0
	for i := 1; i < ChallengeLen; i++ {
		prev := int(p[i-1])
		c7 := b2i(prev < a)
		c6 := b2i(a < 0x4f)
		t := (a & 1) ^ (acc ^ ((i ^ prev) & 1)) ^ c6
		acc = t ^ c7
		v := r.Intn(0x5d) + 0x21
		if (acc == 1 && v&1 == 0) || (acc == 0 && v&1 == 1) {
			v++
		}
		p[i] = byte(v)
	}
	return p
}

// deriveResponse fills the derived response bytes for a valid challenge (gti2GetResponse's non-random
// branch). Positions 0 and 13 are left zero here; GetResponse randomizes them and CheckResponse skips
// them. Challenge bytes are in [0x21,0x7d] and key bytes are ASCII, so every index term is positive
// (matches the C, which has no signed-char hazard on this data).
func deriveResponse(challenge []byte) []byte {
	buf := make([]byte, ChallengeLen)
	key := []byte(authKey)
	keylen := len(key)
	for i := 0; i < ChallengeLen; i++ {
		if i == 0 || i == 13 {
			continue
		}
		var cchar int
		if i == 1 || i == 14 {
			cchar = int(challenge[i])
		} else {
			cchar = int(challenge[i-1])
		}
		ci := int(challenge[i])
		srcIdx := ((i * ci) + int(key[(i+ci)%keylen])) % 32
		cr := int(challenge[srcIdx]) ^ int(key[(i*17991*cchar)%keylen])
		if cr < 0 {
			cr = -cr // abs(): cr is already 0..255, kept for fidelity to the source
		}
		buf[i] = byte(33 + cr%93)
	}
	return buf
}

// GetResponse reproduces gti2GetResponse (0x0217fd14): 32 bytes, positions 0 and 13 random, the rest
// derived. If the challenge fails verification the whole thing is random (a peer the console would
// reject anyway).
func GetResponse(challenge []byte, r *rand.Rand) []byte {
	if !VerifyChallenge(challenge) {
		buf := make([]byte, ChallengeLen)
		for i := range buf {
			buf[i] = byte(33 + r.Intn(93))
		}
		return buf
	}
	buf := deriveResponse(challenge)
	buf[0] = byte(33 + r.Intn(93))
	buf[13] = byte(33 + r.Intn(93))
	return buf
}

// CheckResponse reproduces gti2CheckResponse (0x0217fdb4): response matches challenge if every byte
// except positions 0 and 13 equals the derived value. Only valid challenges can be checked (the relay
// only ever checks responses to challenges it generated, which are valid).
func CheckResponse(challenge, response []byte) bool {
	if len(response) < ChallengeLen || !VerifyChallenge(challenge) {
		return false
	}
	expect := deriveResponse(challenge)
	for i := 0; i < ChallengeLen; i++ {
		if i == 0 || i == 13 {
			continue
		}
		if response[i] != expect[i] {
			return false
		}
	}
	return true
}
