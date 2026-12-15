package main

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/bwmarrin/discordgo"
)

// Mod dashboard (batch 17c, owner-approved). `/setup mod_dashboard:#channel` (Manage Server; batch 21: any approved
// server, one dashboard per server) keeps ONE message there that edits itself: open disputes (all of them: mods of
// every server can settle them), tournament sets waiting on the mods (deadline passed or tied), double no-shows,
// pending restore R-codes and the integrity flags of the last 7 days. Each item has a button that opens the right
// action privately (the server's mods; tournament buttons: that server's tournament mods): a dispute
// shows the mod-queue choices, a set offers "<player> takes the set", an R-code shows its candidates with
// "Resolve onto …" (then the usual confirm prompt), integrity shows the week's summary.
//
// Edits are debounced: a mod action (anything posted to the mod log) or a new dispute asks for a refresh, which runs
// dashDebounce later, once for every request in between; a refresh every dashEvery picks up what the bot isn't told
// about (new R-codes, deadlines). The message is edited only when what it shows changed; when it was deleted a new
// one is posted. Kept in meta (`dashboard_channel:<guild>`, `dashboard_msg:<guild>`); no schema change. Each
// server's dashboard lists that server's tournament (tournaments stay single-server). Never pings.

const (
	dashDebounce = 10 * time.Second
	dashEvery    = 5 * time.Minute
	dashButtons  = 25 // Discord: 5 rows of 5
	dashShown    = 10 // lines per section
)

// dashState: whether any server has a dashboard (cached), the pending debounced refresh and what each server's
// dashboard last showed.
type dashState struct {
	mu     sync.Mutex
	loaded bool
	any    bool // some server has a dashboard channel
	timer  *time.Timer
	hash   map[string]string // guild -> hash of what was last shown
	run    sync.Mutex        // one refresh at a time
}

// DashSet is a tournament set waiting on the mods.
type DashSet struct {
	T    *Tournament
	M    *TMatch
	Why  string
	Kind string // "wait" (deadline or tie) or "noshow"
}

// DashData is what the dashboard shows.
type DashData struct {
	Disputes   []*Match
	Sets       []DashSet
	Reviews    []RestoreReview
	ReviewsErr bool
	Integrity  *IntegrityReport // nil = the summary is off
	Regulars   *int             // batch 38: regulars not seen QuietDays+ days (nil = not known)
	Now        time.Time
}

// DashSets: the open sets of t the mods were told about.
func DashSets(t *Tournament, ms []*TMatch) []DashSet {
	var out []DashSet
	for _, m := range ms {
		if m.State != TMPlayable {
			continue
		}
		switch {
		case m.NoShowFlagged:
			out = append(out, DashSet{t, m, "nobody selected Ready", "noshow"})
		case m.TieFlagged:
			out = append(out, DashSet{t, m, fmt.Sprintf("tied %d–%d", m.AWins, m.BWins), "wait"})
		case m.Flagged:
			out = append(out, DashSet{t, m, "deadline passed", "wait"})
		}
	}
	return out
}

// integrityCounts: "2 busy pairs · 1 one-sided pair …" ("" = nothing flagged).
func integrityCounts(r IntegrityReport) string {
	var parts []string
	for _, c := range []struct {
		n         int
		one, many string
	}{{len(r.Pairs), "busy pair", "busy pairs"}, {len(r.OneSided), "one-sided pair", "one-sided pairs"},
		{len(r.Focus), "player mostly vs one opponent", "players mostly vs one opponent"}, {len(r.Bursts), "report burst", "report bursts"},
		{len(r.Disputes), "player in many disputes", "players in many disputes"}, {len(r.LostDisputes), "player losing disputes", "players losing disputes"},
		{r.SameOrigin, "match from one console or connection", "matches from one console or connection"}} { // batch 42
		if c.n > 0 {
			parts = append(parts, plural(c.n, c.one, c.many))
		}
	}
	return strings.Join(parts, " · ")
}

