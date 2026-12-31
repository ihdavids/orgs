package pf2e

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Character is what a character file stores: every choice, and the state of
// play. Compute works everything else out from it.
type Character struct {
	Id       string `json:"id"`
	Name     string `json:"name"`
	Player   string `json:"player"`
	Pronouns string `json:"pronouns"`
	Level    int    `json:"level"`

	Ancestry   string `json:"ancestry"`
	Heritage   string `json:"heritage"`
	Background string `json:"background"`
	Class      string `json:"class"`
	Deity      string `json:"deity"`

	// Attribute boosts at level 1: the ancestry's free ones, the
	// background's two (one of its pair, one free), the class's key and four
	// free ones. Later boosts are on their level.
	AncestryBoosts   []string `json:"ancestryBoosts"`
	BackgroundBoosts []string `json:"backgroundBoosts"`
	Key              string   `json:"key"`
	FreeBoosts       []string `json:"freeBoosts"`

	// Skills trained at level 1 beyond the class's and the background's,
	// and Lore skills.
	Skills    []string `json:"skills"`
	Lore      []string `json:"lore"`
	Languages []string `json:"languages"`

	// Choices are what a feature asked to be picked: arcane-school →
	// school-of-battle-magic, tradition → arcane (a draconic bloodline),
	// fighter-weapon-mastery → sword.
	Choices map[string]string `json:"choices"`

	// Levels are each level's choices, level 1 included (its feats and
	// spells).
	Levels []Climb `json:"levels"`

	// Gear: weapons and armor as "longsword +1 striking", ids with runes.
	Weapons   []string `json:"weapons"`
	Armor     string   `json:"armor"`
	Shield    string   `json:"shield"`
	Inventory []string `json:"inventory"`
	Coins     Coins    `json:"coins"`

	// Play state.
	Damage       int              `json:"damage"`
	TempHP       int              `json:"tempHP"`
	HeroPoints   int              `json:"heroPoints"`
	Dying        int              `json:"dying"`
	Wounded      int              `json:"wounded"`
	Doomed       int              `json:"doomed"`
	Conditions   []string         `json:"conditions"`
	FocusSpent   int              `json:"focusSpent"`
	SlotsUsed    map[int]int      `json:"slotsUsed"`
	Prepared     map[int][]string `json:"prepared"`
	ShieldDamage int              `json:"shieldDamage"`
	Image        string           `json:"image"`
	// SheetSkin is the look worg's sheet wears (PF_SHEET_SKIN; empty is
	// the plain paper). The skins are worg's own (sheetskins.ts).
	SheetSkin string `json:"sheetSkin,omitempty"`
}

// Climb is one level's choices.
type Climb struct {
	Level int `json:"level"`
	// Boosts: four attributes at 5, 10, 15 and 20.
	Boosts []string `json:"boosts,omitempty"`
	// Skill is the skill a skill increase raised.
	Skill string `json:"skill,omitempty"`
	// Feats by slot: ancestry, class, general, skill.
	Feats map[string]string `json:"feats,omitempty"`
	// Spells learned at this level (a repertoire, a spellbook).
	Spells []string `json:"spells,omitempty"`
}

type Coins struct {
	PP int `json:"pp"`
	GP int `json:"gp"`
	SP int `json:"sp"`
	CP int `json:"cp"`
}

// InGP is the purse's worth in gold.
func (c Coins) InGP() float64 {
	return float64(c.PP)*10 + float64(c.GP) + float64(c.SP)/10 + float64(c.CP)/100
}

// ---- the computed sheet -------------------------------------------------------

type Stat struct {
	Id    string `json:"id"`
	Name  string `json:"name"`
	Attr  string `json:"attr,omitempty"`
	Rank  int    `json:"rank"`
	Bonus int    `json:"bonus"`
	// Parts says what the bonus is made of: "+3 Wis, +5 expert".
	Parts []string `json:"parts,omitempty"`
	Note  string   `json:"note,omitempty"`
}

type SheetStrike struct {
	Name   string `json:"name"`
	Item   string `json:"item,omitempty"`
	Attack int    `json:"attack"`
	// MAP is the second and third attack's bonus.
	MAP    [2]int   `json:"map"`
	Damage string   `json:"damage"`
	Type   string   `json:"type"`
	Traits []string `json:"traits"`
	Range  int      `json:"range,omitempty"`
	Rank   int      `json:"rank"`
	Group  string   `json:"group,omitempty"`
}

type SheetFeature struct {
	Id      string   `json:"id"`
	Name    string   `json:"name"`
	Level   int      `json:"level"`
	From    string   `json:"from"` // ancestry, heritage, background, class, a feat slot
	Actions string   `json:"actions,omitempty"`
	Traits  []string `json:"traits,omitempty"`
	Text    string   `json:"text"`
}

type SheetSpell struct {
	Id       string   `json:"id"`
	Name     string   `json:"name"`
	Rank     int      `json:"rank"`
	Cast     string   `json:"cast"`
	Range    string   `json:"range,omitempty"`
	Area     string   `json:"area,omitempty"`
	Targets  string   `json:"targets,omitempty"`
	Defense  string   `json:"defense,omitempty"`
	Duration string   `json:"duration,omitempty"`
	Damage   []string `json:"damage,omitempty"`
	Traits   []string `json:"traits,omitempty"`
	Text     string   `json:"text"`
}

