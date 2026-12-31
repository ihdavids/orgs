package daggerheart

import (
	"fmt"
	"sort"
	"strings"
)

// The GM's side: what an encounter costs in Battle Points, and finding
// adversaries and environments for a party's tier.

// EncounterOptions are the SRD's adjustments to the Battle Point budget.
type EncounterOptions struct {
	PCs int `json:"pcs"`
	// Easier, Harder: a shorter/easier (-1) or longer/harder (+2) fight.
	Easier bool `json:"easier"`
	Harder bool `json:"harder"`
	// Damage: +1d4 (or a flat +2) to every adversary's damage rolls (-2).
	Damage bool `json:"damage"`
}

// Foe is one entry in an encounter: an adversary and how many. For minions
// the count is of groups the size of the party.
type Foe struct {
	Id    string `json:"id"`
	Count int    `json:"count"`
}

// Rating is what an encounter costs against what the party affords.
type Rating struct {
	Budget int      `json:"budget"`
	Spent  int      `json:"spent"`
	Left   int      `json:"left"`
	Word   string   `json:"word"` // "light", "even", "heavy", "overspent"
	Notes  []string `json:"notes"`
	Lines  []Spend  `json:"lines"`
}

// Spend is one foe's share of the budget.
type Spend struct {
	Id     string `json:"id"`
	Name   string `json:"name"`
	Type   string `json:"type"`
	Tier   int    `json:"tier"`
	Count  int    `json:"count"`
	Points int    `json:"points"`
	Why    string `json:"why"`
}

// Cost is what one adversary (or one group of minions) costs.
func Cost(typ string) int {
	switch strings.ToLower(typ) {
	case "minion", "social", "support":
		return 1
	case "horde", "ranged", "skulk", "standard":
		return 2
	case "leader":
		return 3
	case "bruiser":
		return 4
	case "solo":
		return 5
	}
	return 2
}

// Rate prices an encounter against a party of a tier: [(3 × PCs) + 2]
// Battle Points with the SRD's adjustments, which depend on the foes too
// (two or more Solos, a lower-tier adversary, no heavy hitters at all).
func Rate(r *Rules, tier int, o EncounterOptions, foes []Foe) Rating {
	if o.PCs < 1 {
		o.PCs = 4
	}
	rt := Rating{Budget: 3*o.PCs + 2}
	adj := func(n int, why string) {
		rt.Budget += n
		rt.Notes = append(rt.Notes, fmt.Sprintf("%+d %s", n, why))
	}
	if o.Easier {
		adj(-1, "for an easier or shorter fight")
	}
	if o.Harder {
		adj(2, "for a harder or longer fight")
	}
	if o.Damage {
		adj(-2, "for +1d4 to every adversary's damage")
	}
	solos, heavy, lower := 0, false, false
	for _, f := range foes {
		a := r.Adversary(f.Id)
		if a == nil || f.Count < 1 {
			continue
		}
		pts := Cost(a.Type) * f.Count
		why := fmt.Sprintf("%d × %s (%d)", f.Count, a.Type, Cost(a.Type))
		if strings.EqualFold(a.Type, "minion") {
			// Count is minions, as everywhere else; a group the size of the
			// party costs one point, and a part group a whole one.
			size := o.PCs
			if size < 1 {
				size = 1
			}
			groups := (f.Count + size - 1) / size
			pts = Cost(a.Type) * groups
			why = fmt.Sprintf("%d minions: %s of %d", f.Count, plural(groups, "group"), size)
		}
		rt.Lines = append(rt.Lines, Spend{Id: a.Id, Name: a.Name, Type: a.Type, Tier: a.Tier, Count: f.Count, Points: pts, Why: why})
		rt.Spent += pts
		switch strings.ToLower(a.Type) {
		case "solo":
			solos += f.Count
			heavy = true
		case "bruiser", "horde", "leader":
			heavy = true
		}
		if a.Tier < tier {
			lower = true
		}
	}
	if solos >= 2 {
		adj(-2, "for two or more Solos")
	}
	if lower {
		adj(1, "for an adversary from a lower tier")
	}
	if len(rt.Lines) > 0 && !heavy {
		adj(1, "for no Bruisers, Hordes, Leaders or Solos")
	}
	rt.Left = rt.Budget - rt.Spent
	switch {
	case rt.Spent == 0:
		rt.Word = "empty"
	case rt.Left < 0:
		rt.Word = "overspent"
	case rt.Left == 0:
		rt.Word = "even"
	case rt.Left <= 2:
		rt.Word = "close"
	default:
		rt.Word = "light"
	}
	return rt
}

// AdversaryFilter narrows the adversaries.
type AdversaryFilter struct {
	Tier  int    `json:"tier"`  // 0 any
	Type  string `json:"type"`  // "" any
	Query string `json:"query"` // words in the name, text or motives
}

// Adversaries lists matching adversaries, by tier then name.
func (r *Rules) FindAdversaries(f AdversaryFilter) []*Adversary {
	words := strings.Fields(strings.ToLower(f.Query))
	out := []*Adversary{}
	for _, a := range r.Adversaries {
		if f.Tier > 0 && a.Tier != f.Tier {
			continue
		}
		if f.Type != "" && !strings.EqualFold(a.Type, f.Type) {
			continue
		}
		hay := strings.ToLower(a.Name + " " + a.Text + " " + a.Motives + " " + a.Type)
		ok := true
		for _, w := range words {
			if !strings.Contains(hay, w) {
				ok = false
				break
			}
		}
		if ok {
			out = append(out, a)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Tier != out[j].Tier {
			return out[i].Tier < out[j].Tier
		}
		return out[i].Name < out[j].Name
	})
	return out
}

// PartyTier is the tier of a party: the tier of its most common level, the
// higher one on a tie.
func PartyTier(levels []int) int {
	if len(levels) == 0 {
		return 1
	}
	count := map[int]int{}
	best, n := 1, 0
	for _, l := range levels {
		t := TierOf(l)
		count[t]++
		if count[t] > n || (count[t] == n && t > best) {
			best, n = t, count[t]
		}
	}
	return best
}

// DamageSeverity is how many Hit Points a hit marks against thresholds:
// 1 below Major, 2 from Major, 3 from Severe, 4 from twice Severe (the
// optional massive damage rule), 0 for no damage. Minor-only thresholds
// (minions: major 0) always mark 1.
func DamageSeverity(dmg, major, severe int, massive bool) int {
	switch {
	case dmg <= 0:
		return 0
	case major <= 0:
		return 1
	case massive && severe > 0 && dmg >= 2*severe:
		return 4
	case severe > 0 && dmg >= severe:
		return 3
	case dmg >= major:
		return 2
	}
	return 1
}
