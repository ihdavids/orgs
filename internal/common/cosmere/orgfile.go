package cosmere

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/ihdavids/orgs/internal/common/ttrpg"
)

// A Cosmere character is an org file like the other games': a heading whose
// property drawer holds every choice (COS_ properties), then sections the
// engine writes from them and sections that are the player's.
//
//	#+TITLE: Abena
//	#+RULESET: cosmere
//	#+FILETAGS: :ttrpg:character:
//
//	* Abena
//	  :PROPERTIES:
//	  :COS_SETTING:    stormlight
//	  :COS_ANCESTRY:   human
//	  :COS_ATTRS:      str=2 spd=3 int=1 wil=2 awa=3 pre=1
//	  :COS_LEVEL_1:    path=hunter; pathskill=survival; talent=seek_quarry; bonus=tagging_shot; skills=agility,light_weaponry,perception,perception
//	  :COS_LEVEL_2:    talent=...; skills=stealth,survival
//	  :COS_LEVEL_3:    attr=awa; talent=...; skills=...
//	  :COS_EXPERTISES: Alethi, Azish, Botany
//	  ...
//
// A level's choices are one line each, in words a person can read and fix.

const pfx = "COS_"

// IsCharacter says whether an org file's lines are a Cosmere character.
func IsCharacter(lines []string) bool {
	p, _, _ := ttrpg.Drawer(lines, pfx, "SETTING")
	return p != nil
}

