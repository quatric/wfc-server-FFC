package ffcplay

import (
	"testing"
	"time"
)

type lateStore struct {
	fakeStore
	late [][4]uint32
}

func (s *lateStore) SetBattleNatnegFailed(cookie, a, b uint32, result int, _ time.Time) (int64, error) {
	s.late = append(s.late, [4]uint32{cookie, a, b, uint32(result)})
	return 1, nil
}

// Batch 104: a failed match whose consoles hung up before the result was known is still counted as failed.
func TestLateNatnegFailure(t *testing.T) {
	st := &lateStore{}
	tr, now := newTestTracker(&st.fakeStore)
	tr.reserved(11, 12, 0)
	*now = now.Add(5 * time.Second)
	tr.closed(11)
	tr.natnegResult(0xabc, 11, 12, 2) // the battle is closed
	tr.natnegResult(0xabc, 11, 12, 1) // a success is not written late
	tr.natnegResult(0, 11, 12, 2)     // no session: nothing to find the row by
	tr.store = st
	drain(tr)
	if len(st.battles) != 1 || st.battles[0].EndReason != "disconnect" {
		t.Fatalf("%+v", st.battles)
	}
	if len(st.late) != 1 || st.late[0] != [4]uint32{0xabc, 11, 12, 2} {
		t.Fatalf("%v", st.late)
	}
}

// Batch 104 v2 (builder's review): a failure that comes after the same pair has reserved again belongs to the first
// battle, whether or not the second one's session is known yet.
func TestLateFailureLeavesNextBattle(t *testing.T) {
	for _, noted := range []bool{true, false} {
		st := &lateStore{}
		tr, now := newTestTracker(&st.fakeStore)
		tr.reserved(11, 12, 0)
		tr.natnegRelay(11, 12, 0xaaa, "relayed", "")
		*now = now.Add(5 * time.Second)
		tr.closed(11)
		tr.reserved(11, 12, 0)
		if noted {
			tr.natnegRelay(11, 12, 0xbbb, "relayed", "")
			tr.natnegResult(0xaaa, 11, 12, 1) // an old success says nothing about this one
			if tr.connectedForTest(11, 12) {
				t.Fatal("connected by the earlier session")
			}
		}
		tr.natnegResult(0xaaa, 11, 12, 2)
		tr.natnegResult(0xbbb, 11, 12, 1)
		*now = now.Add(5 * time.Minute)
		tr.closed(12)
		tr.store = st
		drain(tr)
		if len(st.battles) != 2 || st.battles[0].Connected || !st.battles[1].Connected || st.battles[1].EndReason == "natneg_failed" ||
			st.battles[1].NatnegResult == nil || *st.battles[1].NatnegResult != 1 {
			t.Fatalf("noted %v: %+v", noted, st.battles)
		}
		if len(st.late) != 1 || st.late[0] != [4]uint32{0xaaa, 11, 12, 2} { // the first row becomes natneg_failed
			t.Fatalf("noted %v: late %v", noted, st.late)
		}
	}
}

func (tr *tracker) connectedForTest(a, b uint32) bool {
	tr.mu.Lock()
	defer tr.mu.Unlock()
	_, bt := tr.findBattle(a, b)
	return bt != nil && bt.natnegOK
}

// Batch 105: in a match = the battle connected and is still open.
func TestInMatch(t *testing.T) {
	st := &fakeStore{}
	tr, _ := newTestTracker(st)
	tr.reserved(21, 22, 0)
	if tr.inMatch(21) {
		t.Fatal("not connected yet")
	}
	tr.natnegResult(0, 21, 22, 1)
	if !tr.inMatch(21) || !tr.inMatch(22) || tr.inMatch(23) {
		t.Fatal(tr.inMatch(21), tr.inMatch(22), tr.inMatch(23))
	}
	tr.closed(21)
	if tr.inMatch(22) {
		t.Fatal("still in a match")
	}
}
