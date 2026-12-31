package daggerheart

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

// A Daggerheart character is an org file like a D&D one: a heading whose
// property drawer holds every choice (DH_ properties), then sections the
// engine writes from them (traits, features, domain cards) and sections that
// are the player's (background, connections, notes), which a refresh keeps.
//
//	#+TITLE: Wren
//	#+RULESET: daggerheart
//	#+FILETAGS: :ttrpg:character:
//
//	* Wren
//	  :PROPERTIES:
//	  :DH_CLASS:       bard
//	  :DH_LEVEL_2:     experience=Fast Talker; traits=presence,finesse; hp; card=...
//	  ...
//
// A level's choices are one line each (DH_LEVEL_N), in words a person can
// read and fix by hand.

// Property names.
const (
	pfx = "DH_"
)

// Keys the sheet's description box uses.
var LookKeys = []string{"clothes", "eyes", "body", "skin", "attitude"}

var propLine = regexp.MustCompile(`^\s*:([A-Za-z0-9_\-]+):\s?(.*)$`)

// IsCharacter says whether an org file's lines are a Daggerheart character.
func IsCharacter(lines []string) bool {
	for _, l := range lines {
		if m := propLine.FindStringSubmatch(l); m != nil && strings.EqualFold(m[1], pfx+"CLASS") {
			return true
		}
	}
	return false
}

// Properties reads the first property drawer that holds DH_ properties.
func Properties(lines []string) (map[string]string, int, int) {
	start, end := -1, -1
	props := map[string]string{}
	for i, l := range lines {
		t := strings.TrimSpace(l)
		if strings.EqualFold(t, ":PROPERTIES:") {
			start = i
			props = map[string]string{}
			continue
		}
		if start >= 0 && strings.EqualFold(t, ":END:") {
			end = i
			if _, ok := props[pfx+"CLASS"]; ok {
				return props, start, end
			}
			start = -1
			continue
		}
		if start >= 0 {
			if m := propLine.FindStringSubmatch(l); m != nil {
				props[strings.ToUpper(m[1])] = strings.TrimSpace(m[2])
			}
		}
	}
	return nil, -1, -1
}

func list(s string, sep string) []string {
	out := []string{}
	for _, p := range strings.Split(s, sep) {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func atoi(s string) int {
	n, _ := strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(s), "+")))
	return n
}

// Parse reads a character from an org file's lines.
func Parse(lines []string) (*Character, error) {
	p, _, _ := Properties(lines)
	if p == nil {
		return nil, fmt.Errorf("no Daggerheart character here (no :DH_CLASS: property)")
	}
	get := func(k string) string { return p[pfx+k] }
	c := &Character{
		Id: get("ID"), Name: get("NAME"), Pronouns: get("PRONOUNS"), Player: get("PLAYER"),
		Level: atoi(get("LEVEL")), Class: get("CLASS"), Subclass: get("SUBCLASS"),
		Ancestry: get("ANCESTRY"), Ancestry2: get("ANCESTRY2"), Community: get("COMMUNITY"),
		Traits: map[string]int{}, Experiences: list(get("EXPERIENCES"), ";"),
		Cards: list(get("CARDS"), ","), Vault: list(get("VAULT"), ","),
		Primary: get("PRIMARY"), Secondary: get("SECONDARY"), Armor: get("ARMOR"),
		Spare: list(get("SPARE"), ","), Inventory: list(get("INVENTORY"), ";"), ClassItem: get("CLASS_ITEM"),
		Gold:     Gold{Handfuls: atoi(get("HANDFULS")), Bags: atoi(get("BAGS")), Chests: atoi(get("CHESTS"))},
		HPMarked: atoi(get("HP_MARKED")), StressMarked: atoi(get("STRESS_MARKED")), Hope: atoi(get("HOPE")),
		ArmorMarked: atoi(get("ARMOR_MARKED")), Scars: atoi(get("SCARS")), ShortRests: atoi(get("SHORT_RESTS")),
		Conditions: list(get("CONDITIONS"), ","), Image: get("IMAGE"), Look: map[string]string{},
		SheetSkin: get("SHEET_SKIN"),
		Choices:   ParseChoices(get("CHOICES")), Res: map[string]string{},
	}
	for _, k := range ResourceKeys {
		if v := get(k); v != "" {
			c.Res[k] = v
		}
	}
	if c.Level < 1 {
		c.Level = 1
	}
	if c.Name == "" {
		for _, l := range lines {
			if strings.HasPrefix(l, "* ") {
				c.Name = strings.TrimSpace(l[2:])
				break
			}
		}
	}
	for _, t := range TraitOrder {
		c.Traits[t] = atoi(get(strings.ToUpper(t)))
	}
	for _, k := range LookKeys {
		if v := get(strings.ToUpper(k)); v != "" {
			c.Look[k] = v
		}
	}
	for k, v := range p {
		if !strings.HasPrefix(k, pfx+"LEVEL_") {
			continue
		}
		lv := atoi(strings.TrimPrefix(k, pfx+"LEVEL_"))
		if lv < 2 || lv > 10 {
			continue
		}
		c.Levels = append(c.Levels, ParseClimb(lv, v))
	}
	sort.Slice(c.Levels, func(a, b int) bool { return c.Levels[a].Level < c.Levels[b].Level })
	return c, nil
}

