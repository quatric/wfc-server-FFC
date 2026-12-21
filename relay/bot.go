package relay

import (
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"math/rand"
	"net"
	"time"

	"wwfc/battlebot"
	"wwfc/ffcmatch"
	"wwfc/logging"
	"wwfc/relay/gt2"
	"wwfc/relay/xplay"

	"github.com/logrusorgru/aurora/v3"
)

// Batch 83: the battle bot (proof of concept). For a bot match the relay has one real console, the host (side 0,
// which connects to the relay as in every relayed match), and plays the guest (side 1) itself: instead of forwarding
// the host's messages to a second console, it hands them to this state machine, and the bot's own messages go back
// through the same GT2/DWC send path the relay uses for a forwarded message. No second console is ever dialled.
//
// The bot fields a fixed legal team (bot_templates.go) and, on each of its own command turns, ends its turn. Message
// order, from the relay records of real friend battles and the decomp (artifact 1v2ZS7HnV1vgmh9Fr8iVkq):
//
//	DWC: host kind 2 -> bot kind 3 (u32: its half round trip in ms; a small value) -> host kind 4. Then both sides
//	     send the game keepalive 01 01 04 00 about every 533 ms (the DS drops a link after 20 s with nothing received).
//	lobby: 0x100b3 (+8 rank) -> 0x100b4 team -> 0x100b1 go. The bot answers each only after the host's (decomp: a
//	     0x100b4 or 0x100b1 sent too early is lost and the DS hangs).
//	start: host 0x100e6 + 0x100ba + 3x 0x100d1 -> bot 0x100ba + 3x 0x100d1 (fresh seed) -> 0x100b6 both.
//	each command: 0x100b9 from both (the bot answers the host's); then the side whose command it is sends 0x100e3(01)
//	     and an action (0x100c9 / 0x100d7) or 0x100e4 end turn; after an 0x100e4 the other side sends 0x100e3(00).
//	     Who moves first is decided in the consoles' lockstep sim, which the bot does not run: if the host shows no
//	     sign of acting within botFirstTurnWait of the first 0x100b9, it is the bot's turn. After that, turns
//	     alternate at each 0x100e4.
//	end: 0x100e5. A give-up comes from the side that gives up only; a knockout from both (the bot echoes it).
//	after: 0x100b2 {side, u8 1 = rematch / 0 = quit}, each side once, and once more when both chose rematch; then
//	     back to 0x100b4. To quit the bot sends 0x100b2 0, then closes the GT2 connection.
//
// Anything unexpected ends the session cleanly (0x100e5 give-up during a battle, then quit; or a GT2 Close) rather
// than hang. Results against the bot never count for ranked (battlebot.Listed; the record is marked).

// Bot timing. vars so tests can shrink them.
var (
	botKeepaliveEvery = 533 * time.Millisecond // the game's own keepalive cadence (relay records)
	botKind3Ms        = uint32(16)             // the "half round trip" the bot reports in DWC kind 3
	botFirstTurnWait  = 3 * time.Second        // host shows no sign of acting after the first 0x100b9: bot's turn
	botMenuDelay      = 700 * time.Millisecond // bot's 0x100e3(01) after its command turn starts
	botEndTurnDelay   = 1800 * time.Millisecond
	botCloseDelay     = 1500 * time.Millisecond // after the bot's quit 0x100b2, before GT2 Close
	botCloseWait      = 3 * time.Second         // Close sent, Closed never came: drop the link
	botSilence        = 30 * time.Second        // nothing from the host for this long: end
	botConnectWait    = 60 * time.Second        // registered, the host never connected: end
	botMaxSession     = 90 * time.Minute
)

// Message ids the bot reads or sends (US layout; the ids are the same in both regions).
const (
	idGo        = 0x100b1
	idPost      = 0x100b2
	idReady     = 0x100b3
	idTeam      = 0x100b4
	idSideReady = 0x100b6
	idTurnReady = 0x100b9
	idSetup     = 0x100ba
	idAction2   = 0x100c9
	idVivosaur  = 0x100d1
	idAction    = 0x100d7
	idMenu      = 0x100e3
	idEndTurn   = 0x100e4
	idEnd       = 0x100e5
	idScene     = 0x100e6
	botSide     = 1
	botRank     = 0x14 // 0x100b3 +8: rank 20, the cap (decomp)
)

type botPhase int

const (
	bpHandshake botPhase = iota // GT2 up, waiting for DWC kinds 2 and 4
	bpLobby                     // 0x100b3 / 0x100b4 / 0x100b1
	bpBattle                    // from the host's 0x100ba bundle to 0x100e5
	bpPost                      // 0x100b2 exchange
	bpClosing
)