func list(s, sep string) []string {
	out := []string{}
	for _, p := range strings.Split(s, sep) {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// Parse reads a character from an org file's lines.
func Parse(lines []string) (*Character, error) {
	p, _, _ := ttrpg.Drawer(lines, pfx, "SETTING")
	if p == nil {
		return nil, fmt.Errorf("no Cosmere character here (no :COS_SETTING: property)")
	}
	get := func(k string) string { return p[pfx+k] }
	c := &Character{
		Id: get("ID"), Name: get("NAME"), Player: get("PLAYER"), Pronouns: get("PRONOUNS"),
		Setting: strings.ToLower(get("SETTING")), Level: atoi(get("LEVEL")), Ancestry: get("ANCESTRY"),
		Attrs: ParseAttrs(get("ATTRS")), Expertises: list(get("EXPERTISES"), ","),
		Purpose: get("PURPOSE"), Obstacle: get("OBSTACLE"),
		Goals: list(get("GOALS"), ";"), Connections: list(get("CONNECTIONS"), ";"), Power: get("POWER"),
		Weapons: list(get("WEAPONS"), ";"), Armor: get("ARMOR"), Equipment: list(get("EQUIPMENT"), ";"),
		Money: ParseMoney(get("MONEY")), Damage: atoi(get("DAMAGE")), FocusSpent: atoi(get("FOCUS_SPENT")),
		InvestitureSpent: atoi(get("INVESTITURE_SPENT")), Conditions: list(get("CONDITIONS"), ","),
		Injuries: list(get("INJURIES"), ";"), Recovered: strings.EqualFold(get("RECOVERED"), "t") || strings.EqualFold(get("RECOVERED"), "yes"),
		Image: get("IMAGE"), SheetSkin: get("SHEET_SKIN"),
	}
	if c.Setting != Mistborn {
		c.Setting = Stormlight
	}
	if c.Name == "" {
		for _, l := range lines {
			if strings.HasPrefix(l, "* ") {
				c.Name = strings.TrimSpace(l[2:])
				break
			}
		}
	}
	top := 1
	for k, v := range p {
		if !strings.HasPrefix(k, pfx+"LEVEL_") {
			continue
		}
		lv := atoi(strings.TrimPrefix(k, pfx+"LEVEL_"))
		if lv < 1 || lv > 30 {
			continue
		}
		c.Levels = append(c.Levels, ParseClimb(lv, v))
		top = max(top, lv)
	}
	sort.Slice(c.Levels, func(a, b int) bool { return c.Levels[a].Level < c.Levels[b].Level })
	if c.Level < 1 {
		c.Level = top
	}
	return c, nil
}

// ParseAttrs reads "str=2 spd=3 ...".
func ParseAttrs(s string) map[string]int {
	out := map[string]int{}
	for _, part := range strings.Fields(strings.NewReplacer(",", " ", ";", " ").Replace(s)) {
		if k, v, ok := strings.Cut(part, "="); ok {
			out[strings.ToLower(strings.TrimSpace(k))] = atoi(v)
		}
	}
	return out
}

// AttrsText writes them in sheet order.
func AttrsText(m map[string]int) string {
	out := []string{}
	for _, a := range Attrs {
		out = append(out, fmt.Sprintf("%s=%d", a, m[a]))
	}
	return strings.Join(out, " ")
}

// ParseChoices reads "key=value; key=value".
func ParseChoices(s string) map[string]string {
	out := map[string]string{}
	for _, part := range list(s, ";") {
		if k, v, ok := strings.Cut(part, "="); ok {
			out[strings.TrimSpace(k)] = strings.TrimSpace(v)
		}
	}
	return out
}

// ParseClimb reads one COS_LEVEL_N line.
func ParseClimb(lv int, s string) Climb {
	c := Climb{Level: lv}
	for k, v := range ParseChoices(s) {
		switch k {
		case "attr":
			c.Attr = strings.ToLower(v)
		case "skills":
			c.Skills = list(v, ",")
		case "path":
			c.Path = v
		case "pathskill":
			c.PathSkill = v
		case "talent":
			c.Talent = v
		case "bonus":
			c.Bonus = v
		}
	}
	return c
}

// ClimbText writes a level's choices back as ParseClimb reads them.
func ClimbText(c Climb) string {
	out := []string{}
	add := func(k, v string) {
		if v != "" {
			out = append(out, k+"="+v)
		}
	}
	add("path", c.Path)
	add("pathskill", c.PathSkill)
	add("attr", c.Attr)
	add("talent", c.Talent)
	add("bonus", c.Bonus)
	add("skills", strings.Join(c.Skills, ","))
	return strings.Join(out, "; ")
}

// Props are the character's properties, in the order they are written.
func Props(c *Character) [][2]string {
	out := [][2]string{
		{"ID", c.Id}, {"NAME", c.Name}, {"PRONOUNS", c.Pronouns}, {"PLAYER", c.Player},
		{"SETTING", c.Setting}, {"LEVEL", strconv.Itoa(c.Level)}, {"ANCESTRY", c.Ancestry},
		{"ATTRS", AttrsText(c.Attrs)},
	}
	for _, lv := range c.Levels {
		if t := ClimbText(lv); t != "" {
			out = append(out, [2]string{fmt.Sprintf("LEVEL_%d", lv.Level), t})
		}
	}
	out = append(out,
		[2]string{"EXPERTISES", strings.Join(c.Expertises, ", ")}, [2]string{"POWER", c.Power},
		[2]string{"PURPOSE", c.Purpose}, [2]string{"OBSTACLE", c.Obstacle},
		[2]string{"GOALS", strings.Join(c.Goals, "; ")}, [2]string{"CONNECTIONS", strings.Join(c.Connections, "; ")},
		[2]string{"WEAPONS", strings.Join(c.Weapons, "; ")}, [2]string{"ARMOR", c.Armor},
		[2]string{"EQUIPMENT", strings.Join(c.Equipment, "; ")}, [2]string{"MONEY", MoneyText(c.Money, c.Setting)},
		[2]string{"DAMAGE", strconv.Itoa(c.Damage)}, [2]string{"FOCUS_SPENT", strconv.Itoa(c.FocusSpent)},
		[2]string{"INVESTITURE_SPENT", strconv.Itoa(c.InvestitureSpent)},
		[2]string{"CONDITIONS", strings.Join(c.Conditions, ", ")}, [2]string{"INJURIES", strings.Join(c.Injuries, "; ")},
		[2]string{"IMAGE", c.Image},
	)
	if c.Recovered {
		out = append(out, [2]string{"RECOVERED", "t"})
	}
	if c.SheetSkin != "" {
		out = append(out, [2]string{"SHEET_SKIN", c.SheetSkin})
	}
	return out
}

// StateKeys are the properties play changes (POST /ttrpg/sheet/state).
var StateKeys = map[string]bool{
	"DAMAGE": true, "FOCUS_SPENT": true, "INVESTITURE_SPENT": true, "CONDITIONS": true, "INJURIES": true,
	"RECOVERED": true, "MONEY": true, "EQUIPMENT": true, "WEAPONS": true, "ARMOR": true, "IMAGE": true,
	"PRONOUNS": true, "SHEET_SKIN": true, "GOALS": true, "CONNECTIONS": true, "PURPOSE": true, "OBSTACLE": true,
	"EXPERTISES": true,
}

// PlayState is the state of play as properties (after a rest).
func PlayState(c *Character) map[string]string {
	rec := ""
	if c.Recovered {
		rec = "t"
	}
	return map[string]string{
		"DAMAGE": strconv.Itoa(c.Damage), "FOCUS_SPENT": strconv.Itoa(c.FocusSpent),
		"INVESTITURE_SPENT": strconv.Itoa(c.InvestitureSpent), "CONDITIONS": strings.Join(c.Conditions, ", "),
		"INJURIES": strings.Join(c.Injuries, "; "), "RECOVERED": rec,
	}
}

// SetProps rewrites some COS_ properties in place.
func SetProps(lines []string, set map[string]string) ([]string, error) {
	return ttrpg.SetProps(lines, pfx, "SETTING", set)
}

// The sections the engine owns. A refresh rewrites them; everything else
// under the character's heading is the player's and is kept.
var generated = map[string]bool{"Attributes": true, "Defenses": true, "Skills": true, "Weapons": true,
	"Talents": true, "Expertises": true}

// Org writes a whole character file.
func Org(c *Character, r *Rules) string {
	s := Compute(c, r)
	lines := []string{
		"#+TITLE: " + c.Name,
		"#+RULESET: cosmere",
		"#+STARTUP: showeverything",
		"#+FILETAGS: :ttrpg:character:",
		"",
		"* " + c.Name,
	}
	lines = append(lines, ttrpg.DrawerLines(pfx, "  ", Props(c))...)
	lines = append(lines, "", summaryLine(s), "")
	lines = append(lines, sections(s)...)
	lines = append(lines, "** Story")
	if c.Purpose != "" {
		lines = append(lines, "- Purpose :: "+c.Purpose)
	}
	if c.Obstacle != "" {
		lines = append(lines, "- Obstacle :: "+c.Obstacle)
	}
	for _, g := range c.Goals {
		lines = append(lines, "- [ ] "+g)
	}
	lines = append(lines, "", "** Connections")
	for _, cn := range c.Connections {
		lines = append(lines, "- "+cn)
	}
	lines = append(lines, "", "** Notes", "")
	return strings.Join(lines, "\n") + "\n"
}

func summaryLine(s *Sheet) string {
	paths := []string{}
	for _, p := range s.Paths {
		paths = append(paths, p.Name)
	}
	line := fmt.Sprintf("%s %s, level %d (tier %d)", s.Ancestry, strings.Join(paths, " / "), s.Level, s.Tier)
	if s.PowerName != "" {
		line += ", " + s.PowerName
	}
	return strings.TrimSpace(line) + ". " + s.SettingName + "."
}

func cell(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "|", "\\vert{}"), "\n", " ")
}

