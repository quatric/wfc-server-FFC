package sake

import (
	"fmt"
	"strconv"
)

// Fossil Fighters: Champions (dental2ds) Team Plaza: range checks for the per-slot numbers the game uses as table
// indexes without a count check (FFC decomp SEC-172, docs/sessions/s223-wave1/WIFI/report.md). The game looks up the
// vivosaur of each team slot (rev_id_N) in its creature table and the slot's fossil (revN_after_id) in its fossil table.
// An out-of-range number in a downloaded team makes a stock DS read past those tables.
//
//	write: a negative value or one above 0xFFFF is refused (FieldTypeInvalid); the stock game never sends one. Values
//	       above the stock tables but below that are stored, so a mod that adds vivosaurs/fossils can still upload.
//	read:  a value above the stock table (or stored before this check) is sent back as "0" (empty slot / fossil 0), so a
//	       stock DS never receives one. A mod that adds vivosaurs needs dental2dsMaxVivosaurID raised on its server.
//
// Ranks (revN_rank) are not checked: the game only prints and compares them, and rule mods raise the top rank.
// Limits = stock ROM tables: creature_defs holds 211 entries (0 = empty slot), kaseki_defs 999.
const (
	dental2dsMaxVivosaurID = 210
	dental2dsMaxFossilID   = 998
	dental2dsMaxStored     = 0xFFFF
)

func intInRange(lo, hi int64) func(string) bool {
	return func(value string) bool {
		v, err := strconv.ParseInt(value, 10, 64)
		return err == nil && v >= lo && v <= hi
	}
}

func intClampFromDatabase(lo, hi int64) func(string, bool) (string, Result) {
	check := intInRange(lo, hi)
	return func(value string, isOwner bool) (string, Result) {
		if !check(value) {
			return "0", ResultSuccess
		}
		return value, ResultSuccess
	}
}

func init() {
	table, ok := TableDefinitions["dental2ds/tbl_main_na"]
	if !ok {
		return
	}
	limit := func(name string, hi int64) {
		def, exists := table.Fields[name]
		if !exists {
			panic("dental2ds range check: no field " + name)
		}
		def.IsValidFunc = intInRange(0, dental2dsMaxStored)
		def.FilterFromDatabaseFunc = intClampFromDatabase(0, hi)
		table.Fields[name] = def
	}
	for n := 1; n <= 5; n++ {
		limit(fmt.Sprintf("rev_id_%d", n), dental2dsMaxVivosaurID)
		limit(fmt.Sprintf("rev%d_after_id", n), dental2dsMaxFossilID)
	}
}
