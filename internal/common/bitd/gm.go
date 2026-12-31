package bitd

import (
	"fmt"
	"math/rand"
	"strings"
)

// The GM's side: the engagement, fortune and entanglement rolls, clocks,
// and generators of our own for people, threats and scores in our city.

// Clock is a progress clock: 4 segments for something complex, 6 for more
// complicated, 8 for daunting.
type Clock struct {
	Name   string `json:"name"`
	Size   int    `json:"size"`
	Filled int    `json:"filled"`
	// Kind is what it counts: danger, progress, a race against another
	// clock (Against names it), a long-term project, a faction's plans.
	Kind    string `json:"kind,omitempty"`
	Against string `json:"against,omitempty"`
}

// ClockSizes are the sizes clocks come in.
var ClockSizes = []int{4, 6, 8}

// Tick fills (or with a negative n, clears) segments; true when full.
func (c *Clock) Tick(n int) bool {
	c.Filled = max(0, min(c.Filled+n, c.Size))
	return c.Filled >= c.Size
}

// EngagementDice is the engagement roll's pool: 1d for luck, +/- 1d for
// each major advantage or disadvantage (the plan's detail, a friendly
// faction, a weak spot; a hard target, a tipped-off enemy).
func EngagementDice(advantages, disadvantages int) int {
	return 1 + advantages - disadvantages
}

// Roll is a GM roll and what it says.
type GMRoll struct {
	Kind    string  `json:"kind"`
	Roll    Outcome `json:"roll"`
	Says    string  `json:"says"`
	Band    string  `json:"band,omitempty"`
	Options []Entry `json:"options,omitempty"`
}

// Engagement rolls how a score begins.
func Engagement(rng *rand.Rand, dice int) GMRoll {
	o := Roll(rng, dice)
	return GMRoll{Kind: "engagement", Roll: o, Says: "The score starts " + EngagementPosition(o.Result) + "."}
}

// Fortune rolls the unknown: a faction's progress, an NPC's quality.
func Fortune(rng *rand.Rand, dice int) GMRoll {
	o := Roll(rng, dice)
	says := map[string]string{Crit: "Exceptional result, great effect.", Success: "Good result, standard effect.",
		Partial: "Mixed result, limited effect.", Bad: "Bad result, no effect."}[o.Result]
	return GMRoll{Kind: "fortune", Roll: o, Says: says}
}

// RollEntanglement rolls dice equal to the wanted level (two, keeping the
// lowest, at zero) and reads the heat band's column.
func RollEntanglement(rng *rand.Rand, r *Rules, heat, wanted int) GMRoll {
	o := Roll(rng, wanted)
	g := GMRoll{Kind: "entanglement", Roll: o}
	row := r.Entanglements.Table
	if len(row) == 0 {
		return g
	}
	band := row[0]
	if heat >= 6 && len(row) > 2 {
		band = row[2]
	} else if heat >= 4 && len(row) > 1 {
		band = row[1]
	}
	names := band.Low
	g.Band = "heat " + band.Heat + ", 1-3"
	switch {
	case o.Highest == 6:
		names, g.Band = band.Six, "heat "+band.Heat+", 6"
	case o.Highest >= 4:
		names, g.Band = band.Mid, "heat "+band.Heat+", 4/5"
	}
	for _, n := range names {
		if e := r.Entanglement(n); e != nil {
			g.Options = append(g.Options, *e)
		} else {
			g.Options = append(g.Options, Entry{Name: n})
		}
	}
	ns := []string{}
	for _, e := range g.Options {
		ns = append(ns, e.Name)
	}
	g.Says = strings.Join(ns, " or ") + "."
	return g
}

// NPC is a person of the city: ours, from our lists.
type NPC struct {
	Name    string `json:"name"`
	Alias   string `json:"alias,omitempty"`
	Role    string `json:"role"`
	Faction string `json:"faction,omitempty"`
	Look    string `json:"look"`
	Trait   string `json:"trait"`
	Wants   string `json:"wants"`
	Quality int    `json:"quality"`
}

var npcRoles = []string{"fence", "physicker", "informant", "ward boss", "dock foreman", "constable", "inspector", "noble's steward",
	"spirit medium", "gang lieutenant", "bookmaker", "tavern keeper", "forger", "smuggler captain", "alchemist", "lamplighter",
	"magistrate's clerk", "rival scoundrel", "collector of curios", "factory owner"}
var npcTraits = []string{"cautious", "greedy", "loyal to a fault", "vain", "pious", "ruthless", "cheerful", "paranoid", "bored", "desperate",
	"sentimental", "honest, oddly", "ambitious", "lazy", "curious", "vengeful", "charming", "cold", "nervous", "proud"}
var npcWants = []string{"to get out of the city", "revenge on an old partner", "a seat at a great house's table", "their debts forgiven",
	"to protect a child", "to find a missing sibling", "a forbidden book", "a cut of the crew's take", "to be left alone",
	"to buy back the family name", "power over their gang", "to learn what the dead know", "an alibi", "a new identity",
	"to bring down a rival faction", "money, and lots of it"}

