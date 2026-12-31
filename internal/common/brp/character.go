package brp

import (
	"fmt"
	"sort"
	"strings"
)

// Character is what a BRP character file says: the characteristics, the
// skills that differ from their base chance, and the state of play.
type Character struct {
	Id         string         `json:"id,omitempty"`
	Name       string         `json:"name"`
	Player     string         `json:"player,omitempty"`
	Pronouns   string         `json:"pronouns,omitempty"`
	Concept    string         `json:"concept,omitempty"` // one line: who they are
	Culture    string         `json:"culture,omitempty"`
	Era        string         `json:"era,omitempty"` // ancient, modern, future: the builder's lists
	Profession string         `json:"profession"`
	Chars      map[string]int `json:"chars"`
	// Skills are the percentages that are not the base chance, by id
	// ("brawl", "knowledge(history)").
	Skills  map[string]int `json:"skills"`
	Checks  []string       `json:"checks,omitempty"` // skills ticked for experience
	Weapons []string       `json:"weapons,omitempty"`
	Armor   string         `json:"armor,omitempty"`
	Gear    []string       `json:"gear,omitempty"`
	Money   string         `json:"money,omitempty"`
	Powers  []string       `json:"powers,omitempty"`
	// State of play.
	Damage      int      `json:"damage"`
	PPSpent     int      `json:"ppSpent"`
	MajorWounds []string `json:"majorWounds,omitempty"`
	Conditions  []string `json:"conditions,omitempty"`
	Sessions    int      `json:"sessions"` // experience checks made
	// Story.
	Background  string   `json:"background,omitempty"`
	Goals       []string `json:"goals,omitempty"`
	Connections []string `json:"connections,omitempty"`
	Appearance  string   `json:"appearance,omitempty"`
	Image       string   `json:"image,omitempty"`
	SheetSkin   string   `json:"sheetSkin,omitempty"`
}

// Pool is a counted resource.
type Pool struct {
	Max     int `json:"max"`
	Current int `json:"current"`
}

// CharRow is one characteristic on the sheet.
type CharRow struct {
	Id   string `json:"id"`
	Name string `json:"name"`
	// Value and its roll (Effort, Idea...): the value × 5.
	Value    int    `json:"value"`
	Roll     string `json:"roll,omitempty"`
	RollPct  int    `json:"rollPct,omitempty"`
}

// SheetSkill is a skill on the sheet.
type SheetSkill struct {
	Id      string `json:"id"`
	Name    string `json:"name"`
	Group   string `json:"group"`
	Value   int    `json:"value"`
	Base    int    `json:"base"`
	Checked bool   `json:"checked,omitempty"`
	// Crit and Special are the highest rolls that are each.
	Crit    int `json:"crit"`
	Special int `json:"special"`
	Fumble  int `json:"fumble"`
}

// SheetWeapon is a weapon with the character's chance and damage.
type SheetWeapon struct {
	Id      string `json:"id"`
	Name    string `json:"name"`
	Skill   string `json:"skill"`
	Chance  int    `json:"chance"`
	Damage  string `json:"damage"` // with the damage modifier
	Range   string `json:"range"`
	Notes   string `json:"notes,omitempty"`
	Average float64 `json:"average"`
}

// Sheet is a character worked out.
type Sheet struct {
	Character      *Character    `json:"character"`
	Name           string        `json:"name"`
	Profession     string        `json:"profession"`
	ProfessionName string        `json:"professionName"`
	Chars          []CharRow     `json:"chars"`
	HP             Pool          `json:"hp"`
	PP             Pool          `json:"pp"`
	MajorWoundAt   int           `json:"majorWoundAt"`
	DamageMod      string        `json:"damageMod"`
	Move           int           `json:"move"`
	DexRank        int           `json:"dexRank"`
	Armor          string        `json:"armor,omitempty"`
	ArmorPoints    int           `json:"armorPoints"`
	Skills         []SheetSkill  `json:"skills"`
	Weapons        []SheetWeapon `json:"weapons"`
	Gear           []string      `json:"gear,omitempty"`
	Money          string        `json:"money,omitempty"`
	Powers         []string      `json:"powers,omitempty"`
	MajorWounds    []string      `json:"majorWounds,omitempty"`
	Conditions     []string      `json:"conditions,omitempty"`
	State          string        `json:"state"` // well, hurt, major wound, dying
	Background     string        `json:"background,omitempty"`
	Goals          []string      `json:"goals,omitempty"`
	Connections    []string      `json:"connections,omitempty"`
	Appearance     string        `json:"appearance,omitempty"`
	Unspent        []string      `json:"unspent,omitempty"`
	Notice         string        `json:"notice"`
}