type Casting struct {
	Tradition string `json:"tradition"`
	Kind      string `json:"kind"` // prepared, spontaneous
	Attr      string `json:"attr"`
	Rank      int    `json:"rank"`
	Attack    int    `json:"attack"`
	DC        int    `json:"dc"`
	Cantrips  int    `json:"cantrips"`
	// Slots by spell rank (1-10), and how many are used.
	Slots   map[int]int `json:"slots"`
	Used    map[int]int `json:"used"`
	MaxRank int         `json:"maxRank"`
	// Known: a repertoire, a spellbook; the whole list for a cleric or druid
	// is not listed, they prepare from it.
	Known     []SheetSpell     `json:"known"`
	Prepared  map[int][]string `json:"prepared,omitempty"`
	WholeList bool             `json:"wholeList"`
	// Learn is how many spells a level-up adds to Known.
	FocusMax   int `json:"focusMax"`
	FocusSpent int `json:"focusSpent"`
	// CantripRank is the rank cantrips are heightened to.
	CantripRank int `json:"cantripRank"`
}

type Sheet struct {
	Character  *Character `json:"character"`
	Name       string     `json:"name"`
	Level      int        `json:"level"`
	Ancestry   string     `json:"ancestry"`
	Heritage   string     `json:"heritage"`
	Background string     `json:"background"`
	Class      string     `json:"class"`
	Subclass   string     `json:"subclass,omitempty"`
	Deity      string     `json:"deity,omitempty"`
	Size       string     `json:"size"`
	Traits     []string   `json:"traits"`
	KeyAttr    string     `json:"keyAttr"`

	Attrs map[string]int `json:"attrs"`
	// Partial: an attribute boosted once above +4 (a second partial boost makes +1).
	Partial map[string]bool `json:"partial,omitempty"`

	HPMax    int `json:"hpMax"`
	HP       int `json:"hp"`
	TempHP   int `json:"tempHP"`
	Dying    int `json:"dying"`
	DyingMax int `json:"dyingMax"`
	Wounded  int `json:"wounded"`
	Doomed   int `json:"doomed"`
	Hero     int `json:"heroPoints"`

	AC         Stat   `json:"ac"`
	Perception Stat   `json:"perception"`
	Saves      []Stat `json:"saves"`
	ClassDC    Stat   `json:"classDC"`
	Skills     []Stat `json:"skills"`
	Lore       []Stat `json:"lore"`
	// Proficiencies with weapons and armor, by category.
	Attacks  map[string]int `json:"attacks"`
	Defenses map[string]int `json:"defenses"`

	Speed        int           `json:"speed"`
	SpeedNote    string        `json:"speedNote,omitempty"`
	Senses       []string      `json:"senses"`
	Languages    []string      `json:"languages"`
	Strikes      []SheetStrike `json:"strikes"`
	ArmorName    string        `json:"armorName,omitempty"`
	CheckPenalty int           `json:"checkPenalty,omitempty"`
	Shield       *SheetShield  `json:"shield,omitempty"`

	Casting    *Casting       `json:"casting,omitempty"`
	Features   []SheetFeature `json:"features"`
	Feats      []SheetFeature `json:"feats"`
	Conditions []string       `json:"conditions"`

	Bulk       float64  `json:"bulk"`
	BulkLimit  int      `json:"bulkLimit"`
	BulkMax    int      `json:"bulkMax"`
	Encumbered bool     `json:"encumbered"`
	Inventory  []string `json:"inventory"`
	Coins      Coins    `json:"coins"`

	Health   string   `json:"health"`
	Problems []string `json:"problems,omitempty"`
}

type SheetShield struct {
	Name     string `json:"name"`
	AC       int    `json:"ac"`
	Hardness int    `json:"hardness"`
	HP       int    `json:"hp"`
	BT       int    `json:"bt"`
	Damage   int    `json:"damage"`
}

// ---- computing ------------------------------------------------------------------

// ProfBonus is a rank's bonus at a level: untrained 0, else rank × 2 + level.
func ProfBonus(rank, level int) int {
	if rank <= Untrained {
		return 0
	}
	return 2*rank + level
}

func signed(n int) string {
	if n >= 0 {
		return "+" + strconv.Itoa(n)
	}
	return strconv.Itoa(n)
}

// ClimbAt is a level's choices (empty when there are none yet).
func (c *Character) ClimbAt(lv int) *Climb {
	for i := range c.Levels {
		if c.Levels[i].Level == lv {
			return &c.Levels[i]
		}
	}
	c.Levels = append(c.Levels, Climb{Level: lv, Feats: map[string]string{}})
	sort.Slice(c.Levels, func(a, b int) bool { return c.Levels[a].Level < c.Levels[b].Level })
	return c.ClimbAt(lv)
}

