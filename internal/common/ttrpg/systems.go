// Package ttrpg knows which tabletop games orgs can run and what about each
// one the shared tools need: what a campaign, a map or a character sheet is
// played under, how a fight takes turns, what dice a test is, which
// conditions a creature can carry, what money is called. The rules of a game
// live in that game's own package (internal/common/dnd, daggerheart, pf2e,
// cosmere); this one is the table of contents every tool reads first.
//
// Pure, shared by the server and the command line, imports nothing of orgs.
package ttrpg

import (
	"sort"
	"strings"
)

// The ids. A campaign writes one of these as #+CAMPAIGN_RULESET:; anything
// else a person might type is read by Normalize.
const (
	DnD5e       = "dnd5e"
	Daggerheart = "daggerheart"
	PF2e        = "pf2e"
	Cosmere     = "cosmere"
	BRP         = "brp"
	Fate        = "fate"
	Blades      = "bitd"
)

// Default is what a campaign, map or sheet that names no game is played under:
// orgs began as a D&D table, so every file written before games had names is one.
const Default = DnD5e

// Condition is one a creature can carry. Valued conditions carry a number
// (Pathfinder's frightened 2, Cosmere's exhausted 1) that the tracker counts
// down or up; Text is our own one-line reminder, never a game's rules text.
type Condition struct {
	Name   string `json:"name"`
	Valued bool   `json:"valued,omitempty"`
	// Ticks: the value drops by one at the end of the bearer's turn
	// (frightened), so the tracker can do it.
	Ticks bool   `json:"ticks,omitempty"`
	Text  string `json:"text"`
}

// Stat is one number a combatant shows in the tracker and on a token card.
type Stat struct {
	Id   string `json:"id"`
	Name string `json:"name"`
	// Track: a run of boxes marked off (Daggerheart's HP and Stress) rather
	// than a number counted down.
	Track bool `json:"track,omitempty"`
}

// Setting is one world of a game that has several: its own money and the
// name its magic's resource goes by.
type Setting struct {
	Id      string   `json:"id"`
	Name    string   `json:"name"`
	World   string   `json:"world"`
	Power   string   `json:"power"` // what Investiture is: Stormlight, Allomancy
	Coins   []string `json:"coins"` // the most valuable first
	Money   string   `json:"money"` // the one unit prices are tracked in
	Tagline string   `json:"tagline"`
}

// System is one game.
type System struct {
	Id        string `json:"id"`
	Name      string `json:"name"`      // what the table calls it
	Short     string `json:"short"`     // a badge: "5e", "DH", "PF2e", "CRPG"
	Icon      string `json:"icon"`      // one emoji
	Colour    string `json:"colour"`    // its accent, a hex colour
	Publisher string `json:"publisher"` // whose game it is
	Tagline   string `json:"tagline"`   // one line for a picker
	// Notice is the line a sheet or export carries: the licence the game's
	// material is used under, or the fan-content disclaimer.
	Notice string `json:"notice"`
	// Turns is how a fight goes round:
	//   initiative - everyone rolls, highest first (D&D, Pathfinder)
	//   spotlight  - no order: the spotlight passes, the GM spends Fear (Daggerheart)
	//   phases     - fast heroes, fast enemies, slow heroes, slow enemies (Cosmere)
	//   ranks      - no roll: highest DEX acts first (Basic Roleplaying)
	//   skill      - no roll: highest Notice or Empathy acts first (Fate)
	//   clocks     - no turns: the GM tracks progress clocks, the crew's heat (Blades in the Dark)
	Turns string `json:"turns"`
	// Actions a turn has, for the tracker's pips: 3 in Pathfinder, 2 fast /
	// 3 slow in Cosmere (Actions is the slow count), 0 = not counted.
	Actions int `json:"actions"`
	// Dice is the test: "d20", "2d12" (Hope and Fear), "d20+plot".
	Dice string `json:"dice"`
	// Defense is what an attack is rolled against: "AC", "Evasion", "Defense".
	Defense string `json:"defense"`
	// Initiative is what the tracker rolls when it has turns to roll for.
	Initiative string `json:"initiative"`
	// Foe is what the game calls a monster: "monster", "adversary", "creature".
	Foe string `json:"foe"`
	// Stats are what the tracker shows for each combatant beyond its name.
	Stats      []Stat      `json:"stats"`
	Conditions []Condition `json:"conditions"`
	// Coins, from the most valuable down.
	Coins  []string `json:"coins"`
	Levels int      `json:"levels"` // the highest level a hero reaches
	// GM is the GM's own resource, when the game has one ("Fear").
	GM string `json:"gm,omitempty"`
	// Setting is the world its generators speak of by default.
	Setting string `json:"setting"`
	// Settings are the worlds a game is played in when it has more than one
	// (the Cosmere RPG: Stormlight and Mistborn), the first the default.
	Settings []Setting `json:"settings,omitempty"`
	// Ready: the game's engine is built. A campaign may name a game that is
	// not ready yet; its tools then fall back to the shared ones.
	Ready bool `json:"ready"`
}

