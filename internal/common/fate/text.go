package fate

import (
	"fmt"
	"strings"
)

// Terminal draws a sheet for a terminal, in colour when asked.
func Terminal(s *Sheet, colour bool) string {
	c := func(code string) string {
		if colour {
			return code
		}
		return ""
	}
	bold, dim, blue, red, gold, reset := c("\033[1m"), c("\033[2m"), c("\033[38;5;68m"), c("\033[38;5;167m"), c("\033[38;5;179m"), c("\033[0m")
	var b strings.Builder
	fmt.Fprintf(&b, "%s%s%s%s  %sFate Core%s\n", bold, blue, s.Name, reset, dim, reset)
	fmt.Fprintf(&b, "  %sHigh concept%s %s\n", bold, reset, s.HighConcept)
	fmt.Fprintf(&b, "  %sTrouble%s      %s\n", bold, reset, s.Trouble)
	for _, a := range s.Aspects {
		fmt.Fprintf(&b, "  %sAspect%s       %s\n", dim, reset, a)
	}
	b.WriteString("\n")
	for _, t := range s.Pyramid {
		if len(t.Skills) == 0 {
			continue
		}
		fmt.Fprintf(&b, "  %s%-16s%s %s\n", blue, t.Label, reset, strings.Join(t.Skills, ", "))
	}
	b.WriteString("\n")
	for _, st := range s.Stunts {
		fmt.Fprintf(&b, "  %s%s.%s %s\n", bold, strings.TrimSuffix(st.Name, "."), reset, st.Text)
	}
	b.WriteString("\n")
	boxes := func(l []Box) string {
		out := []string{}
		for _, x := range l {
			if x.Marked {
				out = append(out, fmt.Sprintf("%s[%d]%s", red, x.Value, reset))
			} else {
				out = append(out, fmt.Sprintf("[%d]", x.Value))
			}
		}
		return strings.Join(out, " ")
	}
	fmt.Fprintf(&b, "  Physical %s   Mental %s\n", boxes(s.Stress), boxes(s.Mental))
	for _, sl := range s.Consequences {
		if sl.Id == "extreme" && sl.Text == "" {
			continue
		}
		text := sl.Text
		if text == "" {
			text = dim + "—" + reset
		} else {
			text = red + text + reset
			if sl.Recovering {
				text += " *"
			}
		}
		fmt.Fprintf(&b, "  %-17s %d  %s\n", sl.Name, sl.Shifts, text)
	}
	fmt.Fprintf(&b, "\n  Refresh %s%d%s   Fate points %s%d%s", gold, s.Refresh, reset, gold, s.FatePoints, reset)
	if s.SkillPoints > 0 {
		fmt.Fprintf(&b, "   Skill points banked %d", s.SkillPoints)
	}
	b.WriteString("\n")
	for _, p := range s.Problems {
		fmt.Fprintf(&b, "  %s! %s%s\n", red, p, reset)
	}
	return b.String()
}