// AttrMods works the six modifiers out from every boost and flaw.
func AttrMods(c *Character, r *Rules) (map[string]int, map[string]bool) {
	mods := map[string]int{}
	partial := map[string]bool{}
	boost := func(a string) {
		if a == "" {
			return
		}
		if mods[a] >= 4 {
			if partial[a] {
				mods[a]++
				partial[a] = false
			} else {
				partial[a] = true
			}
			return
		}
		mods[a]++
	}
	if a := r.Ancestry(c.Ancestry); a != nil {
		for _, b := range a.Boosts {
			boost(b)
		}
		for _, f := range a.Flaws {
			mods[f]--
		}
	}
	for _, b := range c.AncestryBoosts {
		boost(b)
	}
	for _, b := range c.BackgroundBoosts {
		boost(b)
	}
	boost(c.Key)
	for _, b := range c.FreeBoosts {
		boost(b)
	}
	for _, l := range c.Levels {
		if l.Level <= c.Level {
			for _, b := range l.Boosts {
				boost(b)
			}
		}
	}
	for k, v := range partial {
		if !v {
			delete(partial, k)
		}
	}
	return mods, partial
}

// Taken are the character's feats, by id, with the level and slot of each.
func (c *Character) Taken() []TakenFeat {
	out := []TakenFeat{}
	for _, l := range c.Levels {
		if l.Level > c.Level {
			continue
		}
		for _, slot := range FeatSlots {
			if id := l.Feats[slot]; id != "" {
				out = append(out, TakenFeat{Id: id, Level: l.Level, Slot: slot})
			}
		}
	}
	return out
}

type TakenFeat struct {
	Id    string
	Level int
	Slot  string
}

// FeatSlots in the order a level asks them.
var FeatSlots = []string{"ancestry", "class", "skill", "general", "bonus"}

func (c *Character) hasFeat(id string) bool {
	for _, t := range c.Taken() {
		if t.Id == id {
			return true
		}
	}
	return false
}

// ClassFeatures are the class's features up to the character's level, with
// the options picked for those that ask, and the subclass's own.
func ClassFeatures(c *Character, r *Rules) []*Feature {
	cl := r.Class(c.Class)
	if cl == nil {
		return nil
	}
	out := []*Feature{}
	for _, ref := range cl.Features {
		if ref.Level > c.Level {
			continue
		}
		f := r.ClassFeature(ref.Id)
		if f == nil {
			continue
		}
		fl := *f
		fl.Level = ref.Level
		out = append(out, &fl)
		if f.Choose != "" {
			if o := r.ClassFeature(c.Choices[f.Id]); o != nil {
				ol := *o
				ol.Level = ref.Level
				out = append(out, &ol)
			}
		}
	}
	return out
}

// Tradition is the spell list the character casts from, "" for none.
func Tradition(c *Character, r *Rules) string {
	cl := r.Class(c.Class)
	if cl == nil || cl.Casting == "" {
		return ""
	}
	switch cl.Tradition {
	case "bloodline", "patron":
		for _, f := range ClassFeatures(c, r) {
			if f.Tradition == "variable" {
				return c.Choices["tradition"]
			}
			if f.Tradition != "" {
				return f.Tradition
			}
		}
		return ""
	}
	return cl.Tradition
}

// Ranks are every proficiency the character has: the class's start, its
// features and the subclass's, the skills trained and raised, and feats.
func Ranks(c *Character, r *Rules) map[string]int {
	rk := map[string]int{}
	up := func(k string, v int) {
		if v > rk[k] {
			rk[k] = v
		}
	}
	cl := r.Class(c.Class)
	if cl != nil {
		up("perception", cl.Perception)
		for k, v := range cl.Saves {
			up(k, v)
		}
		for k, v := range cl.Attacks {
			up(k, v)
		}
		for k, v := range cl.Defenses {
			up(k, v)
		}
		up("classdc", Trained)
		if cl.Casting != "" {
			up("spellcasting", Trained)
		}
		for _, s := range cl.Trained {
			up("skill:"+s, Trained)
		}
	}
	for _, f := range ClassFeatures(c, r) {
		for k, v := range f.Profs {
			up(k, v)
		}
	}
	if b := r.Background(c.Background); b != nil {
		for _, s := range b.Skills {
			up("skill:"+s, Trained)
		}
	}
	for _, s := range c.Skills {
		up("skill:"+s, Trained)
	}
	if d := r.Deity(c.Deity); d != nil && (c.Class == "cleric" || c.Class == "champion") {
		for _, s := range d.Skill {
			up("skill:"+s, Trained)
		}
	}
	for _, t := range c.Taken() {
		if f := r.Feat(t.Id); f != nil {
			for k, v := range f.Profs {
				up(k, v)
			}
		}
		if t.Id == "canny-acumen" {
			if k := c.Choices["canny-acumen"]; k != "" {
				up(k, Expert)
				if c.Level >= 17 {
					up(k, Master)
				}
			}
		}
	}
	// Skill increases, in level order: each raises a skill one rank.
	for _, l := range c.Levels {
		if l.Level <= c.Level && l.Skill != "" {
			k := "skill:" + l.Skill
			rk[k]++
		}
	}
	return rk
}

var runeRe = regexp.MustCompile(`^\+([1-3])$`)

// Gear is a weapon or armor entry with its runes: "longsword +1 striking".
type Gear struct {
	Item     *Item
	Name     string
	Potency  int
	Striking int // 1 striking, 2 greater, 3 major; for armor, resilient
	Runes    []string
}

