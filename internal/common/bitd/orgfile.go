package bitd

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/ihdavids/orgs/internal/common/ttrpg"
)

// A scoundrel is an org file like the other games' characters: a heading
// whose drawer holds every choice and every box marked (BITD_ properties),
// then sections the engine writes and sections that are the player's.
//
//	* Vesna Thorne
//	  :PROPERTIES:
//	  :BITD_PLAYBOOK:   sneak
//	  :BITD_ACTIONS:    hunt=0 study=1 survey=1 tinker=0 finesse=1 prowl=2 skirmish=1 wreck=0 attune=0 command=0 consort=1 sway=0
//	  :BITD_ABILITIES:  Infiltrator
//	  :BITD_STRESS:     3
//	  :BITD_HARM:       2:Deep cut to arm; 1:Battered
//	  :BITD_XP:         insight=1 prowess=3 resolve=0 playbook=2
//	  ...
//
// A crew is its own file, its drawer marked by :BITD_CREW: (the crew kind).

const pfx = "BITD_"

// Markers: a character's drawer has BITD_PLAYBOOK, a crew's BITD_CREW.
const (
	markChar = "PLAYBOOK"
	markCrew = "CREW"
)

// IsCharacter says whether an org file's lines are a scoundrel.
func IsCharacter(lines []string) bool {
	p, _, _ := ttrpg.Drawer(lines, pfx, markChar)
	return p != nil
}

// IsCrew says whether an org file's lines are a crew.
func IsCrew(lines []string) bool {
	p, _, _ := ttrpg.Drawer(lines, pfx, markCrew)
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
	n, _ := strconv.Atoi(strings.TrimPrefix(strings.TrimSpace(s), "+"))
	return n
}

// ParseNumbers reads "hunt=1 study=0".
func ParseNumbers(s string) map[string]int {
	out := map[string]int{}
	for _, part := range strings.Fields(strings.NewReplacer(",", " ", ";", " ").Replace(s)) {
		if k, v, ok := strings.Cut(part, "="); ok {
			out[strings.ToLower(strings.TrimSpace(k))] = atoi(v)
		}
	}
	return out
}

func numbersText(keys []string, m map[string]int) string {
	out := []string{}
	for _, k := range keys {
		out = append(out, fmt.Sprintf("%s=%d", k, m[k]))
	}
	return strings.Join(out, " ")
}

// ParseHarm reads "3:Broken leg; 1:Battered".
func ParseHarm(s string) []Harm {
	out := []Harm{}
	for _, p := range list(s, ";") {
		lv, text, ok := strings.Cut(p, ":")
		if n := atoi(lv); ok && n >= 1 && n <= 4 {
			out = append(out, Harm{Level: n, Text: strings.TrimSpace(text)})
		} else {
			out = append(out, Harm{Level: 1, Text: p})
		}
	}
	return out
}

// HarmText writes harm back, worst first.
func HarmText(h []Harm) string {
	s := append([]Harm{}, h...)
	sort.SliceStable(s, func(a, b int) bool { return s[a].Level > s[b].Level })
	out := []string{}
	for _, x := range s {
		out = append(out, fmt.Sprintf("%d:%s", x.Level, strings.ReplaceAll(x.Text, ";", ",")))
	}
	return strings.Join(out, "; ")
}

// ParseProjects reads "Get the sword back=3/8; Learn the rite=0/6".
func ParseProjects(s string) []Project {
	out := []Project{}
	for _, p := range list(s, ";") {
		name, clock, _ := strings.Cut(p, "=")
		f, sz, _ := strings.Cut(clock, "/")
		pr := Project{Name: strings.TrimSpace(name), Filled: atoi(f), Size: atoi(sz)}
		if pr.Size <= 0 {
			pr.Size = 8
		}
		out = append(out, pr)
	}
	return out
}

// ProjectsText writes projects back.
func ProjectsText(ps []Project) string {
	out := []string{}
	for _, p := range ps {
		out = append(out, fmt.Sprintf("%s=%d/%d", strings.NewReplacer(";", ",", "=", "-").Replace(p.Name), p.Filled, p.Size))
	}
	return strings.Join(out, "; ")
}

func firstHeading(lines []string) string {
	for _, l := range lines {
		if strings.HasPrefix(l, "* ") {
			return strings.TrimSpace(l[2:])
		}
	}
	return ""
}

