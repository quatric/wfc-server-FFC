package logging

import (
	"strconv"
	"unicode"
	"unicode/utf8"
)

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

// OneLine keeps an untrusted value readable in a log line whose format other tools parse (no quotes): cut to 64 runes,
// with every character that is not printable (line breaks, escape sequences, invalid UTF-8) shown as "?".
func OneLine(s string) string {
	r := []rune(s)
	if len(r) > safeValueMaxRunes {
		r = r[:safeValueMaxRunes]
	}
	for i, c := range r {
		if c == utf8.RuneError || !unicode.IsPrint(c) {
			r[i] = '?'
		}
	}
	return string(r)
}
