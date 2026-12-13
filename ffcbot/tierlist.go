package main

import (
	"context"
	"fmt"
	"log"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/bwmarrin/discordgo"
)

// The vivosaur tier list (batch 22, owner: "Can you also add a tier list command?"; a vivosaur tier list).
//   - /tierlist (public, per-user cooldown like the other public answers): an embed with one short line per tier
//     ("**S** · Aeros, Spinax"), the configured tier_labels in order (best first), then any tier a row still has
//     after its label was taken out of the config. A long list is split into pages with ◀ ▶: the member who ran it
//     turns their own message, anyone else gets a private copy they can turn (like /leaderboard). An empty list is
//     one private line that points mods to /mod tier-set.
//   - /tierlist vivosaur:<name> (autocomplete): that vivosaur's tier, note and last update.
//   - /mod tier-set vivosaur:<name> tier:<label> note:<optional> and /mod tier-remove vivosaur:<name>: mods of ANY
//     approved server (batch 21, CanModerate, like every /mod subcommand). Each change goes to every server's mod
//     log, without pings (modLogAll). The tier option offers the configured labels (autocomplete; anything else is
//     refused).
//   - Names: trimmed, inner spaces collapsed, at most 32 characters, no "@", "<", ">" or backticks (no mentions);
//     unique ignoring case. Autocomplete offers the names already listed plus the optional vivosaur_names config
//     list (the repo has no vivosaur name list: the game's names come from the ROM). Any typed name can be set.

const (
	vivoNameMax     = 32
	vivoNoteMax     = 100
	tierListPrefix  = "tl:" // tl:<page>:<owner>:<prev|next>
	tierPageRunes   = 1000  // one page of /tierlist (short enough for a phone screen or two)
	tierListTitle   = "Vivosaur tier list"
	tierListEmpty   = "The tier list is empty. Mods: `/mod tier-set`."
	tierPickTimeout = 2 * time.Second // autocomplete and the public answer can't be deferred long
)

var tierlistCommand = &discordgo.ApplicationCommand{Name: "tierlist", Description: "The vivosaur tier list (or one vivosaur's tier)",
	Options: []*discordgo.ApplicationCommandOption{
		{Type: discordgo.ApplicationCommandOptionString, Name: "vivosaur", Description: "One vivosaur: its tier and note",
			Autocomplete: true, MaxLength: vivoNameMax},
	}}

var tierSubcommands = []*discordgo.ApplicationCommandOption{
	{Type: discordgo.ApplicationCommandOptionSubCommand, Name: "tier-set", Description: "Set a vivosaur's tier on /tierlist",
		Options: []*discordgo.ApplicationCommandOption{
			{Type: discordgo.ApplicationCommandOptionString, Name: "vivosaur", Description: "The vivosaur", Required: true,
				Autocomplete: true, MaxLength: vivoNameMax},
			{Type: discordgo.ApplicationCommandOptionString, Name: "tier", Description: "The tier", Required: true, Autocomplete: true},
			{Type: discordgo.ApplicationCommandOptionString, Name: "note", Description: "A short note (optional)", MaxLength: vivoNoteMax},
		}},
	{Type: discordgo.ApplicationCommandOptionSubCommand, Name: "tier-remove", Description: "Remove a vivosaur from /tierlist",
		Options: []*discordgo.ApplicationCommandOption{
			{Type: discordgo.ApplicationCommandOptionString, Name: "vivosaur", Description: "The vivosaur", Required: true,
				Autocomplete: true, MaxLength: vivoNameMax},
		}},
}

func init() {
	commands = append(commands, tierlistCommand)
	modCommand.Options = append(modCommand.Options, tierSubcommands...)
}

// plainText: s on one line, without the runes in drop and control characters, spaces collapsed, trimmed, at most max
// runes.
func plainText(s, drop string, max int) string {
	s = strings.Map(func(r rune) rune {
		switch {
		case strings.ContainsRune(drop, r):
			return -1
		case unicode.IsControl(r) || unicode.IsSpace(r):
			return ' '
		case unicode.Is(unicode.Cf, r): // zero-width and direction marks
			return -1
		}
		return r
	}, s)
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > max {
		s = strings.TrimSpace(string(r[:max]))
	}
	return s
}

// SanitizeVivoName: a vivosaur name as stored (no mentions, one line, at most 32 characters).
func SanitizeVivoName(s string) string { return plainText(s, "@<>`", vivoNameMax) }