type botSend struct {
	at    time.Time
	data  []byte // one DWC kind-1 message (whole frames)
	close bool   // send a GT2 Close instead
	turn  bool   // this is the bot's end-turn message: its turn is over once sent
}

type botSession struct {
	r     *Relay
	p     *pair
	m     *battlebot.Match
	ds    *link
	rng   *rand.Rand
	phase botPhase

	connected  bool
	started    time.Time
	lastFromDS time.Time
	kaOn       bool
	nextKA     time.Time
	queue      []botSend
	maxBattles int
	battles    int

	// lobby (reset for each rematch; 0x100b3 only once per session)
	sentReady, sentTeam, sentGo, sentBundle, sentSideReady bool
	// battle
	actorKnown bool      // whose command it is, once known
	botActs    bool      // ... and it is the bot's
	decideAt   time.Time // first command of a battle: host silent until then -> bot's turn
	turnQueued bool
	gaveUp     bool
	// after the battle
	rematch, sentPost, sentPost2 bool
	closeSentAt                  time.Time
	finished                     bool
	why                          string
}

// ExpectBot registers a bot match: the host console (hostPid, at hostIP, region reg) will connect to the relay after
// NATNEG with this cookie, and the relay plays botPid against it. natneg calls this when it answers the host's INIT.
func (r *Relay) ExpectBot(cookie uint32, hostPid uint32, hostIP net.IP, reg xplay.Region, botPid uint32, m *battlebot.Match) {
	p := &pair{pidA: hostPid, pidB: botPid, regA: reg, regB: xplay.US, created: time.Now(), cookie: cookie, hasCookie: true,
		ipA: append(net.IP(nil), hostIP...)}
	p.bot = &botSession{r: r, p: p, m: m, rng: rand.New(rand.NewSource(time.Now().UnixNano())), started: time.Now(),
		maxBattles: ffcmatch.GetConfig().BattleBotBattlesPerSession()}
	r.expect(p)
}

// botPairFor finds the bot match whose host may connect from addr (a console whose connect string names the bot, or
// any id with no registered match). Under the lock.
func (r *Relay) botPairFor(addr *net.UDPAddr) *pair {
	for p := range r.active {
		if p.bot != nil && !p.bot.finished && r.mayClaim(p, p.pidA, addr) {
			return p
		}
	}
	return nil
}

// linkUp is called when the host's link is bound to the bot match (under the lock).
func (b *botSession) linkUp(l *link) {
	b.ds = l
	now := time.Now()
	b.lastFromDS = now
	if b.p.rec != nil {
		b.p.rec.linkUp(1, now) // the bot's leg is "connected" as soon as the host is
		b.p.rec.bot = b.p.pidB
	}
}

// accepted is called once the host's GT2 handshake completes (under the lock).
func (b *botSession) accepted() {
	if b.connected {
		return
	}
	b.connected = true
	b.m.Connected()
	logging.Notice("RELAY", "battle bot", aurora.Cyan(b.p.pidB), "connected with host", aurora.Cyan(b.p.pidA))
}

// receive takes one complete message from the host (under the lock).
func (b *botSession) receive(reliable bool, kind uint16, msg []byte, out *[]outPacket) {
	now := time.Now()
	b.lastFromDS = now
	if !reliable || b.finished || b.phase == bpClosing {
		return // the host's unreliable 0x83 CLIENT_AID_USAGE needs no answer (decomp)
	}
	switch kind {
	case 2: // the host's first DWC message: answer with our half round trip (resent by the DS every 6 s until answered)
		v := make([]byte, 4)
		binary.LittleEndian.PutUint32(v, botKind3Ms)
		b.sendKind(out, 3, v)
		return
	case 4: // the host's DWC go: the game layer starts
		if b.phase == bpHandshake {
			b.phase = bpLobby
		}
		if !b.kaOn {
			b.kaOn, b.nextKA = true, now.Add(botKeepaliveEvery/4)
		}
		return
	case 1:
	default:
		return
	}
	if b.phase == bpHandshake {
		b.phase = bpLobby // game data before kind 4 (not seen in records): carry on as if the handshake were done
		if !b.kaOn {
			b.kaOn, b.nextKA = true, now.Add(botKeepaliveEvery/4)
		}
	}
	reg := xplay.US
	if b.ds != nil {
		reg = b.ds.region
	}
	if _, bad := transcodeAppPayload(msg, reg, reg); bad {
		b.abort(out, "malformed game message")
		return
	}
	for _, f := range gameFrames(msg) {
		if b.finished || b.phase == bpClosing {
			return
		}
		b.game(out, f.id, f.body, now)
	}
}

