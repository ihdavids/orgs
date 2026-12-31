// Package cosmere is the Cosmere RPG (Brotherwise Games) for orgs: the rules a
// character is built and played by, its adversaries and the GM's sums, in
// both of the game's settings - Stormlight (Roshar) and Mistborn (Scadrial),
// which share one core system.
//
// The game has no open licence. What ships in data/ is what the free starter
// rules, quick references and pregenerated characters publish, kept as facts
// (names, numbers, dice, prices) with descriptions in our own words; nothing
// is the books' text. A table that owns the handbooks adds their talent trees
// and adversaries as yaml in a cosmerePaths folder (see SetPaths), read after
// ours: an id already known replaces ours, a new one is added.
package cosmere

// Notice is what a page carrying this game's material says.
const Notice = "This is unofficial fan content, created and shared for non-commercial use. It has not been reviewed by Dragonsteel Entertainment, LLC or Brotherwise Games, LLC. Cosmere is a registered trademark of Dragonsteel Entertainment, LLC."

// Settings a character is played in. All is something shared by both.
const (
	Stormlight = "stormlight"
	Mistborn   = "mistborn"
	All        = "all"
)

// Attrs are the six attributes, in sheet order: two physical, two cognitive,
// two spiritual.
var Attrs = []string{"str", "spd", "int", "wil", "awa", "pre"}

// AttrNames are what the sheet calls them.
var AttrNames = map[string]string{"str": "Strength", "spd": "Speed", "int": "Intellect",
	"wil": "Willpower", "awa": "Awareness", "pre": "Presence"}

// Defenses pair the attributes: 10 + both.
var Defenses = []struct{ Id, Name, A, B string }{
	{"physical", "Physical", "str", "spd"},
	{"cognitive", "Cognitive", "int", "wil"},
	{"spiritual", "Spiritual", "awa", "pre"},
}

// Skill is one skill: the 18 every character has, and the power skills
// (surges, Allomancy) a path adds.
type Skill struct {
	Id      string `yaml:"id" json:"id"`
	Name    string `yaml:"name" json:"name"`
	Attr    string `yaml:"attr" json:"attr"`
	Kind    string `yaml:"kind" json:"kind"` // physical, cognitive, spiritual
	Power   bool   `yaml:"power" json:"power,omitempty"`
	Setting string `yaml:"setting" json:"setting,omitempty"`
	Summary string `yaml:"summary" json:"summary"`
}

// Talent is one talent of a path.
type Talent struct {
	Id        string `yaml:"id" json:"id"`
	Name      string `yaml:"name" json:"name"`
	Path      string `yaml:"path" json:"path"`
	Specialty string `yaml:"specialty" json:"specialty,omitempty"`
	// Prereq as the material states it: other talent ids, "deduction 2",
	// "level 2", a goal. Talent ids among them are enforced by the builder;
	// the rest is shown.
	Prereq     interface{} `yaml:"prereq" json:"-"`
	Prereqs    []string    `yaml:"-" json:"prereqs,omitempty"`
	Activation string      `yaml:"activation" json:"activation"` // passive, action1-3, free, reaction, special
	Cost       string      `yaml:"cost" json:"cost,omitempty"`
	Text       string      `yaml:"text" json:"text"`
	Tier       interface{} `yaml:"tier" json:"-"`
	Key        bool        `yaml:"-" json:"key,omitempty"`
	// Power is the metal or surge a talent belongs to, for a power's tree.
	Power string `yaml:"power" json:"power,omitempty"`
}

// Path is a heroic path (Agent, Envoy, Hunter, Leader, Scholar, Warrior), a
// Radiant order or a Metalborn path.
type Path struct {
	Id          string    `yaml:"id" json:"id"`
	Name        string    `yaml:"name" json:"name"`
	Kind        string    `yaml:"kind" json:"kind"` // heroic, radiant, metalborn
	Setting     string    `yaml:"setting" json:"setting"`
	Summary     string    `yaml:"summary" json:"summary"`
	Skills      []string  `yaml:"skills" json:"skills"`
	KeyTalent   string    `yaml:"key_talent" json:"keyTalent"`
	Specialties []string  `yaml:"specialties" json:"specialties,omitempty"`
	Talents     []*Talent `yaml:"talents" json:"talents"`
	// Surges a Radiant order wields; power skills.
	Surges []string `yaml:"surges" json:"surges,omitempty"`
}

