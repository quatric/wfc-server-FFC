package api

import (
	"math"
	"testing"
	"time"
)

func TestBanMinutes(t *testing.T) {
	const most = 100 * 365 * 24 * 60
	for _, tc := range []struct{ d, h, m, want uint64 }{{0, 0, 0, 0}, {1, 2, 3, 1563}, {106752, 0, 0, most}, {math.MaxUint64, 1, 1, most}, {0, math.MaxUint64, 0, most}, {36500, 1, 0, most}} {
		got := banMinutes(tc.d, tc.h, tc.m)
		if got != tc.want || time.Duration(got)*time.Minute < 0 {
			t.Errorf("%+v: %d", tc, got)
		}
	}
}