type gameFrame struct {
	id   uint32
	body []byte // from the id on
}

// gameFrames splits a kind-1 message into its game frames, skipping keepalives (type 1, no body) and non-app frames.
func gameFrames(msg []byte) []gameFrame {
	var fs []gameFrame
	for i := 0; i+4 <= len(msg); {
		n := int(binary.LittleEndian.Uint16(msg[i+2:]))
		if n < 4 || i+n > len(msg) {
			break
		}
		if msg[i] == frameKindApp && n >= 8 {
			body := msg[i+4 : i+n]
			fs = append(fs, gameFrame{id: binary.LittleEndian.Uint32(body), body: body})
		}
		i += n
	}
	return fs
}

// game handles one game message from the host.
func (b *botSession) game(out *[]outPacket, id uint32, body []byte, now time.Time) {
	switch id {
	case idReady:
		if b.phase != bpLobby {
			b.abort(out, "0x100b3 outside the lobby")
			return
		}
		if !b.sentReady {
			b.sentReady = true
			b.sendGame(out, botMsg(idReady, botSide, botRank))
		}
	case idTeam:
		if b.phase != bpLobby {
			b.abort(out, "0x100b4 outside the lobby")
			return
		}
		if !b.sentTeam {
			b.sentTeam = true
			b.sendGame(out, botTeam())
		}
	case idGo:
		if b.phase != bpLobby || !b.sentTeam {
			b.abort(out, "0x100b1 before the teams")
			return
		}
		if !b.sentGo {
			b.sentGo = true
			b.sendGame(out, botMsg(idGo, botSide))
		}
	case idScene, idVivosaur:
		// the host's scene start and its battle vivosaurs: nothing to answer
	case idSetup:
		if b.phase != bpLobby || !b.sentGo {
			b.abort(out, "0x100ba before both sides said go")
			return
		}
		b.startBattle(out)
	case idSideReady:
		if b.phase != bpBattle {
			b.abort(out, "0x100b6 outside a battle")
			return
		}
		if !b.sentSideReady {
			b.sentSideReady = true
			b.sendGame(out, botMsg(idSideReady, botSide))
		}
	case idTurnReady:
		if b.phase != bpBattle {
			b.abort(out, "0x100b9 outside a battle")
			return
		}
		b.sendGame(out, botMsg(idTurnReady, botSide)) // exactly one per command (decomp: a flag, not a counter)
		switch {
		case b.actorKnown && b.botActs:
			b.queueTurn(now)
		case !b.actorKnown:
			b.decideAt = now.Add(botFirstTurnWait)
		}
	case idMenu:
		if b.phase != bpBattle {
			return // commentary flag only (decomp); harmless anywhere
		}
		if len(body) > 4 && body[4] == 1 {
			if b.actorKnown && b.botActs && !b.turnQueued {
				b.abort(out, "the host opened its menu during the bot's command")
				return
			}
			b.hostActs()
		}
	case idAction, idAction2:
		if b.phase != bpBattle {
			b.abort(out, "a battle action outside a battle")
			return
		}
		if b.actorKnown && b.botActs {
			b.abort(out, "the host acted during the bot's command")
			return
		}
		b.hostActs()
	case idEndTurn:
		if b.phase != bpBattle {
			b.abort(out, "0x100e4 outside a battle")
			return
		}
		if b.actorKnown && b.botActs {
			b.abort(out, "the host ended the bot's turn")
			return
		}
		b.sendGame(out, botMsg(idMenu, 0)) // after an 0x100e4 the other side sends 0x100e3(00)
		b.actorKnown, b.botActs, b.decideAt = true, true, time.Time{}
	case idEnd:
		if b.phase != bpBattle {
			return // a second 0x100e5 after a knockout (both send one)
		}
		b.endBattle(out, body)
	case idPost:
		b.post(out, body, now)
	default:
		noteGameID(id)
		b.abort(out, fmt.Sprintf("unexpected game message %#x", id))
	}
}

// hostActs records that the current command is the host's. A bot turn queued on a wrong first-turn guess (the host's
// sign came late) is dropped before anything of it that matters is sent.
func (b *botSession) hostActs() {
	b.actorKnown, b.botActs, b.decideAt = true, false, time.Time{}
	if b.turnQueued {
		kept := b.queue[:0]
		for _, s := range b.queue {
			if s.close {
				kept = append(kept, s)
			}
		}
		b.queue, b.turnQueued = kept, false
	}
}

