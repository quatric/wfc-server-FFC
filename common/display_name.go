package common

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// CleanDisplayName (batch 37, red team S4) makes a player-supplied name safe to show on the public pages and in
// webhooks: invalid UTF-8, control characters, format characters (bidi overrides and isolates such as U+202E, zero
// width characters) and U+FFFD are dropped, runs of white space become one space, and the result is cut to maxRunes.
func CleanDisplayName(s string, maxRunes int) string {
	var b strings.Builder
	n := 0
	space := false
	for _, r := range strings.ToValidUTF8(s, "") {
		switch {
		case r == utf8.RuneError || unicode.Is(unicode.Cc, r) && !unicode.IsSpace(r) || unicode.Is(unicode.Cf, r):
			continue
		case unicode.IsSpace(r):
			space = n > 0
			continue
		}
		if maxRunes > 0 && n >= maxRunes {
			break
		}
		if space {
			if maxRunes > 0 && n+1 >= maxRunes {
				break
			}
			b.WriteByte(' ')
			n++
			space = false
		}
		b.WriteRune(r)
		n++
	}
	return b.String()
}
