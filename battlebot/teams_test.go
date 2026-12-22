package battlebot

import (
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"wwfc/ffcmatch"
)

const poolBotTeams = `{"boss":[{"rank_in_list":1,"names":["A","B","C"],"rows":[93,128,137],"kaseki":[904,904,904]},
  {"rank_in_list":2,"rows":[98,128,137],"kaseki":[904,904,904]}],
 "daily_easy":[{"rank_in_list":1,"rows":[33,140,144]},
  {"rank_in_list":2,"rows":[33,33,144]},
  {"rank_in_list":3,"rows":[1,2]},
  {"rank_in_list":4,"rows":[1,2,3],"kaseki":[904,0,904]}]}`

const pool150 = `{"source":"a tournament","notes":"text, not teams","teams":[
 {"rank_in_list":1,"player":"SomePlayerName","roster":1,"names":["X","Y","Z"],"rows":[159,53,69],"kaseki":[904,904,904],
  "roster_names":["X","Y","Q","R","Z"],"roster_rows":[159,53,59,75,69],"roster_kaseki":[904,904,900,903,904],"status":"alive"},
 {"rank_in_list":1,"player":"OtherPlayer","roster":2,"rows":[10,11,12],"kaseki":[904,904,904],"roster_rows":[10,11,12,10,13]}]}`

func TestParsePoolFormats(t *testing.T) {
	teams, bad, err := ParsePool("bot_teams", []byte(poolBotTeams), nil)
	if err != nil || len(teams) != 3 || bad != 3 {
		t.Fatalf("bot_teams: %d teams, %d bad, %v", len(teams), bad, err)
	}
	if teams[0].ID != "bot_teams/boss/1" || teams[2].ID != "bot_teams/daily_easy/1" || teams[2].Kaseki != [3]int{904, 904, 904} {
		t.Fatalf("ids / default fossil: %+v", teams)
	}
	// Any list counts; a filter keeps only the named ones.
	if f, _, _ := ParsePool("bot_teams", []byte(poolBotTeams), []string{"daily_easy"}); len(f) != 1 || f[0].Rows != [3]int{33, 140, 144} {
		t.Fatalf("list filter: %+v", f)
	}
	// A bare list.
	if l, _, err := ParsePool("x", []byte(`[{"rows":[5,6,7]}]`), nil); err != nil || len(l) != 1 || l[0].ID != "x/1" {
		t.Fatalf("bare list: %+v %v", l, err)
	}
	// The 150-team format: non-list keys ignored, roster bench read, "player" read into Credit only (batch 91).
	p, bad, err := ParsePool("tournament_teams_150", []byte(pool150), nil)
	if err != nil || len(p) != 2 || bad != 0 {
		t.Fatalf("150: %d %d %v", len(p), bad, err)
	}
	if p[0].ID != "tournament_teams_150/teams/1" || p[1].ID != "tournament_teams_150/teams/2" || p[0].Roster != 1 {
		t.Fatalf("150 ids: %q %q", p[0].ID, p[1].ID)
	}
	if len(p[0].Bench) != 2 || p[0].Bench[0] != (Extra{59, 900}) || p[0].Bench[1] != (Extra{75, 903}) {
		t.Fatalf("bench: %+v", p[0].Bench)
	}
	if len(p[1].Bench) != 0 {
		t.Fatalf("a roster with a repeated vivosaur has no bench: %+v", p[1].Bench)
	}
	// Batch 91 (owner): the player's public tournament name is read for the nicknames, into Credit only.
	for _, tm := range p {
		c := tm
		c.Credit = ""
		if s := fmt.Sprintf("%+v", c); strings.Contains(s, "Player") {
			t.Fatal("a player name reached the team outside Credit")
		}
	}
	if !strings.Contains(p[0].Credit, "Player") {
		t.Fatalf("credit %q: want the player's name", p[0].Credit)
	}
	if _, _, err := ParsePool("x", []byte(`"nope"`), nil); err == nil {
		t.Fatal("a string is not a pool")
	}
}

