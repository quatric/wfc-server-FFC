package main

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"net/http"
	"testing"
)

// closingServer answers one request per connection without "Connection: close"; a second request on it is reset,
// the way the game server's port 80 listener behaves.
func closingServer(t *testing.T) string {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				br := bufio.NewReader(c)
				req, err := http.ReadRequest(br)
				if err != nil {
					return
				}
				body := `{"profiles":[]}`
				if req.URL.Path == "/api/ffc/bot/unlink" {
					body = `{"unlinked":true}`
				}
				fmt.Fprintf(c, "HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nContent-Length: %d\r\n\r\n%s", len(body), body)
				// The next request on this connection is read and then the connection is reset, unanswered.
				if _, err := http.ReadRequest(br); err == nil {
					c.(*net.TCPConn).SetLinger(0)
				}
			}(c)
		}
	}()
	return "http://" + l.Addr().String()
}

// Batch 33: a POST right after a GET used to go out on the connection the server had just closed (connection reset).
func TestBatch33PostAfterGetOnClosingServer(t *testing.T) {
	a := NewServerAPI(closingServer(t), "k")
	ctx := context.Background()
	for i := 0; i < 20; i++ {
		if _, err := a.Profiles(ctx, "1"); err != nil {
			t.Fatal(i, err)
		}
		ok, err := a.Unlink(ctx, "1", 5, true)
		if err != nil || !ok {
			t.Fatal(i, ok, err)
		}
	}
}
