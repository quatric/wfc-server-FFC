package natneg

import (
	"bytes"
	"net"
	"testing"
	"time"
	"wwfc/common"
)

// recordConn records the last datagram sendConnectRequestPacket writes, so the test can inspect which peer
// address went on the wire.
type recordConn struct{ last []byte }

func (f *recordConn) WriteTo(p []byte, _ net.Addr) (int, error) {
	f.last = append([]byte(nil), p...)
	return len(p), nil
}
func (f *recordConn) ReadFrom([]byte) (int, net.Addr, error) { return 0, nil, nil }
func (f *recordConn) Close() error                           { return nil }
func (f *recordConn) LocalAddr() net.Addr                    { return nil }
func (f *recordConn) SetDeadline(time.Time) error            { return nil }
func (f *recordConn) SetReadDeadline(time.Time) error        { return nil }
func (f *recordConn) SetWriteDeadline(time.Time) error       { return nil }

func TestConnectRequestRelaySubstitution(t *testing.T) {
	client := &NATNEGClient{ServerIP: "1.2.3.4:5000", LocalIP: "10.0.0.1:5000", Cookie: 1}
	dest := &NATNEGClient{NegotiateIP: "9.9.9.9:27901", Cookie: 2}

	clientIP := common.IPFormatBytes("1.2.3.4:5000")
	relayIP := common.IPFormatBytes("66.42.113.101:27903")

	// Relay off ("" endpoint): the packet carries the client's own public address, exactly as before.
	fc := &recordConn{}
	client.sendConnectRequestPacket(fc, dest, 3, false, "")
	if !bytes.Contains(fc.last, clientIP) {
		t.Fatal("relay off: client public address missing from NN_CONNECT")
	}
	if bytes.Contains(fc.last, relayIP) {
		t.Fatal("relay off: relay address unexpectedly present")
	}

	// Relay on: both consoles are pointed at the relay, and the client's own address does not leak.
	fc.last = nil
	client.sendConnectRequestPacket(fc, dest, 3, false, "66.42.113.101:27903")
	if !bytes.Contains(fc.last, relayIP) {
		t.Fatal("relay on: relay address missing from NN_CONNECT")
	}
	if bytes.Contains(fc.last, clientIP) {
		t.Fatal("relay on: client public address leaked instead of the relay's")
	}
}
