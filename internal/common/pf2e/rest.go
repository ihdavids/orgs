package pf2e

import (
	"fmt"
	"math/rand"
	"strings"
)

// Rests and recovery: a night's rest, Refocus and Treat Wounds.

// TakeRest changes the character's play state for a rest and says what it
// did. Kinds: "long" (8 hours: Hit Points back by Con × level, spell slots
// and Focus Points back, fatigue gone, doomed and drained down by 1),
// "refocus" (10 minutes: one Focus Point), "treat" (10 minutes of Treat
// Wounds at a DC: 15, 20, 30 or 40, rolled here), "session" (a new game
// session: a Hero Point back, up to 1 if the sheet has none).
func TakeRest(c *Character, r *Rules, kind string, dc int, seed int64) ([]string, error) {
	s := Compute(c, r)
	rng := rand.New(rand.NewSource(seed))
	out := []string{}
	switch kind {
	case "long", "night":
		heal := max(s.Attrs["con"], 1) * c.Level
		before := c.Damage
		c.Damage = max(c.Damage-heal, 0)
		out = append(out, fmt.Sprintf("Regained %d Hit Points.", before-c.Damage))
		if len(c.SlotsUsed) > 0 || c.FocusSpent > 0 {
			out = append(out, "Spell slots and Focus Points are back.")
		}
		c.SlotsUsed, c.FocusSpent = map[int]int{}, 0
		conds := []string{}
		for _, x := range c.Conditions {
			f := strings.Fields(strings.ToLower(x))
			if len(f) == 0 {
				continue
			}
			switch f[0] {
			case "fatigued":
				out = append(out, "No longer fatigued.")
				continue
			case "drained":
				if n := valued([]string{x}, "drained") - 1; n > 0 {
					conds = append(conds, fmt.Sprintf("drained %d", n))
					out = append(out, fmt.Sprintf("Drained %d.", n))
				} else {
					out = append(out, "No longer drained.")
				}
				continue
			}
			conds = append(conds, x)
		}
		c.Conditions = conds
		if c.Doomed > 0 {
			c.Doomed--
			out = append(out, fmt.Sprintf("Doomed %d.", c.Doomed))
		}
		if c.Damage == 0 && c.Wounded > 0 {
			c.Wounded = 0
			out = append(out, "Wounded is gone.")
		}
	case "refocus":
		if c.FocusSpent == 0 {
			return nil, fmt.Errorf("the focus pool is full")
		}
		c.FocusSpent--
		out = append(out, "One Focus Point back.")
	case "treat":
		if dc == 0 {
			dc = 15
		}
		bonus := map[int]int{15: 0, 20: 10, 30: 30, 40: 50}
		extra, ok := bonus[dc]
		if !ok {
			return nil, fmt.Errorf("Treat Wounds is DC 15, 20, 30 or 40")
		}
		need := map[int]int{15: Trained, 20: Expert, 30: Master, 40: Legendary}[dc]
		med := s.Skill("medicine")
		if med.Rank < need {
			return nil, fmt.Errorf("DC %d needs %s in Medicine", dc, RankNames[need])
		}
		nat := rng.Intn(20) + 1
		total := nat + med.Bonus
		deg := Degree(total, nat, dc)
		roll := func(n int) int {
			t := 0
			for i := 0; i < n; i++ {
				t += rng.Intn(8) + 1
			}
			return t
		}
		out = append(out, fmt.Sprintf("Medicine %d (d20 %d %s): %s.", total, nat, signed(med.Bonus), DegreeNames[deg]))
		switch deg {
		case 3:
			h := roll(4) + extra
			c.Damage = max(c.Damage-h, 0)
			c.Wounded = 0
			out = append(out, fmt.Sprintf("Healed %d Hit Points; no longer wounded.", h))
		case 2:
			h := roll(2) + extra
			c.Damage = max(c.Damage-h, 0)
			c.Wounded = 0
			out = append(out, fmt.Sprintf("Healed %d Hit Points; no longer wounded.", h))
		case 0:
			d := roll(1)
			c.Damage = min(c.Damage+d, s.HPMax)
			out = append(out, fmt.Sprintf("Took %d damage.", d))
		}
		out = append(out, "Immune to Treat Wounds for an hour.")
	case "session":
		if c.HeroPoints < 1 {
			c.HeroPoints = 1
		}
		out = append(out, fmt.Sprintf("Hero Points: %d.", c.HeroPoints))
	default:
		return nil, fmt.Errorf("no rest called %q (long, refocus, treat, session)", kind)
	}
	return out, nil
}
