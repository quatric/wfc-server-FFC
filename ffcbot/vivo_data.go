package main

import (
	"bytes"
	"embed"
	"encoding/json"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"sync"
)

// The vivosaur stat data for /vivo (batch 25, owner: "we need to have a stat command instead that can also include
// the tier"; "we should include even more info"). Everything comes from the game's ROM through the FFC decomp project
// (vivo_pack): data/vivo/vivosaur_stats.json (one object per creature_defs row 1..210; FIELDS.md in the pack says
// which fields are confirmed and which inferred), the 12 icons and the 32x32 medal pictures (medal/<row>.png,
// medal_gold/<row>.png). All embedded with go:embed.
//   - The roster (roster.go) is the list of dex vivosaurs (204); rows 193..198 of the JSON are story duplicates and are
//     never shown. At start every roster row must have its JSON row with the same id and short name (a bad file
//     fails every test and the start, like the roster).
//   - The tier is NOT the JSON's: /vivo reads vivosaur_tiers (the mods edit it).

//go:embed data/vivo/vivosaur_stats.json
var vivoStatsJSON []byte

//go:embed data/vivo/icons/*.png data/vivo/medal/*.png data/vivo/medal_gold/*.png
var vivoArt embed.FS

// vivoModels: data/model/<row>.png, the 3D model pictures the decomp rendered (about 45 degrees from the side, 18
// from above, transparent background), downscaled offline from 512 to 256 px with a 2x2 box average. The rows in
// modelBroken and the story duplicates are not embedded.
//
//go:embed data/model/*.png
var vivoModels embed.FS

// modelBroken: rows whose model picture is wrong (batch 25): the decomp's super-evolution renders repeat one picture
// across several rows, so it shows a different vivosaur. Byte-identical groups: {150,151,152}, {153,154},
// {155,156}, {157,158}, {159,160}, {161,162}, {163,164}, {165,166}, {168,169}, {170,171}, {175,176}, {167,178},
// {172,173,174}. These cards show the medal only. Remove a row (and add its file to data/model) once a fixed
// picture arrives.
var modelBroken = map[int]bool{
	150: true, 151: true, 152: true, 153: true, 154: true, 155: true, 156: true, 157: true, 158: true, 159: true, 160: true,
	161: true, 162: true, 163: true, 164: true, 165: true, 166: true, 167: true, 168: true, 169: true, 170: true, 171: true,
	172: true, 173: true, 174: true, 175: true, 176: true, 178: true,
}

// VivoModelPNG: the row's model picture (256x256 PNG); false for a broken row or a row without one.
func VivoModelPNG(row int) ([]byte, bool) {
	if modelBroken[row] {
		return nil, false
	}
	b, err := vivoModels.ReadFile(fmt.Sprintf("data/model/%d.png", row))
	return b, err == nil
}

// VivoStats: LP, Attack, Defense, Accuracy, Speed.
type VivoStats struct {
	LP  int `json:"lp"`
	Atk int `json:"atk"`
	Def int `json:"def"`
	Acc int `json:"acc"`
	Spd int `json:"spd"`
}

// Plus: s + o, stat by stat.
func (s VivoStats) Plus(o VivoStats) VivoStats {
	return VivoStats{s.LP + o.LP, s.Atk + o.Atk, s.Def + o.Def, s.Acc + o.Acc, s.Spd + o.Spd}
}

// Minus: s - o, stat by stat.
func (s VivoStats) Minus(o VivoStats) VivoStats {
	return VivoStats{s.LP - o.LP, s.Atk - o.Atk, s.Def - o.Def, s.Acc - o.Acc, s.Spd - o.Spd}
}

// VivoAZ: a support effect, signed % on Attack, Defense, Accuracy, Speed.
type VivoAZ struct {
	Atk int `json:"atk"`
	Def int `json:"def"`
	Acc int `json:"acc"`
	Spd int `json:"spd"`
}

// VivoSkill: one skill (also the team and link skill).
type VivoSkill struct {
	ID        int    `json:"id"`
	Name      string `json:"name"`
	LearnRank int    `json:"learn_rank"`
	FP        int    `json:"fp"`
	Power     int    `json:"power"`
	Effect    string `json:"effect"`
	Target    struct {
		Side  string `json:"side"`
		Count string `json:"count"`
	} `json:"target"`
	Status *struct {
		Name   string `json:"name"`
		Chance int    `json:"chance"`
	} `json:"status"`
	Counterable      bool   `json:"counterable"`
	AutoCounterable  bool   `json:"auto_counterable"`
	DescriptionPlain string `json:"description_plain"`
	ShownPowerRank20 int    `json:"shown_power_rank20"` // power + rank-20 Attack with the default fossil (0 = none)
}

