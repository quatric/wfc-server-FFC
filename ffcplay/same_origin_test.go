package ffcplay

import (
	"testing"
	"time"
	"wwfc/database"
)

// Batch 42: the same-console / same-network flags given at reservation end up on the battle row.
func TestReservedWithOriginFlags(t *testing.T) {
	st := &fakeStore{}
	tr, now := newTestTracker(st)
	tr.reservedWith(11, 12, 3, database.BattleOrigin{SameConsole: true})
	tr.natnegResult(0, 11, 12, 1)
	tr.reservedWith(21, 22, 3, database.BattleOrigin{SameNetwork: true})
	tr.natnegResult(0, 21, 22, 1)
	tr.reserved(31, 32, 3)
	tr.natnegResult(0, 31, 32, 1)
	*now = now.Add(4 * time.Hour)
	tr.tick()
	drain(tr)
	got := map[uint32][2]bool{}
	for _, b := range st.battles {
		got[b.HostPID] = [2]bool{b.SameConsole, b.SameNetwork}
	}
	if len(got) != 3 || got[11] != [2]bool{true, false} || got[21] != [2]bool{false, true} || got[31] != [2]bool{false, false} {
		t.Fatalf("%+v", got)
	}
}
