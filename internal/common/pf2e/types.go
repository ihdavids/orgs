package pf2e

// The rules' records, as tools/pf2e/gen_core.py writes them from the Foundry
// VTT pf2e system's packs (the Pathfinder Remaster core books, ORC License).

// Ranks of proficiency.
const (
	Untrained = 0
	Trained   = 1
	Expert    = 2
	Master    = 3
	Legendary = 4
)

// RankNames are the ranks' words, by rank.
var RankNames = []string{"untrained", "trained", "expert", "master", "legendary"}

// Attrs are the six attributes in the sheet's order.
var Attrs = []string{"str", "dex", "con", "int", "wis", "cha"}

// AttrNames are their names.
var AttrNames = map[string]string{"str": "Strength", "dex": "Dexterity", "con": "Constitution",
	"int": "Intelligence", "wis": "Wisdom", "cha": "Charisma"}

// Skills and the attribute each uses, in the sheet's order.
var Skills = []string{"acrobatics", "arcana", "athletics", "crafting", "deception", "diplomacy",
	"intimidation", "medicine", "nature", "occultism", "performance", "religion", "society",
	"stealth", "survival", "thievery"}

var SkillAttr = map[string]string{
	"acrobatics": "dex", "arcana": "int", "athletics": "str", "crafting": "int", "deception": "cha",
	"diplomacy": "cha", "intimidation": "cha", "medicine": "wis", "nature": "wis", "occultism": "int",
	"performance": "cha", "religion": "wis", "society": "int", "stealth": "dex", "survival": "wis",
	"thievery": "dex",
}

type FeatLevels struct {
	Ancestry []int `json:"ancestry"`
	Class    []int `json:"class"`
	General  []int `json:"general"`
	Skill    []int `json:"skill"`
}

type ClassFeatureRef struct {
	Level int    `json:"level"`
	Id    string `json:"id"`
}

type Class struct {
	Id          string            `json:"id"`
	Name        string            `json:"name"`
	Book        string            `json:"book"`
	HP          int               `json:"hp"`
	Key         []string          `json:"key"`
	Perception  int               `json:"perception"`
	Saves       map[string]int    `json:"saves"`
	Attacks     map[string]int    `json:"attacks"`
	Defenses    map[string]int    `json:"defenses"`
	Trained     []string          `json:"trained"`
	TrainedMore int               `json:"trainedMore"`
	SkillChoice []string          `json:"skillChoice"`
	FeatLevels  FeatLevels        `json:"featLevels"`
	SkillUps    []int             `json:"skillIncreases"`
	Features    []ClassFeatureRef `json:"features"`
	// Tradition is the class's spell list ("bloodline" and "patron" when
	// the subclass decides); Casting is prepared or spontaneous.
	Tradition string `json:"tradition"`
	Casting   string `json:"casting"`
	Text      string `json:"text"`
}

// Feature is a class feature, an ancestry feature or a feat.
type Feature struct {
	Id     string   `json:"id"`
	Name   string   `json:"name"`
	Kind   string   `json:"kind"` // class, ancestry, general, skill (feats); class, ancestry (features)
	Level  int      `json:"level"`
	Traits []string `json:"traits"`
	Tags   []string `json:"tags"`
	// Actions: "1", "2", "3", "reaction", "free"; empty for passive.
	Actions string `json:"actions"`
	// Profs are the ranks it grants: perception, fortitude, reflex, will,
	// simple, martial, advanced, unarmed, unarmored, light, medium, heavy,
	// spellcasting, classdc and skill:<name>.
	Profs map[string]int `json:"profs"`
	// Choose is the tag of the options this feature asks to pick one of
	// (an arcane school, a bloodline...).
	Choose    string   `json:"choose"`
	Grants    []string `json:"grants"`
	Tradition string   `json:"tradition"`
	Prereqs   []string `json:"prereqs"`
	Rarity    string   `json:"rarity"`
	Text      string   `json:"text"`
}

type Ancestry struct {
	Id            string   `json:"id"`
	Name          string   `json:"name"`
	Book          string   `json:"book"`
	HP            int      `json:"hp"`
	Size          string   `json:"size"`
	Speed         int      `json:"speed"`
	Boosts        []string `json:"boosts"`
	FreeBoosts    int      `json:"freeBoosts"`
	Flaws         []string `json:"flaws"`
	Languages     []string `json:"languages"`
	MoreLanguages []string `json:"moreLanguages"`
	Vision        string   `json:"vision"`
	Traits        []string `json:"traits"`
	Rarity        string   `json:"rarity"`
	Features      []string `json:"features"`
	Text          string   `json:"text"`
}

type Heritage struct {
	Id       string   `json:"id"`
	Name     string   `json:"name"`
	Ancestry string   `json:"ancestry"` // empty: a versatile heritage, any ancestry
	Traits   []string `json:"traits"`
	Rarity   string   `json:"rarity"`
	Text     string   `json:"text"`
}

