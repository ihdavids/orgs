package pf2e

import (
	"bytes"
	"compress/gzip"
	"embed"
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"
	"sync"
)

// Notice is the line shown with the content (ORC License, section on
// attribution).
const Notice = "Pathfinder Player Core, Player Core 2, GM Core and Monster Core © Paizo Inc., under the ORC License. Data from the Foundry VTT pf2e system. Not published, endorsed or approved by Paizo."

//go:embed data/*.json.gz
var dataFS embed.FS

// Rules is the core subset, indexed.
type Rules struct {
	Classes          []*Class      `json:"classes"`
	ClassFeatures    []*Feature    `json:"classFeatures"`
	Ancestries       []*Ancestry   `json:"ancestries"`
	AncestryFeatures []*Feature    `json:"ancestryFeatures"`
	Heritages        []*Heritage   `json:"heritages"`
	Backgrounds      []*Background `json:"backgrounds"`
	Deities          []*Deity      `json:"deities"`
	Conditions       []*Condition  `json:"conditions"`
	Feats            []*Feature    `json:"-"`
	Spells           []*Spell      `json:"-"`
	Equipment        Equipment     `json:"-"`
	Creatures        []*Creature   `json:"-"`

	classes   map[string]*Class
	features  map[string]*Feature // class features by id
	afeatures map[string]*Feature
	ancs      map[string]*Ancestry
	heris     map[string]*Heritage
	bgs       map[string]*Background
	deities   map[string]*Deity
	feats     map[string]*Feature
	spells    map[string]*Spell
	items     map[string]*Item
	creatures map[string]*Creature
	byTag     map[string][]*Feature
}

var (
	loadOnce sync.Once
	loaded   *Rules
)

// Load reads the embedded data once.
func Load() *Rules {
	loadOnce.Do(func() {
		r, err := load()
		if err != nil {
			panic(fmt.Sprintf("pf2e data: %v", err))
		}
		loaded = r
	})
	return loaded
}

func read(name string, into any) error {
	raw, err := dataFS.ReadFile("data/" + name + ".json.gz")
	if err != nil {
		return err
	}
	z, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		return err
	}
	defer z.Close()
	return json.NewDecoder(z).Decode(into)
}

func load() (*Rules, error) {
	r := &Rules{}
	if err := read("character", r); err != nil {
		return nil, err
	}
	if err := read("feats", &r.Feats); err != nil {
		return nil, err
	}
	if err := read("spells", &r.Spells); err != nil {
		return nil, err
	}
	if err := read("equipment", &r.Equipment); err != nil {
		return nil, err
	}
	if err := read("creatures", &r.Creatures); err != nil {
		return nil, err
	}
	r.classes = map[string]*Class{}
	for _, c := range r.Classes {
		r.classes[c.Id] = c
	}
	r.features = map[string]*Feature{}
	r.byTag = map[string][]*Feature{}
	for _, f := range r.ClassFeatures {
		r.features[f.Id] = f
		for _, t := range f.Tags {
			r.byTag[t] = append(r.byTag[t], f)
		}
	}
	r.afeatures = map[string]*Feature{}
	for _, f := range r.AncestryFeatures {
		r.afeatures[f.Id] = f
	}
	r.ancs = map[string]*Ancestry{}
	for _, a := range r.Ancestries {
		r.ancs[a.Id] = a
	}
	r.heris = map[string]*Heritage{}
	for _, h := range r.Heritages {
		r.heris[h.Id] = h
	}
	r.bgs = map[string]*Background{}
	for _, b := range r.Backgrounds {
		r.bgs[b.Id] = b
	}
	r.deities = map[string]*Deity{}
	for _, d := range r.Deities {
		r.deities[d.Id] = d
	}
	r.feats = map[string]*Feature{}
	for _, f := range r.Feats {
		r.feats[f.Id] = f
	}
	r.spells = map[string]*Spell{}
	for _, s := range r.Spells {
		r.spells[s.Id] = s
	}
	r.items = map[string]*Item{}
	for _, list := range [][]*Item{r.Equipment.Weapons, r.Equipment.Armor, r.Equipment.Shields, r.Equipment.Gear} {
		for _, it := range list {
			r.items[it.Id] = it
		}
	}
	r.creatures = map[string]*Creature{}
	for _, c := range r.Creatures {
		r.creatures[c.Id] = c
	}
	return r, nil
}

func (r *Rules) Class(id string) *Class           { return r.classes[id] }
func (r *Rules) ClassFeature(id string) *Feature  { return r.features[id] }
func (r *Rules) Ancestry(id string) *Ancestry     { return r.ancs[id] }
func (r *Rules) Heritage(id string) *Heritage     { return r.heris[id] }
func (r *Rules) Background(id string) *Background { return r.bgs[id] }
func (r *Rules) Deity(id string) *Deity           { return r.deities[id] }
func (r *Rules) Feat(id string) *Feature          { return r.feats[id] }
func (r *Rules) Spell(id string) *Spell           { return r.spells[id] }
func (r *Rules) Item(id string) *Item             { return r.items[id] }
func (r *Rules) Creature(id string) *Creature     { return r.creatures[id] }

// AncestryFeature is an ancestry's own feature (a clan dagger, claws).
func (r *Rules) AncestryFeature(id string) *Feature { return r.afeatures[id] }

// Tagged are the class features a choice offers (wizard-arcane-school...).
func (r *Rules) Tagged(tag string) []*Feature { return r.byTag[tag] }

// HeritagesOf are the heritages an ancestry may take: its own, then the
// versatile ones.
func (r *Rules) HeritagesOf(ancestry string) []*Heritage {
	own, versatile := []*Heritage{}, []*Heritage{}
	for _, h := range r.Heritages {
		switch h.Ancestry {
		case ancestry:
			own = append(own, h)
		case "":
			versatile = append(versatile, h)
		}
	}
	return append(own, versatile...)
}

// Find looks a record up by id or name, case ignored.
func Find[T any](list []*T, key string, id func(*T) (string, string)) *T {
	k := strings.ToLower(strings.TrimSpace(key))
	for _, x := range list {
		i, n := id(x)
		if i == k || strings.ToLower(n) == k {
			return x
		}
	}
	return nil
}

// SpellsFor are the spells of a tradition at a rank (0 for cantrips),
// common ones first, then by name.
func (r *Rules) SpellsFor(tradition string, rank int) []*Spell {
	out := []*Spell{}
	for _, s := range r.Spells {
		if s.Focus || !has(s.Traditions, tradition) {
			continue
		}
		if (rank == 0) != s.Cantrip || (rank > 0 && s.Rank != rank) {
			continue
		}
		out = append(out, s)
	}
	sort.SliceStable(out, func(a, b int) bool {
		ca, cb := out[a].Rarity == "common", out[b].Rarity == "common"
		if ca != cb {
			return ca
		}
		return out[a].Name < out[b].Name
	})
	return out
}

func has[T comparable](list []T, x T) bool { return slices.Contains(list, x) }
