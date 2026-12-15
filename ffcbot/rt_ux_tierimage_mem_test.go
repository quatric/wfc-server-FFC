package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// cdnDiscord answers every Discord call with 200 and throws the body away (so the test itself holds no copy); an
// answer that carried a file (over 1 MB) returns the attachment's CDN URL, as Discord does. failURL: an answer that
// only embeds the URL fails (as if the URL had gone bad).
type cdnDiscord struct {
	files   atomic.Int64
	byURL   atomic.Int64
	failURL atomic.Bool
	ex      string
}

func (d *cdnDiscord) RoundTrip(r *http.Request) (*http.Response, error) {
	var n int64
	var head []byte
	if r.Body != nil {
		head = make([]byte, 4096)
		k, _ := io.ReadFull(r.Body, head)
		head = head[:k]
		m, _ := io.Copy(io.Discard, r.Body)
		n = int64(k) + m
	}
	body := `{"id":"1","channel_id":"c"}`
	switch {
	case n > 1<<20:
		d.files.Add(1)
		body = fmt.Sprintf(`{"id":"1","channel_id":"c","attachments":[{"id":"a%d","filename":"tierlist.png","url":"https://cdn.discordapp.com/attachments/9/%d/tierlist.png?ex=%s&is=0&hm=ab"}]}`,
			d.files.Load(), d.files.Load(), d.ex)
	case r.Method == "PATCH" && strings.Contains(string(head), "cdn.discordapp.com/attachments/9/"):
		d.byURL.Add(1)
		if d.failURL.Load() {
			return &http.Response{StatusCode: 400, Header: http.Header{"Content-Type": {"application/json"}},
				Body: io.NopCloser(strings.NewReader(`{"message":"Invalid Form Body","code":50035}`)), Request: r}, nil
		}
	}
	return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}},
		Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
}

// Red team (UX): /tierlist is public, its cooldown is per user, and every call read the whole stored image from
// Postgres and built the whole multipart body in memory. With an 8 MB image (the allowed maximum) a handful of
// members running /tierlist at once pushed the heap far past the service's MemoryMax=64M. Batch 36: the image is
// uploaded once (one upload at a time) and later answers use its CDN URL; a new image, or a URL that fails,
// uploads again.
func TestRTUXTierListImageMemoryPostgres(t *testing.T) {
	url := os.Getenv("FFCBOT_TEST_PG")
	if url == "" {
		t.Skip("FFCBOT_TEST_PG not set")
	}
	ctx := context.Background()
	s, err := OpenStore(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	del := func() {
		_, _ = s.pool.Exec(context.Background(), "DELETE FROM tier_list_image")
		_ = s.SetMeta(context.Background(), metaTierImageURL, "")
	}
	del()
	t.Cleanup(del)

	setImage := func(at time.Time) {
		data := make([]byte, tierImageMax) // exactly 8 MB, a PNG by its header
		copy(data, "\x89PNG\r\n\x1a\n")
		for k := 8; k < len(data); k++ {
			data[k] = byte(k * 7)
		}
		if err := s.SetTierImage(ctx, TierImage{ContentType: "image/png", Data: data, UploadedBy: testMod, UploadedAt: at}); err != nil {
			t.Fatal(err)
		}
	}
	setImage(time.Now().Add(-time.Hour))

	b, _, _ := restoreTestBot(t)
	b.store = s
	dd := &cdnDiscord{ex: fmt.Sprintf("%x", time.Now().Add(24*time.Hour).Unix())}
	b.s.Client = &http.Client{Transport: dd}

	run := func(users int, tag string) {
		var wg sync.WaitGroup
		for u := 0; u < users; u++ {
			wg.Add(1)
			go func(u int) {
				defer wg.Done()
				i := slash(testMain, member(fmt.Sprintf("9999%d%d", int(tag[0]), u)), "tierlist")
				i.ID = fmt.Sprintf("rt%s%d", tag, u)
				b.onInteraction(b.s, i)
			}(u)
		}
		wg.Wait()
	}

	const users = 6
	runtime.GC()
	var base runtime.MemStats
	runtime.ReadMemStats(&base)
	var peak atomic.Uint64
	stop := make(chan struct{})
	sampled := make(chan struct{})
	go func() {
		defer close(sampled)
		var ms runtime.MemStats
		for {
			select {
			case <-stop:
				return
			default:
			}
			runtime.ReadMemStats(&ms)
			if ms.HeapInuse > peak.Load() {
				peak.Store(ms.HeapInuse)
			}
			time.Sleep(time.Millisecond)
		}
	}()
	run(users, "a")
	close(stop)
	<-sampled
	grow := int64(peak.Load()) - int64(base.HeapInuse)
	t.Logf("uploads: %d, answers by URL: %d; peak heap growth with %d concurrent users: %d MB", dd.files.Load(), dd.byURL.Load(), users, grow>>20)
	if dd.files.Load() != 1 || dd.byURL.Load() != users-1 {
		t.Fatalf("expected 1 upload and %d answers by URL, got %d and %d", users-1, dd.files.Load(), dd.byURL.Load())
	}
	// The race detector's shadow memory inflates the heap (32 MB here becomes about 40 MB), so the bound only holds
	// in a normal build.
	if !raceBuild && grow > 40<<20 {
		t.Errorf("%d members running /tierlist at once grow the heap by %d MB (MemoryMax is 64 MB for the whole process)", users, grow>>20)
	}
	// Later calls: no upload.
	run(3, "b")
	if dd.files.Load() != 1 {
		t.Fatal("uploaded again", dd.files.Load())
	}
	// The URL fails: uploaded again, once; the new URL is kept.
	dd.failURL.Store(true)
	run(1, "c")
	dd.failURL.Store(false)
	if dd.files.Load() != 2 {
		t.Fatal("no re-upload after the URL failed", dd.files.Load())
	}
	if v, _ := s.Meta(ctx, metaTierImageURL); !strings.Contains(v, "/9/2/tierlist.png") {
		t.Fatal(v)
	}
	// A new image: uploaded again.
	setImage(time.Now())
	run(2, "d")
	if dd.files.Load() != 3 {
		t.Fatal("a new image wasn't uploaded", dd.files.Load())
	}
}

// Batch 36: the stored URL is used only for the same image and while it doesn't expire soon.
func TestTierURLUsable(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	u := fmt.Sprintf("https://cdn.discordapp.com/attachments/9/1/tierlist.png?ex=%x&is=0&hm=ab", now.Add(10*time.Hour).Unix())
	if got, ok := TierURLUsable("v1|"+u, "v1", now); !ok || got != u {
		t.Fatal("usable")
	}
	for _, c := range []struct{ stored, v string }{{"v1|" + u, "v2"}, {"", "v1"}, {"v1|https://evil.example/x.png", "v1"},
		{"v1|https://cdn.discordapp.com/attachments/9/1/t.png?ex=zz", "v1"}} {
		if _, ok := TierURLUsable(c.stored, c.v, now); ok {
			t.Fatal(c)
		}
	}
	if _, ok := TierURLUsable("v1|"+u, "v1", now.Add(9*time.Hour)); ok {
		t.Fatal("expires within the margin")
	}
	if _, ok := TierURLUsable("v1|https://cdn.discordapp.com/attachments/9/1/t.png", "v1", now); !ok {
		t.Fatal("no expiry known")
	}
}
