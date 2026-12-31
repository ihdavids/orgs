// Package bitd is Blades in the Dark: scoundrels and their crew, the d6 pool,
// position and effect, stress, trauma, harm, heat and clocks. Pure: rules in,
// sheets out; the server (internal/app/orgs/ttrpgbitd.go) reads and writes
// the org files.
//
// What ships is the System Reference Document's (CC-BY 3.0, attribution in
// Notice and at the top of every data file): the actions, the special
// abilities, the crew abilities, upgrades and claims, vices, traumas and
// entanglements. The book's playbooks, crew types and city are not in the
// SRD and are not here: archetypes, crew kinds, heritages, factions and
// names are our own.
package bitd

import "strings"

// Notice is the SRD's attribution, carried by every sheet.
const Notice = "This work is based on Blades in the Dark (found at http://www.bladesinthedark.com/), product of One Seven Design, developed and authored by John Harper, and licensed for our use under the Creative Commons Attribution 3.0 Unported license (http://creativecommons.org/licenses/by/3.0/). Blades in the Dark™ is a trademark of One Seven Design."

// The twelve actions, by attribute, in the sheet's order.
var Actions = []string{"hunt", "study", "survey", "tinker", "finesse", "prowl", "skirmish", "wreck", "attune", "command", "consort", "sway"}

// Attributes, each with the four actions under it.
var Attributes = []string{"insight", "prowess", "resolve"}

var ActionNames = map[string]string{
	"hunt": "Hunt", "study": "Study", "survey": "Survey", "tinker": "Tinker",
	"finesse": "Finesse", "prowl": "Prowl", "skirmish": "Skirmish", "wreck": "Wreck",
	"attune": "Attune", "command": "Command", "consort": "Consort", "sway": "Sway",
	"insight": "Insight", "prowess": "Prowess", "resolve": "Resolve", "playbook": "Playbook",
}

// AttrOf is the attribute an action is under.
func AttrOf(action string) string {
	for i, a := range Actions {
		if a == action {
			return Attributes[i/4]
		}
	}
	return ""
}

// ActionsOf are the four actions under an attribute.
func ActionsOf(attr string) []string {
	for i, a := range Attributes {
		if a == attr {
			return Actions[i*4 : i*4+4]
		}
	}
	return nil
}

// Track sizes: the sheet's boxes.
const (
	StressMax    = 9
	TraumaMax    = 4 // the fourth trauma retires the character
	HealingClock = 4
	AttrXp       = 6
	PlaybookXp   = 8
	CrewXp       = 8
	RepMax       = 12
	HeatMax      = 9
	WantedMax    = 4
	StartRating  = 2 // no action above 2 at creation
	MaxRating    = 3 // 4 with the crew's Mastery
)

// Ability is a special ability, a character's or a crew's.
type Ability struct {
	Id     string `json:"id" yaml:"id"`
	Name   string `json:"name" yaml:"name"`
	Text   string `json:"text" yaml:"text"`
	Detail string `json:"detail,omitempty" yaml:"detail"`
	// Armor: uses the special armor box. Push: is used by pushing yourself.
	Armor bool `json:"armor,omitempty" yaml:"armor"`
	Push  bool `json:"push,omitempty" yaml:"push"`
}

// Archetype is a character playbook: ours, made of the SRD's abilities.
type Archetype struct {
	Id        string         `json:"id" yaml:"id"`
	Name      string         `json:"name" yaml:"name"`
	Summary   string         `json:"summary" yaml:"summary"`
	Xp        string         `json:"xp" yaml:"xp"`
	Actions   map[string]int `json:"actions" yaml:"actions"`
	Abilities []string       `json:"abilities" yaml:"abilities"`
	Friends   []string       `json:"friends" yaml:"friends"`
	Items     []string       `json:"items" yaml:"items"`
}

// CrewKind is a crew playbook: ours, made of the SRD's crew abilities.
type CrewKind struct {
	Id         string   `json:"id" yaml:"id"`
	Name       string   `json:"name" yaml:"name"`
	Summary    string   `json:"summary" yaml:"summary"`
	Xp         string   `json:"xp" yaml:"xp"`
	Operations []string `json:"operations" yaml:"operations"`
	Upgrades   []string `json:"upgrades" yaml:"upgrades"`
	Abilities  []string `json:"abilities" yaml:"abilities"`
	Contacts   []string `json:"contacts" yaml:"contacts"`
}

// Upgrade is a crew upgrade; Boxes is what it costs, Levels how many times
// it may be taken (a boat, then an armoured one).
type Upgrade struct {
	Id     string `json:"id" yaml:"id"`
	Name   string `json:"name" yaml:"name"`
	Text   string `json:"text" yaml:"text"`
	Boxes  int    `json:"boxes" yaml:"boxes"`
	Levels int    `json:"levels,omitempty" yaml:"levels"`
}

// Entry is a named thing with a line about it (a vice, a trauma, a heritage).
type Entry struct {
	Id      string `json:"id" yaml:"id"`
	Name    string `json:"name" yaml:"name"`
	Summary string `json:"summary" yaml:"summary"`
	Text    string `json:"text,omitempty" yaml:"text"`
}

// Item is a standard item and its load.
type Item struct {
	Name  string `json:"name" yaml:"name"`
	Load  int    `json:"load" yaml:"load"`
	Armor string `json:"armor,omitempty" yaml:"armor"`
}

// Faction is one of our city's powers, for the GM's generators.
type Faction struct {
	Name    string `json:"name" yaml:"name"`
	Tier    int    `json:"tier" yaml:"tier"`
	Kind    string `json:"kind" yaml:"kind"`
	Summary string `json:"summary" yaml:"summary"`
}