// DashboardText: the dashboard message (without the "updated" time, which DashboardMessage adds).
func DashboardText(d DashData) string {
	var b strings.Builder
	b.WriteString("**Mod dashboard** · the buttons open each item privately")
	if d.Regulars != nil { // batch 38: a count only; head mods: /mod regulars
		b.WriteString("\n" + RegularsLine(*d.Regulars))
	}
	section := func(title string, n int, lines []string, empty string) {
		fmt.Fprintf(&b, "\n\n**%s (%d)**", title, n)
		if n == 0 {
			b.WriteString("\n" + empty)
			return
		}
		for k, l := range lines {
			if k == dashShown {
				fmt.Fprintf(&b, "\n… and %d more", len(lines)-dashShown)
				break
			}
			b.WriteString("\n• " + l)
		}
	}
	var ls []string
	for _, m := range d.Disputes {
		l := fmt.Sprintf("`#%d` %s vs %s · disputed %s", m.ID, mention(m.A), mention(m.B), ts(m.Report.DisputedAt, "R"))
		if !m.Report.DisputedAt.IsZero() && d.Now.Sub(m.Report.DisputedAt) >= 48*time.Hour {
			l += " · " + iconText("ui_timer", "over 48 h")
		}
		if m.Report.DisputedBy != "" {
			l += " · modded result"
		}
		ls = append(ls, l)
	}
	section("Open disputes", len(d.Disputes), ls, "None.")
	for _, kind := range []struct{ kind, title string }{{"wait", iconText("ui_timer", "Tournament sets waiting on mods")}, {"noshow", "Double no-shows"}} {
		ls = nil
		for _, s := range d.Sets {
			if s.Kind == kind.kind {
				ls = append(ls, fmt.Sprintf("**%s** match %d · %s vs %s · %s", escapeName(s.T.Name), s.M.Key+1, mention(s.M.A), mention(s.M.B), s.Why))
			}
		}
		section(kind.title, len(ls), ls, "None.")
	}
	ls = nil
	for _, r := range d.Reviews {
		ls = append(ls, fmt.Sprintf("**%s** · %s · filed %s", r.Ref, plural(len(r.Candidates), "candidate", "candidates"), ts(r.CreatedAt, "R")))
	}
	empty := "None."
	if d.ReviewsErr {
		empty = "The game server didn't answer; shown at the next refresh."
	}
	section(iconText("ui_restore", "Restore R-codes"), len(d.Reviews), ls, empty)
	if d.Integrity != nil {
		b.WriteString("\n\n**Integrity (last 7 days)**\n")
		if c := integrityCounts(*d.Integrity); c != "" {
			b.WriteString(c)
		} else {
			fmt.Fprintf(&b, "Nothing flagged in %s.", plural(d.Integrity.Sessions, "match", "matches"))
		}
	}
	return truncRunes(b.String(), 1900)
}

