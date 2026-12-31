package fate

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/ihdavids/orgs/internal/common/ttrpg"
)

// A Fate character is an org file like the other games': a heading whose
// property drawer holds every choice (FATE_ properties) in words a person can
// read and fix, then sections the engine writes and sections that are the
// player's.
//
//	#+TITLE: Wren Ashdown
//	#+RULESET: fate
//	#+FILETAGS: :ttrpg:character:
//
//	* Wren Ashdown
//	  :PROPERTIES:
//	  :FATE_HIGH_CONCEPT: Cat Burglar of the Upper City
//	  :FATE_TROUBLE:      Owes the Wrong People Money
//	  :FATE_ASPECTS:      Stole the Map from the Wrong Collector; I Owe Them My Life; ...
//	  :FATE_SKILLS:       Great (+4): Burglary; Good (+3): Stealth, Athletics; Fair (+2): ...
//	  :FATE_STUNTS:       Always a Way Out; Ninja Vanish; My own: +2 to ...
//	  :FATE_REFRESH:      3
//	  :FATE_POINTS:       3
//	  :FATE_STRESS:       1 2
//	  :FATE_MENTAL:
//	  :FATE_CONSEQUENCES: mild=Black Eye; moderate=Deep Cut*
//	  :END:
//
// A consequence ending in * is recovering (the SRD marks it with a star).

const pfx = "FATE_"

// marker is the property every Fate character has.
const marker = "HIGH_CONCEPT"

