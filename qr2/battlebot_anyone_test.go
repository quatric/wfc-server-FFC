package qr2

import (
	"encoding/binary"
	"net"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"wwfc/battlebot"
	"wwfc/common"
	"wwfc/ffcmatch"

	"github.com/linkdata/deadlock"
	"gvisor.dev/gvisor/pkg/sleep"
)

const anyoneBot = uint32(999000001)

type anyoneFixture struct {
	mu        sync.Mutex
	delivered [][]byte
	cookies   chan [2]uint64 // {host search id, cookie}
	elapsed   time.Duration
}

func anyoneSetup(t *testing.T, c ffcmatch.Config) *anyoneFixture {
	t.Helper()
	c.BattleBot, c.BattleBotProfiles = true, []uint32{anyoneBot}
	ffcmatch.SetConfigForTest(c)
	battlebot.ResetForTest()
	resetAnyoneForTest()
	f := &anyoneFixture{cookies: make(chan [2]uint64, 4)}
	sE, sR, sD, sP, sResend := anyoneSearchElapsed, anyoneReady, anyoneDeliver, anyonePushCookie, anyoneResvResend
	anyoneSearchElapsed = func(string) (time.Duration, bool) {
		f.mu.Lock()
		defer f.mu.Unlock()
		return f.elapsed, true
	}
	anyoneReady = func() string { return "" }
	anyoneDeliver = func(s *Session, msg []byte) {
		f.mu.Lock()
		f.delivered = append(f.delivered, append([]byte(nil), msg...))
		f.mu.Unlock()
	}
	anyonePushCookie = func(sid uint64, cookie uint32, bot uint32) { f.cookies <- [2]uint64{sid, uint64(cookie)} }
	anyoneResvResend = 20 * time.Millisecond
	t.Cleanup(func() {
		anyoneSearchElapsed, anyoneReady, anyoneDeliver, anyonePushCookie, anyoneResvResend = sE, sR, sD, sP, sResend
		ffcmatch.SetConfigForTest(ffcmatch.Default)
		battlebot.ResetForTest()
		resetAnyoneForTest()
		time.Sleep(50 * time.Millisecond) // reservation loops see their match ended
	})
	return f
}

func (f *anyoneFixture) sent() [][]byte {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([][]byte(nil), f.delivered...)
}

// addSearcher registers a Battle with Anyone searcher (QR2 session + login).
func addSearcher(t *testing.T, pid uint32, port int, gameCode string) *Session {
	t.Helper()
	addr := net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: port}
	s := &Session{Authenticated: true, SessionID: uint32(pid), SearchID: uint64(pid % 100000), Addr: addr,
		Data: map[string]string{"gamename": "dental2ds", "dwc_mtype": "0", "dwc_hoststate": "2", "numplayers": "1",
			"maxplayers": "2", "dwc_pid": strconv.FormatUint(uint64(pid), 10)},
		messageMutex: &deadlock.Mutex{}, messageAckWaker: &sleep.Waker{}, messageAckKey: &atomic.Uint64{}}
	login := &LoginInfo{ProfileID: pid, GameCode: gameCode, DeviceAuthenticated: true, session: s}
	s.login = login
	key := makeLookupAddr(addr.String())
	mutex.Lock()
	logins[pid], sessions[key], sessionBySearchID[s.SearchID] = login, s, s
	mutex.Unlock()
	t.Cleanup(func() {
		mutex.Lock()
		delete(logins, pid)
		delete(sessions, key)
		delete(sessionBySearchID, s.SearchID)
		mutex.Unlock()
	})
	return s
}

func waitCond(t *testing.T, cond func() bool) {
	t.Helper()
	for deadline := time.Now().Add(2 * time.Second); !cond(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("timed out")
		}
	}
}

// Off unless battle_bot_anyone is on.
func TestAnyoneOffByDefault(t *testing.T) {
	anyoneSetup(t, ffcmatch.Config{})
	addSearcher(t, 600000201, 40201, "VDEE")
	MaybeBotAnyone("600000201")
	if battlebot.ByHost(600000201) != nil {
		t.Fatal("bot joined with battle_bot_anyone off")
	}
}