// ParseGear reads "longsword +1 striking flaming" (or the item's name).
func ParseGear(r *Rules, s string) Gear {
	g := Gear{}
	words := strings.Fields(strings.ToLower(s))
	base := []string{}
	for i := 0; i < len(words); i++ {
		w := words[i]
		switch {
		case runeRe.MatchString(w):
			g.Potency = int(w[1] - '0')
		case w == "striking" || w == "resilient":
			g.Striking = max(g.Striking, 1)
		case (w == "greater" || w == "major") && i+1 < len(words) && (words[i+1] == "striking" || words[i+1] == "resilient"):
			if w == "greater" {
				g.Striking = 2
			} else {
				g.Striking = 3
			}
			i++
		case len(base) > 0 && g.Potency > 0:
			g.Runes = append(g.Runes, w)
		default:
			base = append(base, w)
		}
	}
	id := strings.Join(base, "-")
	g.Item = r.Item(id)
	if g.Item == nil {
		g.Item = r.Item(slugify(strings.Join(base, " ")))
	}
	g.Name = strings.Join(base, " ")
	if g.Item != nil {
		g.Name = g.Item.Name
	}
	return g
}

func slugify(s string) string {
	s = strings.ToLower(strings.ReplaceAll(s, "'", ""))
	var b strings.Builder
	dash := false
	for _, ch := range s {
		if (ch >= 'a' && ch <= 'z') || (ch >= '0' && ch <= '9') {
			b.WriteRune(ch)
			dash = false
		} else if !dash && b.Len() > 0 {
			b.WriteByte('-')
			dash = true
		}
	}
	return strings.TrimRight(b.String(), "-")
}

// GearText writes a Gear back as ParseGear reads it.
func GearText(g Gear) string {
	parts := []string{}
	if g.Item != nil {
		parts = append(parts, g.Item.Id)
	} else {
		parts = append(parts, g.Name)
	}
	if g.Potency > 0 {
		parts = append(parts, "+"+strconv.Itoa(g.Potency))
	}
	word := "striking"
	if g.Item != nil && g.Item.Damage == "" {
		word = "resilient"
	}
	switch g.Striking {
	case 1:
		parts = append(parts, word)
	case 2:
		parts = append(parts, "greater", word)
	case 3:
		parts = append(parts, "major", word)
	}
	return strings.Join(append(parts, g.Runes...), " ")
}

func valued(conds []string, name string) int {
	for _, c := range conds {
		f := strings.Fields(strings.ToLower(c))
		if len(f) > 0 && f[0] == name {
			if len(f) > 1 {
				return atoi(f[1])
			}
			return 1
		}
	}
	return 0
}

func hasCond(conds []string, name string) bool {
	for _, c := range conds {
		if f := strings.Fields(strings.ToLower(c)); len(f) > 0 && f[0] == name {
			return true
		}
	}
	return false
}

func atoi(s string) int {
	n, _ := strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(s), "+")))
	return n
}

