# GT2 transport wire spec (for the cross-region relay endpoint)

Status: 2026-12-19. Read from the decomp source (`src/ov001/gt2*.c`, `gti2*.c`) — authoritative,
not inferred from captures. This is everything the relay in `wfc-server-FFC` needs to stand in as
the GT2 peer for each console (`CROSS_REGION_RELAY.md`). All multi-byte integers are little-endian
unless stated. Addresses are US ov001 (base 0x021719e0); JP ov001 (base 0x021711a0) is the same
code and, where it matters, the same data (see §7).

The game's online peer link is **GameSpy Transport 2 (GT2)** over UDP, reached after the GameSpy
**NAT-negotiation** that the server brokers. To relay a match, the server substitutes its own
IP:port for the peer address in the natneg `NN_CONNECT` packet to each console
(`wfc-server-FFC natneg/connect.go sendConnectRequestPacket`), then speaks GT2 to each side.

## 1. Two magics
- **NAT-negotiation magic (6 bytes):** `fd fc 1e 66 6a b2` — every natneg packet (matches the
  server's `natneg` module). Checked by `CheckMagic` (`src/ov001/CheckMagic.c`, data `02191b58`).
- **GT2 control magic (2 bytes):** `fe fe` (data `02191a24`). Marks a GT2 *control/framed* datagram.
  A datagram **without** `fe fe` at the header offset is raw unreliable app data (§5).

## 2. Per-connection prefix (header offset)
Each GT2 connection has a pre-magic field of `hdr.len` bytes (`conn+8 -> sub, sub+0x44`): **0 in the
default DWC configuration, 2 in "ESN" mode** (`sub+0x40 == 2`). The `fe fe` magic sits at offset
`hdr.len`. The relay must detect this per connection (it is 0 unless the console negotiates ESN) and
mirror it per direction. `gti2HandleMessage` reads it as `n = s->f44; r4 = b + n`
(`src/ov001/gti2HandleMessage.c`). **Confirm which mode DWC uses against one live capture** — it is
the only field here not fixed by the source.

## 3. Framed message layout (control + reliable app)
From `gti2BeginReliableMessage` (`0x02181620`) and `gti2HandleReliableMessage` (`0x02180f34`):

```
offset (from datagram start)      field
0                                 [prefix]   hdr.len bytes (0, or 2 in ESN mode)
hdr.len + 0                       fe fe      GT2 magic (2)
hdr.len + 2                       type       u8  (§4)
hdr.len + 3                       seq        u16  this message's sequence number
hdr.len + 5                       ack        u16  piggybacked: highest seq received in order
hdr.len + 7                       payload    (type-specific)
```
Reliable header length = `hdr.len + 7`. Delivered reliable messages are dispatched by type by
`gti2DeliverReliableMessage`. Sequence/ack use `gti2SNDiff` (16-bit wrap-aware); a received message
whose `seq == expected` is delivered + pending-ack set; out-of-order is buffered; already-seen just
re-acks. `gti2UShortFromBuffer(buf, k)` reads the u16 at `buf+k`.

## 4. Type byte
Reliable (type < 0x08, carried in the framed header above, seq/ack apply):
| type | message | payload |
|---|---|---|
| 0 | app data (reliable game message) | the game bytes (`gti2SendAppReliable` 0x02181714) |
| 1 | ClientChallenge | 32-byte challenge |
| 2 | ServerChallenge | 32-byte response-to-client-challenge + 32-byte server challenge |
| 3 | ClientResponse | 32-byte response-to-server-challenge + connect-string bytes |
| 4 | Accept | (none) |
| 5/6/7 | Reject / Close / Closed-class reliable control | (see `gti2SendReject`/`SendClose`) |

Unreliable control (type ≥ 0x08; header = `[prefix][fe fe][type]` then type-specific, **no seq**;
`gti2HandleUnreliableMessage` 0x02181190):
| type | message | payload |
|---|---|---|
| 0x64 | Ack | u16 acked seq |
| 0x65 | Nack | ranges |
| 0x66 | Ping | — |
| 0x67 | Pong | — |
| 0x68 | Closed | — |

Ack is built by `gti2SendAck` (`0x02181a30`): `[prefix][fe fe][0x64][u16 seq]`.

## 5. Unreliable app data (the game's in-battle traffic)
`gti2SendAppUnreliable` (`0x02181978`): if the app payload does **not** begin with `fe fe`, it is sent
**raw** — no GT2 header at all. If it *would* begin with `fe fe`, a 2-byte `fe fe` is prepended as an
escape (plus the ESN prefix in mode 2). So on the wire, a datagram that lacks the `fe fe` marker at
`hdr.len` is raw game data; the relay forwards it verbatim (and, for cross-region, this is where the
0x100b4 team packet rides — transcode it per `XPLAY_TEAM_PACKET_0x100b4.md`; all other app ids pass
through). The app-message framing *inside* this payload (id/idx, length+mask reassembly) is the
`MMultiplayerMessageHub` layer, separate from GT2.

## 6. Handshake (what the relay must perform with each console)
States at `conn+0xc`: connector starts 0; host-side fresh incoming is 2; → 3 → 1 → 4 (established).

1. **Connector → ClientChallenge (type 1):** 32-byte challenge `Cc`. Connector pre-computes and
   stores `resp(Cc)` at `conn+0x68` (`gti2StartConnectionAttempt` 0x021802d0).
2. **Host → ServerChallenge (type 2):** `resp(Cc)` (32) ++ its own challenge `Cs` (32); stores
   `resp(Cs)` at `conn+0x68` (`gti2HandleClientChallenge` 0x02180a44). State→3.
3. **Connector → ClientResponse (type 3):** verifies host's `resp(Cc)` via `gti2CheckResponse`
   against its stored `resp(Cc)`; then sends `resp(Cs)` (32) ++ **connect-string** bytes
   (`gti2HandleServerChallenge` 0x02180ab4). State→1.
4. **Host** verifies `resp(Cs)` (`gti2HandleClientResponse` 0x02180b4c), passes the connect-string
   tail (`payload+0x20`) to `gti2ConnectAttemptCallback` → `DWCi_GT2ConnectAttemptCallback`
   (which reads the **profile id** from it), then sends **Accept (type 4)**. State→4.

`gti2CheckResponse` (`0x0217fdb4`) compares all 32 bytes **except positions 0 and 13** (those are
randomized by the response generator).

**Connect-string:** built by `DWCi_MakeGT2ConnectString` = the local profile id as text. The relay
must forward each console the connect-string carrying the **peer's** profile id (the accept path
adopts the source address when the profile id matches — `DWCi_GT2ConnectAttemptCallback`).

