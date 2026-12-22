package database

import (
	"testing"
	"time"

	"wwfc/common"
)

// Players of the two game versions with the same name on the same day: each friend code finds its own player, a wrong code
// still says so.
func TestRestoreSameNameOtherVersionPostgres(t *testing.T) {
	db := startRestoreTestDB(t)
	defer db.Close()
	f := &restoreTestFixture{t: t, db: &db}
	f.users = append(f.users, 7711301, 7711302, 7711303, 7711304, 7711305)
	f.clean()
	defer f.clean()
	since := time.Now().Add(-time.Hour)
	// Codes that fit only their own version (about 1 in 128 fits both).
	code := func(pid uint32, game, other string) (uint32, string) {
		for ; ; pid++ {
			c := common.CalcFriendCodeString(pid, game)
			if _, both := common.FriendCodePID(c, other); !both {
				return pid, c
			}
		}
	}
	oldJP, codeJP := code(123471301, "VDEJ", "VDEE")
	oldUS, codeUS := code(123471401, "VDEE", "VDEJ")
	oldJ2, codeJ2 := code(123471501, "VDEJ", "VDEE")

	f.user(900011301, 7711301, "VDEE1301", "Twin")
	f.user(900011302, 7711302, "VDEJ1302", "Ｔｗｉｎ")
	if r, err := db.SelfServiceRestore("Twin", since, "123456789012", ""); err != nil || r.Reason != "invalid_friend_code" {
		t.Fatalf("a wrong code: %+v %v", r, err)
	}
	if r, err := db.SelfServiceRestore("Twin", since, codeJP, ""); err != nil || !r.Success || r.OldProfileID != oldJP || r.NewProfileID != 900011302 {
		t.Fatalf("Japanese player: %+v %v", r, err)
	}
	if r, err := db.SelfServiceRestore("Twin", since, codeUS, ""); err != nil || !r.Success || r.OldProfileID != oldUS || r.NewProfileID != 900011301 {
		t.Fatalf("US player: %+v %v", r, err)
	}

	// The very same stored name in both versions.
	f.user(900011303, 7711303, "VDEE1303", "Same")
	f.user(900011304, 7711304, "VDEJ1304", "Same")
	if r, err := db.SelfServiceRestore("Same", since, codeJ2, ""); err != nil || !r.Success || r.OldProfileID != oldJ2 || r.NewProfileID != 900011304 {
		t.Fatalf("same stored name: %+v %v", r, err)
	}
}