// ParseClimb reads one DH_LEVEL_N line:
//
//	experience=Fast Talker; traits=presence,finesse; hp; card=book-of-ava; swap=a>b
//
// A Beastbound Ranger's line also has companionexp=Expert Climber and
// companion=intelligent,Scout (an upgrade and what it went to).
//
// The extra card advancement is extracard=, as card= is the level's own.
// An advancement with no picks is its bare id; multiclass is
// multiclass=class,domain,subclass.
func ParseClimb(lv int, s string) Climb {
	c := Climb{Level: lv}
	for _, part := range list(s, ";") {
		k, v, _ := strings.Cut(part, "=")
		k, v = strings.ToLower(strings.TrimSpace(k)), strings.TrimSpace(v)
		switch k {
		case "experience":
			c.Experience = v
		case "card":
			c.Card = v
		case "swap":
			a, b, _ := strings.Cut(v, ">")
			c.ExchangeOut, c.ExchangeIn = strings.TrimSpace(a), strings.TrimSpace(b)
		case "companionexp":
			c.CompanionExp = v
		case "companion":
			l := list(v, ",")
			if len(l) > 0 {
				c.Companion = Taken{Id: l[0], Picks: l[1:]}
			}
		default:
			if k == "extracard" {
				k = AdvCard
			}
			t := Taken{Id: k}
			if v != "" {
				t.Picks = list(v, ",")
			}
			c.Advancements = append(c.Advancements, t)
		}
	}
	return c
}

// ClimbText writes a level's choices back as ParseClimb reads them.
func ClimbText(c Climb) string {
	parts := []string{}
	if c.Experience != "" {
		parts = append(parts, "experience="+c.Experience)
	}
	for _, a := range c.Advancements {
		id := a.Id
		if id == AdvCard {
			id = "extracard" // card= is the level's own card
		}
		if len(a.Picks) > 0 {
			parts = append(parts, id+"="+strings.Join(a.Picks, ","))
		} else {
			parts = append(parts, a.Id)
		}
	}
	if c.Card != "" {
		parts = append(parts, "card="+c.Card)
	}
	if c.ExchangeOut != "" && c.ExchangeIn != "" {
		parts = append(parts, "swap="+c.ExchangeOut+">"+c.ExchangeIn)
	}
	if c.CompanionExp != "" {
		parts = append(parts, "companionexp="+c.CompanionExp)
	}
	if c.Companion.Id != "" {
		parts = append(parts, "companion="+strings.Join(append([]string{c.Companion.Id}, c.Companion.Picks...), ","))
	}
	return strings.Join(parts, "; ")
}

