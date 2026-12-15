package main

import "strings"

// Emoji policy (owner, 2026-12-14): "No emojis, they are cringe. Use only in game elements". The bot's text has no
// Unicode emoji; the only pictures are the game's own icons (vivo_emoji.go, through VivoIcons.Icon with its plain-word
// fallback). emoji_policy_test.go scans every string literal of the bot for the runes below.
//
// Kept on purpose (punctuation and plain symbols, not emoji): · — – → ↑ ↓ ↳ • « » … ≈ − ± ★ ☆, the plain check
// mark ✓ (U+2713 only, owner 2026-12-15), the box-drawing and block characters (━ ▰ ▱ ▾), and ◀ ▶ alone (the pager
// buttons) — never followed by U+FE0F, which is itself an emoji rune here.

// isEmojiRune: r is a Unicode emoji (or an emoji-only modifier: the variation selector U+FE0F, the keycap U+20E3,
// the zero-width joiner, the tag characters). Covers the pictographs, emoticons, transport and map symbols,
// regional-indicator flags, skin tones, the misc. symbols and dingbats (✅ ❌ ⚠ ✔ ✖ ⚔ ⚖ ...), clocks and
// hourglasses, and the arrow and square symbols that have an emoji form.
func isEmojiRune(r rune) bool {
	switch {
	case r >= 0x1F000 && r <= 0x1FAFF: // pictographs, emoticons, flags (regional indicators), skin tones, ...
		return true
	case r >= 0x2600 && r <= 0x27BF: // misc. symbols and dingbats
		// ★ ☆ are plain symbols; ✓ (U+2713, the plain check mark) is allowed by the owner (2026-12-15), only that
		// code point: ✔ ✅ ☑ stay emoji.
		return r != 0x2605 && r != 0x2606 && r != 0x2713
	case r == 0xFE0F, r == 0x20E3, r == 0x200D, r >= 0xE0020 && r <= 0xE007F: // emoji presentation, keycap, ZWJ, tags
		return true
	case r == 0x203C, r == 0x2049, r == 0x2139, // ‼ ⁉ ℹ
		r >= 0x2194 && r <= 0x2199, r == 0x21A9, r == 0x21AA, // ↔ ↕ ↖ ... ↩ ↪
		r == 0x231A, r == 0x231B, r == 0x2328, r == 0x23CF, // ⌚ ⌛ ⌨ ⏏
		r >= 0x23E9 && r <= 0x23F3, r >= 0x23F8 && r <= 0x23FA, // ⏩ ... ⏰ ⏱ ⏲ ⏳ ⏸ ⏹ ⏺
		r == 0x24C2, r == 0x25AA, r == 0x25AB, r >= 0x25FB && r <= 0x25FE, // Ⓜ ▪ ▫ ◻ ◼ ◽ ◾
		r == 0x2934, r == 0x2935, r >= 0x2B05 && r <= 0x2B07, r == 0x2B1B, r == 0x2B1C, // ⤴ ⤵ ⬅ ⬆ ⬇ ⬛ ⬜
		r == 0x2B50, r == 0x2B55, r == 0x3030, r == 0x303D, r == 0x3297, r == 0x3299: // ⭐ ⭕ 〰 〽 ㊗ ㊙
		return true
	}
	return false
}

// hasEmoji: s carries at least one emoji rune.
func hasEmoji(s string) bool { return strings.IndexFunc(s, isEmojiRune) >= 0 }

// stripEmoji: s without its emoji runes, spaces around them collapsed and trimmed ("Linked ✅" -> "Linked").
func stripEmoji(s string) string {
	if !hasEmoji(s) {
		return s
	}
	return strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if isEmojiRune(r) {
			return ' '
		}
		return r
	}, s)), " ")
}
