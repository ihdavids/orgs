package cosmere

import (
	"fmt"
	"math/rand"
	"strconv"
	"strings"
)

// RestKinds are what TakeRest knows.
var RestKinds = []string{"short", "long", "recover", "scene", "vial", "breathe"}

// RollDice rolls "2d6+3", "1d8", "5".
func RollDice(rng *rand.Rand, dice string) (int, []int) {
	dice = strings.ReplaceAll(strings.ToLower(dice), " ", "")
	total, rolls := 0, []int{}
	for _, part := range strings.Split(strings.ReplaceAll(dice, "-", "+-"), "+") {
		if part == "" {
			continue
		}
		neg := strings.HasPrefix(part, "-")
		part = strings.TrimPrefix(part, "-")
		n, sides := 0, 0
		if a, b, ok := strings.Cut(part, "d"); ok {
			n, sides = 1, atoi(b)
			if a != "" {
				n = atoi(a)
			}
			for i := 0; i < n && sides > 0; i++ {
				v := rng.Intn(sides) + 1
				rolls = append(rolls, v)
				if neg {
					v = -v
				}
				total += v
			}
			continue
		}
		v, _ := strconv.Atoi(part)
		if neg {
			v = -v
		}
		total += v
	}
	return total, rolls
}

// TakeRest rests a character. split says how a recovery roll is shared:
// "health" (the default: health first, the rest to focus), "focus" (focus
// first), or a number for how much goes to health. bonus is added to the
// recovery roll (an ally's Medicine when they Tend to Others).
func TakeRest(c *Character, r *Rules, kind, split string, bonus int, seed int64) ([]string, error) {
	s := Compute(c, r)
	rng := rand.New(rand.NewSource(seed))
	out := []string{}
	recover := func(what string) {
		n, _ := RollDice(rng, s.Recovery)
		n += bonus
		hLost, fLost := c.Damage, c.FocusSpent
		toH := 0
		switch strings.ToLower(split) {
		case "focus":
			toH = max(0, n-fLost)
		case "", "health":
			toH = min(n, hLost)
		default:
			toH = min(atoi(split), n)
		}
		toH = min(toH, hLost)
		toF := min(n-toH, fLost)
		c.Damage -= toH
		c.FocusSpent -= toF
		msg := fmt.Sprintf("%s: rolled %d on the recovery die (%s", what, n-bonus, s.Recovery)
		if bonus != 0 {
			msg += fmt.Sprintf(" %s from tending", signedSpace(bonus))
		}
		msg += fmt.Sprintf("): %d health and %d focus back.", toH, toF)
		out = append(out, msg)
	}
	switch strings.ToLower(kind) {
	case "short":
		recover("Short rest")
	case "recover":
		if c.Recovered {
			return nil, fmt.Errorf("%s has already used Recover this scene", c.Name)
		}
		recover("Recover")
		c.Recovered = true
	case "long":
		c.Damage, c.FocusSpent, c.Recovered = 0, 0, false
		if s.Investiture != nil {
			c.InvestitureSpent = 0
		}
		out = append(out, "Long rest: health and focus are full.")
		next := []string{}
		for _, cond := range c.Conditions {
			name, n := ConditionValue(cond)
			if strings.EqualFold(name, "exhausted") {
				if n = abs(n) - 1; n > 0 {
					next = append(next, fmt.Sprintf("Exhausted -%d", n))
					out = append(out, fmt.Sprintf("Exhausted eases to -%d.", n))
				} else {
					out = append(out, "No longer Exhausted.")
				}
				continue
			}
			next = append(next, cond)
		}
		c.Conditions = next
	case "scene":
		c.Recovered = false
		out = append(out, "A new scene: Recover can be used again.")
		if s.Investiture != nil && c.Setting == Mistborn {
			c.InvestitureSpent = 0
			out = append(out, "Metal reserves are full (a vial swigged before the scene).")
		}
	case "vial":
		if s.Investiture == nil {
			return nil, fmt.Errorf("%s has no Investiture to refill", c.Name)
		}
		c.InvestitureSpent = 0
		next := []string{}
		for _, cond := range c.Conditions {
			if n, _ := ConditionValue(cond); strings.HasPrefix(strings.ToLower(n), "depleted") {
				continue
			}
			next = append(next, cond)
		}
		c.Conditions = next
		out = append(out, fmt.Sprintf("Drank a vial: Investiture %d/%d, no longer Depleted.", s.Investiture.Max, s.Investiture.Max))
	case "breathe":
		if s.Investiture == nil {
			return nil, fmt.Errorf("%s has no Investiture to refill", c.Name)
		}
		c.InvestitureSpent = 0
		out = append(out, fmt.Sprintf("Breathed in Stormlight: Investiture %d/%d.", s.Investiture.Max, s.Investiture.Max))
	default:
		return nil, fmt.Errorf("no rest called %q: one of %s", kind, strings.Join(RestKinds, ", "))
	}
	return out, nil
}
