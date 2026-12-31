package cosmere

import (
	"fmt"
	"strings"
)

// Terminal draws a sheet for a terminal in the printed sheet's order: who,
// attributes and defenses, resources, skills, weapons, talents, expertises,
// story. colour adds ANSI colour.
func Terminal(s *Sheet, colour bool) string {
	c := func(code string) string {
		if colour {
			return code
		}
		return ""
	}
	bold, dim, teal, red, gold, reset := c("\033[1m"), c("\033[2m"), c("\033[38;5;37m"), c("\033[38;5;167m"), c("\033[38;5;179m"), c("\033[0m")
	var b strings.Builder
	paths := []string{}
	for _, p := range s.Paths {
		paths = append(paths, p.Name)
	}
	fmt.Fprintf(&b, "%s%s%s%s  %s%s · %s%s\n", bold, teal, s.Name, reset, dim, s.Ancestry, s.SettingName, reset)
	line := fmt.Sprintf("%s · level %d · tier %d", strings.Join(paths, " / "), s.Level, s.Tier)
	if s.PowerName != "" {
		line += " · " + s.PowerName
	}
	fmt.Fprintf(&b, "%s\n\n", line)

	for _, d := range Defenses {
		fmt.Fprintf(&b, "  %s%-9s%s %s%-3d%s %s %d  %s %d\n", bold, d.Name, reset, teal, s.Defenses[d.Id], reset,
			strings.ToUpper(d.A), s.Attrs[d.A], strings.ToUpper(d.B), s.Attrs[d.B])
	}
	b.WriteString("\n")
	fmt.Fprintf(&b, "  Health %s%d/%d%s   Focus %s%d/%d%s", red, s.Health.Current, s.Health.Max, reset, gold, s.Focus.Current, s.Focus.Max, reset)
	if s.Investiture != nil {
		fmt.Fprintf(&b, "   Investiture %s%d/%d%s", teal, s.Investiture.Current, s.Investiture.Max, reset)
	}
	fmt.Fprintf(&b, "   Deflect %d\n", s.Deflect)
	fmt.Fprintf(&b, "  %sMovement %d ft · Recovery %s · Senses %s · Lift %d lb%s\n", dim, s.Movement, s.Recovery, s.Senses, s.Lifting, reset)
	if len(s.Conditions) > 0 {
		fmt.Fprintf(&b, "  %sConditions: %s%s\n", red, strings.Join(s.Conditions, ", "), reset)
	}
	if len(s.Injuries) > 0 {
		fmt.Fprintf(&b, "  %sInjuries: %s%s\n", red, strings.Join(s.Injuries, "; "), reset)
	}
	b.WriteString("\n")

	// Skills in three columns by kind.
	cols := map[string][]string{}
	for _, sk := range s.Skills {
		k := sk.Kind
		if sk.Power {
			k = "power"
		}
		pip := strings.Repeat("●", sk.Rank) + strings.Repeat("○", max(0, 5-sk.Rank))
		cols[k] = append(cols[k], fmt.Sprintf("%-16s %3s %s", sk.Name, signed(sk.Mod), pip))
	}
	for _, k := range []string{"physical", "cognitive", "spiritual", "power"} {
		if len(cols[k]) == 0 {
			continue
		}
		fmt.Fprintf(&b, "  %s%s%s\n", bold, strings.ToUpper(k[:1])+k[1:], reset)
		for _, l := range cols[k] {
			fmt.Fprintf(&b, "    %s\n", l)
		}
	}
	b.WriteString("\n")

	fmt.Fprintf(&b, "  %sWeapons%s\n", bold, reset)
	for _, w := range s.Weapons {
		if w.Hit == "" {
			fmt.Fprintf(&b, "    %s\n", w.Name)
			continue
		}
		extra := ""
		if w.Range != "" && w.Range != "melee" {
			extra = " · " + w.Range
		}
		if len(w.Traits) > 0 {
			extra += " · " + strings.Join(w.Traits, ", ")
		}
		fmt.Fprintf(&b, "    %-14s %s vs. Physical  hit %s, graze %s%s%s%s\n", w.Name, signed(w.Mod), w.Hit, w.Graze, dim, extra, reset)
	}
	b.WriteString("\n")
	fmt.Fprintf(&b, "  %sTalents%s\n", bold, reset)
	for _, t := range s.Talents {
		head := t.Name
		if a := strings.TrimSuffix(activationWords(t.Activation), "."); a != "" {
			head += " (" + strings.ToLower(a)
			if t.Cost != "" {
				head += ", " + t.Cost
			}
			head += ")"
		}
		fmt.Fprintf(&b, "    %s%s%s\n", gold, head, reset)
		if t.Text != "" {
			fmt.Fprintf(&b, "      %s%s%s\n", dim, wrap(t.Text, 76, "      "), reset)
		}
	}
	if len(s.Expertises) > 0 {
		names := []string{}
		for _, e := range s.Expertises {
			names = append(names, e.Name)
		}
		fmt.Fprintf(&b, "\n  %sExpertises%s %s\n", bold, reset, strings.Join(names, ", "))
	}
	if s.Purpose != "" || s.Obstacle != "" || len(s.Goals) > 0 {
		b.WriteString("\n")
		if s.Purpose != "" {
			fmt.Fprintf(&b, "  %sPurpose%s %s\n", bold, reset, s.Purpose)
		}
		if s.Obstacle != "" {
			fmt.Fprintf(&b, "  %sObstacle%s %s\n", bold, reset, s.Obstacle)
		}
		for _, g := range s.Goals {
			fmt.Fprintf(&b, "  %sGoal%s %s\n", bold, reset, g)
		}
	}
	fmt.Fprintf(&b, "\n  %s%s · %s%s\n", dim, s.Money, s.Armor, reset)
	for _, u := range s.Unspent {
		fmt.Fprintf(&b, "  %s! %s%s\n", red, u, reset)
	}
	return b.String()
}

