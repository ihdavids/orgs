package brp

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/ihdavids/orgs/internal/common/ttrpg"
)

// A BRP character is an org file like the other games': a heading whose
// property drawer holds every choice (BRP_ properties), then sections the
// engine writes from them and sections that are the player's.
//
//	#+TITLE: Mara Voss
//	#+RULESET: brp
//	#+FILETAGS: :ttrpg:character:
//
//	* Mara Voss
//	  :PROPERTIES:
//	  :BRP_PROFESSION: detective
//	  :BRP_CHARS:      str=11 con=12 siz=13 int=15 pow=12 dex=14 cha=10
//	  :BRP_SKILLS:     brawl=40 dodge=38 firearm=55 insight=45 knowledge(law)=30 spot=60
//	  :BRP_CHECKS:     firearm, spot
//	  :BRP_DAMAGE:     3
//	  ...
//
// Skills are written as their percentages, and only those that are not the
// base chance.

const pfx = "BRP_"

// IsCharacter says whether an org file's lines are a BRP character.
func IsCharacter(lines []string) bool {
	p, _, _ := ttrpg.Drawer(lines, pfx, "CHARS")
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
	p, _, _ := ttrpg.Drawer(lines, pfx, "CHARS")
	if p == nil {
		return nil, fmt.Errorf("no Basic Roleplaying character here (no :BRP_CHARS: property)")
	}
	get := func(k string) string { return p[pfx+k] }
	c := &Character{
		Id: get("ID"), Name: get("NAME"), Player: get("PLAYER"), Pronouns: get("PRONOUNS"), Concept: get("CONCEPT"),
		Culture: get("CULTURE"), Era: get("ERA"), Profession: get("PROFESSION"), Chars: ParseNumbers(get("CHARS")),
		Skills: ParseNumbers(get("SKILLS")), Checks: list(get("CHECKS"), ","), Weapons: list(get("WEAPONS"), ";"),
		Armor: get("ARMOR"), Gear: list(get("GEAR"), ";"), Money: get("MONEY"), Powers: list(get("POWERS"), ";"),
		Damage: atoi(get("DAMAGE")), PPSpent: atoi(get("PP_SPENT")), MajorWounds: list(get("MAJOR_WOUNDS"), ";"),
		Conditions: list(get("CONDITIONS"), ","), Sessions: atoi(get("SESSIONS")),
		Background: get("BACKGROUND"), Goals: list(get("GOALS"), ";"), Connections: list(get("CONNECTIONS"), ";"),
		Appearance: get("APPEARANCE"), Image: get("IMAGE"), SheetSkin: get("SHEET_SKIN"),
	}
	for i, k := range c.Checks {
		c.Checks[i] = Slug(k)
	}
	if c.Name == "" {
		for _, l := range lines {
			if strings.HasPrefix(l, "* ") {
				c.Name = strings.TrimSpace(l[2:])
				break
			}
		}
	}
	return c, nil
}

// ParseNumbers reads "str=11 con=12" or "brawl=40, knowledge(law)=30".
func ParseNumbers(s string) map[string]int {
	out := map[string]int{}
	for _, part := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ';' || r == ' ' || r == '\t' }) {
		if k, v, ok := strings.Cut(part, "="); ok {
			out[Slug(k)] = atoi(v)
		}
	}
	return out
}

// CharsText writes the characteristics in sheet order.
func CharsText(m map[string]int) string {
	out := []string{}
	for _, a := range Chars {
		out = append(out, fmt.Sprintf("%s=%d", a, m[a]))
	}
	return strings.Join(out, " ")
}

// SkillsText writes skills sorted by id.
func SkillsText(m map[string]int) string {
	ids := []string{}
	for k := range m {
		ids = append(ids, k)
	}
	sort.Strings(ids)
	out := []string{}
	for _, k := range ids {
		out = append(out, fmt.Sprintf("%s=%d", k, m[k]))
	}
	return strings.Join(out, " ")
}

