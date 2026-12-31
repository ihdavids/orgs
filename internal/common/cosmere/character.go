package cosmere

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Character is what a sheet's file stores: choices, and the state of play.
type Character struct {
	Id       string `json:"id"`
	Name     string `json:"name"`
	Player   string `json:"player,omitempty"`
	Pronouns string `json:"pronouns,omitempty"`
	Setting  string `json:"setting"`
	Level    int    `json:"level"`
	Ancestry string `json:"ancestry"`
	// Attrs are the twelve points spent at creation; points gained by level
	// are in Levels.
	Attrs map[string]int `json:"attrs"`
	// Levels are each level's choices, 1 included (the starting path and
	// its skill rank, the first talents and skill ranks).
	Levels      []Climb  `json:"levels"`
	Expertises  []string `json:"expertises"`
	Purpose     string   `json:"purpose,omitempty"`
	Obstacle    string   `json:"obstacle,omitempty"`
	Goals       []string `json:"goals,omitempty"`
	Connections []string `json:"connections,omitempty"`
	// Power is the Mistborn metal a Misting burns, or a Radiant's spren.
	Power     string   `json:"power,omitempty"`
	Weapons   []string `json:"weapons,omitempty"`
	Armor     string   `json:"armor,omitempty"`
	Equipment []string `json:"equipment,omitempty"`
	Money     float64  `json:"money"`

	// Play state.
	Damage           int      `json:"damage"`     // health lost
	FocusSpent       int      `json:"focusSpent"` // focus spent
	InvestitureSpent int      `json:"investitureSpent"`
	Conditions       []string `json:"conditions,omitempty"` // "Exhausted 2", "Prone"
	Injuries         []string `json:"injuries,omitempty"`   // "Slowed (shallow, 3 days)"
	Recovered        bool     `json:"recovered,omitempty"`  // the Recover action used this scene
	Image            string   `json:"image,omitempty"`
	SheetSkin        string   `json:"sheetSkin,omitempty"`
}

// Climb is one level's choices.
type Climb struct {
	Level int `json:"level"`
	// Attr gets the level's attribute point.
	Attr string `json:"attr,omitempty"`
	// Skills are the level's skill ranks, a skill once per rank.
	Skills []string `json:"skills,omitempty"`
	// Path is a path entered this level (level 1: the starting path).
	Path string `json:"path,omitempty"`
	// PathSkill is the starting path's free rank (level 1 only).
	PathSkill string `json:"pathSkill,omitempty"`
	Talent    string `json:"talent,omitempty"`
	// Bonus is the ancestry's bonus talent (levels 1, 6, 11, 16, 21).
	Bonus string `json:"bonus,omitempty"`
}

// Sheet is a character with everything worked out.
type Sheet struct {
	Character   *Character      `json:"character"`
	Name        string          `json:"name"`
	Setting     string          `json:"setting"`
	SettingName string          `json:"settingName"`
	Level       int             `json:"level"`
	Tier        int             `json:"tier"`
	Ancestry    string          `json:"ancestry"`
	Paths       []PathLine      `json:"paths"`
	Attrs       map[string]int  `json:"attrs"`
	Defenses    map[string]int  `json:"defenses"`
	Health      Pool            `json:"health"`
	Focus       Pool            `json:"focus"`
	Investiture *Pool           `json:"investiture,omitempty"`
	Deflect     int             `json:"deflect"`
	DeflectFrom string          `json:"deflectFrom,omitempty"`
	Movement    int             `json:"movement"`
	Lifting     int             `json:"lifting"`
	Carrying    int             `json:"carrying"`
	Recovery    string          `json:"recovery"`
	Senses      string          `json:"senses"`
	Skills      []SkillLine     `json:"skills"`
	Talents     []TalentLine    `json:"talents"`
	Expertises  []ExpertiseLine `json:"expertises"`
	Weapons     []Attack        `json:"weapons"`
	Armor       string          `json:"armor,omitempty"`
	Equipment   []string        `json:"equipment,omitempty"`
	Money       string          `json:"money"`
	Conditions  []string        `json:"conditions,omitempty"`
	Injuries    []string        `json:"injuries,omitempty"`
	// Penalty is what Exhausted takes off every test.
	Penalty     int      `json:"penalty,omitempty"`
	Power       string   `json:"power,omitempty"`
	PowerName   string   `json:"powerName,omitempty"`
	Purpose     string   `json:"purpose,omitempty"`
	Obstacle    string   `json:"obstacle,omitempty"`
	Goals       []string `json:"goals,omitempty"`
	Connections []string `json:"connections,omitempty"`
	// Expertise slots: how many the character may know, and has.
	ExpertiseSlots int `json:"expertiseSlots"`
	// Unspent says what a build left undone, to show on the sheet.
	Unspent []string `json:"unspent,omitempty"`
	Notice  string   `json:"notice"`
}

