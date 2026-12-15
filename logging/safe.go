package logging

import "strconv"

// safeValueMaxRunes caps an untrusted value in a log line.
const safeValueMaxRunes = 64

// SafeValue (batch 37, red team "log injection") makes an untrusted, unauthenticated value safe to log: cut to 64
// runes, then quoted Go-style, so control characters (newlines that forge a log line, ANSI escape sequences that
// rewrite a terminal) and invalid UTF-8 appear escaped (\n, \x1b, \xff) instead of raw.
func SafeValue(s string) string {
	r := []rune(s)
	if len(r) > safeValueMaxRunes {
		return strconv.Quote(string(r[:safeValueMaxRunes])) + "...(" + strconv.Itoa(len(s)) + " bytes)"
	}
	return strconv.Quote(s)
}
