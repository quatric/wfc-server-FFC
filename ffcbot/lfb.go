package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"
)

// "Looking for battle" board (batch 17b, owner). `/setup lfb_channel:#x` posts ONE message there (batch 19: not pinned;
// it is kept the channel's last message, sticky.go) with the buttons **I want to battle**, **Stop looking** and, in
// servers that ping, **🔔 Battle pings**. The message lists everyone looking right now (every server's players: the list
// is global, the names are this server's), with the friend code of the linked profile they picked and how long they
// have been waiting (a Discord relative time, which counts up by itself), and "N online" from the status poll
// (status.go).
//   - An entry lasts LFBFor (30 minutes), or ends sooner with **Stop looking** or when a battle of that player is
//     recorded (pollBattles; a connect-and-drop under 2 minutes doesn't count).
//   - The message is edited in place, at most once per lfbDebounce and only when its text changes; a deleted board
//     is posted again.
//   - Pings: an opt-in role (lfb.ping_role, default "Battle pings"; created when missing, never mentionable, members
//     toggle it with the 🔔 button). When someone STARTS looking, the board's channel gets one short message that
//     pings that role, at most once per LFBPingEvery (15 minutes) per server, and only in servers that ping
//     (lfb.pings; default on in the main server, off in offshoots) and where the role exists. Nobody else is
//     pinged, and the bot never DMs.
//   - Banned players can't be listed; a player needs a linked profile.

const (
	LFBFor       = 30 * time.Minute
	LFBPingEvery = 15 * time.Minute
	lfbDebounce  = 3 * time.Second
	lfbPrefix    = "lfb:"
	lfbMaxShown  = 25 // entries listed on the board (the rest as "and N more")
)

// LFBBoardText: the board message. names = display names in that server; online < 0 = the game server isn't
// answering.
func LFBBoardText(es []LFBEntry, names map[string]string, online int) string {
	var sb strings.Builder
	sb.WriteString("## 🎮 Looking for a battle\n")
	if online >= 0 {
		fmt.Fprintf(&sb, "🟢 **%d online** on the game server right now\n", online)
	} else {
		sb.WriteString("⚪ Online count: the game server isn't answering right now\n")
	}
	if len(es) == 0 {
		sb.WriteString("Nobody is looking right now. Press **I want to battle** to be the first!\n")
	} else {
		fmt.Fprintf(&sb, "**%s:**\n", plural(len(es), "player looking", "players looking"))
		for k, e := range es {
			if k == lfbMaxShown {
				fmt.Fprintf(&sb, "…and %d more\n", len(es)-k)
				break
			}
			name := escapeName(names[e.DiscordID])
			if ign := strings.TrimSpace(e.Name); ign != "" && !strings.EqualFold(ign, strings.TrimSpace(names[e.DiscordID])) {
				name += " (" + escapeName(ign) + ")"
			}
			fmt.Fprintf(&sb, "• **%s** · `%s` · waiting since %s\n", name, fmtFC(e.FriendCode), ts(e.Since, "R"))
		}
	}
	fmt.Fprintf(&sb, "-# Press **I want to battle** to be listed with your friend code for %d minutes. You leave the list "+
		"when you press **Stop looking** or when your next battle is posted.", int(LFBFor/time.Minute))
	return truncRunes(sb.String(), 1990)
}

// LFBButtons: the board's buttons (the 🔔 toggle only where the server pings).
func LFBButtons(pings bool) []discordgo.MessageComponent {
	row := []discordgo.MessageComponent{
		discordgo.Button{Label: "I want to battle", Style: discordgo.SuccessButton, CustomID: lfbPrefix + "on"},
		discordgo.Button{Label: "Stop looking", Style: discordgo.SecondaryButton, CustomID: lfbPrefix + "off"},
	}
	if pings {
		row = append(row, discordgo.Button{Label: "🔔 Battle pings", Style: discordgo.SecondaryButton, CustomID: lfbPrefix + "ping"})
	}
	return []discordgo.MessageComponent{discordgo.ActionsRow{Components: row}}
}