// DashboardButtons: one button per item (disputes first, then sets, R-codes, integrity), at most dashButtons.
func DashboardButtons(d DashData) []discordgo.MessageComponent {
	var bs []discordgo.Button
	for _, m := range d.Disputes {
		bs = append(bs, discordgo.Button{Label: fmt.Sprintf("Settle #%d", m.ID), Style: discordgo.PrimaryButton, CustomID: fmt.Sprintf("%sdd:%d", b17Prefix, m.ID)})
	}
	for _, s := range d.Sets {
		bs = append(bs, discordgo.Button{Label: truncRunes(fmt.Sprintf("Set %d · %s", s.M.Key+1, s.T.Name), 80), Style: discordgo.SecondaryButton,
			CustomID: fmt.Sprintf("%sdt:%d:%d", b17Prefix, s.T.ID, s.M.Key)})
	}
	for _, r := range d.Reviews {
		bs = append(bs, discordgo.Button{Label: r.Ref, Style: discordgo.SecondaryButton, CustomID: fmt.Sprintf("%sdr:%d", b17Prefix, r.ID)})
	}
	if d.Integrity != nil && integrityCounts(*d.Integrity) != "" {
		bs = append(bs, discordgo.Button{Label: "Integrity details", Style: discordgo.SecondaryButton, CustomID: b17Prefix + "di"})
	}
	if len(bs) > dashButtons-1 {
		bs = bs[:dashButtons-1]
	}
	// batch 40 (owner): the mod feature list behind a button, always present (so the cap above keeps one place)
	bs = append(bs, discordgo.Button{Label: "Mod features", Style: discordgo.SecondaryButton, CustomID: b17Prefix + "df"})
	rows := []discordgo.MessageComponent{}
	for k := 0; k < len(bs); k += 5 {
		var row []discordgo.MessageComponent
		for _, x := range bs[k:min(k+5, len(bs))] {
			row = append(row, x)
		}
		rows = append(rows, discordgo.ActionsRow{Components: row})
	}
	return rows
}

// dashData gathers what server g's dashboard shows.
func (b *Bot) dashData(ctx context.Context, g *GuildConfig) DashData {
	d := DashData{Now: b.now()}
	if ms, err := b.store.DisputedMatches(ctx); err == nil {
		sort.Slice(ms, func(i, j int) bool { return ms[i].Report.DisputedAt.Before(ms[j].Report.DisputedAt) })
		d.Disputes = ms
	}
	if t, err := b.store.ActiveTournament(ctx, g.GuildID); err == nil && t != nil && t.State == TStateRunning {
		if ms, err := b.store.TMatches(ctx, t.ID); err == nil {
			d.Sets = DashSets(t, ms)
		}
	}
	if rs, err := b.api.RestoreReviews(ctx, restoreReviewsShown); err == nil {
		d.Reviews = rs
	} else if !notOffered(err) {
		d.ReviewsErr = true
	}
	if q, ok := b.quietRegulars(ctx); ok { // batch 38 (cached for an hour)
		n := len(q)
		d.Regulars = &n
	}
	if cfg := b.cfg(); cfg.Integrity.On() {
		if ms, err := b.store.MatchesStartedSince(ctx, b.now().Add(-7*24*time.Hour)); err == nil {
			r := Integrity(ms, cfg.Integrity.Thresholds())
			d.Integrity = &r
		}
	}
	return d
}

// pokeDashboard asks for a refresh dashDebounce from now (one for every request in between). Nothing happens while
// no server has a dashboard (or before the first dashboardTick has read them).
func (b *Bot) pokeDashboard() {
	b.dash.mu.Lock()
	defer b.dash.mu.Unlock()
	if !b.dash.loaded || !b.dash.any || b.dash.timer != nil {
		return
	}
	b.dash.timer = time.AfterFunc(dashDebounce, func() {
		b.dash.mu.Lock()
		b.dash.timer = nil
		b.dash.mu.Unlock()
		safely("mod dashboard refresh", b.refreshDashboard)
	})
}

// dashboardTick (every dashEvery): reads which servers have a dashboard and refreshes them.
func (b *Bot) dashboardTick() {
	if b.store == nil {
		return
	}
	ctx, cancel := b.ctx()
	any := false
	for _, g := range b.guildList() {
		ch, err := b.store.Meta(ctx, "dashboard_channel:"+g.GuildID)
		if err != nil {
			cancel()
			return
		}
		any = any || ch != ""
	}
	cancel()
	b.dash.mu.Lock()
	b.dash.loaded, b.dash.any = true, any
	b.dash.mu.Unlock()
	b.refreshDashboard()
}

// refreshDashboard refreshes every server's dashboard (refreshDashboardIn).
func (b *Bot) refreshDashboard() {
	b.dash.run.Lock()
	defer b.dash.run.Unlock()
	for _, g := range b.guildList() {
		g := g
		b.refreshDashboardIn(&g)
	}
}

