package gpcm

import (
	"strings"
	"testing"
	"wwfc/common"
)

// Match messages the server cannot relay because of QR2 state (no public address yet, the QR2 session gone, a stale
// reservation): dropped with no reply. They were ErrMessage (0x0900, fatal for the DS: 81010).
func TestMatchMessagesDroppedWithoutError(t *testing.T) {
	g, r := dentalPair(t)

	g.QR2IP = 0 // RESERVATION before the sender's QR2 public address is known
	msg := common.MatchCommandData{Version: 90, Reservation: &common.MatchCommandDataReservation{}}
	if g.mungeMatchReservation(r, &msg, 9002) {
		t.Fatal("reservation without a QR2 address relayed")
	}
	noErrorSent(t, 91, "RESERVATION without QR2 IP")

	// RESV_OK from the host when the guest's stored reservation is from another version (stale / none)
	r.Reservation = common.MatchCommandData{}
	ok := common.MatchCommandData{Version: 90, ResvOK: &common.MatchCommandDataResvOK{}}
	if g.mungeMatchReservationResult(common.MatchResvOK, r, &ok, 9002) {
		t.Fatal("stale RESV_OK relayed")
	}
	noErrorSent(t, 91, "RESV_OK version mismatch")

	// RESV_OK when one side has no QR2 address, and when qr2 refuses it (a QR2 session is gone)
	r.Reservation = common.MatchCommandData{Version: 90, Reservation: &common.MatchCommandDataReservation{}}
	r.ReservationPID = 9001
	g.QR2IP, r.QR2IP = 0x11, 0
	if g.mungeMatchReservationResult(common.MatchResvOK, r, &ok, 9002) {
		t.Fatal("RESV_OK without the guest's QR2 IP relayed")
	}
	noErrorSent(t, 91, "RESV_OK without QR2 IP")
	old := processGPResvOK
	processGPResvOK = func(int, common.MatchCommandDataReservation, common.MatchCommandDataResvOK, uint64, uint32, uint64, uint32) bool {
		return false
	}
	defer func() { processGPResvOK = old }()
	r.QR2IP = 0x22
	if g.mungeMatchReservationResult(common.MatchResvOK, r, &ok, 9002) {
		t.Fatal("refused RESV_OK relayed")
	}
	noErrorSent(t, 91, "RESV_OK refused by qr2")

	// A malformed message (only a modified client sends one) still gets the error.
	g.bestieMessage(common.GameSpyCommand{Command: "bm", CommandValue: "1", OtherValues: map[string]string{"t": "9002", "msg": "GPCM90vMAT"}})
	if sent := takeSent(91); len(sent) == 0 || !strings.Contains(sent[0], `\error\`) {
		t.Fatalf("malformed message: %q", sent)
	}
}