// LFBPingText: the short message that pings the role when someone starts looking.
func LFBPingText(name, roleID string) string {
	return fmt.Sprintf("🎮 **%s** is looking for a battle! <@&%s> · friend code on the board above", escapeName(name), roleID)
}

// ---------------------------------------------------------------- board messages

// lfbDirty asks for a board refresh: after lfbDebounce (several changes in that time make one edit), at once in tests.
func (b *Bot) lfbDirty() {
	if b.store == nil {
		return // tests without a database (status.go tests)
	}
	st := &b.b17
	st.mu.Lock()
	if st.sync {
		st.mu.Unlock()
		b.lfbRefresh()
		return
	}
	if st.timer == nil {
		st.timer = time.AfterFunc(lfbDebounce, func() {
			st.mu.Lock()
			st.timer = nil
			st.mu.Unlock()
			b.lfbRefresh()
		})
	}
	st.mu.Unlock()
}

// lfbSetOnline: the status poll's count; the boards follow when it changed.
func (b *Bot) lfbSetOnline(n int, ok bool) {
	st := &b.b17
	st.mu.Lock()
	changed := st.online != n || st.onlineOK != ok
	st.online, st.onlineOK = n, ok
	st.mu.Unlock()
	if changed {
		b.lfbDirty()
	}
}

// lfbTick (every minute): drop expired entries; the first tick after a start refreshes every board once.
func (b *Bot) lfbTick() {
	ctx, cancel := b.ctx()
	defer cancel()
	n, err := b.store.ExpireLFB(ctx, b.now())
	if err != nil {
		log.Printf("lfb expire: %v", err)
		return
	}
	b.b17.mu.Lock()
	first := !b.b17.started
	b.b17.started = true
	b.b17.mu.Unlock()
	if n > 0 || first {
		b.lfbDirty()
	}
}

// lfbBattle: a battle between a and c that ended at `ended` was recorded; they are no longer looking (an entry made
// after that battle ended stays: a late poll doesn't remove a new entry).
func (b *Bot) lfbBattle(ctx context.Context, a, c string, ended time.Time) {
	if n, err := b.store.RemoveLFBBefore(ctx, ended, a, c); err != nil {
		log.Printf("lfb battle: %v", err)
	} else if n > 0 {
		b.lfbDirty()
	}
}

// lfbRefresh edits every server's board when its text changed.
func (b *Bot) lfbRefresh() {
	st := &b.b17
	st.refreshMu.Lock()
	defer st.refreshMu.Unlock()
	ctx, cancel := b.ctx()
	defer cancel()
	es, online, err := b.lfbState(ctx)
	if err != nil {
		log.Printf("lfb entries: %v", err)
		return
	}
	for _, g := range b.guildList() {
		ch, _ := b.store.Meta(ctx, "lfb_channel:"+g.GuildID)
		if ch == "" {
			continue
		}
		g := g
		b.lfbPublish(ctx, &g, ch, b.lfbText(&g, es, online), b.cfg().LFBPings(&g))
	}
}

// lfbState: everyone looking now and the online count (-1: the game server isn't answering).
func (b *Bot) lfbState(ctx context.Context) ([]LFBEntry, int, error) {
	es, err := b.store.LFBEntries(ctx, b.now())
	if err != nil {
		return nil, 0, err
	}
	st := &b.b17
	st.mu.Lock()
	online := st.online
	if !st.onlineOK {
		online = -1
	}
	st.mu.Unlock()
	return es, online, nil
}

// lfbText: g's board text (the names as shown in that server).
func (b *Bot) lfbText(g *GuildConfig, es []LFBEntry, online int) string {
	names := map[string]string{}
	for k, e := range es {
		if k < lfbMaxShown {
			names[e.DiscordID] = b.displayName(g.GuildID, e.DiscordID)
		}
	}
	return LFBBoardText(es, names, online)
}

