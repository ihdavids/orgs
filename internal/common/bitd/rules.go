package bitd

import (
	"embed"
	"fmt"
	"os"
	"sort"
	"strings"
	"sync"

	"github.com/ihdavids/orgs/internal/common/ttrpg"
	"gopkg.in/yaml.v3"
)

func init() { ttrpg.SetReady(ttrpg.Blades) }

//go:embed data/*.yaml
var dataFS embed.FS

// Rules is everything the game knows.
type Rules struct {
	Abilities     []*Ability   `json:"abilities"`
	CrewAbilities []*Ability   `json:"crewAbilities"`
	Archetypes    []*Archetype `json:"archetypes"`
	CrewKinds     []*CrewKind  `json:"crewKinds"`
	Upgrades      []*Upgrade   `json:"upgrades"`
	Claims        []*Entry     `json:"claims"`
	Lists         Lists        `json:"lists"`
	Entanglements Entanglements `json:"entanglements"`
	Problems      []string     `json:"problems,omitempty"`
}

var (
	loadMu sync.Mutex
	loaded *Rules
)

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
		b, err := dataFS.ReadFile("data/" + n)
		if err == nil {
			err = r.read(n, b)
		}
		if err != nil {
			r.Problems = append(r.Problems, fmt.Sprintf("%s: %s", n, err))
			fmt.Fprintf(os.Stderr, "bitd: %s: %s\n", n, err)
		}
	}
	loaded = r
	return r
}

func (r *Rules) read(name string, b []byte) error {
	kind := strings.TrimSuffix(name, ".yaml")
	if i := strings.LastIndexAny(kind, "-_"); i >= 0 {
		kind = kind[i+1:]
	}
	switch kind {
	case "abilities":
		return yaml.Unmarshal(b, &r.Abilities)
	case "crewabilities":
		return yaml.Unmarshal(b, &r.CrewAbilities)
	case "archetypes":
		return yaml.Unmarshal(b, &r.Archetypes)
	case "crewkinds":
		return yaml.Unmarshal(b, &r.CrewKinds)
	case "upgrades":
		return yaml.Unmarshal(b, &r.Upgrades)
	case "claims":
		return yaml.Unmarshal(b, &r.Claims)
	case "lists":
		return yaml.Unmarshal(b, &r.Lists)
	case "entanglements":
		return yaml.Unmarshal(b, &r.Entanglements)
	}
	return fmt.Errorf("unknown kind %q", kind)
}

func find[T any](list []*T, id string, idOf func(*T) string, nameOf func(*T) string) *T {
	for _, x := range list {
		if idOf(x) == id {
			return x
		}
	}
	for _, x := range list {
		if strings.EqualFold(nameOf(x), id) || Slug(nameOf(x)) == Slug(id) {
			return x
		}
	}
	return nil
}

// Ability is a character ability by id or name.
func (r *Rules) Ability(id string) *Ability {
	return find(r.Abilities, id, func(x *Ability) string { return x.Id }, func(x *Ability) string { return x.Name })
}

// CrewAbility is a crew ability by id or name.
func (r *Rules) CrewAbility(id string) *Ability {
	return find(r.CrewAbilities, id, func(x *Ability) string { return x.Id }, func(x *Ability) string { return x.Name })
}

// Archetype is a playbook by id or name.
func (r *Rules) Archetype(id string) *Archetype {
	return find(r.Archetypes, id, func(x *Archetype) string { return x.Id }, func(x *Archetype) string { return x.Name })
}

// CrewKind is a crew kind by id or name.
func (r *Rules) CrewKind(id string) *CrewKind {
	return find(r.CrewKinds, id, func(x *CrewKind) string { return x.Id }, func(x *CrewKind) string { return x.Name })
}

// Upgrade is a crew upgrade by id or name.
func (r *Rules) Upgrade(id string) *Upgrade {
	return find(r.Upgrades, id, func(x *Upgrade) string { return x.Id }, func(x *Upgrade) string { return x.Name })
}

// Claim is a claim by id or name.
func (r *Rules) Claim(id string) *Entry {
	return find(r.Claims, id, func(x *Entry) string { return x.Id }, func(x *Entry) string { return x.Name })
}

func entry(list []Entry, id string) *Entry {
	for i := range list {
		if list[i].Id == id || strings.EqualFold(list[i].Name, id) {
			return &list[i]
		}
	}
	return nil
}

// Entanglement is an entanglement's entry by name.
func (r *Rules) Entanglement(name string) *Entry {
	return entry(r.Entanglements.Entries, name)
}
