package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/bwmarrin/discordgo"
)

// Batch 18: /setup create_channels end to end, against the throwaway Postgres (FFCBOT_TEST_PG), a fake game server
// and a fake Discord that knows the bot's roles and creates channels.

// fakeGuild18: a fake Discord for create_channels. The bot ("app") holds botrole with perms; channels lists the
// server's channels; a channel whose name is in fail is refused (403).
type fakeGuild18 struct {
	*fakeDiscord
	mu       sync.Mutex
	perms    int64
	channels string
	fail     map[string]bool
	next     int
	created  []createdChannel18
}

type createdChannel18 struct {
	ID, Name, Parent string
	Type             int
	Overwrites       []*discordgo.PermissionOverwrite
}

func (f *fakeGuild18) RoundTrip(r *http.Request) (*http.Response, error) {
	var body []byte
	if r.Body != nil {
		body, _ = io.ReadAll(r.Body)
	}
	f.fakeDiscord.mu.Lock()
	f.fakeDiscord.calls = append(f.fakeDiscord.calls, discordCall{r.Method, r.URL.Path, string(body)})
	f.fakeDiscord.mu.Unlock()
	f.mu.Lock()
	defer f.mu.Unlock()
	path := strings.TrimPrefix(r.URL.Path, "/api/v9")
	reply := func(code int, out string) (*http.Response, error) {
		return &http.Response{StatusCode: code, Header: http.Header{"Content-Type": {"application/json"}},
			Body: io.NopCloser(strings.NewReader(out)), Request: r}, nil
	}
	parts := strings.Split(path, "/")
	switch {
	case r.Method == "GET" && len(parts) == 5 && parts[1] == "guilds" && parts[3] == "members" && parts[4] == "app":
		return reply(200, `{"user":{"id":"app"},"roles":["botrole"]}`)
	case r.Method == "GET" && len(parts) == 4 && parts[1] == "guilds" && parts[3] == "roles":
		return reply(200, fmt.Sprintf(`[{"id":"%s","name":"@everyone","permissions":"0"},{"id":"botrole","name":"FFC BOT","permissions":"%d"}]`, parts[2], f.perms))
	case r.Method == "POST" && len(parts) == 4 && parts[1] == "guilds" && parts[3] == "roles":
		return reply(200, `{"id":"pingrole","name":"Battle pings"}`)
	case r.Method == "GET" && len(parts) == 4 && parts[1] == "guilds" && parts[3] == "channels":
		if f.channels == "" {
			return reply(200, `[]`)
		}
		return reply(200, f.channels)
	case r.Method == "POST" && len(parts) == 4 && parts[1] == "guilds" && parts[3] == "channels":
		var d struct {
			Name       string                           `json:"name"`
			Type       int                              `json:"type"`
			Parent     string                           `json:"parent_id"`
			Overwrites []*discordgo.PermissionOverwrite `json:"permission_overwrites"`
		}
		_ = json.Unmarshal(body, &d)
		if f.fail[d.Name] {
			return reply(403, `{"message":"Missing Permissions","code":50013}`)
		}
		f.next++
		id := fmt.Sprintf("new%d", f.next)
		f.created = append(f.created, createdChannel18{ID: id, Name: d.Name, Parent: d.Parent, Type: d.Type, Overwrites: d.Overwrites})
		return reply(200, fmt.Sprintf(`{"id":"%s","name":"%s","type":%d}`, id, d.Name, d.Type))
	case r.Method == "POST" && strings.HasSuffix(path, "/messages"):
		f.next++
		return reply(200, fmt.Sprintf(`{"id":"m%d","channel_id":"%s"}`, f.next, parts[2]))
	}
	return reply(200, `{"id":"1","channel_id":"c"}`)
}

func (f *fakeGuild18) made() []createdChannel18 {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]createdChannel18(nil), f.created...)
}

func (f *fakeGuild18) byName(name string) *createdChannel18 {
	for _, c := range f.made() {
		if c.Name == name {
			c := c
			return &c
		}
	}
	return nil
}

// allCreatePerms: what the bot needs for every channel of the main server.
const allCreatePerms = discordgo.PermissionManageChannels | discordgo.PermissionManageRoles | discordgo.PermissionViewChannel |
	discordgo.PermissionSendMessages | discordgo.PermissionEmbedLinks | discordgo.PermissionReadMessageHistory |
	discordgo.PermissionCreatePublicThreads | discordgo.PermissionCreatePrivateThreads | discordgo.PermissionSendMessagesInThreads |
	discordgo.PermissionMentionEveryone | discordgo.PermissionManageMessages

