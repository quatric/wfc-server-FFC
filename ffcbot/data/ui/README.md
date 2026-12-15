# In-game UI icons

PNG files placed here are embedded in the bot and uploaded once as application emojis named `ffc_<key>`
(ui_icons.go, at start, only the missing ones). Each key works on its own: a key with a PNG gets its icon in the
bot's text, a key without one shows nothing (the text reads the same without it).

File name: `<key>.png`, a game icon (nearest-neighbour upscale, at most 128 px a side, under 256 KB, Discord's
emoji limit). The art is the game's own (like the vivo icons in `data/vivo`).

| Key | Meaning | File (source in the game's UI) |
| --- | --- | --- |
| ui_check | done, agreed, OK, linked, advances | none: the plain check mark ✓ (U+2713) as text, never uploaded (owner, 2026-12-15) |
| ui_cross | failed, cancelled, voided, not answering | ui_cross.png (red X button) |
| ui_warn | note, warning, dispute | ui_warn.png (the alert "!") |
| ui_info | hint | ui_info.png (the help "?") |
| ui_trophy | tournament champion, tournament win | ui_trophy.png (the gold star; the game has no trophy) |
| ui_crown | first place | none (words only) |
| ui_first | 1st place | ui_first.png (place 1) |
| ui_second | 2nd place, finalist | ui_second.png (place 2) |
| ui_third | 3rd place | ui_third.png (place 3) |
| ui_vs | versus, battle | ui_vs.png |
| ui_timer | deadline, time left, expired | ui_timer.png (the hourglass) |
| ui_star | highlight | ui_star.png (the gold star) |
| ui_up | rating up | ui_up.png |
| ui_down | rating down | ui_down.png |
| ui_friend | friend, friend code | none (words only) |
| ui_online | online | none (words only) |
| ui_lock | closed | ui_lock.png |
| ui_restore | restore, undo | ui_restore.png |
| ui_new | new player (under 10 rated matches) on the leaderboard and profile; "(new)" without it | ui_new.png (NEW) |

## Result-card banners

Not inline icons (unreadable at 22 px): uploaded as they are (160 px wide) as the application emojis `ffc_<key>`
and used only as the thumbnail of a final battle's result card, by their CDN URL
`https://cdn.discordapp.com/emojis/<id>.png` (result_card.go). Without the upload the card has no thumbnail.

| Key | Meaning | File |
| --- | --- | --- |
| card_win | a battle won (the game's Win banner) | card_win.png |
| card_draw | a battle drawn (the game's Draw banner) | card_draw.png |

The game's Lose banner is not used: public posts show the winner's side only.
