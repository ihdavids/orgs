package pf2e

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/ihdavids/orgs/internal/common/ttrpg"
)

// A Pathfinder character is an org file like the other games': a heading
// whose property drawer holds every choice (PF_ properties), then sections
// the engine writes from them and sections that are the player's.
//
//	#+TITLE: Ezren
//	#+RULESET: pf2e
//	#+FILETAGS: :ttrpg:character:
//
//	* Ezren
//	  :PROPERTIES:
//	  :PF_CLASS:     wizard
//	  :PF_BOOSTS:    ancestry=int; background=int,dex; free=int,con,dex,wis
//	  :PF_LEVEL_1:   ancestry=natural-ambition; spells=shield,...
//	  :PF_LEVEL_2:   class=reach-spell; skill=recognize-spell
//	  :PF_LEVEL_3:   increase=arcana; general=toughness
//	  ...
//
// A level's choices are one line each, in words a person can read and fix.

const pfx = "PF_"

// IsCharacter says whether an org file's lines are a Pathfinder character.
func IsCharacter(lines []string) bool {
	p, _, _ := ttrpg.Drawer(lines, pfx, "CLASS")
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
	p, _, _ := ttrpg.Drawer(lines, pfx, "CLASS")
	if p == nil {
		return nil, fmt.Errorf("no Pathfinder character here (no :PF_CLASS: property)")
	}
	get := func(k string) string { return p[pfx+k] }
	c := &Character{
		Id: get("ID"), Name: get("NAME"), Player: get("PLAYER"), Pronouns: get("PRONOUNS"), Level: atoi(get("LEVEL")),
		Ancestry: get("ANCESTRY"), Heritage: get("HERITAGE"), Background: get("BACKGROUND"), Class: get("CLASS"),
		Key: get("KEY"), Deity: get("DEITY"),
		Skills: list(get("SKILLS"), ","), Lore: list(get("LORE"), ","), Languages: list(get("LANGUAGES"), ","),
		Choices: ParseChoices(get("CHOICES")),
		Weapons: list(get("WEAPONS"), ";"), Armor: get("ARMOR"), Shield: get("SHIELD"),
		Inventory: list(get("INVENTORY"), ";"), Coins: ParseCoins(get("COINS")),
		Damage: atoi(get("DAMAGE")), TempHP: atoi(get("TEMP_HP")), HeroPoints: atoi(get("HERO")),
		Dying: atoi(get("DYING")), Wounded: atoi(get("WOUNDED")), Doomed: atoi(get("DOOMED")),
		Conditions: list(get("CONDITIONS"), ","), FocusSpent: atoi(get("FOCUS_SPENT")),
		SlotsUsed: parseSlots(get("SLOTS_USED")), Prepared: parsePrepared(get("PREPARED")),
		ShieldDamage: atoi(get("SHIELD_DAMAGE")), Image: get("IMAGE"),
		SheetSkin: get("SHEET_SKIN"),
	}
	b := ParseChoices(get("BOOSTS"))
	c.AncestryBoosts, c.BackgroundBoosts, c.FreeBoosts = list(b["ancestry"], ","), list(b["background"], ","), list(b["free"], ",")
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
	for k, v := range p {
		if !strings.HasPrefix(k, pfx+"LEVEL_") {
			continue
		}
		lv := atoi(strings.TrimPrefix(k, pfx+"LEVEL_"))
		if lv < 1 || lv > 20 {
			continue
		}
		c.Levels = append(c.Levels, ParseClimb(lv, v))
	}
	sort.Slice(c.Levels, func(a, b int) bool { return c.Levels[a].Level < c.Levels[b].Level })
	return c, nil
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

// ChoicesText writes them back, in key order.
func ChoicesText(m map[string]string) string {
	keys := []string{}
	for k, v := range m {
		if v != "" {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	out := []string{}
	for _, k := range keys {
		out = append(out, k+"="+m[k])
	}
	return strings.Join(out, "; ")
}

// ParseClimb reads one PF_LEVEL_N line: "boosts=str,dex,con,wis;
// increase=athletics; ancestry=…; class=…; skill=…; general=…; spells=a,b".
func ParseClimb(lv int, s string) Climb {
	c := Climb{Level: lv, Feats: map[string]string{}}
	for k, v := range ParseChoices(s) {
		switch k {
		case "boosts":
			c.Boosts = list(v, ",")
		case "increase":
			c.Skill = v
		case "spells":
			c.Spells = list(v, ",")
		default:
			if has(FeatSlots, k) {
				c.Feats[k] = v
			}
		}
	}
	return c
}

// ClimbText writes a level's choices back as ParseClimb reads them.
func ClimbText(c Climb) string {
	out := []string{}
	if len(c.Boosts) > 0 {
		out = append(out, "boosts="+strings.Join(c.Boosts, ","))
	}
	if c.Skill != "" {
		out = append(out, "increase="+c.Skill)
	}
	for _, slot := range FeatSlots {
		if v := c.Feats[slot]; v != "" {
			out = append(out, slot+"="+v)
		}
	}
	if len(c.Spells) > 0 {
		out = append(out, "spells="+strings.Join(c.Spells, ","))
	}
	return strings.Join(out, "; ")
}

// ParseCoins reads "12 gp 5 sp".
func ParseCoins(s string) Coins {
	c := Coins{}
	f := strings.Fields(strings.ToLower(strings.ReplaceAll(s, ",", " ")))
	for i := 0; i+1 < len(f); i += 2 {
		n := atoi(f[i])
		switch f[i+1] {
		case "pp":
			c.PP = n
		case "gp":
			c.GP = n
		case "sp":
			c.SP = n
		case "cp":
			c.CP = n
		}
	}
	return c
}

func (c Coins) String() string {
	out := []string{}
	for _, x := range []struct {
		n int
		w string
	}{{c.PP, "pp"}, {c.GP, "gp"}, {c.SP, "sp"}, {c.CP, "cp"}} {
		if x.n != 0 {
			out = append(out, fmt.Sprintf("%d %s", x.n, x.w))
		}
	}
	if len(out) == 0 {
		return "0 gp"
	}
	return strings.Join(out, " ")
}

// GPToCoins writes an amount of gold as coins, the fewest of them (no
// platinum: a purse is kept in gold).
func GPToCoins(gp float64) Coins {
	cp := int(gp*100 + 0.5)
	return Coins{GP: cp / 100, SP: cp % 100 / 10, CP: cp % 10}
}

func parseSlots(s string) map[int]int {
	out := map[int]int{}
	for _, part := range strings.Fields(strings.ReplaceAll(s, ",", " ")) {
		if k, v, ok := strings.Cut(part, ":"); ok {
			out[atoi(k)] = atoi(v)
		}
	}
	return out
}

// SlotsText writes used slots as "1:2 2:1".
func SlotsText(m map[int]int) string {
	keys := []int{}
	for k, v := range m {
		if v > 0 {
			keys = append(keys, k)
		}
	}
	sort.Ints(keys)
	out := []string{}
	for _, k := range keys {
		out = append(out, fmt.Sprintf("%d:%d", k, m[k]))
	}
	return strings.Join(out, " ")
}

func parsePrepared(s string) map[int][]string {
	out := map[int][]string{}
	for k, v := range ParseChoices(s) {
		out[atoi(k)] = list(v, ",")
	}
	return out
}

// PreparedText writes prepared spells as "0=shield,light; 1=fear".
func PreparedText(m map[int][]string) string {
	keys := []int{}
	for k, v := range m {
		if len(v) > 0 {
			keys = append(keys, k)
		}
	}
	sort.Ints(keys)
	out := []string{}
	for _, k := range keys {
		out = append(out, fmt.Sprintf("%d=%s", k, strings.Join(m[k], ",")))
	}
	return strings.Join(out, "; ")
}

// Props are the character's properties, in the order they are written.
func Props(c *Character) [][2]string {
	boosts := ChoicesText(map[string]string{"ancestry": strings.Join(c.AncestryBoosts, ","),
		"background": strings.Join(c.BackgroundBoosts, ","), "free": strings.Join(c.FreeBoosts, ",")})
	out := [][2]string{
		{"ID", c.Id}, {"NAME", c.Name}, {"PRONOUNS", c.Pronouns}, {"PLAYER", c.Player},
		{"LEVEL", strconv.Itoa(c.Level)}, {"ANCESTRY", c.Ancestry}, {"HERITAGE", c.Heritage},
		{"BACKGROUND", c.Background}, {"CLASS", c.Class}, {"KEY", c.Key}, {"DEITY", c.Deity},
		{"BOOSTS", boosts}, {"SKILLS", strings.Join(c.Skills, ", ")}, {"LORE", strings.Join(c.Lore, ", ")},
		{"LANGUAGES", strings.Join(c.Languages, ", ")}, {"CHOICES", ChoicesText(c.Choices)},
	}
	for _, lv := range c.Levels {
		if t := ClimbText(lv); t != "" {
			out = append(out, [2]string{fmt.Sprintf("LEVEL_%d", lv.Level), t})
		}
	}
	out = append(out,
		[2]string{"WEAPONS", strings.Join(c.Weapons, "; ")}, [2]string{"ARMOR", c.Armor}, [2]string{"SHIELD", c.Shield},
		[2]string{"INVENTORY", strings.Join(c.Inventory, "; ")}, [2]string{"COINS", c.Coins.String()},
		[2]string{"DAMAGE", strconv.Itoa(c.Damage)}, [2]string{"TEMP_HP", strconv.Itoa(c.TempHP)},
		[2]string{"HERO", strconv.Itoa(c.HeroPoints)}, [2]string{"DYING", strconv.Itoa(c.Dying)},
		[2]string{"WOUNDED", strconv.Itoa(c.Wounded)}, [2]string{"DOOMED", strconv.Itoa(c.Doomed)},
		[2]string{"CONDITIONS", strings.Join(c.Conditions, ", ")}, [2]string{"FOCUS_SPENT", strconv.Itoa(c.FocusSpent)},
		[2]string{"SLOTS_USED", SlotsText(c.SlotsUsed)}, [2]string{"PREPARED", PreparedText(c.Prepared)},
		[2]string{"SHIELD_DAMAGE", strconv.Itoa(c.ShieldDamage)}, [2]string{"IMAGE", c.Image},
	)
	// Written only once chosen, as DND_SHEET_SKIN is.
	if c.SheetSkin != "" {
		out = append(out, [2]string{"SHEET_SKIN", c.SheetSkin})
	}
	return out
}

// StateKeys are the properties play changes (POST /ttrpg/sheet/state).
var StateKeys = map[string]bool{
	"DAMAGE": true, "TEMP_HP": true, "HERO": true, "DYING": true, "WOUNDED": true, "DOOMED": true,
	"CONDITIONS": true, "FOCUS_SPENT": true, "SLOTS_USED": true, "PREPARED": true, "SHIELD_DAMAGE": true,
	"COINS": true, "INVENTORY": true, "WEAPONS": true, "ARMOR": true, "SHIELD": true, "IMAGE": true,
	"PRONOUNS": true, "SHEET_SKIN": true,
}

// PlayState is the state of play as properties (after a rest).
func PlayState(c *Character) map[string]string {
	return map[string]string{
		"DAMAGE": strconv.Itoa(c.Damage), "TEMP_HP": strconv.Itoa(c.TempHP), "HERO": strconv.Itoa(c.HeroPoints),
		"DYING": strconv.Itoa(c.Dying), "WOUNDED": strconv.Itoa(c.Wounded), "DOOMED": strconv.Itoa(c.Doomed),
		"CONDITIONS": strings.Join(c.Conditions, ", "), "FOCUS_SPENT": strconv.Itoa(c.FocusSpent),
		"SLOTS_USED": SlotsText(c.SlotsUsed), "SHIELD_DAMAGE": strconv.Itoa(c.ShieldDamage),
	}
}

// SetProps rewrites some PF_ properties in place.
func SetProps(lines []string, set map[string]string) ([]string, error) {
	return ttrpg.SetProps(lines, pfx, "CLASS", set)
}

// The sections the engine owns. A refresh rewrites them; everything else
// under the character's heading is the player's and is kept.
var generated = map[string]bool{"Attributes": true, "Defenses": true, "Skills": true, "Strikes": true,
	"Features": true, "Feats": true, "Spells": true}

// Org writes a whole character file.
func Org(c *Character, r *Rules) string {
	s := Compute(c, r)
	lines := []string{
		"#+TITLE: " + c.Name,
		"#+RULESET: pf2e",
		"#+STARTUP: showeverything",
		"#+FILETAGS: :ttrpg:character:",
		"",
		"* " + c.Name,
	}
	lines = append(lines, ttrpg.DrawerLines(pfx, "  ", Props(c))...)
	lines = append(lines, "", summaryLine(s), "")
	lines = append(lines, sections(s)...)
	lines = append(lines, "** Background", "", "** Inventory", "", "** Notes", "")
	return strings.Join(lines, "\n") + "\n"
}

func summaryLine(s *Sheet) string {
	who := strings.TrimSpace(s.Heritage + " " + s.Ancestry)
	if s.Heritage != "" && strings.Contains(s.Heritage, s.Ancestry) {
		who = s.Heritage
	}
	line := fmt.Sprintf("%s %s %d", who, s.Class, s.Level)
	if s.Subclass != "" {
		line += " (" + s.Subclass + ")"
	}
	if s.Background != "" {
		line += ", once " + article(s.Background) + " " + strings.ToLower(s.Background)
	}
	if s.Deity != "" {
		line += ", follower of " + s.Deity
	}
	return strings.TrimSpace(line) + "."
}

func cell(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "|", "\\vert{}"), "\n", " ")
}

func rankLetter(r int) string { return []string{"U", "T", "E", "M", "L"}[max(0, min(r, 4))] }

// sections are the generated sections, as org.
func sections(s *Sheet) []string {
	out := []string{"** Attributes", "| Str | Dex | Con | Int | Wis | Cha |", "|-----+-----+-----+-----+-----+-----|"}
	row := "|"
	for _, a := range Attrs {
		row += fmt.Sprintf(" %s |", signed(s.Attrs[a]))
	}
	out = append(out, row, "",
		"** Defenses",
		fmt.Sprintf("- Hit Points :: %d", s.HPMax),
		fmt.Sprintf("- Armor Class :: %d (%s)", s.AC.Bonus, orNone(s.ArmorName)),
	)
	for _, sv := range s.Saves {
		out = append(out, fmt.Sprintf("- %s :: %s (%s)", sv.Name, signed(sv.Bonus), RankNames[sv.Rank]))
	}
	out = append(out,
		fmt.Sprintf("- Perception :: %s (%s)", signed(s.Perception.Bonus), RankNames[s.Perception.Rank]),
		fmt.Sprintf("- Class DC :: %d", s.ClassDC.Bonus),
		fmt.Sprintf("- Speed :: %d feet", s.Speed),
		"", "** Skills", "| Skill | | Bonus |", "|-------+---+-------|")
	for _, sk := range append(append([]Stat{}, s.Skills...), s.Lore...) {
		if sk.Rank > 0 {
			out = append(out, fmt.Sprintf("| %s | %s | %s |", cell(sk.Name), rankLetter(sk.Rank), signed(sk.Bonus)))
		}
	}
	out = append(out, "", "** Strikes", "| Strike | Attack | Damage | Traits |", "|--------+--------+--------+--------|")
	for _, st := range s.Strikes {
		out = append(out, fmt.Sprintf("| %s | %s / %s / %s | %s %s | %s |", cell(st.Name), signed(st.Attack), signed(st.MAP[0]), signed(st.MAP[1]),
			st.Damage, st.Type, strings.Join(st.Traits, ", ")))
	}
	out = append(out, "", "** Features")
	for _, f := range s.Features {
		out = append(out, fmt.Sprintf("*** %s (%s, level %d)", f.Name, f.From, f.Level), f.Text, "")
	}
	out = append(out, "** Feats")
	for _, f := range s.Feats {
		out = append(out, fmt.Sprintf("*** %s (%s feat, level %d)", f.Name, f.From, f.Level), f.Text, "")
	}
	if cs := s.Casting; cs != nil && cs.Tradition != "focus" {
		out = append(out, "** Spells", fmt.Sprintf("%s %s spellcasting: attack %s, DC %d.", title(cs.Tradition), cs.Kind, signed(cs.Attack), cs.DC))
		if cs.WholeList {
			out = append(out, fmt.Sprintf("Prepares from the whole %s list.", cs.Tradition))
		}
		for _, sp := range cs.Known {
			rank := "cantrip"
			if sp.Rank > 0 {
				rank = fmt.Sprintf("rank %d", sp.Rank)
			}
			out = append(out, fmt.Sprintf("- %s (%s)", sp.Name, rank))
		}
		out = append(out, "")
	}
	return out
}

func orNone(s string) string {
	if s == "" {
		return "unarmored"
	}
	return s
}

// Refresh rewrites a character file's drawer and generated sections from
// the character, keeping the rest of the file as written.
func Refresh(lines []string, c *Character, r *Rules) []string {
	_, start, end := ttrpg.Drawer(lines, pfx, "CLASS")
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

func article(w string) string {
	if w != "" && strings.ContainsRune("AEIOUaeiou", rune(w[0])) {
		return "an"
	}
	return "a"
}
