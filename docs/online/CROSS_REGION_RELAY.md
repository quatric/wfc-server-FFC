# Cross-region battle: server relay + team-packet transcode (design)

Status: design, 2026-12-18. For ops / `wfc-server-FFC`. No console is patched; nothing is
delivered to any DS. This replaces the earlier connect-time-patch idea entirely.

## Problem
JP (VDEJ) and US (VDEE) consoles connect to the same replacement server fine (DNS; the ROM
is unchanged — `docs/guides/wifi.md`). But an online battle runs **console-to-console** after
the server introduces the players, and at battle start each side sends the other its team
(message id **0x100b4**, see `XPLAY_TEAM_PACKET_0x100b4.md`). US and JP lay that packet out
differently, so a JP console that receives a US-format team misreads it and crashes at battle
start (and vice-versa). The server is not in the P2P data path, so today it cannot help.

## Approach
For a cross-region pairing only, the server does **not** hand the two consoles each other's
address. It gives each console the **relay's** own IP:port as "the peer", terminates a GT2
link with each side independently, and forwards battle traffic between them — **transcoding
the 0x100b4 team packet** US↔JP and passing every other message through. Same-region matches
keep the normal direct P2P path (no relay, no added latency).

Ops side already built: `relay_cross_region` (default off) and the per-match decision (both
sides FFC, different region via `qr2.GameCodeOf`; same-region never relays). This doc is the
server plumbing to make the GT2 termination work without breaking normal matchmaking.

## Why this is safe to do to stock consoles (decomp confirmation)
The console connects to whatever endpoint the server-brokered NAT negotiation hands it; it
never learns the real peer address independently, and the GT2 handshake is not identity- or
secret-bound, so a relayed endpoint is accepted:
- `src/ov000/DWCi_NNCompletedCallback.c:30-56` — on natneg success the peer IP/port are taken
  straight from the natneg result block `p` (`W(matchCnt,0x564)=W(p,4)`, port=byteswap(H(p,2))
  →0x568), then `gt2AddressToString(...)` → `gt2Connect(...)`. The address is whatever the
  natneg exchange converged on, which the server drives.
- `src/ov000/DWCi_GT2ConnectAttemptCallback.c:51-67` — accept path: takes the incoming addr if
  it matches the expected 0x564, **else** adopts the incoming addr as long as the profile id in
  the connect string matches. So a relay source is accepted when it forwards the right profile id.
- `src/ov001/gti2VerifyChallenge.c` — GT2 challenge is a self-consistent bit check: no IP,
  cookie, or shared secret. `src/ov001/gt2Connect.c:33-45` only rejects IP/port 0 and multicast.
- `src/ov000/DWCi_MakeGT2ConnectString.c:10-12` — the connect string carries only a profile id
  (plaintext). The relay must forward each side a connect string bearing the **peer's** profile id.

## How wwfc brokers today (what to change)
- `natneg/connect.go:63-74` `sendConnectRequestPacket`: builds the `NN_CONNECT` packet by
  appending `client.ServerIP` + port + flags and sending it to `destination.NegotiateIP`.
  **This is the injection point.** For a relayed match, substitute the relay's public IP:port
  for `client.ServerIP` in the packet sent to each peer (so both peers aim at the relay),
  keeping the destination each peer's own `NegotiateIP`.
- `natneg/main.go` + `natneg/connect.go:76-87` `handleConnectReply`: already tracks `ConnectAck`
  per client; the relay path reuses this to know both sides have turned toward the relay.

## Relay component (new)
1. Decide per match (ops already supplies this): if `relay_cross_region` and the pairing is
   FFC×FFC, different region → mark the natneg session `Relay=true`.
2. For a relay session, rewrite the two `NN_CONNECT` payloads to the relay endpoint (above),
   and forward to each side the connect string carrying the **other** console's profile id.
3. Stand up a GT2 endpoint that completes the GT2 handshake **per link** (two independent
   sockets, one to each console) — the handshake is per-link and not identity-bound, so this
   is a plain GT2 server role on each side.
4. Forward application payloads between the two links. GT2 payloads carry the game's own framing;
   inside, each app message is length+mask framed (`Hdr{u16 len; u16 mask}`) then `[u32 id][...]`
   — see the reassembly in `src/main/MMultiplayerMessageHub_ReceivePending.cpp:42-68`. The relay
   parses that framing, and when `id == 0x100b4` runs the transcode in `XPLAY_TEAM_PACKET_0x100b4.md`
   (direction chosen by each side's region); every other id is copied through untouched.
5. (Optional, see SEC-175) validate the 0x100b4 payload on the way through — clamp the entry
   index and range-check species/skill ids — so relayed matches also get anti-cheat for free.

## Scope / caveats
- Relay engages for cross-region matches only; same-region stays direct P2P.
- Latency: FFC battle is turn-based/menu-driven, so a relayed hop is acceptable.
- The relay must handle both GT2 reliable and unreliable channels and keep per-link sequencing.
- Anti-cheat via the relay only covers **relayed** matches; direct same-region battles stay
  exposed to SEC-175 unless flipped to relay or the ROM mod hook is used.
- The transcoder cannot be finished until the JP (VDEJ) 0x100b4 layout is mapped from the JP
  ROM (not in this repo). The relay plumbing + the SEC-175 validation do **not** need the JP
  map and can land first; the cross-region transcode follows once the JP columns are filled.

## References
- Packet map / transcoder spec: `docs/online/XPLAY_TEAM_PACKET_0x100b4.md` (this repo, copied alongside this doc)
- Security finding: SEC-175, in the decomp repo's `docs/security/FINDINGS.tsv` (FFC-DECOMP, not this repo)
- This repo: `natneg/connect.go`, `natneg/main.go`, `qr2/` (`GameCodeOf`)

Note: this doc and the packet map are copied here from `FFC-DECOMP docs/online/` (branch
`claude/intelligent-cray-69iba5`, commit afd58eeb) so the builder can read them without decomp
repo access. The decomp repo is the source of truth for the code citations (`src/...` paths);
update there first, then re-copy, if the packet layout or hooks change.