// Props are the character's properties, in the order they are written.
func Props(c *Character) [][2]string {
	out := [][2]string{
		{"ID", c.Id}, {"NAME", c.Name}, {"PRONOUNS", c.Pronouns}, {"PLAYER", c.Player},
		{"LEVEL", strconv.Itoa(c.Level)}, {"CLASS", c.Class}, {"SUBCLASS", c.Subclass},
		{"ANCESTRY", c.Ancestry}, {"ANCESTRY2", c.Ancestry2}, {"COMMUNITY", c.Community},
	}
	for _, t := range TraitOrder {
		out = append(out, [2]string{strings.ToUpper(t), fmt.Sprintf("%+d", c.Traits[t])})
	}
	out = append(out,
		[2]string{"EXPERIENCES", strings.Join(c.Experiences, "; ")},
		[2]string{"CARDS", strings.Join(c.Cards, ", ")},
		[2]string{"VAULT", strings.Join(c.Vault, ", ")},
		[2]string{"PRIMARY", c.Primary}, [2]string{"SECONDARY", c.Secondary}, [2]string{"ARMOR", c.Armor},
		[2]string{"SPARE", strings.Join(c.Spare, ", ")},
		[2]string{"CLASS_ITEM", c.ClassItem},
		[2]string{"INVENTORY", strings.Join(c.Inventory, "; ")},
		[2]string{"HANDFULS", strconv.Itoa(c.Gold.Handfuls)}, [2]string{"BAGS", strconv.Itoa(c.Gold.Bags)}, [2]string{"CHESTS", strconv.Itoa(c.Gold.Chests)},
	)
	out = append(out, [2]string{"CHOICES", ChoicesText(c.Choices)})
	for _, lv := range c.Levels {
		out = append(out, [2]string{fmt.Sprintf("LEVEL_%d", lv.Level), ClimbText(lv)})
	}
	out = append(out,
		[2]string{"HP_MARKED", strconv.Itoa(c.HPMarked)}, [2]string{"STRESS_MARKED", strconv.Itoa(c.StressMarked)},
		[2]string{"HOPE", strconv.Itoa(c.Hope)}, [2]string{"ARMOR_MARKED", strconv.Itoa(c.ArmorMarked)},
		[2]string{"SCARS", strconv.Itoa(c.Scars)}, [2]string{"SHORT_RESTS", strconv.Itoa(c.ShortRests)},
		[2]string{"CONDITIONS", strings.Join(c.Conditions, ", ")},
	)
	for _, k := range ResourceKeys {
		if v := c.Res[k]; v != "" {
			out = append(out, [2]string{k, v})
		}
	}
	for _, k := range LookKeys {
		out = append(out, [2]string{strings.ToUpper(k), c.Look[k]})
	}
	out = append(out, [2]string{"IMAGE", c.Image})
	// Written only once chosen, as DND_SHEET_SKIN is.
	if c.SheetSkin != "" {
		out = append(out, [2]string{"SHEET_SKIN", c.SheetSkin})
	}
	return out
}

// drawer writes the property drawer at an indent.
func drawer(c *Character, indent string) []string {
	props := Props(c)
	w := 0
	for _, p := range props {
		if n := len(pfx+p[0]) + 2; n > w {
			w = n
		}
	}
	out := []string{indent + ":PROPERTIES:"}
	for _, p := range props {
		k := ":" + pfx + p[0] + ":"
		out = append(out, strings.TrimRight(fmt.Sprintf("%s%-*s %s", indent, w+1, k, p[1]), " "))
	}
	return append(out, indent+":END:")
}

// The sections the engine owns. A refresh rewrites them; everything else
// under the character's heading is the player's and is kept.
var generated = map[string]bool{"Traits": true, "Defense": true, "Weapons & Armor": true, "Features": true, "Domain Cards": true, "Experiences": true}

// Org writes a whole character file.
func Org(c *Character, r *Rules) string {
	s := Compute(c, r)
	lines := []string{
		"#+TITLE: " + c.Name,
		"#+RULESET: daggerheart",
		"#+STARTUP: showeverything",
		"#+FILETAGS: :ttrpg:character:",
		"",
		"* " + c.Name,
	}
	lines = append(lines, drawer(c, "  ")...)
	lines = append(lines, "", summaryLine(s), "")
	lines = append(lines, sections(s, r)...)
	lines = append(lines, playerSections(s)...)
	return strings.Join(lines, "\n") + "\n"
}

