package main

import (
	"context"
	"fmt"
	"log"
	"strings"

	"github.com/bwmarrin/discordgo"
)

// Approved servers (batch 21: all equal, equal21.go; before, one MAIN server and its offshoots). The config file is
// the allowlist; /setup stores a server's channels, mod role and weekly-post scope in the bot database, and those
// values win over the file. Ratings, XP and levels are combined per Discord account; level roles are given in every
// approved server the player is in. Battle reports are copied to every server either player is in and ping each
// player only in their home server; mods of any server settle disputes; tournaments run in any approved server.

// Merge: the file's guild entry with a server's /setup overrides (non-empty values win).
func Merge(g GuildConfig, s GuildSettings) GuildConfig {
	pick := func(db, file string) string {
		if db != "" {
			return db
		}
		return file
	}
	g.LinksChannel = pick(s.LinksChannel, g.LinksChannel)
	g.BattleChannel = pick(s.BattleChannel, g.BattleChannel)
	g.LeaderboardChannel = pick(s.LeaderboardChannel, g.LeaderboardChannel)
	g.ModQueueChannel = pick(s.ModQueueChannel, g.ModQueueChannel)
	g.TournamentChannel = pick(s.TournamentChannel, g.TournamentChannel)
	g.ModRole = pick(s.ModRole, g.ModRole)
	g.WeeklyScope = pick(s.WeeklyScope, g.WeeklyScope)
	g.LogChannel = pick(s.LogChannel, g.LogChannel)
	return g
}

// reloadGuilds rebuilds the effective per-server settings from the config and the database.
func (b *Bot) reloadGuilds(ctx context.Context) {
	settings, err := b.store.AllGuildSettings(ctx)
	if err != nil {
		log.Printf("guild settings: %v", err)
		settings = map[string]GuildSettings{}
	}
	m := map[string]GuildConfig{}
	var order []string
	for _, g := range b.cfg().Guilds {
		m[g.GuildID] = Merge(g, settings[g.GuildID])
		order = append(order, g.GuildID)
	}
	b.gmu.Lock()
	b.gs, b.gorder, b.gset = m, order, settings
	b.gmu.Unlock()
}

// guild: the effective settings of an allowlisted server (a copy), nil when not allowlisted.
func (b *Bot) guild(id string) *GuildConfig {
	b.gmu.RLock()
	defer b.gmu.RUnlock()
	if b.gs == nil {
		return b.cfg().Guild(id) // before reloadGuilds (tests)
	}
	g, ok := b.gs[id]
	if !ok {
		return nil
	}
	return &g
}

// guildList: every allowlisted server's effective settings, in config order.
func (b *Bot) guildList() []GuildConfig {
	b.gmu.RLock()
	defer b.gmu.RUnlock()
	if b.gs == nil {
		return append([]GuildConfig(nil), b.cfg().Guilds...)
	}
	out := make([]GuildConfig, 0, len(b.gorder))
	for _, id := range b.gorder {
		out = append(out, b.gs[id])
	}
	return out
}

func (b *Bot) guildSettings(id string) GuildSettings {
	b.gmu.RLock()
	defer b.gmu.RUnlock()
	return b.gset[id]
}

// CanRunTournament: "anyone with mod perms" in that server (owner): the server's mod role, Manage Server or
// Administrator, in any approved server.
func CanRunTournament(g *GuildConfig, member *discordgo.Member) bool {
	return g != nil && (IsMod(g, member) || CanSetup(member))
}

// CanSetup: Manage Server or Administrator.
func CanSetup(member *discordgo.Member) bool {
	return member != nil && member.Permissions&(discordgo.PermissionManageGuild|discordgo.PermissionAdministrator) != 0
}

// FilterBoard keeps the board entries for which keep is true (order unchanged).
func FilterBoard(board []*PlayerRating, keep func(id string) bool) []*PlayerRating {
	var out []*PlayerRating
	for _, p := range board {
		if keep(p.DiscordID) {
			out = append(out, p)
		}
	}
	return out
}

// isMember: whether user is in guild (cached like display names).
func (b *Bot) isMember(guildID, userID string) bool {
	key := "m:" + guildID + ":" + userID
	b.namesMu.Lock()
	if e, ok := b.names[key]; ok && b.now().Sub(e.at) < nameTTL {
		b.namesMu.Unlock()
		return e.name == "1"
	}
	b.namesMu.Unlock()
	_, err := b.s.GuildMember(guildID, userID)
	v := "0"
	if err == nil {
		v = "1"
	}
	b.namesMu.Lock()
	if len(b.names) > 5000 {
		b.names = map[string]nameEntry{}
	}
	b.names[key] = nameEntry{name: v, at: b.now()}
	b.namesMu.Unlock()
	return err == nil
}