// battle_bot_anyone_wait_ms: the bot joins only once the player has searched that long; with 0 (the default) at once.
func TestAnyoneWait(t *testing.T) {
	f := anyoneSetup(t, ffcmatch.Config{BattleBotAnyone: true, BattleBotAnyoneWaitMs: 15000})
	addSearcher(t, 600000202, 40202, "VDEE")
	f.elapsed = 5 * time.Second
	MaybeBotAnyone("600000202")
	if battlebot.ByHost(600000202) != nil {
		t.Fatal("bot joined before the wait")
	}
	f.mu.Lock()
	f.elapsed = 16 * time.Second
	f.mu.Unlock()
	MaybeBotAnyone("600000202")
	if m := battlebot.ByHost(600000202); m == nil || !m.Anyone {
		t.Fatal("bot did not join after the wait")
	}
}

func TestAnyoneWaitZero(t *testing.T) {
	f2 := anyoneSetup(t, ffcmatch.Config{BattleBotAnyone: true}) // wait 0
	addSearcher(t, 600000203, 40203, "VDEE")
	f2.elapsed = 0
	MaybeBotAnyone("600000203")
	if battlebot.ByHost(600000203) == nil {
		t.Fatal("wait 0: bot did not join at once")
	}
}

// Another searcher visible (a human the player could match): no bot. A restricted player or a room that is not a
// lone searcher: no bot. A Japanese searcher gets it too (batch 111), unless battle_bot_us_only.
func TestAnyoneConditions(t *testing.T) {
	anyoneSetup(t, ffcmatch.Config{BattleBotAnyone: true})
	addSearcher(t, 600000204, 40204, "VDEE")
	other := addSearcher(t, 600000205, 40205, "VDEJ")
	MaybeBotAnyone("600000204")
	if battlebot.ByHost(600000204) != nil {
		t.Fatal("bot joined while another searcher is there")
	}
	mutex.Lock()
	other.Data["dwc_mtype"] = "2" // the other player now hosts a friend battle: not a searcher
	mutex.Unlock()
	jp := addSearcher(t, 600000206, 40206, "VDEJ")
	mutex.Lock()
	jp.Data["dwc_mtype"] = "3"
	mutex.Unlock()
	MaybeBotAnyone("600000204")
	if battlebot.ByHost(600000204) == nil {
		t.Fatal("bot did not join a lone searcher")
	}

	anyoneSetup(t, ffcmatch.Config{BattleBotAnyone: true, BattleBotUSOnly: true})
	mutex.Lock()
	jp.Data["dwc_mtype"] = "0"
	s204 := logins[600000204].session
	s204.Data["dwc_mtype"] = "3"
	mutex.Unlock()
	MaybeBotAnyone("600000206")
	if battlebot.ByHost(600000206) != nil {
		t.Fatal("battle_bot_us_only: bot joined a Japanese searcher")
	}
	anyoneSetup(t, ffcmatch.Config{BattleBotAnyone: true})
	MaybeBotAnyone("600000206")
	if battlebot.ByHost(600000206) == nil {
		t.Fatal("bot did not join a Japanese searcher")
	}
	anyoneSetup(t, ffcmatch.Config{BattleBotAnyone: true})
	mutex.Lock()
	jp.Data["dwc_mtype"] = "3"
	logins[600000204].Restricted = true
	s204.Data["dwc_mtype"] = "0"
	mutex.Unlock()
	MaybeBotAnyone("600000204")
	if battlebot.ByHost(600000204) != nil {
		t.Fatal("bot joined a restricted player")
	}
	mutex.Lock()
	logins[600000204].Restricted = false
	s204.Data["dwc_hoststate"] = "3"
	mutex.Unlock()
	MaybeBotAnyone("600000204")
	if battlebot.ByHost(600000204) != nil {
		t.Fatal("bot joined a searcher that is not waiting")
	}
}

