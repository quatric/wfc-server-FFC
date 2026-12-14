package nas

import (
	"crypto/rc4"
	"encoding/binary"
	"io"
	"net"
	"testing"
	"time"
)

// Red-team PoC (2026-12-14): integer overflow in consoleTLSConn.Read (nas/tls.go) crashes the whole backend
// process when DS/Wii HTTPS is enabled (enableHttpsExploitDS / enableHttpsExploitWii; both default false, and DS
// HTTPS is still an open item, so this is currently latent).
//
// recordLength is a uint16. The guard is:  if recordLength < 17 || (recordLength+5) > 0x1000 { reject }
// For recordLength in 0xFFFB..0xFFFF, (recordLength+5) is uint16 arithmetic and WRAPS to 0..4, which is <= 0x1000,
// so the oversize record passes the check. The read loop then waits for int(recordLength)+5 real bytes, after which
//
//	c.ClientCipher.XORKeyStream(buf[5:5+recordLength], ...)
//
// evaluates 5+recordLength in uint16 too: 5+0xFFFF = 4, giving buf[5:4] -> "slice bounds out of range" panic.
//
// consoleTLSConn.Read runs inside the io.Copy goroutine spawned in tlsListener.Accept (nas/listener.go), which has
// NO recover (only handleTLSHandshake does). An unrecovered panic in a goroutine terminates the process, taking NAS,
// GPCM, QR2, SAKE and the API down with it. Repeatable by any client once HTTPS is on.
//
// Run from the repo root: go test ./nas -run TestTLSRecordLengthOverflow -v
type rtPipeConn struct{ r io.Reader }

func (c rtPipeConn) Read(p []byte) (int, error)         { return c.r.Read(p) }
func (c rtPipeConn) Write(p []byte) (int, error)        { return len(p), nil }
func (c rtPipeConn) Close() error                       { return nil }
func (c rtPipeConn) LocalAddr() net.Addr                { return nil }
func (c rtPipeConn) RemoteAddr() net.Addr               { return nil }
func (c rtPipeConn) SetDeadline(t time.Time) error      { return nil }
func (c rtPipeConn) SetReadDeadline(t time.Time) error  { return nil }
func (c rtPipeConn) SetWriteDeadline(t time.Time) error { return nil }

func TestTLSRecordLengthOverflow(t *testing.T) {
	const recordLength = uint16(0xFFFF)

	// A single oversize record: type 0x17 (app data), version 03 01, length 0xFFFF, then recordLength bytes.
	hdr := []byte{0x17, 0x03, 0x01, 0, 0}
	binary.BigEndian.PutUint16(hdr[3:5], recordLength)
	payload := make([]byte, int(recordLength))
	raw := append(hdr, payload...)

	cipher, _ := rc4.NewCipher([]byte("0123456789abcdef"))
	c := &consoleTLSConn{
		Conn:         rtPipeConn{r: newChunkReader(raw)},
		ClientCipher: cipher,
		Version:      VersionTLS10,
	}

	// BEFORE THE FIX this panicked with "slice bounds out of range [5:4]" inside the io.Copy goroutine (no
	// recover), crashing the backend. WITH THE FIX the oversize record is rejected and Read returns an error.
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("consoleTLSConn.Read still panics on recordLength=0x%X: %v (the uint16 overflow is not fixed)", recordLength, r)
		}
	}()

	buf := make([]byte, 4096)
	if _, err := c.Read(buf); err == nil {
		t.Fatalf("expected an 'invalid record length' error for recordLength=0x%X, got nil", recordLength)
	} else {
		t.Logf("fix confirmed: recordLength=0x%X rejected with %q instead of panicking", recordLength, err)
	}
}

// newChunkReader returns a reader that yields b in 1024-byte chunks (matching the Read loop's readBuf size) and then
// blocks forever, so the panic (not an EOF) is what ends the call.
func newChunkReader(b []byte) io.Reader { return &chunkReader{b: b} }

type chunkReader struct {
	b   []byte
	off int
}

func (r *chunkReader) Read(p []byte) (int, error) {
	if r.off >= len(r.b) {
		// Block indefinitely; the overflow panic should fire before we ever get here.
		select {}
	}
	n := copy(p, r.b[r.off:])
	r.off += n
	return n, nil
}