func bot18(t *testing.T) (*Bot, *fakeGuild18, *fakeServer, *Store) {
	t.Helper()
	b, _, fs, s := dbBot(t)
	ctx := context.Background()
	for _, tb := range tables17b {
		if _, err := s.pool.Exec(ctx, "DELETE FROM "+tb); err != nil {
			t.Fatal(err)
		}
	}
	fg := &fakeGuild18{fakeDiscord: &fakeDiscord{}, perms: allCreatePerms, fail: map[string]bool{}}
	b.s.Client = &http.Client{Transport: fg}
	b.b17.sync = true
	b.noPace = true
	now := time.Date(2026, 12, 12, 20, 0, 0, 0, time.UTC)
	b.now = func() time.Time { return now }
	fs.answers["/api/ffc/bot/status"] = answer(200, `{"online":3,"battling":1}`)
	t.Cleanup(func() { // the status poll and the dashboard refresh /setup starts in the background
		b.status.mu.Lock()
		b.status.mu.Unlock()
		b.dash.run.Lock()
		b.dash.run.Unlock()
	})
	return b, fg, fs, s
}

func boolOpt18(name string, v bool) *discordgo.ApplicationCommandInteractionDataOption {
	return &discordgo.ApplicationCommandInteractionDataOption{Name: name, Type: discordgo.ApplicationCommandOptionBoolean, Value: v}
}

var cchID = regexp.MustCompile(`cch:(go|no):[0-9]+:[0-9]+`)

// preview18 runs /setup create_channels:True and returns the answer and the Create button's id.
func preview18(t *testing.T, b *Bot, fg *fakeGuild18, guild string, m *discordgo.Member) (string, string) {
	t.Helper()
	b.onInteraction(b.s, slash(guild, m, "setup", boolOpt18("create_channels", true)))
	calls := fg.take()
	noDMs(t, calls)
	if !deferKind(t, calls) {
		t.Fatal("preview not private", sentText(calls))
	}
	if n := countCalls(calls, "POST", "/guilds/"+guild+"/channels"); n != 0 {
		t.Fatal("created before Create", sentText(calls))
	}
	goID, out := "", ""
	for _, c := range callsTo(calls, "PATCH", "/webhooks/app/tok/messages/@original") {
		var m struct {
			Content string `json:"content"`
		}
		if err := json.Unmarshal([]byte(c.Body), &m); err != nil {
			t.Fatal(err)
		}
		out += m.Content + "\n"
	}
	for _, id := range cchID.FindAllString(sentText(calls), -1) {
		if strings.HasPrefix(id, "cch:go:") {
			goID = id
		}
	}
	return out, goID
}

func waitMeta18(t *testing.T, s *Store, key string) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		if v, _ := s.Meta(context.Background(), key); v != "" {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("never set:", key)
		}
	}
}

