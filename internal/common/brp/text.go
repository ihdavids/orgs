package brp

import (
	"fmt"
	"strings"
)

// Terminal draws a sheet for a terminal.
func Terminal(s *Sheet, colour bool) string {
	c := func(code string) string {
		if colour {
			return code
		}
		return ""
	}
	bold, dim, acc, red, blue, reset := c("\033[1m"), c("\033[2m"), c("\033[38;5;137m"), c("\033[38;5;167m"), c("\033[38;5;67m"), c("\033[0m")
	var b strings.Builder
	fmt.Fprintf(&b, "%s%s%s%s  %s%s%s\n", bold, acc, s.Name, reset, dim, s.ProfessionName, reset)
	if s.Character.Concept != "" {
		fmt.Fprintf(&b, "%s\n", s.Character.Concept)
	}
	b.WriteString("\n ")
	for _, ch := range s.Chars {
		fmt.Fprintf(&b, " %s%s%s %-3d", bold, strings.ToUpper(ch.Id), reset, ch.Value)
	}
	b.WriteString("\n\n")
	db := s.DamageMod
	if db == "" {
		db = "none"
	}
	fmt.Fprintf(&b, "  HP %s%d/%d%s (major wound %d)   PP %s%d/%d%s   Damage mod %s   Move %d   DEX %d",
		red, s.HP.Current, s.HP.Max, reset, s.MajorWoundAt, blue, s.PP.Current, s.PP.Max, reset, db, s.Move, s.DexRank)
	if s.Armor != "" {
		fmt.Fprintf(&b, "   Armor %s %d", s.Armor, s.ArmorPoints)
	}
	b.WriteString("\n")
	if s.State != "well" {
		fmt.Fprintf(&b, "  %s%s%s", red, s.State, reset)
		if len(s.MajorWounds) > 0 {
			fmt.Fprintf(&b, ": %s", strings.Join(s.MajorWounds, "; "))
		}
		b.WriteString("\n")
	}
	b.WriteString("\n" + bold + "Skills" + reset + "\n")
	col := 0
	for _, sk := range s.Skills {
		if sk.Value == sk.Base && sk.Value <= 5 {
			continue
		}
		mark := " "
		if sk.Checked {
			mark = "✓"
		}
		v := fmt.Sprintf("%3d%%", sk.Value)
		if sk.Value != sk.Base {
			v = acc + v + reset
		}
		fmt.Fprintf(&b, "  %s %-22s %s", mark, trunc(sk.Name, 22), v)
		col++
		if col%3 == 0 {
			b.WriteString("\n")
		}
	}
	if col%3 != 0 {
		b.WriteString("\n")
	}
	if len(s.Weapons) > 0 {
		b.WriteString("\n" + bold + "Weapons" + reset + "\n")
		for _, w := range s.Weapons {
			fmt.Fprintf(&b, "  %-18s %3d%%  %-12s %s%s%s\n", trunc(w.Name, 18), w.Chance, w.Damage, dim, w.Range, reset)
		}
	}
	if len(s.Powers) > 0 {
		fmt.Fprintf(&b, "\n%sPowers%s  %s\n", bold, reset, strings.Join(s.Powers, "; "))
	}
	if len(s.Gear) > 0 || s.Money != "" {
		fmt.Fprintf(&b, "\n%sGear%s  %s", bold, reset, strings.Join(s.Gear, "; "))
		if s.Money != "" {
			fmt.Fprintf(&b, " %s(%s)%s", dim, s.Money, reset)
		}
		b.WriteString("\n")
	}
	if s.Background != "" {
		fmt.Fprintf(&b, "\n%s%s%s\n", dim, s.Background, reset)
	}
	return b.String()
}

func trunc(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}

// CreatureText is a stat block in plain lines (the first is its name).
func CreatureText(c *Creature, colour bool) string {
	bold, reset := "", ""
	if colour {
		bold, reset = "\033[1m", "\033[0m"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s%s%s (%s, tier %d)\n", bold, c.Name, reset, c.Kind, c.Tier)
	parts := []string{}
	for _, k := range Chars {
		if v, ok := c.Chars[k]; ok {
			parts = append(parts, fmt.Sprintf("%s %d", strings.ToUpper(k), v))
		}
	}
	fmt.Fprintf(&b, "%s\n", strings.Join(parts, " · "))
	fmt.Fprintf(&b, "HP %d · armor %d · move %d · damage mod %s · dodge %d%%\n", c.HP, c.Armor, c.Move, c.DB, c.Dodge)
	for _, a := range c.Attacks {
		dmg := a.Damage
		if _, ok := ParseDice(dmg); ok && c.DBPart() != "" {
			dmg += c.DBPart()
		}
		fmt.Fprintf(&b, "%s %d%%, %s\n", a.Name, a.Skill, dmg)
	}
	if len(c.Skills) > 0 {
		fmt.Fprintf(&b, "Skills: %s\n", SkillsWords(c.Skills))
	}
	if c.Powers != "" {
		fmt.Fprintf(&b, "Powers: %s\n", c.Powers)
	}
	if c.Notes != "" {
		fmt.Fprintf(&b, "%s\n", c.Notes)
	}
	return b.String()
}

// SkillsWords writes a creature's skills as "Listen 60%, Track 80%".
func SkillsWords(m map[string]int) string {
	r := Load()
	ids := []string{}
	for k := range m {
		ids = append(ids, k)
	}
	sortStrings(ids)
	out := []string{}
	for _, k := range ids {
		out = append(out, fmt.Sprintf("%s %d%%", r.SkillName(k), m[k]))
	}
	return strings.Join(out, ", ")
}
