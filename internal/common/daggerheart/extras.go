package daggerheart

import (
	"fmt"
	"strconv"
	"strings"
)

// What a class keeps on its sheet beyond the tracks every character has:
// the Bard's Rally Die, the Seraph's Prayer Dice, the Guardian's Unstoppable
// Die, the Warlock's Favor, the Wizard's Strange Patterns number, the
// Assassin's mark, the Druid's Beastform and the Beastbound Ranger's
// companion. Each is one DH_ property, written only once it has a value.

// ResourceKeys are the play-state properties the extras keep.
var ResourceKeys = []string{"BEASTFORM", "COMPANION_STRESS", "RALLY", "UNSTOPPABLE", "PRAYER", "FAVOR", "PATTERN", "MARKED"}

// Resource is one of a class's tokens or dice as its sheet keeps it.
type Resource struct {
	Id   string `json:"id"`
	Name string `json:"name"` // the feature: "Rally", "Prayer Dice"
	// Kind says how it is drawn and marked:
	//   die    - one die, given out or not (Value 1 = spent this session)
	//   track  - a die whose face counts up (Value 0 = not in play)
	//   dice   - a pool of rolled dice (Values), Max of them
	//   count  - tokens from 0 to Max
	//   number - a number from 1 to Max (0 = not chosen)
	//   text   - a word or a name
	//   info   - nothing to mark, a reminder
	Kind   string `json:"kind"`
	Die    int    `json:"die,omitempty"` // sides
	Max    int    `json:"max,omitempty"`
	Value  int    `json:"value"`
	Values []int  `json:"values,omitempty"`
	Text   string `json:"text,omitempty"`
	// Prop is the property marking it writes (without DH_).
	Prop string `json:"prop,omitempty"`
	// Reset is when it clears: "session", "long rest", "scene".
	Reset string `json:"reset,omitempty"`
	Note  string `json:"note"`
}

// SheetCompanion is the Ranger Companion sheet, worked out.
type SheetCompanion struct {
	Name         string            `json:"name"`
	Animal       string            `json:"animal"`
	Evasion      int               `json:"evasion"`
	Experiences  []SheetExperience `json:"experiences"`
	Attack       string            `json:"attack"` // "Bite"
	Die          string            `json:"die"`    // "d8"
	Range        string            `json:"range"`  // "Melee"
	Damage       string            `json:"damage"` // "2d8", the character's Proficiency in dice
	StressMax    int               `json:"stressMax"`
	StressMarked int               `json:"stressMarked"`
	// Upgrades are the level-up options taken, in order, by name.
	Upgrades []string  `json:"upgrades"`
	Features []Feature `json:"features"` // the ones that are rules, not numbers
}

// CompanionStress is how many Stress slots a companion starts with: the
// companion sheet's first row. Resilient adds one each time.
const CompanionStress = 3

// CompanionOption is a level-up choice on the companion sheet. The ones that
// add to a number can be taken again; the ones that grant a rule once.
type CompanionOption struct {
	Id     string
	Name   string
	Repeat bool
	Pick   string // what it asks for: "experience", "dice-or-range"
}

var CompanionOptions = []CompanionOption{
	{Id: "intelligent", Name: "Intelligent", Repeat: true, Pick: "experience"},
	{Id: "light-in-the-dark", Name: "Light in the Dark"},
	{Id: "creature-comfort", Name: "Creature Comfort"},
	{Id: "armored", Name: "Armored"},
	{Id: "vicious", Name: "Vicious", Repeat: true, Pick: "dice-or-range"},
	{Id: "resilient", Name: "Resilient", Repeat: true},
	{Id: "bonded", Name: "Bonded"},
	{Id: "aware", Name: "Aware", Repeat: true},
}

func companionOption(id string) *CompanionOption {
	for i := range CompanionOptions {
		if CompanionOptions[i].Id == id || strings.EqualFold(CompanionOptions[i].Name, id) {
			return &CompanionOptions[i]
		}
	}
	return nil
}