## 7. Challenge / response algorithm (reproduce exactly on the server)
**Auth key** `gti2GetResponse_Data` (`ov001 0x021919f8`): the 32-char ASCII string
`3b8dd8995f7c40a9a5c5b7dd5b481341` — **identical in US and JP** (verified in both overlays at file
off 0x20018). `keylen = 32`.

Challenge generation (`gti2GetChallenge` 0x0217fc84) — 32 bytes in `[0x21, 0x7d]` with a low-bit
parity chain so `gti2VerifyChallenge` (0x0217fc20) returns 1:
```c
p[0] = rand()%0x5d + 0x21; acc = 0;
for (i=1;i<32;i++){ uint8_t prev=p[i-1], a=p[0];
  int c7 = prev<a, c6 = a<0x4f;
  int t = (a&1) ^ (acc ^ ((i^prev)&1)) ^ c6; acc = t ^ c7;
  p[i] = rand()%0x5d + 0x21;
  if ((acc && !(p[i]&1)) || (!acc && (p[i]&1)==1)) p[i]++; }
```
Verify (`gti2VerifyChallenge`): same chain; return 0 on the first byte whose low bit breaks it.

Response (`gti2GetResponse` 0x0217fd14) — 32 bytes; positions 0 and 13 random, the rest derived:
```c
int keylen = 32; int valid = gti2VerifyChallenge(challenge);
for (i=0;i<32;i++){
  if (!valid || i==0 || i==13) buffer[i] = 33 + rand()%93;
  else { char cchar = (i==1||i==14) ? challenge[i] : challenge[i-1];
    int cr = abs( challenge[ ((i*challenge[i]) + KEY[(i+challenge[i])%keylen]) % 32 ]
                  ^ KEY[(i*17991*cchar) % keylen] );
    buffer[i] = 33 + cr%93; } }   // KEY = gti2GetResponse_Data
```
Because verification skips positions 0 and 13, the random bytes there do not matter. The relay can
therefore generate valid challenges and compute accepted responses for **either** console with this
one key.

## 8. Relay implications (summary for the endpoint build)
- Terminate GT2 **per link**, as the **acceptor on both links** — see §9 for why (both consoles are
  connectors; the relay never initiates).