// Compute works the whole sheet out.
func Compute(c *Character, r *Rules) *Sheet {
	if c.Level < 1 {
		c.Level = 1
	}
	if c.Choices == nil {
		c.Choices = map[string]string{}
	}
	s := &Sheet{Character: c, Name: c.Name, Level: c.Level, Conditions: c.Conditions, Coins: c.Coins,
		Inventory: c.Inventory, Hero: c.HeroPoints, Dying: c.Dying, Wounded: c.Wounded, Doomed: c.Doomed, TempHP: c.TempHP}
	mods, partial := AttrMods(c, r)
	s.Attrs, s.Partial = mods, partial
	rk := Ranks(c, r)
	lv := c.Level
	anc := r.Ancestry(c.Ancestry)
	cl := r.Class(c.Class)
	if anc != nil {
		s.Ancestry, s.Size, s.Speed = anc.Name, anc.Size, anc.Speed
		s.Traits = append(s.Traits, anc.Traits...)
		s.Languages = append(s.Languages, anc.Languages...)
		if anc.Vision != "" {
			s.Senses = append(s.Senses, strings.ReplaceAll(anc.Vision, "-", " "))
		}
	} else if c.Ancestry != "" {
		s.Problems = append(s.Problems, "no ancestry called "+c.Ancestry)
	}
	if h := r.Heritage(c.Heritage); h != nil {
		s.Heritage = h.Name
		for _, t := range h.Traits {
			if !has(s.Traits, t) {
				s.Traits = append(s.Traits, t)
			}
		}
		s.Features = append(s.Features, SheetFeature{Id: h.Id, Name: h.Name, Level: 1, From: "heritage", Text: h.Text})
		if strings.Contains(strings.ToLower(h.Text), "low-light vision") && !has(s.Senses, "low light vision") && !has(s.Senses, "darkvision") {
			s.Senses = append(s.Senses, "low light vision")
		}
	}
	for _, l := range c.Languages {
		if !has(s.Languages, l) {
			s.Languages = append(s.Languages, l)
		}
	}
	if b := r.Background(c.Background); b != nil {
		s.Background = b.Name
	}
	if d := r.Deity(c.Deity); d != nil {
		s.Deity = d.Name
	}
	if cl != nil {
		s.Class = cl.Name
		s.KeyAttr = c.Key
		if s.KeyAttr == "" && len(cl.Key) > 0 {
			s.KeyAttr = cl.Key[0]
		}
	} else if c.Class != "" {
		s.Problems = append(s.Problems, "no class called "+c.Class)
	}

	// Hit Points.
	hp := 0
	if anc != nil {
		hp += anc.HP
	}
	if cl != nil {
		hp += (cl.HP + mods["con"]) * lv
	}
	if c.hasFeat("toughness") {
		hp += lv
	}
	s.HPMax = max(hp, 1)
	s.HP = max(s.HPMax-c.Damage, 0)
	s.DyingMax = 4 - c.Doomed
	if c.hasFeat("diehard") {
		s.DyingMax++
	}

	// Armor.
	armor := ParseGear(r, c.Armor)
	cat, itemAC, dexCap, strReq := "unarmored", 0, 99, 0
	if c.Armor != "" && armor.Item != nil {
		cat, itemAC, dexCap, strReq = armor.Item.Category, armor.Item.AC, armor.Item.DexCap, armor.Item.Strength
		if dexCap == 0 && cat == "unarmored" {
			dexCap = 99
		}
		s.ArmorName = strings.TrimSpace(fmt.Sprintf("%s %s", armor.Item.Name, runeWords(armor, "resilient")))
		if armor.Item.CheckPenalty != 0 && mods["str"] < strReq {
			s.CheckPenalty = armor.Item.CheckPenalty
		}
		if armor.Item.SpeedPenalty != 0 {
			sp := armor.Item.SpeedPenalty
			if mods["str"] >= strReq {
				sp += 5
			}
			if sp < 0 {
				s.Speed += sp
				s.SpeedNote = fmt.Sprintf("%d ft from armor", sp)
			}
		}
	} else if c.Armor != "" {
		s.Problems = append(s.Problems, "no armor called "+c.Armor)
	}
	dex := min(mods["dex"], dexCap)
	acRank := rk[cat]
	s.AC = Stat{Id: "ac", Name: "Armor Class", Rank: acRank,
		Bonus: 10 + dex + ProfBonus(acRank, lv) + itemAC + armor.Potency,
		Parts: nonzero("10", "", dex, "Dex", ProfBonus(acRank, lv), RankNames[acRank], itemAC, "armor", armor.Potency, "potency")}
	if dexCap < mods["dex"] {
		s.AC.Note = fmt.Sprintf("Dex capped at %s", signed(dexCap))
	}
	if sh := r.Item(c.Shield); sh != nil {
		s.Shield = &SheetShield{Name: sh.Name, AC: sh.AC, Hardness: sh.Hardness, HP: sh.HP, BT: sh.HP / 2, Damage: c.ShieldDamage}
	}
	s.Attacks, s.Defenses = map[string]int{}, map[string]int{}
	for _, k := range []string{"simple", "martial", "advanced", "unarmed"} {
		s.Attacks[k] = rk[k]
	}
	for _, k := range []string{"unarmored", "light", "medium", "heavy"} {
		s.Defenses[k] = rk[k]
	}

	// Perception, saves, class DC.
	s.Perception = stat("perception", "Perception", "wis", rk["perception"], lv, mods)
	if c.hasFeat("incredible-initiative") {
		s.Perception.Note = "+2 to initiative"
	}
	resilient := armor.Striking
	for _, sv := range []struct{ id, name, attr string }{{"fortitude", "Fortitude", "con"}, {"reflex", "Reflex", "dex"}, {"will", "Will", "wis"}} {
		st := stat(sv.id, sv.name, sv.attr, rk[sv.id], lv, mods)
		if resilient > 0 {
			st.Bonus += resilient
			st.Parts = append(st.Parts, signed(resilient)+" resilient")
		}
		s.Saves = append(s.Saves, st)
	}
	s.ClassDC = stat("classdc", "Class DC", s.KeyAttr, rk["classdc"], lv, mods)
	s.ClassDC.Bonus += 10

	// Skills.
	for _, k := range Skills {
		st := stat(k, title(k), SkillAttr[k], rk["skill:"+k], lv, mods)
		if (SkillAttr[k] == "str" || SkillAttr[k] == "dex") && s.CheckPenalty != 0 && k != "thievery" {
			flexible := armor.Item != nil && has(armor.Item.Traits, "flexible") && (k == "acrobatics" || k == "athletics")
			if !flexible {
				st.Bonus += s.CheckPenalty
				st.Parts = append(st.Parts, signed(s.CheckPenalty)+" armor")
			}
		}
		s.Skills = append(s.Skills, st)
	}
	lores := append([]string{}, c.Lore...)
	if b := r.Background(c.Background); b != nil {
		for _, l := range b.Lore {
			if !hasFold(lores, l) {
				lores = append(lores, l)
			}
		}
	}
	for _, l := range lores {
		k := "lore:" + strings.ToLower(l)
		rank := max(rk[k], Trained)
		st := stat(k, l, "int", rank, lv, mods)
		s.Lore = append(s.Lore, st)
	}

	// Strikes.
	group := c.Choices["fighter-weapon-mastery"]
	strike := func(name string, it *Item, g Gear) SheetStrike {
		catRank := rk[it.Category]
		if group != "" && it.Group == group && c.Class == "fighter" {
			bump := 0
			if lv >= 5 {
				bump = Master
			}
			if lv >= 13 {
				bump = Legendary
			}
			catRank = max(catRank, bump)
		}
		ranged := it.Range > 0
		attr := "str"
		if ranged || (has(it.Traits, "finesse") && mods["dex"] > mods["str"]) {
			attr = "dex"
		}
		atk := ProfBonus(catRank, lv) + mods[attr] + g.Potency
		step := 5
		if has(it.Traits, "agile") {
			step = 4
		}
		dice := 1 + g.Striking
		die := strings.TrimLeft(it.Damage, "0123456789")
		bonus := 0
		switch {
		case !ranged:
			bonus = mods["str"]
		case firstTrait(it.Traits, "thrown") != "":
			bonus = mods["str"]
		case has(it.Traits, "propulsive"):
			if mods["str"] > 0 {
				bonus = mods["str"] / 2
			} else {
				bonus = mods["str"]
			}
		}
		if spec := specialization(c, r, catRank); spec > 0 {
			bonus += spec
		}
		dmg := fmt.Sprintf("%d%s", dice, die)
		if bonus != 0 {
			dmg += signed(bonus)
		}
		return SheetStrike{Name: name, Item: it.Id, Attack: atk, MAP: [2]int{atk - step, atk - 2*step}, Damage: dmg,
			Type: it.DamageType, Traits: it.Traits, Range: it.Range, Rank: catRank, Group: it.Group}
	}
	for _, w := range c.Weapons {
		g := ParseGear(r, w)
		if g.Item == nil || g.Item.Damage == "" {
			s.Problems = append(s.Problems, "no weapon called "+w)
			continue
		}
		name := g.Item.Name
		if rw := runeWords(g, "striking"); rw != "" {
			name = rw + " " + name
		}
		s.Strikes = append(s.Strikes, strike(name, g.Item, g))
	}
	fist := &Item{Id: "fist", Name: "Fist", Category: "unarmed", Damage: "1d4", DamageType: "bludgeoning", Group: "brawling",
		Traits: []string{"agile", "finesse", "nonlethal", "unarmed"}}
	if c.Class == "monk" {
		fist.Damage = "1d6"
		fist.Traits = []string{"agile", "finesse", "unarmed"}
	}
	s.Strikes = append(s.Strikes, strike("Fist", fist, Gear{}))
	for _, af := range ancestryFeatures(c, r) {
		if af.Id == "claws" || af.Id == "bite" || af.Id == "sharp-beak" || af.Id == "sharp-teeth" {
			nat := naturalWeapon(af)
			s.Strikes = append(s.Strikes, strike(nat.Name, nat, Gear{}))
		}
	}

	// Features and feats.
	if anc != nil {
		for _, af := range ancestryFeatures(c, r) {
			s.Features = append(s.Features, SheetFeature{Id: af.Id, Name: af.Name, Level: 1, From: "ancestry", Actions: af.Actions, Traits: af.Traits, Text: af.Text})
		}
	}
	for _, f := range ClassFeatures(c, r) {
		if strings.HasSuffix(f.Id, "-spellcasting") || f.Id == "spell-repertoire" {
			continue
		}
		s.Features = append(s.Features, SheetFeature{Id: f.Id, Name: f.Name, Level: f.Level, From: "class", Actions: f.Actions, Traits: f.Traits, Text: f.Text})
		if f.Choose != "" {
			if o := r.ClassFeature(c.Choices[f.Id]); o != nil && s.Subclass == "" {
				s.Subclass = strings.TrimPrefix(o.Name, "Bloodline: ")
			}
		}
	}
	if b := r.Background(c.Background); b != nil {
		for _, id := range b.Feat {
			if f := r.Feat(id); f != nil {
				s.Feats = append(s.Feats, SheetFeature{Id: f.Id, Name: f.Name, Level: 1, From: "background", Actions: f.Actions, Traits: f.Traits, Text: f.Text})
			}
		}
	}
	for _, t := range c.Taken() {
		f := r.Feat(t.Id)
		if f == nil {
			s.Problems = append(s.Problems, fmt.Sprintf("level %d: no feat called %s", t.Level, t.Id))
			continue
		}
		s.Feats = append(s.Feats, SheetFeature{Id: f.Id, Name: f.Name, Level: t.Level, From: t.Slot, Actions: f.Actions, Traits: f.Traits, Text: f.Text})
		if t.Id == "fleet" {
			s.Speed += 5
		}
	}

	// Spellcasting.
	s.Casting = casting(c, r, rk, mods)

	// Bulk.
	bulk := 0.0
	add := func(b string, n float64) {
		switch b {
		case "L":
			bulk += 0.1 * n
		case "-", "":
		default:
			f, _ := strconv.ParseFloat(b, 64)
			bulk += f * n
		}
	}
	for _, w := range c.Weapons {
		if g := ParseGear(r, w); g.Item != nil {
			add(g.Item.Bulk, 1)
		}
	}
	if armor.Item != nil {
		add(armor.Item.Bulk, 1)
	}
	if sh := r.Item(c.Shield); sh != nil {
		add(sh.Bulk, 1)
	}
	for _, it := range c.Inventory {
		name, n := countOf(it)
		if g := r.Item(slugify(name)); g != nil {
			add(g.Bulk, float64(n))
		}
	}
	bulk += float64(c.Coins.PP+c.Coins.GP+c.Coins.SP+c.Coins.CP) / 1000
	s.Bulk = float64(int(bulk*10+0.5)) / 10
	s.BulkLimit, s.BulkMax = 5+mods["str"], 10+mods["str"]
	s.Encumbered = s.Bulk > float64(s.BulkLimit)

	s.Health = health(s)
	s.Problems = append(s.Problems, problems(c, r, s)...)
	return s
}