// The main server: preview of only the unset settings, only the asking admin can confirm, then every missing
// channel with its overwrites, the settings assigned through /setup's own code, the boards posted, one mod-log line.
func TestCreateChannelsMainPostgres(t *testing.T) {
	b, fg, _, s := bot18(t)
	ctx := context.Background()
	if err := s.SetMeta(ctx, "lfb_channel:"+testMain, "oldlfb"); err != nil { // already set: left alone
		t.Fatal(err)
	}
	out, goID := preview18(t, b, fg, testMain, admin("9"))
	for _, want := range []string{"#links", "Get started panel", "#leaderboard", "live leaderboard", "#status", "#tournaments",
		"#mod-queue", "#mod-dashboard", "a new category", "<@&mods>", "battle reports <#battles>", "mod log <#modlog>", "<#oldlfb>"} {
		if !strings.Contains(out, want) {
			t.Fatalf("%q missing: %s", want, out)
		}
	}
	for _, not := range []string{"#battle-reports", "#mod-log", "#looking-for-battle", "No mod role"} {
		if strings.Contains(out, not) {
			t.Fatalf("%q in the preview: %s", not, out)
		}
	}
	if goID == "" || !strings.Contains(goID, ":9:") {
		t.Fatal(out)
	}
	// Another admin, or the asker without Manage Server, can't press it.
	b.onInteraction(b.s, button(testMain, admin("8"), goID))
	if out := sentText(fg.take()); !strings.Contains(out, "isn't yours") || strings.Contains(out, "/channels ") {
		t.Fatal(out)
	}
	b.onInteraction(b.s, button(testMain, member("9"), goID))
	if out := sentText(fg.take()); !strings.Contains(out, "Manage Server") {
		t.Fatal(out)
	}
	if len(fg.made()) != 0 {
		t.Fatal(fg.made())
	}

	b.onInteraction(b.s, button(testMain, admin("9"), goID))
	calls := fg.take()
	noDMs(t, calls)
	var names []string
	for _, c := range fg.made() {
		names = append(names, c.Name)
	}
	if strings.Join(names, ",") != "FFC BOT,links,leaderboard,status,tournaments,mod-queue,mod-dashboard" {
		t.Fatal(names)
	}
	cat := fg.byName("FFC BOT")
	if cat.Type != int(discordgo.ChannelTypeGuildCategory) || len(cat.Overwrites) != 0 {
		t.Fatal(cat)
	}
	links, lb, status, trn, mq, dash := fg.byName("links"), fg.byName("leaderboard"), fg.byName("status"), fg.byName("tournaments"),
		fg.byName("mod-queue"), fg.byName("mod-dashboard")
	for _, c := range []*createdChannel18{links, lb, status, trn, mq, dash} {
		if c.Parent != cat.ID || c.Type != int(discordgo.ChannelTypeGuildText) {
			t.Fatal(c)
		}
	}
	for _, c := range []*createdChannel18{links, lb, status, trn} { // public read-only
		ev, bot := overwriteOf(c.Overwrites, testMain), overwriteOf(c.Overwrites, "app")
		if ev == nil || ev.Deny&discordgo.PermissionSendMessages == 0 || ev.Deny&discordgo.PermissionViewChannel != 0 || ev.Allow != 0 ||
			bot == nil || bot.Type != discordgo.PermissionOverwriteTypeMember || bot.Allow&discordgo.PermissionSendMessages == 0 || len(c.Overwrites) != 2 {
			t.Fatalf("%s: %+v %+v", c.Name, ev, bot)
		}
	}
	if bot := overwriteOf(trn.Overwrites, "app"); bot.Allow&discordgo.PermissionCreatePrivateThreads == 0 {
		t.Fatal(bot)
	}
	for _, c := range []*createdChannel18{mq, dash} { // mods only
		ev, mod, bot := overwriteOf(c.Overwrites, testMain), overwriteOf(c.Overwrites, testModRole), overwriteOf(c.Overwrites, "app")
		if ev == nil || ev.Deny != discordgo.PermissionViewChannel || mod == nil || mod.Allow&discordgo.PermissionViewChannel == 0 ||
			bot == nil || bot.Allow&discordgo.PermissionViewChannel == 0 {
			t.Fatalf("%s: %+v", c.Name, c.Overwrites)
		}
	}
	// The settings: new ones assigned, the ones already set untouched.
	g := b.guild(testMain)
	if g.LinksChannel != links.ID || g.LeaderboardChannel != lb.ID || g.TournamentChannel != trn.ID || g.ModQueueChannel != mq.ID ||
		g.BattleChannel != "battles" || g.LogChannel != "modlog" || g.ModRole != testModRole {
		t.Fatalf("%+v", g)
	}
	for key, want := range map[string]string{metaPanelChannel + testMain: links.ID, metaLiveChannel + testMain: lb.ID,
		"status_channel:" + testMain: status.ID, "dashboard_channel:" + testMain: dash.ID, "lfb_channel:" + testMain: "oldlfb"} {
		if v, _ := s.Meta(ctx, key); v != want {
			t.Fatalf("%s = %q, want %q", key, v, want)
		}
	}
	// The panel and the live leaderboard were posted like /setup does; the status embed and the dashboard follow.
	if countCalls(calls, "POST", "/channels/"+links.ID+"/messages") != 1 || countCalls(calls, "PUT", "/channels/"+links.ID+"/pins/") != 0 {
		t.Fatal("panel", sentText(calls))
	}
	if countCalls(calls, "POST", "/channels/"+lb.ID+"/messages") != 1 {
		t.Fatal("live board", sentText(calls))
	}
	waitMeta18(t, s, "status_msg:"+testMain)
	waitMeta18(t, s, "dashboard_msg:"+testMain)
	// One mod-log line, no pings anywhere.
	logs := 0
	for _, c := range callsTo(calls, "POST", "/channels/modlog/messages") {
		if strings.Contains(c.Body, "create_channels") {
			logs++
		}
	}
	if logs != 1 {
		t.Fatal("mod log", sentText(calls))
	}
	for _, c := range calls {
		if c.Method == "POST" && strings.HasSuffix(c.Path, "/messages") {
			if parse, users, roles, ok := allowed(t, c.Body); ok && (len(parse) > 0 || len(users) > 0 || len(roles) > 0) {
				t.Fatal("ping:", c)
			}
		}
	}
	final := sentText(callsTo(calls, "PATCH", "/webhooks/app/tok2/messages/@original"))
	if !strings.Contains(final, "Created 6 channels") || !strings.Contains(final, "FFC BOT settings for this server") ||
		!strings.Contains(final, `"components":[]`) {
		t.Fatal(final)
	}
	// Run again: nothing left to create.
	fg.take() // the background status embed and dashboard posts
	out, goID = preview18(t, b, fg, testMain, admin("9"))
	if goID != "" || !strings.Contains(out, "nothing to create") {
		t.Fatal(out)
	}
}