// VivoData: one creature row (only the fields /vivo uses).
type VivoData struct {
	Row         int    `json:"row"`
	ID          int    `json:"id"`
	Short       string `json:"short_name"`
	Name        string `json:"name"`
	StoryDup    bool   `json:"story_duplicate"`
	Element     string `json:"element"`
	RangeName   string `json:"range_name"`
	KindText    string `json:"kind_text"`
	StatsByRank []struct {
		Rank int `json:"rank"`
		VivoStats
	} `json:"stats_by_rank"`
	GrowthRate    map[string]int       `json:"growth_rate"`
	Rank20        VivoStats            `json:"rank20"`
	FossilOptions map[string]VivoStats `json:"super_fossil_options"`
	DefaultFossil string               `json:"default_fossil"`
	Crit          int                  `json:"crit_rate"`
	CritAdv       int                  `json:"crit_rate_with_type_advantage"`
	Immune        []string             `json:"immune"`
	OwnAZ         *VivoAZ              `json:"own_az"`
	EnemyAZ       *VivoAZ              `json:"enemy_az"`
	SupportByRank [][4]int             `json:"support_by_rank"`
	Ability       struct {
		Key         string `json:"key"`
		Name        string `json:"name"`
		Description string `json:"description"`
		StartStatus *struct {
			Name string `json:"name"`
		} `json:"start_status"`
	} `json:"ability"`
	Skills    []VivoSkill `json:"skills"`
	TeamSkill *VivoSkill  `json:"team_skill"`
	LinkSkill *VivoSkill  `json:"link_skill"`
	Dex       struct {
		Description string `json:"description"`
		Era         string `json:"era"`
		Diet        string `json:"diet"`
		Obtain      string `json:"obtain"`
		Museum      struct {
			Description string            `json:"description"`
			Fields      map[string]string `json:"fields"`
		} `json:"museum"`
	} `json:"dex"`
	SuperEvolution *struct {
		IntoRow int    `json:"evolves_into_row"`
		FromRow int    `json:"evolves_from_row"`
		Item    string `json:"item"`
	} `json:"super_evolution"`
}

// vivoFossilOrder: the fossils in select order.
var vivoFossilOrder = []string{"gold", "silver_head", "silver_body", "silver_arms", "silver_legs"}

// Fossils: the legal super fossils of the row, in vivoFossilOrder.
func (d *VivoData) Fossils() []string {
	var out []string
	for _, f := range vivoFossilOrder {
		if _, ok := d.FossilOptions[f]; ok {
			out = append(out, f)
		}
	}
	return out
}

// StatsAt: the stats at rank (1..20) with fossil ("" = the default fossil), and the fossil's bonus. The bonus is the
// fossil's rank-20 gain (game: rank20 + score*bonus/100, score 100), added at every rank.
func (d *VivoData) StatsAt(rank int, fossil string) (total, bonus VivoStats) {
	if rank < 1 || rank > len(d.StatsByRank) {
		rank = len(d.StatsByRank)
	}
	if fossil == "" {
		fossil = d.DefaultFossil
	}
	base := d.StatsByRank[rank-1].VivoStats
	if opt, ok := d.FossilOptions[fossil]; ok {
		bonus = opt.Minus(d.Rank20)
	}
	return base.Plus(bonus), bonus
}

// SupportAt: the support effect at rank (own = Own AZ, else Enemy AZ); ok = it has one.
func (d *VivoData) SupportAt(rank int) (az VivoAZ, own, ok bool) {
	src := d.OwnAZ
	own = true
	if src == nil {
		src, own = d.EnemyAZ, false
	}
	if src == nil {
		return VivoAZ{}, false, false
	}
	az = *src
	if rank >= 1 && rank < 20 && len(d.SupportByRank) == 20 {
		v := d.SupportByRank[rank-1]
		az = VivoAZ{v[0], v[1], v[2], v[3]}
	}
	return az, own, true
}

// vivoDex: the dex rows by creature row (story duplicates included; the roster decides what is shown).
var vivoDex = mustVivoDex()

func mustVivoDex() map[int]*VivoData {
	m, err := parseVivoDex(vivoStatsJSON, roster)
	if err != nil {
		panic(err)
	}
	return m
}

