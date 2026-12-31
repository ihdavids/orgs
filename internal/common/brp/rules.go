// Package brp is Basic Roleplaying, Chaosium's percentile engine: seven
// characteristics rolled on dice, skills as percentages, a d100 rolled
// under them, hit points that go down fast. The engine's rules text is under
// the ORC License, but there was no free copy of it to work from, so this
// package ships facts and its own wording only: the skill list, the base
// chances, the professions, the weapons and every creature are ours. The
// notice the game carries is ttrpg's (systems.go).
//
// Pure: the server (internal/app/orgs/ttrpgbrp.go) and the command line use it.
package brp

import (
	"embed"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/ihdavids/orgs/internal/common/ttrpg"
	"gopkg.in/yaml.v3"
)

//go:embed data/*.yaml
var dataFS embed.FS

func init() { ttrpg.SetReady(ttrpg.BRP) }

// Notice is the line a sheet carries.
var Notice = ttrpg.Of(ttrpg.BRP).Notice

// Chars are the seven characteristics, in sheet order.
var Chars = []string{"str", "con", "siz", "int", "pow", "dex", "cha"}

// CharNames are their full names.
var CharNames = map[string]string{"str": "Strength", "con": "Constitution", "siz": "Size", "int": "Intelligence",
	"pow": "Power", "dex": "Dexterity", "cha": "Charisma"}

// CharRolls are the characteristic rolls (the characteristic times five).
var CharRolls = map[string]string{"str": "Effort", "con": "Stamina", "siz": "", "int": "Idea", "pow": "Luck", "dex": "Agility", "cha": "Charm"}

// Skill is one skill and its base chance.
type Skill struct {
	Id        string `yaml:"id" json:"id"`
	Name      string `yaml:"name" json:"name"`
	Base      string `yaml:"base" json:"base"` // "25", "dex*2"
	Group     string `yaml:"group" json:"group"`
	Specialty bool   `yaml:"specialty" json:"specialty,omitempty"`
	Summary   string `yaml:"summary" json:"summary"`
}

// Profession is a calling and the skills its points go to.
type Profession struct {
	Id      string   `yaml:"id" json:"id"`
	Name    string   `yaml:"name" json:"name"`
	Summary string   `yaml:"summary" json:"summary"`
	Skills  []string `yaml:"skills" json:"skills"`
	Weapons []string `yaml:"weapons" json:"weapons"`
	Armor   string   `yaml:"armor" json:"armor,omitempty"`
	Gear    []string `yaml:"gear" json:"gear"`
	Wealth  string   `yaml:"wealth" json:"wealth"`
}

// Weapon is one weapon.
type Weapon struct {
	Id     string `yaml:"id" json:"id"`
	Name   string `yaml:"name" json:"name"`
	Skill  string `yaml:"skill" json:"skill"`
	Damage string `yaml:"damage" json:"damage"`
	DB     string `yaml:"db" json:"db"` // full, half, none
	Range  string `yaml:"range" json:"range"`
	Era    string `yaml:"era" json:"era"`
	Hands  int    `yaml:"hands" json:"hands,omitempty"`
	Notes  string `yaml:"notes" json:"notes,omitempty"`
}

// Armor is one armor and the points it takes off a blow.
type Armor struct {
	Id    string `yaml:"id" json:"id"`
	Name  string `yaml:"name" json:"name"`
	AP    int    `yaml:"ap" json:"ap"`
	Era   string `yaml:"era" json:"era"`
	Notes string `yaml:"notes" json:"notes,omitempty"`
}

// Attack is a creature's attack.
type Attack struct {
	Name   string `yaml:"name" json:"name"`
	Skill  int    `yaml:"skill" json:"skill"`
	Damage string `yaml:"damage" json:"damage"`
}

// Creature is a stat block.
type Creature struct {
	Id      string         `yaml:"id" json:"id"`
	Name    string         `yaml:"name" json:"name"`
	Kind    string         `yaml:"kind" json:"kind"`
	Tier    int            `yaml:"tier" json:"tier"`
	Chars   map[string]int `yaml:"chars" json:"chars"`
	HP      int            `yaml:"hp" json:"hp"`
	PP      int            `yaml:"pp" json:"pp"`
	Armor   int            `yaml:"armor" json:"armor"`
	Move    int            `yaml:"move" json:"move"`
	DB      string         `yaml:"db" json:"db"`
	Attacks []Attack       `yaml:"attacks" json:"attacks"`
	Skills  map[string]int `yaml:"skills" json:"skills,omitempty"`
	Dodge   int            `yaml:"dodge" json:"dodge"`
	Powers  string         `yaml:"powers" json:"powers,omitempty"`
	Notes   string         `yaml:"notes" json:"notes,omitempty"`
}