// sections are the generated sections, as org.
func sections(s *Sheet) []string {
	out := []string{"** Attributes", "| Str | Spd | Int | Wil | Awa | Pre |", "|-----+-----+-----+-----+-----+-----|"}
	row := "|"
	for _, a := range Attrs {
		row += fmt.Sprintf(" %d |", s.Attrs[a])
	}
	out = append(out, row, "",
		"** Defenses",
		fmt.Sprintf("- Physical :: %d", s.Defenses["physical"]),
		fmt.Sprintf("- Cognitive :: %d", s.Defenses["cognitive"]),
		fmt.Sprintf("- Spiritual :: %d", s.Defenses["spiritual"]),
		fmt.Sprintf("- Health :: %d", s.Health.Max),
		fmt.Sprintf("- Focus :: %d", s.Focus.Max))
	if s.Investiture != nil {
		out = append(out, fmt.Sprintf("- Investiture :: %d", s.Investiture.Max))
	}
	dfl := fmt.Sprintf("%d", s.Deflect)
	if s.DeflectFrom != "" {
		dfl += " (" + s.DeflectFrom + ")"
	}
	out = append(out, "- Deflect :: "+dfl,
		fmt.Sprintf("- Movement :: %d ft.", s.Movement),
		"- Recovery die :: "+s.Recovery,
		"- Senses range :: "+s.Senses,
		fmt.Sprintf("- Lifting / carrying :: %d / %d lb.", s.Lifting, s.Carrying),
		"", "** Skills", "| Skill | Attr | Ranks | Mod |", "|-------+------+-------+-----|")
	for _, sk := range s.Skills {
		out = append(out, fmt.Sprintf("| %s | %s | %d | %s |", cell(sk.Name), strings.ToUpper(sk.Attr), sk.Rank, signed(sk.Mod)))
	}
	out = append(out, "", "** Weapons", "| Weapon | Attack | Hit | Graze | Traits |", "|--------+--------+-----+-------+--------|")
	for _, w := range s.Weapons {
		out = append(out, fmt.Sprintf("| %s | %s | %s | %s | %s |", cell(w.Name), signed(w.Mod), cell(w.Hit), cell(w.Graze),
			cell(strings.Join(w.Traits, ", "))))
	}
	out = append(out, "", "** Talents")
	for _, t := range s.Talents {
		head := t.Name
		bits := []string{}
		if t.Path != "" {
			bits = append(bits, title(strings.ReplaceAll(t.Path, "_", " ")))
		}
		if t.From == "key" {
			bits = append(bits, "key talent")
		} else if t.From == "ancestry" {
			bits = append(bits, "ancestry bonus")
		}
		if t.Level > 0 {
			bits = append(bits, fmt.Sprintf("level %d", t.Level))
		}
		if len(bits) > 0 {
			head += " (" + strings.Join(bits, ", ") + ")"
		}
		out = append(out, "*** "+head)
		if t.Activation != "" || t.Cost != "" {
			out = append(out, strings.TrimSpace(activationWords(t.Activation)+" "+costWords(t.Cost)))
		}
		if t.Text != "" {
			out = append(out, t.Text)
		}
		out = append(out, "")
	}
	out = append(out, "** Expertises")
	for _, e := range s.Expertises {
		if e.Summary != "" {
			out = append(out, fmt.Sprintf("- %s :: %s", e.Name, e.Summary))
		} else {
			out = append(out, "- "+e.Name)
		}
	}
	out = append(out, "")
	return out
}

