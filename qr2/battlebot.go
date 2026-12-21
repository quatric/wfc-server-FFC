package qr2

import (
	"encoding/binary"
	"math/rand"
	"net"
	"strconv"
	"time"

	"wwfc/logging"

	"github.com/logrusorgru/aurora/v3"
)

// Batch 83: the battle bot's QR2 side (see package battlebot). The bot has no QR2 session of its own: its RESERVATION
// carries a search ID reserved here (so the host's view of its guest is a normal-looking, unique one that no real
// session will ever be given), and after the host's RESV_OK the server pushes the NATNEG cookie to the host's QR2
// session exactly as a guest's DS does (serverbrowser SendMessage -> SendClientMessage).

// botSearchIDs are search IDs reserved for bot seats, until the time each may be reused. Under mutex.
var botSearchIDs = map[uint64]time.Time{}

const botSearchIDHold = 2 * time.Hour

// botSearchIDTaken reports whether id is reserved for a bot seat. Under mutex.
func botSearchIDTaken(id uint64) bool {
	until, ok := botSearchIDs[id]
	return ok && time.Now().Before(until)
}

// ReserveBotSearchID returns a search ID no QR2 session has or will be given for a while.
func ReserveBotSearchID() uint64 {
	mutex.Lock()
	defer mutex.Unlock()
	now := time.Now()
	for id, until := range botSearchIDs {
		if now.After(until) {
			delete(botSearchIDs, id)
		}
	}
	for {
		id := uint64(rand.Int63n((1<<24)-1) + 1)
		if _, exists := sessionBySearchID[id]; !exists && !botSearchIDTaken(id) {
			botSearchIDs[id] = now.Add(botSearchIDHold)
			return id
		}
	}
}

// BotHostState describes a friend-battle host the bot may join.
type BotHostState struct {
	SearchID   uint64 // the host's QR2 search ID (where the NATNEG cookie goes)
	IP         net.IP // the host's public IP as its QR2 session sees it
	MatchType  string // dwc_mtype of the host's QR2 session ("2" = hosting a friend battle)
	Alone      bool   // no other player in the host's QR2 group
	SelfLookup bool   // the host's own server-browser lookup has been answered (else its DS answers RESV_WAIT)
	GameName   string
}

// BattleBotHost returns the state of host's QR2 session, ok=false when it has none (not hosting) or it is not
// authenticated yet.
func BattleBotHost(host uint32) (st BotHostState, ok bool) {
	mutex.Lock()
	defer mutex.Unlock()
	login := logins[host]
	if login == nil || login.session == nil || !login.session.Authenticated || !login.DeviceAuthenticated {
		return st, false
	}
	s := login.session
	st.SearchID, st.MatchType, st.GameName = s.SearchID, s.Data["dwc_mtype"], s.Data["gamename"]
	st.IP = append(net.IP(nil), s.Addr.IP...)
	st.Alone = s.groupPointer == nil || len(s.groupPointer.players) <= 1
	st.SelfLookup = s.SelfLookupDone
	return st, st.SearchID != 0
}

// PushBotNatnegCookie sends the NATNEG cookie to the host's QR2 session, as the guest's DS would after RESV_OK.
// Blocking (the client message is resent until acked); call it in its own goroutine.
func PushBotNatnegCookie(hostSearchID uint64, cookie uint32, bot uint32) {
	message := []byte{0xfd, 0xfc, 0x1e, 0x66, 0x6a, 0xb2, 0, 0, 0, 0}
	binary.BigEndian.PutUint32(message[6:10], cookie)
	logging.Notice("QR2/BATTLEBOT", "Bot", aurora.Cyan(strconv.FormatUint(uint64(bot), 10)), "sends NN cookie",
		aurora.Cyan(strconv.FormatUint(uint64(cookie), 16)))
	SendClientMessage("", hostSearchID, message)
}
