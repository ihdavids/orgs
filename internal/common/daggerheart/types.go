// Package daggerheart is orgs' Daggerheart engine: the SRD's content, a
// character and what it comes to on a sheet, the builder and the level-up,
// the org file a character is kept in, and the GM's side (adversaries,
// environments, battle points).
//
// Shared by the server and the command line, so it imports nothing of orgs
// but internal/common (the builder speaks the dnd package's Prompt, which is
// every game's builder protocol: the CLI chooser and worg's builder draw it).
//
// The content is the Daggerheart SRD 2.0, Public Game Content under the
// Darrington Press Community Gaming License, generated into data/*.yaml by
// tools/daggerheart/gen_srd.py. Do not hand edit those files.
package daggerheart

// The six traits, in the sheet's order.
const (
	Agility   = "agility"
	Strength  = "strength"
	Finesse   = "finesse"
	Instinct  = "instinct"
	Presence  = "presence"
	Knowledge = "knowledge"
)

var TraitOrder = []string{Agility, Strength, Finesse, Instinct, Presence, Knowledge}

var TraitNames = map[string]string{
	Agility: "Agility", Strength: "Strength", Finesse: "Finesse",
	Instinct: "Instinct", Presence: "Presence", Knowledge: "Knowledge",
}

// What each trait is used for, as the sheet prints under it.
var TraitVerbs = map[string][]string{
	Agility:   {"Sprint", "Leap", "Maneuver"},
	Strength:  {"Lift", "Smash", "Grapple"},
	Finesse:   {"Control", "Hide", "Tinker"},
	Instinct:  {"Perceive", "Sense", "Navigate"},
	Presence:  {"Charm", "Perform", "Deceive"},
	Knowledge: {"Recall", "Analyze", "Comprehend"},
}

// The modifiers a new character spreads over the six traits.
var TraitPool = []int{2, 1, 1, 0, 0, -1}

// Ranges, nearest first.
var Ranges = []string{"Melee", "Very Close", "Close", "Far", "Very Far"}

// Feature is a named piece of rules text: a class or subclass feature, an
// ancestry's or community's, an adversary's.
type Feature struct {
	Name string `yaml:"name" json:"name"`
	// Kind: for an adversary or environment, Passive, Action, Reaction; for
	// a class, hope (its Hope feature) or class; for a subclass,
	// foundation, specialization, mastery.
	Kind string `yaml:"kind,omitempty" json:"kind,omitempty"`
	Text string `yaml:"text" json:"text"`
	// Fear is what an adversary's feature costs the GM, when it says so.
	Fear int `yaml:"fear,omitempty" json:"fear,omitempty"`
}

// Class is one of the classes.
type Class struct {
	Id          string    `yaml:"id" json:"id"`
	Name        string    `yaml:"name" json:"name"`
	Text        string    `yaml:"text" json:"text"`
	Domains     []string  `yaml:"domains" json:"domains"`
	Evasion     int       `yaml:"evasion" json:"evasion"`
	HP          int       `yaml:"hp" json:"hp"`
	Items       []string  `yaml:"items" json:"items"` // the class item: one of these
	Hope        Feature   `yaml:"hope" json:"hope"`
	Features    []Feature `yaml:"features" json:"features"`
	Subclasses  []string  `yaml:"subclasses" json:"subclasses"`
	Questions   []string  `yaml:"questions" json:"questions"`     // background questions
	Connections []string  `yaml:"connections" json:"connections"` // connection questions
	// What the class's character guide suggests a new character takes:
	// trait modifiers, weapons, armour and a look. Ours, not the SRD's
	// (the guides are not in it), so a quick build is a sensible one.
	Suggest Suggestion `yaml:"suggest" json:"suggest"`
	// Spellcast is true when the class's subclasses cast (a Spellcast trait).
	Source string `yaml:"source,omitempty" json:"source,omitempty"`
}

// Suggestion is a quick start for a class.
type Suggestion struct {
	Traits    map[string]int `yaml:"traits" json:"traits"`
	Primary   string         `yaml:"primary" json:"primary"`
	Secondary string         `yaml:"secondary,omitempty" json:"secondary,omitempty"`
	Armor     string         `yaml:"armor" json:"armor"`
}

// Subclass is one of a class's two subclasses.
type Subclass struct {
	Id             string    `yaml:"id" json:"id"`
	Name           string    `yaml:"name" json:"name"`
	Class          string    `yaml:"class" json:"class"`
	Text           string    `yaml:"text" json:"text"` // "Play the Troubadour if you want to..."
	Spellcast      string    `yaml:"spellcast,omitempty" json:"spellcast,omitempty"`
	Foundation     []Feature `yaml:"foundation" json:"foundation"`
	Specialization []Feature `yaml:"specialization" json:"specialization"`
	Mastery        []Feature `yaml:"mastery" json:"mastery"`
}

