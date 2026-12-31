package bitd

import (
	"fmt"
	"math/rand"
	"sort"
)

// The d6 pool. Twin of worg/src/bitd.ts (same cases in bitd_test.go and
// bitd.test.ts): reading a roll, zero dice, resistance cost, effect ticks,
// result ticks, harm.

// Result of a roll, best first.
const (
	Crit    = "crit"
	Success = "success"
	Partial = "partial"
	Bad     = "bad"
)

// Outcome is a read roll.
type Outcome struct {
	Dice    []int  `json:"dice"`
	Zero    bool   `json:"zero,omitempty"` // rolled two for a zero rating, keeping the lowest
	Highest int    `json:"highest"`        // the die that counts
	Result  string `json:"result"`
}

// RollPool rolls a rating's dice: n d6, or two for a rating of zero or less.
func RollPool(rng *rand.Rand, n int) []int {
	k := n
	if k < 1 {
		k = 2
	}
	out := make([]int, k)
	for i := range out {
		out[i] = rng.Intn(6) + 1
	}
	return out
}

// Read reads dice rolled for a rating: the highest die counts, two or more
// sixes are a critical; with zero (rolled for a rating of 0) the lowest of
// two counts and there is no critical.
func Read(dice []int, zero bool) Outcome {
	o := Outcome{Dice: append([]int{}, dice...), Zero: zero}
	if len(dice) == 0 {
		o.Result = Bad
		return o
	}
	s := append([]int{}, dice...)
	sort.Ints(s)
	if zero {
		o.Highest = s[0]
	} else {
		o.Highest = s[len(s)-1]
	}
	sixes := 0
	for _, d := range dice {
		if d == 6 {
			sixes++
		}
	}
	switch {
	case !zero && sixes >= 2:
		o.Result = Crit
	case o.Highest == 6:
		o.Result = Success
	case o.Highest >= 4:
		o.Result = Partial
	default:
		o.Result = Bad
	}
	return o
}

// Roll rolls and reads a rating.
func Roll(rng *rand.Rand, rating int) Outcome {
	return Read(RollPool(rng, rating), rating < 1)
}

// ResistCost is the stress a resistance roll costs: 6 minus the highest
// die; a critical clears 1 stress instead (-1).
func ResistCost(o Outcome) int {
	if o.Result == Crit {
		return -1
	}
	return 6 - o.Highest
}

// Ticks is what a result marks on a long-term project, a healing clock or
// off the crew's heat: 1, 2, 3, or 5 on a critical.
func Ticks(result string) int {
	switch result {
	case Crit:
		return 5
	case Success:
		return 3
	case Partial:
		return 2
	}
	return 1
}

// Effects, weakest first. The SRD names zero and extreme effect without a
// number; zero ticks nothing, and extreme as one past great is our reading.
var Effects = []string{"zero", "limited", "standard", "great", "extreme"}

// EffectTicks is how many segments an effect level fills on a clock.
func EffectTicks(effect string) int {
	for i, e := range Effects {
		if e == effect {
			return i
		}
	}
	return 2
}

// ShiftEffect moves an effect up (+) or down (-) the ladder.
func ShiftEffect(effect string, by int) string {
	i := EffectTicks(effect) + by
	i = max(0, min(i, len(Effects)-1))
	return Effects[i]
}

// Positions, safest first.
var Positions = []string{"controlled", "risky", "desperate"}

// ActionText says what a result means in a position: the SRD's table.
func ActionText(position, result string) string {
	if result == Crit {
		return "Critical: you do it with increased effect."
	}
	if result == Success {
		return "You do it."
	}
	switch position {
	case "controlled":
		if result == Partial {
			return "You hesitate: withdraw and try another way, or do it with a minor consequence."
		}
		return "You falter: press on with a risky action, or withdraw and try another way."
	case "desperate":
		if result == Partial {
			return "You do it, but suffer a severe consequence."
		}
		return "It's the worst outcome: a severe consequence."
	}
	if result == Partial {
		return "You do it, but there's a consequence."
	}
	return "Things go badly: a consequence, and you don't get what you wanted."
}

// HarmPenalty is what a level of harm does to you.
func HarmPenalty(level int) string {
	switch level {
	case 1:
		return "less effect"
	case 2:
		return "-1d"
	case 3:
		return "need help"
	case 4:
		return "fatal"
	}
	return ""
}

// HarmSlots are how many injuries each level holds: two lesser, two
// moderate, one severe, then fatal.
var HarmSlots = map[int]int{1: 2, 2: 2, 3: 1, 4: 1}

// AddHarm writes an injury at a level, moving it up while its row is full;
// the level it landed at, 5 meaning past fatal (catastrophic).
func AddHarm(harm []Harm, level int, text string) ([]Harm, int) {
	level = max(1, level)
	for level <= 4 {
		n := 0
		for _, h := range harm {
			if h.Level == level {
				n++
			}
		}
		if n < HarmSlots[level] {
			return append(append([]Harm{}, harm...), Harm{Level: level, Text: text}), level
		}
		level++
	}
	return harm, 5
}

// WorstHarm is the highest level of harm written, 0 for none.
func WorstHarm(harm []Harm) int {
	w := 0
	for _, h := range harm {
		w = max(w, h.Level)
	}
	return w
}

// HealHarm lowers every injury a level: what a full healing clock does.
// Lesser harm goes away.
func HealHarm(harm []Harm) []Harm {
	out := []Harm{}
	for _, h := range harm {
		if h.Level > 1 {
			out = append(out, Harm{Level: h.Level - 1, Text: h.Text})
		}
	}
	return out
}

// Load limits, and with the Mule ability.
func LoadLimits(mule bool) (light, normal, heavy int) {
	if mule {
		return 5, 7, 8
	}
	return 3, 5, 6
}

// LoadWord names how laden a character is.
func LoadWord(used int, mule bool) string {
	l, n, h := LoadLimits(mule)
	switch {
	case used <= l:
		return "light"
	case used <= n:
		return "normal"
	case used <= h:
		return "heavy"
	}
	return "encumbered"
}

// AttributeRating is how many of an attribute's actions have a dot.
func AttributeRating(actions map[string]int, attr string) int {
	n := 0
	for _, a := range ActionsOf(attr) {
		if actions[a] > 0 {
			n++
		}
	}
	return n
}

// EngagementPosition is where an engagement roll starts the score.
func EngagementPosition(result string) string {
	switch result {
	case Crit:
		return "controlled, and past the first obstacle"
	case Success:
		return "controlled"
	case Partial:
		return "risky"
	}
	return "desperate"
}

// AcquireQuality is the quality an acquire-asset roll on the crew's Tier
// gets: Tier -1, Tier, +1, +2.
func AcquireQuality(tier int, result string) int {
	switch result {
	case Crit:
		return tier + 2
	case Success:
		return tier + 1
	case Partial:
		return tier
	}
	return max(tier-1, 0)
}

// ShiftResult raises a result by spending coin in downtime (1-3 becomes 4/5).
func ShiftResult(result string, by int) string {
	order := []string{Bad, Partial, Success, Crit}
	for i, r := range order {
		if r == result {
			return order[max(0, min(i+by, len(order)-1))]
		}
	}
	return result
}

// ResultWord is a result for people: "1-3", "4/5", "6", "critical".
func ResultWord(result string) string {
	switch result {
	case Crit:
		return "critical"
	case Success:
		return "6"
	case Partial:
		return "4/5"
	}
	return "1-3"
}

// DiceText writes dice as "[3 5 6]".
func DiceText(d []int) string {
	return fmt.Sprint(d)
}
