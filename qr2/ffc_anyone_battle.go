package qr2

import (
	"strconv"
	"wwfc/battlebot"
	"wwfc/database"
	"wwfc/ffcmatch"
	"wwfc/ffcplay"
)

// Batch 89 (bot overhaul F1): Battle with Anyone sessions in ffc_battles. A friend battle's RESV_OK goes over GP and
// gpcm records it (ffcplay.ReservedWith); an Anyone RESV_OK goes over QR2 as a client message, here, and before batch
// 89 left no row. The row has the reservation's match type, database.MTypeAnyone (0, the "anybody" type the searchers'
// dwc_mtype = 0 query asks for); host = the side that answered RESV_OK, guest = the searcher that reserved, as in gpcm.
// A battle bot never gets a row (its RESV_OK is handled in battlebot_anyone.go and never reaches here; the check
// below keeps it so if that changes): results against a bot never count for ranked.

// anyoneReserved is ffcplay.ReservedAnyone (a test replaces it).
var anyoneReserved = ffcplay.ReservedAnyone

// noteAnyoneResvOK: sender answered receiver's RESERVATION of match type mtype with RESV_OK, and the server relayed
// it. Called with the qr2 lock held: the record (which looks up the GP sessions for the same-origin flags under the
// gpcm lock) is made on its own goroutine.
func noteAnyoneResvOK(sender, receiver *Session, mtype byte) {
	if mtype != database.MTypeAnyone || sender.Data["gamename"] != ffcmatch.GameName {
		return
	}
	host, guest := sessionProfileID(sender), sessionProfileID(receiver)
	if host == 0 || guest == 0 || host == guest || isBotPID(host) || isBotPID(guest) {
		return
	}
	go anyoneReserved(host, guest, mtype)
}

// isBotPID: a battle bot id, listed or merely in the bot range (as gpcm's friend-battle checks).
func isBotPID(pid uint32) bool {
	return battlebot.Listed(pid) || battlebot.ValidBotPID(pid)
}

// sessionProfileID: the profile of a QR2 session (its login, else its dwc_pid), 0 if unknown. Caller holds the lock.
func sessionProfileID(s *Session) uint32 {
	if s == nil {
		return 0
	}
	if s.login != nil && s.login.ProfileID != 0 {
		return s.login.ProfileID
	}
	p, err := strconv.ParseUint(s.Data["dwc_pid"], 10, 32)
	if err != nil {
		return 0
	}
	return uint32(p)
}