// Props are the character's properties, in the order they are written.
func Props(c *Character) [][2]string {
	out := [][2]string{
		{"ID", c.Id}, {"NAME", c.Name}, {"PRONOUNS", c.Pronouns}, {"PLAYER", c.Player},
		{"CONCEPT", c.Concept}, {"CULTURE", c.Culture}, {"ERA", c.Era}, {"PROFESSION", c.Profession},
		{"CHARS", CharsText(c.Chars)}, {"SKILLS", SkillsText(c.Skills)}, {"CHECKS", strings.Join(c.Checks, ", ")},
		{"WEAPONS", strings.Join(c.Weapons, "; ")}, {"ARMOR", c.Armor}, {"GEAR", strings.Join(c.Gear, "; ")},
		{"MONEY", c.Money}, {"POWERS", strings.Join(c.Powers, "; ")},
		{"DAMAGE", strconv.Itoa(c.Damage)}, {"PP_SPENT", strconv.Itoa(c.PPSpent)},
		{"MAJOR_WOUNDS", strings.Join(c.MajorWounds, "; ")}, {"CONDITIONS", strings.Join(c.Conditions, ", ")},
		{"SESSIONS", strconv.Itoa(c.Sessions)},
		{"BACKGROUND", c.Background}, {"GOALS", strings.Join(c.Goals, "; ")}, {"CONNECTIONS", strings.Join(c.Connections, "; ")},
		{"APPEARANCE", c.Appearance}, {"IMAGE", c.Image},
	}
	if c.SheetSkin != "" {
		out = append(out, [2]string{"SHEET_SKIN", c.SheetSkin})
	}
	return out
}

// StateKeys are the properties play changes (POST /ttrpg/sheet/state).
var StateKeys = map[string]bool{
	"DAMAGE": true, "PP_SPENT": true, "MAJOR_WOUNDS": true, "CONDITIONS": true, "CHECKS": true, "MONEY": true,
	"GEAR": true, "WEAPONS": true, "ARMOR": true, "POWERS": true, "IMAGE": true, "PRONOUNS": true, "SHEET_SKIN": true,
	"GOALS": true, "CONNECTIONS": true, "BACKGROUND": true, "APPEARANCE": true, "CONCEPT": true,
}

// PlayState is the state of play as properties (after a rest or an
// experience roll).
func PlayState(c *Character) map[string]string {
	return map[string]string{
		"DAMAGE": strconv.Itoa(c.Damage), "PP_SPENT": strconv.Itoa(c.PPSpent),
		"MAJOR_WOUNDS": strings.Join(c.MajorWounds, "; "), "CONDITIONS": strings.Join(c.Conditions, ", "),
		"CHECKS": strings.Join(c.Checks, ", "), "SKILLS": SkillsText(c.Skills), "SESSIONS": strconv.Itoa(c.Sessions),
	}
}

// SetProps rewrites some BRP_ properties in place.
func SetProps(lines []string, set map[string]string) ([]string, error) {
	return ttrpg.SetProps(lines, pfx, "CHARS", set)
}

// The sections the engine owns. A refresh rewrites them; everything else
// under the character's heading is the player's and is kept.
var generated = map[string]bool{"Characteristics": true, "Attributes": true, "Skills": true, "Weapons": true}

// Org writes a whole character file.
func Org(c *Character, r *Rules) string {
	s := Compute(c, r)
	lines := []string{
		"#+TITLE: " + c.Name,
		"#+RULESET: brp",
		"#+STARTUP: showeverything",
		"#+FILETAGS: :ttrpg:character:",
		"",
		"* " + c.Name,
	}
	lines = append(lines, ttrpg.DrawerLines(pfx, "  ", Props(c))...)
	lines = append(lines, "", s.Summary(), "")
	lines = append(lines, sections(s)...)
	lines = append(lines, "** Story")
	if c.Background != "" {
		lines = append(lines, c.Background, "")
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

func cell(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "|", "\\vert{}"), "\n", " ")
}