// Ancestry gives two features; a mixed ancestry takes the first of one and
// the second of another.
type Ancestry struct {
	Id       string    `yaml:"id" json:"id"`
	Name     string    `yaml:"name" json:"name"`
	Text     string    `yaml:"text" json:"text"`
	Features []Feature `yaml:"features" json:"features"`
}

// Community gives one feature, and the adjectives its people are known by.
type Community struct {
	Id         string   `yaml:"id" json:"id"`
	Name       string   `yaml:"name" json:"name"`
	Text       string   `yaml:"text" json:"text"`
	Feature    Feature  `yaml:"feature" json:"feature"`
	Adjectives []string `yaml:"adjectives,omitempty" json:"adjectives,omitempty"`
}

// Domain is one of the ten domains.
type Domain struct {
	Id      string   `yaml:"id" json:"id"`
	Name    string   `yaml:"name" json:"name"`
	Text    string   `yaml:"text" json:"text"`
	Classes []string `yaml:"classes" json:"classes"`
}

// Card is a domain card.
type Card struct {
	Id     string `yaml:"id" json:"id"`
	Name   string `yaml:"name" json:"name"`
	Domain string `yaml:"domain" json:"domain"`
	Level  int    `yaml:"level" json:"level"`
	Type   string `yaml:"type" json:"type"` // ability, spell, grimoire
	Recall int    `yaml:"recall" json:"recall"`
	Text   string `yaml:"text" json:"text"`
}

// Weapon is one row of the weapon tables.
type Weapon struct {
	Id       string `yaml:"id" json:"id"`
	Name     string `yaml:"name" json:"name"`
	Tier     int    `yaml:"tier" json:"tier"`
	Category string `yaml:"category" json:"category"` // primary, secondary
	Magic    bool   `yaml:"magic,omitempty" json:"magic,omitempty"`
	Trait    string `yaml:"trait" json:"trait"` // a trait id, or "spellcast"
	Range    string `yaml:"range" json:"range"`
	Damage   string `yaml:"damage" json:"damage"` // the die and bonus: "d10+3"
	Type     string `yaml:"type" json:"type"`     // phy, mag, phy/mag
	Burden   string `yaml:"burden" json:"burden"` // One-Handed, Two-Handed
	Feature  string `yaml:"feature,omitempty" json:"feature,omitempty"`
}

// Armor is one row of the armour tables.
type Armor struct {
	Id      string `yaml:"id" json:"id"`
	Name    string `yaml:"name" json:"name"`
	Tier    int    `yaml:"tier" json:"tier"`
	Major   int    `yaml:"major" json:"major"` // base thresholds
	Severe  int    `yaml:"severe" json:"severe"`
	Score   int    `yaml:"score" json:"score"`
	Feature string `yaml:"feature,omitempty" json:"feature,omitempty"`
}

// Item is loot or a consumable: rolled for on a d60 table.
type Item struct {
	Id   string `yaml:"id" json:"id"`
	Name string `yaml:"name" json:"name"`
	Kind string `yaml:"kind" json:"kind"` // loot, consumable
	Roll int    `yaml:"roll" json:"roll"`
	Text string `yaml:"text" json:"text"`
	// Source is the table an item is rolled on when not the core one (the
	// Hope & Fear set's tables restart their rolls at 1).
	Source string `yaml:"source,omitempty" json:"source,omitempty"`
}

// Adversary is a stat block.
type Adversary struct {
	Id         string    `yaml:"id" json:"id"`
	Name       string    `yaml:"name" json:"name"`
	Tier       int       `yaml:"tier" json:"tier"`
	Type       string    `yaml:"type" json:"type"`                         // Bruiser, Horde, Leader, Minion, Ranged, Skulk, Social, Solo, Standard, Support
	Horde      int       `yaml:"horde,omitempty" json:"horde,omitempty"`   // Horde (X/HP): HP lost per X marked
	Minion     int       `yaml:"minion,omitempty" json:"minion,omitempty"` // Minion (X): damage over X defeats another
	Text       string    `yaml:"text" json:"text"`
	Motives    string    `yaml:"motives" json:"motives"`
	Difficulty int       `yaml:"difficulty" json:"difficulty"`
	Major      int       `yaml:"major,omitempty" json:"major,omitempty"`
	Severe     int       `yaml:"severe,omitempty" json:"severe,omitempty"`
	HP         int       `yaml:"hp" json:"hp"`
	Stress     int       `yaml:"stress" json:"stress"`
	Attack     string    `yaml:"attack" json:"attack"` // the ATK modifier, "+3"
	Weapon     string    `yaml:"weapon" json:"weapon"` // its standard attack's name
	Range      string    `yaml:"range" json:"range"`
	Damage     string    `yaml:"damage" json:"damage"` // "1d12+2 phy"
	Experience string    `yaml:"experience,omitempty" json:"experience,omitempty"`
	Features   []Feature `yaml:"features" json:"features"`
	Source     string    `yaml:"source,omitempty" json:"source,omitempty"` // a campaign frame's, when not the core
}