// AdversaryText draws a stat block for a terminal.
func AdversaryText(a *Adversary, colour bool) string {
	c := func(code string) string {
		if colour {
			return code
		}
		return ""
	}
	bold, dim, teal, reset := c("\033[1m"), c("\033[2m"), c("\033[38;5;37m"), c("\033[0m")
	var b strings.Builder
	fmt.Fprintf(&b, "%s%s%s%s  %sTier %d %s – %s %s%s\n", bold, teal, a.Name, reset, dim, a.Tier, title(a.Role), title(a.Size), a.Type, reset)
	if a.Partial {
		fmt.Fprintf(&b, "  %sonly partly printed; uses %s%s\n", dim, a.UsesStatBlock, reset)
	}
	if len(a.Attrs) > 0 {
		parts := []string{}
		for _, at := range Attrs {
			parts = append(parts, fmt.Sprintf("%s %d", strings.ToUpper(at), a.Attrs[at]))
		}
		fmt.Fprintf(&b, "  %s\n", strings.Join(parts, "  "))
	}
	if len(a.Defenses) > 0 {
		fmt.Fprintf(&b, "  Defenses: Physical %d · Cognitive %d · Spiritual %d\n", a.Defenses["physical"], a.Defenses["cognitive"], a.Defenses["spiritual"])
	}
	hr := ""
	if len(a.HealthRange) == 2 {
		hr = fmt.Sprintf(" (%d–%d)", a.HealthRange[0], a.HealthRange[1])
	}
	fmt.Fprintf(&b, "  Health %d%s · Focus %d · Investiture %d · Deflect %d", a.Health, hr, a.Focus, a.Investiture, a.Deflect)
	if a.DeflectSource != "" {
		fmt.Fprintf(&b, " (%s)", a.DeflectSource)
	}
	b.WriteString("\n")
	if a.Movement != "" || a.Senses != "" {
		fmt.Fprintf(&b, "  Movement %s · Senses %s\n", a.Movement, a.Senses)
	}
	if len(a.Skills) > 0 {
		keys := []string{}
		for k := range a.Skills {
			keys = append(keys, k)
		}
		sortStrings(keys)
		parts := []string{}
		for _, k := range keys {
			parts = append(parts, fmt.Sprintf("%s %s", title(strings.ReplaceAll(k, "_", " ")), signed(a.Skills[k])))
		}
		fmt.Fprintf(&b, "  Skills: %s\n", strings.Join(parts, ", "))
	}
	for _, f := range a.Features {
		fmt.Fprintf(&b, "  %s%s.%s %s\n", bold, f.Name, reset, wrap(f.Text, 74, "    "))
	}
	for _, x := range a.Actions {
		cost := x.CostText
		if cost != "" {
			cost = " [" + cost + "]"
		}
		fmt.Fprintf(&b, "  %s%s%s%s", bold, x.Name, cost, reset)
		if x.Attack != nil {
			fmt.Fprintf(&b, " Attack %s", signed(*x.Attack))
		}
		if x.Reach != "" {
			fmt.Fprintf(&b, ", reach %s", strings.TrimSuffix(x.Reach, "."))
		}
		if x.RangeText != "" {
			fmt.Fprintf(&b, ", range %s", strings.TrimSuffix(x.RangeText, "."))
		}
		if x.Graze != "" {
			fmt.Fprintf(&b, ". Graze: %s", x.Graze)
		}
		if x.Hit != "" {
			fmt.Fprintf(&b, ". Hit: %s", x.Hit)
		}
		if x.Text != "" {
			fmt.Fprintf(&b, ". %s", x.Text)
		}
		b.WriteString("\n")
	}
	return b.String()
}

func wrap(s string, width int, indent string) string {
	words := strings.Fields(s)
	var b strings.Builder
	n := 0
	for i, w := range words {
		if n > 0 && n+len(w)+1 > width {
			b.WriteString("\n" + indent)
			n = 0
		} else if i > 0 {
			b.WriteString(" ")
			n++
		}
		b.WriteString(w)
		n += len(w)
	}
	return b.String()
}

func sortStrings(l []string) {
	for i := 1; i < len(l); i++ {
		for j := i; j > 0 && l[j] < l[j-1]; j-- {
			l[j], l[j-1] = l[j-1], l[j]
		}
	}
}
