package main

import (
	"context"
	"fmt"
	"log"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"
)

// /leaderboard with buttons (batch 17a, owner): ◀ ▶ turn the page, "Jump to me" goes to the viewer's page, a select
// sorts by Rating (default), Level (this season, from the last level sync) or Most active (final matches in the
// last 30 days). The board is the same list as before (BoardWindow: 5+ rated matches, one in the inactivity window;
// banned, hidden and deleted players left out); only its order changes. Players who aren't established yet
// (rules42.go Established; batch 43, was "fewer than ProvisionalN rated matches") are marked with the NEW icon, or
// "(new)" without it (newMark). 20 players a page.
//
// Who presses decides where the answer goes: the member who ran /leaderboard turns their own message; anyone else
// (and anyone on the live leaderboard, livelb.go) gets a private copy they can turn themselves.

const (
	boardPer     = 20
	boardPrefix  = uxPrefix + "lb:"  // ux:lb:<scope>:<sort>:<page>:<owner>:<prev|next|me>
	boardSelect  = uxPrefix + "lbs:" // ux:lbs:<scope>:<owner>
	activeWindow = 30 * 24 * time.Hour

	SortRating = "r"
	SortLevel  = "l"
	SortActive = "a"

	scopeAll  = "g" // everyone
	scopeHere = "h" // this server's members
	noOwner   = "-" // the live leaderboard: every press answers privately
)

// BoardQuery: one view of the board.
type BoardQuery struct {
	Scope, Sort string
	Page        int
	Owner       string // who may turn this message (noOwner = nobody)
}

// SortBoard: board re-ordered by sort (stable: ties keep the rating order). levels/active may be nil.
func SortBoard(board []*PlayerRating, by string, levels, active map[string]int) []*PlayerRating {
	out := append([]*PlayerRating(nil), board...)
	switch by {
	case SortLevel:
		sort.SliceStable(out, func(i, j int) bool { return levels[out[i].DiscordID] > levels[out[j].DiscordID] })
	case SortActive:
		sort.SliceStable(out, func(i, j int) bool { return active[out[i].DiscordID] > active[out[j].DiscordID] })
	}
	return out
}

// BoardData: a sorted board with what the rows show.
type BoardData struct {
	Board          []*PlayerRating
	Names, IGNs    map[string]string
	Levels, Active map[string]int
	Days           int
	Rules          RatingRules // batch 43: who is established (the NEW mark); zero = the defaults
}

// newRules: the rules the NEW mark follows (the defaults when none were set).
func (d BoardData) newRules() RatingRules {
	if d.Rules.EstOpponents <= 0 {
		return DefaultRatingRules(nil)
	}
	return d.Rules
}

// pages: the number of pages of n players.
func pages(n int) int {
	if n == 0 {
		return 1
	}
	return (n + boardPer - 1) / boardPer
}

// clampPage: page within 1..pages.
func clampPage(page, n int) int {
	if page < 1 {
		return 1
	}
	if p := pages(n); page > p {
		return p
	}
	return page
}