// Skill is the character's chance with a skill id (its base when untrained).
func (c *Character) Skill(r *Rules, id string) int {
	id = Slug(id)
	if v, ok := c.Skills[id]; ok {
		return v
	}
	if s := r.Skill(id); s != nil {
		return s.BaseFor(c.Chars)
	}
	return 0
}

// BaseOf is a skill id's base chance for these characteristics.
func BaseOf(r *Rules, id string, ch map[string]int) int {
	if s := r.Skill(id); s != nil {
		return s.BaseFor(ch)
	}
	return 0
}

// Compute works a character out.
func Compute(c *Character, r *Rules) *Sheet {
	if c.Chars == nil {
		c.Chars = map[string]int{}
	}
	if c.Skills == nil {
		c.Skills = map[string]int{}
	}
	ch := c.Chars
	s := &Sheet{Character: c, Name: c.Name, Profession: c.Profession, Money: c.Money, Gear: c.Gear, Powers: c.Powers,
		MajorWounds: c.MajorWounds, Conditions: c.Conditions, Background: c.Background, Goals: c.Goals,
		Connections: c.Connections, Appearance: c.Appearance, Notice: Notice, Move: 10, DexRank: ch["dex"]}
	s.ProfessionName = title(strings.ReplaceAll(c.Profession, "_", " "))
	if p := r.Profession(c.Profession); p != nil {
		s.ProfessionName = p.Name
	}
	for _, k := range Chars {
		row := CharRow{Id: k, Name: CharNames[k], Value: ch[k], Roll: CharRolls[k]}
		if row.Roll != "" {
			row.RollPct = ch[k] * 5
		}
		s.Chars = append(s.Chars, row)
	}
	hp := HitPoints(ch["con"], ch["siz"])
	s.HP = Pool{Max: hp, Current: hp - c.Damage}
	s.PP = Pool{Max: ch["pow"], Current: max(0, ch["pow"]-c.PPSpent)}
	s.MajorWoundAt = MajorWound(hp)
	s.DamageMod = DamageModifier(ch["str"], ch["siz"])
	if a := r.ArmorOf(c.Armor); a != nil {
		s.Armor, s.ArmorPoints = a.Name, a.AP
	} else if c.Armor != "" {
		s.Armor = c.Armor
		// "Leather jerkin 2": a number at the end is its points.
		if f := strings.Fields(c.Armor); len(f) > 1 {
			if n := atoi(f[len(f)-1]); n > 0 {
				s.ArmorPoints = n
				s.Armor = strings.Join(f[:len(f)-1], " ")
			}
		}
	}
	switch {
	case s.HP.Current <= 0:
		s.State = "dying"
	case len(c.MajorWounds) > 0:
		s.State = "major wound"
	case c.Damage > 0:
		s.State = "hurt"
	default:
		s.State = "well"
	}
	checked := map[string]bool{}
	for _, k := range c.Checks {
		checked[Slug(k)] = true
	}
	seen := map[string]bool{}
	add := func(id string) {
		if seen[id] {
			return
		}
		seen[id] = true
		root, _ := SplitSkill(id)
		def := r.Skill(root)
		group := "other"
		if def != nil {
			group = def.Group
			// A specialty skill with none named stands for its unnamed root.
		}
		v := c.Skill(r, id)
		crit, special, _, fumble := Thresholds(v)
		s.Skills = append(s.Skills, SheetSkill{Id: id, Name: r.SkillName(id), Group: group, Value: v,
			Base: BaseOf(r, id, ch), Checked: checked[id], Crit: crit, Special: special, Fumble: fumble})
	}
	for _, sk := range r.Skills {
		if sk.Specialty {
			// Trained specialties stand in for the unnamed one.
			any := false
			for id := range c.Skills {
				if root, spec := SplitSkill(id); root == sk.Id && spec != "" {
					any = true
				}
			}
			if any {
				continue
			}
		}
		add(sk.Id)
	}
	ids := []string{}
	for id := range c.Skills {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		add(id)
	}
	sort.SliceStable(s.Skills, func(i, j int) bool { return s.Skills[i].Name < s.Skills[j].Name })
	for _, w := range c.Weapons {
		s.Weapons = append(s.Weapons, weaponFor(c, r, w, s.DamageMod))
	}
	return s
}

