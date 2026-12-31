package pf2e

import (
	"fmt"
	"math/rand"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// The GM's arithmetic from GM Core: the encounter XP budget, elite and weak
// creatures, and treasure by level.

// Threats in order, with their XP budget for four characters and what each
// character more or fewer adds or takes away.
var Threats = []struct {
	Id     string `json:"id"`
	Name   string `json:"name"`
	Budget int    `json:"budget"`
	Adjust int    `json:"adjust"`
}{
	{"trivial", "Trivial", 40, 10},
	{"low", "Low", 60, 20},
	{"moderate", "Moderate", 80, 20},
	{"severe", "Severe", 120, 30},
	{"extreme", "Extreme", 160, 40},
}

// CreatureXP is what a creature is worth against a party of a level: by
// how far its level is above or below. Past +4 it is beyond any budget (the
// second result is false); below -4 it is worth nothing.
func CreatureXP(creature, party int) (int, bool) {
	d := creature - party
	switch {
	case d < -4:
		return 0, true
	case d > 4:
		return 160 + 40*(d-4), false
	}
	return []int{10, 15, 20, 30, 40, 60, 80, 120, 160}[d+4], true
}

// Budget is a threat's budget for a party size.
func Budget(threat string, size int) int {
	for _, t := range Threats {
		if t.Id == threat {
			return t.Budget + t.Adjust*(size-4)
		}
	}
	return 0
}

type EncounterFoe struct {
	Id     string `json:"id"`
	Name   string `json:"name"`
	Level  int    `json:"level"`
	Count  int    `json:"count"`
	Adjust string `json:"adjust,omitempty"` // elite, weak
}

type EncounterLine struct {
	Name  string `json:"name"`
	Level int    `json:"level"`
	Count int    `json:"count"`
	XP    int    `json:"xp"` // each
	Note  string `json:"note,omitempty"`
}

type Rating struct {
	PartyLevel int             `json:"partyLevel"`
	PartySize  int             `json:"partySize"`
	XP         int             `json:"xp"`
	Threat     string          `json:"threat"` // the highest threat whose budget it reaches
	Budgets    map[string]int  `json:"budgets"`
	Lines      []EncounterLine `json:"lines"`
	Warnings   []string        `json:"warnings,omitempty"`
}

// Rate works an encounter's XP and threat out.
func Rate(level, size int, foes []EncounterFoe) Rating {
	size = max(size, 1)
	level = min(max(level, 1), 20)
	out := Rating{PartyLevel: level, PartySize: size, Budgets: map[string]int{}, Lines: []EncounterLine{}}
	for _, t := range Threats {
		out.Budgets[t.Id] = Budget(t.Id, size)
	}
	for _, f := range foes {
		lv := f.Level
		switch f.Adjust {
		case "elite":
			lv = EliteLevel(lv)
		case "weak":
			lv = WeakLevel(lv)
		}
		xp, ok := CreatureXP(lv, level)
		n := max(f.Count, 1)
		line := EncounterLine{Name: f.Name, Level: lv, Count: n, XP: xp}
		if !ok {
			line.Note = "far above the party: one could kill a character in a round"
			out.Warnings = append(out.Warnings, fmt.Sprintf("%s is level %d, %d above the party.", f.Name, lv, lv-level))
		} else if xp == 0 {
			line.Note = "too weak to count"
		}
		out.XP += xp * n
		out.Lines = append(out.Lines, line)
	}
	out.Threat = "trivial"
	for _, t := range Threats {
		if out.XP >= out.Budgets[t.Id] {
			out.Threat = t.Id
		}
	}
	if out.XP > out.Budgets["extreme"] {
		out.Warnings = append(out.Warnings, "Beyond extreme: past what GM Core budgets for.")
	}
	return out
}

// EliteLevel and WeakLevel are an adjusted creature's level.
func EliteLevel(lv int) int {
	if lv <= 0 {
		return lv + 2
	}
	return lv + 1
}

func WeakLevel(lv int) int {
	if lv == 1 {
		return -1
	}
	return lv - 1
}

var dcRe = regexp.MustCompile(`DC (\d+)`)
var dmgRe = regexp.MustCompile(`^(\d+d\d+)([+-]\d+)?`)

// Adjusted is a creature made elite or weak (Monster Core): ±2 to AC,
// attacks, DCs, saves, Perception and skills, ±2 damage, Hit Points by its
// starting level.
func Adjusted(c *Creature, how string) *Creature {
	d := 0
	switch how {
	case "elite":
		d = 2
	case "weak":
		d = -2
	default:
		return c
	}
	x := *c
	x.Adjust = how
	hp := 0
	if d > 0 {
		x.Level = EliteLevel(c.Level)
		switch {
		case c.Level <= 1:
			hp = 10
		case c.Level <= 4:
			hp = 15
		case c.Level <= 19:
			hp = 20
		default:
			hp = 30
		}
	} else {
		x.Level = WeakLevel(c.Level)
		switch {
		case c.Level <= 2:
			hp = -10
		case c.Level <= 5:
			hp = -15
		case c.Level <= 20:
			hp = -20
		default:
			hp = -30
		}
	}
	x.HP = max(c.HP+hp, 1)
	x.AC += d
	x.Perception += d
	x.Saves = map[string]int{}
	for k, v := range c.Saves {
		x.Saves[k] = v + d
	}
	x.Skills = map[string]int{}
	for k, v := range c.Skills {
		x.Skills[k] = v + d
	}
	x.Strikes = nil
	for _, s := range c.Strikes {
		s.Bonus += d
		s.Damage = shiftDamage(s.Damage, d)
		x.Strikes = append(x.Strikes, s)
	}
	x.Abilities = nil
	for _, a := range c.Abilities {
		a.Text = dcRe.ReplaceAllStringFunc(a.Text, func(m string) string {
			return "DC " + strconv.Itoa(atoi(strings.TrimPrefix(m, "DC "))+d)
		})
		x.Abilities = append(x.Abilities, a)
	}
	return &x
}

// shiftDamage adds to a strike's first damage roll: "2d8+6 slashing" +2 →
// "2d8+8 slashing".
func shiftDamage(s string, d int) string {
	m := dmgRe.FindStringSubmatchIndex(s)
	if m == nil {
		return s
	}
	dice := s[m[2]:m[3]]
	n := 0
	if m[4] >= 0 {
		n = atoi(s[m[4]:m[5]])
	}
	n += d
	mod := ""
	if n != 0 {
		mod = signed(n)
	}
	return dice + mod + s[m[1]:]
}

// CreatureQuery finds creatures.
type CreatureQuery struct {
	Q        string `json:"q"`
	MinLevel int    `json:"minLevel"`
	MaxLevel int    `json:"maxLevel"`
	Trait    string `json:"trait"`
	Size     string `json:"size"`
	Limit    int    `json:"limit"`
}

// Creatures finds creatures by words (in the name, traits or text), level
// range, trait and size; by level, then name.
func (r *Rules) FindCreatures(q CreatureQuery) []*Creature {
	words := strings.Fields(strings.ToLower(q.Q))
	out := []*Creature{}
	for _, c := range r.Creatures {
		if q.MaxLevel != 0 || q.MinLevel != 0 {
			if c.Level < q.MinLevel || (q.MaxLevel != 0 && c.Level > q.MaxLevel) {
				continue
			}
		}
		if q.Trait != "" && !has(c.Traits, strings.ToLower(q.Trait)) {
			continue
		}
		if q.Size != "" && c.Size != q.Size {
			continue
		}
		hay := strings.ToLower(c.Name + " " + strings.Join(c.Traits, " ") + " " + c.Text)
		ok := true
		for _, w := range words {
			if !strings.Contains(hay, w) {
				ok = false
				break
			}
		}
		if ok {
			out = append(out, c)
		}
	}
	sort.SliceStable(out, func(a, b int) bool {
		if out[a].Level != out[b].Level {
			return out[a].Level < out[b].Level
		}
		return out[a].Name < out[b].Name
	})
	if q.Limit > 0 && len(out) > q.Limit {
		out = out[:q.Limit]
	}
	return out
}

// CreatureTraits are every creature trait in the data, most used first.
func (r *Rules) CreatureTraits() []string {
	n := map[string]int{}
	for _, c := range r.Creatures {
		for _, t := range c.Traits {
			n[t]++
		}
	}
	out := []string{}
	for t := range n {
		out = append(out, t)
	}
	sort.Slice(out, func(a, b int) bool {
		if n[out[a]] != n[out[b]] {
			return n[out[a]] > n[out[b]]
		}
		return out[a] < out[b]
	})
	return out
}

// ---- treasure -------------------------------------------------------------------

// treasure by party level (GM Core, Party Treasure by Level): the whole
// level's value in gp, its currency, and the currency each character past
// four adds.
var treasure = [21][3]int{{},
	{175, 40, 10}, {300, 70, 18}, {500, 120, 30}, {850, 200, 50}, {1350, 320, 80},
	{2000, 500, 125}, {2900, 720, 180}, {4000, 1000, 250}, {5700, 1400, 350}, {8000, 2000, 500},
	{11500, 2800, 700}, {16500, 4000, 1000}, {25000, 6000, 1500}, {36500, 9000, 2250}, {54500, 13000, 3250},
	{82500, 20000, 5000}, {128000, 30000, 7500}, {208000, 48000, 12000}, {355000, 80000, 20000}, {490000, 140000, 35000},
}

type Loot struct {
	Level    int        `json:"level"`
	Scope    string     `json:"scope"` // level, encounter
	Currency Coins      `json:"currency"`
	Items    []LootItem `json:"items"`
	Value    float64    `json:"value"` // in gp
	Budget   int        `json:"budget"`
	Note     string     `json:"note"`
}

type LootItem struct {
	Id        string   `json:"id"`
	Name      string   `json:"name"`
	Level     int      `json:"level"`
	Price     float64  `json:"price"`
	Permanent bool     `json:"permanent"`
	Traits    []string `json:"traits"`
	Text      string   `json:"text"`
}

func consumable(it *Item) bool {
	return it.Kind == "consumable" || has(it.Traits, "consumable")
}

// blurb is what an item does, for a list of finds: its description with the
// activation, requirement and trigger lines (which lead the text) left out,
// cut short at a word.
func blurb(text string, n int) string {
	keep := []string{}
	for _, l := range strings.Split(text, "\n") {
		l = strings.TrimSpace(l)
		if l == "" || len(keep) == 0 && blurbSkip.MatchString(l) {
			continue
		}
		keep = append(keep, l)
	}
	if len(keep) == 0 {
		return short(text, n)
	}
	return short(strings.Join(keep, " "), n)
}

var blurbSkip = regexp.MustCompile(`^(Activate|Requirements|Trigger|Frequency|Access|Usage|Craft Requirements|Bulk|Price)\b`)

// itemsAt are the common items of a level, permanent or consumable.
func (r *Rules) itemsAt(level int, permanent bool) []*Item {
	out := []*Item{}
	for _, list := range [][]*Item{r.Equipment.Weapons, r.Equipment.Armor, r.Equipment.Shields, r.Equipment.Gear} {
		for _, it := range list {
			if it.Level != level || it.Rarity != "common" || it.Price <= 0 || it.Kind == "treasure" || it.Kind == "kit" {
				continue
			}
			if consumable(it) == permanent {
				continue
			}
			// A plain weapon or armor of the level is not treasure; magic is.
			if (it.Damage != "" || it.AC > 0) && !hasAny(it.Traits, []string{"magical", "invested"}) && !consumable(it) {
				continue
			}
			out = append(out, it)
		}
	}
	return out
}

// Treasure rolls a level's treasure (scope "level": what a party of the
// size should find over the whole level) or one encounter's share.
func (r *Rules) Treasure(level, size int, scope string, seed int64) Loot {
	level = min(max(level, 1), 20)
	size = max(size, 1)
	rng := rand.New(rand.NewSource(seed))
	row := treasure[level]
	cur := row[1] + row[2]*(size-4)
	out := Loot{Level: level, Scope: scope, Budget: row[0] + row[2]*(size-4)}
	pick := func(lv int, permanent bool) {
		lv = min(max(lv, 0), 20)
		list := r.itemsAt(lv, permanent)
		if len(list) == 0 {
			return
		}
		it := list[rng.Intn(len(list))]
		out.Items = append(out.Items, LootItem{Id: it.Id, Name: it.Name, Level: it.Level, Price: it.Price, Permanent: permanent, Traits: it.Traits, Text: blurb(it.Text, 260)})
		out.Value += it.Price
	}
	switch scope {
	case "encounter":
		// About a tenth of a level: some coin, and one find.
		cur = cur / 8
		switch x := rng.Intn(10); {
		case x < 2:
			pick(level, true)
		case x < 8:
			pick(level-rng.Intn(2), false)
		}
		out.Note = fmt.Sprintf("One encounter's share of level %d's treasure.", level)
	default:
		out.Scope = "level"
		for _, d := range []int{1, 1, 0, 0} {
			pick(level+d, true)
		}
		for _, d := range []int{1, 1, 0, 0, -1, -1} {
			pick(level+d, false)
		}
		if level == 1 {
			pick(1, false)
		}
		out.Note = fmt.Sprintf("Level %d's treasure for %d characters: two permanent items of level %d, two of %d, consumables around it, and %d gp in coin and goods.", level, size, level+1, level, cur)
	}
	// Coin, some of it in silver.
	gp := float64(cur)
	out.Currency = GPToCoins(gp)
	if out.Currency.GP >= 20 {
		sp := rng.Intn(out.Currency.GP/4+1) * 10
		out.Currency.GP -= sp / 10
		out.Currency.SP += sp
	}
	out.Value += gp
	sort.SliceStable(out.Items, func(a, b int) bool {
		if out.Items[a].Permanent != out.Items[b].Permanent {
			return out.Items[a].Permanent
		}
		return out.Items[a].Level > out.Items[b].Level
	})
	return out
}

// ---- party ------------------------------------------------------------------------

// PartyLevel is the level encounters are built for: the most common level,
// the higher on a tie (a party of mixed levels is rated at its usual one).
func PartyLevel(levels []int) int {
	if len(levels) == 0 {
		return 1
	}
	n := map[int]int{}
	best, cnt := levels[0], 0
	for _, l := range levels {
		n[l]++
		if n[l] > cnt || n[l] == cnt && l > best {
			best, cnt = l, n[l]
		}
	}
	return best
}

// Degree is a check's degree of success: 0 critical failure, 1 failure,
// 2 success, 3 critical success. Beating the DC by 10 is a critical; a
// natural 20 raises the degree one step and a natural 1 lowers it.
func Degree(total, natural, dc int) int {
	d := 1
	switch {
	case total >= dc+10:
		d = 3
	case total >= dc:
		d = 2
	case total <= dc-10:
		d = 0
	}
	if natural == 20 {
		d = min(d+1, 3)
	} else if natural == 1 {
		d = max(d-1, 0)
	}
	return d
}

var DegreeNames = []string{"critical failure", "failure", "success", "critical success"}
