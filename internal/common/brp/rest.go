package brp

import (
	"fmt"
	"math/rand"
	"sort"
	"strings"
)

// RestKinds are the ways a BRP character gets better, as the sheet offers
// them. Our reading of the percentile rules:
//
//	firstaid - a First Aid roll succeeded on fresh wounds: 1d3 back
//	           (Medicine is the same, and more with a special or critical
//	           success; the table decides that: send the amount through Set)
//	week     - a week of natural healing: 1d3 back
//	night    - a night's sleep: power points full
//	session  - the end of a session: an experience roll for every ticked skill
var RestKinds = []string{"firstaid", "week", "night", "session"}

// Improvement is how a skill that passes its experience roll goes up.
const (
	ImproveRoll = "d6" // 1d6 points
	ImproveFlat = "3"  // a flat 3 points
)

// TakeRest applies a rest to a character, rolling with seed; the answer is
// what happened, in words.
func TakeRest(c *Character, r *Rules, kind string, seed int64, how string) ([]string, error) {
	rng := rand.New(rand.NewSource(seed))
	d := func(n int) int { return rng.Intn(n) + 1 }
	switch kind {
	case "firstaid":
		n := d(3)
		healed := min(n, c.Damage)
		c.Damage -= healed
		return []string{fmt.Sprintf("First aid: %d hit point%s back (rolled %d).", healed, plural(healed), n)}, nil
	case "week":
		n := d(3)
		healed := min(n, c.Damage)
		c.Damage -= healed
		out := []string{fmt.Sprintf("A week's rest: %d hit point%s back (rolled %d).", healed, plural(healed), n)}
		if c.Damage == 0 && len(c.MajorWounds) > 0 {
			out = append(out, "The hit points are back; a major wound's lasting effects stay until the table says otherwise.")
		}
		return out, nil
	case "night":
		back := c.PPSpent
		c.PPSpent = 0
		return []string{fmt.Sprintf("A night's sleep: %d power point%s back.", back, plural(back))}, nil
	case "session":
		gained, err := Experience(c, r, rng, how)
		return gained, err
	}
	return nil, fmt.Errorf("no rest called %q (%s)", kind, strings.Join(RestKinds, ", "))
}

// Experience rolls for every ticked skill: a d100 over the skill (or 96 and
// up, so a skill past 95 can still learn) raises it by 1d6 (how "d6") or by
// 3 (how "3"). The ticks are cleared either way.
func Experience(c *Character, r *Rules, rng *rand.Rand, how string) ([]string, error) {
	if len(c.Checks) == 0 {
		return nil, fmt.Errorf("%s has no skills ticked: tick a skill when it succeeds in play", c.Name)
	}
	if c.Skills == nil {
		c.Skills = map[string]int{}
	}
	checks := append([]string{}, c.Checks...)
	sort.Strings(checks)
	out := []string{}
	for _, id := range checks {
		id = Slug(id)
		cur := c.Skill(r, id)
		roll := rng.Intn(100) + 1
		name := r.SkillName(id)
		if roll > cur || roll >= 96 {
			up := 3
			if how != ImproveFlat {
				up = rng.Intn(6) + 1
			}
			c.Skills[id] = cur + up
			out = append(out, fmt.Sprintf("%s %d%% → %d%% (rolled %d)", name, cur, cur+up, roll))
		} else {
			out = append(out, fmt.Sprintf("%s stays %d%% (rolled %d)", name, cur, roll))
		}
	}
	c.Checks = nil
	c.Sessions++
	return out, nil
}

// Hurt takes damage off a character after armor; a blow of the major wound
// size or more is noted. The answer says what happened.
func Hurt(c *Character, r *Rules, damage, armor int, wound string) string {
	taken := max(0, damage-armor)
	hp := HitPoints(c.Chars["con"], c.Chars["siz"])
	c.Damage += taken
	msg := fmt.Sprintf("%d damage, %d through armor.", damage, taken)
	if taken >= MajorWound(hp) {
		if wound == "" {
			wound = "major wound"
		}
		c.MajorWounds = append(c.MajorWounds, wound)
		msg += " A major wound."
	}
	if hp-c.Damage <= 0 {
		msg += " Dying."
	}
	return msg
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

func sortStrings(l []string) { sort.Strings(l) }
