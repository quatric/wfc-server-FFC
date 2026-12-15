package main

import (
	"net"
	"runtime"
	"testing"
	"time"
)

// TestGPCMLoginRTT: the RTT line is logged for the \login\ packet only; tcpRTT reads TCP_INFO on Linux.
func TestGPCMLoginRTT(t *testing.T) {
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go func() {
		c, err := net.Dial("tcp4", l.Addr().String())
		if err == nil {
			_, _ = c.Write([]byte("x"))
			defer c.Close()
			b := make([]byte, 1)
			_, _ = c.Read(b)
		}
	}()
	conn, err := l.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()

	srtt, _, ok := tcpRTT(conn)
	if runtime.GOOS == "linux" && (!ok || srtt <= 0) {
		t.Fatalf("tcpRTT = %v, %v", srtt, ok)
	}
	if logged, _ := logGPCMLoginRTT(conn, []byte(`\ka\\final\`)); logged {
		t.Fatal("logged for a non-login packet")
	}
	logged, bucket := logGPCMLoginRTT(conn, []byte(`\login\\challenge\abc\final\`))
	if !logged {
		t.Fatal("not logged for the login packet")
	}
	if runtime.GOOS == "linux" && bucket != "<50" { // loopback
		t.Fatal("loopback login RTT bucket", bucket)
	}
	if _, _, ok := tcpRTT(&net.UDPConn{}); ok {
		t.Fatal("tcpRTT ok on a non-TCP conn")
	}
}

// Batch 37: the login RTT is stored only as one of four buckets.
func TestRTTBucket(t *testing.T) {
	for _, c := range []struct {
		ms   int
		want string
	}{{0, "<50"}, {49, "<50"}, {50, "50-100"}, {99, "50-100"}, {100, "100-200"}, {199, "100-200"}, {200, "200+"}, {5000, "200+"}} {
		if got := rttBucket(time.Duration(c.ms) * time.Millisecond); got != c.want {
			t.Errorf("%d ms: %q, want %q", c.ms, got, c.want)
		}
	}
}
