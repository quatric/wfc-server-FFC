package main

import (
	"bytes"
	"context"
	"fmt"
	"log"
	"strconv"
	"strings"

	"github.com/bwmarrin/discordgo"
)

// /vivo name:<vivosaur> (batch 25, owner: "We don't need an individual vivo tierlist command, we need to have a stat
// command instead that can also include the tier"; "we should include even more info"; plan "Looks good"). Data:
// vivo_data.go (the game's data through the FFC decomp project), icons: vivo_emoji.go.
//   - Public, with the per-user cooldown of the other public answers. Autocomplete: the roster (204 dex vivosaurs, no
//     story duplicates) by short or long name, with the tier; the value is the short name.
//   - The card (an embed): "#<id> <Short> (<Long>)"; the tier (vivosaur_tiers, the mods' list), element, kind_text
//     ("Mid-Range / Large": the range and size); the stats at rank 20 with the default fossil (gold where legal, else
//     silver arms), each with the fossil's "+bonus"; the support effect (Own or Enemy AZ, ↑/↓ %); the crit chance; the
//     medal (gold rim with a gold fossil) as attachment://medal.png, 128 px nearest-neighbour.
//   - Buttons "vivo:<page>:<row>:<rank>:<fossil>": Stats, Skills, More; on the stats page a Rank select (1, 5, 10, 12,
//     15, 20: the stats and support at that rank; below 20 the fossil's bonus is a separate hint while unconfirmed) and a Fossil select (only with more than one legal fossil). A press on
//     the public card answers with a private card for whoever pressed; a press on a private card turns that card
//     (respondPrivate, like /help). The medal file is sent again each time (the old attachment is dropped).
//   - The main card's big image is the vivosaur's 3D model picture (attachment://model.png, vivo_data.go
//     VivoModelPNG); a row without one would show the medal only.
//   - Inferred data (FIELDS.md) is marked with "≈" only where it could mislead: the silver fossil part names and the
//     status immunities other than Infection and Instant KO. Range multipliers are left out (positions inferred).

const (
	vivoPrefix    = "vivo:"
	vivoCredit    = "Stats from the game data (FFC decomp project)"
	vivoMedalFile = "medal.png"
	vivoModelFile = "model.png"
	vivoInferred  = "≈"
)

var vivoCommand = &discordgo.ApplicationCommand{Name: "vivo", Description: "Stats, skills and tier for any vivosaur",
	Options: []*discordgo.ApplicationCommandOption{
		{Type: discordgo.ApplicationCommandOptionString, Name: "name", Description: "The vivosaur (short or long name)",
			Required: true, Autocomplete: true, MaxLength: vivoNameMax},
	}}

func init() { commands = append(commands, vivoCommand) }

// vivoRanks: the Rank select's choices.
var vivoRanks = []int{1, 5, 10, 12, 15, 20}

// vivoFossilBelow20Confirmed: whether the game adds a super fossil's bonus below rank 20 (not confirmed yet; asked the
// decomp). false: below rank 20 the card shows the raw stat and the bonus as a hint "(+N with fossil≈)"; true: the
// stat with the bonus added and "+N", as at rank 20. Flip this one constant once the rule is known.
const vivoFossilBelow20Confirmed = false

// VivoState: what a card shows: page ("stats", "skills", "more"), row, rank (1..20), fossil (a legal one).
type VivoState struct {
	Page   string
	Row    int
	Rank   int
	Fossil string
}

// ID: the custom id of action (a page or "rank" / "fossil") from this state.
func (s VivoState) ID(action string) string {
	return fmt.Sprintf("%s%s:%d:%d:%s", vivoPrefix, action, s.Row, s.Rank, s.Fossil)
}

