package relay

import (
	"bytes"
	"encoding/binary"
	"testing"
)

// Batch 86: with ffc_replay 1.2's own 0x100b4 body the lobby frame is that body plus a frame header, with the bot's
// name, rows and five records written on it and nothing taken from the recorded-console template.
func TestBuildLobbyTeamOnSimBody(t *testing.T) {
	sim := make([]byte, lobbyBodyLen)
	binary.LittleEndian.PutUint32(sim, idTeam)
	binary.LittleEndian.PutUint32(sim[4:], botSide)
	binary.LittleEndian.PutUint32(sim[0x1c:], 0x00050000) // rank word from the sim, kept
	var recs [5][]byte
	for i := range recs {
		recs[i] = bytes.Repeat([]byte{byte(i + 1)}, 0x60)
	}
	rows := [5]int{2, 138, 159, 33, 140}
	b := buildLobbyTeam(sim, "FFC Bot", rows, recs)
	if len(b) != 4+lobbyBodyLen || b[0] != 1 || b[1] != 0 || binary.LittleEndian.Uint16(b[2:]) != 4+lobbyBodyLen {
		t.Fatalf("frame header % x, len %d", b[:4], len(b))
	}
	tmpl := botTeam()
	if binary.LittleEndian.Uint16(tmpl[2:]) != 4+lobbyBodyLen || !bytes.Equal(b[:4], tmpl[:4]) {
		t.Fatalf("frame header % x differs from the template's % x", b[:4], tmpl[:4])
	}
	body := b[4:]
	if binary.LittleEndian.Uint32(body) != idTeam || binary.LittleEndian.Uint32(body[4:]) != botSide {
		t.Fatal("id or side changed")
	}
	if binary.LittleEndian.Uint32(body[0x1c:]) != 0x00050000 {
		t.Fatal("the sim's rank word was not kept")
	}
	if !bytes.Equal(body[0x20:0xd4], make([]byte, 0xd4-0x20)) {
		t.Fatal("template data in the header")
	}
	if binary.LittleEndian.Uint16(body[0x08:]) != 'F' {
		t.Fatal("name not written")
	}
	for i, r := range rows {
		if binary.LittleEndian.Uint16(body[0xd4+4*i:]) != 1 || int(binary.LittleEndian.Uint16(body[0xd6+4*i:])) != r {
			t.Fatalf("row %d", i)
		}
		if !bytes.Equal(body[0xf8+0x60*i:0xf8+0x60*(i+1)], recs[i]) {
			t.Fatalf("record %d", i)
		}
	}
	if !bytes.Equal(sim[0x20:0xd4], make([]byte, 0xd4-0x20)) || binary.LittleEndian.Uint16(sim[0xd4:]) != 0 {
		t.Fatal("the sim body passed in was changed")
	}
	// 1.1 (no sim body): the template path is unchanged.
	if old := buildLobbyTeam(nil, "FFC Bot", rows, recs); !bytes.Equal(old[0x24:0x28], tmpl[0x24:0x28]) {
		t.Fatal("1.1 fallback no longer uses the template header")
	}
}