// Parse reads a character from an org file's lines.
func Parse(lines []string) (*Character, error) {
	p, _, _ := ttrpg.Drawer(lines, pfx, markChar)
	if p == nil {
		return nil, fmt.Errorf("no Blades in the Dark character here (no :BITD_PLAYBOOK: property)")
	}
	get := func(k string) string { return p[pfx+k] }
	c := &Character{
		Id: get("ID"), Name: get("NAME"), Alias: get("ALIAS"), Player: get("PLAYER"), Pronouns: get("PRONOUNS"),
		Look: get("LOOK"), Playbook: strings.ToLower(get("PLAYBOOK")), Heritage: get("HERITAGE"), HeritageNote: get("HERITAGE_NOTE"),
		Background: get("BACKGROUND"), BackgroundNote: get("BACKGROUND_NOTE"), Actions: ParseNumbers(get("ACTIONS")),
		Abilities: list(get("ABILITIES"), ";"), Friend: get("FRIEND"), Rival: get("RIVAL"), Vice: get("VICE"),
		Purveyor: get("PURVEYOR"), Crew: get("CREW_FILE"), Stress: atoi(get("STRESS")), Trauma: list(get("TRAUMA"), ","),
		Harm: ParseHarm(get("HARM")), Healing: atoi(get("HEALING")), ArmorUsed: list(strings.ToLower(get("ARMOR_USED")), ","),
		Load: atoi(get("LOAD")), Items: list(get("ITEMS"), ";"), Xp: ParseNumbers(get("XP")), Coin: atoi(get("COIN")),
		Stash: atoi(get("STASH")), Advances: atoi(get("ADVANCES")), Projects: ParseProjects(get("PROJECTS")),
		Image: get("IMAGE"), SheetSkin: get("SHEET_SKIN"),
	}
	if c.Name == "" {
		c.Name = firstHeading(lines)
	}
	return c, nil
}

// Props are the character's properties, in the order they are written.
func Props(c *Character) [][2]string {
	return [][2]string{
		{"ID", c.Id}, {"NAME", c.Name}, {"ALIAS", c.Alias}, {"PRONOUNS", c.Pronouns}, {"PLAYER", c.Player},
		{"PLAYBOOK", c.Playbook}, {"HERITAGE", c.Heritage}, {"HERITAGE_NOTE", c.HeritageNote},
		{"BACKGROUND", c.Background}, {"BACKGROUND_NOTE", c.BackgroundNote}, {"LOOK", c.Look},
		{"ACTIONS", numbersText(Actions, c.Actions)}, {"ABILITIES", strings.Join(c.Abilities, "; ")},
		{"FRIEND", c.Friend}, {"RIVAL", c.Rival}, {"VICE", c.Vice}, {"PURVEYOR", c.Purveyor}, {"CREW_FILE", c.Crew},
		{"STRESS", strconv.Itoa(c.Stress)}, {"TRAUMA", strings.Join(c.Trauma, ", ")}, {"HARM", HarmText(c.Harm)},
		{"HEALING", strconv.Itoa(c.Healing)}, {"ARMOR_USED", strings.Join(c.ArmorUsed, ", ")},
		{"LOAD", strconv.Itoa(c.Load)}, {"ITEMS", strings.Join(c.Items, "; ")},
		{"XP", numbersText(append(append([]string{}, Attributes...), "playbook"), c.Xp)},
		{"COIN", strconv.Itoa(c.Coin)}, {"STASH", strconv.Itoa(c.Stash)}, {"ADVANCES", strconv.Itoa(c.Advances)},
		{"PROJECTS", ProjectsText(c.Projects)}, {"IMAGE", c.Image}, {"SHEET_SKIN", c.SheetSkin},
	}
}

// StateKeys are the character properties play changes.
var StateKeys = map[string]bool{
	"STRESS": true, "TRAUMA": true, "HARM": true, "HEALING": true, "ARMOR_USED": true, "LOAD": true, "ITEMS": true,
	"XP": true, "COIN": true, "STASH": true, "PROJECTS": true, "IMAGE": true, "PRONOUNS": true, "SHEET_SKIN": true,
	"FRIEND": true, "RIVAL": true, "PURVEYOR": true, "LOOK": true, "ALIAS": true, "CREW_FILE": true,
	"HERITAGE_NOTE": true, "BACKGROUND_NOTE": true,
}

// PlayState is a character's state of play as properties.
func PlayState(c *Character) map[string]string {
	return map[string]string{
		"STRESS": strconv.Itoa(c.Stress), "TRAUMA": strings.Join(c.Trauma, ", "), "HARM": HarmText(c.Harm),
		"HEALING": strconv.Itoa(c.Healing), "ARMOR_USED": strings.Join(c.ArmorUsed, ", "), "LOAD": strconv.Itoa(c.Load),
		"ITEMS": strings.Join(c.Items, "; "), "XP": numbersText(append(append([]string{}, Attributes...), "playbook"), c.Xp),
		"COIN": strconv.Itoa(c.Coin), "STASH": strconv.Itoa(c.Stash), "PROJECTS": ProjectsText(c.Projects),
	}
}