// Lists are the builder's and the GM's word lists.
type Lists struct {
	Heritages   []Entry   `json:"heritages" yaml:"heritages"`
	Backgrounds []Entry   `json:"backgrounds" yaml:"backgrounds"`
	Vices       []Entry   `json:"vices" yaml:"vices"`
	Traumas     []Entry   `json:"traumas" yaml:"traumas"`
	Reputations []string  `json:"reputations" yaml:"reputations"`
	Gangs       []Entry   `json:"gangs" yaml:"gangs"`
	Edges       []Entry   `json:"edges" yaml:"edges"`
	Flaws       []Entry   `json:"flaws" yaml:"flaws"`
	Looks       []string  `json:"looks" yaml:"looks"`
	Items       []Item    `json:"items" yaml:"items"`
	Factions    []Faction `json:"factions" yaml:"factions"`
	Districts   []string  `json:"districts" yaml:"districts"`
	Names       struct {
		First   []string `json:"first" yaml:"first"`
		Family  []string `json:"family" yaml:"family"`
		Aliases []string `json:"aliases" yaml:"aliases"`
	} `json:"names" yaml:"names"`
}

// EntanglementRow is one heat band of the table: what a 1-3, a 4/5 and a 6
// on the wanted-level roll bring.
type EntanglementRow struct {
	Heat string   `json:"heat" yaml:"heat"`
	Low  []string `json:"low" yaml:"low"`
	Mid  []string `json:"mid" yaml:"mid"`
	Six  []string `json:"six" yaml:"six"`
}

// Entanglements is the table and the entries.
type Entanglements struct {
	Table   []EntanglementRow `json:"table" yaml:"table"`
	Entries []Entry           `json:"entries" yaml:"entries"`
}

// Harm is one injury written on the sheet at its level (1-4).
type Harm struct {
	Level int    `json:"level"`
	Text  string `json:"text"`
}

// Project is a long-term project's clock.
type Project struct {
	Name   string `json:"name"`
	Filled int    `json:"filled"`
	Size   int    `json:"size"`
}

// Character is what the org file holds for a scoundrel.
type Character struct {
	Id             string         `json:"id"`
	Name           string         `json:"name"`
	Alias          string         `json:"alias"`
	Player         string         `json:"player"`
	Pronouns       string         `json:"pronouns"`
	Look           string         `json:"look"`
	Playbook       string         `json:"playbook"`
	Heritage       string         `json:"heritage"`
	HeritageNote   string         `json:"heritageNote"`
	Background     string         `json:"background"`
	BackgroundNote string         `json:"backgroundNote"`
	Actions        map[string]int `json:"actions"`
	Abilities      []string       `json:"abilities"`
	Friend         string         `json:"friend"`
	Rival          string         `json:"rival"`
	Vice           string         `json:"vice"`
	Purveyor       string         `json:"purveyor"`
	Crew           string         `json:"crew"`
	Stress         int            `json:"stress"`
	Trauma         []string       `json:"trauma"`
	Harm           []Harm         `json:"harm"`
	Healing        int            `json:"healing"`
	ArmorUsed      []string       `json:"armorUsed"` // standard, heavy, special
	Load           int            `json:"load"`      // the load chosen for the score: 3, 5 or 6; 0 none yet
	Items          []string       `json:"items"`     // items checked during the score
	Xp             map[string]int `json:"xp"`        // insight, prowess, resolve, playbook
	Coin           int            `json:"coin"`
	Stash          int            `json:"stash"`
	Advances       int            `json:"advances"`
	Projects       []Project      `json:"projects"`
	Image          string         `json:"image"`
	SheetSkin      string         `json:"sheetSkin"`
}

// Cohort is a gang or an expert working for the crew.
type Cohort struct {
	Kind  string   `json:"kind"` // gang or expert
	Type  string   `json:"type"` // Thugs, Adepts...; an expert's specialty
	Name  string   `json:"name"`
	Edges []string `json:"edges"`
	Flaws []string `json:"flaws"`
	Harm  int      `json:"harm"` // 0-4: weakened, impaired, broken, dead
}

// Status is the crew's standing with a faction, -3 (war) to +3 (allies).
type Status struct {
	Faction string `json:"faction"`
	Status  int    `json:"status"`
}

// Crew is what the org file holds for the crew.
type Crew struct {
	Id             string         `json:"id"`
	Name           string         `json:"name"`
	Kind           string         `json:"kind"`
	Reputation     string         `json:"reputation"`
	Lair           string         `json:"lair"`
	HuntingGrounds string         `json:"huntingGrounds"`
	Operation      string         `json:"operation"`
	Tier           int            `json:"tier"`
	Hold           string         `json:"hold"` // strong or weak
	Rep            int            `json:"rep"`
	Turf           int            `json:"turf"`
	Heat           int            `json:"heat"`
	Wanted         int            `json:"wanted"`
	Coin           int            `json:"coin"`
	Xp             int            `json:"xp"`
	Abilities      []string       `json:"abilities"`
	Upgrades       map[string]int `json:"upgrades"`
	Claims         []string       `json:"claims"`
	Cohorts        []Cohort       `json:"cohorts"`
	Contact        string         `json:"contact"`
	Factions       []Status       `json:"factions"`
	Members        []string       `json:"members"`
	Image          string         `json:"image"`
}

// Slug is an id from words.
func Slug(s string) string {
	var b strings.Builder
	us := false
	for _, r := range strings.ToLower(s) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
			us = false
		case r == '\'' || r == '’':
		default:
			if !us && b.Len() > 0 {
				b.WriteByte('_')
				us = true
			}
		}
	}
	return strings.TrimRight(b.String(), "_")
}