var systems = []System{
	{
		Id: DnD5e, Name: "Dungeons & Dragons 5e", Short: "5e", Icon: "🐉", Colour: "#b3261e",
		Publisher: "Wizards of the Coast",
		Tagline:   "d20 heroics: classes, spell slots, initiative and hit points.",
		Notice:    "Uses the System Reference Document 5.1, licensed under CC-BY-4.0 by Wizards of the Coast.",
		Turns:     "initiative", Dice: "d20", Defense: "AC", Initiative: "d20 + Dex", Foe: "monster",
		Stats: []Stat{{Id: "hp", Name: "HP"}, {Id: "ac", Name: "AC"}},
		Conditions: []Condition{
			{Name: "Blinded", Text: "Can't see; attacks against have advantage, its own have disadvantage."},
			{Name: "Charmed", Text: "Can't attack the charmer, who has advantage socially."},
			{Name: "Deafened", Text: "Can't hear."},
			{Name: "Frightened", Text: "Disadvantage while the source is in sight; can't move closer."},
			{Name: "Grappled", Text: "Speed 0."},
			{Name: "Incapacitated", Text: "No actions or reactions."},
			{Name: "Invisible", Text: "Unseen; its attacks have advantage, attacks against disadvantage."},
			{Name: "Paralyzed", Text: "Incapacitated, fails Str and Dex saves; hits within 5 ft are crits."},
			{Name: "Petrified", Text: "Turned to stone; incapacitated, resists all damage."},
			{Name: "Poisoned", Text: "Disadvantage on attacks and ability checks."},
			{Name: "Prone", Text: "Crawls; melee against has advantage, ranged disadvantage."},
			{Name: "Restrained", Text: "Speed 0; disadvantage on attacks and Dex saves."},
			{Name: "Stunned", Text: "Incapacitated, fails Str and Dex saves."},
			{Name: "Unconscious", Text: "Prone and helpless; hits within 5 ft are crits."},
			{Name: "Exhaustion", Valued: true, Text: "Levels of weariness, six is death."},
			{Name: "Concentrating", Text: "Holding a spell; a hit asks for a Con save."},
			{Name: "Dodging", Text: "Attacks against have disadvantage until its next turn."},
			{Name: "Hidden", Text: "Unseen and unheard."},
		},
		Coins: []string{"pp", "gp", "ep", "sp", "cp"}, Levels: 20,
		Setting: "the Forgotten Realms' kind of high fantasy", Ready: true,
	},
	{
		Id: Daggerheart, Name: "Daggerheart", Short: "DH", Icon: "🗡️", Colour: "#7b3fa0",
		Publisher: "Darrington Press",
		Tagline:   "Hope and Fear on two d12s; the spotlight, not initiative; damage marks Hit Points by threshold.",
		Notice:    "Daggerheart material is Public Game Content under the Darrington Press Community Gaming License. www.darringtonpress.com/license",
		Turns:     "spotlight", Dice: "2d12", Defense: "Evasion", Initiative: "", Foe: "adversary",
		Stats: []Stat{{Id: "hp", Name: "HP", Track: true}, {Id: "stress", Name: "Stress", Track: true}, {Id: "difficulty", Name: "Difficulty"}},
		Conditions: []Condition{
			{Name: "Hidden", Text: "Out of every enemy's sight: rolls against it have disadvantage."},
			{Name: "Restrained", Text: "Can't move, but can still act where it stands."},
			{Name: "Vulnerable", Text: "Every roll against it has advantage."},
		},
		Coins: []string{"chest", "bag", "handful"}, Levels: 10, GM: "Fear",
		Setting: "the Witherwild", Ready: false,
	},
	{
		Id: PF2e, Name: "Pathfinder 2e", Short: "PF2e", Icon: "🧭", Colour: "#1f5fa8",
		Publisher: "Paizo",
		Tagline:   "Three actions a turn, four degrees of success, proficiency that grows with level.",
		Notice:    "Pathfinder material from the Pathfinder Remaster under the ORC License (Paizo Inc.). Not published, endorsed or approved by Paizo.",
		Turns:     "initiative", Actions: 3, Dice: "d20", Defense: "AC", Initiative: "Perception", Foe: "creature",
		Stats: []Stat{{Id: "hp", Name: "HP"}, {Id: "ac", Name: "AC"}},
		Conditions: []Condition{
			{Name: "Blinded", Text: "Can't see; everything is hidden to it, -4 to Perception."},
			{Name: "Clumsy", Valued: true, Text: "Penalty to Dex-based checks and DCs, AC and Reflex."},
			{Name: "Concealed", Text: "DC 5 flat check to target it."},
			{Name: "Confused", Text: "Off-guard; acts at random, attacks the nearest."},
			{Name: "Controlled", Text: "Someone else decides its actions."},
			{Name: "Dazzled", Text: "Everything is concealed to it."},
			{Name: "Deafened", Text: "Can't hear; -2 to Perception."},
			{Name: "Doomed", Valued: true, Text: "Dies at dying 4 minus this."},
			{Name: "Drained", Valued: true, Text: "Penalty to Con checks and Fortitude; loses level × value HP."},
			{Name: "Dying", Valued: true, Text: "Recovery checks each turn; dead at dying 4."},
			{Name: "Encumbered", Text: "Clumsy 1 and 10 ft slower."},
			{Name: "Enfeebled", Valued: true, Text: "Penalty to Str-based rolls and DCs."},
			{Name: "Fascinated", Text: "-2 to Perception and skills; can't use concentrate actions on others."},
			{Name: "Fatigued", Text: "-1 to AC and saves; no exploration activity."},
			{Name: "Fleeing", Text: "Must spend its actions getting away."},
			{Name: "Frightened", Valued: true, Ticks: true, Text: "Penalty to every check and DC; drops by 1 at the end of its turn."},
			{Name: "Grabbed", Text: "Off-guard and immobilized; manipulate actions need a DC 5 flat check."},
			{Name: "Hidden", Text: "Its square is known, not it: DC 11 flat check to target."},
			{Name: "Immobilized", Text: "Can't use actions with the move trait."},
			{Name: "Invisible", Text: "Undetected unless it is noticed; then hidden."},
			{Name: "Off-Guard", Text: "-2 to AC."},
			{Name: "Paralyzed", Text: "Off-guard; can't act except to Recall Knowledge."},
			{Name: "Persistent Damage", Valued: true, Text: "Damage at the end of each turn; DC 15 flat check to end it."},
			{Name: "Petrified", Text: "Turned to stone."},
			{Name: "Prone", Text: "Off-guard, -2 to attacks; Stand to get up."},
			{Name: "Quickened", Text: "One extra action a turn, for what gave it."},
			{Name: "Restrained", Text: "Off-guard and immobilized; can only Escape or Force Open."},
			{Name: "Sickened", Valued: true, Text: "Penalty to every check and DC; can't drink or eat."},
			{Name: "Slowed", Valued: true, Text: "Loses that many actions each turn."},
			{Name: "Stunned", Valued: true, Text: "Loses that many actions in total."},
			{Name: "Stupefied", Valued: true, Text: "Penalty to mental checks and DCs; spells may fail."},
			{Name: "Unconscious", Text: "Off-guard, -4 to AC, Perception and Reflex; blinded."},
			{Name: "Undetected", Text: "Its square is unknown: guess, then DC 11 flat check."},
			{Name: "Wounded", Valued: true, Text: "Adds to dying when it next goes down."},
		},
		Coins: []string{"pp", "gp", "sp", "cp"}, Levels: 20,
		Setting: "Golarion and the Inner Sea", Ready: false,
	},
	{
		Id: Cosmere, Name: "Cosmere RPG", Short: "CRPG", Icon: "🌀", Colour: "#2a8f8f",
		Publisher: "Brotherwise Games",
		Tagline:   "A d20 and the plot die; fast and slow turns; three defenses; Focus and Investiture.",
		Notice:    "This is unofficial fan content, created and shared for non-commercial use. It has not been reviewed by Dragonsteel Entertainment, LLC or Brotherwise Games, LLC.",
		Turns:     "phases", Actions: 3, Dice: "d20+plot", Defense: "Defense", Initiative: "", Foe: "adversary",
		Stats: []Stat{{Id: "hp", Name: "Health"}, {Id: "focus", Name: "Focus"}, {Id: "investiture", Name: "Invest."}, {Id: "ac", Name: "Phys. def."}},
		Conditions: []Condition{
			{Name: "Afflicted", Valued: true, Text: "Takes the given damage at the end of each of its turns."},
			{Name: "Determined", Text: "Once, may add an Opportunity to a failed test; then it ends."},
			{Name: "Disoriented", Text: "No reactions; tests that rely on its senses gain a disadvantage."},
			{Name: "Empowered", Text: "Advantage on every test this scene; Investiture refills each turn."},
			{Name: "Enhanced", Valued: true, Text: "An attribute counts as that much higher (defenses and pools unchanged)."},
			{Name: "Exhausted", Valued: true, Text: "That penalty on every test; a long rest lowers it by 1."},
			{Name: "Focused", Text: "Abilities cost 1 less focus."},
			{Name: "Immobilized", Text: "Movement 0; can't move or be moved."},
			{Name: "Prone", Text: "Slowed; melee attacks against it gain an advantage. Standing costs a free action and 5 ft."},
			{Name: "Restrained", Text: "Movement 0; a disadvantage on every test but escaping."},
			{Name: "Slowed", Text: "Movement halved."},
			{Name: "Stunned", Text: "Two fewer actions on its turn and no reaction."},
			{Name: "Surprised", Text: "No reaction at the start of combat, no fast turn, one fewer action."},
			{Name: "Unconscious", Text: "Prone, movement 0, can't act or react; may end it when healed or at the end of a turn."},
			{Name: "Depleted", Text: "Out of a metal: can't use the powers that need it until refilled (Mistborn)."},
			{Name: "Diminished", Valued: true, Text: "An attribute counts as that much lower (defenses and pools unchanged; Mistborn)."},
		},
		Coins: []string{"mark"}, Levels: 21,
		Setting: "Roshar, the world of the Stormlight Archive", Ready: false,
		Settings: []Setting{
			{Id: "stormlight", Name: "Stormlight", World: "Roshar", Power: "Stormlight", Coins: []string{"broam", "mark", "chip"}, Money: "mk",
				Tagline: "The Knights Radiant return: spren bonds, surges and highstorms."},
			{Id: "mistborn", Name: "Mistborn", World: "Scadrial", Power: "Allomancy", Coins: []string{"note", "boxing", "clip"}, Money: "bx",
				Tagline: "The Final Empire: Mistings burn metals, skaa plot against the Lord Ruler."},
		},
	},
	{
		Id: BRP, Name: "Basic Roleplaying", Short: "BRP", Icon: "🎲", Colour: "#7a5c2e",
		Publisher: "Chaosium",
		Tagline:   "Percentile skills, characteristics rolled on 3d6, hit points that go down fast.",
		Notice:    "This product is licensed under the ORC License held in the Library of Congress at TX 9-307-067 and available online at various locations including www.chaosium.com/orclicense, www.azoralaw.com/orclicense, www.gencon.com/orclicense and others. All warranties are disclaimed as set forth therein. Based on \"Basic Roleplaying: Universal Game Engine,\" copyright © 2024 Chaosium Inc., by Jason Durall and Steve Perrin.",
		Turns:     "ranks", Dice: "d100", Defense: "Parry or Dodge", Initiative: "DEX", Foe: "creature",
		Stats: []Stat{{Id: "hp", Name: "HP"}, {Id: "pp", Name: "PP"}, {Id: "armor", Name: "Armor"}},
		Conditions: []Condition{
			{Name: "Major Wound", Text: "One blow took half its hit points or more: a lasting injury."},
			{Name: "Unconscious", Text: "Down; can't act."},
			{Name: "Dying", Text: "At 0 hit points or below: dies without help."},
			{Name: "Bleeding", Valued: true, Text: "Loses that many hit points each round until treated."},
			{Name: "Stunned", Text: "Can only defend this round."},
			{Name: "Prone", Text: "On the ground: easier to hit in melee, harder at range."},
			{Name: "Grappled", Text: "Held: can only struggle free or strike the holder."},
			{Name: "Fatigued", Text: "Worn out: skills are harder until rested."},
		},
		Coins: []string{"currency"}, Levels: 0,
		Setting: "any world the table brings", Ready: false,
	},
	{
		Id: Fate, Name: "Fate Core", Short: "Fate", Icon: "➕", Colour: "#3d6fb0",
		Publisher: "Evil Hat Productions",
		Tagline:   "Aspects, fate points and the ladder: 4dF plus a skill against opposition.",
		Notice:    "This work is based on Fate Core System and Fate Accelerated Edition (found at http://www.faterpg.com/), products of Evil Hat Productions, LLC, developed, authored, and edited by Leonard Balsera, Brian Engard, Jeremy Keller, Ryan Macklin, Mike Olson, Clark Valentine, Amanda Valentine, Fred Hicks, and Rob Donoghue, and licensed for our use under the Creative Commons Attribution 3.0 Unported license (http://creativecommons.org/licenses/by/3.0/). Fate™ is a trademark of Evil Hat Productions, LLC.",
		Turns:     "skill", Dice: "4dF", Defense: "an opposed roll", Initiative: "Notice", Foe: "opposition",
		Stats: []Stat{{Id: "stress", Name: "Stress", Track: true}, {Id: "mental", Name: "Mental", Track: true}},
		Conditions: []Condition{
			{Name: "Mild Consequence", Text: "Absorbs 2 shifts; clears after a scene once recovery starts."},
			{Name: "Moderate Consequence", Text: "Absorbs 4 shifts; clears after a session once recovery starts."},
			{Name: "Severe Consequence", Text: "Absorbs 6 shifts; clears after a scenario once recovery starts."},
			{Name: "Taken Out", Text: "Out of the conflict; the opponent decides what happens to it."},
			{Name: "Conceded", Text: "Gave in before the roll: gets a fate point (and one per consequence taken)."},
		},
		Coins: []string{"fate point"}, Levels: 0, GM: "Fate points",
		Setting: "any world the table brings", Ready: false,
	},
	{
		Id: Blades, Name: "Blades in the Dark", Short: "BitD", Icon: "🗡️", Colour: "#5b4a8a",
		Publisher: "One Seven Design",
		Tagline:   "A crew of scoundrels: d6 pools, position and effect, stress, heat and clocks.",
		Notice:    "This work is based on Blades in the Dark (found at http://www.bladesinthedark.com/), product of One Seven Design, developed and authored by John Harper, and licensed for our use under the Creative Commons Attribution 3.0 Unported license (http://creativecommons.org/licenses/by/3.0/). Blades in the Dark™ is a trademark of One Seven Design.",
		Turns:     "clocks", Dice: "d6 pool", Defense: "", Initiative: "", Foe: "threat",
		Stats: []Stat{{Id: "stress", Name: "Stress", Track: true}, {Id: "harm", Name: "Harm"}},
		Conditions: []Condition{
			{Name: "Cold", Text: "Trauma: not moved by emotional appeals or social bonds."},
			{Name: "Haunted", Text: "Trauma: lost in reverie, sees and hears things."},
			{Name: "Obsessed", Text: "Trauma: enthralled by one thing."},
			{Name: "Paranoid", Text: "Trauma: imagines danger everywhere, can't trust others."},
			{Name: "Reckless", Text: "Trauma: little regard for one's own safety."},
			{Name: "Soft", Text: "Trauma: lost one's edge; attached to easy pleasures."},
			{Name: "Unstable", Text: "Trauma: emotional state is volatile."},
			{Name: "Vicious", Text: "Trauma: seeks out chances to hurt people."},
		},
		Coins: []string{"coin"}, Levels: 0, GM: "Clocks",
		Setting: "a haunted industrial city of the table's making", Ready: false,
	},
}