// refreshDashboardIn edits server g's dashboard when what it shows changed (posts it when there is none or it was
// deleted). Caller holds b.dash.run.
func (b *Bot) refreshDashboardIn(g *GuildConfig) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	ch, err := b.store.Meta(ctx, "dashboard_channel:"+g.GuildID)
	if err != nil || ch == "" {
		return
	}
	msgID, _ := b.store.Meta(ctx, "dashboard_msg:"+g.GuildID)
	d := b.dashData(ctx, g)
	text, comps := DashboardText(d), DashboardButtons(d)
	h := sha1.Sum([]byte(text + fmt.Sprint(customIDsOf(comps))))
	hash := hex.EncodeToString(h[:8])
	b.dash.mu.Lock()
	if b.dash.hash == nil {
		b.dash.hash = map[string]string{}
	}
	same := msgID != "" && hash == b.dash.hash[g.GuildID]
	b.dash.mu.Unlock()
	if same {
		return
	}
	full := text + "\nUpdated " + ts(b.now(), "R") + "."
	if msgID != "" {
		embeds := []*discordgo.MessageEmbed{} // batch 40: clears the batch 39 features embed; the list is a button now
		_, err := b.s.ChannelMessageEditComplex(&discordgo.MessageEdit{ID: msgID, Channel: ch, Content: &full, Components: &comps, Embeds: &embeds, AllowedMentions: noMentions()})
		if err == nil {
			b.dash.mu.Lock()
			b.dash.hash[g.GuildID] = hash
			b.dash.mu.Unlock()
			return
		}
		var re *discordgo.RESTError
		if !errors.As(err, &re) || re.Response == nil || re.Response.StatusCode != http.StatusNotFound {
			log.Printf("mod dashboard edit in %s: %v", g.GuildID, err) // tried again at the next refresh
			return
		}
	}
	msg, err := b.postMessage(ch, &discordgo.MessageSend{Content: full, Components: comps, AllowedMentions: noMentions()})
	if err != nil {
		log.Printf("mod dashboard post in %s: %v", g.GuildID, err)
		return
	}
	if err := b.store.SetMeta(ctx, "dashboard_msg:"+g.GuildID, msg.ID); err != nil {
		log.Printf("mod dashboard id: %v", err)
	}
	b.dash.mu.Lock()
	b.dash.hash[g.GuildID] = hash
	b.dash.mu.Unlock()
}

func customIDsOf(comps []discordgo.MessageComponent) []string {
	var out []string
	for _, c := range comps {
		if row, ok := c.(discordgo.ActionsRow); ok {
			for _, x := range row.Components {
				if bt, ok := x.(discordgo.Button); ok {
					out = append(out, bt.CustomID+"="+bt.Label)
				}
			}
		}
	}
	return out
}

var modDashboardOption = &discordgo.ApplicationCommandOption{Type: discordgo.ApplicationCommandOptionChannel, Name: "mod_dashboard",
	Description: "The self-updating mod dashboard (keep the channel mods-only)", ChannelTypes: []discordgo.ChannelType{discordgo.ChannelTypeGuildText}}

// setupDashboard (/setup mod_dashboard, Manage Server already checked): any approved server (batch 21). Stores the
// channel, removes the old message (best effort) and posts the new one right away. Returns a refusal text, "" when
// done.
func (b *Bot) setupDashboard(g *GuildConfig, ch string) string {
	if ch == "" {
		return "Pick a text channel."
	}
	ctx, cancel := b.ctx()
	defer cancel()
	oldCh, _ := b.store.Meta(ctx, "dashboard_channel:"+g.GuildID)
	oldMsg, _ := b.store.Meta(ctx, "dashboard_msg:"+g.GuildID)
	err := b.store.SetMeta(ctx, "dashboard_channel:"+g.GuildID, ch)
	if err == nil && oldCh != ch {
		err = b.store.SetMeta(ctx, "dashboard_msg:"+g.GuildID, "")
		if oldMsg != "" && oldCh != "" {
			_ = b.s.ChannelMessageDelete(oldCh, oldMsg)
		}
	}
	if err != nil {
		log.Printf("dashboard channel: %v", err)
		return "Couldn't save that. Try again."
	}
	b.dash.mu.Lock()
	b.dash.loaded, b.dash.any = true, true
	delete(b.dash.hash, g.GuildID)
	b.dash.mu.Unlock()
	go safely("mod dashboard refresh", b.refreshDashboard)
	return ""
}