// activationWords says how a talent is used.
func activationWords(a string) string {
	switch a {
	case "action1":
		return "One action."
	case "action2":
		return "Two actions."
	case "action3":
		return "Three actions."
	case "free":
		return "Free action."
	case "reaction":
		return "Reaction."
	case "passive", "always", "":
		return ""
	}
	return title(a) + "."
}

func costWords(c string) string {
	if c == "" {
		return ""
	}
	return "Costs " + c + "."
}

// Refresh rewrites a character file's drawer and generated sections from
// the character, keeping the rest of the file as written.
func Refresh(lines []string, c *Character, r *Rules) []string {
	_, start, end := ttrpg.Drawer(lines, pfx, "SETTING")
	if start < 0 {
		return strings.Split(strings.TrimRight(Org(c, r), "\n"), "\n")
	}
	indent := lines[start][:len(lines[start])-len(strings.TrimLeft(lines[start], " \t"))]
	out := append([]string{}, lines[:start]...)
	out = append(out, ttrpg.DrawerLines(pfx, indent, Props(c))...)
	rest := lines[end+1:]
	i := 0
	for i < len(rest) && strings.TrimSpace(rest[i]) == "" {
		i++
	}
	if i < len(rest) && !strings.HasPrefix(rest[i], "*") {
		rest = rest[i+1:]
	}
	s := Compute(c, r)
	out = append(out, "", summaryLine(s), "")
	kept := []string{}
	placed, skip := false, false
	for _, l := range rest {
		if strings.HasPrefix(l, "** ") {
			skip = generated[strings.TrimSpace(strings.TrimPrefix(l, "** "))]
			if skip && !placed {
				kept = append(kept, sections(s)...)
				placed = true
			}
		} else if strings.HasPrefix(l, "* ") {
			skip = false
		}
		if !skip {
			kept = append(kept, l)
		}
	}
	for len(kept) > 0 && strings.TrimSpace(kept[0]) == "" {
		kept = kept[1:]
	}
	if !placed {
		kept = append(sections(s), kept...)
	}
	return append(out, kept...)
}

// AdversaryOrg is a stat block as an org heading tagged :adversary:, its
// numbers in a COS_ drawer so a tracker can read them back.
func AdversaryOrg(a *Adversary) string {
	var b strings.Builder
	fmt.Fprintf(&b, "* %s :adversary:\n", a.Name)
	b.WriteString(":PROPERTIES:\n")
	prop := func(k, v string) {
		if v != "" {
			fmt.Fprintf(&b, ":COS_%s: %s\n", k, v)
		}
	}
	prop("TIER", strconv.Itoa(a.Tier))
	prop("ROLE", a.Role)
	prop("HEALTH", strconv.Itoa(a.Health))
	prop("FOCUS", strconv.Itoa(a.Focus))
	if a.Investiture > 0 {
		prop("INVESTITURE", strconv.Itoa(a.Investiture))
	}
	prop("DEFLECT", strconv.Itoa(a.Deflect))
	if len(a.Defenses) > 0 {
		prop("DEFENSES", fmt.Sprintf("physical=%d cognitive=%d spiritual=%d", a.Defenses["physical"], a.Defenses["cognitive"], a.Defenses["spiritual"]))
	}
	if len(a.Attrs) > 0 {
		prop("ATTRIBUTES", AttrsText(a.Attrs))
	}
	b.WriteString(":END:\n")
	items := []string{}
	for _, l := range strings.Split(strings.TrimRight(AdversaryText(a, false), "\n"), "\n")[1:] {
		if strings.HasPrefix(l, "    ") && len(items) > 0 {
			items[len(items)-1] += " " + strings.TrimSpace(l)
			continue
		}
		if l = strings.TrimSpace(l); l != "" {
			items = append(items, l)
		}
	}
	for _, l := range items {
		b.WriteString("- " + l + "\n")
	}
	return b.String()
}
