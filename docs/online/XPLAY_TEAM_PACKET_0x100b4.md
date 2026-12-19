# Battle-start team packet 0x100b4 — US field map + transcoder spec

Status: 2026-12-18. US (VDEE) side mapped from the decomp; **JP (VDEJ) columns are blank** —
fill them by disassembling the JP ROM (not in this repo), then write the transcoder in the
relay (`CROSS_REGION_RELAY.md`). This is the data the relay must rewrite US↔JP so a stock
console always receives its own layout.

## Where it is in the code (US, authoritative)
- Send / serialize: `src/ov001/DinoWifi_SendSelectedTeam.c` (`Obj`/`Src` typedefs :11-24;
  per-slot fill via `DinoMain_Call75`, `OpNew(0x2e4)`), object built by `DinoMainObj137_Ctor`.
- Receive / parse: `src/ov001/DinoWifiProcess3_OnBattleMessage.c:52-76` — authoritative `Data`
  and `E60` structs are declared at :9-38; the `case 0x100b4` body lists exactly which fields
  are copied in (fields it does **not** copy are local-only and need not be transcoded).
- Per-vivosaur blank/pack: `src/main/DinoMain_Update132.c:10-45` (`W58`/`W5c` bitfields).
- Team header: `src/main/DinoMain_Run85.c`.
- Reassembly framing the relay sees: `src/main/MMultiplayerMessageHub_ReceivePending.cpp:42-68`
  (`Hdr{u16 len; u16 mask}` then `[u32 id][...]`).

## Wire layout (US)
Packet = `[u32 id = 0x100b4][u32 idx][Data]`. `Data` is 0x2d0 bytes → total 0x2d8 (728).
`idx` = entry/sender index used as `self->e[idx]` on receive (see SEC-175; relay should clamp).

| Data off | wire off | size | block | US meaning | JP off | JP size | transcode? |
|---|---|---|---|---|---|---|---|
| 0x00 | 0x08 | 0x12 | player | `a` H9 = 9×u16 (player name / ids) | | | TEXT — fill |
| 0x14 | 0x1c | 4 | player | `w14` bitfield `BF{lo:14, v:5, hi:13}` | | | BITS — fill |
| 0x18 | 0x20 | 0x28 | player | 10×u32 (`w18`..`w3c`) | | | likely passthrough |
| 0x40 | 0x48 | 0x10 | player | `s40` W4 (4×u32) | | | likely passthrough |
| 0x50 | 0x58 | 0x0c | player | `s50` W3 (3×u32) | | | likely passthrough |
| 0x5c | 0x64 | 0x34 | player | 13×u32 (`w5c`..`w8c`) | | | likely passthrough |
| 0x90 | 0x98 | 8 | player | `s90` u64 | | | likely passthrough |
| 0x98 | 0xa0 | 0x58 | team hdr | `Sub` (below) | | | mixed |
| 0xf0 | 0xf8 | 0x1e0 | team | 5 × `E60` vivosaur record, 0x60 each (below) | | | mixed |

### Team header `Sub` (Data 0x98, 0x58)
| off | size | US meaning | transcode? |
|---|---|---|---|
| 0x00 | 4 | `p0` u32 | passthrough |
| 0x04 | 0x2a | `h` H21 = 21×u16 team name | TEXT — fill |
| 0x30 | 4 | `w30` u32 flags | passthrough |
| 0x34 | 0x14 | `b34` B20 = 20 bytes (5 slot entries) | check JP |
| 0x48 | 0x10 | `s48` W4 (4×u32) | passthrough |

### Per-vivosaur record `E60` (0x60) — fields the receiver actually stores
| off | size | US meaning | transcode? |
|---|---|---|---|
| 0x00 | 4 | `w00` timestamp (GetTick) | passthrough |
| 0x08 | 4 | `w08` fossil-part id word | check JP (table index) |
| 0x10 | 4 | `w10` fossil-part id word | check JP |
| 0x18 | 4 | `w18` fossil-part id word | check JP |
| 0x20 | 4 | `w20` fossil-part id word | check JP |
| 0x28 | 4 | `w28` | check JP |
| 0x2c | 4 | `w2c` | passthrough |
| 0x30 | 0x22 | `h30` H17 = 17×u16 (skills/moves + stats) | TEXT/INDEX — fill |
| 0x54 | 4 | `w54` | passthrough |
| 0x58 | 4 | `w58` bitfield `W58{a:8, b:11, c:1, d:8(=0xff), e:3, f:1}` (species/level pack) | BITS — fill |
| 0x5c | 4 | `w5c` bitfield `W5c{a:9, b:1}` | BITS — fill |

Receiver skips `E60` offsets 0x04/0x0c/0x14/0x1c/0x24 (local-only) and the 2-byte pad at 0x52 —
no transcode needed for those.

## What the transcoder must do (once JP columns are known)
1. **Record size / counts** — if JP's `E60` ≠ 0x60, or counts differ (5 records / 17-u16 skills /
   21-u16 team name / 9-u16 player), every field after the first mismatch shifts. This is the
   most likely cause of the battle-start crash; the transcoder re-lays the whole packet, it does
   not byte-patch in place.
2. **Bitfields** (`w14`, `E60.w58`, `E60.w5c`) — unpack with US widths, repack with JP widths.
   Highest-confidence misread source for species id / rank / level.
3. **Text/index fields** (`a`, `Sub.h`, `E60.h30`) — remap US↔JP character codes / string-table
   indices.
4. Leave `passthrough` fields byte-for-byte; verify the `check JP` id words are the same table
   space in both regions (if not, remap).

## To fill the JP columns
Disassemble the VDEJ build's 0x100b4 serialize/parse (the DinoWifiProcess3 / DinoMainObj137
equivalents) and record its offsets/sizes/bit widths and its name+skill encoding into the blank
columns above. Then the relay transcode is a mechanical per-field re-pack.
