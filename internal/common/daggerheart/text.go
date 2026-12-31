package daggerheart

import (
	"fmt"
	"strings"
)

// Terminal draws a sheet for a terminal, in the official sheet's order:
// who, traits, defense and tracks, experiences, weapons, features, cards.
// colour adds ANSI colour.
func Terminal(s *Sheet, colour bool) string {
	c := func(code string) string {
		if colour {
			return code
		}
		return ""
	}
	bold, dim, gold, red, reset := c("\033[1m"), c("\033[2m"), c("\033[38;5;179m"), c("\033[38;5;167m"), c("\033[0m")
	var b strings.Builder
	fmt.Fprintf(&b, "%s%s%s%s  %s%s%s\n", bold, gold, s.Name, reset, dim, s.Heritage, reset)
	fmt.Fprintf(&b, "%s · tier %d · %s\n\n", s.ClassLine, s.Tier, strings.Join(s.DomainNames, " & "))

	// Traits in one row, as the sheet's six hexagons.
	for _, t := range TraitOrder {
		mark := " "
		if s.TraitMarked[t] {
			mark = "•"
		}
		fmt.Fprintf(&b, "%s%-10s%s", bold, fmt.Sprintf("%s %+d%s", strings.ToUpper(t[:3]), s.Traits[t], mark), reset)
	}
	b.WriteString("\n\n")

	track := func(name string, marked, max int, full, empty string) {
		fmt.Fprintf(&b, "  %-9s %s%s%s%s  %d/%d\n", name, red, strings.Repeat(full, marked), reset, strings.Repeat(empty, max-marked), max-marked, max)
	}
	fmt.Fprintf(&b, "  %sEvasion %d%s   Armor %d   Thresholds %s1–%d%s │ %s%d–%d%s │ %s%d+%s   Proficiency %d\n",
		bold, s.Evasion, reset, s.ArmorScore, dim, s.Major-1, reset, bold, s.Major, s.Severe-1, reset, bold, s.Severe, reset, s.Proficiency)
	fmt.Fprintf(&b, "  %s                         minor   major   severe%s\n", dim, reset)
	track("HP", s.HPMarked, s.HPMax, "■", "□")
	track("Stress", s.StressMarked, s.StressMax, "■", "□")
	track("Armor", s.ArmorMarked, s.ArmorSlots, "■", "□")
	fmt.Fprintf(&b, "  %-9s %s%s%s%s\n", "Hope", gold, strings.Repeat("◆", s.Hope), reset, strings.Repeat("◇", s.HopeMax-s.Hope))
	if len(s.Conditions) > 0 {
		fmt.Fprintf(&b, "  %sConditions: %s%s\n", red, strings.Join(s.Conditions, ", "), reset)
	}
	b.WriteString("\n")

	if len(s.Experiences) > 0 {
		parts := []string{}
		for _, e := range s.Experiences {
			parts = append(parts, fmt.Sprintf("%s +%d", e.Name, e.Bonus))
		}
		fmt.Fprintf(&b, "%sExperiences%s  %s\n\n", bold, reset, strings.Join(parts, " · "))
	}
	if len(s.Attacks) > 0 {
		fmt.Fprintf(&b, "%sWeapons%s\n", bold, reset)
		for _, a := range s.Attacks {
			tn := TraitNames[a.Trait]
			if tn == "" {
				tn = a.Trait
			}
			fmt.Fprintf(&b, "  %-22s %s %+d · %s · %s", a.Name+slotWord(a.Slot), tn, a.Mod, a.Range, a.Damage)
			if a.Feature != "" {
				fmt.Fprintf(&b, "  %s%s%s", dim, a.Feature, reset)
			}
			b.WriteString("\n")
		}
		if s.ArmorName != "" {
			fmt.Fprintf(&b, "  %-22s %s%s%s\n", s.ArmorName, dim, s.ArmorFeature, reset)
		}
		b.WriteString("\n")
	}
	if len(s.Resources) > 0 {
		fmt.Fprintf(&b, "%sClass%s\n", bold, reset)
		for _, x := range s.Resources {
			v := ""
			switch x.Kind {
			case "die":
				v = fmt.Sprintf("d%d", x.Die)
				if x.Value > 0 {
					v += " (given out this session)"
				}
			case "track":
				v = fmt.Sprintf("d%d", x.Die)
				if x.Value > 0 {
					v += fmt.Sprintf(" showing %d", x.Value)
				}
			case "dice":
				v = fmt.Sprintf("%d of %dd4", len(x.Values), x.Max)
				if len(x.Values) > 0 {
					parts := []string{}
					for _, n := range x.Values {
						parts = append(parts, fmt.Sprint(n))
					}
					v += ": " + strings.Join(parts, " ")
				}
			case "count":
				v = fmt.Sprintf("%d of %d", x.Value, x.Max)
			case "number":
				if x.Value > 0 {
					v = fmt.Sprint(x.Value)
				}
			case "text":
				v = x.Text
			}
			fmt.Fprintf(&b, "  %-18s %s  %s%s%s\n", x.Name, v, dim, x.Note, reset)
		}
		b.WriteString("\n")
	}
	if f := s.Beastform; f != nil {
		fmt.Fprintf(&b, "%sBeastform%s  %s %s(%s)%s  Evasion %d · %s %+d · %s · %s\n", bold, reset, f.Name, dim, f.Examples, reset,
			s.BeastEvasion, TraitNames[f.Trait], s.BeastAttack.Mod, f.Range, s.BeastAttack.Damage)
		for _, x := range f.Features {
			fmt.Fprintf(&b, "  %s%s%s %s\n", bold, x.Name, reset, wrap(x.Text, 72, "    "))
		}
		b.WriteString("\n")
	} else if len(s.Beastforms) > 0 {
		names := []string{}
		for _, f := range s.Beastforms {
			names = append(names, f.Name)
		}
		fmt.Fprintf(&b, "%sBeastforms%s  %s\n\n", bold, reset, wrap(strings.Join(names, ", "), 70, "             "))
	}
	if co := s.Companion; co != nil {
		fmt.Fprintf(&b, "%sCompanion%s  %s%s, %s%s  Evasion %d · %s %s %s · Stress %s%s%s%s\n", bold, reset, bold, nameOr(co.Name, "unnamed"), co.Animal, reset,
			co.Evasion, co.Attack, co.Range, co.Damage, red, strings.Repeat("■", co.StressMarked), reset, strings.Repeat("□", co.StressMax-co.StressMarked))
		parts := []string{}
		for _, e := range co.Experiences {
			parts = append(parts, fmt.Sprintf("%s +%d", e.Name, e.Bonus))
		}
		if len(parts) > 0 {
			fmt.Fprintf(&b, "  %s\n", strings.Join(parts, " · "))
		}
		if len(co.Upgrades) > 0 {
			fmt.Fprintf(&b, "  %s%s%s\n", dim, strings.Join(co.Upgrades, ", "), reset)
		}
		b.WriteString("\n")
	}
	if len(s.Features) > 0 {
		fmt.Fprintf(&b, "%sFeatures%s\n", bold, reset)
		for _, f := range s.Features {
			fmt.Fprintf(&b, "  %s%s%s %s(%s)%s\n", bold, f.Name, reset, dim, f.Source, reset)
			fmt.Fprintf(&b, "    %s\n", wrap(f.Text, 76, "    "))
		}
		b.WriteString("\n")
	}
	if len(s.Loadout)+len(s.VaultCards) > 0 {
		fmt.Fprintf(&b, "%sDomain cards%s\n", bold, reset)
		for _, cd := range s.Loadout {
			fmt.Fprintf(&b, "  %-24s %slevel %d %s %s · recall %d%s\n", cd.Name, dim, cd.Level, cd.DomainName, cd.Type, cd.Recall, reset)
		}
		for _, cd := range s.VaultCards {
			fmt.Fprintf(&b, "  %s%-24s level %d %s %s · vault%s\n", dim, cd.Name, cd.Level, cd.DomainName, cd.Type, reset)
		}
	}
	for _, p := range s.Problems {
		fmt.Fprintf(&b, "%s! %s%s\n", red, p, reset)
	}
	return b.String()
}

// wrap folds text at width, indenting continuation lines.
func wrap(text string, width int, indent string) string {
	out := []string{}
	for _, para := range strings.Split(text, "\n") {
		line := ""
		for _, w := range strings.Fields(para) {
			if len(line)+len(w)+1 > width && line != "" {
				out = append(out, line)
				line = w
				continue
			}
			if line == "" {
				line = w
			} else {
				line += " " + w
			}
		}
		out = append(out, line)
	}
	return strings.Join(out, "\n"+indent)
}