// Pool is a resource with a maximum.
type Pool struct {
	Max     int `json:"max"`
	Current int `json:"current"`
}

// PathLine is a path the character walks.
type PathLine struct {
	Id      string `json:"id"`
	Name    string `json:"name"`
	Kind    string `json:"kind"`
	Talents int    `json:"talents"`
}

// SkillLine is one skill on the sheet.
type SkillLine struct {
	Id    string `json:"id"`
	Name  string `json:"name"`
	Attr  string `json:"attr"`
	Kind  string `json:"kind"`
	Rank  int    `json:"rank"`
	Mod   int    `json:"mod"`
	Power bool   `json:"power,omitempty"`
}

// TalentLine is a talent the character has.
type TalentLine struct {
	Id         string `json:"id"`
	Name       string `json:"name"`
	Path       string `json:"path,omitempty"`
	Activation string `json:"activation,omitempty"`
	Cost       string `json:"cost,omitempty"`
	Text       string `json:"text,omitempty"`
	Level      int    `json:"level"`
	From       string `json:"from"` // path, key, ancestry
	Custom     bool   `json:"custom,omitempty"`
}

// ExpertiseLine is an expertise the character has.
type ExpertiseLine struct {
	Id      string `json:"id"`
	Name    string `json:"name"`
	Kind    string `json:"kind,omitempty"`
	Summary string `json:"summary,omitempty"`
}

// Attack is a weapon's line.
type Attack struct {
	Id     string   `json:"id"`
	Name   string   `json:"name"`
	Skill  string   `json:"skill"`
	Mod    int      `json:"mod"`
	Damage string   `json:"damage"` // the dice
	Hit    string   `json:"hit"`    // "1d6 + 5 keen"
	Graze  string   `json:"graze"`  // "1d6 keen"
	Type   string   `json:"type"`
	Range  string   `json:"range,omitempty"`
	Traits []string `json:"traits,omitempty"`
	Expert []string `json:"expert,omitempty"`
	// Expertise says the character has the weapon's expertise, so its
	// expert traits apply.
	Expertise bool `json:"expertise,omitempty"`
}

// scoreBand is an attribute's band in the attribute tables: 0, 1-2, 3-4,
// 5-6, 7-8, 9+.
func scoreBand(n int) int {
	switch {
	case n <= 0:
		return 0
	case n >= 9:
		return 5
	}
	return (n + 1) / 2
}

// The attribute tables.
var (
	liftBand   = []int{100, 200, 500, 1000, 5000, 10000}
	carryBand  = []int{50, 100, 250, 500, 2500, 5000}
	moveBand   = []int{20, 25, 30, 40, 60, 80}
	recovBand  = []string{"1d4", "1d6", "1d8", "1d10", "1d12", "1d20"}
	sensesBand = []string{"5 ft.", "10 ft.", "20 ft.", "50 ft.", "100 ft.", "unaffected by obscured senses"}
)

