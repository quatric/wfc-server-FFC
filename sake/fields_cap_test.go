package sake

import (
	"testing"
	"wwfc/database"
)

// Red-team PoC (2026-12-14): SAKE SearchForRecords / GetSpecificRecords response amplification.
//
// fillResponseValues (sake/storage.go) emits len(records) * len(request.Fields.String) RecordValue structs with no
// cap on len(Fields.String). getInputFields caps Values.RecordFields (writes) at MaxSakeFieldsPerRecord, but the
// *search* field list request.Fields.String is never bounded. Fields like "recordid" / "ownerid" always produce a
// value for every record. With Max=0 (no limit) and a public-read table (dental2ds tbl_main_na) and empty ownerids
// (all owners), records = the whole table.
//
// The SOAP body is capped at 1 MiB (nas maxBodyBytes), which still allows ~40,000 "<string>recordid</string>"
// entries. A single valid-login-ticket request (any player; tickets are valid 48 h and reusable) then forces the
// server to build records*40000 values, marshal them to multi-hundred-MB XML, and then copy that again in
// logging.RedactSakeSecrets(string(out)) / logging.Info (the args are evaluated regardless of log level). The wwfc
// systemd unit sets no MemoryMax, so this is a host-level memory DoS, repeatable.
//
// This test shows the amplification factor directly (no DB needed: "recordid" never touches the table pointer).
// Run from the repo root: go test ./sake -run TestSakeRequestedFieldsCap -v
func TestSakeRequestedFieldsCap(t *testing.T) {
	const nRecords = 50
	const nFields = 20000 // a 1 MiB body comfortably carries ~40k; 20k keeps the test fast

	records := make([]database.SakeRecord, nRecords)
	for i := range records {
		records[i] = database.SakeRecord{RecordId: int32(i + 1), OwnerId: int32(i + 1)}
	}

	fields := make([]string, nFields)
	for i := range fields {
		fields[i] = "recordid" // always produces output; never dereferences the table
	}
	req := StorageRequestCommon{Fields: ArrayOfString{String: fields}}

	// table is nil on purpose: the "recordid" branch must not dereference it.
	//
	// BEFORE THE FIX: fillResponseValues returned ResultSuccess with nRecords*nFields (= 1,000,000) RecordValue
	// structs here, demonstrating the amplification. With the fix (cap len(Fields) at MaxSakeFieldsPerRecord) an
	// over-cap field list is refused outright, so the giant response is never built.
	resp, result := fillResponseValues("RT", 0, nil, records, req)
	if result != ResultFieldTypeInvalid {
		total := 0
		for _, a := range resp.ArrayOfRecordValue {
			total += len(a.RecordValues)
		}
		t.Fatalf("expected an over-cap field list to be refused (ResultFieldTypeInvalid); got result=%v with %d values "+
			"(%d records x %d fields) -- this is the memory-amplification bug", result, total, nRecords, nFields)
	}
	t.Logf("fix confirmed: a %d-field request (over MaxSakeFieldsPerRecord=%d) is refused before building %d values",
		nFields, MaxSakeFieldsPerRecord, nRecords*nFields)

	// A normal-sized field list still works.
	okReq := StorageRequestCommon{Fields: ArrayOfString{String: []string{"recordid", "ownerid"}}}
	resp2, result2 := fillResponseValues("RT", 0, nil, records, okReq)
	if result2 != ResultSuccess || len(resp2.ArrayOfRecordValue) != nRecords {
		t.Fatalf("a normal request must still succeed; result=%v rows=%d", result2, len(resp2.ArrayOfRecordValue))
	}
}