// Metal is one Allomantic metal (Mistborn).
type Metal struct {
	Id           string        `yaml:"id" json:"id"`
	Name         string        `yaml:"name" json:"name"`
	Misting      string        `yaml:"misting" json:"misting"`
	Category     string        `yaml:"category" json:"category,omitempty"`
	PushPull     string        `yaml:"push_pull" json:"pushPull,omitempty"`
	Detailed     bool          `yaml:"detailed" json:"detailed"`
	Summary      string        `yaml:"summary" json:"summary"`
	Nascent      string        `yaml:"nascent" json:"nascent,omitempty"`
	Actions      []MetalAction `yaml:"actions" json:"actions,omitempty"`
	CreativeUses []Feature     `yaml:"creative_uses" json:"creativeUses,omitempty"`
	Notes        []string      `yaml:"notes" json:"notes,omitempty"`
	Talents      []string      `yaml:"talents" json:"talents,omitempty"`
}

// MetalAction is what burning a metal does.
type MetalAction struct {
	Id         string `yaml:"id" json:"id"`
	Name       string `yaml:"name" json:"name"`
	Activation string `yaml:"activation" json:"activation"`
	Cost       string `yaml:"cost" json:"cost,omitempty"`
	Duration   string `yaml:"duration" json:"duration,omitempty"`
	Maintain   string `yaml:"maintain" json:"maintain,omitempty"`
	Text       string `yaml:"text" json:"text"`
}

// Ancestry is human or singer (Roshar), or a Scadrian people.
type Ancestry struct {
	Id      string `yaml:"id" json:"id"`
	Name    string `yaml:"name" json:"name"`
	Setting string `yaml:"setting" json:"setting"`
	Summary string `yaml:"summary" json:"summary"`
	// BonusTalents says what the ancestry's bonus talent at levels 1, 6, 11,
	// 16 and 21 may be, in words.
	BonusTalents interface{} `yaml:"bonus_talents" json:"-"`
	Bonus        string      `yaml:"-" json:"bonus,omitempty"`
}

// Expertise is a cultural, weapon, armor, utility or specialist expertise.
type Expertise struct {
	Id      string `yaml:"id" json:"id"`
	Name    string `yaml:"name" json:"name"`
	Kind    string `yaml:"kind" json:"kind"`
	Setting string `yaml:"setting" json:"setting,omitempty"`
	Summary string `yaml:"summary" json:"summary"`
}

// Weapon is a weapon from the items tables.
type Weapon struct {
	Summary string `yaml:"summary" json:"summary,omitempty"`
	Id           string      `yaml:"id" json:"id"`
	Name         string      `yaml:"name" json:"name"`
	Setting      string      `yaml:"setting" json:"setting,omitempty"`
	Skill        string      `yaml:"skill" json:"skill"`
	Damage       string      `yaml:"damage" json:"damage"`
	Type         string      `yaml:"type" json:"type"`
	Range        interface{} `yaml:"range" json:"-"`
	RangeText    string      `yaml:"-" json:"range"`
	Traits       []string    `yaml:"traits" json:"traits,omitempty"`
	ExpertTraits []string    `yaml:"expert_traits" json:"expertTraits,omitempty"`
	Weight       interface{} `yaml:"weight" json:"-"`
	Price        interface{} `yaml:"price" json:"-"`
	WeightText   string      `yaml:"-" json:"weight,omitempty"`
	PriceText    string      `yaml:"-" json:"price,omitempty"`
}

