package gpcm

import "testing"

func TestLoginProfileIDIgnoredForDS(t *testing.T) {
	ds, wii := &GameSpySession{ModuleName: "TEST", UnitCode: UnitCodeDS}, &GameSpySession{ModuleName: "TEST", UnitCode: UnitCodeWii}
	for _, tc := range []struct {
		g         *GameSpySession
		asks, got uint32
	}{{ds, 222333444, 0}, {ds, 0, 0}, {wii, 222333444, 222333444}} {
		if got := tc.g.allowedLoginProfileID(tc.asks); got != tc.got {
			t.Errorf("unit %d asks %d: %d, want %d", tc.g.UnitCode, tc.asks, got, tc.got)
		}
	}
}
