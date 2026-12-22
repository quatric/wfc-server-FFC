package main

import (
	"errors"
	"sync/atomic"
	"testing"
)

// Batch 103: the frontend ends with a backend that ended by itself, not with one it stopped, also when the next one runs.
func TestBackendExit(t *testing.T) {
	old := backendStopping.Load()
	t.Cleanup(func() { backendStopping.Store(old) })
	exits := 0
	exit := func(code int) {
		if code != 1 {
			t.Fatal(code)
		}
		exits++
	}
	first, second := new(atomic.Bool), new(atomic.Bool)
	backendStopping.Store(first)
	stopBackendOnPurpose()
	backendStopping.Store(second) // a reload: the new one runs before the old one is gone
	backendExit(first, errors.New("ended"), exit)
	if exits != 0 {
		t.Fatal("ended for a reload")
	}
	backendExit(second, errors.New("crashed"), exit)
	if exits != 1 {
		t.Fatal("a crash went unnoticed")
	}
}
