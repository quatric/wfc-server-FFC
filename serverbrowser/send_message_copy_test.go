package serverbrowser

import (
	"bytes"
	"testing"
	"time"
)

// Red team 2026-12-14, batch 37: the message handed to the QR2 relay goroutine must be a copy; the caller reuses
// the read buffer for the next packet.
func TestSendMessageRequestCopiesBuffer(t *testing.T) {
	got := make(chan []byte, 1)
	old := sendClientMessage
	sendClientMessage = func(_ string, _ uint64, msg []byte) { time.Sleep(20 * time.Millisecond); got <- msg }
	defer func() { sendClientMessage = old }()
	buf := []byte{0, 0, 2, 0, 0, 0, 1, 0, 1, 'h', 'e', 'l', 'l', 'o'}
	handleSendMessageRequest("t", 1, "127.0.0.1:1", buf)
	copy(buf[9:], "XXXXX") // the next packet overwrites the buffer
	if m := <-got; !bytes.Equal(m, []byte("hello")) {
		t.Fatalf("relay saw %q", m)
	}
}