// ParseVivoID: a component's state: "vivo:<action>:<row>:<rank>:<fossil>" plus a select's value. False for a row not
// in the roster, a rank outside 1..20, a fossil the row can't hold or an unknown action.
func ParseVivoID(id string, values []string) (VivoState, *VivoData, bool) {
	f := strings.Split(strings.TrimPrefix(id, vivoPrefix), ":")
	if len(f) != 4 || !strings.HasPrefix(id, vivoPrefix) {
		return VivoState{}, nil, false
	}
	row, err1 := strconv.Atoi(f[1])
	rank, err2 := strconv.Atoi(f[2])
	st := VivoState{Page: f[0], Row: row, Rank: rank, Fossil: f[3]}
	switch f[0] {
	case "stats", "skills", "more":
	case "rank", "fossil":
		if len(values) != 1 {
			return VivoState{}, nil, false
		}
		st.Page = "stats"
		if f[0] == "rank" {
			st.Rank, err2 = strconv.Atoi(values[0])
		} else {
			st.Fossil = values[0]
		}
	default:
		return VivoState{}, nil, false
	}
	d := vivoByRow(row)
	if err1 != nil || err2 != nil || d == nil || st.Rank < 1 || st.Rank > 20 {
		return VivoState{}, nil, false
	}
	if _, ok := d.FossilOptions[st.Fossil]; !ok {
		return VivoState{}, nil, false
	}
	return st, d, true
}

// vivoElementColor: the embed's colour by element.
var vivoElementColor = map[string]int{"fire": 0xd9452b, "air": 0x3fae4a, "earth": 0xd4a20f, "water": 0x2f7fd8, "neutral": 0x9a9a9a,
	"legendary": 0x4a3b63}

