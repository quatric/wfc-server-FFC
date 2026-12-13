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
//
// Batch 23 (owner: "Make sure you have the official long and short names of every vivo"; "Mods of the server will
// supply the image"):
//   - The official roster (roster.go) is embedded: a vivosaur is found by its short OR long name, ignoring case, and
//     is stored under its short name (vivosaur_tiers.name). Answers show "**Short** (Long) · #id · **tier** tier",
//     the form of a super evolution and the note. A name that isn't in the roster can still be set by a mod (a typo
//     doesn't block them); the mod's reply says "not in the game's list". vivosaur_names (config) is optional now,
//     still merged into autocomplete.
//   - The tiers are seeded once from the roster (store_batch23.go SeedVivoTiers, at start); a tier no configured
//     label has is listed under "Other" with its tier.
//   - /tierlist without a vivosaur posts the mods' image (/mod tier-image, tierimage.go) when one is stored, else the
//     text pages. Every /tierlist answer carries the credit line (tierCredit).

const (
	vivoNameMax     = 32
	vivoNoteMax     = 100
	tierListPrefix  = "tl:" // tl:<page>:<owner>:<prev|next>
	tierPageRunes   = 1000  // one page of /tierlist (short enough for a phone screen or two)
	tierListTitle   = "Vivosaur tier list"
	tierListEmpty   = "The tier list is empty. Mods: `/mod tier-set`."
	tierPickTimeout = 2 * time.Second // autocomplete and the public answer can't be deferred long
	tierOtherGroup  = "Other"         // batch 23: rows whose tier no configured label has
	tierOneHint     = "/tierlist vivosaur:<name> for one vivosaur"
	tierNotInGame   = "not in the game's list"
	// tierCredit: the community list the seed came from (batch 23, owner); on every /tierlist answer.
	tierCredit = "Tiers: community list by HydraHQ, Sydekic, Charlie, SurrealDestroyer, boots, EchoSpace, Ponyboy · kept by the mods"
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
	modCommand.Options = append(modCommand.Options, tierImageSubcommand) // batch 23: tierimage.go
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

// TierGroup: the names of one tier. Other (batch 23): the group of rows whose tier no label has; Tiers holds each
// name's own tier.
type TierGroup struct {
	Tier  string
	Names []string
	Other bool
	Tiers []string
}

// TierGroups: rows grouped by tier in the labels' order, then (batch 23) one "Other" group with the rows whose tier
// no configured label has (a label taken out of the config, or a seeded tier the config lacks), by tier then name.
// Names keep the rows' order; empty tiers are left out.
func TierGroups(rows []VivoTier, labels []string) []TierGroup {
	known := map[string]bool{}
	for _, l := range labels {
		known[strings.ToLower(l)] = true
	}
	var out []TierGroup
	for _, t := range labels {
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
	var extra []VivoTier
	for _, r := range rows {
		if !known[strings.ToLower(r.Tier)] {
			extra = append(extra, r)
		}
	}
	sort.SliceStable(extra, func(a, c int) bool { return strings.ToLower(extra[a].Tier) < strings.ToLower(extra[c].Tier) })
	if len(extra) > 0 {
		g := TierGroup{Tier: tierOtherGroup, Other: true}
		for _, r := range extra {
			g.Names = append(g.Names, r.Name)
			g.Tiers = append(g.Tiers, r.Tier)
		}
		out = append(out, g)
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
		for k, name := range g.Names {
			item := escapeName(name)
			if g.Other { // batch 23: "Krypto (D\*)"
				item += " (" + escapeName(g.Tiers[k]) + ")"
			}
			part := item
			if n > 0 {
				part = ", " + part
			}
			if n > 0 && len([]rune(line+part)) > tierPageRunes {
				lines = append(lines, line)
				line, n = "**"+escapeName(g.Tier)+"** (more) · ", 0
				part = item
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
		Footer: &discordgo.MessageEmbedFooter{Text: tierOneHint + "\n" + tierCredit}}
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

// VivoHead: "**Short** (Long) · #id" for a roster vivosaur (batch 23; no "(Long)" when both names are the same),
// else "**name**".
func VivoHead(name string, r *Roster) string {
	v, ok := r.Lookup(name)
	if !ok {
		return "**" + escapeName(name) + "**"
	}
	s := "**" + escapeName(v.Short) + "**"
	if !strings.EqualFold(v.Long, v.Short) {
		s += " (" + escapeName(v.Long) + ")"
	}
	return s + fmt.Sprintf(" · #%d", v.ID)
}

// VivoTierEmbed: one vivosaur's entry (batch 23): "**Short** (Long) · #id · **tier** tier", the form of a super
// evolution, the note, the last update and the credit.
func VivoTierEmbed(v VivoTier, r *Roster) *discordgo.MessageEmbed {
	lines := []string{VivoHead(v.Name, r) + " · **" + escapeName(v.Tier) + "** tier"}
	if rv, ok := r.Lookup(v.Name); ok && rv.SuperEvolution() {
		lines = append(lines, escapeName(strings.ToUpper(rv.Form[:1])+rv.Form[1:]))
	}
	if v.Note != "" {
		lines = append(lines, "**Note:** "+escapeName(v.Note))
	}
	lines = append(lines, "-# Updated "+ts(v.UpdatedAt, "R"))
	return &discordgo.MessageEmbed{Title: tierListTitle, Description: strings.Join(lines, "\n"),
		Footer: &discordgo.MessageEmbedFooter{Text: tierCredit}}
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
		name, _ := roster.Canonical(SanitizeVivoName(raw)) // batch 23: the short or the long name
		v, ok, err := b.store.VivoTierByName(ctx, name)
		switch {
		case err != nil:
			b.replyEphemeral(i, "Couldn't read the tier list. Try again in a minute.")
		case !ok:
			b.replyEphemeral(i, VivoHead(name, roster)+" isn't on the tier list yet. See `/tierlist`.")
		default:
			b.replyEmbedPublic(i, VivoTierEmbed(v, roster), nil)
		}
		return
	}
	// Batch 23: the mods' image when there is one (tierimage.go), else the text pages.
	if has, err := b.store.HasTierImage(ctx); err != nil {
		log.Printf("tier list image: %v", err)
	} else if has {
		cancel()
		b.postTierImage(i)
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
	name, known := roster.Canonical(SanitizeVivoName(optString(opts, "vivosaur"))) // batch 23: stored under the short name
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
			b.replyEphemeral(i, "Removed "+VivoHead(v.Name, roster)+" from the tier list.")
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
	if !known {
		line += " (" + tierNotInGame + ")"
	}
	if note != "" {
		line += " Note: " + escapeName(note)
	}
	b.modLogAll(ctx, line)
	reply := fmt.Sprintf("Saved: %s is tier **%s**. See `/tierlist`.", VivoHead(name, roster), escapeName(tier))
	if !known { // batch 23: saved anyway, so a typo never blocks a mod
		reply = fmt.Sprintf("Saved: **%s** is tier **%s**. It's %s: check the spelling (`/mod tier-remove` takes it off).",
			escapeName(name), escapeName(tier), tierNotInGame)
	}
	b.replyEphemeral(i, reply)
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

// vivoChoices: vivosaur names matching typed by their short or long name (names starting with it first): the names
// on the tier list (with their tier) and, with known, the whole roster and the vivosaur_names config list (batch 23).
// The value is always the stored (short) name.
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
	alt := map[string]string{}
	seen := map[string]bool{}
	add := func(n, tier string) {
		k := strings.ToLower(n)
		if n == "" || seen[k] {
			return
		}
		seen[k] = true
		names = append(names, n)
		label := n
		if v, ok := roster.Lookup(n); ok {
			if !strings.EqualFold(v.Long, v.Short) {
				label += " (" + v.Long + ")"
				alt[n] = v.Long
			}
			label += fmt.Sprintf(" · #%d", v.ID)
		}
		if tier != "" {
			label += " · " + tier + " tier"
		}
		if label != n {
			shown[n] = label
		}
	}
	for _, r := range rows {
		add(r.Name, r.Tier)
	}
	if known {
		for _, v := range roster.List {
			add(v.Short, "")
		}
		for _, n := range b.cfg().VivosaurNames {
			add(roster.Canonicalize(n), "")
		}
	}
	return VivoMatches(names, shown, alt, typed)
}

// VivoMatches: the names matching typed, ignoring case, by the name or its alt (the long name): prefix matches
// first, then the others containing it; at most 25; shown = a choice's label when it isn't the name itself.
func VivoMatches(names []string, shown, alt map[string]string, typed string) []*discordgo.ApplicationCommandOptionChoice {
	t := strings.ToLower(SanitizeVivoName(typed))
	var first, rest []*discordgo.ApplicationCommandOptionChoice
	for _, n := range names {
		l, a := strings.ToLower(n), strings.ToLower(alt[n])
		label := n
		if s, ok := shown[n]; ok {
			label = s
		}
		switch {
		case strings.HasPrefix(l, t) || (a != "" && strings.HasPrefix(a, t)):
			first = append(first, choice(label, n))
		case strings.Contains(l, t) || (a != "" && strings.Contains(a, t)):
			rest = append(rest, choice(label, n))
		}
	}
	out := append(first, rest...)
	if len(out) > 25 {
		out = out[:25]
	}
	return out
}