// SanitizeVivoNote: a tier-list note as stored (no mentions, one line, at most 100 characters).
func SanitizeVivoNote(s string) string { return plainText(s, "@<>`", vivoNoteMax) }

// TierGroup: the names of one tier.
type TierGroup struct {
	Tier  string
	Names []string
}

// TierGroups: rows grouped by tier: the labels' order first, then other stored tiers (a label taken out of the
// config) by name. Names keep the rows' order; empty tiers are left out.
func TierGroups(rows []VivoTier, labels []string) []TierGroup {
	order := append([]string(nil), labels...)
	known := map[string]bool{}
	for _, l := range labels {
		known[strings.ToLower(l)] = true
	}
	var extra []string
	for _, r := range rows {
		if k := strings.ToLower(r.Tier); !known[k] {
			known[k] = true
			extra = append(extra, r.Tier)
		}
	}
	sort.Slice(extra, func(a, c int) bool { return strings.ToLower(extra[a]) < strings.ToLower(extra[c]) })
	var out []TierGroup
	for _, t := range append(order, extra...) {
		g := TierGroup{Tier: t}
		for _, r := range rows {
			if strings.EqualFold(r.Tier, t) {
				g.Names = append(g.Names, r.Name)
			}
		}
		if len(g.Names) > 0 {
			out = append(out, g)
		}
	}
	return out
}

// TierListPages: the list as pages of at most tierPageRunes: one line per tier ("**S** · Aeros, Spinax"); a tier
// too long for one page goes on over the next ("**S** (more) · ..."). nil when the list is empty.
func TierListPages(rows []VivoTier, labels []string) []string {
	var lines []string
	for _, g := range TierGroups(rows, labels) {
		head := "**" + escapeName(g.Tier) + "** · "
		line := head
		n := 0
		for _, name := range g.Names {
			part := escapeName(name)
			if n > 0 {
				part = ", " + part
			}
			if n > 0 && len([]rune(line+part)) > tierPageRunes {
				lines = append(lines, line)
				line, n = "**"+escapeName(g.Tier)+"** (more) · ", 0
				part = escapeName(name)
			}
			line += part
			n++
		}
		lines = append(lines, line)
	}
	var pages []string
	cur := ""
	for _, l := range lines {
		if cur != "" && len([]rune(cur+"\n"+l)) > tierPageRunes {
			pages = append(pages, cur)
			cur = ""
		}
		if cur != "" {
			cur += "\n"
		}
		cur += l
	}
	if cur != "" {
		pages = append(pages, cur)
	}
	return pages
}

// TierListEmbed: page (1-based, clamped) of pages, with the ◀ ▶ buttons when there is more than one page (owner:
// who may turn this message).
func TierListEmbed(pages []string, page int, owner string) (*discordgo.MessageEmbed, []discordgo.MessageComponent) {
	page = max(1, min(page, len(pages)))
	e := &discordgo.MessageEmbed{Title: tierListTitle, Description: pages[page-1],
		Footer: &discordgo.MessageEmbedFooter{Text: "/tierlist vivosaur:<name> shows one vivosaur's note"}}
	if len(pages) == 1 {
		return e, nil
	}
	e.Footer.Text = fmt.Sprintf("Page %d/%d · ", page, len(pages)) + e.Footer.Text
	id := func(act string) string { return fmt.Sprintf("%s%d:%s:%s", tierListPrefix, page, owner, act) }
	return e, []discordgo.MessageComponent{discordgo.ActionsRow{Components: []discordgo.MessageComponent{
		discordgo.Button{Label: "◀", Style: discordgo.SecondaryButton, CustomID: id("prev"), Disabled: page <= 1},
		discordgo.Button{Label: "▶", Style: discordgo.SecondaryButton, CustomID: id("next"), Disabled: page >= len(pages)},
	}}}
}

// VivoTierEmbed: one vivosaur's entry.
func VivoTierEmbed(v VivoTier) *discordgo.MessageEmbed {
	lines := []string{"**Tier:** " + escapeName(v.Tier)}
	if v.Note != "" {
		lines = append(lines, "**Note:** "+escapeName(v.Note))
	}
	lines = append(lines, "-# Updated "+ts(v.UpdatedAt, "R"))
	return &discordgo.MessageEmbed{Title: v.Name, Description: strings.Join(lines, "\n")}
}