// All is every game, in the order a picker lists them.
func All() []System {
	return append([]System(nil), systems...)
}

// Get is a game by id or by anything Normalize reads; false when unknown.
func Get(id string) (System, bool) {
	n := Normalize(id)
	for _, s := range systems {
		if s.Id == n {
			return s, true
		}
	}
	return System{}, false
}

// Of is the game an id names, the default game when it names none.
func Of(id string) System {
	if s, ok := Get(id); ok {
		return s
	}
	s, _ := Get(Default)
	return s
}

var aliases = map[string]string{
	"dnd": DnD5e, "dnd5e": DnD5e, "5e": DnD5e, "d&d": DnD5e, "d&d5e": DnD5e, "dungeons&dragons": DnD5e,
	"dnd2024": DnD5e, "5.5e": DnD5e, "srd": DnD5e,
	"daggerheart": Daggerheart, "dh": Daggerheart, "dagger": Daggerheart,
	"pf2e": PF2e, "pf2": PF2e, "pathfinder": PF2e, "pathfinder2e": PF2e, "pathfinder2": PF2e,
	"pathfinderremaster": PF2e, "pf": PF2e,
	"cosmere": Cosmere, "cosmererpg": Cosmere, "crpg": Cosmere, "stormlight": Cosmere,
	"stormlightrpg": Cosmere, "roshar": Cosmere, "mistborn": Cosmere, "mistbornrpg": Cosmere,
	"scadrial": Cosmere,
	"brp": BRP, "basicroleplaying": BRP, "brpuniversalgameengine": BRP, "basicroleplayinguniversalgameengine": BRP,
	"chaosium": BRP, "d100": BRP, "percentile": BRP,
	"fate": Fate, "fatecore": Fate, "fatecoresystem": Fate, "fatecondensed": Fate, "fae": Fate, "fateaccelerated": Fate,
	"bitd": Blades, "blades": Blades, "bladesinthedark": Blades, "forgedinthedark": Blades, "fitd": Blades,
}