// lfbKey: what lfbPublish compares to skip an edit that changes nothing.
func lfbKey(text string, pings bool) string { return text + "\x00" + strconv.FormatBool(pings) }

// lfbPublish edits the server's board (or posts it when there is none or it was deleted; batch 19: not pinned, it
// stays the channel's last message, sticky.go). Caller holds refreshMu.
func (b *Bot) lfbPublish(ctx context.Context, g *GuildConfig, ch, text string, pings bool) {
	st := &b.b17
	key := lfbKey(text, pings)
	msgID, _ := b.store.Meta(ctx, "lfb_msg:"+g.GuildID)
	st.mu.Lock()
	if st.shown == nil {
		st.shown = map[string]string{}
	}
	same := msgID != "" && st.shown[g.GuildID] == key
	st.mu.Unlock()
	if same {
		return
	}
	comps := LFBButtons(pings)
	if msgID != "" {
		_, err := b.s.ChannelMessageEditComplex(&discordgo.MessageEdit{ID: msgID, Channel: ch, Content: &text, Components: &comps,
			AllowedMentions: noMentions()})
		if err == nil {
			st.mu.Lock()
			st.shown[g.GuildID] = key
			st.mu.Unlock()
			return
		}
		var re *discordgo.RESTError
		if !errors.As(err, &re) || re.Response == nil || re.Response.StatusCode != http.StatusNotFound {
			log.Printf("lfb board edit in %s: %v", g.GuildID, err) // tried again at the next change or tick
			return
		}
	}
	msg, err := b.s.ChannelMessageSendComplex(ch, &discordgo.MessageSend{Content: text, Components: comps, AllowedMentions: noMentions()})
	if err != nil {
		log.Printf("lfb board post in %s: %v", g.GuildID, err)
		return
	}
	_ = b.store.SetMeta(ctx, "lfb_msg:"+g.GuildID, msg.ID)
	st.mu.Lock()
	st.shown[g.GuildID] = key
	st.mu.Unlock()
}

// lfbSetup (/setup lfb_channel): stores the channel, removes the old board (best effort), posts the new one now and,
// in a server that pings, makes sure the ping role exists. Returns the /setup reply line.
func (b *Bot) lfbSetup(g *GuildConfig, ch string) string {
	if ch == "" {
		return "Looking-for-battle board: pick a text channel."
	}
	ctx, cancel := b.ctx()
	defer cancel()
	oldCh, _ := b.store.Meta(ctx, "lfb_channel:"+g.GuildID)
	oldMsg, _ := b.store.Meta(ctx, "lfb_msg:"+g.GuildID)
	if oldCh != ch {
		if err := b.store.SetMeta(ctx, "lfb_channel:"+g.GuildID, ch); err != nil {
			return "Looking-for-battle board: couldn't save that. Try again."
		}
		_ = b.store.SetMeta(ctx, "lfb_msg:"+g.GuildID, "")
		if oldCh != "" && oldMsg != "" {
			_ = b.s.ChannelMessageDelete(oldCh, oldMsg)
		}
	}
	b.b17.refreshMu.Lock()
	b.b17.mu.Lock()
	delete(b.b17.shown, g.GuildID)
	b.b17.mu.Unlock()
	b.b17.refreshMu.Unlock()
	line := "Looking-for-battle board: <#" + ch + ">"
	if b.cfg().LFBPings(g) {
		if role := b.lfbRole(ctx, g.GuildID, true); role != "" {
			line += " · pings <@&" + role + "> (members opt in with the 🔔 button; at most once per 15 minutes; I need **Mention All Roles** in that channel)"
		} else {
			line += " · pings: couldn't create the \"" + escapeName(b.cfg().LFBPingRole()) + "\" role (I need Manage Roles)"
		}
	} else {
		line += " · no pings in this server"
	}
	b.lfbRefresh()
	return line
}

