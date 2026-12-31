package daggerheart

import (
	"embed"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"gopkg.in/yaml.v3"
)

//go:embed data/*.yaml
var dataFS embed.FS

var (
	loadMu   sync.Mutex
	loaded   *Rules
	extraDir []string
)

// SetPaths names folders of extra yaml (homebrew classes, cards,
// adversaries...) read after the SRD: an id already known replaces the SRD's
// entry, a new one is added. Clears what was loaded so the next Load reads them.
func SetPaths(dirs []string) {
	loadMu.Lock()
	defer loadMu.Unlock()
	extraDir = append([]string(nil), dirs...)
	loaded = nil
}

// Load is the rules: the embedded SRD plus any extra folders, read once.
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
		b, err := dataFS.ReadFile("data/" + n)
		if err != nil {
			continue
		}
		var part Rules
		if err := yaml.Unmarshal(b, &part); err != nil {
			fmt.Fprintf(os.Stderr, "daggerheart: %s: %s\n", n, err)
			continue
		}
		r.merge(&part)
	}
	for _, dir := range extraDir {
		files, _ := filepath.Glob(filepath.Join(dir, "*.yaml"))
		sort.Strings(files)
		for _, f := range files {
			b, err := os.ReadFile(f)
			if err != nil {
				continue
			}
			var part Rules
			if err := yaml.Unmarshal(b, &part); err != nil {
				fmt.Fprintf(os.Stderr, "daggerheart: %s: %s\n", f, err)
				continue
			}
			r.merge(&part)
		}
	}
	if len(r.Tiers) == 0 {
		r.Tiers = defaultTiers()
	}
	for _, c := range r.Classes {
		if len(c.Suggest.Traits) == 0 {
			c.Suggest = suggestions[c.Id]
		}
	}
	loaded = r
	return r
}

// merge adds what part has, replacing entries with the same id.
func (r *Rules) merge(p *Rules) {
	r.Classes = mergeById(r.Classes, p.Classes, func(x *Class) string { return x.Id })
	r.Subclasses = mergeById(r.Subclasses, p.Subclasses, func(x *Subclass) string { return x.Id })
	r.Ancestries = mergeById(r.Ancestries, p.Ancestries, func(x *Ancestry) string { return x.Id })
	r.Communities = mergeById(r.Communities, p.Communities, func(x *Community) string { return x.Id })
	r.Domains = mergeById(r.Domains, p.Domains, func(x *Domain) string { return x.Id })
	r.Cards = mergeById(r.Cards, p.Cards, func(x *Card) string { return x.Id })
	r.Weapons = mergeById(r.Weapons, p.Weapons, func(x *Weapon) string { return x.Id })
	r.Armor = mergeById(r.Armor, p.Armor, func(x *Armor) string { return x.Id })
	r.Items = mergeById(r.Items, p.Items, func(x *Item) string { return x.Id })
	r.Adversaries = mergeById(r.Adversaries, p.Adversaries, func(x *Adversary) string { return x.Id })
	r.Environments = mergeById(r.Environments, p.Environments, func(x *Environment) string { return x.Id })
	r.Beastforms = mergeById(r.Beastforms, p.Beastforms, func(x *Beastform) string { return x.Id })
	r.Sidebars = mergeById(r.Sidebars, p.Sidebars, func(x *Sidebar) string { return x.Id })
	if len(p.Tiers) > 0 {
		r.Tiers = p.Tiers
	}
}

func mergeById[T any](have, add []*T, id func(*T) string) []*T {
	at := map[string]int{}
	for i, x := range have {
		at[id(x)] = i
	}
	for _, x := range add {
		if i, ok := at[id(x)]; ok {
			have[i] = x
			continue
		}
		at[id(x)] = len(have)
		have = append(have, x)
	}
	return have
}

// ---- finding things ------------------------------------------------------

func find[T any](list []*T, id string, key func(*T) string, name func(*T) string) *T {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil
	}
	for _, x := range list {
		if key(x) == id {
			return x
		}
	}
	low := strings.ToLower(id)
	for _, x := range list {
		if strings.ToLower(name(x)) == low || Slug(name(x)) == Slug(id) {
			return x
		}
	}
	return nil
}