// sections are the generated sections, as org.
func sections(s *Sheet) []string {
	out := []string{"** Characteristics", "| STR | CON | SIZ | INT | POW | DEX | CHA |", "|-----+-----+-----+-----+-----+-----+-----|"}
	row := "|"
	for _, ch := range s.Chars {
		row += fmt.Sprintf(" %d |", ch.Value)
	}
	db := s.DamageMod
	if db == "" {
		db = "none"
	}
	out = append(out, row, "",
		"** Attributes",
		fmt.Sprintf("- Hit points :: %d (a major wound is %d or more in one blow)", s.HP.Max, s.MajorWoundAt),
		fmt.Sprintf("- Power points :: %d", s.PP.Max),
		"- Damage modifier :: "+db,
		fmt.Sprintf("- Move :: %d", s.Move),
		fmt.Sprintf("- DEX rank :: %d", s.DexRank))
	if s.Armor != "" {
		out = append(out, fmt.Sprintf("- Armor :: %s (%d)", s.Armor, s.ArmorPoints))
	}
	out = append(out, "", "** Skills", "| Skill | % | Base |", "|-------+---+------|")
	for _, sk := range s.Skills {
		if sk.Value == sk.Base && sk.Value <= 5 {
			continue // the long tail of untrained skills is on the sheet, not here
		}
		out = append(out, fmt.Sprintf("| %s | %d | %d |", cell(sk.Name), sk.Value, sk.Base))
	}
	out = append(out, "", "** Weapons", "| Weapon | Skill | % | Damage | Range |", "|--------+-------+---+--------+-------|")
	for _, w := range s.Weapons {
		out = append(out, fmt.Sprintf("| %s | %s | %d | %s | %s |", cell(w.Name), cell(w.Skill), w.Chance, cell(w.Damage), cell(w.Range)))
	}
	out = append(out, "")
	return out
}

// Refresh rewrites a character file's drawer and generated sections from
// the character, keeping the rest of the file as written.
func Refresh(lines []string, c *Character, r *Rules) []string {
	_, start, end := ttrpg.Drawer(lines, pfx, "CHARS")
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
	// The summary line the engine wrote under the drawer.
	if i < len(rest) && !strings.HasPrefix(rest[i], "*") {
		rest = rest[i+1:]
	}
	s := Compute(c, r)
	out = append(out, "", s.Summary(), "")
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

// CreatureOrg is a stat block as an org heading tagged :creature:, its
// numbers in a BRP_ drawer so a tracker can read them back.
func CreatureOrg(c *Creature) string {
	var b strings.Builder
	fmt.Fprintf(&b, "* %s :creature:\n", c.Name)
	b.WriteString(":PROPERTIES:\n")
	prop := func(k, v string) {
		if v != "" {
			fmt.Fprintf(&b, ":BRP_%s: %s\n", k, v)
		}
	}
	prop("KIND", c.Kind)
	prop("TIER", strconv.Itoa(c.Tier))
	prop("CREATURE_CHARS", CharsText(c.Chars))
	prop("HP", strconv.Itoa(c.HP))
	prop("ARMOR_POINTS", strconv.Itoa(c.Armor))
	prop("DODGE", strconv.Itoa(c.Dodge))
	att := []string{}
	for _, a := range c.Attacks {
		att = append(att, fmt.Sprintf("%s %d%% %s", a.Name, a.Skill, a.Damage))
	}
	prop("ATTACKS", strings.Join(att, "; "))
	b.WriteString(":END:\n")
	for _, l := range strings.Split(strings.TrimRight(CreatureText(c, false), "\n"), "\n")[1:] {
		if l = strings.TrimSpace(l); l != "" {
			b.WriteString("- " + l + "\n")
		}
	}
	return b.String()
}
