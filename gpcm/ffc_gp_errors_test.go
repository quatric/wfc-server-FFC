package gpcm

import (
	"strings"
	"testing"
	"wwfc/common"
	"wwfc/database"
)

// Batch 37: the decomp of the game showed that any GP error except 0x0603, 0x0901 and 0x0B01 makes the DS drop its
// connection (61010 at login, 81010 in matchmaking, 91010 otherwise). These pin what an honest console gets in the
// cases it can reach during play.

func noErrorSent(t *testing.T, idx uint64, what string) {
	t.Helper()
	for _, p := range takeSent(idx) {
		if strings.Contains(p, `\error\`) {
			t.Fatalf("%s: error reply %q", what, p)
		}
	}
	if wasClosed(idx) {
		t.Fatalf("%s: connection closed", what)
	}
}

// \getprofile\ for a profile id with no profile here (e.g. a friend code in the roster that never existed): 0x0901
// carrying the request's \id\, never fatal, never an empty \pi\. Was 0x0A01 (fatal for the DS: 91010).
func TestGetProfileUnknownCancelsWith0901AndID(t *testing.T) {
	startFakeFrontend(t)
	old := getProfileFromDB
	getProfileFromDB = func(uint32) (database.User, bool) { return database.User{}, false }
	defer func() { getProfileFromDB = old }()
	for _, translated := range []bool{false, true} {
		const idx = 800372
		g := &GameSpySession{ConnIndex: idx, ModuleName: "test", LoggedIn: true, LoginInfoSet: translated, GameName: "dental2ds",
			User: database.User{ProfileId: 600000010, GsbrCode: "VDEEJ"}}
		takeSent(idx)
		g.getProfile(common.GameSpyCommand{Command: "getprofile", OtherValues: map[string]string{"profileid": "999100123", "id": "7", "sesskey": "1"}})
		sent := takeSent(idx)
		if len(sent) != 1 || !strings.HasPrefix(sent[0], `\error\`) || !strings.Contains(sent[0], `\err\2305\`) ||
			!strings.Contains(sent[0], `\id\7\`) || strings.Contains(sent[0], `\fatal\`) {
			t.Fatalf("translated=%v: reply %q, want a non-fatal 0x0901 error with \\id\\7", translated, sent)
		}
		if strings.Contains(g.WriteBuffer, `\pi\`) || wasClosed(idx) {
			t.Fatalf("translated=%v: pi %q or closed", translated, g.WriteBuffer)
		}
	}
}

// \addbuddy\ for a profile id that does not exist (or is offline): no reply at all, connection kept.
func TestAddBuddyUnknownProfileNoReply(t *testing.T) {
	startFakeFrontend(t)
	saved := ffcFriendSeen
	ffcFriendSeen = func(uint32, uint64, uint32) {}
	defer func() { ffcFriendSeen = saved }()
	const idx = 800373
	g := &GameSpySession{ConnIndex: idx, ModuleName: "test", LoggedIn: true, LoginInfoSet: true, GameName: "dental2ds",
		User: database.User{ProfileId: 600000011, GsbrCode: "VDEEJ"}}
	takeSent(idx)
	g.addFriend(common.GameSpyCommand{Command: "addbuddy", OtherValues: map[string]string{"newprofileid": "123456789", "reason": ""}})
	noErrorSent(t, idx, "addbuddy unknown")
	if g.WriteBuffer != "" {
		t.Fatalf("addbuddy unknown queued %q", g.WriteBuffer)
	}
}

func reservationMsg(t *testing.T) string {
	t.Helper()
	data, ok := common.EncodeMatchCommand(common.MatchReservation, common.MatchCommandData{Version: 90, Command: common.MatchReservation,
		Reservation: &common.MatchCommandDataReservation{MatchType: 2, HasPublicIP: true, PublicIP: 0x0100007f, PublicPort: 1234, IsFriend: true, LocalPlayerCount: 1}})
	if !ok {
		t.Fatal("encode")
	}
	return "GPCM90vMAT" + string(rune(common.MatchReservation)) + common.Base64DwcEncoding.EncodeToString(data)
}

// \bm\ RESERVATION to a friend who is offline: never a GP error (the old 0x0903 reply is long gone upstream); the
// server answers in the friend's name with RESV_DENY, the game's normal "host refused" path.
func TestBuddyMessageToOfflineFriendNoError(t *testing.T) {
	g, _ := dentalPair(t)
	mutex.Lock()
	delete(sessions, 9002)
	mutex.Unlock()
	g.bestieMessage(common.GameSpyCommand{Command: "bm", CommandValue: "1", OtherValues: map[string]string{"t": "9002", "msg": reservationMsg(t)}})
	noErrorSent(t, 91, "bm to an offline friend")
	if !strings.Contains(g.WriteBuffer, `\bm\1\`) || !strings.Contains(g.WriteBuffer, "GPCM90vMAT\x03") {
		t.Fatalf("no RESV_DENY queued: %q", g.WriteBuffer)
	}
}
