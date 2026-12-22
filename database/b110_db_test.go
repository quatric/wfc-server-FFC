package database

import (
	"testing"
	"time"

	"wwfc/common"
)

// The Japanese game stores Latin letters full-width; the restore page takes the name in either width, and a friend
// code typed with full-width digits. Another name still finds nothing.
func TestRestoreNameWidthPostgres(t *testing.T) {
	db := startRestoreTestDB(t)
	defer db.Close()
	f := &restoreTestFixture{t: t, db: &db}
	f.users = append(f.users, 7711001, 7711002)
	f.clean()
	defer f.clean()
	since := time.Now().Add(-time.Hour)

	f.user(900011001, 7711001, "VDEJ1101", "Ｔｅｓｔ")
	f.user(900011002, 7711002, "VDEE1102", "Plain")

	if r, err := db.SelfServiceRestore("Tesu", since, common.CalcFriendCodeString(123471001, "VDEJ"), ""); err != nil || r.Success || r.Reason != "no_matching_profile" {
		t.Fatalf("another name: %+v %v", r, err)
	}
	if r, err := db.SelfServiceRestore("test", since, common.CalcFriendCodeString(123471001, "VDEJ"), ""); err != nil || r.Reason != "no_matching_profile" {
		t.Fatalf("capital letters still count: %+v %v", r, err)
	}
	if r, err := db.SelfServiceRestore("Test", since, common.CalcFriendCodeString(123471001, "VDEJ"), ""); err != nil || !r.Success || r.OldProfileID != 123471001 || r.NewProfileID != 900011001 {
		t.Fatalf("half-width name for a full-width save: %+v %v", r, err)
	}
	if r, err := db.SelfServiceRestore("Ｐｌａｉｎ", since, common.CalcFriendCodeString(123471002, "VDEE"), ""); err != nil || !r.Success || r.NewProfileID != 900011002 {
		t.Fatalf("full-width name for a plain save: %+v %v", r, err)
	}
}