// SetProps rewrites some of a character's BITD_ properties in place.
func SetProps(lines []string, set map[string]string) ([]string, error) {
	return ttrpg.SetProps(lines, pfx, markChar, set)
}

// SetCrewProps rewrites some of a crew's BITD_ properties in place.
func SetCrewProps(lines []string, set map[string]string) ([]string, error) {
	return ttrpg.SetProps(lines, pfx, markCrew, set)
}

// ---- the crew ------------------------------------------------------------------

// ParseCohorts reads "gang Thugs +Loyal -Wild harm=1 name=The Lads; expert Physicker".
func ParseCohorts(s string) []Cohort {
	out := []Cohort{}
	for _, p := range list(s, ";") {
		co := Cohort{Kind: "gang", Edges: []string{}, Flaws: []string{}}
		rest := p
		if i := strings.Index(rest, "name="); i >= 0 {
			co.Name = strings.TrimSpace(rest[i+5:])
			rest = rest[:i]
		}
		f := strings.Fields(rest)
		if len(f) > 0 && (f[0] == "gang" || f[0] == "expert") {
			co.Kind, f = f[0], f[1:]
		}
		typ := []string{}
		for _, w := range f {
			switch {
			case strings.HasPrefix(w, "+"):
				co.Edges = append(co.Edges, w[1:])
			case strings.HasPrefix(w, "-"):
				co.Flaws = append(co.Flaws, w[1:])
			case strings.HasPrefix(w, "harm="):
				co.Harm = atoi(w[5:])
			default:
				typ = append(typ, w)
			}
		}
		co.Type = strings.Join(typ, " ")
		out = append(out, co)
	}
	return out
}

// CohortsText writes cohorts back as ParseCohorts reads them.
func CohortsText(cs []Cohort) string {
	out := []string{}
	for _, c := range cs {
		w := []string{c.Kind, c.Type}
		for _, e := range c.Edges {
			w = append(w, "+"+strings.ReplaceAll(e, " ", "_"))
		}
		for _, f := range c.Flaws {
			w = append(w, "-"+strings.ReplaceAll(f, " ", "_"))
		}
		if c.Harm > 0 {
			w = append(w, fmt.Sprintf("harm=%d", c.Harm))
		}
		if c.Name != "" {
			w = append(w, "name="+c.Name)
		}
		out = append(out, strings.Join(w, " "))
	}
	return strings.Join(out, "; ")
}

// ParseFactions reads "The Watch=-1; The Copper Hands=+2".
func ParseFactions(s string) []Status {
	out := []Status{}
	for _, p := range list(s, ";") {
		if i := strings.LastIndex(p, "="); i > 0 {
			out = append(out, Status{Faction: strings.TrimSpace(p[:i]), Status: max(-3, min(3, atoi(p[i+1:])))})
		}
	}
	return out
}

// FactionsText writes statuses back.
func FactionsText(fs []Status) string {
	out := []string{}
	for _, f := range fs {
		out = append(out, fmt.Sprintf("%s=%+d", f.Faction, f.Status))
	}
	return strings.Join(out, "; ")
}

