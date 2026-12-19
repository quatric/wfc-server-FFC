package sake

import (
	"testing"
	"wwfc/database"
)

func TestDental2dsRanges(t *testing.T) {
	table := GetTable("dental2ds", "tbl_main_na")
	if table == nil {
		t.Fatal("no dental2ds table")
	}
	cases := []struct {
		field string
		value string
		ok    bool
	}{
		{"rev_id_1", "0", true}, {"rev_id_1", "210", true}, {"rev_id_1", "211", true}, {"rev_id_1", "65535", true},
		{"rev_id_1", "65536", false}, {"rev_id_5", "-1", false}, {"rev_id_3", "2147483647", false},
		{"rev2_rank", "22", true}, {"rev2_rank", "99", true},
		{"rev4_after_id", "998", true}, {"rev4_after_id", "70000", false}, {"rev4_after_id", "-2", false}, {"rev1_bp", "99999", true},
	}
	for _, c := range cases {
		got := table.CheckValidField(c.field, database.SakeField{Type: database.SakeFieldTypeInt, Value: c.value}) == ResultSuccess
		if got != c.ok {
			t.Errorf("%s=%s: valid=%v, want %v", c.field, c.value, got, c.ok)
		}
	}
	for _, c := range []struct{ field, in, out string }{
		{"rev_id_2", "5000", "0"}, {"rev_id_2", "17", "17"}, {"rev5_rank", "99", "99"}, {"rev2_after_id", "999", "0"}, {"rev2_after_id", "998", "998"}, {"rev_id_4", "211", "0"}, {"rev3_after_id", "-3", "0"}, {"rev1_bp", "5000", "5000"},
	} {
		got, res := table.FilterFieldFromDatabase(c.field, c.in, false)
		if res != ResultSuccess || got != c.out {
			t.Errorf("read %s=%s -> %s (%v), want %s", c.field, c.in, got, res, c.out)
		}
	}
}