type Background struct {
	Id     string   `json:"id"`
	Name   string   `json:"name"`
	Rarity string   `json:"rarity"`
	Boosts []string `json:"boosts"` // choose one of these, and one free
	Skills []string `json:"skills"`
	Lore   []string `json:"lore"`
	Feat   []string `json:"feat"`
	Text   string   `json:"text"`
}

type Deity struct {
	Id             string            `json:"id"`
	Name           string            `json:"name"`
	Font           []string          `json:"font"`
	Sanctification map[string]any    `json:"sanctification"`
	Attribute      []string          `json:"attribute"`
	Skill          []string          `json:"skill"`
	Weapons        []string          `json:"weapons"`
	Domains        []string          `json:"domains"`
	Alternate      []string          `json:"alternate"`
	Spells         map[string]string `json:"spells"`
	Edicts         string            `json:"edicts"`
	Anathema       string            `json:"anathema"`
	Text           string            `json:"text"`
}

type Condition struct {
	Id     string `json:"id"`
	Name   string `json:"name"`
	Valued bool   `json:"valued"`
	Text   string `json:"text"`
}

type Spell struct {
	Id         string   `json:"id"`
	Name       string   `json:"name"`
	Rank       int      `json:"rank"`
	Traditions []string `json:"traditions"`
	Traits     []string `json:"traits"`
	Rarity     string   `json:"rarity"`
	Cast       string   `json:"cast"`
	Range      string   `json:"range"`
	Area       string   `json:"area"`
	Targets    string   `json:"targets"`
	Defense    string   `json:"defense"`
	Duration   string   `json:"duration"`
	Damage     []string `json:"damage"`
	Cantrip    bool     `json:"cantrip"`
	Focus      bool     `json:"focus"`
	Text       string   `json:"text"`
}

// Item is any piece of equipment; the fields a kind does not use are zero.
type Item struct {
	Id     string   `json:"id"`
	Name   string   `json:"name"`
	Level  int      `json:"level"`
	Price  float64  `json:"price"` // in gp
	Bulk   string   `json:"bulk"`  // "L", "-", "1"...
	Traits []string `json:"traits"`
	Rarity string   `json:"rarity"`
	Text   string   `json:"text"`
	Kind   string   `json:"kind,omitempty"` // gear: equipment, consumable, treasure, backpack, kit
	// weapons
	Category   string `json:"category,omitempty"` // simple, martial, advanced, unarmed; light, medium, heavy, unarmored
	Group      string `json:"group,omitempty"`
	Damage     string `json:"damage,omitempty"`
	DamageType string `json:"damageType,omitempty"`
	Range      int    `json:"range,omitempty"`
	Hands      string `json:"hands,omitempty"`
	Reload     string `json:"reload,omitempty"`
	// armor and shields
	AC           int `json:"ac,omitempty"`
	DexCap       int `json:"dexCap,omitempty"`
	CheckPenalty int `json:"checkPenalty,omitempty"`
	SpeedPenalty int `json:"speedPenalty,omitempty"`
	Strength     int `json:"strength,omitempty"`
	Hardness     int `json:"hardness,omitempty"`
	HP           int `json:"hp,omitempty"`
}

type Equipment struct {
	Weapons []*Item `json:"weapons"`
	Armor   []*Item `json:"armor"`
	Shields []*Item `json:"shields"`
	Gear    []*Item `json:"gear"`
}

type Strike struct {
	Name   string   `json:"name"`
	Bonus  int      `json:"bonus"`
	Damage string   `json:"damage"`
	Traits []string `json:"traits"`
	Ranged bool     `json:"ranged"`
	Range  int      `json:"range,omitempty"` // feet per range increment
}

type Ability struct {
	Name     string   `json:"name"`
	Actions  string   `json:"actions"`
	Traits   []string `json:"traits"`
	Category string   `json:"category"` // interaction, defensive, offensive
	Text     string   `json:"text"`
}

// Creature is a Monster Core stat block.
type Creature struct {
	Id          string         `json:"id"`
	Name        string         `json:"name"`
	Level       int            `json:"level"`
	Traits      []string       `json:"traits"`
	Rarity      string         `json:"rarity"`
	Size        string         `json:"size"`
	Perception  int            `json:"perception"`
	Senses      []string       `json:"senses"`
	Languages   []string       `json:"languages"`
	Skills      map[string]int `json:"skills"`
	Attrs       map[string]int `json:"attrs"`
	AC          int            `json:"ac"`
	HP          int            `json:"hp"`
	HPNote      string         `json:"hpNote"`
	Saves       map[string]int `json:"saves"`
	Speed       int            `json:"speed"`
	OtherSpeeds []string       `json:"otherSpeeds"`
	Immunities  []string       `json:"immunities"`
	Resistances []string       `json:"resistances"`
	Weaknesses  []string       `json:"weaknesses"`
	Strikes     []Strike       `json:"strikes"`
	Abilities   []Ability      `json:"abilities"`
	Spells      []string       `json:"spells"`
	Text        string         `json:"text"`
	// Adjust is "elite" or "weak" when the block has been adjusted.
	Adjust string `json:"adjust,omitempty"`
}
