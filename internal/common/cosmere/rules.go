package cosmere

import (
	"embed"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"

	"gopkg.in/yaml.v3"
)

//go:embed data/*.yaml
var dataFS embed.FS

// Rules is everything the game knows, both settings together; Setting-aware
// lookups filter by a character's setting.
type Rules struct {
	Skills      []*Skill      `json:"skills"`
	Paths       []*Path       `json:"paths"`
	Metals      []*Metal      `json:"metals"`
	Ancestries  []*Ancestry   `json:"ancestries"`
	Cultures    []*Expertise  `json:"cultures"`
	Expertises  []*Expertise  `json:"expertises"`
	Weapons     []*Weapon     `json:"weapons"`
	Armor       []*Armor      `json:"armor"`
	Gear        []*Gear       `json:"gear"`
	Traits      []*Trait      `json:"traits"`
	Currencies  []*Currency   `json:"currencies"`
	Conditions  []*Rule       `json:"conditions"`
	Actions     []*Rule       `json:"actions"`
	Advancement []*AdvanceRow `json:"advancement"`
	Adversaries []*Adversary  `json:"adversaries"`
	Pregens     []*Pregen     `json:"pregens"`
	// Injuries is the injury roll's table, Plot the plot die and what its
	// faces may be spent on, AllomancyRules Allomancy's rules: as read.
	Injuries       interface{} `json:"injuries,omitempty"`
	Plot           interface{} `json:"plot,omitempty"`
	AllomancyRules interface{} `json:"allomancyRules,omitempty"`

	talents map[string]*Talent
	// Problems are files or entries that did not read; shown by the server.
	Problems []string `json:"problems,omitempty"`
}

var (
	loadMu   sync.Mutex
	loaded   *Rules
	extraDir []string
)

// SetPaths names folders of extra yaml read after ours (a table's own
// handbook data, homebrew): files named like ours, kind last -
// handbook-talents.yaml, my-adversaries.yaml. An id already known replaces
// ours. Clears what was loaded so the next Load reads them.
func SetPaths(dirs []string) {
	loadMu.Lock()
	defer loadMu.Unlock()
	extraDir = append([]string(nil), dirs...)
	loaded = nil
}

// Load is the rules, read once.
func Load() *Rules {
	loadMu.Lock()
	defer loadMu.Unlock()
	if loaded != nil {
		return loaded
	}
	r := &Rules{}
	entries, _ := dataFS.ReadDir("data")
	names := []string{}
	for _, e := range entries {
		names = append(names, e.Name())
	}
	sort.Strings(names)
	for _, n := range names {
		if b, err := dataFS.ReadFile("data/" + n); err == nil {
			r.read(n, b)
		}
	}
	for _, dir := range extraDir {
		files, _ := filepath.Glob(filepath.Join(dir, "*.yaml"))
		more, _ := filepath.Glob(filepath.Join(dir, "*.yml"))
		files = append(files, more...)
		sort.Strings(files)
		for _, f := range files {
			if b, err := os.ReadFile(f); err == nil {
				r.read(filepath.Base(f), b)
			}
		}
	}
	r.index()
	loaded = r
	return r
}

// kindOf is the kind a data file holds: the last word of its name.
func kindOf(name string) string {
	base := strings.TrimSuffix(strings.TrimSuffix(name, ".yaml"), ".yml")
	if i := strings.LastIndexAny(base, "-_"); i >= 0 {
		base = base[i+1:]
	}
	return strings.ToLower(base)
}

