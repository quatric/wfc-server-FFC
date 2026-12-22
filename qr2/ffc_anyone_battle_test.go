package qr2

import (
	"testing"
	"time"
	"wwfc/database"
	"wwfc/ffcmatch"
)

// Batch 89: an FFC Battle with Anyone RESV_OK relayed over QR2 is recorded (host = RESV_OK sender, guest = the
// reserving searcher, match type 0); friend match types, other games and battle bots are not.
func TestNoteAnyoneResvOK(t *testing.T) {
	type call struct {
		host, guest uint32
		mtype       byte
	}
	got := make(chan call, 8)
	saved := anyoneReserved
	anyoneReserved = func(h, g uint32, m byte) { got <- call{h, g, m} }
	t.Cleanup(func() { anyoneReserved = saved })

	sess := func(game string, pid uint32, viaLogin bool) *Session {
		s := &Session{Data: map[string]string{"gamename": game}}
		if viaLogin {
			s.login = &LoginInfo{ProfileID: pid}
		} else {
			s.Data["dwc_pid"] = "600000205"
		}
		return s
	}
	host, guest := sess(ffcmatch.GameName, 600000204, true), sess(ffcmatch.GameName, 0, false)
	noteAnyoneResvOK(host, guest, database.MTypeAnyone)
	select {
	case c := <-got:
		if c != (call{600000204, 600000205, database.MTypeAnyone}) {
			t.Fatal(c)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("not recorded")
	}

	noteAnyoneResvOK(host, guest, 3)                                                                               // friend type: gpcm records those
	noteAnyoneResvOK(sess("mariokartwii", 600000204, true), guest, database.MTypeAnyone)                           // not FFC
	noteAnyoneResvOK(host, sess(ffcmatch.GameName, 999000001, true), database.MTypeAnyone)                         // battle bot range
	noteAnyoneResvOK(sess(ffcmatch.GameName, 999000500, true), guest, database.MTypeAnyone)                        // battle bot range
	noteAnyoneResvOK(host, sess(ffcmatch.GameName, 600000204, true), database.MTypeAnyone)                         // same profile
	noteAnyoneResvOK(host, &Session{Data: map[string]string{"gamename": ffcmatch.GameName}}, database.MTypeAnyone) // unknown guest
	select {
	case c := <-got:
		t.Fatal("recorded:", c)
	case <-time.After(100 * time.Millisecond):
	}
}
