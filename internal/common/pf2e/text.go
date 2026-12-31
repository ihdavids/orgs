package pf2e

import (
	"fmt"
	"strings"
)

// Terminal draws a sheet for a terminal in the Player Core sheet's order:
// who, attributes, defenses, skills, strikes, spells, feats. colour adds
// ANSI colour.
func Terminal(s *Sheet, colour bool) string {
	c := func(code string) string {
		if colour {
			return code
		}
		return ""
	}
	bold, dim, gold, red, reset := c("\033[1m"), c("\033[2m"), c("\033[38;5;179m"), c("\033[38;5;167m"), c("\033[0m")
	var b strings.Builder
	who := strings.TrimSpace(s.Heritage)
	if !strings.Contains(who, s.Ancestry) {
		who = strings.TrimSpace(who + " " + s.Ancestry)
	}
	fmt.Fprintf(&b, "%s%s%s%s  %s%s%s\n", bold, gold, s.Name, reset, dim, who, reset)
	line := fmt.Sprintf("%s %d", s.Class, s.Level)
	if s.Subclass != "" {
		line += " · " + s.Subclass
	}
	if s.Background != "" {
		line += " · " + s.Background
	}
	if s.Deity != "" {
		line += " · " + s.Deity
	}
	fmt.Fprintf(&b, "%s\n\n", line)

	for _, a := range Attrs {
		key := " "
		if a == s.KeyAttr {
			key = "★"
		}
		fmt.Fprintf(&b, "%s%-9s%s", bold, fmt.Sprintf("%s %s%s", strings.ToUpper(a), signed(s.Attrs[a]), key), reset)
	}
	b.WriteString("\n\n")

	hp := fmt.Sprintf("%d/%d", s.HP, s.HPMax)
	if s.TempHP > 0 {
		hp += fmt.Sprintf(" (+%d temp)", s.TempHP)
	}
	fmt.Fprintf(&b, "  %sAC %d%s   HP %s%s%s   Speed %d ft   Class DC %d   Perception %s\n", bold, s.AC.Bonus, reset, red, hp, reset, s.Speed, s.ClassDC.Bonus, signed(s.Perception.Bonus))
	saves := []string{}
	for _, sv := range s.Saves {
		saves = append(saves, fmt.Sprintf("%s %s %s", sv.Name, signed(sv.Bonus), rankLetter(sv.Rank)))
	}
	fmt.Fprintf(&b, "  %s\n", strings.Join(saves, " · "))
	if s.Dying > 0 || s.Wounded > 0 || s.Doomed > 0 {
		fmt.Fprintf(&b, "  %sDying %d/%d · Wounded %d · Doomed %d%s\n", red, s.Dying, s.DyingMax, s.Wounded, s.Doomed, reset)
	}
	fmt.Fprintf(&b, "  Hero Points %s%s%s%s\n", gold, strings.Repeat("◆", s.Hero), reset, strings.Repeat("◇", max(3-s.Hero, 0)))
	if len(s.Conditions) > 0 {
		fmt.Fprintf(&b, "  %sConditions: %s%s\n", red, strings.Join(s.Conditions, ", "), reset)
	}
	b.WriteString("\n")

	fmt.Fprintf(&b, "%sSkills%s\n", bold, reset)
	col := 0
	for _, sk := range append(append([]Stat{}, s.Skills...), s.Lore...) {
		name := sk.Name
		mark := rankLetter(sk.Rank)
		txt := fmt.Sprintf("%-15s %s %3s", short(name, 15), mark, signed(sk.Bonus))
		if sk.Rank == 0 {
			txt = dim + txt + reset
		}
		b.WriteString("  " + txt)
		col++
		if col%3 == 0 {
			b.WriteString("\n")
		}
	}
	if col%3 != 0 {
		b.WriteString("\n")
	}
	b.WriteString("\n")

	fmt.Fprintf(&b, "%sStrikes%s\n", bold, reset)
	for _, st := range s.Strikes {
		fmt.Fprintf(&b, "  %-22s %s %s/%s/%s%s  %s %s  %s%s%s\n", short(st.Name, 22), bold, signed(st.Attack), signed(st.MAP[0]), signed(st.MAP[1]), reset,
			st.Damage, st.Type, dim, strings.Join(st.Traits, ", "), reset)
	}
	b.WriteString("\n")

	if cs := s.Casting; cs != nil {
		if cs.Tradition == "focus" {
			fmt.Fprintf(&b, "%sFocus%s  attack %s · DC %d · Focus Points %s\n\n", bold, reset, signed(cs.Attack), cs.DC, pips(cs.FocusMax-cs.FocusSpent, cs.FocusMax))
		} else {
			fmt.Fprintf(&b, "%s%s spells%s (%s) · attack %s · DC %d", bold, title(cs.Tradition), reset, cs.Kind, signed(cs.Attack), cs.DC)
			if cs.FocusMax > 0 {
				fmt.Fprintf(&b, " · Focus %s", pips(cs.FocusMax-cs.FocusSpent, cs.FocusMax))
			}
			b.WriteString("\n  Slots ")
			for k := 1; k <= cs.MaxRank; k++ {
				fmt.Fprintf(&b, " %d:%s", k, pips(cs.Slots[k]-cs.Used[k], cs.Slots[k]))
			}
			b.WriteString("\n")
			byRank := map[int][]string{}
			for _, sp := range cs.Known {
				byRank[sp.Rank] = append(byRank[sp.Rank], sp.Name)
			}
			for k := 0; k <= 10; k++ {
				if len(byRank[k]) == 0 {
					continue
				}
				label := "Cantrips"
				if k > 0 {
					label = fmt.Sprintf("Rank %d", k)
				}
				fmt.Fprintf(&b, "  %s%-8s%s %s\n", dim, label, reset, strings.Join(byRank[k], ", "))
			}
			if cs.WholeList {
				fmt.Fprintf(&b, "  %sPrepares from the whole %s list.%s\n", dim, cs.Tradition, reset)
			}
			b.WriteString("\n")
		}
	}

	if len(s.Feats) > 0 {
		fmt.Fprintf(&b, "%sFeats%s\n", bold, reset)
		for _, f := range s.Feats {
			fmt.Fprintf(&b, "  %2d %-28s %s%s%s\n", f.Level, f.Name, dim, f.From, reset)
		}
		b.WriteString("\n")
	}
	if len(s.Features) > 0 {
		names := []string{}
		for _, f := range s.Features {
			names = append(names, f.Name)
		}
		fmt.Fprintf(&b, "%sFeatures%s  %s\n", bold, reset, strings.Join(names, " · "))
	}
	fmt.Fprintf(&b, "\n%sBulk %.1f/%d · %s · %s%s\n", dim, s.Bulk, s.BulkLimit, s.Coins.String(), strings.Join(s.Languages, ", "), reset)
	for _, p := range s.Problems {
		fmt.Fprintf(&b, "%s! %s%s\n", red, p, reset)
	}
	return b.String()
}

func pips(have, of int) string {
	return strings.Repeat("●", max(have, 0)) + strings.Repeat("○", max(of-have, 0))
}
