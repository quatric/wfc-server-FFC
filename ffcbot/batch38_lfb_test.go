package main

import (
	"context"
	"fmt"
	"testing"
	"time"
)

// Batch 38 (owner-approved, 2026-12-15). Database tests (…Postgres) need FFCBOT_TEST_PG.

func TestBatch38LFBTierKind(t *testing.T) {
	labels := []string{"S", "A"}
	for tier, want := range map[string]string{"": "any", "A tier": "A tier", "S tier": "S tier", "Mono-fire teams": "other", "B tier": "other"} {
		if got := LFBTierKind(labels, tier); got != want {
			t.Errorf("%q: %q, want %q", tier, got, want)
		}
	}
}

func TestBatch38WaitMinutes(t *testing.T) {
	if waitMinutes(t0, t0.Add(12*time.Minute+50*time.Second)) != 12 || waitMinutes(t0, t0.Add(-time.Minute)) != 0 {
		t.Fatal("wait")
	}
}

func TestBatch38LFBEventsPostgres(t *testing.T) {
	b, fd, fs, s := dbBot(t)
	b38Clean(t, s)
	ctx := context.Background()
	b.b17.sync = true
	cfg := *b.cfg()
	cfg.TierLabels = []string{"S", "A"}
	b.cfgp.Store(&cfg)
	now := time.Now()
	b.now = func() time.Time { return now }
	p := Profile{ProfileID: 5, DiscordID: "111", Name: "Nate", FriendCode: "123456789012"}
	q := Profile{ProfileID: 6, DiscordID: "222", Name: "Tyra", FriendCode: "123456789013"}
	r := Profile{ProfileID: 7, DiscordID: "333", Name: "Rex", FriendCode: "123456789014"}
	b.lfbAdd(ctx, "111", p, "A tier")
	b.lfbAdd(ctx, "111", p, "S tier") // a change of tier: no second "joined"
	b.lfbAdd(ctx, "222", q, "Mono-fire teams")
	b.lfbAdd(ctx, "333", r, "")
	// 111 stops after 7 minutes.
	now = now.Add(7 * time.Minute)
	fs.answers["/api/ffc/bot/banned"] = answer(200, `{"banned":[]}`)
	b.onInteraction(b.s, button(testMain, member("111"), "lfb:off"))
	// 222 battles: the session started 12 minutes after joining.
	b.lfbBattle(ctx, "222", "999", now.Add(5*time.Minute), now.Add(15*time.Minute))
	// 333 runs out.
	now = now.Add(LFBFor)
	b.lfbTick()
	fd.take()
	evs := map[string][]map[string]any{}
	for _, k := range []string{EventLFBJoined, EventLFBStopped, EventLFBBattle, EventLFBExpired} {
		d, err := s.EventData(ctx, k, time.Now().Add(-time.Hour))
		if err != nil {
			t.Fatal(err)
		}
		evs[k] = d
	}
	if got := fmt.Sprint(evs); got != "map[lfb_battle:[map[wait_min:12]] lfb_expired:[map[wait_min:37]] lfb_joined:[map[tier:A tier] map[tier:other] map[tier:any]] lfb_stopped:[map[wait_min:7]]]" {
		t.Fatal(got)
	}
	noIDs(t, s, "111", "222", "333", "Mono", "123456789012")
}