func summaryLine(s *Sheet) string {
	line := strings.TrimSpace(s.Heritage + ", " + s.ClassLine)
	if len(s.DomainNames) > 0 {
		line += ". Domains: " + strings.Join(s.DomainNames, " & ")
	}
	return strings.Trim(line, ", ") + "."
}

// sections are the generated sections, as org.
func sections(s *Sheet, r *Rules) []string {
	out := []string{"** Traits", "| Trait | Mod | Verbs |", "|-------+-----+-------|"}
	for _, t := range TraitOrder {
		mark := ""
		if s.TraitMarked[t] {
			mark = " ✓"
		}
		out = append(out, fmt.Sprintf("| %s%s | %+d | %s |", TraitNames[t], mark, s.Traits[t], strings.Join(TraitVerbs[t], ", ")))
	}
	out = append(out, "",
		"** Defense",
		fmt.Sprintf("- Evasion :: %d", s.Evasion),
		fmt.Sprintf("- Armor :: %d slots (%s)", s.ArmorSlots, orNone(s.ArmorName)),
		fmt.Sprintf("- Damage thresholds :: Minor < %d ≤ Major < %d ≤ Severe", s.Major, s.Severe),
		fmt.Sprintf("- Hit Points :: %d · Stress :: %d · Hope :: %d", s.HPMax, s.StressMax, s.HopeMax),
		fmt.Sprintf("- Proficiency :: %d", s.Proficiency),
		"",
		"** Experiences")
	for _, e := range s.Experiences {
		out = append(out, fmt.Sprintf("- %s :: +%d", e.Name, e.Bonus))
	}
	out = append(out, "", "** Weapons & Armor", "| Weapon | Trait | Range | Damage | Feature |", "|--------+-------+-------+--------+---------|")
	for _, a := range s.Attacks {
		tn := TraitNames[a.Trait]
		if tn == "" {
			tn = a.Trait
		}
		out = append(out, fmt.Sprintf("| %s | %s %+d | %s | %s | %s |", cell(a.Name+slotWord(a.Slot)), tn, a.Mod, a.Range, a.Damage, cell(a.Feature)))
	}
	if s.ArmorName != "" {
		out = append(out, "", fmt.Sprintf("Armor: %s, base thresholds %d/%d, score %d. %s", s.ArmorName, s.Major-s.Level, s.Severe-s.Level, s.ArmorScore, s.ArmorFeature))
	}
	out = append(out, "", "** Features")
	for _, f := range s.Features {
		out = append(out, fmt.Sprintf("*** %s (%s)", f.Name, f.Source))
		if f.Choice != "" {
			out = append(out, "/Chosen: "+f.Choice+"/")
		}
		out = append(out, f.Text, "")
	}
	out = append(out, "** Domain Cards")
	for _, cd := range append(append([]SheetCard{}, s.Loadout...), s.VaultCards...) {
		where := ""
		if cd.Vault {
			where = " :vault:"
		}
		out = append(out, fmt.Sprintf("*** %s · level %d %s %s · recall %d%s", cd.Name, cd.Level, cd.DomainName, cd.Type, cd.Recall, where), cd.Text, "")
	}
	return out
}

func slotWord(slot string) string {
	if slot == "secondary" {
		return " (secondary)"
	}
	if slot == "spare" {
		return " (inventory)"
	}
	return ""
}

func cell(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "|", "\\vert{}"), "\n", " ")
}

func orNone(s string) string {
	if s == "" {
		return "unarmored"
	}
	return s
}

// playerSections are the sections a new character starts with for the
// player to fill in: the class's background and connection questions.
func playerSections(s *Sheet) []string {
	out := []string{"** Background"}
	for _, q := range s.Questions {
		out = append(out, "- "+strings.TrimPrefix(q, "- "))
	}
	out = append(out, "", "** Connections")
	for _, q := range s.Connections {
		out = append(out, "- "+strings.TrimPrefix(q, "- "))
	}
	return append(out, "", "** Inventory", "", "** Notes", "")
}

