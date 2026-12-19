package main

import (
	"crypto/md5"
	"encoding/binary"
	"fmt"
	"strings"
)

// Cross-region friend codes (batch 61, pulled in batch 62 because stock US vs stock JP battles crashed;
// RE-ENABLED batch 74 now the server relay transcodes those battles, so cross-region friends can add each
// other and play). A friend code is the profile id plus a check part the DS derives from the game's own code
// (VDEE = the English release, VDEJ = the Japanese one; DWC_Acc_CheckFriendKey), so each version rejects the
// other's codes as invalid. The game server keeps friends by profile id, so the same account written with the
// other version's check part is the same friend there. /code shows that second code on a small line under each
// game, so a US and JP player can add each other.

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

// otherVersionLine: the small line under a game in /code ("" when there is none).
func otherVersionLine(p Profile) string {
	other, version := otherVersionCode(p.ProfileID, p.FriendCode)
	if other == "" {
		return ""
	}
	return fmt.Sprintf("-# For players with the %s version: `%s`", version, fmtFC(other))
}