// gameText: text from the game's data on one line, only Discord's emphasis characters escaped (the ROM's text is
// trusted; mod-typed text such as the tier note goes through escapeName).
func gameText(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	var b strings.Builder
	for _, r := range s {
		if strings.ContainsRune("\\*_`~|", r) {
			b.WriteRune('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}

// vivoTitle: "#<id> <Short> (<Long>)" (no "(Long)" when both are the same).
func vivoTitle(v Vivosaur) string {
	t := fmt.Sprintf("#%d %s", v.ID, v.Short)
	if !strings.EqualFold(v.Long, v.Short) {
		t += " (" + v.Long + ")"
	}
	return t
}

// fossilLabel: "Gold fossil", "Silver fossil (arms≈)" (the part names are inferred).
func fossilLabel(f string) string {
	if f == "gold" {
		return "Gold fossil"
	}
	if part, ok := strings.CutPrefix(f, "silver_"); ok {
		return "Silver fossil (" + part + vivoInferred + ")"
	}
	return f
}

// bonusText: "+100 LP, +5 Atk, ..." (the non-zero gains).
func bonusText(b VivoStats) string {
	var out []string
	for _, p := range []struct {
		n string
		v int
	}{{"LP", b.LP}, {"Atk", b.Atk}, {"Def", b.Def}, {"Acc", b.Acc}, {"Spd", b.Spd}} {
		if p.v != 0 {
			out = append(out, fmt.Sprintf("%+d %s", p.v, p.n))
		}
	}
	if len(out) == 0 {
		return "no bonus"
	}
	return strings.Join(out, ", ")
}

// titleCase: "fire" -> "Fire".
func titleCase(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// withIcon: "<icon> label" (just the label without an icon).
func withIcon(icon, label string) string {
	if icon == "" {
		return label
	}
	return icon + " " + label
}

// supportText: "Atk ↑20%".
func supportText(icons VivoIcons, key, name string, v int) string {
	arrow := ""
	switch {
	case v > 0:
		arrow = "↑"
	case v < 0:
		arrow = "↓"
		v = -v
	}
	return withIcon(icons.Icon(key), fmt.Sprintf("%s %s%d%%", name, arrow, v))
}

// VivoStatsEmbed: the main card's text at a rank and fossil. tier = the tier-list row (nil: not listed or unknown).
func VivoStatsEmbed(d *VivoData, v Vivosaur, st VivoState, tier *VivoTier, icons VivoIcons) *discordgo.MessageEmbed {
	var lines []string
	head := "Not on the tier list"
	if tier != nil {
		head = "**" + escapeName(tier.Tier) + "** tier"
	}
	head += " · " + withIcon(icons.Icon(d.Element), titleCase(d.Element))
	if d.KindText != "" && strings.HasPrefix(d.KindText, d.RangeName) {
		head += " · " + d.KindText
	} else {
		head += " · " + d.RangeName
	}
	lines = append(lines, head)
	total, bonus := d.StatsAt(st.Rank, st.Fossil)
	lines = append(lines, withIcon(icons.Icon("rank"), fmt.Sprintf("**Rank %d** · %s", st.Rank, fossilLabel(st.Fossil))))
	for _, s := range []struct {
		key, name string
		v, b      int
	}{{"lp", "LP", total.LP, bonus.LP}, {"atk", "Atk", total.Atk, bonus.Atk}, {"def", "Def", total.Def, bonus.Def},
		{"acc", "Acc", total.Acc, bonus.Acc}, {"spd", "Spd", total.Spd, bonus.Spd}} {
		l := fossilStatText(icons.Icon(s.key), s.name, s.v, s.b, st.Rank)
		lines = append(lines, l)
	}
	if az, own, ok := d.SupportAt(st.Rank); ok {
		zone := "Enemy AZ"
		if own {
			zone = "Own AZ"
		}
		lines = append(lines, "**Support effects: "+zone+"**",
			supportText(icons, "atk", "Atk", az.Atk)+" · "+supportText(icons, "def", "Def", az.Def),
			supportText(icons, "acc", "Acc", az.Acc)+" · "+supportText(icons, "spd", "Spd", az.Spd))
	} else {
		lines = append(lines, "**Support effects:** none")
	}
	crit := fmt.Sprintf("**Crit chance:** %d%%", d.Crit)
	if d.CritAdv != d.Crit {
		crit += fmt.Sprintf(" (%d%% with type advantage)", d.CritAdv)
	}
	lines = append(lines, crit)
	if tier != nil && tier.Note != "" {
		lines = append(lines, "-# Tier note: "+escapeName(tier.Note))
	}
	return vivoEmbed(d, v, st, strings.Join(lines, "\n"))
}

// fossilStatText: one stat line: "LP **540** +100" (total with the fossil's bonus) at rank 20, or below it while the
// bonus there is unconfirmed (vivoFossilBelow20Confirmed), "LP **57** (+100 with fossil≈)" (the raw stat).
func fossilStatText(icon, name string, total, bonus, rank int) string {
	if rank < 20 && !vivoFossilBelow20Confirmed {
		l := withIcon(icon, fmt.Sprintf("%s **%d**", name, total-bonus))
		if bonus != 0 {
			l += fmt.Sprintf(" (%+d with fossil%s)", bonus, vivoInferred)
		}
		return l
	}
	l := withIcon(icon, fmt.Sprintf("%s **%d**", name, total))
	if bonus != 0 {
		l += fmt.Sprintf(" %+d", bonus)
	}
	return l
}

// vivoEmbed: the frame every page shares (title, colour, medal, credit).
func vivoEmbed(d *VivoData, v Vivosaur, st VivoState, text string) *discordgo.MessageEmbed {
	return &discordgo.MessageEmbed{Title: vivoTitle(v), Description: truncRunes(text, 4000), Color: vivoElementColor[d.Element],
		Thumbnail: &discordgo.MessageEmbedThumbnail{URL: "attachment://" + vivoMedalFile},
		Footer:    &discordgo.MessageEmbedFooter{Text: vivoCredit}}
}

// targetText: a skill's target in a few words.
func targetText(s VivoSkill) string {
	switch s.Target.Side + "|" + s.Target.Count {
	case "enemy|one":
		return "1 enemy"
	case "own team|one":
		return "1 of own team"
	case "allies (not self)|allies":
		return "allies"
	case "self|self":
		return "self"
	case "enemy|both teams":
		return "both teams"
	case "enemy|all (AZ+SZ)":
		return "all enemies (AZ+SZ)"
	case "own team|whole team":
		return "whole team"
	case "enemy|random":
		return "random enemies"
	}
	return strings.TrimSpace(s.Target.Count + " " + s.Target.Side)
}

// counterText: the counter flags in words.
func counterText(s VivoSkill) string {
	switch {
	case s.Counterable && s.AutoCounterable:
		return "counterable"
	case s.Counterable:
		return "counterable (not by Auto Counter)"
	case s.AutoCounterable:
		return "only Auto Counter"
	}
	return "not counterable"
}

// skillLines: "**Name** · R3 · 200 FP · Pow 67 (176)" and "1 enemy · Scare 40% · counterable · <description>".
func skillLines(s VivoSkill, label string) string {
	first := "**" + gameText(s.Name) + "**"
	if label != "" {
		first = label + ": " + first
	}
	if s.LearnRank > 0 {
		first += fmt.Sprintf(" · R%d", s.LearnRank)
	}
	first += fmt.Sprintf(" · %d FP", s.FP)
	if s.Power > 0 {
		first += fmt.Sprintf(" · Pow %d", s.Power)
		if s.ShownPowerRank20 > 0 {
			first += fmt.Sprintf(" (%d)", s.ShownPowerRank20)
		}
	}
	second := []string{targetText(s)}
	statusDesc := ""
	if s.Status != nil && s.Status.Name != "" {
		second = append(second, fmt.Sprintf("%s %d%%", s.Status.Name, s.Status.Chance))
		statusDesc = fmt.Sprintf("%s: %d%%", s.Status.Name, s.Status.Chance)
	}
	second = append(second, counterText(s))
	if d := strings.TrimSpace(s.DescriptionPlain); d != "" && d != statusDesc {
		second = append(second, gameText(d))
	}
	return first + "\n" + strings.Join(second, " · ")
}

// VivoSkillsEmbed: the Skills page: every skill (learn rank, FP, power and the power the game shows at rank 20 with
// the default fossil, target, status and chance, counter flags, description), the team skill and the link skill
// when it isn't the first skill.
func VivoSkillsEmbed(d *VivoData, v Vivosaur, st VivoState) *discordgo.MessageEmbed {
	parts := []string{fmt.Sprintf("**Skills**\n-# R = rank learned · Pow (x) = shown at rank 20 with the %s", strings.ToLower(fossilLabel(d.DefaultFossil)))}
	for _, s := range d.Skills {
		parts = append(parts, skillLines(s, ""))
	}
	if d.TeamSkill != nil && d.TeamSkill.Name != "" {
		parts = append(parts, skillLines(*d.TeamSkill, "Team skill"))
	}
	if d.LinkSkill != nil && d.LinkSkill.Name != "" && (len(d.Skills) == 0 || d.LinkSkill.ID != d.Skills[0].ID) {
		parts = append(parts, skillLines(*d.LinkSkill, "Link skill"))
	}
	return vivoEmbed(d, v, st, strings.Join(parts, "\n"))
}

// growthWords: the growth rate of a stat in words (0 acts as 1).
var growthWords = map[int]string{0: "steady", 1: "steady", 2: "early", 3: "late", 4: "in steps"}

// vivoConfirmedImmune: the immunity flags the decomp confirmed (the others are inferred).
var vivoConfirmedImmune = map[string]bool{"infection": true, "instant_ko": true}

// VivoMoreEmbed: the More page: ability, super evolution, immunities, growth, dex text, era, diet, length, dig site
// or how to obtain it.
func VivoMoreEmbed(d *VivoData, v Vivosaur, st VivoState) *discordgo.MessageEmbed {
	var lines []string
	marked := false
	ability := "None"
	switch {
	case d.Ability.Key == "nothing" || d.Ability.Name == "":
	case d.Ability.Description != "":
		ability = "**" + gameText(d.Ability.Name) + "**: " + gameText(d.Ability.Description)
	case d.Ability.StartStatus != nil:
		ability = "**" + gameText(d.Ability.Name) + "**: starts each battle with " + gameText(d.Ability.StartStatus.Name) + "."
	default:
		ability = "**" + gameText(d.Ability.Name) + "**"
	}
	lines = append(lines, "**Ability:** "+ability)
	evo := "None"
	if se := d.SuperEvolution; se != nil {
		item := "a Miraculous Fossil Rock (gold fossil)"
		switch {
		case se.IntoRow > 0 && rosterShortByRow(se.IntoRow) != "":
			evo = "into **" + gameText(rosterShortByRow(se.IntoRow)) + "** with " + item
		case se.FromRow > 0 && rosterShortByRow(se.FromRow) != "":
			evo = "from **" + gameText(rosterShortByRow(se.FromRow)) + "** with " + item + "; a silver fossil turns it back"
		}
	}
	lines = append(lines, "**Super evolution:** "+evo)
	if len(d.Immune) > 0 {
		var im []string
		for _, s := range d.Immune {
			w := titleCase(strings.ReplaceAll(s, "_", " "))
			if s == "instant_ko" {
				w = "Instant KO"
			}
			if !vivoConfirmedImmune[s] {
				w += vivoInferred
				marked = true
			}
			im = append(im, w)
		}
		lines = append(lines, "**Immune to:** "+strings.Join(im, ", "))
	}
	var gr []string
	for _, s := range []struct{ k, n string }{{"atk", "Atk"}, {"def", "Def"}, {"acc", "Acc"}, {"spd", "Spd"}} {
		gr = append(gr, s.n+" "+growthWords[d.GrowthRate[s.k]])
	}
	lines = append(lines, "**Growth:** "+strings.Join(gr, " · "))
	if t := strings.TrimSpace(d.Dex.Description); t != "" {
		lines = append(lines, "**Dex:** "+gameText(t))
	}
	if t := strings.TrimSpace(d.Dex.Museum.Description); t != "" {
		lines = append(lines, "-# "+gameText(t))
	}
	var facts []string
	if d.Dex.Era != "" {
		facts = append(facts, "**Era:** "+gameText(d.Dex.Era))
	}
	if d.Dex.Diet != "" && d.Dex.Diet != "unknown" {
		facts = append(facts, "**Diet:** "+titleCase(d.Dex.Diet))
	}
	if l := strings.TrimSpace(d.Dex.Museum.Fields["Length"]); l != "" {
		facts = append(facts, "**Length:** "+gameText(l))
	}
	if len(facts) > 0 {
		lines = append(lines, strings.Join(facts, " · "))
	}
	if o := strings.Join(strings.Fields(d.Dex.Obtain), " "); o != "" {
		label := "To obtain"
		if _, ok := d.Dex.Museum.Fields["Dig Site"]; ok {
			label = "Dig site"
		}
		lines = append(lines, "**"+label+":** "+gameText(o))
	}
	if marked {
		lines = append(lines, "-# "+vivoInferred+" = read from the game data, not yet confirmed")
	}
	return vivoEmbed(d, v, st, strings.Join(lines, "\n"))
}

// VivoComponents: the buttons (the current page greyed out) and, on the stats page, the Rank and Fossil selects.
func VivoComponents(d *VivoData, st VivoState) []discordgo.MessageComponent {
	var btns []discordgo.MessageComponent
	for _, p := range []struct{ page, label string }{{"stats", "Stats"}, {"skills", "Skills"}, {"more", "More"}} {
		btns = append(btns, discordgo.Button{Label: p.label, Style: discordgo.SecondaryButton, CustomID: st.ID(p.page), Disabled: p.page == st.Page})
	}
	out := []discordgo.MessageComponent{discordgo.ActionsRow{Components: btns}}
	if st.Page != "stats" {
		return out
	}
	var ranks []discordgo.SelectMenuOption
	for _, r := range vivoRanks {
		ranks = append(ranks, discordgo.SelectMenuOption{Label: fmt.Sprintf("Rank %d", r), Value: strconv.Itoa(r), Default: r == st.Rank})
	}
	out = append(out, discordgo.ActionsRow{Components: []discordgo.MessageComponent{discordgo.SelectMenu{MenuType: discordgo.StringSelectMenu,
		CustomID: st.ID("rank"), Placeholder: "Rank ▾", Options: ranks}}})
	if fs := d.Fossils(); len(fs) > 1 {
		var opts []discordgo.SelectMenuOption
		for _, f := range fs {
			_, bonus := d.StatsAt(20, f)
			opts = append(opts, discordgo.SelectMenuOption{Label: fossilLabel(f), Value: f, Description: bonusText(bonus), Default: f == st.Fossil})
		}
		out = append(out, discordgo.ActionsRow{Components: []discordgo.MessageComponent{discordgo.SelectMenu{MenuType: discordgo.StringSelectMenu,
			CustomID: st.ID("fossil"), Placeholder: "Fossil ▾", Options: opts}}})
	}
	return out
}

// VivoCard: the page of st as an embed, its components and its files: the medal (gold rim with a gold fossil) and,
// on the stats page, the model picture as the big image when the row has one (VivoModelPNG).
func VivoCard(d *VivoData, v Vivosaur, st VivoState, tier *VivoTier, icons VivoIcons) (*discordgo.MessageEmbed, []discordgo.MessageComponent, []*discordgo.File, error) {
	var e *discordgo.MessageEmbed
	switch st.Page {
	case "skills":
		e = VivoSkillsEmbed(d, v, st)
	case "more":
		e = VivoMoreEmbed(d, v, st)
	default:
		st.Page = "stats"
		e = VivoStatsEmbed(d, v, st, tier, icons)
	}
	medal, err := VivoMedalPNG(d.Row, st.Fossil == "gold")
	if err != nil {
		return nil, nil, nil, err
	}
	files := []*discordgo.File{{Name: vivoMedalFile, ContentType: "image/png", Reader: bytes.NewReader(medal)}}
	if model, ok := VivoModelPNG(d.Row); ok && st.Page == "stats" {
		e.Image = &discordgo.MessageEmbedImage{URL: "attachment://" + vivoModelFile}
		files = append(files, &discordgo.File{Name: vivoModelFile, ContentType: "image/png", Reader: bytes.NewReader(model)})
	}
	return e, VivoComponents(d, st), files, nil
}

// vivoTier: the vivosaur's row on the tier list (nil: not listed, or the database didn't answer in time).
func (b *Bot) vivoTier(short string) *VivoTier {
	if b.store == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), tierPickTimeout)
	defer cancel()
	t, ok, err := b.store.VivoTierByName(ctx, short)
	if err != nil {
		log.Printf("vivo tier: %v", err)
	}
	if err != nil || !ok {
		return nil
	}
	return &t
}

// cmdVivo: /vivo name:<vivosaur>, the public card.
func (b *Bot) cmdVivo(i *discordgo.InteractionCreate, opts []*discordgo.ApplicationCommandInteractionDataOption) {
	raw := SanitizeVivoName(optString(opts, "name"))
	d, v, ok := VivoByName(raw)
	if !ok || d == nil {
		b.replyEphemeral(i, "No vivosaur called **"+escapeName(raw)+"**. Start typing its short or long name and pick one from the list.")
		return
	}
	st := VivoState{Page: "stats", Row: v.Row, Rank: 20, Fossil: d.DefaultFossil}
	e, comps, files, err := VivoCard(d, v, st, b.vivoTier(v.Short), b.vivoIcons())
	if err != nil {
		log.Printf("vivo card: %v", err)
		b.replyEphemeral(i, "Couldn't draw that card. Try again.")
		return
	}
	if err := b.s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{Embeds: []*discordgo.MessageEmbed{e}, Components: comps, Files: files,
			AllowedMentions: noMentions()}}); err != nil {
		log.Printf("vivo reply: %v", err)
		return
	}
	b.stickyPosted(i.ChannelID)
}

// onVivoComponent: a button or select on a card: a private card for whoever pressed (from the public card), or the
// private card turned.
func (b *Bot) onVivoComponent(i *discordgo.InteractionCreate, id string) {
	st, d, ok := ParseVivoID(id, i.MessageComponentData().Values)
	if !ok {
		b.replyEphemeral(i, "This card is out of date. Use `/vivo` again.")
		return
	}
	var v Vivosaur
	for _, r := range roster.List {
		if r.Row == st.Row {
			v = r
		}
	}
	var tier *VivoTier
	if st.Page == "stats" {
		tier = b.vivoTier(v.Short)
	}
	e, comps, files, err := VivoCard(d, v, st, tier, b.vivoIcons())
	if err != nil {
		log.Printf("vivo card: %v", err)
		b.replyEphemeral(i, "Couldn't draw that card. Try again.")
		return
	}
	data := &discordgo.InteractionResponseData{Embeds: []*discordgo.MessageEmbed{e}, Components: comps, Files: files}
	if fromEphemeral(i) {
		data.Attachments = &[]*discordgo.MessageAttachment{} // drop the old files; the new ones are added
	}
	if err := b.respondPrivate(i, data); err != nil {
		log.Printf("vivo card: %v", err)
	}
}

// vivoNameChoices: autocomplete of /vivo name: the roster by short or long name (prefix matches first), with the
// tier when listed; the value is the short name.
func (b *Bot) vivoNameChoices(ctx context.Context, typed string) []*discordgo.ApplicationCommandOptionChoice {
	tiers := map[string]string{}
	if b.store != nil {
		rows, err := b.store.VivoTiers(ctx)
		if err != nil {
			log.Printf("vivo autocomplete: %v", err)
		}
		for _, r := range rows {
			tiers[strings.ToLower(r.Name)] = r.Tier
		}
	}
	names := make([]string, 0, len(roster.List))
	shown, alt := map[string]string{}, map[string]string{}
	for _, v := range roster.List {
		names = append(names, v.Short)
		label := v.Short
		if !strings.EqualFold(v.Long, v.Short) {
			label += " (" + v.Long + ")"
			alt[v.Short] = v.Long
		}
		label += fmt.Sprintf(" · #%d", v.ID)
		if t := tiers[strings.ToLower(v.Short)]; t != "" {
			label += " · " + t + " tier"
		}
		shown[v.Short] = label
	}
	return VivoMatches(names, shown, alt, typed)
}