// dashboardSetupLine: the /setup reply line.
func (b *Bot) dashboardSetupLine(g *GuildConfig) string {
	ctx, cancel := b.ctx()
	defer cancel()
	if ch, _ := b.store.Meta(ctx, "dashboard_channel:"+g.GuildID); ch != "" {
		return "\nMod dashboard: <#" + ch + ">"
	}
	return "\nMod dashboard: not set"
}

// ---------------------------------------------------------------- the buttons

// replyEphemeralComps answers privately with buttons.
func (b *Bot) replyEphemeralComps(i *discordgo.InteractionCreate, text string, comps []discordgo.MessageComponent) {
	if err := b.s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{Content: text, Components: comps, Flags: discordgo.MessageFlagsEphemeral, AllowedMentions: noMentions()}}); err != nil {
		log.Printf("dashboard answer: %v", err)
	}
}

// onDashboardButton: dd:<match>, ds:<match>:<pick>, dt:<tournament>:<set>, ta:<tournament>:<set>:<a|b>:<mod>, dr:<ref>,
// rr:<ref>:<profile>, di.
func (b *Bot) onDashboardButton(i *discordgo.InteractionCreate, g *GuildConfig, rest string) {
	parts := strings.Split(rest, ":")
	switch parts[0] {
	case "dt", "ta":
		if !CanRunTournament(g, i.Member) {
			b.replyEphemeral(i, "Only this server's mods can do that.")
			return
		}
	default:
		if !CanModerate(g, i.Member) {
			b.replyEphemeral(i, onlyModsText(g))
			return
		}
	}
	num := func(k int) int64 {
		if k >= len(parts) {
			return -1
		}
		n, err := strconv.ParseInt(parts[k], 10, 64)
		if err != nil {
			return -1
		}
		return n
	}
	switch parts[0] {
	case "dd":
		b.dashDispute(i, g, num(1))
	case "ds":
		b.dashSettle(i, g, rest)
	case "dt":
		b.dashSet(i, g, num(1), int(num(2)))
	case "ta":
		if len(parts) != 5 || (parts[3] != "a" && parts[3] != "b") {
			return
		}
		if parts[4] != i.Member.User.ID {
			b.replyEphemeral(i, "That button isn't yours.")
			return
		}
		b.dashSetDecide(i, g, num(1), int(num(2)), parts[3])
	case "dr":
		b.dashReview(i, num(1))
	case "rr":
		ref, pid := num(1), num(2)
		if ref <= 0 || pid <= 0 || pid > 0xFFFFFFFF {
			return
		}
		b.defer_(i, true)
		ctx, cancel := b.ctx()
		cs, offered := b.reviewChecks(ctx, []int64{ref})
		msg := b.ownRestoreRefusal(ctx, g, i.Member, cs, ref, uint32(pid)) // batch 36 (red team)
		cancel()
		if msg != "" {
			b.editReply(i, msg)
			return
		}
		b.confirmRestoreDeferred(i, fmt.Sprintf("**Resolve %s onto profile `%d`?**\n%s%s", refText(ref), pid, RestoreConfirmText,
			restoreCheckSummary(cs, ref, uint32(pid), offered)), "Resolve", restoreConfirmID("resolve", ref, uint32(pid), i.Member.User.ID, b.now()))
	case "di":
		b.dashIntegrity(i)
	case "df": // batch 40: the mod feature list, privately (mods only: checked above)
		if err := b.respondPrivate(i, &discordgo.InteractionResponseData{Embeds: []*discordgo.MessageEmbed{ModFeaturesEmbed()}}); err != nil {
			log.Printf("dashboard mod features: %v", err)
		}
	}
}

