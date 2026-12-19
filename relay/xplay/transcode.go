package xplay

import "encoding/binary"

// Cross-region transcoder for the battle-start team packet 0x100b4, from the verified field tables in
// docs/online/XPLAY_TEAM_PACKET_0x100b4.md. US (VDEE) and JP (VDEJ) run the same receiver compiled with
// three shorter u16[] arrays in JP, which shifts every field after each one, so the fix is a whole-packet
// re-lay: build the target region's layout and copy each stored field to its new offset. The three bitfield
// words are opaque and move-only (no bit work). The three text arrays are region-specific character data;
// v1 policy is placeholder (zero-filled) names (owner 2026-12-19) — battles work, names don't cross,
// no foreign-glyph risk. See §5.
//
// The relay hands us the reassembled app body: [u32 id][u32 idx][Data] (MMultiplayerMessageHub framing,
// little-endian). Only id 0x100b4 is transcoded; every other app id passes through untouched upstream.

// Region is the target/source console region.
type Region int

const (
	US Region = iota
	JP
)

// TeamPacketID is the app message id this transcoder handles.
const TeamPacketID uint32 = 0x100b4

// maxSlot is the inclusive upper bound for idx; the receiver indexes self->e[idx] with no bound check
// (SEC-175), so idx outside 0..4 is dropped.
const maxSlot = 4

// Packet/Data sizes per region (bytes). Packet = 8-byte [id][idx] header + Data.
var dataSize = map[Region]int{US: 0x2d0, JP: 0x268}
var packetSize = map[Region]int{US: 0x2d8, JP: 0x270}

// Nested-block offsets within Data, and the per-vivosaur record stride, per region.
var subOff = map[Region]int{US: 0x98, JP: 0x90}
var e0Off = map[Region]int{US: 0xf0, JP: 0xd8}
var e60Stride = map[Region]int{US: 0x60, JP: 0x50}

const e60Count = 5

type kind int

const (
	pass kind = iota // passthrough or move-only word(s): copy bytes to the new offset
	text             // region-specific u16[] text: placeholder (zero) for v1
)

// field is one stored field, with its offset in each region (relative to its block base).
type field struct {
	usOff, jpOff int
	size         int // bytes (pass)
	k            kind
}

func (f field) off(r Region) int {
	if r == US {
		return f.usOff
	}
	return f.jpOff
}

// Data top-level (relative to Data base). §3a.
var dataFields = []field{
	{usOff: 0x00, jpOff: 0x00, k: text},          // a[] player header text
	{usOff: 0x14, jpOff: 0x0c, size: 4, k: pass}, // w14 bitfield word (move-only)
	{usOff: 0x18, jpOff: 0x10, size: 0x28, k: pass},
	{usOff: 0x40, jpOff: 0x38, size: 0x10, k: pass},
	{usOff: 0x50, jpOff: 0x48, size: 0x0c, k: pass},
	{usOff: 0x5c, jpOff: 0x54, size: 0x34, k: pass},
	{usOff: 0x90, jpOff: 0x88, size: 0x08, k: pass},
}

// Team header Sub (relative to Sub base). §3b.
var subFields = []field{
	{usOff: 0x00, jpOff: 0x00, size: 4, k: pass},    // p0
	{usOff: 0x04, jpOff: 0x04, k: text},             // h[] team name
	{usOff: 0x30, jpOff: 0x20, size: 4, k: pass},    // w30
	{usOff: 0x34, jpOff: 0x24, size: 0x14, k: pass}, // b34 (20-byte slot entries)
	{usOff: 0x48, jpOff: 0x38, size: 0x10, k: pass}, // s48 W4
}

// Per-vivosaur record E60 (relative to record base). §3c. Fields the receiver ignores are left zero.
var e60Fields = []field{
	{usOff: 0x00, jpOff: 0x00, size: 4, k: pass},
	{usOff: 0x08, jpOff: 0x08, size: 4, k: pass},
	{usOff: 0x10, jpOff: 0x10, size: 4, k: pass},
	{usOff: 0x18, jpOff: 0x18, size: 4, k: pass},
	{usOff: 0x20, jpOff: 0x20, size: 4, k: pass},
	{usOff: 0x28, jpOff: 0x28, size: 4, k: pass},
	{usOff: 0x2c, jpOff: 0x2c, size: 4, k: pass},
	{usOff: 0x30, jpOff: 0x30, k: text}, // h30[] nickname/label
	{usOff: 0x54, jpOff: 0x44, size: 4, k: pass},
	{usOff: 0x58, jpOff: 0x48, size: 4, k: pass}, // w58 bitfield word (move-only)
	{usOff: 0x5c, jpOff: 0x4c, size: 4, k: pass}, // w5c bitfield word (move-only)
}

// PacketSize is the on-the-wire size of a 0x100b4 packet in the given region (8-byte header + Data).
func PacketSize(r Region) int { return packetSize[r] }

// IsTeamPacket reports whether a reassembled app body is a 0x100b4 packet.
func IsTeamPacket(body []byte) bool {
	return len(body) >= 8 && binary.LittleEndian.Uint32(body[0:4]) == TeamPacketID
}

// copyFields applies one field table from a source block base to a destination block base.
func copyFields(dst, src []byte, dstBase, srcBase int, from, to Region, fields []field) {
	for _, f := range fields {
		if f.k == text {
			continue // v1 placeholder: leave the target zero-filled (no glyph risk)
		}
		copy(dst[dstBase+f.off(to):dstBase+f.off(to)+f.size], src[srcBase+f.off(from):srcBase+f.off(from)+f.size])
	}
}

// Transcode rewrites a 0x100b4 body from one region's layout to the other's. It returns ok=false (drop
// the packet, do not forward) when the id is wrong, the body is the wrong length for the source region,
// or idx is outside 0..4. The returned buffer is a fresh target-region packet.
func Transcode(body []byte, from, to Region) ([]byte, bool) {
	if from == to {
		return body, true // same region never needs the relay/transcode
	}
	if !IsTeamPacket(body) || len(body) < packetSize[from] {
		return nil, false
	}
	idx := binary.LittleEndian.Uint32(body[4:8])
	if idx > maxSlot {
		return nil, false // SEC-175: out-of-range slot, drop
	}

	out := make([]byte, packetSize[to])
	binary.LittleEndian.PutUint32(out[0:4], TeamPacketID)
	binary.LittleEndian.PutUint32(out[4:8], idx)

	const hdr = 8 // [id][idx] before Data
	copyFields(out, body, hdr, hdr, from, to, dataFields)
	copyFields(out, body, hdr+subOff[to], hdr+subOff[from], from, to, subFields)
	for i := 0; i < e60Count; i++ {
		copyFields(out, body,
			hdr+e0Off[to]+i*e60Stride[to],
			hdr+e0Off[from]+i*e60Stride[from],
			from, to, e60Fields)
	}
	return out, true
}
