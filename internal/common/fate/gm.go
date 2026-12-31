package fate

import (
	"fmt"
	"math"
	"math/rand"
	"sort"
	"strconv"
	"strings"
)

// The GM's opposition. NPCs come in the SRD's three kinds: nameless (Average,
// Fair or Good, often in mobs), supporting and main. What each kind has is
// the SRD's; the roles, names and stunts are ours. A conflict's weighing at
// the end is ours too, labelled so.

// NPC is a stat block for the tracker and a GM's notes.
type NPC struct {
	Name    string `json:"name"`
	Kind    string `json:"kind"`              // nameless, supporting, main
	Quality string `json:"quality,omitempty"` // average, fair, good (nameless)
	Role    string `json:"role"`
	// Count is how many there are, for a mob of nameless NPCs.
	Count        int           `json:"count,omitempty"`
	HighConcept  string        `json:"highConcept,omitempty"`
	Trouble      string        `json:"trouble,omitempty"`
	Aspects      []string      `json:"aspects"`
	Skills       []SkillRating `json:"skills"`
	Stunts       []Stunt       `json:"stunts,omitempty"`
	Stress       []int         `json:"stress"`           // physical box values (nameless: one track for both)
	Mental       []int         `json:"mental,omitempty"` // empty for nameless NPCs
	Consequences []string      `json:"consequences,omitempty"`
	Refresh      int           `json:"refresh,omitempty"`
}

// NPCKinds are what MakeNPC builds.
var NPCKinds = []string{"nameless", "supporting", "main"}

// Qualities are a nameless NPC's competence.
var Qualities = []string{"average", "fair", "good"}

// NPCRequest says what to make.
type NPCRequest struct {
	Kind    string `json:"kind"`
	Quality string `json:"quality"`
	Role    string `json:"role"`
	Name    string `json:"name"`
	// Peak is a supporting or main NPC's top skill (default Great, +4).
	Peak  int `json:"peak"`
	Count int `json:"count"`
}

// MakeNPC makes an NPC of a kind, role and quality.
func MakeNPC(rng *rand.Rand, r *Rules, req NPCRequest) *NPC {
	role := r.Role(req.Role)
	kind := strings.ToLower(req.Kind)
	if kind != "supporting" && kind != "main" {
		kind = "nameless"
	}
	n := &NPC{Name: strings.TrimSpace(req.Name), Kind: kind, Role: role.Id}
	aspects := append([]string{}, role.Aspects...)
	rng.Shuffle(len(aspects), func(i, j int) { aspects[i], aspects[j] = aspects[j], aspects[i] })
	skills := role.Skills
	rate := func(ratings ...int) {
		for i, v := range ratings {
			if i < len(skills) {
				n.Skills = append(n.Skills, SkillRating{Id: skills[i], Name: r.SkillName(skills[i]), Rating: v, Label: LadderLabel(v)})
			}
		}
	}
	switch kind {
	case "nameless":
		q := strings.ToLower(req.Quality)
		switch q {
		case "fair":
			// One Fair, one or two Average; one box.
			rate(append([]int{2}, avgs(rng)...)...)
			n.Stress = []int{1}
		case "good":
			// One Good, one Fair, one or two Average; two boxes.
			rate(append([]int{3, 2}, avgs(rng)...)...)
			n.Stress = []int{1, 2}
		default:
			q = "average"
			// One or two Average; no boxes.
			rate(avgs(rng)...)
			n.Stress = []int{}
		}
		n.Quality = q
		n.Aspects = aspects[:min(len(aspects), 1+rng.Intn(2))]
		n.Count = max(req.Count, 1)
		if n.Name == "" {
			n.Name = role.Name
		}
	case "supporting":
		peak := req.Peak
		if peak <= 0 {
			peak = StartingCap
		}
		// A column: one skill at each step from the peak down to Average.
		ratings := []int{}
		for v := peak; v >= 1 && len(ratings) < 5; v-- {
			ratings = append(ratings, v)
		}
		rate(ratings...)
		n.HighConcept = pickOne(rng, r.Ideas.HighConcepts)
		n.Trouble = pickOne(rng, r.Ideas.Troubles)
		if len(aspects) > 0 {
			n.Aspects = aspects[:1]
		}
		if len(role.Stunts) > 0 {
			n.Stunts = role.Stunts[:1]
		}
		n.Stress, n.Mental = npcBoxes(n, "physique"), npcBoxes(n, "will")
		n.Consequences = []string{"mild"}
		if peak > StartingCap {
			n.Consequences = append(n.Consequences, "moderate")
		}
	case "main":
		peak := req.Peak
		if peak <= 0 {
			peak = StartingCap
		}
		// A full pyramid from the peak down: its role's skills on top, then
		// others at random.
		order := append([]string{}, role.Skills...)
		rest := []string{}
		for _, s := range r.Skills {
			if !containsStr(order, s.Id) {
				rest = append(rest, s.Id)
			}
		}
		rng.Shuffle(len(rest), func(i, j int) { rest[i], rest[j] = rest[j], rest[i] })
		skills = append(order, rest...)
		ratings := []int{}
		for v, k := peak, 1; v >= 1; v, k = v-1, k+1 {
			for i := 0; i < k; i++ {
				ratings = append(ratings, v)
			}
		}
		rate(ratings...)
		n.HighConcept = pickOne(rng, r.Ideas.HighConcepts)
		n.Trouble = pickOne(rng, r.Ideas.Troubles)
		n.Aspects = aspects[:min(len(aspects), 3)]
		n.Stunts = append([]Stunt{}, role.Stunts...)
		for _, sk := range n.Skills[:min(2, len(n.Skills))] {
			if s := r.Skill(sk.Id); s != nil && len(s.Stunts) > 0 && len(n.Stunts) < 3 {
				n.Stunts = append(n.Stunts, s.Stunts[rng.Intn(len(s.Stunts))])
			}
		}
		n.Stress, n.Mental = npcBoxes(n, "physique"), npcBoxes(n, "will")
		n.Consequences = []string{"mild", "moderate", "severe"}
		n.Refresh = StartingRefresh
	}
	if n.Name == "" {
		n.Name = RandomName(rng, r)
	}
	return n
}