func runeWords(g Gear, word string) string {
	parts := []string{}
	if g.Potency > 0 {
		parts = append(parts, "+"+strconv.Itoa(g.Potency))
	}
	switch g.Striking {
	case 1:
		parts = append(parts, word)
	case 2:
		parts = append(parts, "greater "+word)
	case 3:
		parts = append(parts, "major "+word)
	}
	return strings.Join(append(parts, g.Runes...), " ")
}

func firstTrait(traits []string, prefix string) string {
	for _, t := range traits {
		if strings.HasPrefix(t, prefix) {
			return t
		}
	}
	return ""
}

func hasFold(list []string, s string) bool {
	for _, x := range list {
		if strings.EqualFold(x, s) {
			return true
		}
	}
	return false
}

// countOf reads "Rations x4" or "4 torches" into a name and a count.
func countOf(s string) (string, int) {
	f := strings.Fields(s)
	if len(f) > 1 {
		if n, err := strconv.Atoi(strings.TrimPrefix(f[len(f)-1], "x")); err == nil && strings.HasPrefix(f[len(f)-1], "x") {
			return strings.Join(f[:len(f)-1], " "), n
		}
		if n, err := strconv.Atoi(f[0]); err == nil {
			return strings.Join(f[1:], " "), n
		}
	}
	return s, 1
}