// MakeNPC rolls a person; role may be given.
func MakeNPC(rng *rand.Rand, r *Rules, role string) NPC {
	pick := func(l []string) string {
		if len(l) == 0 {
			return ""
		}
		return l[rng.Intn(len(l))]
	}
	n := NPC{Name: RandomName(rng, r), Role: role, Look: pick(r.Lists.Looks) + ", " + strings.ToLower(pick(r.Lists.Looks)),
		Trait: pick(npcTraits), Wants: pick(npcWants), Quality: rng.Intn(4)}
	if n.Role == "" {
		n.Role = pick(npcRoles)
	}
	if rng.Intn(3) == 0 {
		n.Alias = RandomAlias(rng, r)
	}
	if len(r.Lists.Factions) > 0 && rng.Intn(2) == 0 {
		n.Faction = r.Lists.Factions[rng.Intn(len(r.Lists.Factions))].Name
	}
	return n
}

// Threat is opposition the crew faces: a gang, an expert, a creature or a
// spirit. Quality and scale are measured against the crew's Tier.
type Threat struct {
	Name    string   `json:"name"`
	Kind    string   `json:"kind"`
	Tier    int      `json:"tier"`
	Quality int      `json:"quality"`
	Scale   int      `json:"scale"`
	Size    string   `json:"size"`
	Harm    string   `json:"harm"` // what harm it deals
	Clock   int      `json:"clock"`
	Notes   []string `json:"notes"`
}

// ThreatKinds are what MakeThreat makes.
var ThreatKinds = []string{"gang", "expert", "beast", "spirit", "watch"}

// ScaleSize is how many people a scale is.
func ScaleSize(scale int) string {
	switch scale {
	case 0:
		return "1 or 2 people"
	case 1:
		return "3 to 6 people"
	case 2:
		return "about 12 people"
	case 3:
		return "about 20 people"
	case 4:
		return "about 40 people"
	}
	return "an army"
}

// MakeThreat makes opposition of a kind at a Tier.
func MakeThreat(rng *rand.Rand, r *Rules, kind string, tier int) Threat {
	tier = max(0, min(tier, 5))
	if !contains(ThreatKinds, kind) {
		kind = ThreatKinds[rng.Intn(len(ThreatKinds))]
	}
	t := Threat{Kind: kind, Tier: tier, Quality: tier, Scale: tier}
	gangs := []string{"leg-breakers", "dock toughs", "hired blades", "cultists", "house guards", "smugglers", "union men", "grave robbers"}
	experts := []string{"duelist", "assassin", "occultist", "sharpshooter", "spymaster", "bounty hunter", "inspector", "alchemist"}
	beasts := []string{"canal eel", "hound of the yards", "rookery of carrion birds", "thing from the deep sewers", "fighting-pit bear"}
	spirits := []string{"vengeful ghost", "hungry shade", "drowned spirit", "possessing echo", "wailing lamp-wraith"}
	pick := func(l []string) string { return l[rng.Intn(len(l))] }
	faction := ""
	if len(r.Lists.Factions) > 0 {
		faction = r.Lists.Factions[rng.Intn(len(r.Lists.Factions))].Name
	}
	switch kind {
	case "gang":
		t.Name = strings.TrimPrefix(faction+" "+pick(gangs), " ")
		t.Harm = "level 2 harm in a fight; level 3 if they catch you alone"
		t.Clock = 4 + 2*min(t.Scale, 2)
		t.Notes = []string{"Their scale counts against yours: outnumbered, your effect is reduced.", "Taken out when the clock fills, or broken by a show of force."}
	case "expert":
		t.Scale = 0
		t.Quality = tier + 1
		t.Name = RandomName(rng, r) + ", " + pick(experts)
		t.Harm = "level 2 or 3 harm, as befits their trade"
		t.Clock = 6
		t.Notes = []string{"Quality is Tier +1: a fine opponent for their level.", "Give them a special trick that changes your position."}
	case "beast":
		t.Name = pick(beasts)
		t.Quality = tier + 1
		t.Scale = max(tier-1, 0)
		t.Harm = "level 2 harm; level 3 when it gets hold"
		t.Clock = 6
		t.Notes = []string{"Potent against the unprepared: desperate position until it's understood."}
	case "spirit":
		t.Name = pick(spirits)
		t.Scale = 0
		t.Quality = tier + 1
		t.Harm = "level 2 harm, often to the mind: terrified, haunted"
		t.Clock = 8
		t.Notes = []string{"Ordinary weapons have no effect; arcane means, wards or salt do.", "Resist its touch with Resolve."}
	case "watch":
		t.Name = "a patrol of the Watch"
		t.Quality = 2
		t.Scale = max(tier, 1)
		t.Harm = "level 2 harm, and arrest"
		t.Clock = 6
		t.Notes = []string{"Fighting the Watch brings heat: +2 if anyone dies.", "Most of them can be paid to look away."}
	}
	t.Size = ScaleSize(t.Scale)
	return t
}