func upgradesText(m map[string]int) string {
	keys := []string{}
	for k, v := range m {
		if v > 0 {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	out := []string{}
	for _, k := range keys {
		out = append(out, fmt.Sprintf("%s=%d", k, m[k]))
	}
	return strings.Join(out, " ")
}

// ParseCrew reads a crew from an org file's lines.
func ParseCrew(lines []string) (*Crew, error) {
	p, _, _ := ttrpg.Drawer(lines, pfx, markCrew)
	if p == nil {
		return nil, fmt.Errorf("no Blades in the Dark crew here (no :BITD_CREW: property)")
	}
	get := func(k string) string { return p[pfx+k] }
	c := &Crew{Id: get("ID"), Name: get("NAME"), Kind: strings.ToLower(get("CREW")), Reputation: get("REPUTATION"),
		Lair: get("LAIR"), HuntingGrounds: get("HUNTING_GROUNDS"), Operation: get("OPERATION"), Tier: atoi(get("TIER")),
		Hold: strings.ToLower(get("HOLD")), Rep: atoi(get("REP")), Turf: atoi(get("TURF")), Heat: atoi(get("HEAT")),
		Wanted: atoi(get("WANTED")), Coin: atoi(get("COIN")), Xp: atoi(get("XP")), Abilities: list(get("ABILITIES"), ";"),
		Upgrades: ParseNumbers(get("UPGRADES")), Claims: list(get("CLAIMS"), ";"), Cohorts: ParseCohorts(get("COHORTS")),
		Contact: get("CONTACT"), Factions: ParseFactions(get("FACTIONS")), Members: list(get("MEMBERS"), ";"), Image: get("IMAGE")}
	if c.Name == "" {
		c.Name = firstHeading(lines)
	}
	return c, nil
}

// CrewProps are the crew's properties, in the order they are written.
func CrewProps(c *Crew) [][2]string {
	return [][2]string{
		{"ID", c.Id}, {"NAME", c.Name}, {"CREW", c.Kind}, {"REPUTATION", c.Reputation}, {"LAIR", c.Lair},
		{"HUNTING_GROUNDS", c.HuntingGrounds}, {"OPERATION", c.Operation}, {"TIER", strconv.Itoa(c.Tier)},
		{"HOLD", c.Hold}, {"REP", strconv.Itoa(c.Rep)}, {"TURF", strconv.Itoa(c.Turf)}, {"HEAT", strconv.Itoa(c.Heat)},
		{"WANTED", strconv.Itoa(c.Wanted)}, {"COIN", strconv.Itoa(c.Coin)}, {"XP", strconv.Itoa(c.Xp)},
		{"ABILITIES", strings.Join(c.Abilities, "; ")}, {"UPGRADES", upgradesText(c.Upgrades)},
		{"CLAIMS", strings.Join(c.Claims, "; ")}, {"COHORTS", CohortsText(c.Cohorts)}, {"CONTACT", c.Contact},
		{"FACTIONS", FactionsText(c.Factions)}, {"MEMBERS", strings.Join(c.Members, "; ")}, {"IMAGE", c.Image},
	}
}

// CrewStateKeys are the crew properties play changes.
var CrewStateKeys = map[string]bool{
	"TIER": true, "HOLD": true, "REP": true, "TURF": true, "HEAT": true, "WANTED": true, "COIN": true, "XP": true,
	"CLAIMS": true, "COHORTS": true, "FACTIONS": true, "MEMBERS": true, "IMAGE": true, "LAIR": true,
	"HUNTING_GROUNDS": true, "CONTACT": true, "REPUTATION": true, "UPGRADES": true, "ABILITIES": true,
}

// CrewPlayState is the crew's state of play as properties.
func CrewPlayState(c *Crew) map[string]string {
	return map[string]string{
		"TIER": strconv.Itoa(c.Tier), "HOLD": c.Hold, "REP": strconv.Itoa(c.Rep), "TURF": strconv.Itoa(c.Turf),
		"HEAT": strconv.Itoa(c.Heat), "WANTED": strconv.Itoa(c.Wanted), "COIN": strconv.Itoa(c.Coin),
		"XP": strconv.Itoa(c.Xp), "COHORTS": CohortsText(c.Cohorts),
	}
}

// ---- whole files ---------------------------------------------------------------

func cell(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "|", "\\vert{}"), "\n", " ")
}

func dots(n, of int) string {
	return strings.Repeat("●", max(n, 0)) + strings.Repeat("○", max(of-n, 0))
}

// summaryLine is the line under the heading.
func summaryLine(s *Sheet) string {
	parts := []string{s.PlaybookName}
	if s.Heritage != "" {
		parts = append(parts, s.Heritage)
	}
	if s.Background != "" {
		parts = append(parts, s.Background)
	}
	line := strings.Join(parts, ", ")
	if s.Character.Alias != "" {
		line = "\"" + s.Character.Alias + "\": " + line
	}
	return line + "."
}

var generated = map[string]bool{"Actions": true, "Special abilities": true, "Crew abilities": true, "Upgrades": true}

func sections(s *Sheet) []string {
	out := []string{"** Actions", "| Attribute | Action | Rating |", "|-----------+--------+--------|"}
	for _, a := range s.Attributes {
		for i, ac := range a.Actions {
			at := ""
			if i == 0 {
				at = fmt.Sprintf("%s %d", a.Name, a.Rating)
			}
			out = append(out, fmt.Sprintf("| %s | %s | %s |", at, ac.Name, dots(ac.Dots, 4)))
		}
	}
	out = append(out, "", "** Special abilities")
	for _, a := range s.Abilities {
		if !a.Have {
			continue
		}
		out = append(out, "- "+a.Name+" :: "+a.Text)
	}
	return append(out, "")
}