func stat(id, name, attr string, rank, lv int, mods map[string]int) Stat {
	p := ProfBonus(rank, lv)
	return Stat{Id: id, Name: name, Attr: attr, Rank: rank, Bonus: mods[attr] + p,
		Parts: nonzero("", "", mods[attr], title(attr), p, RankNames[rank])}
}

// nonzero writes the parts of a bonus that are not 0: a base, then pairs
// of value and word.
func nonzero(base, _ string, pairs ...any) []string {
	out := []string{}
	if base != "" {
		out = append(out, base)
	}
	for i := 0; i+1 < len(pairs); i += 2 {
		if n, _ := pairs[i].(int); n != 0 {
			out = append(out, signed(n)+" "+pairs[i+1].(string))
		}
	}
	return out
}

// specialization is weapon specialization's extra damage at a rank.
func specialization(c *Character, r *Rules, rank int) int {
	spec, greater := false, false
	for _, f := range ClassFeatures(c, r) {
		switch {
		case f.Id == "weapon-specialization":
			spec = true
		case strings.HasPrefix(f.Id, "greater-weapon-specialization"):
			greater = true
		}
	}
	if !spec || rank < Expert {
		return 0
	}
	n := rank // expert 2, master 3, legendary 4
	if greater {
		n *= 2
	}
	return n
}

func ancestryFeatures(c *Character, r *Rules) []*Feature {
	a := r.Ancestry(c.Ancestry)
	if a == nil {
		return nil
	}
	out := []*Feature{}
	for _, id := range a.Features {
		if f := r.AncestryFeature(id); f != nil {
			out = append(out, f)
		}
	}
	return out
}

var naturalRe = regexp.MustCompile(`(\d+d\d+) (\w+) damage`)

func naturalWeapon(f *Feature) *Item {
	it := &Item{Id: f.Id, Name: f.Name, Category: "unarmed", Damage: "1d6", DamageType: "piercing", Group: "brawling",
		Traits: []string{"unarmed"}}
	if m := naturalRe.FindStringSubmatch(f.Text); m != nil {
		it.Damage, it.DamageType = m[1], m[2]
	}
	low := strings.ToLower(f.Text)
	for _, t := range []string{"agile", "finesse"} {
		if strings.Contains(low, t) {
			it.Traits = append(it.Traits, t)
		}
	}
	return it
}

// ---- spells -------------------------------------------------------------------

// spontaneous casters with four slots a rank.
var fourSlots = map[string]bool{"sorcerer": true}

// SlotsAt are a full caster's spell slots at a level, by rank.
func SlotsAt(class string, level int) map[int]int {
	out := map[int]int{}
	top := min((level+1)/2, 9)
	full, fresh := 3, 2
	if fourSlots[class] {
		full, fresh = 4, 3
	}
	for k := 1; k <= top; k++ {
		out[k] = full
	}
	if top < 9 || level == 17 {
		if level%2 == 1 {
			out[top] = fresh
		}
	}
	if level >= 19 {
		out[10] = 1
	}
	if class == "wizard" {
		for k := range out {
			if k <= 9 {
				out[k]++ // the school's curriculum slot
			}
		}
	}
	return out
}

// focusClasses get a focus spell (and a Focus Point) at level 1.
var focusClasses = map[string]bool{"bard": true, "champion": true, "druid": true, "oracle": true,
	"sorcerer": true, "witch": true, "wizard": true, "monk": false, "ranger": false, "cleric": false}

