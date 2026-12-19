# Battle-start team packet 0x100b4 — US/JP field map + transcoder spec

Status: 2026-12-19. Both regions fully mapped from static RE (owner's own US/VDEE and JP/VDEJ
cartridge dumps; static read only, nothing is ever sent to a console). The per-field US and JP
offset tables below are **verified**: the JP offsets derived from the struct model match the
actual JP store offsets in the disassembled receiver instruction-for-instruction. The relay
transcoder (`CROSS_REGION_RELAY.md`) rewrites this packet US↔JP so a stock console always
receives its own layout. Only one open item remains, and it is a design decision not a
measurement: **cross-region text rendering** (§5).

## 1. Where it is in the code (US, authoritative)
- Send / serialize: `src/ov001/DinoWifi_SendSelectedTeam.c` (`Obj`/`Src` typedefs :11-24;
  per-slot fill via `DinoMain_Call75`, `OpNew(0x2e4)`), object built by `DinoMainObj137_Ctor`.
- Receive / parse: `src/ov001/DinoWifiProcess3_OnBattleMessage.c:52-76` — authoritative `Data`
  and `E60` structs at :9-38; the `case 0x100b4` body lists exactly which fields are copied in
  (fields it does **not** copy are local-only and need no transcode).
- Per-vivosaur blank/pack: `src/main/DinoMain_Update132.c` (US main 0x02035f58).
- Team header: `src/main/DinoMain_Run85.c` (US main 0x02036750).
- Reassembly framing the relay sees: `src/main/MMultiplayerMessageHub_ReceivePending.cpp:42-68`
  (`Hdr{u16 len; u16 mask}` then `[u32 id][...]`). This packet rides the **reliable app**
  channel (GT2 type 0) — see `GT2_WIRE_SPEC.md`; the relay transcodes the reassembled body.

## 2. The divergence in one line
US and JP are the **same code** (instruction-identical receiver/serializer) compiled with three
different array lengths. Nothing about the logic or the bit packing differs — only three
`u16[]` arrays are shorter in JP, which shifts every field after each one. So the fix is a
**whole-packet re-lay**, never a byte-patch in place.

| `u16[]` array | US len | JP len | role |
|---|---|---|---|
| `Data.a` (leading) | 9 | 5 | player-text-like header (name/ids) |
| `Sub.h` (team header) | 21 | 13 | **team name** |
| `E60.h30` (per vivosaur, ×5) | 17 | 9 | per-vivosaur text-like field (nickname/label) |

Everything else — field count, word fields, bitfield words, the 20-byte `b34`, the `W2/W3/W4`
blocks, the 5-record vivosaur array — is byte-identical between regions.

## 3. Verified offset tables
Packet on the wire = `[u32 id=0x100b4][u32 idx][Data]`. `idx` indexes `self->e[idx]` on receive
with no bound check (SEC-175 — the relay must clamp `idx` to 0..4). Wire off = Data off + 8.

**Sizes:** US `Data` = 0x2d0, `Ent` (receiver slot) = 0x2d8, packet = 0x2d8 (728), buffer
`OpNew(0x2e4)`. JP `Data` = 0x268, `Ent` = **0x270** (measured: `0x27<<4`), packet = 0x270 (624),
buffer ≈ 0x27c (636). (JP `Ent` 0x270 = 8-byte slot header + 0x268 `Data` — exact.)

### 3a. `Data` top level
| block | US off | US size | JP off | JP size | transcode |
|---|---|---|---|---|---|
| `a` u16[] (player) | 0x00 | 0x12 (9) | 0x00 | 0x0a (5) | **TEXT, re-length** |
| `w14` bitfield word | 0x14 | 4 | 0x0c | 4 | move only (opaque word) |
| `w18`..`w3c` 10×u32 | 0x18 | 0x28 | 0x10 | 0x28 | passthrough (offset shift) |
| `s40` W4 | 0x40 | 0x10 | 0x38 | 0x10 | passthrough |
| `s50` W3 | 0x50 | 0x0c | 0x48 | 0x0c | passthrough |
| `w5c`..`w8c` 13×u32 | 0x5c | 0x34 | 0x54 | 0x34 | passthrough |
| `s90` u64 | 0x90 | 8 | 0x88 | 8 | passthrough |
| `Sub` team header | 0x98 | 0x58 | 0x90 | 0x48 | mixed (§3b) |
| `e[5]` vivosaurs | 0xf0 | 0x1e0 | 0xd8 | 0x190 | mixed (§3c) |

### 3b. Team header `Sub`
| field | US off | US size | JP off | JP size | transcode |
|---|---|---|---|---|---|
| `p0` u32 | 0x00 | 4 | 0x00 | 4 | passthrough |
| `h` u16[] **team name** | 0x04 | 0x2a (21) | 0x04 | 0x1a (13) | **TEXT, re-length** |
| `w30` u32 | 0x30 | 4 | 0x20 | 4 | passthrough |
| `b34` 20 bytes (slot entries) | 0x34 | 0x14 | 0x24 | 0x14 | passthrough |
| `s48` W4 | 0x48 | 0x10 | 0x38 | 0x10 | passthrough |

