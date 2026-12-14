# In-game UI icons

PNG files placed here are embedded in the bot and uploaded once as application emojis named `ffc_<key>`
(ui_icons.go, at start, only the missing ones). Each key works on its own: a key with a PNG gets its icon in the
bot's text, a key without one shows nothing (the text reads the same without it).

File name: `<key>.png`, a square game icon (scaled up to 128x128 by whole pixels). Keys:

| Key | Meaning |
| --- | --- |
| ui_check | done, agreed, OK, linked, advances |
| ui_cross | failed, cancelled, voided, not answering |
| ui_warn | note, warning, dispute |
| ui_info | hint |
| ui_trophy | tournament champion, tournament win |
| ui_crown | first place |
| ui_first | 1st place |
| ui_second | 2nd place, finalist |
| ui_third | 3rd place |
| ui_win | match won |
| ui_lose | match lost |
| ui_draw | match drawn |
| ui_vs | versus, battle |
| ui_timer | deadline, time left, expired |
| ui_star | new, highlight |
| ui_up | rating up |
| ui_down | rating down |
| ui_friend | friend, friend code |
| ui_online | online |
| ui_lock | closed |
| ui_restore | restore, undo |