// UnarmedDie is an unarmed attack's damage for a Strength: "1" (no roll),
// 1d4, 1d8, 2d6, 2d10.
func UnarmedDie(str int) string {
	switch b := scoreBand(str); {
	case b <= 1:
		return "1"
	case b == 2:
		return "1d4"
	case b == 3:
		return "1d8"
	case b == 4:
		return "2d6"
	}
	return "2d10"
}

// Movement is the movement rate for a Speed, in feet.
func Movement(spd int) int { return moveBand[scoreBand(spd)] }

// RecoveryDie is the recovery die for a Willpower.
func RecoveryDie(wil int) string { return recovBand[scoreBand(wil)] }

// SensesRange is the senses range for an Awareness.
func SensesRange(awa int) string { return sensesBand[scoreBand(awa)] }

// Lifting and carrying capacity for a Strength, in pounds.
func Lifting(str int) int  { return liftBand[scoreBand(str)] }
func Carrying(str int) int { return carryBand[scoreBand(str)] }

// TierOf is a level's tier: 1-5 one, 6-10 two, and so on, 21+ five.
func TierOf(level int) int {
	return min(5, max(1, (level-1)/5+1))
}

var valueRe = regexp.MustCompile(`^(.*?)\s*\[?\s*([+-]?\d+)\s*\]?$`)

// ConditionValue splits "Exhausted -2" or "Exhausted [−2]" into the name and
// the number.
func ConditionValue(s string) (string, int) {
	s = strings.ReplaceAll(strings.TrimSpace(s), "−", "-")
	if m := valueRe.FindStringSubmatch(s); m != nil && m[1] != "" {
		n, _ := strconv.Atoi(m[2])
		return strings.TrimSpace(m[1]), n
	}
	return s, 0
}

// AttrsAt is the character's attributes with every level's point added.
func (c *Character) AttrsAt() map[string]int {
	out := map[string]int{}
	for _, a := range Attrs {
		out[a] = c.Attrs[a]
	}
	for _, l := range c.Levels {
		if l.Attr != "" && l.Level <= c.Level {
			out[l.Attr]++
		}
	}
	return out
}

// TalentRanks are skill ranks a talent gives: a Misting's Snap starts the
// Allomancy skill at one rank.
var TalentRanks = map[string]string{"misting_snap": "allomancy"}

// Ranks is every skill's rank.
func (c *Character) Ranks() map[string]int {
	out := map[string]int{}
	for _, t := range c.TalentIds() {
		if sk := TalentRanks[t]; sk != "" {
			out[sk]++
		}
	}
	for _, l := range c.Levels {
		if l.Level > c.Level {
			continue
		}
		for _, s := range l.Skills {
			out[s]++
		}
		if l.PathSkill != "" {
			out[l.PathSkill]++
		}
	}
	return out
}

// PathIds are the paths walked, in the order entered.
func (c *Character) PathIds() []string {
	out := []string{}
	for _, l := range c.Levels {
		if l.Path != "" && l.Level <= c.Level && !contains(out, l.Path) {
			out = append(out, l.Path)
		}
	}
	return out
}

// TalentIds are every talent, in the order gained.
func (c *Character) TalentIds() []string {
	out := []string{}
	for _, l := range c.Levels {
		if l.Level > c.Level {
			continue
		}
		for _, t := range []string{l.Talent, l.Bonus} {
			if t != "" && !contains(out, t) {
				out = append(out, t)
			}
		}
	}
	return out
}

// Invested says whether a character has an Investiture pool: a Radiant or
// Metalborn path walked.
func Invested(c *Character, r *Rules) bool {
	for _, id := range c.PathIds() {
		if p := r.Path(id); p != nil && (p.Kind == "radiant" || p.Kind == "metalborn") {
			return true
		}
	}
	return false
}