// startBattle answers the host's battle start bundle with the bot's (fresh seed) and resets the battle state.
func (b *botSession) startBattle(out *[]outPacket) {
	b.phase = bpBattle
	b.battles++
	b.actorKnown, b.botActs, b.turnQueued, b.gaveUp, b.decideAt = false, false, false, false, time.Time{}
	b.sentSideReady = false
	if !b.sentBundle {
		b.sentBundle = true
		b.sendGame(out, botBundle(b.rng.Uint32()|1))
	}
	logging.Info("RELAY", "battle bot", aurora.Cyan(b.p.pidB), "battle", aurora.Cyan(b.battles), "with host", aurora.Cyan(b.p.pidA))
}

// queueTurn schedules the bot's command: open the menu, then end the turn.
func (b *botSession) queueTurn(now time.Time) {
	if b.turnQueued {
		return
	}
	b.turnQueued = true
	b.queue = append(b.queue,
		botSend{at: now.Add(botMenuDelay), data: botMsg(idMenu, 1)},
		botSend{at: now.Add(botEndTurnDelay), data: append(botMsg(idEndTurn), botMsg(idMenu, 0)...), turn: true})
}

// endBattle handles the battle's 0x100e5: body +4 winning side, +8 gave up.
func (b *botSession) endBattle(out *[]outPacket, body []byte) {
	b.phase = bpPost
	b.queue = b.queue[:0] // a queued end turn must not follow the end
	b.decideAt = time.Time{}
	if len(body) >= 12 && body[8] == 0 && !b.gaveUp {
		// Knockout: both consoles reach it in lockstep and both send 0x100e5. The bot cannot see it coming, so it echoes
		// the host's verdict. (Not yet seen in a record: every recorded battle ended in a give-up.)
		b.sendGame(out, frameBody(append([]byte(nil), body...)))
	}
	b.rematch = !b.gaveUp && b.battles < b.maxBattles
	b.sentPost, b.sentPost2 = false, false
	winner := -1
	if len(body) >= 8 {
		winner = int(binary.LittleEndian.Uint32(body[4:]))
	}
	logging.Info("RELAY", "battle bot", aurora.Cyan(b.p.pidB), "battle", aurora.Cyan(b.battles), "over: winner side", aurora.Cyan(winner))
}

// post handles the host's 0x100b2 (+4 side, +8 u8 1 = rematch, 0 = quit).
func (b *botSession) post(out *[]outPacket, body []byte, now time.Time) {
	if b.phase != bpPost {
		if b.phase == bpLobby && b.sentPost2 {
			return // the host's second 0x100b2, after the bot already went back to the lobby
		}
		b.abort(out, "0x100b2 outside the end of a battle")
		return
	}
	hostRematch := len(body) > 8 && body[8] == 1
	if !b.sentPost {
		b.sentPost = true
		b.sendGame(out, botPost(b.rematch))
	}
	switch {
	case !b.rematch:
		b.closeLater(now, "quit after "+fmt.Sprint(b.battles)+" battles")
	case !hostRematch:
		b.closeLater(now, "the host quit")
	case !b.sentPost2:
		// Both chose rematch: each side sends a second 0x100b2, then both go back to team selection.
		b.sentPost2 = true
		b.sendGame(out, botPost(true))
		b.phase = bpLobby
		b.sentTeam, b.sentGo, b.sentBundle, b.sentSideReady = false, false, false, false
	}
}

// closeLater ends the session with a GT2 Close after botCloseDelay.
func (b *botSession) closeLater(now time.Time, why string) {
	if b.phase == bpClosing {
		return
	}
	b.phase = bpClosing
	b.why = why
	b.queue = append(b.queue[:0], botSend{at: now.Add(botCloseDelay), close: true})
}

// abort ends the session cleanly after something unexpected: during a battle the bot gives up first (and then quits
// when the host answers, or closes after a while); otherwise it closes.
func (b *botSession) abort(out *[]outPacket, why string) {
	if b.finished || b.phase == bpClosing {
		return
	}
	logging.Warn("RELAY", "battle bot", aurora.Cyan(b.p.pidB), "ending the session:", why)
	now := time.Now()
	if b.phase == bpBattle && !b.gaveUp {
		b.gaveUp = true
		b.queue = b.queue[:0]
		b.sendGame(out, botGiveUp())
		b.phase = bpPost
		b.rematch = false
		b.why = why
		// If the host never answers with its 0x100b2, close anyway.
		b.queue = append(b.queue, botSend{at: now.Add(20 * time.Second), close: true})
		return
	}
	b.closeLater(now, why)
}

