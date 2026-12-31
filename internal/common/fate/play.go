package fate

import (
	"fmt"
	"strconv"
	"strings"
)

// The moves of play a sheet's state takes (POST /ttrpg/sheet/state with
// rest): the ends of a conflict, scene, session and scenario, a recovery
// action begun, a hit taken, a concession.

// RestKinds are the rests, in the order a sheet offers them.
var RestKinds = []string{"scene", "session", "scenario"}

// RestNames say what each one is.
var RestNames = map[string]string{
	"scene":    "End of a scene: stress clears; a recovering mild consequence goes.",
	"session":  "End of a session: fate points up to refresh; a recovering moderate consequence goes.",
	"scenario": "End of a scenario: fate points reset to refresh; a recovering severe consequence goes.",
}

// TakeRest applies the end of a scene, session or scenario. Each later one
// includes the earlier ones (a session ends with a scene). It answers what
// changed, in words.
func TakeRest(c *Character, kind string) ([]string, error) {
	order := map[string]int{"scene": 1, "conflict": 1, "session": 2, "scenario": 3}
	k, ok := order[strings.ToLower(kind)]
	if !ok {
		return nil, fmt.Errorf("no rest called %q (scene, session or scenario)", kind)
	}
	out := []string{}
	if len(c.Stress) > 0 || len(c.Mental) > 0 {
		out = append(out, "Stress cleared.")
	}
	c.Stress, c.Mental = nil, nil
	clear := map[string]int{"mild": 1, "mild-physical": 1, "mild-mental": 1, "moderate": 2, "severe": 3}
	kept := []Consequence{}
	for _, q := range c.Consequences {
		if q.Recovering && clear[q.Slot] > 0 && clear[q.Slot] <= k {
			out = append(out, fmt.Sprintf("%s consequence %q healed.", title(q.Slot), q.Text))
			continue
		}
		kept = append(kept, q)
	}
	c.Consequences = kept
	switch k {
	case 2:
		if c.FatePoints < c.Refresh {
			out = append(out, fmt.Sprintf("Fate points %d to %d.", c.FatePoints, c.Refresh))
			c.FatePoints = c.Refresh
		}
	case 3:
		if c.FatePoints != c.Refresh {
			out = append(out, fmt.Sprintf("Fate points %d to %d.", c.FatePoints, c.Refresh))
		}
		c.FatePoints = c.Refresh
	}
	if len(out) == 0 {
		out = append(out, "Nothing to clear.")
	}
	return out, nil
}

// Recover marks a consequence as recovering (the recovery action
// succeeded), renaming it when a new name is given.
func Recover(c *Character, slot, rename string) error {
	for i := range c.Consequences {
		if c.Consequences[i].Slot == slot {
			if slot == "extreme" {
				return fmt.Errorf("an extreme consequence has no recovery: it stays until the next major milestone")
			}
			c.Consequences[i].Recovering = true
			if strings.TrimSpace(rename) != "" {
				c.Consequences[i].Text = strings.TrimSpace(rename)
			}
			return nil
		}
	}
	return fmt.Errorf("no %s consequence to recover from", slot)
}

// Hit takes a hit on a track the way PlanHit suggests (or as plan says, when
// one is given), naming the consequences from names in order. It answers the
// plan used.
func Hit(c *Character, r *Rules, track string, shifts int, names []string) (Plan, error) {
	if track != "mental" {
		track = "physical"
	}
	s := Compute(c, r)
	boxes := s.Stress
	if track == "mental" {
		boxes = s.Mental
	}
	free := []int{}
	for _, b := range boxes {
		if !b.Marked {
			free = append(free, b.Value)
		}
	}
	slots := []string{}
	for _, sl := range s.Consequences {
		if sl.Text == "" && (sl.Track == "" || sl.Track == track) {
			slots = append(slots, sl.Id)
		}
	}
	p := PlanHit(shifts, free, slots)
	if p.TakenOut {
		return p, nil
	}
	if p.Box > 0 {
		if track == "mental" {
			c.Mental = append(c.Mental, p.Box)
		} else {
			c.Stress = append(c.Stress, p.Box)
		}
	}
	for i, sl := range p.Consequences {
		name := ""
		if i < len(names) {
			name = strings.TrimSpace(names[i])
		}
		if name == "" {
			name = "Hurt (" + sl + ")"
		}
		c.Consequences = append(c.Consequences, Consequence{Slot: sl, Text: name})
	}
	return p, nil
}

// Concede gives the fate points for conceding: one, and one more for each
// consequence taken in the conflict.
func Concede(c *Character, consequences int) string {
	n := 1 + max(consequences, 0)
	c.FatePoints += n
	return fmt.Sprintf("Conceded: %d fate point%s (now %d).", n, plural(n), c.FatePoints)
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

func title(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// Move applies one of the state endpoint's moves by name, with its words.
// Moves: scene, session, scenario (rests), recover (slot, name), hit (track,
// shifts, names), concede (consequences), spend and gain (points).
func Move(c *Character, r *Rules, kind string, args map[string]string) (string, error) {
	switch strings.ToLower(kind) {
	case "scene", "conflict", "session", "scenario":
		res, err := TakeRest(c, kind)
		return strings.Join(res, " "), err
	case "recover":
		if err := Recover(c, args["slot"], args["name"]); err != nil {
			return "", err
		}
		return fmt.Sprintf("Recovery begun on the %s consequence.", args["slot"]), nil
	case "hit":
		n, err := strconv.Atoi(args["shifts"])
		if err != nil || n < 1 {
			return "", fmt.Errorf("a hit needs shifts (a number above 0)")
		}
		p, err := Hit(c, r, args["track"], n, list(args["names"], ";"))
		if err != nil {
			return "", err
		}
		if p.TakenOut {
			return fmt.Sprintf("A %d-shift hit is more than this sheet can take: taken out (or concede before the roll).", n), nil
		}
		words := []string{}
		if p.Box > 0 {
			words = append(words, fmt.Sprintf("the %d-point box", p.Box))
		}
		for _, sl := range p.Consequences {
			words = append(words, "a "+sl+" consequence")
		}
		return fmt.Sprintf("%d shifts taken with %s.", n, strings.Join(words, " and ")), nil
	case "concede":
		return Concede(c, atoi(args["consequences"])), nil
	case "spend":
		if c.FatePoints < 1 {
			return "", fmt.Errorf("no fate points to spend")
		}
		c.FatePoints--
		return fmt.Sprintf("Fate point spent (%d left).", c.FatePoints), nil
	case "gain", "compel":
		c.FatePoints++
		return fmt.Sprintf("Fate point gained (%d now).", c.FatePoints), nil
	}
	return "", fmt.Errorf("no move called %q (scene, session, scenario, recover, hit, concede, spend, gain)", kind)
}