// weaponFor is a weapon as the character uses it. A weapon not in the data
// is written "Name, skill, damage" (or just a name, and Brawl).
func weaponFor(c *Character, r *Rules, text, db string) SheetWeapon {
	w := r.Weapon(text)
	if w == nil {
		parts := strings.Split(text, ",")
		w = &Weapon{Id: Slug(parts[0]), Name: strings.TrimSpace(parts[0]), Skill: "brawl", Damage: "1d3", DB: "full"}
		if len(parts) > 1 {
			w.Skill = Slug(parts[1])
		}
		if len(parts) > 2 {
			w.Damage = strings.TrimSpace(parts[2])
		}
	}
	mod := ""
	switch w.DB {
	case "full", "":
		mod = db
	case "half":
		mod = HalfModifier(db)
	}
	dmg := w.Damage
	if _, ok := ParseDice(dmg); ok && mod != "" {
		dmg += mod
	}
	skill := w.Skill
	// A weapon skill's specialty, when the character has one for it.
	best := c.Skill(r, skill)
	for id, v := range c.Skills {
		if root, spec := SplitSkill(id); root == skill && spec != "" && v > best {
			best = v
		}
	}
	return SheetWeapon{Id: w.Id, Name: w.Name, Skill: r.SkillName(skill), Chance: best, Damage: dmg, Range: w.Range,
		Notes: w.Notes, Average: AverageDamage(w.Damage, mod)}
}

// Finish fills in what a stat block can work out from its characteristics:
// hit points, power points, damage modifier, dodge, movement.
func Finish(c *Creature) {
	if c.Chars == nil {
		c.Chars = map[string]int{}
	}
	if c.HP == 0 {
		c.HP = HitPoints(c.Chars["con"], c.Chars["siz"])
	}
	if c.PP == 0 {
		c.PP = c.Chars["pow"]
	}
	if c.DB == "" {
		c.DB = DamageModifier(c.Chars["str"], c.Chars["siz"])
		if c.DB == "" {
			c.DB = "none"
		}
	}
	if c.Dodge == 0 {
		c.Dodge = c.Chars["dex"] * 2
		if v, ok := c.Skills["dodge"]; ok {
			c.Dodge = v
		}
	}
	if c.Move == 0 {
		c.Move = 10
	}
	if c.Tier == 0 {
		c.Tier = 1
	}
}

// DB is the creature's damage modifier as a formula part ("" for none).
func (c *Creature) DBPart() string {
	if c.DB == "none" {
		return ""
	}
	return c.DB
}

// Best is its best attack: the one with the highest chance × damage.
func (c *Creature) Best() (Attack, float64) {
	var best Attack
	score := -1.0
	for _, a := range c.Attacks {
		avg := AverageDamage(a.Damage, c.DBPart())
		if avg == 0 {
			avg = 3 // a grapple, a breath: something
		}
		if v := float64(a.Skill) * avg; v > score {
			best, score = a, v
		}
	}
	return best, AverageDamage(best.Damage, c.DBPart())
}

// Summary is one line about a character.
func (s *Sheet) Summary() string {
	bits := []string{s.ProfessionName}
	if s.Character.Concept != "" {
		bits = append(bits, s.Character.Concept)
	}
	return strings.TrimSpace(fmt.Sprintf("%s. HP %d/%d, PP %d/%d.", strings.Join(bits, ", "), s.HP.Current, s.HP.Max, s.PP.Current, s.PP.Max))
}
