package main

import (
	"crypto/md5"
	"encoding/binary"
	"fmt"
	"strings"

	"github.com/bwmarrin/discordgo"
)

// Cross-region friend codes (batch 61, pulled in batch 62 because stock US vs stock JP battles crashed;
// RE-ENABLED batch 74 now the server relay transcodes those battles). A friend code is the profile id plus a
// check part the DS derives from the game's own code (VDEE = the English release, VDEJ = the Japanese one;
// DWC_Acc_CheckFriendKey), so each version rejects the other's codes as invalid. Friending is mutual and each
// side's game checks the code with its OWN version's rules, so to be friends across versions each player hands
// the other a code in the OTHER version's format: a US player gives a JP friend a JP-format code, and a JP
// player gives a US friend a US-format code. The game server keeps friends by profile id, so the same account
// with the other version's check part is the same friend there. /crosscode shows that other-version code, but
// only while the server relay is on (otherwise the battle would connect direct and crash — the batch 62
// reason), so nobody is handed a code they can't actually use.

const (
	gameEnglish  = "VDEE"
	gameJapanese = "VDEJ"
)

// friendCodeFor: the 12-digit friend code of pid as a game with code gameID shows it (DS: the MD5 friend key).
func friendCodeFor(pid uint32, gameID string) string {
	if pid == 0 || len(gameID) != 4 {
		return ""
	}
	buf := make([]byte, 8)
	binary.LittleEndian.PutUint32(buf, pid)
	buf[4], buf[5], buf[6], buf[7] = gameID[3], gameID[2], gameID[1], gameID[0]
	sum := md5.Sum(buf)
	return fmt.Sprintf("%012d", uint64(pid)|(uint64(sum[0]&0xfe)<<31))
}

// otherVersionCode: for a profile whose own friend code is code, the code a player of the other version adds,
// and that version's name ("", "" when the code matches neither version, e.g. an unexpected game).
func otherVersionCode(pid uint32, code string) (other, version string) {
	own := strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, code)
	switch own {
	case friendCodeFor(pid, gameEnglish):
		return friendCodeFor(pid, gameJapanese), "Japanese"
	case friendCodeFor(pid, gameJapanese):
		return friendCodeFor(pid, gameEnglish), "English"
	}
	return "", ""
}

// CrossCodeText renders /crosscode: each linked game's friend code in the OTHER version's format, labelled by
// which version's friends it is for. Works both ways (a US player sees a Japanese-version code; a JP player
// sees an English-version code).
func CrossCodeText(ps []Profile) (string, bool) {
	if len(ps) == 0 {
		return "No game linked yet. Use `/link` with your friend code first.", false
	}
	var lines []string
	for _, p := range ps {
		other, version := otherVersionCode(p.ProfileID, p.FriendCode)
		if other == "" {
			continue
		}
		lines = append(lines, fmt.Sprintf("**%s** — give this to %s-version friends: `%s`", escapeName(p.Name), version, fmtFC(other)))
	}
	if len(lines) == 0 {
		return "No cross-region code is available for your game(s).", false
	}
	return strings.Join(lines, "\n") + "\n-# Your friend adds this; they give you theirs the same way. You battle through the server.", true
}

// cmdCrossCode answers /crosscode. It refuses while the server relay is off, so cross-region friends are never
// handed a code that would make their battle connect direct and crash.
func (b *Bot) cmdCrossCode(i *discordgo.InteractionCreate) {
	user := i.Member.User.ID
	b.defer_(i, false)
	ctx, cancel := b.ctx()
	defer cancel()
	on, err := b.api.CrossRegionOn(ctx)
	if err != nil {
		b.replyPrivateAfterPublicDefer(i, "The game server didn't answer. Try again in a minute.")
		return
	}
	if !on {
		b.replyPrivateAfterPublicDefer(i, "Cross-region play isn't switched on yet. Once it is, this will show the friend code to give players on the other game version.")
		return
	}
	ps, err := b.api.Profiles(ctx, user)
	if err != nil {
		b.replyPrivateAfterPublicDefer(i, "The game server didn't answer. Try again in a minute.")
		return
	}
	text, ok := CrossCodeText(ps)
	if !ok {
		b.replyPrivateAfterPublicDefer(i, text)
		return
	}
	b.editReply(i, text)
}