// Compute works the sheet out.
func Compute(c *Character, r *Rules) *Sheet {
	if c.Setting == "" {
		c.Setting = Stormlight
	}
	s := &Sheet{Character: c, Name: c.Name, Setting: c.Setting, SettingName: settingName(c.Setting),
		Level: c.Level, Tier: TierOf(c.Level), Notice: Notice, Purpose: c.Purpose, Obstacle: c.Obstacle,
		Goals: c.Goals, Connections: c.Connections, Equipment: c.Equipment, Armor: c.Armor}
	if a := r.Ancestry(c.Ancestry, c.Setting); a != nil {
		s.Ancestry = a.Name
	} else {
		s.Ancestry = title(c.Ancestry)
	}
	at := c.AttrsAt()
	s.Attrs = at

	// Conditions: Exhausted is a penalty on every test; Enhanced and
	// Diminished change an attribute for tests only.
	testAttr := map[string]int{}
	for k, v := range at {
		testAttr[k] = v
	}
	for _, cond := range c.Conditions {
		name, n := ConditionValue(cond)
		low := strings.ToLower(name)
		switch {
		case low == "exhausted":
			s.Penalty += abs(n)
		case strings.HasPrefix(low, "enhanced") || strings.HasPrefix(low, "diminished"):
			for _, a := range Attrs {
				if strings.Contains(low, a) || strings.Contains(low, strings.ToLower(AttrNames[a])) {
					if strings.HasPrefix(low, "enhanced") {
						testAttr[a] += abs(n)
					} else {
						testAttr[a] -= abs(n)
					}
				}
			}
		}
		s.Conditions = append(s.Conditions, cond)
	}

	s.Defenses = map[string]int{}
	for _, d := range Defenses {
		s.Defenses[d.Id] = 10 + at[d.A] + at[d.B]
	}

	// Health by the advancement table, Strength counting as it is now.
	hp := 0
	for lv := 1; lv <= c.Level; lv++ {
		hp += healthAt(r.Row(lv), lv, at["str"])
	}
	s.Health = Pool{Max: hp, Current: max(0, hp-c.Damage)}
	s.Focus = Pool{Max: 2 + at["wil"], Current: max(0, 2+at["wil"]-c.FocusSpent)}
	if Invested(c, r) {
		m := 2 + max(at["awa"], at["pre"])
		s.Investiture = &Pool{Max: m, Current: max(0, m-c.InvestitureSpent)}
	}
	s.Movement, s.Lifting, s.Carrying = Movement(at["spd"]), Lifting(at["str"]), Carrying(at["str"])
	s.Recovery, s.Senses = RecoveryDie(at["wil"]), SensesRange(at["awa"])
	for _, cond := range c.Conditions {
		if n, _ := ConditionValue(cond); strings.EqualFold(n, "slowed") || strings.EqualFold(n, "prone") {
			s.Movement /= 2
		}
	}

	// Skills.
	ranks := c.Ranks()
	for _, sk := range r.CoreSkills() {
		s.Skills = append(s.Skills, SkillLine{Id: sk.Id, Name: sk.Name, Attr: sk.Attr, Kind: sk.Kind,
			Rank: ranks[sk.Id], Mod: testAttr[sk.Attr] + ranks[sk.Id] - s.Penalty})
	}
	// Power skills: any with ranks, and those a path brings.
	powers := map[string]bool{}
	for _, id := range c.PathIds() {
		if p := r.Path(id); p != nil {
			for _, sg := range p.Surges {
				powers[Slug(sg)] = true
			}
			if p.Kind == "metalborn" {
				powers["allomancy"] = true
			}
		}
	}
	for id, n := range ranks {
		if sk := r.Skill(id); sk != nil && sk.Power && n > 0 {
			powers[sk.Id] = true
		}
	}
	pids := []string{}
	for id := range powers {
		pids = append(pids, id)
	}
	sort.Strings(pids)
	for _, id := range pids {
		name, attr := title(strings.ReplaceAll(id, "_", " ")), "wil"
		if sk := r.Skill(id); sk != nil {
			name, attr = sk.Name, sk.Attr
		}
		s.Skills = append(s.Skills, SkillLine{Id: id, Name: name, Attr: attr, Kind: "power", Power: true,
			Rank: ranks[id], Mod: testAttr[attr] + ranks[id] - s.Penalty})
	}

	// Paths and talents.
	count := map[string]int{}
	tlevel := map[string]int{}
	tfrom := map[string]string{}
	for _, l := range c.Levels {
		if l.Level > c.Level {
			continue
		}
		if l.Talent != "" {
			tlevel[l.Talent], tfrom[l.Talent] = l.Level, "path"
		}
		if l.Bonus != "" {
			tlevel[l.Bonus], tfrom[l.Bonus] = l.Level, "ancestry"
		}
	}
	for _, id := range c.TalentIds() {
		tl := TalentLine{Id: id, Name: id, Level: tlevel[id], From: tfrom[id]}
		if t := r.Talent(id); t != nil {
			tl.Id, tl.Name, tl.Path, tl.Activation, tl.Cost, tl.Text = t.Id, t.Name, t.Path, t.Activation, t.Cost, t.Text
			if t.Key {
				tl.From = "key"
			}
			count[t.Path]++
		} else {
			tl.Custom = true
			tl.Name = customName(id)
		}
		s.Talents = append(s.Talents, tl)
	}
	walked := c.PathIds()
	for _, t := range s.Talents {
		if t.Path != "" && !contains(walked, t.Path) {
			walked = append(walked, t.Path)
		}
	}
	for _, id := range walked {
		pl := PathLine{Id: id, Name: title(id), Talents: count[id]}
		if p := r.Path(id); p != nil {
			pl.Name, pl.Kind = p.Name, p.Kind
		}
		s.Paths = append(s.Paths, pl)
	}

	// Expertises.
	s.ExpertiseSlots = 2 + max(0, at["int"])
	have := map[string]bool{}
	for _, e := range c.Expertises {
		el := ExpertiseLine{Id: Slug(e), Name: e}
		if x := r.Expertise(e); x != nil {
			el = ExpertiseLine{Id: x.Id, Name: x.Name, Kind: x.Kind, Summary: x.Summary}
		}
		have[el.Id] = true
		s.Expertises = append(s.Expertises, el)
	}

	// Armor and weapons.
	if a := r.ArmorPiece(c.Armor, c.Setting); a != nil {
		s.Deflect, s.DeflectFrom, s.Armor = a.Deflect, a.Name, a.Name
	}
	mods := map[string]int{}
	for _, sk := range s.Skills {
		mods[sk.Id] = sk.Mod
	}
	for _, wid := range c.Weapons {
		w := r.Weapon(wid, c.Setting)
		if w == nil {
			s.Weapons = append(s.Weapons, Attack{Id: Slug(wid), Name: customName(wid)})
			continue
		}
		skill := Slug(strings.SplitN(w.Skill, " or ", 2)[0])
		if alt := strings.SplitN(w.Skill, " or ", 2); len(alt) == 2 && mods[Slug(alt[1])] > mods[skill] {
			skill = Slug(alt[1])
		}
		mod := mods[skill]
		at := Attack{Id: w.Id, Name: w.Name, Skill: skill, Mod: mod, Damage: w.Damage, Type: w.Type,
			Range: w.RangeText, Traits: w.Traits, Expert: w.ExpertTraits,
			Expertise: have[w.Id] || have[Slug(w.Name)] || have[Slug(w.Name)+"s"]}
		if w.Damage != "" {
			at.Hit = strings.TrimSpace(fmt.Sprintf("%s %s %s", w.Damage, signedSpace(mod), w.Type))
			at.Graze = strings.TrimSpace(w.Damage + " " + w.Type)
		}
		s.Weapons = append(s.Weapons, at)
	}
	// Everyone can fight unarmed: a die by Strength, plus Athletics.
	ud := UnarmedDie(at["str"])
	un := Attack{Id: "unarmed", Name: "Unarmed", Skill: "athletics", Mod: mods["athletics"], Damage: ud,
		Type: "impact", Range: "melee", Traits: []string{"unique"}, Expert: []string{"momentum", "offhand"}}
	if ud == "1" {
		un.Hit, un.Graze, un.Damage = fmt.Sprintf("%d impact", 1+mods["athletics"]), "1 impact", "1"
	} else {
		un.Hit, un.Graze = fmt.Sprintf("%s %s impact", ud, signedSpace(mods["athletics"])), ud+" impact"
	}
	s.Weapons = append(s.Weapons, un)

	s.Money = MoneyText(c.Money, c.Setting)
	s.Injuries = c.Injuries
	if c.Power != "" {
		s.Power = c.Power
		s.PowerName = title(c.Power)
		if m := r.Metal(c.Power); m != nil {
			s.PowerName = m.Name + " (" + m.Misting + ")"
		}
	}
	missing := 0
	for lv := 1; lv <= min(c.Level, 21); lv++ {
		row := r.Row(lv)
		var cl Climb
		for _, l := range c.Levels {
			if l.Level == lv {
				cl = l
			}
		}
		if lv <= 20 && row.Talents > 0 && cl.Talent == "" {
			missing++
		}
		if row.Ancestry && cl.Bonus == "" {
			missing++
		}
	}
	if missing > 0 {
		s.Unspent = append(s.Unspent, fmt.Sprintf("%d talent%s to choose from your handbook", missing, plural(missing)))
	}
	if n := len(c.Expertises); n < s.ExpertiseSlots {
		s.Unspent = append(s.Unspent, fmt.Sprintf("%d expertise%s to choose", s.ExpertiseSlots-n, plural(s.ExpertiseSlots-n)))
	}
	return s
}