// The configured files (any number) make one pool; the lobby five come from the roster when it has a bench.
func TestPoolFilesAndPick(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "bot_teams.json"), filepath.Join(dir, "tournament_teams_150.json")
	os.WriteFile(a, []byte(poolBotTeams), 0o644)
	os.WriteFile(b, []byte(pool150), 0o644)
	setConfig(t, ffcmatch.Config{BattleBotTeams: []string{a, b}})
	ResetPoolForTest()
	t.Cleanup(ResetPoolForTest)
	teams, err := Pool()
	if err != nil || len(teams) != 5 {
		t.Fatalf("pool: %d %v", len(teams), err)
	}
	rng := rand.New(rand.NewSource(1))
	seen := map[string]bool{}
	for i := 0; i < 400; i++ {
		team, extras, err := PickTeam(rng, false)
		if err != nil {
			t.Fatal(err)
		}
		seen[team.ID] = true
		rows := map[int]bool{}
		for _, r := range team.Lobby {
			if rows[r] {
				t.Fatalf("lobby repeats a vivosaur: %+v", team)
			}
			rows[r] = true
		}
		if team.Lobby[0] != team.Rows[0] || team.Lobby[3] != extras[0].Row {
			t.Fatalf("lobby order: %+v %+v", team.Lobby, extras)
		}
		if team.ID == "tournament_teams_150/teams/1" && (extras[0].Row != 59 || extras[1].Row != 75) {
			t.Fatalf("roster bench not used: %+v", extras)
		}
	}
	if len(seen) != 5 {
		t.Fatalf("random pick reached %d of 5 teams", len(seen))
	}
	setConfig(t, ffcmatch.Config{BattleBotTeams: []string{filepath.Join(dir, "missing.json")}})
	if _, err := Pool(); err == nil {
		t.Fatal("a missing pool file loads")
	}
}

// The real pool files, when this host has them.
func TestRealPoolFiles(t *testing.T) {
	for file, want := range map[string]int{"/opt/ffc-replay/repo/replay/bot_teams.json": 35, "/opt/ffc-replay/repo/replay/tournament_teams_150.json": 150} {
		if _, err := os.Stat(file); err != nil {
			t.Logf("%s not here; skipped", file)
			continue
		}
		teams, err := LoadPool([]string{file}, nil)
		if err != nil || len(teams) != want {
			t.Fatalf("%s: %d teams, %v", file, len(teams), err)
		}
		if strings.HasSuffix(file, "150.json") {
			for _, tm := range teams {
				if len(tm.Bench) != 2 {
					t.Errorf("%s: no bench", tm.ID)
				}
			}
		}
	}
}

func TestLevel(t *testing.T) {
	for in, want := range map[string]string{"": "hard", "easy": "easy", "normal": "normal", "hard": "hard", "boss": "hard", "HARD!": "hard"} {
		setConfig(t, ffcmatch.Config{BattleBotLevel: in})
		if got := Level(); got != want {
			t.Fatalf("level %q: got %q want %q", in, got, want)
		}
	}
}

func TestBotName(t *testing.T) {
	for in, want := range map[string]string{"": "FFC Bot", "Robo": "Robo", "LongerThan8": "LongerTh", "a|b": "FFC Bot", "Zoë": "FFC Bot"} {
		setConfig(t, ffcmatch.Config{BattleBotName: in})
		if got := BotName(); got != want {
			t.Fatalf("name %q: got %q want %q", in, got, want)
		}
	}
}

// Batch 87: Battle with Anyone fields one of the battle_bot_anyone_top strongest pool teams.
func TestStrongestForAnyone(t *testing.T) {
	var teams []Team
	for i := 1; i <= 30; i++ {
		teams = append(teams, Team{ID: fmt.Sprint(i), WinPct: float64(i)})
	}
	rng := rand.New(rand.NewSource(1))
	seen := map[string]bool{}
	for i := 0; i < 500; i++ {
		tm := nextTeam(strongest(teams, 3), rng)
		if tm.WinPct < 28 {
			t.Fatalf("picked %v, not one of the top 3", tm.WinPct)
		}
		seen[tm.ID] = true
	}
	if len(seen) != 3 {
		t.Fatalf("picked %d different teams of the top 3", len(seen))
	}
	if one := strongest(teams, 1); len(one) != 1 || one[0].WinPct != 30 {
		t.Fatal("top 1 is not the strongest")
	}
	flat := []Team{{ID: "a"}, {ID: "b"}} // no win figures: any team
	got := map[string]bool{}
	for i := 0; i < 100; i++ {
		got[nextTeam(strongest(flat, 1), rng).ID] = true
	}
	if len(got) != 2 {
		t.Fatal("with no win figures every team should be possible")
	}
}

// Batch 91: a pool entry's credit name is its "credit_name" (the bracket name), else its "player"; trimmed.
func TestPoolCreditName(t *testing.T) {
	teams, bad, err := ParsePool("t", []byte(`{"teams":[
		{"rows":[93,128,137],"player":"Sheet","credit_name":" Bracket "},
		{"rows":[98,128,137],"player":"OnlySheet"},
		{"rows":[33,140,144]}]}`), nil)
	if err != nil || bad != 0 || len(teams) != 3 {
		t.Fatal(teams, bad, err)
	}
	if teams[0].Credit != "Bracket" || teams[1].Credit != "OnlySheet" || teams[2].Credit != "" {
		t.Fatalf("credits %q %q %q", teams[0].Credit, teams[1].Credit, teams[2].Credit)
	}
}