func (r *Rules) read(name string, b []byte) {
	bad := func(err error) {
		r.Problems = append(r.Problems, fmt.Sprintf("%s: %s", name, err))
		fmt.Fprintf(os.Stderr, "cosmere: %s: %s\n", name, err)
	}
	var err error
	switch kindOf(name) {
	case "skills":
		var l []*Skill
		if err = yaml.Unmarshal(b, &l); err == nil {
			r.Skills = mergeById(r.Skills, l, func(x *Skill) string { return x.Id })
		}
	case "paths":
		var l []*Path
		if err = yaml.Unmarshal(b, &l); err == nil {
			r.Paths = mergePaths(r.Paths, l)
		}
	case "talents":
		var l []*Talent
		if err = yaml.Unmarshal(b, &l); err == nil {
			for _, t := range l {
				p := r.pathRaw(t.Path)
				if p == nil {
					bad(fmt.Errorf("talent %s names no path we know (%q)", t.Id, t.Path))
					continue
				}
				p.Talents = mergeById(p.Talents, []*Talent{t}, func(x *Talent) string { return x.Id })
			}
		}
	case "metals":
		var l []*Metal
		if err = yaml.Unmarshal(b, &l); err == nil {
			r.Metals = mergeById(r.Metals, l, func(x *Metal) string { return x.Id })
		}
	case "ancestries":
		var l []*Ancestry
		if err = yaml.Unmarshal(b, &l); err == nil {
			r.Ancestries = mergeById(r.Ancestries, l, func(x *Ancestry) string { return x.Setting + "/" + x.Id })
		}
	case "cultures":
		var l []*Expertise
		if err = yaml.Unmarshal(b, &l); err == nil {
			for _, x := range l {
				x.Kind = "cultural"
			}
			r.Cultures = mergeById(r.Cultures, l, func(x *Expertise) string { return x.Id })
		}
	case "expertises":
		var l []*Expertise
		if err = yaml.Unmarshal(b, &l); err == nil {
			r.Expertises = mergeById(r.Expertises, l, func(x *Expertise) string { return x.Id })
		}
	case "weapons":
		var l []*Weapon
		if err = yaml.Unmarshal(b, &l); err == nil {
			r.Weapons = mergeById(r.Weapons, l, func(x *Weapon) string { return x.Setting + "/" + x.Id })
		}
	case "armor":
		var l []*Armor
		if err = yaml.Unmarshal(b, &l); err == nil {
			r.Armor = mergeById(r.Armor, l, func(x *Armor) string { return x.Setting + "/" + x.Id })
		}
	case "equipment", "gear":
		var l []*Gear
		if err = yaml.Unmarshal(b, &l); err == nil {
			r.Gear = mergeById(r.Gear, l, func(x *Gear) string { return x.Setting + "/" + x.Id })
		}
	case "traits":
		var l []*Trait
		if err = yaml.Unmarshal(b, &l); err == nil {
			r.Traits = mergeById(r.Traits, l, func(x *Trait) string { return x.Id })
		}
	case "currency":
		var l []*Currency
		if err = yaml.Unmarshal(b, &l); err != nil {
			var one Currency
			if err = yaml.Unmarshal(b, &one); err == nil {
				l = []*Currency{&one}
			}
		}
		r.Currencies = mergeById(r.Currencies, l, func(x *Currency) string { return x.Setting })
	case "conditions":
		r.Conditions, err = readRules(b, r.Conditions)
	case "actions":
		r.Actions, err = readRules(b, r.Actions)
	case "opportunities":
		var v interface{}
		if err = yaml.Unmarshal(b, &v); err == nil {
			r.Plot = v
		}
	case "allomancy":
		var v interface{}
		if err = yaml.Unmarshal(b, &v); err == nil {
			r.AllomancyRules = v
		}
	case "advancement":
		var l []*AdvanceRow
		if err = yaml.Unmarshal(b, &l); err != nil {
			var wrapped struct {
				Levels []*AdvanceRow `yaml:"levels"`
			}
			if err = yaml.Unmarshal(b, &wrapped); err == nil {
				l = wrapped.Levels
			}
		}
		if len(l) > 0 {
			r.Advancement = l
		}
	case "adversaries":
		var l []*Adversary
		if err = yaml.Unmarshal(b, &l); err == nil {
			r.Adversaries = mergeById(r.Adversaries, l, func(x *Adversary) string { return x.Id })
		}
	case "pregens":
		var l []*Pregen
		if err = yaml.Unmarshal(b, &l); err == nil {
			r.Pregens = mergeById(r.Pregens, l, func(x *Pregen) string { return x.Id })
		}
	case "injuries":
		var v interface{}
		if err = yaml.Unmarshal(b, &v); err == nil {
			r.Injuries = v
		}
	}
	if err != nil {
		bad(err)
	}
}