// parseVivoDex reads the JSON and checks it against the roster: every roster row present, not a story duplicate, same
// id and short name, 20 ranks, a legal default fossil, 20 support ranks when it has a support effect.
func parseVivoDex(raw []byte, r *Roster) (map[int]*VivoData, error) {
	var rows []*VivoData
	if err := json.Unmarshal(raw, &rows); err != nil {
		return nil, fmt.Errorf("vivo stats: %w", err)
	}
	m := map[int]*VivoData{}
	for _, d := range rows {
		if d == nil || d.Row <= 0 || m[d.Row] != nil {
			return nil, fmt.Errorf("vivo stats: bad or repeated row")
		}
		m[d.Row] = d
	}
	for _, v := range r.List {
		d := m[v.Row]
		switch {
		case d == nil:
			return nil, fmt.Errorf("vivo stats: row %d (%s) missing", v.Row, v.Short)
		case d.StoryDup || d.ID != v.ID || d.Short != v.Short:
			return nil, fmt.Errorf("vivo stats: row %d is %d %q, roster says %d %q", v.Row, d.ID, d.Short, v.ID, v.Short)
		case len(d.StatsByRank) != 20 || d.StatsByRank[19].VivoStats != d.Rank20:
			return nil, fmt.Errorf("vivo stats: row %d ranks", v.Row)
		case d.FossilOptions[d.DefaultFossil] == (VivoStats{}):
			return nil, fmt.Errorf("vivo stats: row %d default fossil %q", v.Row, d.DefaultFossil)
		case (d.OwnAZ != nil || d.EnemyAZ != nil) && len(d.SupportByRank) != 20:
			return nil, fmt.Errorf("vivo stats: row %d support ranks", v.Row)
		}
		for k, s := range d.StatsByRank {
			if s.Rank != k+1 {
				return nil, fmt.Errorf("vivo stats: row %d rank order", v.Row)
			}
		}
	}
	return m, nil
}

// VivoByName: the dex row of a roster vivosaur (short or long name).
func VivoByName(name string) (*VivoData, Vivosaur, bool) {
	v, ok := roster.Lookup(name)
	if !ok {
		return nil, Vivosaur{}, false
	}
	return vivoDex[v.Row], v, true
}

// vivoByRow: the dex row of a roster row (nil for story duplicates and unknown rows).
func vivoByRow(row int) *VivoData {
	for _, v := range roster.List {
		if v.Row == row {
			return vivoDex[row]
		}
	}
	return nil
}

// rosterShortByRow: the short name of a creature row ("" when unknown).
func rosterShortByRow(row int) string {
	for _, v := range roster.List {
		if v.Row == row {
			return v.Short
		}
	}
	return ""
}

// vivoMedalSize: the medal thumbnail's side (32x32 in the game, nearest-neighbour x4 so Discord keeps it sharp).
const vivoMedalSize = 128

var vivoMedalCache sync.Map // "<row>:<gold>" -> []byte

// VivoMedalPNG: the row's medal (gold rim or silver), upscaled to 128x128 with nearest-neighbour, as PNG.
func VivoMedalPNG(row int, gold bool) ([]byte, error) {
	key := fmt.Sprintf("%d:%v", row, gold)
	if b, ok := vivoMedalCache.Load(key); ok {
		return b.([]byte), nil
	}
	dir := "medal"
	if gold {
		dir = "medal_gold"
	}
	b, err := scaledPNG(fmt.Sprintf("data/vivo/%s/%d.png", dir, row), vivoMedalSize)
	if err != nil {
		return nil, err
	}
	vivoMedalCache.Store(key, b)
	return b, nil
}

// scaledPNG: an embedded PNG scaled by nearest-neighbour: to exactly side x side for a square picture whose side
// divides it, else by the largest whole factor that fits.
func scaledPNG(path string, side int) ([]byte, error) {
	raw, err := vivoArt.ReadFile(path)
	if err != nil {
		return nil, err
	}
	src, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	sb := src.Bounds()
	rgba := image.NewRGBA(image.Rect(0, 0, sb.Dx(), sb.Dy()))
	draw.Draw(rgba, rgba.Bounds(), src, sb.Min, draw.Src)
	f := side / max(sb.Dx(), sb.Dy())
	if f < 1 {
		f = 1
	}
	dst := image.NewRGBA(image.Rect(0, 0, sb.Dx()*f, sb.Dy()*f))
	for y := 0; y < dst.Bounds().Dy(); y++ {
		for x := 0; x < dst.Bounds().Dx(); x++ {
			dst.SetRGBA(x, y, rgba.RGBAAt(x/f, y/f))
		}
	}
	var out bytes.Buffer
	if err := png.Encode(&out, dst); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