// cmdTierList: /tierlist [vivosaur].
func (b *Bot) cmdTierList(i *discordgo.InteractionCreate, opts []*discordgo.ApplicationCommandInteractionDataOption) {
	if b.store == nil {
		b.replyEphemeral(i, "Couldn't read the tier list. Try again in a minute.")
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), tierPickTimeout)
	defer cancel()
	if raw := optString(opts, "vivosaur"); raw != "" {
		name := SanitizeVivoName(raw)
		v, ok, err := b.store.VivoTierByName(ctx, name)
		switch {
		case err != nil:
			b.replyEphemeral(i, "Couldn't read the tier list. Try again in a minute.")
		case !ok:
			b.replyEphemeral(i, "**"+escapeName(name)+"** isn't on the tier list yet. See `/tierlist`.")
		default:
			b.replyEmbedPublic(i, VivoTierEmbed(v), nil)
		}
		return
	}
	rows, err := b.store.VivoTiers(ctx)
	if err != nil {
		b.replyEphemeral(i, "Couldn't read the tier list. Try again in a minute.")
		return
	}
	pages := TierListPages(rows, b.cfg().Tiers())
	if len(pages) == 0 {
		b.replyEphemeral(i, tierListEmpty)
		return
	}
	e, comps := TierListEmbed(pages, 1, i.Member.User.ID)
	b.replyEmbedPublic(i, e, comps)
}

// replyEmbedPublic: a public answer with an embed (no pings); the channel's sticky messages follow (batch 19).
func (b *Bot) replyEmbedPublic(i *discordgo.InteractionCreate, e *discordgo.MessageEmbed, comps []discordgo.MessageComponent) {
	if err := b.s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{Embeds: []*discordgo.MessageEmbed{e}, Components: comps, AllowedMentions: noMentions()}}); err != nil {
		log.Printf("public reply: %v", err)
		return
	}
	b.stickyPosted(i.ChannelID)
}

// onTierListButton: tl:<page>:<owner>:<prev|next>.
func (b *Bot) onTierListButton(i *discordgo.InteractionCreate, id string) {
	parts := strings.Split(strings.TrimPrefix(id, tierListPrefix), ":")
	if len(parts) != 3 {
		return
	}
	page, err := strconv.Atoi(parts[0])
	if err != nil {
		return
	}
	switch parts[2] {
	case "prev":
		page--
	case "next":
		page++
	default:
		return
	}
	viewer := i.Member.User.ID
	if parts[1] == viewer || fromEphemeral(i) {
		b.ackUpdate(i) // turn this message
	} else {
		b.defer_(i, true) // someone else's list: a private copy
	}
	ctx, cancel := b.ctx()
	defer cancel()
	rows, err := b.store.VivoTiers(ctx)
	if err != nil {
		b.followup(i, "Couldn't read the tier list. Try again in a minute.")
		return
	}
	pages := TierListPages(rows, b.cfg().Tiers())
	if len(pages) == 0 {
		empty := []discordgo.MessageComponent{}
		b.editReplyComps(i, tierListEmpty, empty)
		return
	}
	e, comps := TierListEmbed(pages, page, viewer)
	if comps == nil {
		comps = []discordgo.MessageComponent{}
	}
	embeds := []*discordgo.MessageEmbed{e}
	if _, err := b.s.InteractionResponseEdit(i.Interaction, &discordgo.WebhookEdit{Embeds: &embeds, Components: &comps,
		AllowedMentions: noMentions()}); err != nil {
		log.Printf("tier list page: %v", err)
	}
}

