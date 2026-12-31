package brp

import (
	"fmt"
	"math"
	"math/rand"
	"sort"
	"strings"
)

// ---- making creatures -----------------------------------------------------------

// A kind of creature the generator makes: characteristics around a middle,
// attacks to choose from, skills it is good at. Our own.
type creatureKind struct {
	Id, Name string
	Chars    map[string]int // middles at tier 1
	Armor    int
	Move     int
	Attacks  []Attack // skill at tier 1
	Skills   []string
	Notes    []string
	Powers   string
}

var creatureKinds = []creatureKind{
	{Id: "beast", Name: "Beast", Chars: map[string]int{"str": 12, "con": 12, "siz": 10, "int": 4, "pow": 9, "dex": 13, "cha": 4}, Armor: 1, Move: 12,
		Attacks: []Attack{{"Bite", 40, "1d8"}, {"Claw", 40, "1d6"}, {"Gore", 35, "1d8"}, {"Kick", 35, "1d6"}},
		Skills: []string{"listen", "sense", "track", "stealth", "dodge"},
		Notes: []string{"Flees when badly hurt.", "Guards its den to the death.", "Hunts in a pack of three to six.", "Circles and waits for a slip."}},
	{Id: "bandit", Name: "Bandit", Chars: map[string]int{"str": 12, "con": 12, "siz": 13, "int": 11, "pow": 10, "dex": 12, "cha": 9}, Armor: 2, Move: 10,
		Attacks: []Attack{{"Short sword", 40, "1d6+1"}, {"Club", 40, "1d6"}, {"Short bow", 35, "1d6+1"}, {"Pistol", 35, "1d8"}, {"Knife", 40, "1d4"}},
		Skills: []string{"dodge", "hide", "stealth", "spot", "fast_talk"},
		Notes: []string{"Runs when half the band is down.", "Wants loot, not a fight.", "Knows the roads better than the law does."}},
	{Id: "soldier", Name: "Soldier", Chars: map[string]int{"str": 13, "con": 13, "siz": 13, "int": 10, "pow": 10, "dex": 12, "cha": 10}, Armor: 5, Move: 10,
		Attacks: []Attack{{"Spear", 45, "1d8+1"}, {"Broadsword", 45, "1d8+1"}, {"Rifle", 45, "2d6+2"}, {"Crossbow", 40, "2d4+2"}},
		Skills: []string{"dodge", "spot", "listen", "first_aid", "shield"},
		Notes: []string{"Holds the line while an officer stands.", "Calls for help first.", "Fights from cover."}},
	{Id: "brute", Name: "Brute", Chars: map[string]int{"str": 17, "con": 15, "siz": 17, "int": 8, "pow": 9, "dex": 9, "cha": 7}, Armor: 2, Move: 9,
		Attacks: []Attack{{"Great club", 45, "1d10"}, {"Fist", 55, "1d3"}, {"Great axe", 40, "2d6+2"}},
		Skills: []string{"grapple", "brawl", "climb"},
		Notes: []string{"Shrugs off the first wound.", "Grabs the nearest and throws them."}},
	{Id: "cultist", Name: "Cultist", Chars: map[string]int{"str": 11, "con": 11, "siz": 12, "int": 12, "pow": 13, "dex": 11, "cha": 11}, Armor: 0, Move: 10,
		Attacks: []Attack{{"Dagger", 40, "1d4+2"}, {"Staff", 35, "1d8"}, {"Revolver", 35, "1d10"}},
		Skills: []string{"knowledge", "persuade", "stealth", "insight"}, Powers: "a minor spell or two (power points)",
		Notes: []string{"A fanatic: does not flee.", "Tries to finish the rite first.", "Lies about everything."}},
	{Id: "monster", Name: "Monster", Chars: map[string]int{"str": 18, "con": 16, "siz": 18, "int": 6, "pow": 12, "dex": 12, "cha": 3}, Armor: 4, Move: 10,
		Attacks: []Attack{{"Jaws", 50, "1d10"}, {"Talons", 50, "1d8"}, {"Tail lash", 40, "1d6"}, {"Venom sting", 45, "1d4"}},
		Skills: []string{"sense", "stealth", "hide", "climb", "listen"},
		Notes: []string{"Strikes twice a round when it has two attacks.", "Hates light.", "Drags prey back to its lair.", "Something about it is wrong to look at: an Idea roll to stay calm."}},
}