// tick runs the bot's timers (under the lock).
func (b *botSession) tick(out *[]outPacket, now time.Time) {
	if b.finished {
		return
	}
	if !b.connected {
		if now.Sub(b.p.created) > botConnectWait {
			b.finish("the host never connected")
		}
		return
	}
	l := b.ds
	if l == nil || l.dead {
		b.finish(b.endWhy("the host left"))
		return
	}
	if !b.closeSentAt.IsZero() {
		if now.Sub(b.closeSentAt) > botCloseWait {
			l.closedWhy(out, "bot_close")
			b.finish(b.endWhy("closed"))
		}
		return
	}
	if now.Sub(b.lastFromDS) > botSilence {
		l.sendUnreliable(out, gt2.TypeClosed, nil)
		l.closedWhy(out, "bot_silence")
		b.finish("the host went silent")
		return
	}
	if now.Sub(b.started) > botMaxSession && b.phase != bpClosing {
		b.abort(out, "session time limit")
	}
	if !b.decideAt.IsZero() && !now.Before(b.decideAt) && !b.actorKnown && b.phase == bpBattle {
		b.decideAt = time.Time{}
		b.actorKnown, b.botActs = true, true
		b.queueTurn(now)
	}
	kept := b.queue[:0]
	var due []botSend
	for _, s := range b.queue {
		if now.Before(s.at) {
			kept = append(kept, s)
		} else {
			due = append(due, s)
		}
	}
	b.queue = kept
	for _, s := range due {
		if s.close {
			b.closeSentAt = now
			l.enqueueReliable(out, gt2.TypeClose, nil)
			return
		}
		b.sendGame(out, s.data)
		if s.turn {
			b.turnQueued, b.botActs = false, false // the bot's turn is over: the next command is the host's
		}
	}
	if b.kaOn && !now.Before(b.nextKA) {
		b.sendGame(out, keepaliveMsg)
		b.nextKA = now.Add(botKeepaliveEvery)
	}
}

func (b *botSession) endWhy(def string) string {
	if b.why != "" {
		return b.why
	}
	return def
}

// finish ends the bot side of the match and frees its seat (under the lock). The relay retires the pair as usual.
func (b *botSession) finish(why string) {
	if b.finished {
		return
	}
	b.finished = true
	b.queue = nil
	b.m.End(why)
}

// sendGame sends one DWC kind-1 message (whole game frames) to the host.
func (b *botSession) sendGame(out *[]outPacket, data []byte) { b.sendKind(out, 1, data) }

func (b *botSession) sendKind(out *[]outPacket, kind uint16, data []byte) {
	l := b.ds
	if l == nil || l.dead || !l.accepted {
		return
	}
	now := time.Now()
	if rc := b.p.rec; rc != nil {
		rc.messageHeld(1, true, kind, data, now, 0) // the bot's messages are the record's leg 1
		rc.heard(1, now)
	}
	l.sendMessage(out, queuedMsg{reliable: true, kind: kind, src: xplay.US, data: append([]byte(nil), data...)})
}

// frameBody wraps a game body (from the id on) in the app frame header: [1][0][u16 len incl. header].
func frameBody(body []byte) []byte {
	out := []byte{frameKindApp, 0}
	out = binary.LittleEndian.AppendUint16(out, uint16(len(body)+4))
	return append(out, body...)
}

// botMsg builds a small game frame: the id then u32 words.
func botMsg(id uint32, words ...uint32) []byte {
	body := binary.LittleEndian.AppendUint32(nil, id)
	for _, w := range words {
		body = binary.LittleEndian.AppendUint32(body, w)
	}
	return frameBody(body)
}

// botPost is the bot's 0x100b2: its side, then a u8 1 = rematch / 0 = quit (the rest zero).
func botPost(rematch bool) []byte {
	v := uint32(0)
	if rematch {
		v = 1
	}
	return botMsg(idPost, botSide, v)
}

// botGiveUp is the bot's 0x100e5 give-up: the host's side (0) wins, +8 gave up = 1.
func botGiveUp() []byte { return botMsg(idEnd, 0, 1) }

func mustHex(s string) []byte {
	b, err := hex.DecodeString(s)
	if err != nil {
		panic(err)
	}
	return b
}

var (
	botTeamBytes   = mustHex(botTeamHex)
	botBundleBytes = mustHex(botBundleHex)
)

// botTeam is the bot's 0x100b4.
func botTeam() []byte { return append([]byte(nil), botTeamBytes...) }

// botBundle is the bot's 0x100ba + three 0x100d1 with the given seed (0x100ba body +0x08).
func botBundle(seed uint32) []byte {
	b := append([]byte(nil), botBundleBytes...)
	binary.LittleEndian.PutUint32(b[4+8:], seed)
	return b
}
