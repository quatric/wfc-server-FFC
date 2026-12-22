package relay

import (
	"bytes"
	"encoding/binary"
	"fmt"

	"wwfc/logging"
	"wwfc/relay/xplay"
)

// Batch 92: checks on every game message a console sends in a relayed match, against what a stock DS sends.
//
// ENFORCED (the match ends with invalid_message for both consoles): the framing (splitFrames), the checks of
// xplay.TranscodeMessage. An unreliable packet that is not a match command is dropped; the match goes on.
//
// LOG ONLY, everything else here: the first hit of each rule per console and match is logged and all hits are counted
// in the match record (check_hits); the message is forwarded as before. They are to be enforced only after real matches
// show no false hit. The rules were first run over the 20 relay records of 2026-12-20..22 (91 battle setups by stock
// US consoles, 2,636 moves): no hit. Not checked, because stock values vary: the FP change and the
// flag at +0x18 of 0x100c9, and the second word of 0x100b3.

// liveGameIDs are the battle message types stock consoles send (relay records; lobby, battle and post-battle).
var liveGameIDs = map[uint32]bool{
	0x100b1: true, 0x100b2: true, 0x100b3: true, 0x100b4: true, 0x100b6: true, 0x100b9: true, 0x100ba: true,
	0x100c9: true, 0x100d1: true, 0x100d7: true, 0x100e3: true, 0x100e4: true, 0x100e5: true, 0x100e6: true,
}

// fixedSizes are the body sizes (from the id on) of the types with one layout in both regions. The others' sizes are
// checked, and enforced, by xplay.TranscodeMessage.
var fixedSizes = map[uint32]int{
	0x100b1: 8, 0x100b2: 12, 0x100b3: 12, 0x100b6: 8, 0x100b9: 8, 0x100c9: 28, 0x100d7: 24, 0x100e3: 8, 0x100e4: 4,
	0x100e5: 12, 0x100e6: 4,
}

const (
	maxSpecies  = 219 // vivosaur rows are 1..219 (the tournament model's table); stock consoles so far: 6..192
	maxHitRules = 64  // distinct (console, rule, id) counters kept per match
	sideTimeout = 999 // 0x100e5's side when the round limit ended the battle (decomp)
)

// matchChecks is what the checks remember of one match. Zero values mean "not known yet".
type matchChecks struct {
	side  [2]int  // 1 + the battle side the console of leg i plays (fixed for a session)
	vivos [2]int  // 0x100d1 since the console's last 0x100ba
	noTS  [2]bool // its 0x100ba said team skills are not unlocked (+0x2c = 0)
	turn  int     // 1 + the leg whose turn it is
	host  int     // 1 + the leg that sent the last DWC kind 2
	hits  map[string]int
}

func word(b []byte, off int) uint32 {
	if off+4 > len(b) {
		return 0
	}
	return binary.LittleEndian.Uint32(b[off:])
}

// checkGameMessage runs the checks on one complete payload from leg idx. Under the relay lock.
func (p *pair) checkGameMessage(idx int, reg xplay.Region, reliable bool, payload []byte) {
	frames, verbatim, ok := splitFrames(payload, reliable)
	switch {
	case !ok && !reliable:
		p.checkHit(idx, ruleUnreliable, 0)
	case !ok:
		p.checkHit(idx, ruleFraming, 0)
	case verbatim && (payload[8] != matchCommandPoll || len(payload) != pollSize):
		p.checkHit(idx, "match_command", uint32(payload[8])) // seen while connecting, if at all
	}
	for _, f := range frames {
		if f.typ != 0 {
			if f.typ != 1 || len(f.body) != 0 { // not the game's keepalive (01 01 04 00)
				p.checkHit(idx, "frame_type", word(f.body, 0))
			}
			continue
		}
		for _, rule := range p.checks.message(idx, reg, f.body, p.bot != nil) {
			p.checkHit(idx, rule, word(f.body, 0))
		}
	}
}

// checkDWCRole (log only) notes a console that sends DWC messages of the other role: the host sends kinds 2 and 4, the
// guest kind 3. Kind 2 starts a connection, and a rematch may open one with the roles swapped, so it sets the host.
func (p *pair) checkDWCRole(idx int, kind uint16) {
	c := &p.checks
	switch {
	case kind == 2:
		c.host = 1 + idx
	case kind == 3 && c.host == 1+idx, kind == 4 && c.host != 1+idx:
		p.checkHit(idx, "dwc_role", uint32(kind))
	}
}

func (p *pair) checkHit(idx int, rule string, id uint32) {
	c := &p.checks
	key := fmt.Sprintf("leg%d %s %#x", idx, rule, id)
	if c.hits == nil {
		c.hits = map[string]int{}
	}
	n, seen := c.hits[key]
	if !seen && len(c.hits) >= maxHitRules {
		return
	}
	c.hits[key] = n + 1
	if seen {
		return
	}
	pid := p.pidA
	if idx == 1 {
		pid = p.pidB
	}
	how := "(log only)"
	switch rule {
	case ruleFixed, ruleFraming, ruleTransport:
		how = "(ends the match)"
	case ruleUnreliable:
		how = "(dropped)"
	}
	logging.Warn("RELAY", "message check:", rule, fmt.Sprintf("%#x", id), "from", pid, how)
}

