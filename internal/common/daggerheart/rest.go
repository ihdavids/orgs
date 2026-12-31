package daggerheart

import (
	"fmt"
	"math/rand"
	"strconv"
	"strings"
)

// The downtime moves a rest offers, by id.
const (
	MoveWounds   = "hp"      // Tend to (All) Wounds
	MoveStress   = "stress"  // Clear (All) Stress
	MoveArmor    = "armor"   // Repair (All) Armor
	MovePrepare  = "hope"    // Prepare: a Hope (2 when preparing with the party)
	MoveTogether = "hope2"   // Prepare with one or more of the party
	MoveProject  = "project" // Work on a Project (long rest; the GM's countdown)
)

// TakeRest takes a short or long rest: up to two downtime moves (the same
// one twice is allowed). A short move clears 1d4 + tier; a long one clears
// the whole track. After three short rests in a row the next must be long.
// It answers what each move did, in words.
func TakeRest(c *Character, r *Rules, kind string, moves []string, seed int64) ([]string, error) {
	kind = strings.ToLower(strings.TrimSpace(kind))
	if kind != "short" && kind != "long" {
		return nil, fmt.Errorf("a rest is short or long, not %q", kind)
	}
	if len(moves) > 2 {
		return nil, fmt.Errorf("a rest has two downtime moves, not %d", len(moves))
	}
	if kind == "short" && c.ShortRests >= 3 {
		return nil, fmt.Errorf("after three short rests in a row the next rest must be a long one")
	}
	s := Compute(c, r)
	rng := rand.New(rand.NewSource(seed))
	out := []string{}
	clear := func(name string, marked *int) {
		if kind == "long" {
			out = append(out, fmt.Sprintf("Cleared all %s (%d).", name, *marked))
			*marked = 0
			return
		}
		roll := rng.Intn(4) + 1
		n := roll + s.Tier
		if n > *marked {
			n = *marked
		}
		*marked -= n
		out = append(out, fmt.Sprintf("Cleared %d %s (1d4 %d + tier %d).", n, name, roll, s.Tier))
	}
	for _, m := range moves {
		switch strings.ToLower(m) {
		case MoveWounds:
			clear("Hit Points", &c.HPMarked)
		case MoveStress:
			before := c.StressMarked
			clear("Stress", &c.StressMarked)
			// A companion clears as much Stress as the Ranger did.
			if co := s.Companion; co != nil && co.StressMarked > 0 {
				n := clamp(before-c.StressMarked, 0, co.StressMarked)
				if kind == "long" {
					n = co.StressMarked
				}
				if n > 0 {
					setRes(c, "COMPANION_STRESS", strconv.Itoa(co.StressMarked-n))
					out = append(out, fmt.Sprintf("%s cleared %d Stress too.", nameOr(co.Name, "Your companion"), n))
				}
			}
		case MoveArmor:
			clear("Armor Slots", &c.ArmorMarked)
		case MovePrepare, MoveTogether:
			gain := 1
			if m == MoveTogether {
				gain = 2
			}
			c.Hope = clamp(c.Hope+gain, 0, s.HopeMax)
			out = append(out, fmt.Sprintf("Prepared: +%d Hope (%d).", gain, c.Hope))
		case MoveProject:
			if kind != "long" {
				return nil, fmt.Errorf("working on a project takes a long rest")
			}
			out = append(out, "Worked on a project: advance its countdown (the GM says how).")
		default:
			return nil, fmt.Errorf("%q is not a downtime move (hp, stress, armor, hope, hope2, project)", m)
		}
	}
	if kind == "short" {
		c.ShortRests++
	} else {
		c.ShortRests = 0
		// A companion that marked its last Stress comes back at the start
		// of a long rest with one cleared.
		if co := Compute(c, r).Companion; co != nil && co.StressMax > 0 && co.StressMarked >= co.StressMax {
			setRes(c, "COMPANION_STRESS", strconv.Itoa(co.StressMarked-1))
			out = append(out, fmt.Sprintf("%s is back, with a Stress cleared.", nameOr(co.Name, "Your companion")))
		}
	}
	return out, nil
}

func setRes(c *Character, k, v string) {
	if c.Res == nil {
		c.Res = map[string]string{}
	}
	c.Res[k] = v
}

func nameOr(s, or string) string {
	if strings.TrimSpace(s) == "" {
		return or
	}
	return s
}

// PlayState is the play state as the property values SetProps writes.
func PlayState(c *Character) map[string]string {
	out := map[string]string{
		"HP_MARKED": strconv.Itoa(c.HPMarked), "STRESS_MARKED": strconv.Itoa(c.StressMarked),
		"HOPE": strconv.Itoa(c.Hope), "ARMOR_MARKED": strconv.Itoa(c.ArmorMarked),
		"SHORT_RESTS": strconv.Itoa(c.ShortRests),
	}
	if v, ok := c.Res["COMPANION_STRESS"]; ok {
		out["COMPANION_STRESS"] = v
	}
	return out
}