- One key (`3b8dd8...`) serves both regions — **the GT2 layer is region-agnostic**; do not region-fork it.
- Forward reliable app data (type 0) and raw unreliable app data (§5) between the two links, keeping
  each link's own seq/ack and prefix state. Only the **0x100b4** app payload is transcoded (US↔JP);
  everything else passes through byte-for-byte.
- The only runtime unknown is the per-connection prefix mode (§2) — confirm against one capture; all
  packet/field formats above are fixed by the source.

## 9. Connection topology (brokered P2P) and relay roles
For a server-brokered match the GT2 setup between the two consoles is a **mutual pair, not a single
connect/accept**: each console calls `gt2Connect` toward the other. This is the one place a wrong
assumption would break normal matchmaking, so it is spelled out here.

**Both consoles are connectors.** The reservation handler
(`src/ov000/DWCi_ProcessRecvMatchCommand.c`, the accepted-node case ~:1060-1079) puts **both** sides
on match mode 5 → `DWCi_NNStartupAsync`. The joiner may first detour through mode 4 →
`DWCi_SBUpdateAsync` → mode 5 (it re-queries Server Browsing for the peer address first); the host
goes straight to mode 5. Either way both reach mode 5, and each side's `DWCi_NNCompletedCallback`
(`src/ov000/`, :44) calls `gt2Connect`. `gt2Connect` → `gti2StartConnectionAttempt` sends a
ClientChallenge immediately, so **each console emits its own ClientChallenge**.

**Nothing assigns a single initiator.** Neither the `NN_CONNECT` packet nor the host/room role picks
who challenges first — the host-vs-joiner distinction only changes the *route to mode 5* (a small
timing difference in who starts natneg first), not who connects. `NN_CONNECT` supplies only the peer
address/port. When the two consoles talk **directly**, GT2's incoming-connection path collapses the
two crossing attempts into one link (`DWCi_GT2ConnectAttemptCallback` fires on the side whose own
connect hasn't completed yet, and calls `gt2Accept`). When its own outgoing connect completes, a
console registers the link itself in `DWCi_GT2ConnectedCallback(arg1=0)` → `DWCi_PostProcessConnection`
— no incoming accept is required for a console to consider itself connected.

**Relay role: acceptor on BOTH links; never initiate.** Because the server rewrites each `NN_CONNECT`
so both consoles connect to the relay instead of each other, each console independently issues its
`gt2Connect` to the relay and sends its own ClientChallenge, and **neither console ever receives an
incoming challenge** — so the direct-case dedup (`DWCi_GT2ConnectAttemptCallback`) never runs on
either console. The relay therefore:
- runs the §6 handshake as the **acceptor** on each link: receive ClientChallenge → ServerChallenge
  → receive ClientResponse → Accept, using the §7 key for the response math;
- **never** calls the connector side toward either console;
- lets each console's `DWCi_GT2ConnectedCallback(arg1=0)` register its link and run
  `DWCi_PostProcessConnection` — the battle then proceeds.

Two consequences:
- **No connect-string / profile-id check runs on the consoles in this path.** That check lives only
  in the acceptor's `DWCi_GT2ConnectAttemptCallback` (`strtoul(connectString) == peer pid @0x554`),
  which no console executes here (both are connectors). The relay — the only acceptor — may accept
  unconditionally; it only needs correct challenge/response. The relay owns pairing the two links.
  (This supersedes §6's connect-string note for the relayed case: the consoles do not validate it.)
- **Accept each link independently, in any order** — do not assume one console's ClientChallenge
  arrives before the other's.

## Source index
`src/ov001/`: gti2HandleMessage, gti2BeginReliableMessage, gti2EndReliableMessage, gti2ConnectionSendData,
gti2SendAppReliable, gti2SendAppUnreliable, gti2SendAck, gti2HandleReliableMessage, gti2HandleUnreliableMessage,
gti2StartConnectionAttempt, gti2SendClientChallenge, gti2SendServerChallenge, gti2SendClientResponse,
gti2SendAccept, gti2HandleClientChallenge, gti2HandleServerChallenge, gti2HandleClientResponse,
gti2GetChallenge, gti2VerifyChallenge, gti2GetResponse, gti2CheckResponse, CheckMagic, gt2Connect, gt2Accept.
`src/ov000/` (§9 topology): DWCi_ProcessRecvMatchCommand, DWCi_SBCallback, DWCi_NNCompletedCallback,
DWCi_QR2NatnegCallback, DWCi_GT2ConnectAttemptCallback, DWCi_GT2ConnectedCallback, DWCi_PostProcessConnection,
DWCi_NNStartupAsync, DWCi_MakeGT2ConnectString.
