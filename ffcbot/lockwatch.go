package main

import (
	"log"
	"os"
	"time"
)

// lockStuckAfter: longer than anything holds b.mu (a replay: up to 2 minutes).
const lockStuckAfter = 10 * time.Minute

var lockExit = func() { os.Exit(1) } // tests replace it

// watchLock (batch 100) ends the process when b.mu can't be taken for stuckAfter; systemd starts it again. A panic while
// b.mu is held is recovered, but the lock then stays taken: the bot looked healthy while every report waited forever.
func (b *Bot) watchLock(stuckAfter time.Duration) {
	for {
		got := make(chan struct{})
		go func() {
			b.mu.Lock()
			b.mu.Unlock() //nolint:staticcheck // only to see that it can be taken
			close(got)
		}()
		select {
		case <-got:
		case <-time.After(stuckAfter):
			log.Printf("the match lock has been held for %v: restarting", stuckAfter)
			lockExit()
			return
		}
		time.Sleep(stuckAfter / 10)
	}
}