// readRules reads a list of rules, or a map of name to summary.
func readRules(b []byte, into []*Rule) ([]*Rule, error) {
	var l []*Rule
	if err := yaml.Unmarshal(b, &l); err != nil {
		return into, err
	}
	return mergeById(into, l, func(x *Rule) string { return x.Setting + "/" + strings.ToLower(x.Name) }), nil
}

func mergeById[T any](into, more []*T, id func(*T) string) []*T {
	at := map[string]int{}
	for i, x := range into {
		at[id(x)] = i
	}
	for _, x := range more {
		if x == nil {
			continue
		}
		if i, ok := at[id(x)]; ok {
			into[i] = x
			continue
		}
		at[id(x)] = len(into)
		into = append(into, x)
	}
	return into
}

// mergePaths adds paths; one already known gains the new one's talents
// rather than losing its own, so a handbook file can fill a tree in.
func mergePaths(into, more []*Path) []*Path {
	for _, p := range more {
		if p == nil {
			continue
		}
		found := false
		for _, q := range into {
			if q.Id != p.Id {
				continue
			}
			found = true
			q.Talents = mergeById(q.Talents, p.Talents, func(x *Talent) string { return x.Id })
			if p.Summary != "" {
				q.Summary = p.Summary
			}
			if p.KeyTalent != "" {
				q.KeyTalent = p.KeyTalent
			}
			if len(p.Skills) > 0 {
				q.Skills = p.Skills
			}
			if len(p.Specialties) > 0 {
				q.Specialties = p.Specialties
			}
			if len(p.Surges) > 0 {
				q.Surges = p.Surges
			}
			if q.Setting == "" || p.Setting == All {
				q.Setting = p.Setting
			}
		}
		if !found {
			into = append(into, p)
		}
	}
	return into
}

func (r *Rules) pathRaw(id string) *Path {
	for _, p := range r.Paths {
		if p.Id == id {
			return p
		}
	}
	return nil
}

// index fills what the yaml leaves loose: talents' paths, key talents,
// prerequisites as lists, text forms of mixed values.
func (r *Rules) index() {
	r.talents = map[string]*Talent{}
	for _, p := range r.Paths {
		if p.Setting == "" {
			p.Setting = All
		}
		for _, t := range p.Talents {
			t.Path = p.Id
			t.Key = t.Id == p.KeyTalent
			t.Prereqs = words(t.Prereq)
			if _, seen := r.talents[t.Id]; !seen {
				r.talents[t.Id] = t
			}
		}
	}
	for _, a := range r.Ancestries {
		a.Bonus = strings.Join(words(a.BonusTalents), "; ")
	}
	for _, w := range r.Weapons {
		w.RangeText = text(w.Range)
		w.WeightText, w.PriceText = text(w.Weight), text(w.Price)
	}
	for _, a := range r.Armor {
		a.WeightText, a.PriceText = text(a.Weight), text(a.Price)
	}
	for _, g := range r.Gear {
		g.WeightText, g.PriceText = text(g.Weight), text(g.Price)
	}
	for _, p := range r.Pregens {
		p.MoneyText = text(p.Money)
	}
	for _, a := range r.Adversaries {
		for i := range a.Actions {
			a.Actions[i].CostText = text(a.Actions[i].Cost)
		}
	}
	if len(r.Advancement) == 0 {
		r.Advancement = defaultAdvancement()
	}
	sort.SliceStable(r.Advancement, func(i, j int) bool { return r.Advancement[i].Level < r.Advancement[j].Level })
}

// words reads a yaml value that may be a string, a list or a map as words.
func words(v interface{}) []string {
	switch x := v.(type) {
	case nil:
		return nil
	case string:
		if strings.TrimSpace(x) == "" {
			return nil
		}
		return []string{strings.TrimSpace(x)}
	case []interface{}:
		out := []string{}
		for _, e := range x {
			out = append(out, words(e)...)
		}
		return out
	case map[string]interface{}:
		keys := []string{}
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		out := []string{}
		for _, k := range keys {
			for _, w := range words(x[k]) {
				out = append(out, k+": "+w)
			}
		}
		return out
	default:
		return []string{fmt.Sprint(x)}
	}
}

