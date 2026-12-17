package main

import (
	"context"
	"log"
)

// Batch 17 integration glue (17a, 17b and 17c were built side by side; this joins them where they meet).
//   - The looking-for-battle board (17b) lists linked players only: an entry goes when the profile it shows is
//     unlinked (/unlink, /mod unlink-player), and the board is refreshed after /forget-me and /mod bot transfer (the
//     store hook drops the old account's entry; without a refresh its name would stay up to 30 minutes).
//   - The "Linked" role (17a) follows a /mod bot transfer at once (the old account loses it in removeMemberRoles; the
//     new one no longer waits for the 15-minute sync).

// lfbUnlinked drops user's looking-for-battle entry when the profile it shows is in gone, or when none = nothing is
// linked any more.
func (b *Bot) lfbUnlinked(ctx context.Context, user string, gone []uint32, none bool) {
	if b.store == nil {
		return // tests without a database
	}
	es, err := b.store.LFBEntries(ctx, b.now())
	if err != nil {
		log.Printf("lfb unlink %s: %v", user, err)
		return
	}
	for _, e := range es {
		if e.DiscordID != user {
			continue
		}
		drop := none
		for _, id := range gone {
			drop = drop || e.ProfileID == id
		}
		if !drop {
			continue
		}
		if n, err := b.store.RemoveLFB(ctx, user); err != nil {
			log.Printf("lfb unlink %s: %v", user, err)
		} else if n > 0 {
			b.lfbDirty()
		}
		return
	}
}

// memberGone17: after /forget-me (newID "") or a /mod bot transfer to newID, the boards and roles that follow a member.
func (b *Bot) memberGone17(ctx context.Context, newID string, moved int) {
	if newID != "" && moved > 0 {
		b.giveLinkedRole(ctx, newID) // 17a: linkedrole.go
	}
	b.lfbDirty() // 17b: the old account's entry was dropped with its other rows (store_batch17b.go)
}