func (b *Bot) dashDispute(i *discordgo.InteractionCreate, g *GuildConfig, id int64) {
	ctx, cancel := b.ctx()
	defer cancel()
	m, err := b.store.Match(ctx, id)
	if err != nil {
		b.replyEphemeral(i, "I can't find that match.")
		return
	}
	if m.Report.State != StateDisputed {
		b.replyEphemeral(i, fmt.Sprintf("Match `#%d` isn't disputed any more.", id))
		return
	}
	if PlayedIn(i.Member.User.ID, m.A, m.B) {
		b.replyEphemeral(i, OwnMatchText)
		return
	}
	// The mod-queue buttons, routed through ds: so this private answer shows the outcome afterwards.
	comps := ModQueueButtons(m, b.quickName(g.GuildID, m.A), b.quickName(g.GuildID, m.B))
	for _, c := range comps {
		if row, ok := c.(discordgo.ActionsRow); ok {
			for k, x := range row.Components {
				if bt, ok := x.(discordgo.Button); ok {
					bt.CustomID = b17Prefix + "ds:" + strings.TrimPrefix(bt.CustomID, "mod:")
					row.Components[k] = bt
				}
			}
		}
	}
	b.replyEphemeralComps(i, ModQueueText(m), comps)
}

// dashSettle: a mod-queue choice pressed on the dashboard's private answer ("ds:<match>:<pick>"): the mod queue's
// own handler decides (same checks, same log); then this answer shows the outcome.
func (b *Bot) dashSettle(i *discordgo.InteractionCreate, g *GuildConfig, rest string) {
	b.onModButton(i, g, "mod:"+strings.TrimPrefix(rest, "ds:"))
	_, id, _, ok := parseCustomID("mod:" + strings.TrimPrefix(rest, "ds:"))
	if !ok {
		return
	}
	ctx, cancel := b.ctx()
	defer cancel()
	if m, err := b.store.Match(ctx, id); err == nil && m.Report.State != StateDisputed {
		b.replaceComponentMessage(i, ModQueueText(m))
	}
}

// dashTSet: tournament tid (of this server, running) and its set key.
func (b *Bot) dashTSet(ctx context.Context, g *GuildConfig, tid int64, key int) (*Tournament, []*TMatch, *TMatch, string) {
	t, err := b.store.Tournament(ctx, tid)
	if err != nil || t.GuildID != g.GuildID || t.State != TStateRunning {
		return nil, nil, nil, "That tournament isn't running any more."
	}
	ms, err := b.store.TMatches(ctx, tid)
	if err != nil || key < 0 || key >= len(ms) {
		return nil, nil, nil, "I can't find that set."
	}
	if ms[key].State != TMPlayable {
		return nil, nil, nil, fmt.Sprintf("Match %d is already decided.", key+1)
	}
	return t, ms, ms[key], ""
}

