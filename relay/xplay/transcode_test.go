package xplay

import (
	"bytes"
	"encoding/binary"
	"testing"
)

func u32at(b []byte, off int) uint32 { return binary.LittleEndian.Uint32(b[off:]) }

// makeUS builds a US 0x100b4 body with idx and a deterministic nonzero fill across the whole Data, so
// every field (including text) is distinguishable.
func makeUS(idx uint32) []byte {
	b := make([]byte, packetSize[US])
	binary.LittleEndian.PutUint32(b[0:4], TeamPacketID)
	binary.LittleEndian.PutUint32(b[4:8], idx)
	for i := 8; i < len(b); i++ {
		b[i] = byte((i%251)+1) | 1 // nonzero
	}
	return b
}

func TestTranscodeHeaderAndSizes(t *testing.T) {
	jp, ok := Transcode(makeUS(3), US, JP)
	if !ok {
		t.Fatal("US->JP dropped a valid packet")
	}
	if len(jp) != packetSize[JP] {
		t.Fatalf("JP packet len %#x, want %#x", len(jp), packetSize[JP])
	}
	if u32at(jp, 0) != TeamPacketID {
		t.Fatalf("JP id %#x", u32at(jp, 0))
	}
	if u32at(jp, 4) != 3 {
		t.Fatalf("idx not preserved: %d", u32at(jp, 4))
	}
}

func TestPassthroughFieldsMoveToNewOffsets(t *testing.T) {
	src := makeUS(1)
	// Stamp known values at representative fields (US offsets, +8 header).
	binary.LittleEndian.PutUint32(src[8+0x14:], 0xAABBCCDD)       // Data w14 -> JP 0x0c
	binary.LittleEndian.PutUint32(src[8+0x90:], 0x11223344)       // Data s90 -> JP 0x88
	binary.LittleEndian.PutUint32(src[8+subOff[US]+0x30:], 0x55667788) // Sub w30 -> JP Sub 0x20
	// E60[2] w58 -> JP record 2 off 0x48
	usRec2 := 8 + e0Off[US] + 2*e60Stride[US]
	binary.LittleEndian.PutUint32(src[usRec2+0x58:], 0x99AABBCC)

	jp, ok := Transcode(src, US, JP)
	if !ok {
		t.Fatal("dropped")
	}
	if got := u32at(jp, 8+0x0c); got != 0xAABBCCDD {
		t.Fatalf("w14 moved wrong: %#x", got)
	}
	if got := u32at(jp, 8+0x88); got != 0x11223344 {
		t.Fatalf("s90 moved wrong: %#x", got)
	}
	if got := u32at(jp, 8+subOff[JP]+0x20); got != 0x55667788 {
		t.Fatalf("Sub w30 moved wrong: %#x", got)
	}
	jpRec2 := 8 + e0Off[JP] + 2*e60Stride[JP]
	if got := u32at(jp, jpRec2+0x48); got != 0x99AABBCC {
		t.Fatalf("E60[2] w58 moved wrong: %#x", got)
	}
}

func TestTextFieldsArePlaceholderZeroed(t *testing.T) {
	jp, _ := Transcode(makeUS(0), US, JP)
	// a[] at Data 0x00 (5 u16 in JP), Sub h[] at 0x04 (13 u16), E60[0] h30 at 0x30 (9 u16): all zero.
	if !allZero(jp[8+0x00 : 8+0x00+0x0a]) {
		t.Fatal("Data a[] not zeroed")
	}
	subH := 8 + subOff[JP] + 0x04
	if !allZero(jp[subH : subH+0x1a]) {
		t.Fatal("Sub team name not zeroed")
	}
	rec0H := 8 + e0Off[JP] + 0x30
	if !allZero(jp[rec0H : rec0H+0x12]) {
		t.Fatal("E60[0] h30 not zeroed")
	}
}

func allZero(b []byte) bool {
	for _, x := range b {
		if x != 0 {
			return false
		}
	}
	return true
}

// TestRoundTripPreservesPassthrough: US -> JP -> US leaves every passthrough/move field byte-identical
// (text is placeholder-zeroed on the first hop, so it is excluded).
func TestRoundTripPreservesPassthrough(t *testing.T) {
	orig := makeUS(4)
	jp, ok := Transcode(orig, US, JP)
	if !ok {
		t.Fatal("US->JP dropped")
	}
	back, ok := Transcode(jp, JP, US)
	if !ok {
		t.Fatal("JP->US dropped")
	}
	if len(back) != packetSize[US] {
		t.Fatalf("round-trip len %#x", len(back))
	}
	check := func(base int, fields []field) {
		for _, f := range fields {
			if f.k != pass {
				continue
			}
			o := base + f.usOff
			if !bytes.Equal(back[o:o+f.size], orig[o:o+f.size]) {
				t.Fatalf("passthrough field at %#x not preserved round-trip", o)
			}
		}
	}
	check(8, dataFields)
	check(8+subOff[US], subFields)
	for i := 0; i < e60Count; i++ {
		check(8+e0Off[US]+i*e60Stride[US], e60Fields)
	}
	if u32at(back, 4) != 4 {
		t.Fatalf("idx lost round-trip: %d", u32at(back, 4))
	}
}

func TestDropsBadPackets(t *testing.T) {
	if _, ok := Transcode(makeUS(5), US, JP); ok {
		t.Fatal("idx=5 should drop (SEC-175)")
	}
	if _, ok := Transcode(makeUS(0xffffffff), US, JP); ok {
		t.Fatal("idx=huge should drop")
	}
	bad := makeUS(0)
	binary.LittleEndian.PutUint32(bad[0:4], 0x100b5) // wrong id
	if _, ok := Transcode(bad, US, JP); ok {
		t.Fatal("wrong id should drop")
	}
	if _, ok := Transcode(makeUS(0)[:100], US, JP); ok {
		t.Fatal("short body should drop")
	}
}

func TestSameRegionIsNoop(t *testing.T) {
	src := makeUS(2)
	out, ok := Transcode(src, US, US)
	if !ok || !bytes.Equal(out, src) {
		t.Fatal("same-region transcode should return the body unchanged")
	}
}
