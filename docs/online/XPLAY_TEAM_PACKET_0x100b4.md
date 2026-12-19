# Battle-start team packet 0x100b4 — US field map + transcoder spec

Status: 2026-12-19. US (VDEE) side mapped from the decomp. JP (VDEJ) ov001 overlay now
analyzed (owner's cartridge dump, static read only); the headline record-size divergences
are measured and recorded below under "JP (VDEJ) — measured divergences". The per-field JP
offset table and the bitfield/text encoding mapping are still to finalize before the relay
transcoder is written (`CROSS_REGION_RELAY.md`). This is the data the relay must rewrite
US↔JP so a stock console always receives its own layout.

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

## JP (VDEJ) — measured divergences (ov001 analysis 2026-12-19)

Source: JP `overlay_0001` (decompressed), OVT ram base **0x021711a0** (US base 0x021719e0).
Method: capstone Thumb disassembly of the JP twins of `DinoWifiProcess3_OnBattleMessage`
(JP va ~0x021893a8) and `DinoWifi_SendSelectedTeam` (JP va ~0x021898b4), diffed against US.
Both are the same code shape as US (same switch, same copy structure) with smaller strides —
a pure struct-layout divergence, not different logic. **This confirms the relay must re-lay
the whole packet, not byte-patch in place.**

Confirmed (high confidence, read directly from stride/size constants in both regions):
| quantity | US | JP | evidence |
|---|---|---|---|
| receiver entry stride `sizeof(Ent)` (`self->e[idx]`) | 0x2d8 | **0x270** | US `movs #0xb6; lsls #2`=0x2d8 vs JP `movs #0x27; lsls #4`=0x270 (recurs in OnBattleMessage) |
| per-vivosaur record `E60` stride | 0x60 | **0x50** | US `movs r0,#0x60` vs JP `movs r0,#0x50` (both functions) |
| `Data` payload (`sizeof(Ent)` − 8-byte entry header) | 0x2d0 | **~0x268** | derived from entry stride |
| packet total (`[id][idx]` + `Data`) | 0x2d8 (728) | **~0x270 (624)** | derived; confirm against the factory `OpNew` size for 0x100b4 |

Strongly indicated (copy-loop element counts differ; verify before coding the transcoder):
| field | US count | JP count | note |
|---|---|---|---|
| `E60.h30` skills/stats (u16) | 17 (0x11) | **9** | 17→9 u16 = −0x10 = exactly the per-record shrink |
| team name `Sub.h` (u16) | 21 (0x15) | **13 (0xd)** | smaller name field |
| a header count | 19 (0x13) | **18 (0x12)** | minor; identify which field |

The 5×(−0x10) record shrink (−0x50) plus the header/name shrink (~−0x18) accounts for the
−0x68 entry-stride delta. Internally consistent.

## Still to finalize before the transcoder
1. **Exact per-field JP offsets** for the player block, team header `Sub`, and `E60` — from a
   clean aligned field-by-field diff of the JP copy loops (the JP functions are 0x10–0x68
   shorter, so offsets drift after the first size change; needs alignment, not index-diff).
2. **Bitfield widths** `W58`/`W5c`/`w14` — diff `DinoMain_Update132` (US main 0x02035f58) and
   `DinoMain_Run85` (US main 0x02036750) against their JP-main equivalents (US `arm9` reference
   is now in hand; JP `arm9` decompressed uploaded). If `h30` is 9 u16 in JP, confirm whether a
   skill/stat sub-field was dropped or packed differently.
3. **Text/name encoding** — map JP↔US character codes / string-table indices for the name and
   skill fields (the `h30`, player `a`, team `Sub.h` arrays).
Once 1–3 are filled, the relay transcode (`CROSS_REGION_RELAY.md`) is a mechanical per-field
re-lay between the US (0x2d8) and JP (~0x270) layouts.