// lfbRole: the ping role's id in guild: the stored one if it still exists, else a role with the configured name,
// else (create) a new one, never mentionable by members. "" when none.
func (b *Bot) lfbRole(ctx context.Context, guildID string, create bool) string {
	roles, err := b.s.GuildRoles(guildID)
	if err != nil {
		log.Printf("lfb roles in %s: %v", guildID, err)
		return ""
	}
	stored, _ := b.store.Meta(ctx, "lfb_role:"+guildID)
	name := b.cfg().LFBPingRole()
	byName := ""
	for _, r := range roles {
		if r.ID == stored && stored != "" {
			return stored
		}
		if r.Name == name && byName == "" {
			byName = r.ID
		}
	}
	id := byName
	if id == "" {
		if !create {
			return ""
		}
		hoist, mentionable := false, false
		r, err := b.s.GuildRoleCreate(guildID, &discordgo.RoleParams{Name: name, Hoist: &hoist, Mentionable: &mentionable})
		if err != nil {
			log.Printf("lfb ping role in %s: %v", guildID, err)
			return ""
		}
		id = r.ID
	}
	_ = b.store.SetMeta(ctx, "lfb_role:"+guildID, id)
	return id
}

// lfbPing: someone started looking: one ping per server that pings, has the role and hasn't pinged in LFBPingEvery.
func (b *Bot) lfbPing(ctx context.Context, user string) {
	b.b17.pingMu.Lock()
	defer b.b17.pingMu.Unlock()
	now := b.now()
	for _, g := range b.guildList() {
		g := g
		if !b.cfg().LFBPings(&g) {
			continue
		}
		ch, _ := b.store.Meta(ctx, "lfb_channel:"+g.GuildID)
		if ch == "" {
			continue
		}
		if last, _ := b.store.Meta(ctx, "lfb_ping_last:"+g.GuildID); last != "" {
			if t, err := strconv.ParseInt(last, 10, 64); err == nil && now.Sub(time.Unix(t, 0)) < LFBPingEvery {
				continue
			}
		}
		role := b.lfbRole(ctx, g.GuildID, false)
		if role == "" {
			continue // the role doesn't exist (anymore): no ping
		}
		if _, err := b.postMessage(ch, &discordgo.MessageSend{Content: LFBPingText(b.displayName(g.GuildID, user), role),
			AllowedMentions: &discordgo.MessageAllowedMentions{Roles: []string{role}}}); err != nil {
			log.Printf("lfb ping in %s: %v", g.GuildID, err)
			continue
		}
		_ = b.store.SetMeta(ctx, "lfb_ping_last:"+g.GuildID, strconv.FormatInt(now.Unix(), 10))
	}
}

// ---------------------------------------------------------------- buttons

