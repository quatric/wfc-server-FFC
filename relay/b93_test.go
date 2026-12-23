package relay

import (
	"bytes"
	"encoding/binary"
	"testing"

	"wwfc/relay/gt2"
	"wwfc/relay/xplay"
)

func dwcHeader(kind uint16, total uint32) []byte {
	h := binary.LittleEndian.AppendUint32(nil, total)
	h = binary.LittleEndian.AppendUint16(h, kind)
	return append(h, 'D', 'T')
}

// Batch 93: only headers the DS sends are accepted; any other ends the match for both consoles, and nothing that
// follows it is passed on.
func TestDWCHeaderLimits(t *testing.T) {
	for name, tc := range map[string]struct {
		kind  uint16
		total uint32
		ok    bool
	}{
		"game message":       {1, 732, true},
		"longest":            {1, 0x1000, true},
		"too long":           {1, 0x1001, false},
		"far too long":       {1, 0xffffffff, false},
		"empty game message": {1, 0, false},
		"kind 2":             {2, 4, true},
		"kind 3":             {3, 4, true},
		"kind 4":             {4, 8, true},
		"kind 2, longer":     {2, 28, true},
		"kind 2, 8 bytes":    {2, 8, false},
		"kind 2, two chunks": {2, dwcChunk + 1, false},
		"kind 3, 2 bytes":    {3, 2, false},
		"kind 3, 8 bytes":    {3, 8, false},
		"kind 4, 4 bytes":    {4, 4, false},
		"kind 4, 12 bytes":   {4, 12, false},
		"kind 3, empty":      {3, 0, false},
		"kind 4, two chunks": {4, dwcChunk + 8, false},
		"kind 0":             {0, 4, false},
		"kind 5":             {5, 4, false},
		"kind 0x101":         {0x101, 4, false},
	} {
		if got := dwcHeaderOK(tc.kind, int64(tc.total)); got != tc.ok {
			t.Errorf("%s: %v, want %v", name, got, tc.ok)
		}
	}
}

func TestRefusedDWCHeaderEndsMatch(t *testing.T) {
	good := gm(0x100b9, 1)
	for name, hdr := range map[string][]byte{
		"unknown kind":       dwcHeader(5, dwcChunk+8),
		"kind 2, two chunks": dwcHeader(2, dwcChunk+8),
		"kind 1, too long":   dwcHeader(1, 0x1001),
	} {
		t.Run(name, func(t *testing.T) {
			r := liveRelay(t)
			r.ExpectPair(100, xplay.US, 200, xplay.US)
			a, b := dialConsole(t, r.LocalAddr(), 100, 1), dialConsole(t, r.LocalAddr(), 200, 2)
			defer a.conn.Close()
			defer b.conn.Close()
			a.handshake()
			b.handshake()
			a.sendApp(good)
			if _, got := b.recvApp(); !bytes.Equal(got, good) {
				t.Fatalf("a good message arrived as %x", got)
			}
			var p *pair
			r.mu.Lock()
			for q := range r.active {
				p = q
			}
			rec := p.rec // the relay clears it soon after the end
			r.mu.Unlock()
			a.sendReliable(gt2.TypeAppReliable, hdr)
			a.sendReliable(gt2.TypeAppReliable, make([]byte, dwcChunk))
			a.sendReliable(gt2.TypeAppReliable, dwcHeader(1, uint32(len(good))))
			a.sendReliable(gt2.TypeAppReliable, good)
			b.waitFor(t, "Closed (match ended)", func(d []byte) bool {
				if bytes.Contains(d, []byte("DT")) || bytes.Contains(d, good) {
					t.Fatalf("forwarded %x", d)
				}
				return isType(gt2.TypeClosed)(d)
			})
			r.mu.Lock()
			defer r.mu.Unlock()
			if why := rec.summary(p.created).EndReason; why != "invalid_message" {
				t.Fatalf("end reason %q", why)
			}
		})
	}
}