// BoardText: one page of the board; viewer "" = no "You are #k" line.
func BoardText(d BoardData, q BoardQuery, viewer string) string {
	if len(d.Board) == 0 {
		return "No one on the board yet. How to get on it: " + HelpRef(HelpRating) + "." // batch 20: the rule lives there
	}
	page := clampPage(q.Page, len(d.Board))
	var b strings.Builder
	switch q.Sort {
	case SortLevel:
		b.WriteString("**FFC leaderboard** · by level (rating)")
	case SortActive:
		b.WriteString("**FFC leaderboard** · most active, 30 days (matches · rating)")
	default:
		b.WriteString("**FFC leaderboard** · rating · won–lost–drawn")
	}
	if p := pages(len(d.Board)); p > 1 {
		fmt.Fprintf(&b, " · page %d/%d", page, p)
	}
	b.WriteString("\n")
	provisional := false
	for i := (page - 1) * boardPer; i < len(d.Board) && i < page*boardPer; i++ {
		p := d.Board[i]
		name := escapeName(d.Names[p.DiscordID])
		if ign := strings.TrimSpace(d.IGNs[p.DiscordID]); ign != "" && !strings.EqualFold(ign, strings.TrimSpace(d.Names[p.DiscordID])) {
			name += " (" + escapeName(ign) + ")"
		}
		switch q.Sort {
		case SortLevel:
			fmt.Fprintf(&b, "%d. %s · Lv %d · %d", i+1, name, max(d.Levels[p.DiscordID], 1), Shown(p.Rating))
		case SortActive:
			fmt.Fprintf(&b, "%d. %s · %s · %d", i+1, name, plural(d.Active[p.DiscordID], "match", "matches"), Shown(p.Rating))
		default:
			fmt.Fprintf(&b, "%d. %s · %d · %d–%d–%d", i+1, name, Shown(p.Rating), p.Wins, p.Losses, p.Draws)
		}
		if !d.newRules().EstablishedPlayer(p) { // batch 43: "new" = not established (rules42.go), as on /profile
			b.WriteString(" " + newMark())
			provisional = true
		}
		b.WriteString("\n")
	}
	if viewer != "" {
		if own := RankOf(d.Board, viewer); own > 0 {
			fmt.Fprintf(&b, "You are #%d.\n", own)
		} else {
			b.WriteString("You're not on this board yet.\n")
		}
	}
	if provisional {
		fmt.Fprintf(&b, "-# %s = not yet rated vs %d different players.\n", newMark(), d.newRules().EstOpponents)
	}
	b.WriteString("-# Not listed? See " + HelpRef(HelpRating) + ".") // batch 20: the rule lives there
	return truncRunes(b.String(), 1990)
}

// newMark: the "new player" mark (batch 43: not established yet, rules42.go Established; was under ProvisionalN
// rated matches): the game's NEW icon when it is uploaded, else "(new)".
func newMark() string {
	if ic := uiIcon("ui_new"); ic != "" {
		return ic
	}
	return "(new)"
}

// BoardComponents: ◀ ▶ Jump to me, and the sort select.
func BoardComponents(q BoardQuery, n int) []discordgo.MessageComponent {
	page := clampPage(q.Page, n)
	id := func(act string) string {
		return fmt.Sprintf("%s%s:%s:%d:%s:%s", boardPrefix, q.Scope, q.Sort, page, q.Owner, act)
	}
	opt := func(label, value string) discordgo.SelectMenuOption {
		return discordgo.SelectMenuOption{Label: label, Value: value, Default: value == q.Sort}
	}
	return []discordgo.MessageComponent{
		discordgo.ActionsRow{Components: []discordgo.MessageComponent{
			discordgo.Button{Label: "◀", Style: discordgo.SecondaryButton, CustomID: id("prev"), Disabled: page <= 1},
			discordgo.Button{Label: "▶", Style: discordgo.SecondaryButton, CustomID: id("next"), Disabled: page >= pages(n)},
			discordgo.Button{Label: "Jump to me", Style: discordgo.PrimaryButton, CustomID: id("me")},
		}},
		discordgo.ActionsRow{Components: []discordgo.MessageComponent{discordgo.SelectMenu{
			MenuType: discordgo.StringSelectMenu, CustomID: boardSelect + q.Scope + ":" + q.Owner, Placeholder: "Sort by…",
			Options: []discordgo.SelectMenuOption{opt("Rating", SortRating), opt("Level", SortLevel), opt("Most active", SortActive)},
		}}},
	}
}

// ParseBoardButton reads a boardPrefix custom id.
func ParseBoardButton(id string) (q BoardQuery, act string, ok bool) {
	parts := strings.Split(strings.TrimPrefix(id, boardPrefix), ":")
	if len(parts) != 5 {
		return q, "", false
	}
	page, err := strconv.Atoi(parts[2])
	if err != nil {
		return q, "", false
	}
	q = BoardQuery{Scope: parts[0], Sort: parts[1], Page: page, Owner: parts[3]}
	return q, parts[4], validQuery(q)
}

func validQuery(q BoardQuery) bool {
	return (q.Scope == scopeAll || q.Scope == scopeHere) && (q.Sort == SortRating || q.Sort == SortLevel || q.Sort == SortActive) && q.Owner != ""
}