func text(v interface{}) string { return strings.Join(words(v), ", ") }

// defaultAdvancement is the starter rules' advancement table, should the
// data not carry it.
func defaultAdvancement() []*AdvanceRow {
	out := []*AdvanceRow{}
	for lv := 1; lv <= 21; lv++ {
		row := &AdvanceRow{Level: lv, SkillRanks: 2, Talents: 1, MaxRank: min(5, 2+(lv-1)/5)}
		switch {
		case lv == 1:
			row.Attribute, row.Health, row.SkillRanks = 12, "10+str", 4
			row.Ancestry = true
		case lv <= 5:
			row.Health = "+5"
		case lv <= 10:
			row.Health = "+4"
		case lv <= 15:
			row.Health = "+3"
		case lv <= 20:
			row.Health = "+2"
		default:
			row.Health, row.SkillRanks = "+1", 1
		}
		if lv == 6 || lv == 11 || lv == 16 {
			row.Health += "+str"
			row.Ancestry = true
		}
		if lv == 21 {
			row.Ancestry = true
		}
		if lv%3 == 0 && lv <= 18 {
			row.Attribute = 1
		}
		out = append(out, row)
	}
	return out
}

// ---- lookups ------------------------------------------------------------------

// inSetting is whether something of setting s is played in setting want.
func inSetting(s, want string) bool {
	return s == "" || s == All || want == "" || s == want
}

// Skill is a skill by id or name.
func (r *Rules) Skill(id string) *Skill {
	id = Slug(id)
	for _, s := range r.Skills {
		if s.Id == id || Slug(s.Name) == id {
			return s
		}
	}
	return nil
}

// CoreSkills are the eighteen every character has, in sheet order (by
// attribute, then name).
func (r *Rules) CoreSkills() []*Skill {
	out := []*Skill{}
	for _, s := range r.Skills {
		if !s.Power {
			out = append(out, s)
		}
	}
	order := map[string]int{}
	for i, a := range Attrs {
		order[a] = i
	}
	sort.SliceStable(out, func(i, j int) bool {
		if order[out[i].Attr] != order[out[j].Attr] {
			return order[out[i].Attr] < order[out[j].Attr]
		}
		return out[i].Name < out[j].Name
	})
	return out
}

// Path is a path by id or name.
func (r *Rules) Path(id string) *Path {
	id = Slug(id)
	for _, p := range r.Paths {
		if p.Id == id || Slug(p.Name) == id {
			return p
		}
	}
	return nil
}

// PathsFor are the paths a setting's characters may walk, heroic first.
func (r *Rules) PathsFor(setting string) []*Path {
	out := []*Path{}
	for _, p := range r.Paths {
		if inSetting(p.Setting, setting) {
			out = append(out, p)
		}
	}
	kind := map[string]int{"heroic": 0, "radiant": 1, "metalborn": 1}
	sort.SliceStable(out, func(i, j int) bool { return kind[out[i].Kind] < kind[out[j].Kind] })
	return out
}

// Talent is a talent by id or name.
func (r *Rules) Talent(id string) *Talent {
	if t := r.talents[id]; t != nil {
		return t
	}
	s := Slug(id)
	if t := r.talents[s]; t != nil {
		return t
	}
	for _, t := range r.talents {
		if Slug(t.Name) == s {
			return t
		}
	}
	return nil
}

// Ancestry by id or name in a setting.
func (r *Rules) Ancestry(id, setting string) *Ancestry {
	id = Slug(id)
	var any *Ancestry
	for _, a := range r.Ancestries {
		if a.Id == id || Slug(a.Name) == id {
			if inSetting(a.Setting, setting) {
				return a
			}
			any = a
		}
	}
	return any
}

// AncestriesFor a setting.
func (r *Rules) AncestriesFor(setting string) []*Ancestry {
	out := []*Ancestry{}
	for _, a := range r.Ancestries {
		if inSetting(a.Setting, setting) {
			out = append(out, a)
		}
	}
	return out
}

// CulturesFor a setting.
func (r *Rules) CulturesFor(setting string) []*Expertise {
	out := []*Expertise{}
	for _, c := range r.Cultures {
		if inSetting(c.Setting, setting) {
			out = append(out, c)
		}
	}
	return out
}