func (b *Bot) dashSet(i *discordgo.InteractionCreate, g *GuildConfig, tid int64, key int) {
	ctx, cancel := b.ctx()
	defer cancel()
	t, _, m, msg := b.dashTSet(ctx, g, tid, key)
	if msg != "" {
		b.replyEphemeral(i, msg)
		return
	}
	if PlayedIn(i.Member.User.ID, m.A, m.B) {
		b.replyEphemeral(i, OwnMatchText)
		return
	}
	mod := i.Member.User.ID
	need := Need(t.BestOf)
	text := fmt.Sprintf("**%s** match %d (%s): %s vs %s · so far %d–%d.\n• Pick who takes the set (recorded as %d–0).\n"+
		"• Another score: `/mod tournament set-result match:%d`. Drop a player: `/mod tournament forfeit`.",
		escapeName(t.Name), m.Key+1, RoundLabel(m), mention(m.A), mention(m.B), m.AWins, m.BWins, need, m.Key+1)
	comps := []discordgo.MessageComponent{discordgo.ActionsRow{Components: []discordgo.MessageComponent{
		discordgo.Button{Label: truncRunes(b.quickName(g.GuildID, m.A)+" takes the set", 80), Style: discordgo.PrimaryButton,
			CustomID: fmt.Sprintf("%sta:%d:%d:a:%s", b17Prefix, t.ID, m.Key, mod)},
		discordgo.Button{Label: truncRunes(b.quickName(g.GuildID, m.B)+" takes the set", 80), Style: discordgo.PrimaryButton,
			CustomID: fmt.Sprintf("%sta:%d:%d:b:%s", b17Prefix, t.ID, m.Key, mod)},
	}}}
	b.replyEphemeralComps(i, text, comps)
}

func (b *Bot) dashSetDecide(i *discordgo.InteractionCreate, g *GuildConfig, tid int64, key int, side string) {
	b.ackUpdate(i)
	ctx, cancel := b.ctx()
	defer cancel()
	b.mu.Lock()
	defer b.mu.Unlock()
	t, ms, _, msg := b.dashTSet(ctx, g, tid, key)
	if msg != "" {
		b.replaceComponentMessage(i, msg)
		return
	}
	aw, bw := Need(t.BestOf), 0
	if side == "b" {
		aw, bw = 0, Need(t.BestOf)
	}
	b.replaceComponentMessage(i, b.applySetResult(ctx, g, i.Member.User.ID, t, ms, key+1, aw, bw))
}

func (b *Bot) dashReview(i *discordgo.InteractionCreate, ref int64) {
	b.defer_(i, true)
	ctx, cancel := b.ctx()
	defer cancel()
	rs, err := b.api.RestoreReviews(ctx, restoreReviewsShown)
	if err != nil {
		b.editReply(i, restoreErrorText(err, ref, 0))
		return
	}
	for _, r := range rs {
		if r.ID != ref {
			continue
		}
		checks, _ := b.reviewChecks(ctx, []int64{ref})
		var row []discordgo.MessageComponent
		for _, c := range r.Candidates {
			if c.HasPlayed || c.ProfileCreatedAt == nil || len(row) == 5 {
				continue
			}
			row = append(row, discordgo.Button{Label: fmt.Sprintf("Resolve onto %d", c.ThrowawayProfileID), Style: discordgo.SecondaryButton,
				CustomID: fmt.Sprintf("%srr:%d:%d", b17Prefix, ref, c.ThrowawayProfileID)})
		}
		comps := []discordgo.MessageComponent{}
		if len(row) > 0 {
			comps = append(comps, discordgo.ActionsRow{Components: row})
		}
		b.editReplyComps(i, RestoreReviewsTextChecks([]RestoreReview{r}, checks), comps)
		return
	}
	b.editReply(i, refText(ref)+" isn't pending any more (resolved or dismissed).")
}

func (b *Bot) dashIntegrity(i *discordgo.InteractionCreate) {
	b.defer_(i, true)
	ctx, cancel := b.ctx()
	defer cancel()
	cfg := b.cfg()
	to := b.now()
	from := to.Add(-7 * 24 * time.Hour)
	ms, err := b.store.MatchesStartedSince(ctx, from)
	if err != nil {
		b.editReply(i, "Couldn't read the matches. Try again.")
		return
	}
	th := cfg.Integrity.Thresholds()
	parts := SplitLines(IntegrityText(Integrity(ms, th), th, from, to), 1900)
	if len(parts) == 0 {
		b.editReply(i, "Nothing to show.")
		return
	}
	b.editReply(i, parts[0])
	for _, p := range parts[1:] {
		b.followup(i, p)
	}
}