func (r *Rules) Class(id string) *Class {
	return find(r.Classes, id, func(x *Class) string { return x.Id }, func(x *Class) string { return x.Name })
}
func (r *Rules) Subclass(id string) *Subclass {
	return find(r.Subclasses, id, func(x *Subclass) string { return x.Id }, func(x *Subclass) string { return x.Name })
}
func (r *Rules) Ancestry(id string) *Ancestry {
	return find(r.Ancestries, id, func(x *Ancestry) string { return x.Id }, func(x *Ancestry) string { return x.Name })
}
func (r *Rules) Community(id string) *Community {
	return find(r.Communities, id, func(x *Community) string { return x.Id }, func(x *Community) string { return x.Name })
}
func (r *Rules) Domain(id string) *Domain {
	return find(r.Domains, id, func(x *Domain) string { return x.Id }, func(x *Domain) string { return x.Name })
}
func (r *Rules) Card(id string) *Card {
	return find(r.Cards, id, func(x *Card) string { return x.Id }, func(x *Card) string { return x.Name })
}
func (r *Rules) Weapon(id string) *Weapon {
	return find(r.Weapons, id, func(x *Weapon) string { return x.Id }, func(x *Weapon) string { return x.Name })
}
func (r *Rules) ArmorById(id string) *Armor {
	return find(r.Armor, id, func(x *Armor) string { return x.Id }, func(x *Armor) string { return x.Name })
}
func (r *Rules) Item(id string) *Item {
	return find(r.Items, id, func(x *Item) string { return x.Id }, func(x *Item) string { return x.Name })
}
func (r *Rules) Adversary(id string) *Adversary {
	return find(r.Adversaries, id, func(x *Adversary) string { return x.Id }, func(x *Adversary) string { return x.Name })
}
func (r *Rules) Environment(id string) *Environment {
	return find(r.Environments, id, func(x *Environment) string { return x.Id }, func(x *Environment) string { return x.Name })
}

// SubclassesOf is a class's subclasses, in the order the class lists them.
func (r *Rules) SubclassesOf(class string) []*Subclass {
	out := []*Subclass{}
	if c := r.Class(class); c != nil {
		for _, id := range c.Subclasses {
			if s := r.Subclass(id); s != nil {
				out = append(out, s)
			}
		}
		if len(out) > 0 {
			return out
		}
	}
	for _, s := range r.Subclasses {
		if s.Class == class {
			out = append(out, s)
		}
	}
	return out
}

// CardsIn is a domain's cards at or below a level, lowest level first.
func (r *Rules) CardsIn(domains []string, maxLevel int) []*Card {
	in := map[string]bool{}
	for _, d := range domains {
		in[d] = true
	}
	out := []*Card{}
	for _, c := range r.Cards {
		if in[c.Domain] && c.Level <= maxLevel {
			out = append(out, c)
		}
	}
	sort.SliceStable(out, func(a, b int) bool {
		if out[a].Level != out[b].Level {
			return out[a].Level < out[b].Level
		}
		return out[a].Domain < out[b].Domain
	})
	return out
}

// ---- tiers -----------------------------------------------------------------

// TierOf is the tier a level is in: 1 at level 1, 2 at 2-4, 3 at 5-7, 4 at 8-10.
func TierOf(level int) int {
	switch {
	case level <= 1:
		return 1
	case level <= 4:
		return 2
	case level <= 7:
		return 3
	default:
		return 4
	}
}

// The advancement ids.
const (
	AdvTraits      = "traits"      // +1 to two unmarked traits, marked until the next tier
	AdvHP          = "hp"          // one more Hit Point slot
	AdvStress      = "stress"      // one more Stress slot
	AdvExperiences = "experiences" // +1 to two Experiences
	AdvCard        = "card"        // an extra domain card
	AdvEvasion     = "evasion"     // +1 Evasion
	AdvSubclass    = "subclass"    // the next subclass card
	AdvProficiency = "proficiency" // +1 Proficiency (costs both advancements)
	AdvMulticlass  = "multiclass"  // another class (costs both advancements)
)

// The level-up options each tier offers, as the character sheet prints them
// (the SRD's text describes them; their slots are on the sheet).
func defaultTiers() []Tier {
	base := func(cardTo int) []Advancement {
		return []Advancement{
			{Id: AdvTraits, Text: "Gain a +1 bonus to two unmarked character traits and mark them.", Slots: 3, Cost: 1},
			{Id: AdvHP, Text: "Permanently gain one Hit Point slot.", Slots: 2, Cost: 1},
			{Id: AdvStress, Text: "Permanently gain one Stress slot.", Slots: 2, Cost: 1},
			{Id: AdvExperiences, Text: "Permanently gain a +1 bonus to two Experiences.", Slots: 1, Cost: 1},
			{Id: AdvCard, Text: fmt.Sprintf("Choose an additional domain card of your level or lower from a domain you have access to (up to level %d).", cardTo), Slots: 1, Cost: 1},
			{Id: AdvEvasion, Text: "Permanently gain a +1 bonus to your Evasion.", Slots: 1, Cost: 1},
		}
	}
	upper := func(cardTo int) []Advancement {
		return append(base(cardTo),
			Advancement{Id: AdvSubclass, Text: "Take an upgraded subclass card. Then cross out the multiclass option for this tier.", Slots: 1, Cost: 1},
			Advancement{Id: AdvProficiency, Text: "Increase your Proficiency by +1.", Slots: 1, Cost: 2},
			Advancement{Id: AdvMulticlass, Text: "Multiclass: Choose an additional class for your character, then cross out an unused \"Take an upgraded subclass card\" and the other multiclass option on this sheet.", Slots: 1, Cost: 2},
		)
	}
	return []Tier{
		{Tier: 2, From: 2, To: 4, Advancements: base(4)},
		{Tier: 3, From: 5, To: 7, Advancements: upper(7)},
		{Tier: 4, From: 8, To: 10, Advancements: upper(10)},
	}
}