// IsCharacter says whether an org file's lines are a Fate character.
func IsCharacter(lines []string) bool {
	p, _, _ := ttrpg.Drawer(lines, pfx, marker)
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

func atoi(s string) int {
	n, _ := strconv.Atoi(strings.TrimSpace(s))
	return n
}

// Parse reads a character from an org file's lines.
func Parse(lines []string) (*Character, error) {
	p, _, _ := ttrpg.Drawer(lines, pfx, marker)
	if p == nil {
		return nil, fmt.Errorf("no Fate character here (no :FATE_HIGH_CONCEPT: property)")
	}
	get := func(k string) string { return p[pfx+k] }
	c := &Character{
		Id: get("ID"), Name: get("NAME"), Player: get("PLAYER"), Pronouns: get("PRONOUNS"),
		HighConcept: get("HIGH_CONCEPT"), Trouble: get("TROUBLE"), Aspects: list(get("ASPECTS"), ";"),
		Skills: ParseSkills(get("SKILLS")), Stunts: ParseStunts(get("STUNTS")),
		Refresh: atoi(get("REFRESH")), FatePoints: atoi(get("POINTS")),
		Stress: ParseBoxes(get("STRESS")), Mental: ParseBoxes(get("MENTAL")),
		Consequences: ParseConsequences(get("CONSEQUENCES")), SkillPoints: atoi(get("SKILL_POINTS")),
		Description: get("DESCRIPTION"), Image: get("IMAGE"), SheetSkin: get("SHEET_SKIN"),
	}
	if get("REFRESH") == "" {
		c.Refresh = RefreshFor(len(c.Stunts))
	}
	if c.Name == "" {
		for _, l := range lines {
			if strings.HasPrefix(l, "* ") {
				c.Name = strings.TrimSpace(l[2:])
				break
			}
		}
	}
	for k, v := range p {
		if !strings.HasPrefix(k, pfx+"MILESTONE_") {
			continue
		}
		n := atoi(strings.TrimPrefix(k, pfx+"MILESTONE_"))
		if n < 1 {
			continue
		}
		kind, text, _ := strings.Cut(v, ":")
		c.Milestones = append(c.Milestones, Milestone{N: n, Kind: strings.ToLower(strings.TrimSpace(kind)), Text: strings.TrimSpace(text)})
	}
	sort.Slice(c.Milestones, func(a, b int) bool { return c.Milestones[a].N < c.Milestones[b].N })
	return c, nil
}

// ParseSkills reads "Great (+4): Fight; Good (+3): Notice, Athletics" (and
// "fight=4 notice=3", or "Fight +4, Notice +3") as ratings by skill id.
func ParseSkills(s string) map[string]int {
	out := map[string]int{}
	for _, part := range list(s, ";") {
		if head, names, ok := strings.Cut(part, ":"); ok {
			if v, ok := LadderValue(head); ok {
				for _, n := range list(names, ",") {
					out[SkillId(n)] = v
				}
				continue
			}
		}
		if strings.Contains(part, "=") {
			for _, item := range strings.Fields(strings.ReplaceAll(part, ",", " ")) {
				if k, v, ok := strings.Cut(item, "="); ok {
					out[SkillId(k)] = atoi(v)
				}
			}
			continue
		}
		for _, item := range strings.FieldsFunc(part, func(r rune) bool { return r == ',' }) {
			item = strings.TrimSpace(item)
			// "Fight +4": the last word is the rating.
			if i := strings.LastIndex(item, " "); i > 0 {
				if v, ok := LadderValue(item[i+1:]); ok {
					out[SkillId(item[:i])] = v
				}
			}
		}
	}
	for k, v := range out {
		if v == 0 {
			delete(out, k)
		}
	}
	return out
}

// SkillsText writes ratings as ParseSkills reads them, from the top rung
// down, names in each rung sorted.
func SkillsText(skills map[string]int, r *Rules) string {
	by := map[int][]string{}
	top, low := 0, 0
	for id, v := range skills {
		if v == 0 {
			continue
		}
		by[v] = append(by[v], r.SkillName(id))
		top, low = max(top, v), min(low, v)
	}
	out := []string{}
	for v := top; v >= low; v-- {
		if len(by[v]) == 0 || v == 0 {
			continue
		}
		sort.Strings(by[v])
		out = append(out, LadderLabel(v)+": "+strings.Join(by[v], ", "))
	}
	return strings.Join(out, "; ")
}

// ParseStunts reads "Sprinter; My Trick: +2 to ...": a name alone is an
// example stunt (its text is looked up), "name: text" a player's own.
func ParseStunts(s string) []Stunt {
	out := []Stunt{}
	for _, part := range list(s, ";") {
		if n, t, ok := strings.Cut(part, ":"); ok {
			out = append(out, Stunt{Name: strings.TrimSpace(n), Text: strings.TrimSpace(t)})
		} else {
			out = append(out, Stunt{Name: part})
		}
	}
	return out
}

// StuntsText writes stunts back: an example by its name, one's own with its
// text.
func StuntsText(stunts []Stunt, r *Rules) string {
	out := []string{}
	for _, st := range stunts {
		name := strings.ReplaceAll(strings.ReplaceAll(st.Name, ";", ","), ":", " -")
		if ex := r.Stunt(st.Name); ex != nil && (st.Text == "" || st.Text == ex.Text) {
			out = append(out, name)
			continue
		}
		if st.Text == "" {
			out = append(out, name)
			continue
		}
		out = append(out, name+": "+strings.ReplaceAll(st.Text, ";", ","))
	}
	return strings.Join(out, "; ")
}

// ParseBoxes reads marked box values: "1 3" (commas allowed).
func ParseBoxes(s string) []int {
	out := []int{}
	for _, f := range strings.Fields(strings.ReplaceAll(s, ",", " ")) {
		if n, err := strconv.Atoi(f); err == nil && n > 0 && !containsInt(out, n) {
			out = append(out, n)
		}
	}
	sort.Ints(out)
	return out
}

// BoxesText writes them back.
func BoxesText(l []int) string {
	l = append([]int{}, l...)
	sort.Ints(l)
	out := []string{}
	for _, n := range l {
		out = append(out, strconv.Itoa(n))
	}
	return strings.Join(out, " ")
}

// ParseConsequences reads "mild=Black Eye; moderate=Deep Cut*".
func ParseConsequences(s string) []Consequence {
	out := []Consequence{}
	for _, part := range list(s, ";") {
		k, v, ok := strings.Cut(part, "=")
		if !ok {
			continue
		}
		v = strings.TrimSpace(v)
		rec := strings.HasSuffix(v, "*")
		v = strings.TrimSpace(strings.TrimSuffix(v, "*"))
		if v == "" {
			continue
		}
		out = append(out, Consequence{Slot: strings.ToLower(strings.TrimSpace(k)), Text: v, Recovering: rec})
	}
	return out
}

// slotOrder is the order consequences are written in.
var slotOrder = map[string]int{"mild": 1, "mild-physical": 2, "mild-mental": 3, "moderate": 4, "severe": 5, "extreme": 6}

// ConsequencesText writes them back, mildest first.
func ConsequencesText(l []Consequence) string {
	l = append([]Consequence{}, l...)
	sort.SliceStable(l, func(a, b int) bool { return slotOrder[l[a].Slot] < slotOrder[l[b].Slot] })
	out := []string{}
	for _, c := range l {
		t := strings.ReplaceAll(strings.ReplaceAll(c.Text, ";", ","), "=", "-")
		if c.Recovering {
			t += "*"
		}
		out = append(out, c.Slot+"="+t)
	}
	return strings.Join(out, "; ")
}

// Props are the character's properties, in the order they are written.
func Props(c *Character, r *Rules) [][2]string {
	out := [][2]string{
		{"ID", c.Id}, {"NAME", c.Name}, {"PRONOUNS", c.Pronouns}, {"PLAYER", c.Player},
		{"HIGH_CONCEPT", c.HighConcept}, {"TROUBLE", c.Trouble}, {"ASPECTS", strings.Join(c.Aspects, "; ")},
		{"SKILLS", SkillsText(c.Skills, r)}, {"STUNTS", StuntsText(c.Stunts, r)},
		{"REFRESH", strconv.Itoa(c.Refresh)}, {"POINTS", strconv.Itoa(c.FatePoints)},
		{"STRESS", BoxesText(c.Stress)}, {"MENTAL", BoxesText(c.Mental)},
		{"CONSEQUENCES", ConsequencesText(c.Consequences)},
	}
	if c.SkillPoints > 0 {
		out = append(out, [2]string{"SKILL_POINTS", strconv.Itoa(c.SkillPoints)})
	}
	for _, m := range c.Milestones {
		out = append(out, [2]string{fmt.Sprintf("MILESTONE_%d", m.N), m.Kind + ": " + m.Text})
	}
	out = append(out, [2]string{"DESCRIPTION", c.Description}, [2]string{"IMAGE", c.Image})
	if c.SheetSkin != "" {
		out = append(out, [2]string{"SHEET_SKIN", c.SheetSkin})
	}
	return out
}

// StateKeys are the properties play changes (POST /ttrpg/sheet/state).
var StateKeys = map[string]bool{
	"POINTS": true, "STRESS": true, "MENTAL": true, "CONSEQUENCES": true, "ASPECTS": true, "TROUBLE": true,
	"IMAGE": true, "PRONOUNS": true, "SHEET_SKIN": true, "DESCRIPTION": true, "SKILL_POINTS": true,
}

// PlayState is the state of play as properties.
func PlayState(c *Character) map[string]string {
	return map[string]string{
		"POINTS": strconv.Itoa(c.FatePoints), "STRESS": BoxesText(c.Stress), "MENTAL": BoxesText(c.Mental),
		"CONSEQUENCES": ConsequencesText(c.Consequences), "ASPECTS": strings.Join(c.Aspects, "; "),
	}
}

// SetProps rewrites some FATE_ properties in place.
func SetProps(lines []string, set map[string]string) ([]string, error) {
	return ttrpg.SetProps(lines, pfx, marker, set)
}

// The sections the engine owns. A refresh rewrites them; everything else
// under the character's heading is the player's and is kept.
var generated = map[string]bool{"Aspects": true, "Skills": true, "Stunts": true, "Stress and consequences": true}

// Org writes a whole character file.
func Org(c *Character, r *Rules) string {
	s := Compute(c, r)
	lines := []string{
		"#+TITLE: " + c.Name,
		"#+RULESET: fate",
		"#+STARTUP: showeverything",
		"#+FILETAGS: :ttrpg:character:",
		"",
		"* " + c.Name,
	}
	lines = append(lines, ttrpg.DrawerLines(pfx, "  ", Props(c, r))...)
	lines = append(lines, "", summaryLine(s), "")
	lines = append(lines, sections(s)...)
	lines = append(lines, "** Notes", "")
	if c.Description != "" {
		lines = append(lines, c.Description, "")
	}
	return strings.Join(lines, "\n") + "\n"
}

func summaryLine(s *Sheet) string {
	peak := ""
	if len(s.Skills) > 0 {
		peak = fmt.Sprintf(", %s %s", s.Skills[0].Label, s.Skills[0].Name)
	}
	return fmt.Sprintf("%s%s. Refresh %d.", s.HighConcept, peak, s.Refresh)
}

// sections are the generated sections, as org.
func sections(s *Sheet) []string {
	out := []string{"** Aspects", "- High concept :: " + s.HighConcept, "- Trouble :: " + s.Trouble}
	for _, a := range s.Aspects {
		out = append(out, "- "+a)
	}
	out = append(out, "", "** Skills")
	for _, t := range s.Pyramid {
		if len(t.Skills) > 0 {
			out = append(out, fmt.Sprintf("- %s :: %s", t.Label, strings.Join(t.Skills, ", ")))
		}
	}
	out = append(out, "", "** Stunts")
	for _, st := range s.Stunts {
		if st.Text != "" {
			out = append(out, fmt.Sprintf("- %s :: %s", st.Name, st.Text))
		} else {
			out = append(out, "- "+st.Name)
		}
	}
	out = append(out, "", "** Stress and consequences",
		"- Physical stress :: "+boxWords(s.Stress),
		"- Mental stress :: "+boxWords(s.Mental))
	for _, sl := range s.Consequences {
		if sl.Id == "extreme" {
			continue
		}
		out = append(out, fmt.Sprintf("- %s (%d) :: %s", sl.Name, sl.Shifts, sl.Text))
	}
	return append(out, "")
}

func boxWords(b []Box) string {
	out := []string{}
	for _, x := range b {
		if x.Marked {
			out = append(out, fmt.Sprintf("[X] %d", x.Value))
		} else {
			out = append(out, fmt.Sprintf("[ ] %d", x.Value))
		}
	}
	return strings.Join(out, "  ")
}

// Refresh rewrites a character file's drawer and generated sections from
// the character, keeping the rest of the file as written.
func Refresh(lines []string, c *Character, r *Rules) []string {
	_, start, end := ttrpg.Drawer(lines, pfx, marker)
	if start < 0 {
		return strings.Split(strings.TrimRight(Org(c, r), "\n"), "\n")
	}
	indent := lines[start][:len(lines[start])-len(strings.TrimLeft(lines[start], " \t"))]
	out := append([]string{}, lines[:start]...)
	out = append(out, ttrpg.DrawerLines(pfx, indent, Props(c, r))...)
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