// Batch 21: an offshoot gets the same full set as any server (panel, status embed and mod dashboard included), in its
// existing FFC BOT category; with lfb.pings off its board doesn't ping, so no Mention All Roles.
func TestCreateChannelsOffshootPostgres(t *testing.T) {
	b, fg, _, s := bot18(t)
	b.cfg().LFB.Pings = map[string]bool{testOff: false}
	fg.channels = `[{"id":"cat1","name":"ffc bot","type":4},{"id":"x","name":"general","type":0}]`
	fg.perms = allCreatePerms &^ (discordgo.PermissionMentionEveryone | discordgo.PermissionManageMessages)
	out, goID := preview18(t, b, fg, testOff, admin("9"))
	if !strings.Contains(out, "the existing category") || !strings.Contains(out, "#status") || !strings.Contains(out, "dashboard") ||
		!strings.Contains(out, "Get started panel") || !strings.Contains(out, "Manage Messages") {
		t.Fatal(out)
	}
	b.onInteraction(b.s, button(testOff, admin("9"), goID))
	calls := fg.take()
	noDMs(t, calls)
	var names []string
	for _, c := range fg.made() {
		names = append(names, c.Name)
		if c.Parent != "cat1" {
			t.Fatal(c)
		}
	}
	if strings.Join(names, ",") != "links,battle-reports,leaderboard,status,tournaments,looking-for-battle,mod-queue,mod-dashboard" {
		t.Fatal(names)
	}
	lfb := fg.byName("looking-for-battle")
	if bot := overwriteOf(lfb.Overwrites, "app"); bot.Allow&(discordgo.PermissionMentionEveryone|discordgo.PermissionManageMessages) != 0 {
		t.Fatal(bot)
	}
	g := b.guild(testOff)
	if g.BattleChannel != fg.byName("battle-reports").ID || g.LogChannel != "offlog" {
		t.Fatalf("%+v", g)
	}
	ctx := context.Background()
	if v, _ := s.Meta(ctx, "lfb_channel:"+testOff); v != lfb.ID {
		t.Fatal(v)
	}
	for k, want := range map[string]string{"status_channel:": fg.byName("status").ID, "dashboard_channel:": fg.byName("mod-dashboard").ID,
		metaPanelChannel: fg.byName("links").ID} {
		if v, _ := s.Meta(ctx, k+testOff); v != want {
			t.Fatal(k, v, want)
		}
	}
	waitMeta18(t, s, "status_msg:"+testOff)
	waitMeta18(t, s, "dashboard_msg:"+testOff)
	if !strings.Contains(sentText(callsTo(calls, "POST", "/channels/offlog/messages")), "create_channels") {
		t.Fatal(sentText(calls))
	}
}