func casting(c *Character, r *Rules, rk map[string]int, mods map[string]int) *Casting {
	cl := r.Class(c.Class)
	if cl == nil {
		return nil
	}
	focus := 0
	if focusClasses[c.Class] {
		focus = 1
	}
	for _, t := range c.Taken() {
		if f := r.Feat(t.Id); f != nil && strings.Contains(f.Text, "Focus Point") && strings.Contains(f.Text, "focus pool") {
			focus++
		}
	}
	focus = min(focus, 3)
	if cl.Casting == "" {
		if focus == 0 {
			return nil
		}
		key := c.Key
		if key == "" && len(cl.Key) > 0 {
			key = cl.Key[0]
		}
		p := ProfBonus(max(rk["classdc"], Trained), c.Level)
		return &Casting{Tradition: "focus", Attr: key, Rank: rk["classdc"], Attack: p + mods[key], DC: 10 + p + mods[key],
			FocusMax: focus, FocusSpent: min(c.FocusSpent, focus), CantripRank: (c.Level + 1) / 2}
	}
	attr := cl.Key[0]
	p := ProfBonus(rk["spellcasting"], c.Level)
	cs := &Casting{Tradition: Tradition(c, r), Kind: cl.Casting, Attr: attr, Rank: rk["spellcasting"],
		Attack: p + mods[attr], DC: 10 + p + mods[attr], Cantrips: 5, Slots: SlotsAt(c.Class, c.Level),
		Used: map[int]int{}, FocusMax: focus, FocusSpent: min(c.FocusSpent, focus), CantripRank: (c.Level + 1) / 2,
		Prepared: c.Prepared}
	for k, v := range c.SlotsUsed {
		cs.Used[k] = min(v, cs.Slots[k])
	}
	for k := range cs.Slots {
		cs.MaxRank = max(cs.MaxRank, k)
	}
	cs.WholeList = c.Class == "cleric" || c.Class == "druid"
	for _, l := range c.Levels {
		if l.Level > c.Level {
			continue
		}
		for _, id := range l.Spells {
			if sp := r.Spell(id); sp != nil {
				cs.Known = append(cs.Known, sheetSpell(sp))
			}
		}
	}
	sort.SliceStable(cs.Known, func(a, b int) bool {
		if cs.Known[a].Rank != cs.Known[b].Rank {
			return cs.Known[a].Rank < cs.Known[b].Rank
		}
		return cs.Known[a].Name < cs.Known[b].Name
	})
	return cs
}

func sheetSpell(sp *Spell) SheetSpell {
	rank := sp.Rank
	if sp.Cantrip {
		rank = 0
	}
	return SheetSpell{Id: sp.Id, Name: sp.Name, Rank: rank, Cast: sp.Cast, Range: sp.Range, Area: sp.Area,
		Targets: sp.Targets, Defense: sp.Defense, Duration: sp.Duration, Damage: sp.Damage, Traits: sp.Traits, Text: sp.Text}
}

// SpellsToLearn is how many spells of each rank (0 = cantrips) a level adds
// to a repertoire or spellbook: a spellbook gains two of any rank it can
// cast (asked as rank -1).
func SpellsToLearn(class string, level int) map[int]int {
	out := map[int]int{}
	switch class {
	case "wizard", "witch":
		if level == 1 {
			out[0], out[1] = 10, 5
		} else {
			out[-1] = 2
		}
	case "bard", "oracle", "sorcerer":
		if level == 1 {
			out[0] = 5
		}
		now, before := SlotsAt(class, level), SlotsAt(class, level-1)
		for k, v := range now {
			if k <= 9 && v > before[k] {
				out[k] = v - before[k]
			}
		}
	}
	return out
}

// ---- health -------------------------------------------------------------------

func health(s *Sheet) string {
	switch {
	case s.Dying > 0:
		return "dying"
	case s.HP == 0:
		return "down"
	case s.HP*4 <= s.HPMax:
		return "critical"
	case s.HP*2 <= s.HPMax:
		return "bloodied"
	case s.HP < s.HPMax:
		return "hurt"
	}
	return "healthy"
}

// problems are the choices the rules do not allow.
func problems(c *Character, r *Rules, s *Sheet) []string {
	out := []string{}
	for _, a := range Attrs {
		if c.Level == 1 && s.Attrs[a] > 4 {
			out = append(out, fmt.Sprintf("%s is %s at level 1; +4 is the most", AttrNames[a], signed(s.Attrs[a])))
		}
	}
	cl := r.Class(c.Class)
	if cl != nil && c.Key != "" && !has(cl.Key, c.Key) {
		out = append(out, fmt.Sprintf("%s is not a %s key attribute", AttrNames[c.Key], cl.Name))
	}
	for _, t := range c.Taken() {
		if f := r.Feat(t.Id); f != nil && f.Level > t.Level {
			out = append(out, fmt.Sprintf("%s is a level %d feat, taken at level %d", f.Name, f.Level, t.Level))
		}
	}
	return out
}

func title(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// Skill is one of the sheet's skills by id.
func (s *Sheet) Skill(id string) Stat {
	for _, x := range s.Skills {
		if x.Id == id {
			return x
		}
	}
	return Stat{Id: id}
}
