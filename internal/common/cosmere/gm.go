package cosmere

import (
	"fmt"
	"math"
	"math/rand"
	"sort"
	"strings"
)

// ---- adversaries ----------------------------------------------------------------

// AdversaryQuery narrows the adversary list.
type AdversaryQuery struct {
	Q       string `json:"q"`
	Setting string `json:"setting"`
	Tier    int    `json:"tier"`
	Role    string `json:"role"`
	Limit   int    `json:"limit"`
}

// FindAdversaries are the adversaries a query matches, by tier then name.
func (r *Rules) FindAdversaries(q AdversaryQuery) []*Adversary {
	words := strings.Fields(strings.ToLower(q.Q))
	out := []*Adversary{}
	for _, a := range r.Adversaries {
		if !inSetting(a.Setting, q.Setting) || q.Tier > 0 && a.Tier != q.Tier || q.Role != "" && !strings.EqualFold(a.Role, q.Role) {
			continue
		}
		hay := strings.ToLower(a.Name + " " + a.Type + " " + a.Role + " " + a.Source)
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
	if q.Limit > 0 && len(out) > q.Limit {
		out = out[:q.Limit]
	}
	return out
}

// ---- encounters ------------------------------------------------------------------

// The starter rules say only that each role is "a dramatically different
// level of threat". The rating here is ours, not the books': a rival is
// worth one hero of its tier, a minion half of one, a boss four; each tier
// above the party's doubles that, each below halves it. A fight against the
// party's own worth is a fair one. Twin: rate/threatOf in worg/src/cosmere.ts.

// RoleWorth is what one adversary of a role counts as, in heroes of its tier.
var RoleWorth = map[string]float64{"minion": 0.5, "rival": 1, "boss": 4}

// Threat is one adversary's worth against a party of a tier.
func Threat(role string, tier, partyTier int) float64 {
	w, ok := RoleWorth[strings.ToLower(role)]
	if !ok {
		w = 1
	}
	if tier <= 0 {
		tier = partyTier
	}
	return w * math.Pow(2, float64(tier-partyTier))
}

// EncounterFoe is one line of an encounter.
type EncounterFoe struct {
	Id    string `json:"id"`
	Name  string `json:"name"`
	Tier  int    `json:"tier"`
	Role  string `json:"role"`
	Count int    `json:"count"`
}

// Rating is how hard an encounter is.
type Rating struct {
	Threat     float64  `json:"threat"`
	Party      float64  `json:"party"` // the party's worth: one per hero
	Difficulty string   `json:"difficulty"`
	Lines      []string `json:"lines"`
	Warnings   []string `json:"warnings,omitempty"`
}

// Difficulties, from the ratio of threat to party.
var Difficulties = []struct {
	Name  string
	Below float64
}{{"easy", 0.6}, {"fair", 1.15}, {"hard", 1.6}, {"deadly", math.Inf(1)}}

// DifficultyOf names a threat/party ratio.
func DifficultyOf(ratio float64) string {
	for _, d := range Difficulties {
		if ratio < d.Below {
			return d.Name
		}
	}
	return "deadly"
}

// Rate rates foes against a party of size heroes at a tier.
func Rate(partyTier, size int, foes []EncounterFoe) Rating {
	if size <= 0 {
		size = 4
	}
	partyTier = max(1, partyTier)
	rt := Rating{Party: float64(size)}
	bosses := 0
	for _, f := range foes {
		n := max(f.Count, 1)
		t := Threat(f.Role, f.Tier, partyTier) * float64(n)
		rt.Threat += t
		rt.Lines = append(rt.Lines, fmt.Sprintf("%d × %s (tier %d %s): %s", n, f.Name, max(f.Tier, 1), strings.ToLower(f.Role), trimFloat(t)))
		if strings.EqualFold(f.Role, "boss") {
			bosses += n
		}
		if f.Tier > partyTier+1 {
			rt.Warnings = append(rt.Warnings, fmt.Sprintf("%s is %d tiers above the party", f.Name, f.Tier-partyTier))
		}
	}
	rt.Threat = math.Round(rt.Threat*100) / 100
	rt.Difficulty = DifficultyOf(rt.Threat / rt.Party)
	if len(foes) == 0 {
		rt.Difficulty = ""
	}
	if bosses > 1 {
		rt.Warnings = append(rt.Warnings, "more than one boss: each takes a fast and a slow turn every round")
	}
	return rt
}

// PartyTier is the tier most of a party's levels are in (the higher on a tie).
func PartyTier(levels []int) int {
	count := map[int]int{}
	best := 1
	for _, l := range levels {
		t := TierOf(l)
		count[t]++
		if count[t] > count[best] || count[t] == count[best] && t > best {
			best = t
		}
	}
	return best
}

func trimFloat(f float64) string {
	s := fmt.Sprintf("%.2f", f)
	s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	return s
}

// ---- dice the GM reads ------------------------------------------------------------

// PlotFace is what the plot die shows: 1 and 2 are a Complication with a
// bonus of 2 and 4, 3 and 4 are blank, 5 and 6 an Opportunity.
func PlotFace(d6 int) (face string, bonus int) {
	switch d6 {
	case 1:
		return "complication", 2
	case 2:
		return "complication", 4
	case 5, 6:
		return "opportunity", 0
	}
	return "blank", 0
}

// Injury is what an injury roll comes to.
type Injury struct {
	Roll     int    `json:"roll"`     // the d20
	Total    int    `json:"total"`    // with deflect, modifiers and -5 per injury
	Result   string `json:"result"`   // death, permanent, vicious, shallow, flesh wound
	Duration string `json:"duration"` // "6d6 days" ...
	Days     int    `json:"days,omitempty"`
	Effect   string `json:"effect,omitempty"` // the d8's: Exhausted -1, Slowed ...
	EffectD8 int    `json:"effectD8,omitempty"`
}

// InjuryResult reads an injury roll's total.
func InjuryResult(total int) (string, string) {
	switch {
	case total <= -6:
		return "death", ""
	case total <= 0:
		return "permanent injury", "permanent"
	case total <= 5:
		return "vicious injury", "6d6 days"
	case total <= 15:
		return "shallow injury", "1d6 days"
	}
	return "flesh wound", "until a long rest"
}

// InjuryEffects is the d8 table, by face.
var InjuryEffects = []string{"", "Exhausted -1", "Exhausted -1", "Exhausted -2", "Slowed", "Slowed", "Disoriented", "Surprised", "Can only use one hand"}

// RollInjury rolls an injury for a character with deflect and injuries
// already, plus any other modifier.
func RollInjury(rng *rand.Rand, deflect, injuries, mod int) Injury {
	d := rng.Intn(20) + 1
	in := Injury{Roll: d, Total: d + deflect + mod - 5*injuries}
	in.Result, in.Duration = InjuryResult(in.Total)
	if in.Result != "death" {
		in.EffectD8 = rng.Intn(8) + 1
		in.Effect = InjuryEffects[in.EffectD8]
		if strings.HasSuffix(in.Duration, "days") {
			in.Days, _ = RollDice(rng, strings.TrimSuffix(in.Duration, " days"))
		}
	}
	return in
}

// ---- making adversaries ---------------------------------------------------------

// Kinds of adversary the generator makes, with the attributes each leans on.
var AdversaryKinds = map[string]struct {
	Weights map[string]int
	Skills  []string
	Weapon  string
	Damage  string // impact, keen
	Deflect int
	Feature Feature
}{
	"soldier": {map[string]int{"str": 3, "spd": 2, "wil": 2, "awa": 2, "int": 1, "pre": 1},
		[]string{"athletics", "heavy_weaponry", "discipline", "perception"}, "Spear", "keen", 2,
		Feature{"Drilled", "Fights in formation: while an ally is within 5 ft., attacks against it gain a disadvantage until it moves."}},
	"brute": {map[string]int{"str": 4, "spd": 1, "wil": 2, "awa": 1, "int": 1, "pre": 2},
		[]string{"athletics", "heavy_weaponry", "intimidation"}, "Maul", "impact", 1,
		Feature{"Overwhelm", "On a hit it may spend 1 focus to knock a target its size or smaller Prone."}},
	"skirmisher": {map[string]int{"spd": 4, "awa": 3, "str": 1, "int": 1, "wil": 1, "pre": 1},
		[]string{"agility", "light_weaponry", "stealth", "perception"}, "Knives", "keen", 0,
		Feature{"Slippery", "Moving away from an enemy never provokes a Reactive Strike."}},
	"marksman": {map[string]int{"spd": 3, "awa": 4, "wil": 2, "str": 1, "int": 1, "pre": 1},
		[]string{"light_weaponry", "perception", "stealth"}, "Bow", "keen", 0,
		Feature{"Steady Aim", "If it hasn't moved this turn, its first ranged attack gains an advantage."}},
	"schemer": {map[string]int{"int": 3, "pre": 3, "wil": 2, "awa": 2, "spd": 1, "str": 1},
		[]string{"deception", "insight", "persuasion", "light_weaponry"}, "Hidden blade", "keen", 0,
		Feature{"Always a Way Out", "Once per scene, when reduced to half health, it may move its movement rate as a reaction."}},
	"invested": {map[string]int{"wil": 3, "awa": 3, "pre": 2, "spd": 2, "str": 1, "int": 1},
		[]string{"discipline", "perception", "light_weaponry"}, "Invested strike", "spirit", 1,
		Feature{"Invested", "It has Investiture and spends 1 of it to gain an advantage on any test once per round."}},
}

// AdversaryKindNames are the kinds, sorted.
func AdversaryKindNames() []string {
	out := []string{}
	for k := range AdversaryKinds {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

var tierDie = []string{"1d8", "1d12", "2d8", "2d10", "3d10"}
var rivalHealth = []int{22, 50, 85, 130, 180}

// MakeAdversary builds a stat block of our own design for a tier, a role
// and a kind, scaled to sit beside the starter rules' two printed blocks (a
// tier 1 minion soldier and a tier 2 rival brute).
func MakeAdversary(rng *rand.Rand, setting, name, kind, role string, tier int) *Adversary {
	tier = min(max(tier, 1), 5)
	role = strings.ToLower(role)
	if _, ok := RoleWorth[role]; !ok {
		role = "rival"
	}
	k, ok := AdversaryKinds[strings.ToLower(kind)]
	if !ok {
		kind = "soldier"
		k = AdversaryKinds[kind]
	}
	budget := 6 + 4*tier
	switch role {
	case "minion":
		budget -= 2
	case "boss":
		budget += 3
	}
	attrs := map[string]int{}
	cap := tier + 2
	if role == "boss" {
		cap++
	}
	// Share the points by weight, at least 1 each, then the rest by weight.
	weight := 0
	for _, a := range Attrs {
		attrs[a] = 1
		weight += k.Weights[a]
	}
	left := budget - len(Attrs)
	for left > 0 {
		x := rng.Intn(weight)
		for _, a := range Attrs {
			if x -= k.Weights[a]; x < 0 {
				if attrs[a] < cap {
					attrs[a]++
					left--
				}
				break
			}
		}
		if attrs["str"] >= cap && attrs["spd"] >= cap && attrs["int"] >= cap && attrs["wil"] >= cap && attrs["awa"] >= cap && attrs["pre"] >= cap {
			break
		}
	}
	a := &Adversary{Id: Slug(name), Name: name, Setting: setting, Tier: tier, Role: role, Size: "medium", Type: "humanoid",
		Attrs: attrs, Defenses: map[string]int{}, Skills: map[string]int{}, Custom: true, Source: "generated"}
	if a.Name == "" {
		a.Name = title(kind)
		a.Id = Slug(kind)
	}
	for _, d := range Defenses {
		a.Defenses[d.Id] = 10 + attrs[d.A] + attrs[d.B]
	}
	h := rivalHealth[tier-1] + attrs["str"]*2
	switch role {
	case "minion":
		h = h * 55 / 100
	case "boss":
		h *= 3
	}
	a.Health = h
	a.HealthRange = []int{h * 8 / 10, h * 12 / 10}
	a.Focus = 2 + attrs["wil"]
	if role == "boss" {
		a.Focus += 2
	}
	a.Deflect = k.Deflect + (tier-1)/2
	if a.Deflect > 0 {
		a.DeflectSource = "armor"
	}
	if kind == "invested" {
		a.Investiture = 2 + max(attrs["awa"], attrs["pre"])
	}
	a.Movement = fmt.Sprintf("%d ft.", Movement(attrs["spd"]))
	a.Senses = SensesRange(attrs["awa"]) + " (sight)"
	skillAttr := map[string]string{"athletics": "str", "heavy_weaponry": "str", "agility": "spd", "light_weaponry": "spd",
		"stealth": "spd", "discipline": "wil", "intimidation": "wil", "perception": "awa", "insight": "awa",
		"deception": "pre", "persuasion": "pre"}
	for _, s := range k.Skills {
		a.Skills[s] = attrs[skillAttr[s]] + tier
	}
	atk := 0
	for _, s := range k.Skills {
		if strings.HasSuffix(s, "weaponry") {
			atk = a.Skills[s]
		}
	}
	die := tierDie[tier-1]
	avg := diceAverage(die)
	strike := Action{Name: "Strike: " + k.Weapon, CostText: "1", Attack: &atk, Reach: "5 ft.", Targets: "one target",
		Graze: fmt.Sprintf("%d (%s) %s", avg, die, k.Damage), Hit: fmt.Sprintf("%d (%s + %d) %s", avg+atk, die, atk, k.Damage)}
	if kind == "marksman" {
		strike.Reach, strike.RangeText = "", "80/320 ft."
	}
	a.Actions = append(a.Actions, strike)
	a.Features = append(a.Features, k.Feature)
	switch role {
	case "minion":
		a.Features = append([]Feature{{"Minion", "Its attacks can't critically hit, and any injury defeats it."}}, a.Features...)
	case "boss":
		a.Features = append([]Feature{{"Boss", "Takes a fast and a slow turn each round. After an enemy's turn it may spend 1 focus for an extra action or reaction, and on its turn 1 focus to end a condition on itself."}}, a.Features...)
		big := atk
		a.Actions = append(a.Actions, Action{Name: "Sweeping Blow", CostText: "2", Attack: &big, Reach: "5 ft.", Targets: "each enemy in reach",
			Graze: fmt.Sprintf("%d (%s) %s", avg, die, k.Damage), Hit: fmt.Sprintf("%d (%s + %d) %s", avg+atk, die, atk, k.Damage),
			Text: "Roll once and compare with each target's Physical defense."})
	}
	return a
}

// diceAverage is a dice expression's average, rounded down ("2d8" is 9).
func diceAverage(d string) int {
	n, sides := 1, 0
	if a, b, ok := strings.Cut(strings.ToLower(d), "d"); ok {
		if a != "" {
			n = atoi(a)
		}
		sides = atoi(b)
	}
	return n * (sides + 1) / 2
}