// Org writes a whole character file.
func Org(c *Character, r *Rules) string {
	s := Compute(c, r)
	lines := []string{"#+TITLE: " + c.Name, "#+RULESET: bitd", "#+STARTUP: showeverything", "#+FILETAGS: :ttrpg:character:", "", "* " + c.Name}
	lines = append(lines, ttrpg.DrawerLines(pfx, "  ", Props(c))...)
	lines = append(lines, "", summaryLine(s), "")
	lines = append(lines, sections(s)...)
	lines = append(lines, "** Story")
	if c.HeritageNote != "" {
		lines = append(lines, "- Family :: "+c.HeritageNote)
	}
	if c.BackgroundNote != "" {
		lines = append(lines, "- Before the crew :: "+c.BackgroundNote)
	}
	if c.Vice != "" {
		v := s.Vice
		if c.Purveyor != "" {
			v += ", at " + c.Purveyor
		}
		lines = append(lines, "- Vice :: "+v)
	}
	lines = append(lines, "", "** Notes", "")
	return strings.Join(lines, "\n") + "\n"
}

// Refresh rewrites a character file's drawer and generated sections.
func Refresh(lines []string, c *Character, r *Rules) []string {
	_, start, end := ttrpg.Drawer(lines, pfx, markChar)
	if start < 0 {
		return strings.Split(strings.TrimRight(Org(c, r), "\n"), "\n")
	}
	return refresh(lines, start, end, ttrpg.DrawerLines(pfx, indentOf(lines[start]), Props(c)), sections(Compute(c, r)))
}

func indentOf(l string) string {
	return l[:len(l)-len(strings.TrimLeft(l, " \t"))]
}

func refresh(lines []string, start, end int, drawer, gen []string) []string {
	out := append([]string{}, lines[:start]...)
	out = append(out, drawer...)
	kept := []string{}
	placed, skip := false, false
	for _, l := range lines[end+1:] {
		if strings.HasPrefix(l, "** ") {
			skip = generated[strings.TrimSpace(strings.TrimPrefix(l, "** "))]
			if skip && !placed {
				kept = append(kept, gen...)
				placed = true
			}
		} else if strings.HasPrefix(l, "* ") {
			skip = false
		}
		if !skip {
			kept = append(kept, l)
		}
	}
	if !placed {
		kept = append(append([]string{""}, gen...), kept...)
	}
	return append(out, kept...)
}

func crewSections(s *CrewSheet) []string {
	out := []string{"** Crew abilities"}
	for _, a := range s.Abilities {
		if a.Have {
			out = append(out, "- "+a.Name+" :: "+a.Text)
		}
	}
	out = append(out, "", "** Upgrades")
	for _, u := range s.Upgrades {
		if u.Have > 0 {
			out = append(out, fmt.Sprintf("- %s (%s) :: %s", u.Name, dots(u.Have, u.Boxes), u.Text))
		}
	}
	return append(out, "")
}

// CrewOrg writes a whole crew file.
func CrewOrg(c *Crew, r *Rules) string {
	s := ComputeCrew(c, r)
	lines := []string{"#+TITLE: " + c.Name, "#+RULESET: bitd", "#+STARTUP: showeverything", "#+FILETAGS: :ttrpg:crew:", "", "* " + c.Name}
	lines = append(lines, ttrpg.DrawerLines(pfx, "  ", CrewProps(c))...)
	desc := s.KindName
	if c.Reputation != "" {
		desc = c.Reputation + " " + desc
	}
	lines = append(lines, "", fmt.Sprintf("%s, Tier %d, %s hold.", desc, c.Tier, s.Hold), "")
	lines = append(lines, crewSections(s)...)
	lines = append(lines, "** Lair and hunting grounds")
	if c.Lair != "" {
		lines = append(lines, "- Lair :: "+c.Lair)
	}
	if c.HuntingGrounds != "" {
		lines = append(lines, "- Hunting grounds :: "+c.HuntingGrounds)
	}
	if c.Operation != "" {
		lines = append(lines, "- Favoured operation :: "+c.Operation)
	}
	lines = append(lines, "", "** Scores", "", "** Notes", "")
	return strings.Join(lines, "\n") + "\n"
}

// RefreshCrew rewrites a crew file's drawer and generated sections.
func RefreshCrew(lines []string, c *Crew, r *Rules) []string {
	_, start, end := ttrpg.Drawer(lines, pfx, markCrew)
	if start < 0 {
		return strings.Split(strings.TrimRight(CrewOrg(c, r), "\n"), "\n")
	}
	return refresh(lines, start, end, ttrpg.DrawerLines(pfx, indentOf(lines[start]), CrewProps(c)), crewSections(ComputeCrew(c, r)))
}