// healthAt is the health a level brings: "10+str", "+5", "+4+str".
func healthAt(row *AdvanceRow, level, str int) int {
	h := strings.ReplaceAll(strings.ToLower(row.Health), " ", "")
	if row.Level != level && level > 20 {
		h = "+1"
	}
	n := 0
	for _, part := range strings.Split(strings.ReplaceAll(h, "+", " +"), " ") {
		part = strings.TrimPrefix(part, "+")
		switch {
		case part == "":
		case strings.HasPrefix(part, "str"):
			n += str
		default:
			n += atoi(strings.TrimSuffix(part, "health"))
		}
	}
	return n
}

// MoneyText writes money in a setting's unit.
func MoneyText(n float64, setting string) string {
	unit := "mk"
	if setting == Mistborn {
		unit = "bx"
	}
	v := strconv.FormatFloat(n, 'f', 2, 64)
	v = strings.TrimSuffix(strings.TrimRight(v, "0"), ".")
	return v + " " + unit
}

// ParseMoney reads "12.5 mk", "40 bx", "12".
func ParseMoney(s string) float64 {
	f := strings.Fields(strings.ToLower(s))
	if len(f) == 0 {
		return 0
	}
	n, _ := strconv.ParseFloat(strings.TrimRight(f[0], "mkbx"), 64)
	return n
}

func settingName(s string) string {
	if s == Mistborn {
		return "Mistborn"
	}
	return "Stormlight"
}

// customName is what a talent or item the rules don't know is shown as.
func customName(id string) string {
	if strings.ContainsAny(id, " ") || strings.ToLower(id) != id {
		return id
	}
	return title(strings.ReplaceAll(id, "_", " "))
}

func title(s string) string {
	f := strings.Fields(s)
	for i, w := range f {
		if len(w) > 0 && (i == 0 || len(w) > 3) {
			f[i] = strings.ToUpper(w[:1]) + w[1:]
		}
	}
	return strings.Join(f, " ")
}

func signed(n int) string {
	if n >= 0 {
		return "+" + strconv.Itoa(n)
	}
	return strconv.Itoa(n)
}

func signedSpace(n int) string {
	if n >= 0 {
		return "+ " + strconv.Itoa(n)
	}
	return "- " + strconv.Itoa(-n)
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