// Missing permissions: the answer names them and nothing is created, at the preview and again at Create.
func TestCreateChannelsMissingPermsPostgres(t *testing.T) {
	b, fg, _, _ := bot18(t)
	fg.perms = allCreatePerms &^ (discordgo.PermissionManageRoles | discordgo.PermissionMentionEveryone)
	out, goID := preview18(t, b, fg, testMain, admin("9"))
	if goID != "" || !strings.Contains(out, "**Manage Roles**, **Mention @everyone, @here, and All Roles**") ||
		!strings.Contains(out, "Nothing was created") {
		t.Fatal(out)
	}
	// Taken away between the preview and Create.
	fg.perms = allCreatePerms
	_, goID = preview18(t, b, fg, testMain, admin("9"))
	fg.perms = allCreatePerms &^ discordgo.PermissionManageChannels
	b.onInteraction(b.s, button(testMain, admin("9"), goID))
	if out := sentText(fg.take()); !strings.Contains(out, "**Manage Channels**") || len(fg.made()) != 0 {
		t.Fatal(out)
	}
	// Cancel and an expired preview create nothing either.
	fg.perms = allCreatePerms
	_, goID = preview18(t, b, fg, testMain, admin("9"))
	b.onInteraction(b.s, button(testMain, admin("9"), strings.Replace(goID, "cch:go:", "cch:no:", 1)))
	if out := sentText(fg.take()); !strings.Contains(out, "Cancelled") || len(fg.made()) != 0 {
		t.Fatal(out)
	}
	later := b.now().Add(createChannelsTTL + time.Minute)
	b.now = func() time.Time { return later }
	b.onInteraction(b.s, button(testMain, admin("9"), goID))
	if out := sentText(fg.take()); !strings.Contains(out, "expired") || len(fg.made()) != 0 {
		t.Fatal(out)
	}
	// Mixed with other options: refused, nothing changed.
	b.onInteraction(b.s, slash(testMain, admin("9"), "setup", boolOpt18("create_channels", true), chanOpt("links_channel", "x")))
	if out := sentText(fg.take()); !strings.Contains(out, "on its own") || len(fg.made()) != 0 {
		t.Fatal(out)
	}
}

// A failure halfway: what was created is assigned and listed, the rest stays unset; the next run creates the rest.
func TestCreateChannelsPartialFailurePostgres(t *testing.T) {
	b, fg, _, s := bot18(t)
	ctx := context.Background()
	fg.fail["status"] = true
	_, goID := preview18(t, b, fg, testMain, admin("9"))
	b.onInteraction(b.s, button(testMain, admin("9"), goID))
	calls := fg.take()
	var names []string
	for _, c := range fg.made() {
		names = append(names, c.Name)
	}
	if strings.Join(names, ",") != "FFC BOT,links,leaderboard" {
		t.Fatal(names)
	}
	final := sentText(callsTo(calls, "PATCH", "/webhooks/app/tok2/messages/@original"))
	for _, want := range []string{"Created 2 channels", "Not created", "Missing Permissions", "#status", "#tournaments", "#looking-for-battle",
		"#mod-queue", "#mod-dashboard"} {
		if !strings.Contains(final, want) {
			t.Fatalf("%q missing: %s", want, final)
		}
	}
	g := b.guild(testMain)
	if g.LinksChannel != fg.byName("links").ID || g.LeaderboardChannel != fg.byName("leaderboard").ID || g.TournamentChannel != "" || g.ModQueueChannel != "" {
		t.Fatalf("%+v", g)
	}
	for _, k := range []string{"status_channel:", "dashboard_channel:", "lfb_channel:"} {
		if v, _ := s.Meta(ctx, k+testMain); v != "" {
			t.Fatal(k, "points at a channel that wasn't created:", v)
		}
	}
	if !strings.Contains(sentText(callsTo(calls, "POST", "/channels/modlog/messages")), "not created") {
		t.Fatal(sentText(calls))
	}
	// Fixed: the next run offers only what's still missing and reuses the category.
	delete(fg.fail, "status")
	fg.channels = fmt.Sprintf(`[{"id":"%s","name":"FFC BOT","type":4}]`, fg.byName("FFC BOT").ID)
	out, goID := preview18(t, b, fg, testMain, admin("9"))
	if strings.Contains(out, "#links") || strings.Contains(out, "#leaderboard") || !strings.Contains(out, "#status") || !strings.Contains(out, "the existing category") {
		t.Fatal(out)
	}
	b.onInteraction(b.s, button(testMain, admin("9"), goID))
	fg.take()
	names = nil
	for _, c := range fg.made()[3:] {
		names = append(names, c.Name)
	}
	if strings.Join(names, ",") != "status,tournaments,looking-for-battle,mod-queue,mod-dashboard" {
		t.Fatal(names)
	}
	if lfb := fg.byName("looking-for-battle"); overwriteOf(lfb.Overwrites, "app").Allow&discordgo.PermissionMentionEveryone == 0 {
		t.Fatal("main-server board pings: Mention All Roles", lfb.Overwrites)
	}
	if b.guild(testMain).LinksChannel != fg.byName("links").ID {
		t.Fatal("first run's setting changed")
	}
	waitMeta18(t, s, "status_msg:"+testMain)
	waitMeta18(t, s, "dashboard_msg:"+testMain)
}
