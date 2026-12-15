package gpcm

import (
	"testing"
	"wwfc/common"
)

// \authadd\ for a profile that is not (or no longer) an authorized friend: no reply. Was 0x0701 (fatal: 91010).
func TestAuthAddFromNonFriendNoReply(t *testing.T) {
	g, _ := dentalPair(t)
	g.authAddFriend(common.GameSpyCommand{Command: "authadd", OtherValues: map[string]string{"fromprofileid": "600000999", "sig": "x"}})
	noErrorSent(t, 91, "authadd from a non-friend")
}