// Armor is a piece of armor.
type Armor struct {
	Summary string `yaml:"summary" json:"summary,omitempty"`
	Id           string      `yaml:"id" json:"id"`
	Name         string      `yaml:"name" json:"name"`
	Setting      string      `yaml:"setting" json:"setting,omitempty"`
	Deflect      int         `yaml:"deflect" json:"deflect"`
	Traits       []string    `yaml:"traits" json:"traits,omitempty"`
	ExpertTraits []string    `yaml:"expert_traits" json:"expertTraits,omitempty"`
	Weight       interface{} `yaml:"weight" json:"-"`
	Price        interface{} `yaml:"price" json:"-"`
	WeightText   string      `yaml:"-" json:"weight,omitempty"`
	PriceText    string      `yaml:"-" json:"price,omitempty"`
}

// Gear is anything else that is bought.
type Gear struct {
	Id         string      `yaml:"id" json:"id"`
	Name       string      `yaml:"name" json:"name"`
	Setting    string      `yaml:"setting" json:"setting,omitempty"`
	Price      interface{} `yaml:"price" json:"-"`
	Weight     interface{} `yaml:"weight" json:"-"`
	PriceText  string      `yaml:"-" json:"price,omitempty"`
	WeightText string      `yaml:"-" json:"weight,omitempty"`
	Summary    string      `yaml:"summary" json:"summary"`
}

// Trait is a weapon or armor trait, or an expert trait.
type Trait struct {
	Id      string `yaml:"id" json:"id"`
	Name    string `yaml:"name" json:"name"`
	Summary string `yaml:"summary" json:"summary"`
}

// Rule is a named piece of the rules in our words: an action, a condition, a
// way to spend an Opportunity, an Allomancy rule.
type Rule struct {
	Name     string      `yaml:"name" json:"name"`
	Setting  string      `yaml:"setting" json:"setting,omitempty"`
	Cost     string      `yaml:"cost" json:"cost,omitempty"`
	Resource string      `yaml:"cost_resource" json:"resource,omitempty"`
	Valued  bool        `yaml:"valued" json:"valued,omitempty"`
	Kind    string      `yaml:"kind" json:"kind,omitempty"`
	Summary string      `yaml:"summary" json:"summary"`
	Text    string      `yaml:"text" json:"text,omitempty"`
	Numbers interface{} `yaml:"numbers" json:"numbers,omitempty"`
}

// AdvanceRow is one row of the advancement table.
type AdvanceRow struct {
	Level      int    `yaml:"level" json:"level"`
	Attribute  int    `yaml:"attribute_points" json:"attributePoints"`
	Health     string `yaml:"health" json:"health"` // "10+str", "+5", "+4+str"
	MaxRank    int    `yaml:"max_rank" json:"maxRank"`
	SkillRanks int    `yaml:"skill_ranks" json:"skillRanks"`
	Talents    int    `yaml:"talents" json:"talents"`
	Ancestry   bool   `yaml:"ancestry_bonus" json:"ancestryBonus"`
}

// Action is one thing an adversary does.
type Action struct {
	Name         string      `yaml:"name" json:"name"`
	Cost         interface{} `yaml:"cost" json:"-"`
	CostText     string      `yaml:"-" json:"cost"` // "1", "2", "3", "free", "reaction"
	Resource     string      `yaml:"cost_resource" json:"resource,omitempty"`
	Attack       *int        `yaml:"attack" json:"attack,omitempty"`
	Defense      string      `yaml:"defense" json:"defense,omitempty"`
	Reach        string      `yaml:"reach" json:"reach,omitempty"`
	RangeText    string      `yaml:"range" json:"range,omitempty"`
	Targets      string      `yaml:"targets" json:"targets,omitempty"`
	Graze        string      `yaml:"graze" json:"graze,omitempty"`
	Hit          string      `yaml:"hit" json:"hit,omitempty"`
	Text         string      `yaml:"text" json:"text,omitempty"`
}

// Feature is a named rule of an adversary.
type Feature struct {
	Name string `yaml:"name" json:"name"`
	Text string `yaml:"text" json:"text"`
}