// The bot's RESERVATION is a v90 match command from its reserved search ID with match type 0 (the host's dwc_mtype);
// the host's RESV_OK to that search ID (through SendClientMessage, as a DS sends it) pushes the NATNEG cookie to
// the host, exactly as for a friend battle.
func TestAnyoneReservationAndResvOK(t *testing.T) {
	f := anyoneSetup(t, ffcmatch.Config{BattleBotAnyone: true})
	host := addSearcher(t, 600000207, 40207, "VDEE")
	MaybeBotAnyone("600000207")
	m := battlebot.ByHost(600000207)
	if m == nil {
		t.Fatal("no match")
	}
	waitCond(t, func() bool { return len(f.sent()) > 0 })
	msg := f.sent()[0]
	if msg[0] != 0xbb || binary.LittleEndian.Uint32(msg[4:]) != 90 || msg[8] != common.MatchReservation ||
		int(msg[9])+0x14 != len(msg) || binary.LittleEndian.Uint32(msg[0x10:]) != anyoneBot {
		t.Fatalf("header %x", msg[:0x14])
	}
	sid := uint64(binary.LittleEndian.Uint16(msg[0x0a:]))<<32 | uint64(binary.BigEndian.Uint32(msg[0x0c:]))
	mutex.Lock()
	reserved := botSearchIDTaken(sid)
	mutex.Unlock()
	if !reserved {
		t.Fatal("RESERVATION not from a reserved bot search ID")
	}
	d, ok := common.DecodeMatchCommand(common.MatchReservation, msg[0x14:], 90)
	if !ok || d.Reservation.MatchType != 0 || d.Reservation.IsFriend || d.Reservation.PublicIP != uint32(sid) || d.Reservation.LocalIP != 0 {
		t.Fatalf("RESERVATION %+v", d.Reservation)
	}

	// A RESV_OK from another console to the bot's search ID is dropped.
	stranger := addSearcher(t, 600000208, 40208, "VDEE")
	SendClientMessage("", sid, resvOK(t, stranger, 600000208))
	if m.State() != battlebot.Reserving {
		t.Fatal("a stranger's RESV_OK moved the match on")
	}
	// The host's RESV_OK.
	SendClientMessage("", sid, resvOK(t, host, 600000207))
	select {
	case c := <-f.cookies:
		if c[0] != host.SearchID || battlebot.ByCookie(uint32(c[1])) != m || m.State() != battlebot.Negotiating {
			t.Fatalf("cookie %v state %v", c, m.State())
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no NATNEG cookie pushed")
	}
}

// resvOK is a DS's RESV_OK client message from session s (its QR2 address in the header) for profile pid.
func resvOK(t *testing.T, s *Session, pid uint32) []byte {
	t.Helper()
	key := makeLookupAddr(s.Addr.String())
	data, ok := common.EncodeMatchCommand(common.MatchResvOK, common.MatchCommandData{Version: 90, Command: common.MatchResvOK,
		ResvOK: &common.MatchCommandDataResvOK{MaxPlayers: 2, ProfileID: pid, PublicIP: uint32(key), PublicPort: uint16(key >> 32),
			LocalPort: 2000, ReceiverNewAID: 1}})
	if !ok {
		t.Fatal("encode")
	}
	msg := []byte{0xbb, 0x49, 0xcc, 0x4d}
	msg = binary.LittleEndian.AppendUint32(msg, 90)
	msg = append(msg, common.MatchResvOK, byte(len(data)))
	msg = binary.LittleEndian.AppendUint16(msg, uint16(key>>32))
	msg = binary.BigEndian.AppendUint32(msg, uint32(key))
	msg = binary.LittleEndian.AppendUint32(msg, pid)
	return append(msg, data...)
}

// The searcher stops searching: the reservation loop ends the match and frees the seat.
func TestAnyoneSearcherLeaves(t *testing.T) {
	f := anyoneSetup(t, ffcmatch.Config{BattleBotAnyone: true})
	host := addSearcher(t, 600000209, 40209, "VDEE")
	MaybeBotAnyone("600000209")
	m := battlebot.ByHost(600000209)
	if m == nil {
		t.Fatal("no match")
	}
	waitCond(t, func() bool { return len(f.sent()) > 0 })
	mutex.Lock()
	host.Data["dwc_mtype"] = "2"
	mutex.Unlock()
	waitCond(t, func() bool { return m.Ended() && battlebot.Active() == 0 })
}