// Seed is the bones of a score.
type Seed struct {
	Client    string `json:"client"`
	Target    string `json:"target"`
	Operation string `json:"operation"`
	Plan      string `json:"plan"`
	Detail    string `json:"detail"`
	District  string `json:"district"`
	Twist     string `json:"twist"`
	Payoff    int    `json:"payoff"`
	Heat      string `json:"heat"`
}

// Plans are the SRD's six, with the detail each needs.
var Plans = [][2]string{{"assault", "the point of attack"}, {"deception", "the method of deception"}, {"stealth", "the point of infiltration"},
	{"occult", "the arcane power"}, {"social", "the social connection"}, {"transport", "the route and means"}}

var seedOps = []string{"steal a ledger of names", "kill a turncoat before the trial", "smuggle a passenger past the walls", "plant evidence on a magistrate",
	"rescue a gang member from the cells", "rob the counting house's night coach", "deliver a crate nobody should open", "bury a scandal",
	"break a strike, or break the strike-breakers", "lay a ghost to rest", "take a rival's turf by force", "steal a relic from a vault",
	"ransom a merchant's heir", "burn down a warehouse for the insurance", "spy on a meeting of the great houses"}
var seedTwists = []string{"the client is lying about why", "another crew has the same job", "the target was expecting you", "an inspector is watching the client",
	"the prize is haunted", "the target is someone's beloved", "a faction you're friendly with is on the other side", "it's a trap set by a rival",
	"the job is bigger than you were told", "a storm (or a riot) shuts the city down tonight", "the payment is in stolen goods", "nothing goes wrong. Yet."}

// MakeSeed rolls a score; kind is the crew kind's id, for its operations.
func MakeSeed(rng *rand.Rand, r *Rules, kind string) Seed {
	pick := func(l []string) string {
		if len(l) == 0 {
			return ""
		}
		return l[rng.Intn(len(l))]
	}
	fac := func() string {
		if len(r.Lists.Factions) == 0 {
			return ""
		}
		return r.Lists.Factions[rng.Intn(len(r.Lists.Factions))].Name
	}
	s := Seed{Client: fac(), Target: fac(), Operation: pick(seedOps), District: pick(r.Lists.Districts), Twist: pick(seedTwists)}
	for s.Target == s.Client && len(r.Lists.Factions) > 1 {
		s.Target = fac()
	}
	if k := r.CrewKind(kind); k != nil && rng.Intn(2) == 0 {
		s.Operation = strings.ToLower(pick(k.Operations)) + ": " + s.Operation
	}
	p := Plans[rng.Intn(len(Plans))]
	s.Plan, s.Detail = p[0], p[1]
	s.Payoff = []int{2, 4, 4, 6, 6, 8, 10}[rng.Intn(7)]
	s.Heat = []string{"quiet (0-2)", "loud (4)", "wild (6)"}[rng.Intn(3)]
	return s
}

// SeedText is a seed in one paragraph.
func SeedText(s Seed) string {
	return fmt.Sprintf("%s wants the crew to %s, against %s in %s. A likely plan: %s (decide %s). The twist: %s. Pays %d coin; heat likely %s.",
		firstNonEmpty(s.Client, "A client"), s.Operation, firstNonEmpty(s.Target, "a rival"), firstNonEmpty(s.District, "the city"), s.Plan, s.Detail, s.Twist, s.Payoff, s.Heat)
}

// NPCOrg is a person as an org heading tagged :npc:.
func NPCOrg(n NPC) string {
	var b strings.Builder
	title := n.Name
	if n.Alias != "" {
		title += " \"" + n.Alias + "\""
	}
	fmt.Fprintf(&b, "* %s :npc:\n:PROPERTIES:\n:BITD_NPC: %s\n:BITD_QUALITY: %d\n", title, n.Role, n.Quality)
	if n.Faction != "" {
		fmt.Fprintf(&b, ":BITD_FACTION: %s\n", n.Faction)
	}
	b.WriteString(":END:\n")
	fmt.Fprintf(&b, "- Role :: %s\n- Look :: %s\n- Manner :: %s\n- Wants :: %s\n", n.Role, n.Look, n.Trait, n.Wants)
	return b.String()
}

// ThreatOrg is a threat as an org heading tagged :threat:.
func ThreatOrg(t Threat) string {
	var b strings.Builder
	fmt.Fprintf(&b, "* %s :threat:\n:PROPERTIES:\n:BITD_THREAT: %s\n:BITD_TIER: %d\n:BITD_QUALITY: %d\n:BITD_SCALE: %d\n:BITD_CLOCK: %d\n:END:\n",
		t.Name, t.Kind, t.Tier, t.Quality, t.Scale, t.Clock)
	fmt.Fprintf(&b, "- Size :: %s\n- Harm :: %s\n- Clock :: %d segments to defeat\n", t.Size, t.Harm, t.Clock)
	for _, n := range t.Notes {
		b.WriteString("- " + n + "\n")
	}
	return b.String()
}