func avgs(rng *rand.Rand) []int {
	if rng.Intn(2) == 0 {
		return []int{1}
	}
	return []int{1, 1}
}

func pickOne(rng *rand.Rand, l []string) string {
	if len(l) == 0 {
		return ""
	}
	return l[rng.Intn(len(l))]
}

func npcBoxes(n *NPC, skill string) []int {
	return StressBoxes(n.Rating(skill))
}

// Rating is an NPC's rating in a skill, 0 when it has none.
func (n *NPC) Rating(id string) int {
	for _, s := range n.Skills {
		if s.Id == id {
			return s.Rating
		}
	}
	return 0
}

// Top is its best skill's rating.
func (n *NPC) Top() int {
	t := 0
	for _, s := range n.Skills {
		t = max(t, s.Rating)
	}
	return t
}

// MobBonus is the teamwork bonus a mob of n rolls with: +1 for each helper.
func MobBonus(n int) int { return max(n-1, 0) }

// MobHit spreads a hit's shifts over a mob of nameless NPCs: each takes
// what it needs to be taken out (one more than its best box, one for a mob
// with no boxes) and the rest goes on to the next. It answers how many are
// taken out and the shifts left on the last one standing.
func MobHit(count, boxes, shifts int) (out, left int) {
	need := 1
	if boxes > 0 {
		need = boxes + 1
	}
	for shifts >= need && out < count {
		shifts -= need
		out++
	}
	return out, shifts
}

// NPCText is a stat block as a few lines of text.
func NPCText(n *NPC) string {
	var b strings.Builder
	head := n.Name
	switch n.Kind {
	case "nameless":
		head += fmt.Sprintf(" (%s, nameless)", title(n.Quality))
		if n.Count > 1 {
			head += fmt.Sprintf(" ×%d, a mob rolling at %s", n.Count, Signed(MobBonus(n.Count)))
		}
	default:
		head += " (" + n.Kind + " NPC)"
	}
	b.WriteString(head + "\n")
	asp := []string{}
	if n.HighConcept != "" {
		asp = append(asp, n.HighConcept)
	}
	if n.Trouble != "" {
		asp = append(asp, n.Trouble)
	}
	asp = append(asp, n.Aspects...)
	if len(asp) > 0 {
		b.WriteString("  Aspects: " + strings.Join(asp, "; ") + "\n")
	}
	sk := []string{}
	for _, s := range n.Skills {
		sk = append(sk, s.Label+" "+s.Name)
	}
	b.WriteString("  Skills: " + strings.Join(sk, ", ") + "\n")
	for _, st := range n.Stunts {
		b.WriteString("  Stunt: " + st.Name + ". " + st.Text + "\n")
	}
	box := func(l []int) string {
		if len(l) == 0 {
			return "none"
		}
		out := []string{}
		for _, v := range l {
			out = append(out, strconv.Itoa(v))
		}
		return strings.Join(out, " ")
	}
	if n.Kind == "nameless" {
		b.WriteString("  Stress: " + box(n.Stress) + "\n")
	} else {
		b.WriteString("  Physical stress: " + box(n.Stress) + "   Mental stress: " + box(n.Mental) + "\n")
	}
	if len(n.Consequences) > 0 {
		b.WriteString("  Consequences: " + strings.Join(n.Consequences, ", ") + "\n")
	}
	return b.String()
}