// Rules are the game's data.
type Rules struct {
	Skills      []*Skill      `json:"skills"`
	Professions []*Profession `json:"professions"`
	Weapons     []*Weapon     `json:"weapons"`
	Armor       []*Armor      `json:"armor"`
	Creatures   []*Creature   `json:"creatures"`
}

var (
	loadMu    sync.Mutex
	loaded    *Rules
	extraDirs []string
)

// SetPaths names folders of extra yaml read after ours (skills.yaml,
// professions.yaml, weapons.yaml, armor.yaml, creatures.yaml, or any file
// named for one of those with a suffix: creatures-mine.yaml). An id already
// known replaces ours.
func SetPaths(dirs []string) {
	loadMu.Lock()
	extraDirs = append([]string{}, dirs...)
	loaded = nil
	loadMu.Unlock()
}

// Load is the data, built in and from the configured folders.
func Load() *Rules {
	loadMu.Lock()
	defer loadMu.Unlock()
	if loaded != nil {
		return loaded
	}
	r := &Rules{}
	for _, name := range []string{"skills", "professions", "weapons", "armor", "creatures"} {
		b, err := dataFS.ReadFile("data/" + name + ".yaml")
		if err != nil {
			panic(err)
		}
		if err := r.add(name, b); err != nil {
			panic(fmt.Sprintf("brp: data/%s.yaml: %s", name, err))
		}
	}
	for _, dir := range extraDirs {
		files, _ := filepath.Glob(filepath.Join(dir, "*.yaml"))
		sort.Strings(files)
		for _, f := range files {
			b, err := os.ReadFile(f)
			if err != nil {
				continue
			}
			base := strings.TrimSuffix(filepath.Base(f), ".yaml")
			kind, _, _ := strings.Cut(base, "-")
			if err := r.add(kind, b); err != nil {
				fmt.Fprintf(os.Stderr, "brp: %s: %s\n", f, err)
			}
		}
	}
	for _, c := range r.Creatures {
		Finish(c)
	}
	loaded = r
	return r
}

func merge[T any](list []*T, add []*T, id func(*T) string) []*T {
	for _, x := range add {
		done := false
		for i, y := range list {
			if id(y) == id(x) {
				list[i], done = x, true
			}
		}
		if !done {
			list = append(list, x)
		}
	}
	return list
}

func (r *Rules) add(kind string, b []byte) error {
	switch kind {
	case "skills":
		var l []*Skill
		if err := yaml.Unmarshal(b, &l); err != nil {
			return err
		}
		r.Skills = merge(r.Skills, l, func(x *Skill) string { return x.Id })
	case "professions":
		var l []*Profession
		if err := yaml.Unmarshal(b, &l); err != nil {
			return err
		}
		r.Professions = merge(r.Professions, l, func(x *Profession) string { return x.Id })
	case "weapons":
		var l []*Weapon
		if err := yaml.Unmarshal(b, &l); err != nil {
			return err
		}
		r.Weapons = merge(r.Weapons, l, func(x *Weapon) string { return x.Id })
	case "armor":
		var l []*Armor
		if err := yaml.Unmarshal(b, &l); err != nil {
			return err
		}
		r.Armor = merge(r.Armor, l, func(x *Armor) string { return x.Id })
	case "creatures":
		var l []*Creature
		if err := yaml.Unmarshal(b, &l); err != nil {
			return err
		}
		r.Creatures = merge(r.Creatures, l, func(x *Creature) string { return x.Id })
	default:
		return fmt.Errorf("unknown kind of data %q", kind)
	}
	return nil
}

// Skill finds a skill by id or name; a specialty ("knowledge(history)",
// "Knowledge (History)") finds its root.
func (r *Rules) Skill(id string) *Skill {
	root, _ := SplitSkill(id)
	for _, s := range r.Skills {
		if s.Id == root || strings.EqualFold(s.Name, root) {
			return s
		}
	}
	return nil
}