// CreatureKindNames are the kinds the generator makes.
func CreatureKindNames() []map[string]string {
	out := []map[string]string{}
	for _, k := range creatureKinds {
		out = append(out, map[string]string{"id": k.Id, "name": k.Name})
	}
	return out
}

func kindOf(id string) creatureKind {
	for _, k := range creatureKinds {
		if k.Id == strings.ToLower(id) {
			return k
		}
	}
	return creatureKinds[1]
}

// MakeCreature builds a stat block of a kind at a tier (1 ordinary, 2
// tough, 3 deadly, 4 legendary): characteristics a few points either side of
// the kind's middle, and more for each tier past 1; attack chances 15 more a
// tier.
func MakeCreature(rng *rand.Rand, name, kind string, tier int) *Creature {
	k := kindOf(kind)
	tier = min(max(tier, 1), 4)
	c := &Creature{Id: Slug(name), Name: name, Kind: k.Id, Tier: tier, Chars: map[string]int{}, Skills: map[string]int{}, Move: k.Move, Powers: k.Powers}
	for _, ch := range Chars {
		mid := k.Chars[ch]
		v := mid + rng.Intn(5) - 2
		if ch == "str" || ch == "con" || ch == "siz" {
			v += (tier - 1) * 3
		}
		if ch == "dex" || ch == "pow" {
			v += (tier - 1)
		}
		c.Chars[ch] = max(v, 1)
	}
	c.Armor = k.Armor + (tier-1)*max(1, k.Armor/2)
	n := 1
	if len(k.Attacks) > 1 && (tier >= 2 || rng.Intn(3) == 0) {
		n = 2
	}
	order := rng.Perm(len(k.Attacks))
	for _, i := range order[:n] {
		a := k.Attacks[i]
		a.Skill = min(95, a.Skill+(tier-1)*15+rng.Intn(11)-5)
		c.Attacks = append(c.Attacks, a)
	}
	for _, i := range rng.Perm(len(k.Skills))[:min(3, len(k.Skills))] {
		c.Skills[k.Skills[i]] = min(95, 35+(tier-1)*15+rng.Intn(21))
	}
	c.Notes = k.Notes[rng.Intn(len(k.Notes))]
	Finish(c)
	return c
}

// Names are invented: no character from any published game.
var nameFirst = []string{"Ada", "Bram", "Corin", "Dessa", "Edrik", "Fen", "Galla", "Hollis", "Ivo", "Jessa", "Kel", "Lorne",
	"Mara", "Nils", "Orla", "Piet", "Quill", "Rhea", "Sten", "Tamsin", "Ulla", "Vance", "Wren", "Yara"}
var nameLast = []string{"Ashby", "Bracken", "Calder", "Dunmore", "Ellery", "Fairweather", "Grell", "Hask", "Ingram", "Joss",
	"Kettering", "Lark", "Morrow", "Nettle", "Orrin", "Pike", "Quarry", "Rook", "Sallow", "Thorne", "Vesk", "Weller"}

// RandomName is a person's name.
func RandomName(rng *rand.Rand) string {
	return nameFirst[rng.Intn(len(nameFirst))] + " " + nameLast[rng.Intn(len(nameLast))]
}

var beastWords = []string{"grey", "scarred", "old", "hungry", "pale", "black", "one-eyed", "lean"}
var monsterNames = []string{"Ashmaw", "Gloomstalker", "Mirecrawler", "Thornback", "Hollow hound", "Bleakwing", "Cinder toad", "Murk eel"}

// CreatureName is a name fitting a kind.
func CreatureName(rng *rand.Rand, kind string) string {
	switch kindOf(kind).Id {
	case "beast":
		return title(beastWords[rng.Intn(len(beastWords))]) + " " + []string{"wolf", "bear", "boar", "great cat", "hound"}[rng.Intn(5)]
	case "monster":
		return monsterNames[rng.Intn(len(monsterNames))]
	}
	return RandomName(rng) + ", " + strings.ToLower(kindOf(kind).Name)
}