var dieSteps = []string{"d4", "d6", "d8", "d10", "d12"}
var rangeSteps = []string{"Melee", "Very Close", "Close", "Far", "Very Far"}

func stepUp(steps []string, from string, n int) string {
	for i, s := range steps {
		if strings.EqualFold(s, from) {
			if i+n >= len(steps) {
				return steps[len(steps)-1]
			}
			return steps[i+n]
		}
	}
	return from
}

// applyExtras fills the sheet's Resources, Beastform and Companion. It runs
// after the features are known and before the play state is clamped.
func applyExtras(s *Sheet, c *Character, r *Rules) {
	res := func(k string) string { return strings.TrimSpace(c.Res[k]) }
	add := func(x Resource) { s.Resources = append(s.Resources, x) }
	if hasFeature(s, "Rally") {
		die := 6
		if c.Level >= 5 {
			die = 8
		}
		v := 0
		if res("RALLY") != "" && res("RALLY") != "0" {
			v = 1
		}
		add(Resource{Id: "rally", Name: "Rally", Kind: "die", Die: die, Value: v, Prop: "RALLY", Reset: "session",
			Note: fmt.Sprintf("Once a session, give yourself and each ally a d%d Rally Die: add it to an action, reaction or damage roll, or clear that much Stress.", die)})
	}
	if hasFeature(s, "Unstoppable") {
		die := 4
		if c.Level >= 5 {
			die = 6
		}
		add(Resource{Id: "unstoppable", Name: "Unstoppable", Kind: "track", Die: die, Max: die, Value: clamp(atoi(res("UNSTOPPABLE")), 0, die),
			Prop: "UNSTOPPABLE", Reset: "scene",
			Note: "Once a long rest: start at 1, add one each time you deal Hit Points. Physical damage is one threshold less; add the die's value to damage."})
	}
	if hasFeature(s, "Prayer Dice") {
		n := 0
		if s.Spellcast != "" {
			n = s.Traits[s.Spellcast]
		}
		if n < 0 {
			n = 0
		}
		vals := []int{}
		for _, p := range list(res("PRAYER"), ",") {
			if v := atoi(p); v >= 1 && v <= 4 {
				vals = append(vals, v)
			}
		}
		add(Resource{Id: "prayer", Name: "Prayer Dice", Kind: "dice", Die: 4, Max: n, Values: vals, Prop: "PRAYER", Reset: "session",
			Note: fmt.Sprintf("Roll %dd4 at the start of a session. Spend one to reduce damage, add to a roll after it is made, or gain that much Hope.", n)})
	}
	if hasFeature(s, "Favor") {
		v := 3
		if x := res("FAVOR"); x != "" {
			v = atoi(x)
		}
		add(Resource{Id: "favor", Name: "Favor", Kind: "count", Max: 6, Value: clamp(v, 0, 6), Prop: "FAVOR",
			Note: "Tribute as a downtime move gains Favor equal to your Spellcast trait; a success with Hope can take a Favor instead of the Hope."})
	}
	if hasFeature(s, "Strange Patterns") {
		add(Resource{Id: "pattern", Name: "Strange Patterns", Kind: "number", Max: 12, Value: clamp(atoi(res("PATTERN")), 0, 12), Prop: "PATTERN", Reset: "long rest",
			Note: "When a Duality Die shows this number, gain a Hope or clear a Stress. Change it on a long rest."})
	}
	if hasFeature(s, "Marked for Death") {
		add(Resource{Id: "marked", Name: "Marked for Death", Kind: "text", Text: res("MARKED"), Prop: "MARKED", Reset: "rest",
			Note: fmt.Sprintf("Mark a Stress on a hit to mark the target: +%dd4 damage against it. One at a time.", s.Tier)})
	}
	if hasFeature(s, "Sneak Attack") {
		add(Resource{Id: "sneak", Name: "Sneak Attack", Kind: "info",
			Note: fmt.Sprintf("+%dd6 damage on a hit while Cloaked, or with an ally in Melee range of the target.", s.Tier)})
	}

	if hasFeature(s, "Beastform") {
		for _, b := range r.Beastforms {
			if b.Tier <= s.Tier {
				s.Beastforms = append(s.Beastforms, b)
			}
		}
		if id := res("BEASTFORM"); id != "" {
			for _, b := range s.Beastforms {
				if b.Id == id {
					s.Beastform = b
				}
			}
			if s.Beastform == nil {
				s.Problems = append(s.Problems, fmt.Sprintf("no beastform %q at tier %d", id, s.Tier))
			}
		}
		if b := s.Beastform; b != nil {
			s.BeastEvasion = s.Evasion + b.Evasion
			dmg := b.Damage
			if dmg != "" && strings.HasPrefix(dmg, "d") {
				dmg = strconv.Itoa(s.Proficiency) + dmg
			}
			s.BeastAttack = &Attack{Name: b.Name, Slot: "beastform", Trait: b.Trait, Mod: s.Traits[b.Trait] + b.Bonus,
				Range: b.Range, Damage: dmg, Burden: "Beastform"}
		}
	}

	if hasFeature(s, "Companion") {
		ch := c.Choices["companion"]
		at := func(i int) string {
			if i < len(ch) {
				return strings.TrimSpace(ch[i])
			}
			return ""
		}
		co := &SheetCompanion{Name: at(0), Animal: at(1), Evasion: 10, Attack: at(4), Die: "d6", Range: "Melee", StressMax: CompanionStress}
		if co.Attack == "" {
			co.Attack = "Attack"
		}
		bonus := map[string]int{}
		exps := []string{}
		for _, e := range []string{at(2), at(3)} {
			if e != "" {
				exps = append(exps, e)
			}
		}
		for _, lv := range c.Levels {
			if lv.CompanionExp != "" {
				exps = append(exps, lv.CompanionExp)
			}
			if lv.Companion.Id == "" {
				continue
			}
			o := companionOption(lv.Companion.Id)
			if o == nil {
				s.Problems = append(s.Problems, fmt.Sprintf("no companion upgrade called %q", lv.Companion.Id))
				continue
			}
			co.Upgrades = append(co.Upgrades, o.Name)
			pick := ""
			if len(lv.Companion.Picks) > 0 {
				pick = lv.Companion.Picks[0]
			}
			switch o.Id {
			case "intelligent":
				bonus[strings.ToLower(pick)]++
			case "light-in-the-dark":
				s.HopeMax++
			case "vicious":
				if strings.EqualFold(pick, "range") {
					co.Range = stepUp(rangeSteps, co.Range, 1)
				} else {
					co.Die = stepUp(dieSteps, co.Die, 1)
				}
			case "resilient":
				co.StressMax++
			case "aware":
				co.Evasion += 2
			}
			if o.Id == "creature-comfort" || o.Id == "armored" || o.Id == "bonded" || o.Id == "light-in-the-dark" {
				if sb := r.sidebar("ranger-companion"); sb != nil {
					for _, f := range sb.Features {
						if strings.EqualFold(f.Name, o.Name) {
							co.Features = append(co.Features, f)
						}
					}
				}
			}
		}
		for _, e := range exps {
			co.Experiences = append(co.Experiences, SheetExperience{Name: e, Bonus: 2 + bonus[strings.ToLower(e)]})
		}
		co.Damage = fmt.Sprintf("%d%s", s.Proficiency, co.Die)
		co.StressMarked = clamp(atoi(res("COMPANION_STRESS")), 0, co.StressMax)
		s.Companion = co
	}
}

func (r *Rules) sidebar(id string) *Sidebar {
	for _, s := range r.Sidebars {
		if s.Id == id {
			return s
		}
	}
	return nil
}