// leaveWithNote: a short note in the server's system channel (if any), then leave. For servers not allowlisted.
func (b *Bot) leaveWithNote(g *discordgo.GuildCreate) {
	if g.SystemChannelID != "" {
		_, _ = b.s.ChannelMessageSendComplex(g.SystemChannelID, &discordgo.MessageSend{
			Content:         "FFC BOT only runs in servers the FFC server owner has approved, so it's leaving this one. Ask the FFC team if you'd like it here.",
			AllowedMentions: noMentions(),
		})
	}
	if err := b.s.GuildLeave(g.ID); err != nil {
		log.Printf("leave %s: %v", g.ID, err)
	}
}

// cmdSetup: server admins (Manage Server) set this server's channels and mod role; stored in the bot database.
func (b *Bot) cmdSetup(i *discordgo.InteractionCreate, g *GuildConfig, opts []*discordgo.ApplicationCommandInteractionDataOption) {
	if !CanSetup(i.Member) {
		b.replyEphemeral(i, "Only people with **Manage Server** can run /mod setup.")
		return
	}
	if c, _ := optBool(opts, "consolidate"); c { // batch 29: consolidate.go
		b.cmdConsolidate(i, g)
		return
	}
	if create, _ := optBool(opts, "create_channels"); create { // batch 18: setup_channels.go
		if len(opts) > 1 {
			b.replyEphemeral(i, "Run `create_channels` on its own (the new channels then get every setting that isn't set yet). Nothing was changed.")
			return
		}
		b.cmdCreateChannels(i, g)
		return
	}
	b.defer_(i, true) // posting the rules and the status embed can take a while
	set := GuildSettings{GuildID: g.GuildID}
	for _, o := range opts {
		switch o.Name {
		case "links_channel":
			set.LinksChannel = optID(o)
		case "battle_channel":
			set.BattleChannel = optID(o)
		case "leaderboard_channel":
			set.LeaderboardChannel = optID(o)
		case "modqueue_channel":
			set.ModQueueChannel = optID(o)
		case "tournament_channel":
			set.TournamentChannel = optID(o)
		case "mod_role":
			set.ModRole = optID(o)
		case "weekly_scope":
			if v, ok := o.Value.(string); ok && (v == ScopeGlobal || v == ScopeServer) {
				set.WeeklyScope = v
			}
		case "log_channel":
			set.LogChannel = optID(o)
		case "status_channel": // batch 14: status.go (any server since batch 21; kept in meta, not guild_settings)
			if msg := b.setupStatusChannel(i, g, optID(o)); msg != "" {
				b.editReply(i, msg)
				return
			}
		case "panel": // batch 17a: panel.go (any server since batch 21; kept in meta)
			if msg := b.setupPanel(g, optID(o)); msg != "" {
				b.editReply(i, msg)
				return
			}
		case "leaderboard_live": // batch 17a: livelb.go (kept in meta)
			if msg := b.setupLiveBoard(g, optID(o)); msg != "" {
				b.editReply(i, msg)
				return
			}
		case "mod_dashboard": // batch 17c: mod_dashboard.go (any server since batch 21; kept in meta)
			if msg := b.setupDashboard(g, optID(o)); msg != "" {
				b.editReply(i, msg)
				return
			}
		}
	}
	postRules, _ := optBool(opts, "post_rules")
	ctx, cancel := b.ctx()
	defer cancel()
	if err := b.store.SetGuildChannels(ctx, set, i.Member.User.ID); err != nil {
		log.Printf("setup %s: %v", g.GuildID, err)
		b.editReply(i, "Couldn't save that. Try again.")
		return
	}
	b.reloadGuilds(ctx)
	log.Printf("setup in %s by %s", g.GuildID, i.Member.User.ID)
	cur := *b.guild(g.GuildID)
	text := b.setupSummary(&cur)
	text += b.setup17b(i, g, opts) // batch 17b: hooks17b.go
	if postRules {
		text += "\n" + b.postRules(&cur)
	}
	b.modLog(ctx, g.GuildID, mention(i.Member.User.ID)+" changed this server's FFC BOT settings with /mod setup.")
	b.editReply(i, text)
}

// setupSummary: /setup's settings summary (also after /setup create_channels).
func (b *Bot) setupSummary(g *GuildConfig) string {
	text := SetupText(*g) + SetupWarnings(*g)
	text += b.statusSetupLine(g)    // batch 14: status.go
	text += b.panelSetupLine(g)     // batch 17a: panel.go
	text += b.liveSetupLine(g)      // batch 17a: livelb.go
	text += b.dashboardSetupLine(g) // batch 17c: mod_dashboard.go
	return text
}

// optID: a channel/role option's id.
func optID(o *discordgo.ApplicationCommandInteractionDataOption) string {
	if v, ok := o.Value.(string); ok {
		return v
	}
	return ""
}