// Refresh rewrites a character file's drawer and generated sections from
// the character, keeping the rest of the file (its header, the player's
// sections) as written. Used after a level-up or an edit to the choices.
func Refresh(lines []string, c *Character, r *Rules) []string {
	_, start, end := Properties(lines)
	if start < 0 {
		return strings.Split(strings.TrimRight(Org(c, r), "\n"), "\n")
	}
	indent := lines[start][:len(lines[start])-len(strings.TrimLeft(lines[start], " \t"))]
	out := append([]string{}, lines[:start]...)
	out = append(out, drawer(c, indent)...)
	rest := lines[end+1:]
	// The summary line straight after the drawer is ours too.
	i := 0
	for i < len(rest) && strings.TrimSpace(rest[i]) == "" {
		i++
	}
	if i < len(rest) && !strings.HasPrefix(rest[i], "*") {
		rest = rest[i+1:]
	}
	s := Compute(c, r)
	out = append(out, "", summaryLine(s), "")
	// Drop our old sections, put the new ones where the first one was.
	kept := []string{}
	placed := false
	skip := false
	for _, l := range rest {
		if strings.HasPrefix(l, "** ") {
			title := strings.TrimSpace(strings.TrimPrefix(l, "** "))
			skip = generated[title]
			if skip && !placed {
				kept = append(kept, sections(s, r)...)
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
		kept = append(sections(s, r), kept...)
	}
	return append(out, kept...)
}

// SetProps rewrites some DH_ properties in place (the play state a sheet
// changes as it is played: HP_MARKED, HOPE...), adding any missing ones at
// the end of the drawer. Lines elsewhere are untouched.
func SetProps(lines []string, set map[string]string) ([]string, error) {
	_, start, end := Properties(lines)
	if start < 0 {
		return nil, fmt.Errorf("no Daggerheart character here")
	}
	out := append([]string{}, lines...)
	done := map[string]bool{}
	// The column values start at, from the drawer's lines that have one: a
	// line written empty has lost its padding, and an added line has none.
	col := 0
	for i := start + 1; i < end; i++ {
		if m := propLine.FindStringSubmatch(out[i]); m != nil {
			head := strings.Index(out[i], ":"+m[1]+":") + len(m[1]) + 2
			if rest := out[i][head:]; strings.TrimSpace(rest) != "" {
				c := head + len(rest) - len(strings.TrimLeft(rest, " "))
				if c > col {
					col = c
				}
			}
		}
	}
	padTo := func(head string) string {
		if n := utf8.RuneCountInString(head); col > n {
			return strings.Repeat(" ", col-n)
		}
		return " "
	}
	for i := start + 1; i < end; i++ {
		m := propLine.FindStringSubmatch(out[i])
		if m == nil {
			continue
		}
		k := strings.ToUpper(m[1])
		v, ok := set[strings.TrimPrefix(k, pfx)]
		if !ok || !strings.HasPrefix(k, pfx) {
			continue
		}
		// keep the column the value starts in
		head := out[i][:strings.Index(out[i], ":"+m[1]+":")+len(m[1])+2]
		pad := padTo(head)
		if rest := out[i][len(head):]; strings.TrimSpace(rest) != "" {
			// keep the line's own column when it has one
			if p := rest[:len(rest)-len(strings.TrimLeft(rest, " "))]; p != "" {
				pad = p
			}
		}
		out[i] = strings.TrimRight(head+pad+v, " ")
		done[k] = true
	}
	indent := out[start][:len(out[start])-len(strings.TrimLeft(out[start], " \t"))]
	add := []string{}
	keys := []string{}
	for k := range set {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if !done[pfx+k] {
			head := fmt.Sprintf("%s:%s%s:", indent, pfx, k)
			add = append(add, strings.TrimRight(head+padTo(head)+set[k], " "))
		}
	}
	if len(add) > 0 {
		out = append(out[:end], append(add, out[end:]...)...)
	}
	return out, nil
}