// Profession finds one by id or name.
func (r *Rules) Profession(id string) *Profession {
	for _, p := range r.Professions {
		if p.Id == Slug(id) || strings.EqualFold(p.Name, id) {
			return p
		}
	}
	return nil
}

// Weapon finds one by id or name.
func (r *Rules) Weapon(id string) *Weapon {
	for _, w := range r.Weapons {
		if w.Id == Slug(id) || strings.EqualFold(w.Name, id) {
			return w
		}
	}
	return nil
}

// ArmorOf finds one by id or name.
func (r *Rules) ArmorOf(id string) *Armor {
	for _, a := range r.Armor {
		if a.Id == Slug(id) || strings.EqualFold(a.Name, id) {
			return a
		}
	}
	return nil
}

// Creature finds a ready stat block by id or name.
func (r *Rules) Creature(id string) *Creature {
	for _, c := range r.Creatures {
		if c.Id == Slug(id) || strings.EqualFold(c.Name, id) {
			return c
		}
	}
	return nil
}

var slugRe = regexp.MustCompile(`[^a-z0-9()]+`)

// Slug is an id from words: "Fast Talk" → fast_talk; a specialty keeps its
// brackets: "Knowledge (History)" → knowledge(history).
func Slug(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.ReplaceAll(s, " (", "(")
	s = slugRe.ReplaceAllString(s, "_")
	return strings.Trim(s, "_")
}

// SplitSkill parses "knowledge(history)" into the root and the specialty.
func SplitSkill(id string) (string, string) {
	id = Slug(id)
	if i := strings.Index(id, "("); i > 0 {
		return id[:i], strings.Trim(id[i+1:], ")_")
	}
	return id, ""
}

// SkillName is a skill id as words: knowledge(history) → Knowledge (History).
func (r *Rules) SkillName(id string) string {
	root, spec := SplitSkill(id)
	name := title(strings.ReplaceAll(root, "_", " "))
	if s := r.Skill(root); s != nil {
		name = s.Name
	}
	if spec != "" {
		name += " (" + title(strings.ReplaceAll(spec, "_", " ")) + ")"
	}
	return name
}

// Base is a skill's base chance for a character's characteristics.
func (s *Skill) BaseFor(ch map[string]int) int {
	b := strings.ReplaceAll(strings.ToLower(s.Base), " ", "")
	if c, n, ok := strings.Cut(b, "*"); ok {
		return ch[c] * atoi(n)
	}
	return atoi(b)
}

// ---- the dice and the numbers -----------------------------------------------

// HitPoints are CON + SIZ halved, rounded up.
func HitPoints(con, siz int) int { return (con + siz + 1) / 2 }

// MajorWound is the damage one blow must do to be a major wound: half the
// hit points, rounded up.
func MajorWound(hp int) int { return (hp + 1) / 2 }

// DamageModifier is the bonus a character's STR + SIZ adds to a hand-driven
// blow: −1d6 to 12, −1d4 to 16, none to 24, +1d4 to 32, +1d6 to 40, +2d6 to
// 56, and another d6 for each 16 past that.
func DamageModifier(str, siz int) string {
	t := str + siz
	switch {
	case t <= 12:
		return "-1d6"
	case t <= 16:
		return "-1d4"
	case t <= 24:
		return ""
	case t <= 32:
		return "+1d4"
	case t <= 40:
		return "+1d6"
	}
	n := 2 + (t-41)/16
	return fmt.Sprintf("+%dd6", n)
}

// HalfModifier is the damage modifier for thrown and drawn weapons: half,
// as a die half the size (a bonus only; a penalty is kept whole).
func HalfModifier(db string) string {
	switch db {
	case "", "-1d6", "-1d4":
		return db
	case "+1d4":
		return "+1d2"
	case "+1d6":
		return "+1d3"
	}
	var n int
	if _, err := fmt.Sscanf(db, "+%dd6", &n); err == nil && n > 0 {
		if n%2 == 0 {
			return fmt.Sprintf("+%dd6", n/2)
		}
		if n == 1 {
			return "+1d3"
		}
		return fmt.Sprintf("+%dd6+1d3", n/2)
	}
	return db
}

// Level is how well a d100 roll did against a chance.
type Level string

const (
	Critical Level = "critical"
	Special  Level = "special"
	Success  Level = "success"
	Failure  Level = "failure"
	Fumble   Level = "fumble"
)

