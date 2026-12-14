package main

import (
	"context"
	"fmt"
	"log"
	"strings"

	"github.com/bwmarrin/discordgo"
)

// Reports waiting for a player (batch 16, owner): a player who isn't a member of their home server is never pinged
// (batch 21: only the home server's copy pings), so they may not know a match waits for their score. /profile (your
// own), /link, /code and /reports tell them, with links to the posts: the copy in the server they asked in, else
// the one in their home server, else any copy. A report waits for a player when it is still open and they haven't answered, or their answer
// differs from the other player's and they haven't stood by it yet (report.go ConfirmA/B).

// waitingShown: at most this many links in one line.
const waitingShown = 10

var reportsCommand = &discordgo.ApplicationCommand{Name: "reports", Description: "Matches that are waiting for your score"}

// WaitsFor: match m waits for player id's answer.
func WaitsFor(m *Match, id string) bool {
	r := m.Report
	if !r.Open() {
		return false
	}
	switch id {
	case m.A:
		return r.ClaimA == ClaimNone || (r.Mismatch() && !r.ConfirmA)
	case m.B:
		return r.ClaimB == ClaimNone || (r.Mismatch() && !r.ConfirmB)
	}
	return false
}

// postLink: a Discord message link.
func postLink(p Post) string {
	return fmt.Sprintf("https://discord.com/channels/%s/%s/%s", p.GuildID, p.ChannelID, p.MessageID)
}

// WaitingText: "You have N reports waiting: [#12](link) · …" ("" when none). links[match id] = the post's link
// ("" = no post to link: the number alone).
func WaitingText(ms []*Match, links map[int64]string) string {
	if len(ms) == 0 {
		return ""
	}
	var parts []string
	for k, m := range ms {
		if k == waitingShown {
			parts = append(parts, fmt.Sprintf("and %d more", len(ms)-k))
			break
		}
		if l := links[m.ID]; l != "" {
			parts = append(parts, fmt.Sprintf("[#%d](%s)", m.ID, l))
		} else {
			parts = append(parts, fmt.Sprintf("#%d", m.ID))
		}
	}
	word := "reports"
	if len(ms) == 1 {
		word = "report"
	}
	return fmt.Sprintf("You have %d %s waiting for your score: %s", len(ms), word, strings.Join(parts, " · "))
}

// waitingLine: WaitingText for player id, linking the posts in guildID (else their home server's, else any).
func (b *Bot) waitingLine(ctx context.Context, guildID, id string) string {
	mine, links := b.waitingMatches(ctx, guildID, id)
	return WaitingText(mine, links)
}

// waitingMatches: the open matches waiting for player id, with links to their posts in guildID (else their home
// server's, else any copy).
func (b *Bot) waitingMatches(ctx context.Context, guildID, id string) ([]*Match, map[int64]string) {
	if b.store == nil {
		return nil, nil // tests without a database
	}
	open, err := b.store.OpenMatches(ctx)
	if err != nil {
		log.Printf("waiting reports: %v", err)
		return nil, nil
	}
	var mine []*Match
	links := map[int64]string{}
	home := ""
	for _, m := range open {
		if !WaitsFor(m, id) {
			continue
		}
		if len(mine) == 0 {
			home = b.homeOf(ctx, id)
		}
		mine = append(mine, m)
		posts, _ := b.store.Posts(ctx, m.ID)
		rank := 0 // 3 = this server, 2 = home server, 1 = any other copy
		for _, p := range posts {
			if p.Kind != "battle" || b.guild(p.GuildID) == nil {
				continue
			}
			r := 1
			switch p.GuildID {
			case guildID:
				r = 3
			case home:
				r = 2
			}
			if r > rank {
				rank, links[m.ID] = r, postLink(p)
			}
		}
	}
	return mine, links
}

// ReportButtons (batch 17a, owner): one "Report #n" button per waiting match (the first waitingShown), opening the
// who-won card of that match directly, as a new private message so the list stays (quickreport.go pickCard).
func ReportButtons(ms []*Match) []discordgo.MessageComponent {
	var rows []discordgo.MessageComponent
	var row []discordgo.MessageComponent
	for k, m := range ms {
		if k == waitingShown {
			break
		}
		row = append(row, discordgo.Button{Label: fmt.Sprintf("Report #%d", m.ID), Style: discordgo.PrimaryButton,
			CustomID: fmt.Sprintf("%sq:%d:%s", uxPrefix, m.ID, pickCard)})
		if len(row) == 5 {
			rows = append(rows, discordgo.ActionsRow{Components: row})
			row = nil
		}
	}
	if len(row) > 0 {
		rows = append(rows, discordgo.ActionsRow{Components: row})
	}
	return rows
}

// cmdReports: /reports, privately, with a Report button per waiting match.
func (b *Bot) cmdReports(i *discordgo.InteractionCreate) {
	b.defer_(i, true)
	ctx, cancel := b.ctx()
	defer cancel()
	mine, links := b.waitingMatches(ctx, i.GuildID, i.Member.User.ID)
	t := WaitingText(mine, links)
	if t == "" {
		t = "Nothing is waiting for your score right now."
	}
	t += "\n" + iconPrefix("ui_info") + ShortNote // batch 17a: shortnote.go
	comps := ReportButtons(mine)
	if comps == nil {
		comps = []discordgo.MessageComponent{}
	}
	b.editReplyComps(i, t, comps)
}
