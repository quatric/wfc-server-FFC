package main

import (
	"context"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// Batch 19: the Get-started panel and the looking-for-battle board stay the last message of their channel
// (sticky.go). A fake Discord that hands out new message ids and knows each channel's last message.

type stickyDiscord struct {
	fakeDiscord
	mu         sync.Mutex
	next       int
	last       map[string]string // channel -> last message id
	routes     map[string]string // "METHOD /path" -> body
	failDelete bool              // message deletes answer 403 Missing Permissions
}

func newStickyDiscord() *stickyDiscord {
	return &stickyDiscord{next: 100, last: map[string]string{}, routes: map[string]string{}}
}

func (f *stickyDiscord) RoundTrip(r *http.Request) (*http.Response, error) {
	_, _ = f.fakeDiscord.RoundTrip(r) // recorded
	f.mu.Lock()
	defer f.mu.Unlock()
	path := strings.TrimPrefix(r.URL.Path, "/api/v9")
	parts := strings.Split(strings.Trim(path, "/"), "/")
	resp := func(code int, body string) (*http.Response, error) {
		return &http.Response{StatusCode: code, Header: http.Header{"Content-Type": {"application/json"}},
			Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
	}
	if body, ok := f.routes[r.Method+" "+path]; ok {
		return resp(200, body)
	}
	switch {
	case r.Method == "POST" && len(parts) == 3 && parts[0] == "channels" && parts[2] == "messages":
		id := strconv.Itoa(f.next)
		f.next++
		f.last[parts[1]] = id
		return resp(200, `{"id":"`+id+`","channel_id":"`+parts[1]+`"}`)
	case r.Method == "GET" && len(parts) == 2 && parts[0] == "channels":
		return resp(200, `{"id":"`+parts[1]+`","type":0,"last_message_id":"`+f.last[parts[1]]+`"}`)
	case r.Method == "DELETE" && len(parts) == 4 && parts[0] == "channels" && parts[2] == "messages":
		if f.failDelete {
			return resp(403, `{"message":"Missing Permissions","code":50013}`)
		}
		return &http.Response{StatusCode: 204, Header: http.Header{}, Body: io.NopCloser(strings.NewReader("")), Request: r}, nil
	case r.Method == "PATCH" && len(parts) == 4 && parts[0] == "channels" && parts[2] == "messages":
		return resp(200, `{"id":"`+parts[3]+`","channel_id":"`+parts[1]+`"}`)
	}
	return resp(200, `{"id":"1","channel_id":"c"}`)
}

// lastOf: the channel's last message id.
func (f *stickyDiscord) lastOf(ch string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.last[ch]
}

// memberPosts: someone else's message is now the channel's last one.
func (f *stickyDiscord) memberPosts(ch, id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.last[ch] = id
}

// stickyClock: a test clock.
type stickyClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *stickyClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *stickyClock) add(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

// stickyPanelBot: the batch 17a test bot (main server's links channel "links") with the panel in "links".
func stickyPanelBot(t *testing.T) (*Bot, *stickyDiscord, *memKV, *stickyClock) {
	t.Helper()
	b, _, fs := b17Bot(t)
	sd := newStickyDiscord()
	b.s.Client = &http.Client{Transport: sd}
	kv := &memKV{m: map[string]string{}}
	b.ux.meta = kv
	clk := &stickyClock{t: time.Date(2026, 12, 12, 20, 0, 0, 0, time.UTC)}
	b.now = clk.now
	fs.answers["/api/ffc/bot/profiles"] = answer(200, `{"profiles":[{"profile_id":5,"discord_id":"1","name":"Nate","friend_code":"123456789012"}]}`)
	if msg := b.setupPanel(b.guild(testMain), "links"); msg != "" {
		t.Fatal(msg)
	}
	if kv.m[metaPanelMsg+testMain] != "100" {
		t.Fatal(kv.m)
	}
	if c := sd.take(); strings.Contains(sentText(c), "/pins/") {
		t.Fatal("pinned", sentText(c))
	}
	return b, sd, kv, clk
}

func announce(b *Bot) {
	b.announceLink(context.Background(), LinkRequest{RequestID: 1, DiscordID: "1", GuildID: testMain, ProfileID: 5})
}

// indexOf: the position of the first call with this method and path ("" path part: any), -1 when none.
func indexOf(calls []discordCall, method, path string) int {
	for k, c := range calls {
		if c.Method == method && c.Path == "/api/v9"+path {
			return k
		}
	}
	return -1
}

// A ✅ link announcement in the panel's channel moves the panel after the quiet time: the new copy first, then the
// old one deleted; the stored id follows; no pin, no pings.
func TestStickyPanelMovesAfterLinkAnnouncement(t *testing.T) {
	b, sd, kv, clk := stickyPanelBot(t)
	announce(b)
	calls := sd.take()
	if len(callsTo(calls, "POST", "/channels/links/messages")) != 1 || !strings.Contains(sentText(calls), "linked in-game name") {
		t.Fatal(sentText(calls))
	}
	clk.add(30 * time.Second)
	b.stickyDue()
	if c := sd.take(); len(c) != 0 {
		t.Fatal("moved before the quiet time", sentText(c))
	}
	clk.add(31 * time.Second)
	b.stickyDue()
	calls = sd.take()
	post, del := indexOf(calls, "POST", "/channels/links/messages"), indexOf(calls, "DELETE", "/channels/links/messages/100")
	if post < 0 || del < 0 || post > del || indexOf(calls, "GET", "/channels/links") > post {
		t.Fatal("want GET channel, POST new panel, DELETE old:", sentText(calls))
	}
	if !strings.Contains(calls[post].Body, "ux:p:link") || !strings.Contains(calls[post].Body, `"allowed_mentions":{"parse":[],`) {
		t.Fatal(calls[post].Body)
	}
	if strings.Contains(sentText(calls), "/pins/") {
		t.Fatal("pinned", sentText(calls))
	}
	if kv.m[metaPanelMsg+testMain] != "102" || kv.m[metaStickyOld+"links"] != "" {
		t.Fatal(kv.m)
	}
	// Nothing left to do: no second move.
	clk.add(2 * time.Minute)
	b.stickyDue()
	if c := sd.take(); len(c) != 0 {
		t.Fatal(sentText(c))
	}
}

// A burst of posts (each within the quiet time of the last) makes one move, after the last post.
func TestStickyBurstMovesOnce(t *testing.T) {
	b, sd, kv, clk := stickyPanelBot(t)
	for k := 0; k < 4; k++ {
		announce(b)
		clk.add(20 * time.Second)
		b.stickyDue()
	}
	if c := callsTo(sd.take(), "DELETE", "/channels/links/messages/100"); len(c) != 0 {
		t.Fatal("moved during the burst")
	}
	clk.add(45 * time.Second) // 65 s after the last post
	b.stickyDue()
	b.stickyDue()
	calls := sd.take()
	if n := len(callsTo(calls, "POST", "/channels/links/messages")); n != 1 || len(callsTo(calls, "DELETE", "/channels/links/messages/100")) != 1 {
		t.Fatal(n, sentText(calls))
	}
	if kv.m[metaPanelMsg+testMain] != "105" {
		t.Fatal(kv.m)
	}
	// At most one move per channel per minute: a post right after the move waits for the limit too.
	announce(b)
	sd.take()
	b.stickyMark("links", clk.now().Add(-time.Hour)) // as if its quiet time were over already
	clk.add(30 * time.Second)
	b.stickyDue()
	if c := sd.take(); len(c) != 0 {
		t.Fatal("moved twice in a minute", sentText(c))
	}
	clk.add(31 * time.Second)
	b.stickyDue()
	if c := sd.take(); len(callsTo(c, "DELETE", "/channels/links/messages/105")) != 1 {
		t.Fatal(sentText(c))
	}
}

// A failed delete of the old copy: the new copy is stored (a duplicate, never nothing) and the old id is kept and
// deleted at the next move.
func TestStickyFailedDeleteKeepsStateConsistent(t *testing.T) {
	b, sd, kv, clk := stickyPanelBot(t)
	sd.failDelete = true
	announce(b)
	sd.take()
	clk.add(61 * time.Second)
	b.stickyDue()
	calls := sd.take()
	if len(callsTo(calls, "POST", "/channels/links/messages")) != 1 || len(callsTo(calls, "DELETE", "/channels/links/messages/100")) != 1 {
		t.Fatal(sentText(calls))
	}
	if kv.m[metaPanelMsg+testMain] != "102" || kv.m[metaStickyOld+"links"] != "100" {
		t.Fatal(kv.m)
	}
	// The deleted-panel check sees the stored (new) panel: nothing posted.
	b.checkPanel(context.Background())
	if c := callsTo(sd.take(), "POST", "/channels/links/messages"); len(c) != 0 {
		t.Fatal("posted again")
	}
	// The next move deletes both old copies.
	sd.failDelete = false
	announce(b)
	clk.add(61 * time.Second)
	b.stickyDue()
	calls = sd.take()
	if len(callsTo(calls, "DELETE", "/channels/links/messages/100")) != 1 || len(callsTo(calls, "DELETE", "/channels/links/messages/102")) != 1 {
		t.Fatal(sentText(calls))
	}
	if kv.m[metaPanelMsg+testMain] != "104" || kv.m[metaStickyOld+"links"] != "" {
		t.Fatal(kv.m)
	}
}

// On start: a panel that isn't the channel's last message (a member posted below it) is moved once; one that is
// last stays; a move within the last minute (before the restart) is waited for.
func TestStickyStartupCheck(t *testing.T) {
	b, sd, kv, clk := stickyPanelBot(t)
	b.stickyLoop() // the panel is last
	calls := sd.take()
	if len(callsTo(calls, "GET", "/channels/links")) != 1 || len(callsTo(calls, "POST", "/channels/links/messages")) != 0 ||
		len(callsTo(calls, "DELETE", "/channels/links/messages/100")) != 0 {
		t.Fatal(sentText(calls))
	}
	b.stickyLoop()
	if c := sd.take(); len(c) != 0 {
		t.Fatal("checked twice", sentText(c))
	}

	// A restart with a member's message below the panel.
	b.sticky = stickyState{}
	sd.memberPosts("links", "999")
	b.stickyLoop()
	calls = sd.take()
	post, del := indexOf(calls, "POST", "/channels/links/messages"), indexOf(calls, "DELETE", "/channels/links/messages/100")
	if post < 0 || del < 0 || post > del {
		t.Fatal(sentText(calls))
	}
	if kv.m[metaPanelMsg+testMain] != "101" {
		t.Fatal(kv.m)
	}

	// A restart 10 s after that move, with another member message: moved once the minute is over.
	clk.add(10 * time.Second)
	b.sticky = stickyState{}
	sd.memberPosts("links", "1000")
	b.stickyLoop()
	if c := sd.take(); len(c) != 0 {
		t.Fatal("moved twice in a minute", sentText(c))
	}
	clk.add(51 * time.Second)
	b.stickyLoop()
	if c := sd.take(); len(callsTo(c, "DELETE", "/channels/links/messages/101")) != 1 {
		t.Fatal(sentText(c))
	}
}

// A bot post whose message is gone again (a public answer deleted, say) while the panel is still last: no move.
func TestStickyNoMoveWhenAlreadyLast(t *testing.T) {
	b, sd, kv, clk := stickyPanelBot(t)
	b.stickyPosted("links")
	clk.add(61 * time.Second)
	b.stickyDue()
	calls := sd.take()
	if len(callsTo(calls, "GET", "/channels/links")) != 1 || len(callsTo(calls, "POST", "/channels/links/messages")) != 0 ||
		len(calls) != 1 {
		t.Fatal(sentText(calls))
	}
	if kv.m[metaPanelMsg+testMain] != "100" || kv.m[metaStickyMoved+"links"] != "" {
		t.Fatal(kv.m)
	}
	// A post in another channel doesn't concern the panel.
	b.stickyPosted("battles")
	clk.add(61 * time.Second)
	b.stickyDue()
	if c := sd.take(); len(c) != 0 {
		t.Fatal(sentText(c))
	}
}