// onLFBButton: lfb:on, lfb:pick (the profile menu), lfb:off, lfb:ping.
func (b *Bot) onLFBButton(i *discordgo.InteractionCreate, g *GuildConfig, id string) {
	user := i.Member.User.ID
	switch strings.TrimPrefix(id, lfbPrefix) {
	case "on":
		b.defer_(i, true)
		ctx, cancel := b.ctx()
		defer cancel()
		if b.bannedSet(ctx)[user] {
			b.editReply(i, "You can't use the board while your profile is banned.")
			return
		}
		ps, err := b.api.Profiles(ctx, user)
		if err != nil {
			b.editReply(i, "The game server didn't answer. Try again in a minute.")
			return
		}
		switch len(ps) {
		case 0:
			b.editReply(i, "Link your game first: "+linkWhere(g)+" with your friend code. Then press **I want to battle** again.")
		case 1:
			b.editReply(i, b.lfbAdd(ctx, user, ps[0]))
		default:
			var opts []discordgo.SelectMenuOption
			for k, p := range ps {
				if k == 25 {
					break
				}
				opts = append(opts, discordgo.SelectMenuOption{Label: label(p.Name), Description: fmtFC(p.FriendCode),
					Value: strconv.FormatUint(uint64(p.ProfileID), 10)})
			}
			b.editReplyComps(i, "Which profile do you want to battle with? Its friend code goes on the board.",
				[]discordgo.MessageComponent{discordgo.ActionsRow{Components: []discordgo.MessageComponent{
					discordgo.SelectMenu{CustomID: lfbPrefix + "pick", Placeholder: "Pick a profile", Options: opts}}}})
		}
	case "pick":
		b.ackUpdate(i)
		ctx, cancel := b.ctx()
		defer cancel()
		vals := i.MessageComponentData().Values
		ps, err := b.api.Profiles(ctx, user)
		if err != nil || len(vals) != 1 {
			b.editReplyComps(i, "The game server didn't answer. Press **I want to battle** again in a minute.", []discordgo.MessageComponent{})
			return
		}
		for _, p := range ps {
			if strconv.FormatUint(uint64(p.ProfileID), 10) == vals[0] {
				b.editReplyComps(i, b.lfbAdd(ctx, user, p), []discordgo.MessageComponent{})
				return
			}
		}
		b.editReplyComps(i, "That profile isn't linked to you any more.", []discordgo.MessageComponent{})
	case "off":
		ctx, cancel := b.ctx()
		defer cancel()
		n, err := b.store.RemoveLFB(ctx, user)
		switch {
		case err != nil:
			b.replyEphemeral(i, "Couldn't save that. Try again.")
		case n == 0:
			b.replyEphemeral(i, "You weren't on the board.")
		default:
			b.lfbDirty()
			b.replyEphemeral(i, "You're off the board. Thanks!")
		}
	case "ping":
		b.defer_(i, true)
		ctx, cancel := b.ctx()
		defer cancel()
		if !b.cfg().LFBPings(g) {
			b.editReply(i, "This server doesn't use battle pings.")
			return
		}
		role := b.lfbRole(ctx, g.GuildID, true)
		if role == "" {
			b.editReply(i, "The battle-ping role isn't set up. Ask a server admin (I need Manage Roles).")
			return
		}
		has := false
		for _, r := range i.Member.Roles {
			if r == role {
				has = true
			}
		}
		var err error
		text := "🔔 Battle pings **on**: you'll be pinged here when someone starts looking for a battle (at most once every 15 minutes). Press again to turn them off."
		if has {
			err = b.s.GuildMemberRoleRemove(g.GuildID, user, role)
			text = "🔕 Battle pings **off**."
		} else {
			err = b.s.GuildMemberRoleAdd(g.GuildID, user, role)
		}
		if err != nil {
			log.Printf("lfb ping role toggle in %s: %v", g.GuildID, err)
			text = "Couldn't change your role. Ask a server admin (my role must be above the battle-ping role)."
		}
		b.editReply(i, text)
	}
}

// lfbAdd lists user with profile p for LFBFor; a new entry pings. Returns the private answer.
func (b *Bot) lfbAdd(ctx context.Context, user string, p Profile) string {
	now := b.now()
	fresh, err := b.store.SetLFB(ctx, LFBEntry{DiscordID: user, ProfileID: p.ProfileID, Name: p.Name, FriendCode: p.FriendCode,
		Since: now, ExpiresAt: now.Add(LFBFor)})
	if err != nil {
		log.Printf("lfb add: %v", err)
		return "Couldn't save that. Try again."
	}
	b.lfbDirty()
	if fresh {
		b.lfbPing(ctx, user)
	}
	return fmt.Sprintf("You're on the board for %d minutes with **%s** (`%s`). Press **Stop looking** when you're done; "+
		"you also leave the list when your next battle is posted.", int(LFBFor/time.Minute), escapeName(p.Name), fmtFC(p.FriendCode))
}