// Thresholds are the highest rolls that are a critical, a special and a
// success, and the lowest that is a fumble. Our reading of the percentile
// rules: a critical is a twentieth of the chance (rounded up, at least 1), a
// special a fifth (rounded up), a fumble 00 and the top twentieth of the
// chance of failing (rounded up). 01 always succeeds; a chance over 100 still
// fumbles on 00.
func Thresholds(chance int) (crit, special, success, fumble int) {
	c := max(chance, 0)
	crit = max(1, ceilDiv(c, 20))
	special = max(1, ceilDiv(c, 5))
	success = max(1, min(c, 100))
	miss := max(0, 100-c)
	fumble = 100 - max(0, ceilDiv(miss, 20)-1)
	if fumble <= success {
		fumble = 100
	}
	return
}

// LevelOf reads a d100 roll (1-100, 100 being 00) against a chance.
func LevelOf(roll, chance int) Level {
	crit, special, success, fumble := Thresholds(chance)
	switch {
	case roll >= fumble:
		return Fumble
	case roll <= crit:
		return Critical
	case roll <= special:
		return Special
	case roll <= success:
		return Success
	}
	return Failure
}

// Resistance is the chance an active characteristic has against a passive
// one: 50% plus 5 for each point it is higher (less for each lower), so
// sure to win ten points ahead and sure to lose ten behind.
func Resistance(active, passive int) int {
	return min(100, max(0, 50+(active-passive)*5))
}

// Dice is a dice formula: "2d6+2", "1d4", "4", "+1d4". A missing count is 1.
type Dice struct {
	Terms []DiceTerm
}

// DiceTerm is one part of a formula: n dice of sides, or a number (Sides 0).
type DiceTerm struct {
	Sign, N, Sides int
}

var diceTermRe = regexp.MustCompile(`([+-]?)\s*(\d*)\s*(?:d(\d+))?`)

// ParseDice reads a formula; false for words ("special").
func ParseDice(s string) (Dice, bool) {
	s = strings.ReplaceAll(strings.ToLower(strings.TrimSpace(s)), " ", "")
	if s == "" {
		return Dice{}, false
	}
	var d Dice
	rest := s
	for rest != "" {
		m := diceTermRe.FindStringSubmatchIndex(rest)
		if m == nil || m[1] == 0 {
			return Dice{}, false
		}
		sign := 1
		if rest[m[2]:m[3]] == "-" {
			sign = -1
		}
		n := rest[m[4]:m[5]]
		t := DiceTerm{Sign: sign}
		if m[6] >= 0 {
			t.Sides = atoi(rest[m[6]:m[7]])
			t.N = 1
			if n != "" {
				t.N = atoi(n)
			}
		} else {
			if n == "" {
				return Dice{}, false
			}
			t.N = atoi(n)
		}
		d.Terms = append(d.Terms, t)
		rest = rest[m[1]:]
	}
	return d, len(d.Terms) > 0
}

// Average is the formula's mean.
func (d Dice) Average() float64 {
	a := 0.0
	for _, t := range d.Terms {
		if t.Sides == 0 {
			a += float64(t.Sign * t.N)
		} else {
			a += float64(t.Sign*t.N) * float64(t.Sides+1) / 2
		}
	}
	return a
}

// Roll throws it with die(sides).
func (d Dice) Roll(die func(int) int) int {
	total := 0
	for _, t := range d.Terms {
		if t.Sides == 0 {
			total += t.Sign * t.N
			continue
		}
		for i := 0; i < t.N; i++ {
			total += t.Sign * die(t.Sides)
		}
	}
	return total
}

// AverageDamage is a weapon's mean damage with a modifier added.
func AverageDamage(damage, db string) float64 {
	d, ok := ParseDice(damage + db)
	if !ok {
		if d, ok = ParseDice(damage); !ok {
			return 0
		}
	}
	return math.Max(0, d.Average())
}

// ---- small helpers -----------------------------------------------------------

func ceilDiv(a, b int) int { return (a + b - 1) / b }

func atoi(s string) int {
	n, _ := strconv.Atoi(strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(s), "%")))
	return n
}

func title(s string) string {
	words := strings.Fields(s)
	for i, w := range words {
		if w != "" {
			words[i] = strings.ToUpper(w[:1]) + w[1:]
		}
	}
	return strings.Join(words, " ")
}

func contains(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}
