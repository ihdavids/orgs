package fate

import (
	"math/rand"
	"sort"
	"strings"
)

// Roll is four Fate dice: each -1, 0 or +1.
type Roll struct {
	Dice  [4]int `json:"dice"`
	Total int    `json:"total"`
}

// RollDice rolls 4dF.
func RollDice(rng *rand.Rand) Roll {
	var r Roll
	for i := range r.Dice {
		r.Dice[i] = rng.Intn(3) - 1
		r.Total += r.Dice[i]
	}
	return r
}

// Faces writes the dice as + - and blanks: "+ - 0 +".
func (r Roll) Faces() string {
	out := []string{}
	for _, d := range r.Dice {
		switch d {
		case 1:
			out = append(out, "+")
		case -1:
			out = append(out, "-")
		default:
			out = append(out, "0")
		}
	}
	return strings.Join(out, " ")
}

// Outcome is what shifts over the opposition mean: fail below 0, tie at 0,
// succeed at 1 or 2, succeed with style at 3 or more.
func Outcome(shifts int) string {
	switch {
	case shifts < 0:
		return "fail"
	case shifts == 0:
		return "tie"
	case shifts < 3:
		return "succeed"
	}
	return "style"
}

// OutcomeNames are the outcomes as the SRD names them.
var OutcomeNames = map[string]string{"fail": "Fail", "tie": "Tie", "succeed": "Succeed", "style": "Succeed with style"}

// What each action's outcome gives, in short (from the SRD's Four Actions).
var ActionOutcomes = map[string]map[string]string{
	"overcome": {
		"fail":    "Fail, or succeed at a serious cost.",
		"tie":     "Succeed at a minor cost.",
		"succeed": "Succeed at no cost.",
		"style":   "Succeed and get a boost.",
	},
	"advantage": {
		"fail":    "No aspect, or the opposition gets the free invoke.",
		"tie":     "A boost instead of the aspect (on an existing aspect: a free invoke).",
		"succeed": "A situation aspect with one free invocation.",
		"style":   "A situation aspect with two free invocations.",
	},
	"attack": {
		"fail":    "No harm.",
		"tie":     "No harm, but a boost.",
		"succeed": "A hit worth the shifts.",
		"style":   "A hit worth the shifts; may take one less for a boost.",
	},
	"defend": {
		"fail":    "Suffer what was coming: a hit or an advantage on you.",
		"tie":     "Avoid it, but the opponent gets a boost.",
		"succeed": "Avoid the attack or the advantage.",
		"style":   "Avoid it and get a boost.",
	},
}

// Plan is how a hit is taken: a stress box, consequences, or taken out.
type Plan struct {
	Box          int      `json:"box,omitempty"` // the stress box marked, 0 for none
	Consequences []string `json:"consequences,omitempty"`
	TakenOut     bool     `json:"takenOut,omitempty"`
}

// PlanHit is our suggestion for taking a hit of some shifts on a track, the
// least costly way that keeps the character in: one free stress box worth
// at least the hit when there is one (the smallest); else the fewest
// consequences, then the fewest shifts of them, then the smallest box, with
// at most one box (one box per hit, as the SRD has it). The extreme slot is
// never suggested, it is the player's choice. freeBoxes are the unmarked
// box values, freeSlots the empty slot ids that may take a hit on this
// track. Twin of planHit in worg's fate.ts.
func PlanHit(shifts int, freeBoxes []int, freeSlots []string) Plan {
	if shifts <= 0 {
		return Plan{}
	}
	boxes := append([]int{}, freeBoxes...)
	sort.Ints(boxes)
	for _, b := range boxes {
		if b >= shifts {
			return Plan{Box: b}
		}
	}
	slots := []string{}
	for _, s := range freeSlots {
		if s != "extreme" && SlotShifts(s) > 0 {
			slots = append(slots, s)
		}
	}
	best := Plan{TakenOut: true}
	bestKey := [3]int{1 << 30, 0, 0}
	n := len(slots)
	for mask := 1; mask < 1<<n; mask++ {
		sum, count := 0, 0
		used := []string{}
		for i := 0; i < n; i++ {
			if mask&(1<<i) != 0 {
				sum += SlotShifts(slots[i])
				count++
				used = append(used, slots[i])
			}
		}
		for _, b := range append([]int{0}, boxes...) {
			if sum+b < shifts {
				continue
			}
			key := [3]int{count, sum, b}
			if less(key, bestKey) {
				bestKey = key
				best = Plan{Box: b, Consequences: used}
			}
			break // the smallest box that does it
		}
	}
	return best
}

func less(a, b [3]int) bool {
	for i := range a {
		if a[i] != b[i] {
			return a[i] < b[i]
		}
	}
	return false
}