// The rules that are enforced (elsewhere); the others are log only.
const (
	ruleFixed      = "fixed_word"
	ruleFraming    = "framing"
	ruleUnreliable = "unreliable"
	ruleTransport  = "transport"
)

// message returns the rules one message body (from the id on) breaks, and updates what is known of the match. withBot:
// the other side is the battle bot, whose own moves do not pass here, so the turn is not tracked.
func (c *matchChecks) message(idx int, reg xplay.Region, b []byte, withBot bool) (bad []string) {
	id := word(b, 0)
	hit := func(rule string, broken bool) {
		if broken {
			bad = append(bad, rule)
		}
	}
	if !liveGameIDs[id] {
		return []string{"unknown_type"}
	}
	if n, ok := fixedSizes[id]; ok && len(b) != n {
		return []string{"size"} // the fields below would be misread
	}
	// ownSide checks a field that names the sender's side; the first one seen fixes it for the session.
	ownSide := func(v uint32) {
		switch {
		case v > 1:
			hit("side_range", true)
		case c.side[idx] == 0 && c.side[1-idx] != int(v)+1:
			c.side[idx] = int(v) + 1
		default:
			hit("not_own_side", c.side[idx] != int(v)+1)
		}
	}
	// species reads the species of the vivosaur record (0x60 bytes US, 0x50 JP) at off.
	species := func(off int) uint32 {
		if reg == xplay.JP {
			return word(b, off+0x48) & 0xff
		}
		return word(b, off+0x58) & 0xff
	}
	switch id {
	case 0x100b1, 0x100b2, 0x100b6, 0x100b9:
		ownSide(word(b, 4))
	case 0x100b4:
		ownSide(word(b, 4))
		if n, ok := xplay.MessageSize(id, reg); ok && len(b) == n {
			rec := 0x60
			if reg == xplay.JP {
				rec = 0x50
			}
			for i := 0; i < 5; i++ {
				hit("species", species(n-(5-i)*rec) > maxSpecies) // 0: an empty slot
			}
		}
	case 0x100ba:
		if len(b) != 52 {
			break // refused by the transcoder
		}
		ownSide(word(b, 4))
		name := b[0x0c:0x24]
		end := bytes.IndexByte(name, 0)
		if end >= 0 {
			name = name[:end]
		}
		hit("name_dollar", bytes.IndexByte(name, '$') >= 0)
		hit("rank", b[0x24] < 1 || b[0x24] > 20)
		hit("flag_range", b[0x2c] > 1 || b[0x2d] > 1 || b[0x2e] > 1)
		c.vivos[idx], c.noTS[idx], c.turn = 0, b[0x2c] == 0, 0
	case 0x100d1:
		n, _ := xplay.MessageSize(id, reg)
		if len(b) != n {
			break // refused by the transcoder
		}
		ownSide(word(b, 8))
		c.vivos[idx]++
		hit("too_many_vivosaurs", c.vivos[idx] > 3)
		hit("zone", word(b, 0x0c) > 5)
		sp := species(0x10)
		hit("species", sp == 0 || sp > maxSpecies)
		hit(ruleFixed, word(b, n-4) != 0)
	case 0x100c9, 0x100d7, 0x100e4:
		if !withBot {
			hit("not_own_turn", c.turn != 0 && c.turn != idx+1)
			if c.turn == 0 || c.turn == idx+1 { // an out-of-turn message does not move the turn
				c.turn = idx + 1
				if id == 0x100e4 {
					c.turn = 2 - idx
				}
			}
		}
		if id == 0x100e4 {
			break
		}
		ownSide(word(b, 8))
		if id == 0x100c9 {
			steps := word(b, 0x14)
			hit("rotation", word(b, 0x0c) > 1 || steps < 1 || steps > 3)
			break
		}
		actor, target, slot := word(b, 0x0c), word(b, 0x10), word(b, 0x14)
		hit("actor", !combatant(actor) || c.side[idx] != 0 && int(actor>>16)+1 != c.side[idx])
		hit("target", !combatant(target))
		hit("skill_slot", slot > 4)
		hit("team_skill_locked", c.noTS[idx] && slot >= 3) // an approximation: slots 3-4 may be normal skills
	case 0x100e5:
		hit("side_range", word(b, 4) > 1 && word(b, 4) != sideTimeout)
		c.turn = 0
	case 0x100e6:
		hit("scene_from_guest", c.side[idx] == 2)
		c.turn = 0
	}
	return bad
}

// combatant: a vivosaur id is side x 0x10000 + slot 1..3.
func combatant(v uint32) bool { return v>>16 <= 1 && v&0xffff >= 1 && v&0xffff <= 3 }