// cmdTierMod: /mod tier-set and /mod tier-remove (mods of any approved server).
func (b *Bot) cmdTierMod(i *discordgo.InteractionCreate, g *GuildConfig, sub string, opts []*discordgo.ApplicationCommandInteractionDataOption) {
	if !CanModerate(g, i.Member) {
		b.replyEphemeral(i, onlyModsText(g))
		return
	}
	name := SanitizeVivoName(optString(opts, "vivosaur"))
	if b.store == nil {
		b.replyEphemeral(i, "Couldn't save that. Try again.")
		return
	}
	if name == "" {
		b.replyEphemeral(i, fmt.Sprintf("Type a vivosaur name (up to %d characters).", vivoNameMax))
		return
	}
	ctx, cancel := b.ctx()
	defer cancel()
	mod := i.Member.User.ID
	if sub == "tier-remove" {
		v, ok, err := b.store.RemoveVivoTier(ctx, name)
		switch {
		case err != nil:
			log.Printf("tier remove: %v", err)
			b.replyEphemeral(i, "Couldn't save that. Try again.")
		case !ok:
			b.replyEphemeral(i, "**"+escapeName(name)+"** isn't on the tier list.")
		default:
			b.modLogAll(ctx, fmt.Sprintf("🏷️ %s removed **%s** (tier %s) from the tier list (in %s).", mention(mod), escapeName(v.Name),
				escapeName(v.Tier), b.serverLabel(g.GuildID)))
			b.replyEphemeral(i, "Removed **"+escapeName(v.Name)+"** from the tier list.")
		}
		return
	}
	cfg := b.cfg()
	tier, ok := cfg.TierLabel(optString(opts, "tier"))
	if !ok {
		b.replyEphemeral(i, "Pick a tier from the list: "+escapeName(strings.Join(cfg.Tiers(), ", "))+".")
		return
	}
	note := SanitizeVivoNote(optString(opts, "note"))
	created, err := b.store.SetVivoTier(ctx, VivoTier{Name: name, Tier: tier, Note: note, UpdatedBy: mod, UpdatedAt: b.now()})
	if err != nil {
		log.Printf("tier set: %v", err)
		b.replyEphemeral(i, "Couldn't save that. Try again.")
		return
	}
	verb := "moved"
	if created {
		verb = "added"
	}
	line := fmt.Sprintf("🏷️ %s %s **%s** to tier **%s** on the tier list (in %s).", mention(mod), verb, escapeName(name), escapeName(tier),
		b.serverLabel(g.GuildID))
	if note != "" {
		line += " Note: " + escapeName(note)
	}
	b.modLogAll(ctx, line)
	b.replyEphemeral(i, fmt.Sprintf("Saved: **%s** is tier **%s**. See `/tierlist`.", escapeName(name), escapeName(tier)))
}

// tierLabelChoices: the configured labels matching typed (autocomplete of /mod tier-set tier).
func (b *Bot) tierLabelChoices(typed string) []*discordgo.ApplicationCommandOptionChoice {
	typed = strings.ToLower(strings.TrimSpace(typed))
	var out []*discordgo.ApplicationCommandOptionChoice
	for _, l := range b.cfg().Tiers() {
		if typed == "" || strings.Contains(strings.ToLower(l), typed) {
			out = append(out, choice(l+" tier", l))
		}
	}
	return out
}

// vivoChoices: vivosaur names matching typed (names starting with it first): the names on the tier list (with their
// tier) and, with known, the vivosaur_names config list.
func (b *Bot) vivoChoices(ctx context.Context, typed string, known bool) []*discordgo.ApplicationCommandOptionChoice {
	var rows []VivoTier
	if b.store != nil {
		var err error
		if rows, err = b.store.VivoTiers(ctx); err != nil {
			log.Printf("tier list autocomplete: %v", err)
		}
	}
	var names []string
	shown := map[string]string{}
	seen := map[string]bool{}
	for _, r := range rows {
		k := strings.ToLower(r.Name)
		seen[k] = true
		names = append(names, r.Name)
		shown[r.Name] = r.Name + " · " + r.Tier + " tier"
	}
	if known {
		for _, n := range b.cfg().VivosaurNames {
			if k := strings.ToLower(n); n != "" && !seen[k] {
				seen[k] = true
				names = append(names, n)
			}
		}
	}
	return VivoMatches(names, shown, typed)
}

// VivoMatches: the names matching typed, ignoring case (prefix matches first, then the others containing it), at
// most 25; shown = a choice's label when it isn't the name itself.
func VivoMatches(names []string, shown map[string]string, typed string) []*discordgo.ApplicationCommandOptionChoice {
	t := strings.ToLower(SanitizeVivoName(typed))
	var first, rest []*discordgo.ApplicationCommandOptionChoice
	for _, n := range names {
		l := strings.ToLower(n)
		label := n
		if s, ok := shown[n]; ok {
			label = s
		}
		switch {
		case strings.HasPrefix(l, t):
			first = append(first, choice(label, n))
		case strings.Contains(l, t):
			rest = append(rest, choice(label, n))
		}
	}
	out := append(first, rest...)
	if len(out) > 25 {
		out = out[:25]
	}
	return out
}