// TierRules is a tier's advancements.
func (r *Rules) TierRules(tier int) *Tier {
	for i := range r.Tiers {
		if r.Tiers[i].Tier == tier {
			return &r.Tiers[i]
		}
	}
	return nil
}

// ---- quick starts ----------------------------------------------------------

// What each class's character guide would suggest, in our words: traits that
// suit it, a first weapon or two and armour from the tier 1 tables. Used by a
// random build and offered as the recommended choice in the builder. Ids are
// the generated ones (slugs of the SRD names); one the data lacks is skipped.
var suggestions = map[string]Suggestion{
	"assassin": {Traits: map[string]int{Agility: 2, Finesse: 1, Instinct: 1, Strength: 0, Knowledge: 0, Presence: -1}, Primary: "broadsword", Secondary: "small-dagger", Armor: "leather-armor"},
	"bard":     {Traits: map[string]int{Presence: 2, Finesse: 1, Knowledge: 1, Agility: 0, Instinct: 0, Strength: -1}, Primary: "rapier", Secondary: "small-dagger", Armor: "gambeson-armor"},
	"brawler":  {Traits: map[string]int{Strength: 2, Agility: 1, Instinct: 1, Finesse: 0, Presence: 0, Knowledge: -1}, Primary: "brass-knuckles", Armor: "leather-armor"},
	"druid":    {Traits: map[string]int{Instinct: 2, Agility: 1, Knowledge: 1, Strength: 0, Presence: 0, Finesse: -1}, Primary: "shortstaff", Secondary: "round-shield", Armor: "leather-armor"},
	"guardian": {Traits: map[string]int{Strength: 2, Agility: 1, Presence: 1, Instinct: 0, Knowledge: 0, Finesse: -1}, Primary: "battleaxe", Armor: "chainmail-armor"},
	"ranger":   {Traits: map[string]int{Agility: 2, Instinct: 1, Finesse: 1, Strength: 0, Knowledge: 0, Presence: -1}, Primary: "shortbow", Armor: "leather-armor"},
	"rogue":    {Traits: map[string]int{Finesse: 2, Agility: 1, Presence: 1, Instinct: 0, Knowledge: 0, Strength: -1}, Primary: "dagger", Secondary: "small-dagger", Armor: "gambeson-armor"},
	"seraph":   {Traits: map[string]int{Strength: 2, Presence: 1, Instinct: 1, Agility: 0, Knowledge: 0, Finesse: -1}, Primary: "hallowed-axe", Secondary: "round-shield", Armor: "chainmail-armor"},
	"sorcerer": {Traits: map[string]int{Instinct: 2, Presence: 1, Knowledge: 1, Agility: 0, Finesse: 0, Strength: -1}, Primary: "dualstaff", Armor: "gambeson-armor"},
	"warlock":  {Traits: map[string]int{Presence: 2, Instinct: 1, Knowledge: 1, Agility: 0, Finesse: 0, Strength: -1}, Primary: "shadowblade", Secondary: "small-dagger", Armor: "leather-armor"},
	"warrior":  {Traits: map[string]int{Agility: 2, Strength: 1, Finesse: 1, Instinct: 0, Presence: 0, Knowledge: -1}, Primary: "longsword", Armor: "chainmail-armor"},
	"witch":    {Traits: map[string]int{Instinct: 2, Knowledge: 1, Presence: 1, Agility: 0, Finesse: 0, Strength: -1}, Primary: "hand-runes", Armor: "gambeson-armor"},
	"wizard":   {Traits: map[string]int{Knowledge: 2, Instinct: 1, Presence: 1, Agility: 0, Finesse: 0, Strength: -1}, Primary: "greatstaff", Armor: "leather-armor"},
}

// Slug is how a name becomes an id: lower case, words joined by "-".
func Slug(s string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(strings.TrimSpace(s)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			dash = false
		} else if r == '\'' || r == '\u2019' {
			continue
		} else if !dash && b.Len() > 0 {
			b.WriteByte('-')
			dash = true
		}
	}
	return strings.TrimSuffix(b.String(), "-")
}