// ---- weighing a fight -----------------------------------------------------------
// Basic Roleplaying gives no encounter budget, so this weighing is ours: a
// fighter's worth is how long it lasts times how fast it hurts, against a
// fresh hero's (13 hit points, 50% with a weapon doing 1d8+1):
//
//	worth = (hp + 2 × armor) / 13 × (chance / 50) × (average damage / 5.5)
//
// The party's worth is the sum of its heroes'; the foes' over the party's
// reads easy under 0.5, fair to 1, hard to 1.6, then deadly.

// Fighter is one side's member, as the weighing sees it.
type Fighter struct {
	Name   string  `json:"name"`
	HP     int     `json:"hp"`
	Armor  int     `json:"armor"`
	Chance int     `json:"chance"`
	Damage float64 `json:"damage"` // average
	Count  int     `json:"count,omitempty"`
}

// Worth is a fighter's worth in fresh heroes.
func Worth(f Fighter) float64 {
	return float64(f.HP+2*f.Armor) / 13 * float64(f.Chance) / 50 * f.Damage / 5.5
}

// Rating is a fight weighed.
type Rating struct {
	Threat     float64  `json:"threat"`
	Party      float64  `json:"party"`
	Ratio      float64  `json:"ratio"`
	Difficulty string   `json:"difficulty"`
	Lines      []string `json:"lines"`
	Warnings   []string `json:"warnings,omitempty"`
}

// DifficultyOf names a foes-to-party ratio.
func DifficultyOf(ratio float64) string {
	switch {
	case ratio < 0.5:
		return "easy"
	case ratio <= 1:
		return "fair"
	case ratio <= 1.6:
		return "hard"
	}
	return "deadly"
}

func round2(x float64) float64 { return math.Round(x*100) / 100 }

// Rate weighs foes against a party.
func Rate(party, foes []Fighter) Rating {
	rt := Rating{}
	for _, p := range party {
		rt.Party += Worth(p)
	}
	for _, f := range foes {
		n := max(f.Count, 1)
		w := Worth(f) * float64(n)
		rt.Threat += w
		rt.Lines = append(rt.Lines, fmt.Sprintf("%d × %s: %.2f", n, f.Name, w))
		if f.Damage >= 13 {
			rt.Warnings = append(rt.Warnings, f.Name+" can drop a fresh hero in one blow.")
		}
	}
	if len(party) == 0 {
		rt.Warnings = append(rt.Warnings, "No party: weighed against four fresh heroes.")
		rt.Party = 4
	}
	if rt.Party > 0 {
		rt.Ratio = rt.Threat / rt.Party
	}
	rt.Threat, rt.Party, rt.Ratio = round2(rt.Threat), round2(rt.Party), round2(rt.Ratio)
	rt.Difficulty = DifficultyOf(rt.Ratio)
	return rt
}

// FighterOf is a creature as the weighing sees it.
func FighterOf(c *Creature, count int) Fighter {
	a, avg := c.Best()
	if avg == 0 {
		avg = 3
	}
	return Fighter{Name: c.Name, HP: c.HP, Armor: c.Armor, Chance: a.Skill, Damage: avg, Count: count}
}

// HeroOf is a character as the weighing sees it: its best weapon.
func HeroOf(s *Sheet) Fighter {
	f := Fighter{Name: s.Name, HP: max(s.HP.Current, 0), Armor: s.ArmorPoints, Chance: 25, Damage: 2}
	best := -1.0
	for _, w := range s.Weapons {
		if v := float64(w.Chance) * w.Average; v > best {
			best, f.Chance, f.Damage = v, w.Chance, w.Average
		}
	}
	if best < 0 {
		// Fists.
		for _, sk := range s.Skills {
			if sk.Id == "brawl" {
				f.Chance = sk.Value
			}
		}
		f.Damage = AverageDamage("1d3", s.DamageMod)
	}
	return f
}

// FindCreatures filters the ready stat blocks.
func (r *Rules) FindCreatures(q, kind string, tier, limit int) []*Creature {
	words := strings.Fields(strings.ToLower(q))
	out := []*Creature{}
	for _, c := range r.Creatures {
		if kind != "" && c.Kind != kind {
			continue
		}
		if tier > 0 && c.Tier != tier {
			continue
		}
		text := strings.ToLower(c.Name + " " + c.Kind + " " + c.Notes)
		ok := true
		for _, w := range words {
			if !strings.Contains(text, w) {
				ok = false
			}
		}
		if ok {
			out = append(out, c)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Tier < out[j].Tier })
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}