// Adversary is a stat block.
type Adversary struct {
	Id            string         `yaml:"id" json:"id"`
	Name          string         `yaml:"name" json:"name"`
	Setting       string         `yaml:"setting" json:"setting"`
	Tier          int            `yaml:"tier" json:"tier"`
	Role          string         `yaml:"role" json:"role"` // minion, rival, boss
	Size          string         `yaml:"size" json:"size"`
	Type          string         `yaml:"type" json:"type"`
	Attrs         map[string]int `yaml:"attrs" json:"attrs"`
	Defenses      map[string]int `yaml:"defenses" json:"defenses"`
	Health        int            `yaml:"health" json:"health"`
	HealthRange   []int          `yaml:"health_range" json:"healthRange,omitempty"`
	Focus         int            `yaml:"focus" json:"focus"`
	Investiture   int            `yaml:"investiture" json:"investiture"`
	Deflect       int            `yaml:"deflect" json:"deflect"`
	DeflectSource string         `yaml:"deflect_source" json:"deflectSource,omitempty"`
	Movement      string         `yaml:"movement" json:"movement"`
	Senses        string         `yaml:"senses" json:"senses"`
	Skills        map[string]int `yaml:"skills" json:"skills"`
	PowerSkills   map[string]int `yaml:"power_skills" json:"powerSkills,omitempty"`
	Immunities    []string       `yaml:"immunities" json:"immunities,omitempty"`
	Languages     string         `yaml:"languages" json:"languages,omitempty"`
	Features      []Feature      `yaml:"features" json:"features"`
	Actions       []Action       `yaml:"actions" json:"actions"`
	Source        string         `yaml:"source" json:"source,omitempty"`
	// Partial: only some of its numbers are printed (an adventure that names
	// a handbook stat block); UsesStatBlock names that one.
	Partial       bool   `yaml:"partial" json:"partial,omitempty"`
	UsesStatBlock string `yaml:"uses_stat_block" json:"usesStatBlock,omitempty"`
	// Custom: made by the GM (or the generator), not from a book.
	Custom bool `yaml:"custom" json:"custom,omitempty"`
}

// Pregen is a pregenerated character from an adventure.
type Pregen struct {
	Id          string         `yaml:"id" json:"id"`
	Name        string         `yaml:"name" json:"name"`
	Setting     string         `yaml:"setting" json:"setting"`
	Level       int            `yaml:"level" json:"level"`
	Ancestry    string         `yaml:"ancestry" json:"ancestry"`
	Paths       []string       `yaml:"paths" json:"paths"`
	Specialty   string         `yaml:"specialty" json:"specialty,omitempty"`
	Power       string         `yaml:"metal" json:"power,omitempty"`
	Attrs       map[string]int `yaml:"attrs" json:"attrs"`
	Skills      map[string]int `yaml:"skills" json:"skills"`
	Expertises  []string       `yaml:"expertises" json:"expertises"`
	Talents     []string       `yaml:"talents" json:"talents"`
	Weapons     []string       `yaml:"weapons" json:"weapons"`
	Armor       string         `yaml:"armor" json:"armor"`
	Equipment   []string       `yaml:"equipment" json:"equipment"`
	Money       interface{}    `yaml:"money" json:"-"`
	MoneyText   string         `yaml:"-" json:"money"`
	Background  string         `yaml:"background" json:"background,omitempty"`
	Purpose     string         `yaml:"purpose" json:"purpose"`
	Obstacle    string         `yaml:"obstacle" json:"obstacle"`
	Goals       []string       `yaml:"goals" json:"goals"`
	Connections []string       `yaml:"connections" json:"connections"`
	Source      string         `yaml:"source" json:"source,omitempty"`
}

// Coin is one denomination.
type Coin struct {
	Id    string  `yaml:"id" json:"id"`
	Name  string  `yaml:"name" json:"name"`
	Value float64 `yaml:"value_in_smallest" json:"value"`
}

// Currency is a setting's money.
type Currency struct {
	Setting string `yaml:"setting" json:"setting"`
	Coins   []Coin `yaml:"coins" json:"coins"`
	Notes   string `yaml:"notes" json:"notes,omitempty"`
}