### 3c. Per-vivosaur record `E60` (×5) — only the fields the receiver stores
| field | US off | US size | JP off | JP size | transcode |
|---|---|---|---|---|---|
| `w00` (GetTick timestamp) | 0x00 | 4 | 0x00 | 4 | passthrough |
| `w08` part-id word | 0x08 | 4 | 0x08 | 4 | passthrough* |
| `w10` part-id word | 0x10 | 4 | 0x10 | 4 | passthrough* |
| `w18` part-id word | 0x18 | 4 | 0x18 | 4 | passthrough* |
| `w20` part-id word | 0x20 | 4 | 0x20 | 4 | passthrough* |
| `w28` | 0x28 | 4 | 0x28 | 4 | passthrough |
| `w2c` | 0x2c | 4 | 0x2c | 4 | passthrough |
| `h30` u16[] text-like | 0x30 | 0x22 (17) | 0x30 | 0x12 (9) | **TEXT, re-length** |
| `w54` | 0x54 | 4 | 0x44 | 4 | passthrough |
| `w58` bitfield word | 0x58 | 4 | 0x48 | 4 | move only (opaque word) |
| `w5c` bitfield word | 0x5c | 4 | 0x4c | 4 | move only (opaque word) |

Receiver ignores `E60` offsets 0x04/0x0c/0x14/0x1c/0x24 (local-only) — leave as zero on the side
you build. `*` part-id words: both regions index the same global fossil-part/vivosaur tables
(the tables are game data, identical across regions), so these pass through unchanged. If a
cross-region battle ever shows a *wrong* vivosaur (not a crash), re-check these against the JP
species table — but there is no evidence of divergence.

## 4. The bitfields are NOT a transcode problem
`w14` (`BF{lo:14, v:5, hi:13}`), `E60.w58` (`W58{a:8,b:11,c:1,d:8,e:3,f:1}`) and `E60.w5c`
(`W5c{a:9,b:1}`) are **packed 32-bit words carrying the same game-logic values in both regions**.
The receiver copies each as one opaque `u32` (`de->w58 = se->w58`), and the serializer
(`DinoMain_Update132`) packs them with identical code in both ROMs. The bit *widths* do not
differ US↔JP — species id, rank and level mean the same number on both. **The transcoder must
not unpack/repack these.** It only moves the whole word to its new offset (the offsets above),
exactly like any other passthrough word. (Widths are recorded here only to document the format.)

## 5. The one real open item: cross-region text
`Data.a`, `Sub.h` (team name) and `E60.h30` are wide-character (`u16`) arrays whose length is
region-specific — the signature of player-entered **text** capped per region, not game data.
Re-lengthing them (truncate US→JP, zero-pad JP→US, keeping a NUL terminator) is mechanical and
covered by §3. The open question is **rendering on the foreign console**:

- Each region's text uses that region's in-game font/char-code table. A JP name carries
  kana/kanji code points a US console has no glyphs for; a US name carries Latin code points a JP
  console may or may not have in the battle font.
- Worst case a foreign code point indexes outside the receiver's font table → garbage glyphs, and
  (to confirm by test) possibly a lookup fault. This is a rendering/safety question the byte-level
  re-lay cannot answer on its own.

Options for the relay, for the owner to choose (design decision, not a measurement):
1. **Placeholder names** (safest, recommended first cut): on cross-region relay, replace the three
   text arrays with a neutral constant in the *receiver's* region (`"Player"` / a kana default) and
   its real length. Battles work; names just don't cross. Zero font risk.
2. **Pass-through raw code points:** faithful bytes, foreign glyphs likely mojibake; only if a test
   proves the foreign battle font tolerates out-of-range indices without faulting.
3. **Transliterate** (lossy, complex): romaji↔kana mapping for names. Later polish, not v1.

Recommend shipping option 1 and revisiting once a capture confirms whether option 2 is safe.

## 6. Transcoder algorithm (ready to implement)
Given a reassembled 0x100b4 body and a target region:
1. Clamp `idx` to 0..4 (SEC-175); drop the packet if out of range.
2. Allocate the target-region buffer (US 0x2d8 / JP 0x270).
3. Walk §3a/§3b/§3c: for every `passthrough`/`move only` field copy the word(s) from the source
   offset to the target offset. For the three text arrays, copy `min(src_len, dst_len)` code units
   then NUL-fill the rest — or substitute a placeholder per §5 option 1.
4. Write `id=0x100b4` and the clamped `idx`.
No bit manipulation, no table lookups (unless §3c `*` ever proves to need them). The map above is
complete and verified; the only policy input is the §5 text choice.

## 7. Method / provenance
JP values read by capstone Thumb disassembly of the JP twins of `DinoWifiProcess3_OnBattleMessage`
(JP ov001 va 0x021893a8, len 0x260) and the serializer, diffed against US
(`DinoWifiProcess3_OnBattleMessage` US va 0x02189be8, len 0x27c). JP ov001 OVT ram base
0x021711a0 (US 0x021719e0). The JP store offsets in the disassembly match the struct-derived JP
offsets in §3 field-for-field (e.g. JP `h30` loop `movs r0,#9` → store at `E60+0x30`; `w54/w58/w5c`
→ `0x44/0x48/0x4c`; team name loop `movs r1,#0xd` → `Sub+0x04`), which is the cross-check that the
tables are right.