// NPCOrg is a stat block as an org heading tagged :npc:, its numbers in a
// FATE_ drawer so the tracker can read them back.
func NPCOrg(n *NPC) string {
	var b strings.Builder
	fmt.Fprintf(&b, "* %s :npc:\n:PROPERTIES:\n", n.Name)
	prop := func(k, v string) {
		if v != "" {
			fmt.Fprintf(&b, ":FATE_NPC_%s: %s\n", k, v)
		}
	}
	prop("KIND", n.Kind)
	prop("QUALITY", n.Quality)
	prop("ROLE", n.Role)
	if n.Count > 1 {
		prop("COUNT", strconv.Itoa(n.Count))
	}
	sk := map[string]int{}
	for _, s := range n.Skills {
		sk[s.Id] = s.Rating
	}
	prop("SKILLS", SkillsText(sk, Load()))
	prop("STRESS", BoxesText(n.Stress))
	prop("MENTAL", BoxesText(n.Mental))
	prop("CONSEQUENCES", strings.Join(n.Consequences, " "))
	b.WriteString(":END:\n")
	for _, l := range strings.Split(strings.TrimRight(NPCText(n), "\n"), "\n")[1:] {
		b.WriteString("- " + strings.TrimSpace(l) + "\n")
	}
	return b.String()
}

// ---- weighing a conflict (ours) -------------------------------------------

// Foe is one entry of a conflict to weigh.
type Foe struct {
	Name    string `json:"name"`
	Kind    string `json:"kind"`    // nameless, supporting, main
	Quality string `json:"quality"` // nameless: average, fair, good
	Peak    int    `json:"peak"`    // best skill; nameless default from quality
	Count   int    `json:"count"`
}

// Rating is a conflict weighed.
type Rating struct {
	Threat     float64  `json:"threat"`
	Party      float64  `json:"party"`
	Difficulty string   `json:"difficulty"` // easy, even, hard, overwhelming
	Lines      []string `json:"lines"`
}

// Worth is what one opponent counts for against one PC, by our weighing: a
// nameless NPC a quarter (Average), a half (Fair) or three quarters (Good);
// a supporting NPC one and a half; a main NPC three; each step its best skill
// stands above the party's peak multiplies by 1.5, each below by 0.75.
func Worth(f Foe, partyPeak int) float64 {
	base := 0.25
	peak := f.Peak
	switch strings.ToLower(f.Kind) {
	case "supporting":
		base = 1.5
		if peak == 0 {
			peak = StartingCap
		}
	case "main":
		base = 3
		if peak == 0 {
			peak = StartingCap
		}
	default:
		switch strings.ToLower(f.Quality) {
		case "fair":
			base = 0.5
		case "good":
			base = 0.75
		}
		// A nameless NPC's quality is its weight already: its skill counts
		// against the party's only when one is given.
		if peak == 0 {
			peak = partyPeak
		}
	}
	d := peak - partyPeak
	if d > 0 {
		base *= math.Pow(1.5, float64(d))
	} else if d < 0 {
		base *= math.Pow(0.75, float64(-d))
	}
	return base * float64(max(f.Count, 1))
}

// Rate weighs a conflict: the foes' worth against the party's (one per PC).
// Easy under 0.6, even to 1.15, hard to 1.6, then overwhelming. Twin of
// rate in worg's fate.ts.
func Rate(partySize, partyPeak int, foes []Foe) Rating {
	if partySize <= 0 {
		partySize = 4
	}
	if partyPeak <= 0 {
		partyPeak = StartingCap
	}
	rt := Rating{Party: float64(partySize)}
	for _, f := range foes {
		w := Worth(f, partyPeak)
		rt.Threat += w
		name := f.Name
		if name == "" {
			name = f.Kind
		}
		rt.Lines = append(rt.Lines, fmt.Sprintf("%s ×%d: %.2f", name, max(f.Count, 1), w))
	}
	rt.Threat = math.Round(rt.Threat*100) / 100
	rt.Difficulty = DifficultyOf(rt.Threat / rt.Party)
	return rt
}

// DifficultyOf is a ratio of threat to party in words.
func DifficultyOf(ratio float64) string {
	switch {
	case ratio < 0.6:
		return "easy"
	case ratio <= 1.15:
		return "even"
	case ratio <= 1.6:
		return "hard"
	}
	return "overwhelming"
}

// PartyPeak is the most common peak skill among a party's characters.
func PartyPeak(peaks []int) int {
	if len(peaks) == 0 {
		return StartingCap
	}
	count := map[int]int{}
	for _, p := range peaks {
		count[p]++
	}
	keys := []int{}
	for k := range count {
		keys = append(keys, k)
	}
	sort.Ints(keys)
	best := keys[0]
	for _, k := range keys {
		if count[k] >= count[best] {
			best = k
		}
	}
	return best
}