// ExpertisesFor a setting: cultures first, then the rest.
func (r *Rules) ExpertisesFor(setting string) []*Expertise {
	out := r.CulturesFor(setting)
	for _, e := range r.Expertises {
		if inSetting(e.Setting, setting) && e.Kind != "cultural" {
			out = append(out, e)
		}
	}
	return out
}

// Expertise by id or name, cultures included.
func (r *Rules) Expertise(id string) *Expertise {
	s := Slug(id)
	for _, l := range [][]*Expertise{r.Cultures, r.Expertises} {
		for _, e := range l {
			if e.Id == s || Slug(e.Name) == s {
				return e
			}
		}
	}
	return nil
}

// Weapon by id or name, this setting's first.
func (r *Rules) Weapon(id, setting string) *Weapon {
	s := Slug(id)
	var any *Weapon
	for _, w := range r.Weapons {
		if w.Id == s || Slug(w.Name) == s {
			if inSetting(w.Setting, setting) {
				return w
			}
			any = w
		}
	}
	return any
}

// WeaponsFor a setting.
func (r *Rules) WeaponsFor(setting string) []*Weapon {
	out := []*Weapon{}
	for _, w := range r.Weapons {
		if inSetting(w.Setting, setting) {
			out = append(out, w)
		}
	}
	return out
}

// ArmorPiece by id or name.
func (r *Rules) ArmorPiece(id, setting string) *Armor {
	s := Slug(id)
	var any *Armor
	for _, a := range r.Armor {
		if a.Id == s || Slug(a.Name) == s {
			if inSetting(a.Setting, setting) {
				return a
			}
			any = a
		}
	}
	return any
}

// ArmorFor a setting.
func (r *Rules) ArmorFor(setting string) []*Armor {
	out := []*Armor{}
	for _, a := range r.Armor {
		if inSetting(a.Setting, setting) {
			out = append(out, a)
		}
	}
	return out
}

// GearFor a setting.
func (r *Rules) GearFor(setting string) []*Gear {
	out := []*Gear{}
	for _, g := range r.Gear {
		if inSetting(g.Setting, setting) {
			out = append(out, g)
		}
	}
	return out
}

// Trait by id or name.
func (r *Rules) Trait(id string) *Trait {
	s := Slug(id)
	for _, t := range r.Traits {
		if t.Id == s || Slug(t.Name) == s {
			return t
		}
	}
	return nil
}

// Adversary by id or name.
func (r *Rules) Adversary(id string) *Adversary {
	s := Slug(id)
	for _, a := range r.Adversaries {
		if a.Id == s || Slug(a.Name) == s {
			return a
		}
	}
	return nil
}

// Metal by id or name.
func (r *Rules) Metal(id string) *Metal {
	s := Slug(id)
	for _, m := range r.Metals {
		if m.Id == s || Slug(m.Name) == s || Slug(m.Misting) == s {
			return m
		}
	}
	return nil
}

// Row is the advancement table's row for a level (21 and past share one).
func (r *Rules) Row(level int) *AdvanceRow {
	var last *AdvanceRow
	for _, row := range r.Advancement {
		if row.Level <= level {
			last = row
		}
	}
	if last == nil {
		return &AdvanceRow{Level: level, MaxRank: 2}
	}
	return last
}

// Slug is an id from a name.
func Slug(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	dash := false
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z' || r >= '0' && r <= '9':
			b.WriteRune(r)
			dash = false
		case r == '\'' || r == '’':
		default:
			if !dash && b.Len() > 0 {
				b.WriteByte('_')
				dash = true
			}
		}
	}
	return strings.TrimRight(b.String(), "_")
}

func atoi(s string) int {
	n, _ := strconv.Atoi(strings.TrimSpace(s))
	return n
}

// AllTalents is every talent, by path then name.
func (r *Rules) AllTalents() []*Talent {
	out := []*Talent{}
	for _, t := range r.talents {
		out = append(out, t)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Path != out[j].Path {
			return out[i].Path < out[j].Path
		}
		return out[i].Name < out[j].Name
	})
	return out
}
