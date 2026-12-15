package main

import (
	"log"
	"reflect"
	"runtime"
	"runtime/debug"
	"strings"
)

// safely runs f; a panic in it is logged with its stack and the bot runs on (batch 36, red team: one bad row must not
// crash the bot, which systemd would restart into the same row again). Used by every background loop, the
// looking-to-battle timer and the background refreshes; interactions have their own recover (onInteraction).
func safely(what string, f func()) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("panic in %s (recovered, the bot runs on): %v\n%s", what, r, debug.Stack())
		}
	}()
	f()
}

// funcName: f's short name for the log ("pollBattles").
func funcName(f func()) string {
	fn := runtime.FuncForPC(reflect.ValueOf(f).Pointer())
	if fn == nil {
		return "background loop"
	}
	n := fn.Name()
	if k := strings.LastIndex(n, "."); k >= 0 {
		n = n[k+1:]
	}
	return strings.TrimSuffix(n, "-fm")
}