// boardData: the board for guildID (scope here = only its members), sorted by q.Sort, without names.
func (b *Bot) boardData(ctx context.Context, guildID string, q BoardQuery) (BoardData, error) {
	board, err := b.visibleBoard(ctx, guildID, q.Scope == scopeHere)
	if err != nil {
		return BoardData{}, err
	}
	d := BoardData{Days: b.cfg().InactiveDays(), Rules: b.cfg().RatingRules()} // batch 43: the configured established rule
	switch q.Sort {
	case SortLevel:
		season := b.cfg().SeasonRule().At(b.now())
		if d.Levels, err = b.store.LevelsNow(ctx, season.N); err != nil {
			log.Printf("leaderboard levels: %v", err)
		}
	case SortActive:
		if d.Active, err = b.store.FinalCountsSince(ctx, b.now().Add(-activeWindow)); err != nil {
			log.Printf("leaderboard activity: %v", err)
		}
	}
	d.Board = SortBoard(board, q.Sort, d.Levels, d.Active)
	return d, nil
}

// boardMessage: the text and components of view q for viewer ("" = none), resolving the names of that page.
func (b *Bot) boardMessage(ctx context.Context, guildID string, q BoardQuery, viewer string, jumpToViewer bool) (string, []discordgo.MessageComponent, error) {
	d, err := b.boardData(ctx, guildID, q)
	if err != nil {
		return "", nil, err
	}
	if jumpToViewer {
		if own := RankOf(d.Board, viewer); own > 0 {
			q.Page = (own-1)/boardPer + 1
		}
	}
	q.Page = clampPage(q.Page, len(d.Board))
	d.Names, d.IGNs = b.boardNames(ctx, guildID, d.Board, q.Page, boardPer)
	text := BoardText(d, q, viewer)
	if q.Scope == scopeHere {
		text = "**This server's players**\n" + text
	}
	return text, BoardComponents(q, len(d.Board)), nil
}

// cmdLeaderboardScoped: /leaderboard [scope] [page]: global board with this server's names; scope "here" keeps only
// this server's members. The buttons turn this message for the member who asked.
func (b *Bot) cmdLeaderboardScoped(i *discordgo.InteractionCreate, g *GuildConfig, scope string, page int) {
	b.defer_(i, false)
	ctx, cancel := b.ctx()
	defer cancel()
	q := BoardQuery{Scope: scopeAll, Sort: SortRating, Page: page, Owner: i.Member.User.ID}
	if scope == "here" {
		q.Scope = scopeHere
	}
	text, comps, err := b.boardMessage(ctx, g.GuildID, q, i.Member.User.ID, false)
	if err != nil {
		b.editReply(i, "Couldn't read the leaderboard. Try again in a minute.")
		return
	}
	b.editReplyComps(i, text, comps)
}

// onBoardComponent: a leaderboard button ("lb:...") or the sort select ("lbs:...").
func (b *Bot) onBoardComponent(i *discordgo.InteractionCreate, g *GuildConfig, id string) {
	var q BoardQuery
	act := ""
	if strings.HasPrefix(id, boardSelect) {
		parts := strings.Split(strings.TrimPrefix(id, boardSelect), ":")
		v := i.MessageComponentData().Values
		if len(parts) != 2 || len(v) != 1 {
			return
		}
		q = BoardQuery{Scope: parts[0], Sort: v[0], Page: 1, Owner: parts[1]}
		if !validQuery(q) {
			return
		}
	} else {
		var ok bool
		if q, act, ok = ParseBoardButton(id); !ok {
			return
		}
		switch act {
		case "prev":
			q.Page--
		case "next":
			q.Page++
		case "me":
		default:
			return
		}
	}
	viewer := i.Member.User.ID
	if q.Owner == viewer || fromEphemeral(i) {
		b.ackUpdate(i) // turn this message
	} else {
		b.defer_(i, true) // someone else's (or the live) board: a private copy
	}
	q.Owner = viewer
	ctx, cancel := b.ctx()
	defer cancel()
	text, comps, err := b.boardMessage(ctx, g.GuildID, q, viewer, act == "me")
	if err != nil {
		b.followup(i, "Couldn't read the leaderboard. Try again in a minute.")
		return
	}
	b.editReplyComps(i, text, comps)
}