// Environment is a scene's stat block.
type Environment struct {
	Id          string    `yaml:"id" json:"id"`
	Name        string    `yaml:"name" json:"name"`
	Tier        int       `yaml:"tier" json:"tier"`
	Type        string    `yaml:"type" json:"type"` // Exploration, Social, Traversal, Event
	Text        string    `yaml:"text" json:"text"`
	Impulses    string    `yaml:"impulses" json:"impulses"`
	Difficulty  int       `yaml:"difficulty" json:"difficulty"`
	Adversaries string    `yaml:"adversaries,omitempty" json:"adversaries,omitempty"` // potential adversaries
	Features    []Feature `yaml:"features" json:"features"`
	Source      string    `yaml:"source,omitempty" json:"source,omitempty"`
}

// Advancement is one of the level-up options a tier offers.
type Advancement struct {
	Id    string `yaml:"id" json:"id"`
	Text  string `yaml:"text" json:"text"`
	Slots int    `yaml:"slots" json:"slots"`
	// Cost is how many of the level's two advancements it takes (2 for
	// proficiency and multiclassing).
	Cost int `yaml:"cost" json:"cost"`
}

// Tier is a band of levels and the advancements it offers.
type Tier struct {
	Tier         int           `yaml:"tier" json:"tier"`
	From         int           `yaml:"from" json:"from"`
	To           int           `yaml:"to" json:"to"`
	Advancements []Advancement `yaml:"advancements" json:"advancements"`
}

// Beastform is one of the Druid's forms.
type Beastform struct {
	Id       string `yaml:"id" json:"id"`
	Name     string `yaml:"name" json:"name"` // "Agile Scout"
	Tier     int    `yaml:"tier" json:"tier"`
	Examples string `yaml:"examples" json:"examples"` // "Fox, Mouse, Weasel, etc."
	Trait    string `yaml:"trait" json:"trait"`       // the trait it attacks with, a trait id
	Bonus    int    `yaml:"bonus" json:"bonus"`       // its bonus to that trait
	Evasion  int    `yaml:"evasion" json:"evasion"`   // its Evasion bonus
	Range    string `yaml:"range" json:"range"`
	Damage   string `yaml:"damage" json:"damage"` // "d4 phy"
	// Advantages are the rolls it gains advantage on.
	Advantages []string  `yaml:"advantages" json:"advantages"`
	Features   []Feature `yaml:"features" json:"features"`
}

// Sidebar is a class's extra sheet: the Ranger's companion, the Brawler's
// martial stances. Its features are the options it lists.
type Sidebar struct {
	Id       string    `yaml:"id" json:"id"`
	Class    string    `yaml:"class" json:"class"`
	Name     string    `yaml:"name" json:"name"`
	Text     string    `yaml:"text" json:"text"`
	Features []Feature `yaml:"features" json:"features"`
}

// Rules is everything the engine plays with.
type Rules struct {
	Classes      []*Class       `yaml:"classes" json:"classes"`
	Subclasses   []*Subclass    `yaml:"subclasses" json:"subclasses"`
	Ancestries   []*Ancestry    `yaml:"ancestries" json:"ancestries"`
	Communities  []*Community   `yaml:"communities" json:"communities"`
	Domains      []*Domain      `yaml:"domains" json:"domains"`
	Cards        []*Card        `yaml:"cards" json:"cards"`
	Weapons      []*Weapon      `yaml:"weapons" json:"weapons"`
	Armor        []*Armor       `yaml:"armor" json:"armor"`
	Items        []*Item        `yaml:"items" json:"items"`
	Adversaries  []*Adversary   `yaml:"adversaries" json:"adversaries"`
	Environments []*Environment `yaml:"environments" json:"environments"`
	Beastforms   []*Beastform   `yaml:"beastforms" json:"beastforms"`
	Sidebars     []*Sidebar     `yaml:"sidebars" json:"sidebars"`
	Tiers        []Tier         `yaml:"tiers" json:"tiers"`
}