// Normalize reads what a person writes for a game ("D&D", "Pathfinder 2e",
// "Stormlight") as its id; "" for nothing it knows.
func Normalize(s string) string {
	k := strings.ToLower(s)
	k = strings.NewReplacer(" ", "", "-", "", "_", "", ".0", "").Replace(k)
	// A second pass: the first one joins the words these are made of.
	k = strings.NewReplacer("2ndedition", "2e", "secondedition", "2e", "edition", "e", "and", "&").Replace(k)
	if id, ok := aliases[k]; ok {
		return id
	}
	return ""
}

// Ids is every id, sorted, for messages that list what may be written.
func Ids() []string {
	out := []string{}
	for _, s := range systems {
		out = append(out, s.Id)
	}
	sort.Strings(out)
	return out
}

// SetReady lets a game's package say its engine is built, from its init().
func SetReady(id string) {
	for i := range systems {
		if systems[i].Id == id {
			systems[i].Ready = true
		}
	}
}

// settingWords are the words that name a game and one of its settings.
var settingWords = map[string]string{
	"stormlight": "stormlight", "stormlightrpg": "stormlight", "roshar": "stormlight",
	"mistborn": "mistborn", "mistbornrpg": "mistborn", "scadrial": "mistborn",
}

// SettingOf is the setting a word names along with its game ("mistborn" is
// the Cosmere RPG on Scadrial), "" when it names only a game.
func SettingOf(word string) string {
	k := strings.NewReplacer(" ", "", "-", "", "_", "").Replace(strings.ToLower(word))
	return settingWords[k]
}

// SettingFor is a game's setting by id, its first when id names none of them;
// the zero Setting for a game with only one world.
func (s System) SettingFor(id string) Setting {
	for _, st := range s.Settings {
		if st.Id == strings.ToLower(id) || st.Id == SettingOf(id) {
			return st
		}
	}
	if len(s.Settings) > 0 {
		return s.Settings[0]
	}
	return Setting{}
}
