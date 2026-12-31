package bitd

import (
	"fmt"
	"strings"
)

// Terminal draws a scoundrel's sheet for a terminal; colour adds ANSI.
func Terminal(s *Sheet, colour bool) string {
	c := func(code string) string {
		if colour {
			return code
		}
		return ""
	}
	bold, dim, ink, red, gold, reset := c("\033[1m"), c("\033[2m"), c("\033[38;5;140m"), c("\033[38;5;167m"), c("\033[38;5;179m"), c("\033[0m")
	var b strings.Builder
	ch := s.Character
	name := s.Name
	if ch.Alias != "" {
		name += " \"" + ch.Alias + "\""
	}
	fmt.Fprintf(&b, "%s%s%s%s  %s%s%s\n", bold, ink, name, reset, dim, strings.Join(nonEmpty(s.PlaybookName, s.Heritage, s.Background), " · "), reset)
	if s.XpTrigger != "" {
		fmt.Fprintf(&b, "%sXP: %s%s\n", dim, s.XpTrigger, reset)
	}
	b.WriteString("\n")
	for _, a := range s.Attributes {
		fmt.Fprintf(&b, "  %s%-8s%s %d  %sxp %s%s\n", bold, a.Name, reset, a.Rating, dim, dots(a.Xp, a.XpMax), reset)
		for _, ac := range a.Actions {
			fmt.Fprintf(&b, "    %-9s %s%s%s\n", ac.Name, ink, dots(ac.Dots, 4), reset)
		}
	}
	fmt.Fprintf(&b, "  %sPlaybook%s    %sxp %s%s\n\n", bold, reset, dim, dots(s.Playbook.Xp, s.Playbook.XpMax), reset)
	fmt.Fprintf(&b, "  Stress %s%s%s  %d/%d", red, dots(s.Stress, s.StressMax), reset, s.Stress, s.StressMax)
	if len(s.Trauma) > 0 {
		ts := []string{}
		for _, t := range s.Trauma {
			ts = append(ts, t.Name)
		}
		fmt.Fprintf(&b, "   Trauma %s%s%s", red, strings.Join(ts, ", "), reset)
	}
	b.WriteString("\n")
	for _, h := range s.Harm {
		if len(h.Harm) > 0 {
			fmt.Fprintf(&b, "  Harm %d (%s): %s\n", h.Level, h.Penalty, strings.Join(h.Harm, ", "))
		}
	}
	fmt.Fprintf(&b, "  Healing %s   Coin %s%d%s   Stash %d\n", dots(s.Healing, s.HealingMax), gold, s.Coin, reset, s.Stash)
	if s.Load > 0 {
		fmt.Fprintf(&b, "  Load %d (%s), carrying %d\n", s.Load, LoadWord(s.Load, ch.HasAbility("mule")), s.LoadUsed)
	}
	b.WriteString("\n" + bold + "Special abilities" + reset + "\n")
	for _, a := range s.Abilities {
		if a.Have {
			fmt.Fprintf(&b, "  %s%s%s: %s\n", bold, a.Name, reset, a.Text)
		}
	}
	friends := []string{}
	for _, f := range s.Friends {
		switch f.Mark {
		case "friend":
			friends = append(friends, "▲ "+f.Name)
		case "rival":
			friends = append(friends, "▼ "+f.Name)
		}
	}
	if len(friends) > 0 {
		fmt.Fprintf(&b, "\n%s\n", strings.Join(friends, "   "))
	}
	if s.Vice != "" {
		v := s.Vice
		if ch.Purveyor != "" {
			v += " (" + ch.Purveyor + ")"
		}
		fmt.Fprintf(&b, "Vice: %s\n", v)
	}
	return b.String()
}

// CrewTerminal draws a crew sheet for a terminal.
func CrewTerminal(s *CrewSheet, colour bool) string {
	c := func(code string) string {
		if colour {
			return code
		}
		return ""
	}
	bold, dim, ink, red, gold, reset := c("\033[1m"), c("\033[2m"), c("\033[38;5;140m"), c("\033[38;5;167m"), c("\033[38;5;179m"), c("\033[0m")
	var b strings.Builder
	fmt.Fprintf(&b, "%s%s%s%s  %s%s, Tier %d, %s hold%s\n", bold, ink, s.Name, reset, dim, s.KindName, s.Tier, s.Hold, reset)
	if s.XpTrigger != "" {
		fmt.Fprintf(&b, "%sXP: %s%s\n", dim, s.XpTrigger, reset)
	}
	fmt.Fprintf(&b, "\n  Rep %s %d/%d   Heat %s%s%s %d   Wanted %d   Coin %s%d%s/%d   Crew xp %s\n",
		dots(s.Rep, s.RepMax), s.Rep, s.RepMax, red, dots(s.Heat, s.HeatMax), reset, s.Heat, s.Wanted, gold, s.Coin, reset, s.Vault, dots(s.Xp, s.XpMax))
	b.WriteString("\n" + bold + "Crew abilities" + reset + "\n")
	for _, a := range s.Abilities {
		if a.Have {
			fmt.Fprintf(&b, "  %s%s%s: %s\n", bold, a.Name, reset, a.Text)
		}
	}
	b.WriteString("\n" + bold + "Upgrades" + reset + "\n")
	for _, u := range s.Upgrades {
		if u.Have > 0 {
			fmt.Fprintf(&b, "  %s %s\n", dots(u.Have, u.Boxes), u.Name)
		}
	}
	if len(s.Claims) > 0 {
		b.WriteString("\n" + bold + "Claims" + reset + "\n")
		for _, cl := range s.Claims {
			fmt.Fprintf(&b, "  %s: %s\n", cl.Name, cl.Text)
		}
	}
	if len(s.Cohorts) > 0 {
		b.WriteString("\n" + bold + "Cohorts" + reset + "\n")
		for _, co := range s.Cohorts {
			fmt.Fprintf(&b, "  %s %s, quality %d, scale %d %s\n", co.Kind, co.Type, co.Quality, co.Scale, co.HarmText)
		}
	}
	return b.String()
}

// NPCText is a person for a terminal.
func NPCText(n NPC) string {
	name := n.Name
	if n.Alias != "" {
		name += " \"" + n.Alias + "\""
	}
	out := fmt.Sprintf("%s, %s (quality %d)\n  %s; %s. Wants %s.", name, n.Role, n.Quality, n.Look, n.Trait, n.Wants)
	if n.Faction != "" {
		out += "\n  With " + n.Faction + "."
	}
	return out + "\n"
}

// ThreatText is a threat for a terminal.
func ThreatText(t Threat) string {
	out := fmt.Sprintf("%s (%s): Tier %d, quality %d, scale %d (%s)\n  Deals %s. A %d-segment clock to defeat.\n",
		t.Name, t.Kind, t.Tier, t.Quality, t.Scale, t.Size, t.Harm, t.Clock)
	for _, n := range t.Notes {
		out += "  - " + n + "\n"
	}
	return out
}

func nonEmpty(s ...string) []string {
	out := []string{}
	for _, x := range s {
		if strings.TrimSpace(x) != "" {
			out = append(out, x)
		}
	}
	return out
}