// SetupText: the server's current settings, for /setup's reply.
func SetupText(g GuildConfig) string {
	ch := func(id string) string {
		if id == "" {
			return "not set"
		}
		return "<#" + id + ">"
	}
	role := "not set"
	if g.ModRole != "" {
		role = "<@&" + g.ModRole + ">"
	}
	head := "not set"
	if g.HeadModRole != "" {
		head = "<@&" + g.HeadModRole + ">"
	}
	weekly := "everyone"
	if g.EffectiveWeeklyScope() == ScopeServer {
		weekly = "only this server's members"
	}
	return strings.Join([]string{
		"**FFC BOT settings for this server**",
		"Link channel: " + ch(g.LinksChannel),
		"Battle reports: " + ch(g.BattleChannel),
		"Leaderboard: " + ch(g.LeaderboardChannel),
		"Mod queue: " + ch(g.ModQueueChannel),
		"Tournaments: " + ch(g.TournamentChannel),
		"Mod log: " + ch(g.LogChannel),
		"Mod role: " + role,
		"Weekly leaderboard shows: " + weekly,
		"Head-mod role: " + head + " (config file)",
		"Status: approved FFC server (all approved servers are equal)",
	}, "\n")
}

// SetupWarnings: what a server still lacks (batch 16, owner; batch 21: every server): without a mod log channel mod
// actions are only in the bot's journal; without a mod queue the disputes of players at home here go to the other
// servers' queues. "" when nothing is missing.
func SetupWarnings(g GuildConfig) string {
	var out []string
	if g.ModQueueChannel == "" {
		out = append(out, iconPrefix("ui_warn")+"Note: no mod queue channel: disputes of players at home here go to other servers. Set `modqueue_channel`.")
	}
	if g.LogChannel == "" {
		out = append(out, iconPrefix("ui_warn")+"Note: no mod log channel: mod actions and bot alerts only go to the bot's journal. Set `log_channel`.")
	}
	if len(out) == 0 {
		return ""
	}
	return "\n" + strings.Join(out, "\n")
}

// cmdLeaderboardScoped: board_v2.go (batch 17a).

// sendTo posts text in a channel with only the given users pingable.
func (b *Bot) sendTo(channel, text string, comps []discordgo.MessageComponent, users []string) (*discordgo.Message, error) {
	if channel == "" {
		return nil, fmt.Errorf("no channel")
	}
	am := noMentions()
	if len(users) > 0 {
		am = &discordgo.MessageAllowedMentions{Users: users}
	}
	return b.postMessage(channel, &discordgo.MessageSend{Content: text, Components: comps, AllowedMentions: am})
}

// reloadConfig (SIGHUP): re-reads the config file without a restart. The server list (allowlist, legacy main flag,
// channels, mod and head-mod roles, log channels), main_invite_url, announce_links, weekly_post, tier_labels and
// vivosaur_names take effect at once; servers no longer listed are left, newly listed ones get the commands.
// Settings that need a restart (token, API, database, rating day, seasons, level table) keep their running values;
// a log line says when they changed.
func (b *Bot) reloadConfig() {
	cur := b.cfg()
	nc, err := LoadConfig(b.cfgPath)
	if err != nil {
		log.Printf("config reload refused: %v", err)
		ctx, cancel := b.ctx()
		b.modLogAll(ctx, iconPrefix("ui_warn")+"Config reload refused (the running config stays): "+truncRunes(err.Error(), 300))
		cancel()
		return
	}
	merged := *cur
	merged.Guilds, merged.MainInviteURL, merged.AnnounceLinks, merged.WeeklyPost = nc.Guilds, nc.MainInviteURL, nc.AnnounceLinks, nc.WeeklyPost
	merged.Batch22 = nc.Batch22 // batch 22: tier_labels, vivosaur_names
	if fmt.Sprint(cur.AppID, cur.TokenFile, cur.APIBase, cur.APIKeyFile, cur.DatabaseURL, cur.RatingDay.Zone, cur.RatingDay.ResetHour != nil,
		cur.Seasons, cur.RankXPTable) != fmt.Sprint(nc.AppID, nc.TokenFile, nc.APIBase, nc.APIKeyFile, nc.DatabaseURL, nc.RatingDay.Zone,
		nc.RatingDay.ResetHour != nil, nc.Seasons, nc.RankXPTable) {
		log.Printf("config reload: token/API/database/rating day/seasons/level table changes need a restart; kept the running values")
	}
	b.cfgp.Store(&merged)
	ctx, cancel := b.ctx()
	defer cancel()
	b.reloadGuilds(ctx)
	if b.s != nil && b.s.State != nil {
		for _, g := range b.s.State.Guilds {
			if b.guild(g.ID) == nil {
				log.Printf("config reload: leaving %s (no longer listed)", g.ID)
				b.leaveWithNote(&discordgo.GuildCreate{Guild: g})
				continue
			}
			if _, err := b.s.ApplicationCommandBulkOverwrite(merged.AppID, g.ID, commands); err != nil {
				log.Printf("register commands in %s: %v", g.ID, err)
			}
		}
	}
	log.Printf("config reloaded: %d server(s)", len(merged.Guilds))
	b.modLogAll(ctx, fmt.Sprintf("Config reloaded: %d server(s).", len(merged.Guilds)))
}
