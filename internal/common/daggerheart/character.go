package daggerheart

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Character is everything a sheet records that is not worked out from
// something else: the choices made at creation and at every level, and the
// state of play (marked Hit Points and Stress, Hope, armour slots).
type Character struct {
	Id       string `json:"id"`
	Name     string `json:"name"`
	Pronouns string `json:"pronouns"`
	Player   string `json:"player"`
	Level    int    `json:"level"`

	Class    string `json:"class"`
	Subclass string `json:"subclass"`
	// Ancestry is one ancestry, or a mixed one: Ancestry gives its first
	// feature and Ancestry2 the second feature of its own.
	Ancestry  string `json:"ancestry"`
	Ancestry2 string `json:"ancestry2,omitempty"`
	Community string `json:"community"`

	// Traits are the modifiers assigned at creation (+2 +1 +1 +0 +0 -1).
	Traits map[string]int `json:"traits"`
	// Experiences are the two taken at creation, at +2.
	Experiences []string `json:"experiences"`
	// Cards are the two domain cards taken at creation.
	Cards []string `json:"cards"`
	// Vault is the acquired cards not in the loadout.
	Vault []string `json:"vault"`

	Primary   string   `json:"primary"`
	Secondary string   `json:"secondary"`
	Armor     string   `json:"armor"`
	Spare     []string `json:"spare"`     // inventory weapons, up to two
	Inventory []string `json:"inventory"` // everything else carried
	ClassItem string   `json:"classItem"`
	Gold      Gold     `json:"gold"`

	// Choices are what features and cards asked to be decided (an element,
	// a patron), by Choice id.
	Choices map[string][]string `json:"choices"`

	// Levels are the choices made on each level-up, from level 2 up.
	Levels []Climb `json:"levels"`

	// Play state.
	HPMarked     int      `json:"hpMarked"`
	StressMarked int      `json:"stressMarked"`
	Hope         int      `json:"hope"`
	ArmorMarked  int      `json:"armorMarked"`
	Scars        int      `json:"scars"`
	Conditions   []string `json:"conditions"`
	// The short rests taken in a row (a fourth rest must be long).
	ShortRests int `json:"shortRests"`
	// Res are the class extras' play state by ResourceKeys name (extras.go).
	Res map[string]string `json:"res,omitempty"`

	// The look: clothes, eyes, body, skin, attitude (the sheet's
	// "Character Description" lines), and a picture.
	Look  map[string]string `json:"look"`
	Image string            `json:"image"`
	// SheetSkin is the look worg's sheet wears (DH_SHEET_SKIN; empty is
	// the plain paper). The skins are worg's own (sheetskins.ts).
	SheetSkin string `json:"sheetSkin,omitempty"`
	// Extra are the sheet's own sections the engine does not write
	// (background, connections, notes), kept as they are.
	Extra []string `json:"-"`
}

// Gold is counted in handfuls, bags and chests: ten of one make one of the next.
type Gold struct {
	Handfuls int `json:"handfuls"`
	Bags     int `json:"bags"`
	Chests   int `json:"chests"`
}

// Add gains (or with a negative count spends) handfuls, carrying into bags
// and chests as the sheet's boxes do.
func (g Gold) Add(handfuls int) Gold {
	total := g.Chests*100 + g.Bags*10 + g.Handfuls + handfuls
	if total < 0 {
		total = 0
	}
	return Gold{Chests: total / 100, Bags: total / 10 % 10, Handfuls: total % 10}
}

func (g Gold) String() string {
	parts := []string{}
	if g.Chests > 0 {
		parts = append(parts, plural(g.Chests, "chest"))
	}
	if g.Bags > 0 {
		parts = append(parts, plural(g.Bags, "bag"))
	}
	if g.Handfuls > 0 || len(parts) == 0 {
		parts = append(parts, plural(g.Handfuls, "handful"))
	}
	return strings.Join(parts, ", ")
}

func plural(n int, w string) string {
	if n == 1 {
		return "1 " + w
	}
	return fmt.Sprintf("%d %ss", n, w)
}

// Climb is what one level's climb chose.
type Climb struct {
	Level int `json:"level"`
	// Experience is the one gained at levels 2, 5 and 8.
	Experience string `json:"experience,omitempty"`
	// Advancements are the two (or one costing two) taken.
	Advancements []Taken `json:"advancements"`
	// Card is the domain card every level brings.
	Card string `json:"card"`
	// Exchange swaps an acquired card for another of the same level or lower.
	ExchangeOut string `json:"exchangeOut,omitempty"`
	ExchangeIn  string `json:"exchangeIn,omitempty"`
	// A Beastbound Ranger's companion levels too: an Experience whenever
	// the character gains one, and an upgrade from its sheet every level.
	CompanionExp string `json:"companionExp,omitempty"`
	Companion    Taken  `json:"companion,omitempty"`
}

// Taken is one advancement and what it was spent on: the two traits, the two
// Experiences, the card, or the class/domain/subclass a multiclass took.
type Taken struct {
	Id    string   `json:"id"`
	Picks []string `json:"picks,omitempty"`
}

// ---- the sheet -------------------------------------------------------------

// Attack is a weapon as the sheet's Active Weapons box shows it.
type Attack struct {
	Name    string `json:"name"`
	Slot    string `json:"slot"` // primary, secondary, spare
	Trait   string `json:"trait"`
	Mod     int    `json:"mod"`
	Range   string `json:"range"`
	Damage  string `json:"damage"` // with Proficiency: "2d8+1 phy"
	Burden  string `json:"burden"`
	Feature string `json:"feature"`
	Magic   bool   `json:"magic"`
}

// SheetFeature is a feature and where it came from.
type SheetFeature struct {
	Name   string `json:"name"`
	Text   string `json:"text"`
	Source string `json:"source"` // "Bard", "Troubadour · Foundation", "Elf", "Loreborne"
	Kind   string `json:"kind"`   // hope, class, foundation, specialization, mastery, ancestry, community
	// Choice is what was decided for it ("Fire", "The Hollow King · Secrets").
	Choice string `json:"choice,omitempty"`
}

// SheetCard is a domain card on the sheet.
type SheetCard struct {
	*Card
	DomainName string `json:"domainName"`
	Vault      bool   `json:"vault"`
}

// SheetExperience is an Experience and its modifier.
type SheetExperience struct {
	Name  string `json:"name"`
	Bonus int    `json:"bonus"`
}

// Sheet is a character worked out: everything the character sheet shows.
type Sheet struct {
	Character *Character `json:"character"`
	Name      string     `json:"name"`
	Level     int        `json:"level"`
	Tier      int        `json:"tier"`

	ClassName     string   `json:"className"`
	SubclassName  string   `json:"subclassName"`
	ClassLine     string   `json:"classLine"` // "Bard (Troubadour) 3"
	Heritage      string   `json:"heritage"`  // "Elf · Loreborne", "Elf/Orc · Loreborne"
	AncestryName  string   `json:"ancestryName"`
	CommunityName string   `json:"communityName"`
	Domains       []string `json:"domains"`     // ids
	DomainNames   []string `json:"domainNames"` // "Grace", "Codex"
	Spellcast     string   `json:"spellcast"`   // a trait id, "" for none
	Multiclass    string   `json:"multiclass,omitempty"`

	Traits       map[string]int    `json:"traits"`
	TraitMarked  map[string]bool   `json:"traitMarked"`
	Evasion      int               `json:"evasion"`
	ArmorScore   int               `json:"armorScore"`
	ArmorSlots   int               `json:"armorSlots"`
	Major        int               `json:"major"`
	Severe       int               `json:"severe"`
	HPMax        int               `json:"hpMax"`
	StressMax    int               `json:"stressMax"`
	HopeMax      int               `json:"hopeMax"`
	Proficiency  int               `json:"proficiency"`
	Experiences  []SheetExperience `json:"experiences"`
	Attacks      []Attack          `json:"attacks"`
	ArmorName    string            `json:"armorName"`
	ArmorFeature string            `json:"armorFeature"`
	Features     []SheetFeature    `json:"features"`
	Loadout      []SheetCard       `json:"loadout"`
	VaultCards   []SheetCard       `json:"vaultCards"`
	Questions    []string          `json:"questions"`
	Connections  []string          `json:"connections"`

	HPMarked     int      `json:"hpMarked"`
	StressMarked int      `json:"stressMarked"`
	Hope         int      `json:"hope"`
	ArmorMarked  int      `json:"armorMarked"`
	Conditions   []string `json:"conditions"`
	Gold         Gold     `json:"gold"`
	// HPPercent is how much of the HP track is still unmarked, for the bars
	// lists draw ("hale" to "dying" in Health).
	HPPercent int    `json:"hpPercent"`
	Health    string `json:"health"`
	// The class's extras (extras.go): its dice and tokens, the Druid's
	// forms (those of its tier) and the one taken, and a companion.
	Resources    []Resource      `json:"resources,omitempty"`
	Beastforms   []*Beastform    `json:"beastforms,omitempty"`
	Beastform    *Beastform      `json:"beastform,omitempty"`
	BeastEvasion int             `json:"beastEvasion,omitempty"`
	BeastAttack  *Attack         `json:"beastAttack,omitempty"`
	Companion    *SheetCompanion `json:"companion,omitempty"`
	// Problems are choices the rules do not allow (a card above the level, a
	// subclass of another class), said rather than silently fixed.
	Problems []string `json:"problems,omitempty"`
}

var (
	evasionMod = regexp.MustCompile(`([+\-−]\d+) to Evasion`)
	traitMod   = regexp.MustCompile(`([+\-−]\d+) to (Agility|Strength|Finesse|Instinct|Presence|Knowledge)`)
)

func signedInt(s string) int {
	n, _ := strconv.Atoi(strings.ReplaceAll(strings.ReplaceAll(s, "−", "-"), "+", ""))
	return n
}

// Compute works a character out.
func Compute(c *Character, r *Rules) *Sheet {
	if c.Level < 1 {
		c.Level = 1
	}
	s := &Sheet{Character: c, Name: c.Name, Level: c.Level, Tier: TierOf(c.Level),
		Traits: map[string]int{}, TraitMarked: map[string]bool{}}
	cls := r.Class(c.Class)
	sub := r.Subclass(c.Subclass)
	if cls != nil {
		s.ClassName = cls.Name
		s.Evasion, s.HPMax = cls.Evasion, cls.HP
		s.Domains = append(s.Domains, cls.Domains...)
		s.Questions, s.Connections = cls.Questions, cls.Connections
	} else if c.Class != "" {
		s.ClassName = c.Class
		s.Problems = append(s.Problems, fmt.Sprintf("no class called %q", c.Class))
	}
	if sub != nil {
		s.SubclassName = sub.Name
		s.Spellcast = sub.Spellcast
		if cls != nil && sub.Class != "" && sub.Class != cls.Id {
			s.Problems = append(s.Problems, fmt.Sprintf("%s is a %s subclass, not a %s one", sub.Name, sub.Class, cls.Name))
		}
	}
	s.ClassLine = strings.TrimSpace(s.ClassName)
	if s.SubclassName != "" {
		s.ClassLine += " (" + s.SubclassName + ")"
	}
	s.ClassLine = fmt.Sprintf("%s %d", s.ClassLine, c.Level)

	// Heritage.
	anc, anc2 := r.Ancestry(c.Ancestry), r.Ancestry(c.Ancestry2)
	com := r.Community(c.Community)
	if anc != nil {
		s.AncestryName = anc.Name
		if anc2 != nil && anc2.Id != anc.Id {
			s.AncestryName += "/" + anc2.Name
		}
	}
	if com != nil {
		s.CommunityName = com.Name
	}
	s.Heritage = strings.Trim(s.AncestryName+" · "+s.CommunityName, " ·")

	// Traits: the assigned modifiers, then +1s from advancements. A trait
	// raised in this tier is marked; tier achievements at 5 and 8 clear marks.
	for _, t := range TraitOrder {
		s.Traits[t] = c.Traits[t]
	}
	s.HopeMax = 6 - c.Scars
	s.StressMax = 6
	s.Proficiency = 1
	exps := []SheetExperience{}
	for _, e := range c.Experiences {
		if strings.TrimSpace(e) != "" {
			exps = append(exps, SheetExperience{Name: e, Bonus: 2})
		}
	}
	acquired := append([]string{}, c.Cards...)
	subTier := 1
	if sub == nil {
		subTier = 0
	}
	multi := []string{} // class, domain, subclass
	multiTier := 0
	levels := append([]Climb{}, c.Levels...)
	sort.SliceStable(levels, func(a, b int) bool { return levels[a].Level < levels[b].Level })
	for _, lv := range levels {
		if lv.Level > c.Level {
			continue
		}
		if lv.Level == 2 || lv.Level == 5 || lv.Level == 8 {
			s.Proficiency++
			if lv.Experience != "" {
				exps = append(exps, SheetExperience{Name: lv.Experience, Bonus: 2})
			}
			if lv.Level >= 5 {
				s.TraitMarked = map[string]bool{}
			}
		}
		for _, a := range lv.Advancements {
			switch a.Id {
			case AdvTraits:
				for _, t := range a.Picks {
					s.Traits[t]++
					s.TraitMarked[t] = true
				}
			case AdvHP:
				s.HPMax++
			case AdvStress:
				s.StressMax++
			case AdvExperiences:
				for _, p := range a.Picks {
					for i := range exps {
						if strings.EqualFold(exps[i].Name, p) {
							exps[i].Bonus++
						}
					}
				}
			case AdvCard:
				acquired = append(acquired, a.Picks...)
			case AdvEvasion:
				s.Evasion++
			case AdvSubclass:
				if len(multi) == 3 && len(a.Picks) > 0 && a.Picks[0] == multi[2] {
					multiTier++
				} else {
					subTier++
				}
			case AdvProficiency:
				s.Proficiency++
			case AdvMulticlass:
				if len(a.Picks) >= 3 {
					multi = a.Picks
					multiTier = 1
				}
			}
		}
		if lv.Card != "" {
			acquired = append(acquired, lv.Card)
		}
		if lv.ExchangeOut != "" && lv.ExchangeIn != "" {
			for i, id := range acquired {
				if id == lv.ExchangeOut {
					acquired[i] = lv.ExchangeIn
					break
				}
			}
		}
	}
	s.Experiences = exps

	// Features, in the order the sheet reads them.
	if cls != nil {
		if cls.Hope.Name != "" {
			s.Features = append(s.Features, SheetFeature{Name: cls.Hope.Name, Text: cls.Hope.Text, Source: cls.Name + " · Hope", Kind: "hope"})
		}
		for _, f := range cls.Features {
			s.Features = append(s.Features, SheetFeature{Name: f.Name, Text: f.Text, Source: cls.Name, Kind: "class"})
		}
	}
	addSub := func(sc *Subclass, tier int) {
		if sc == nil {
			return
		}
		parts := [][]Feature{sc.Foundation, sc.Specialization, sc.Mastery}
		names := []string{"Foundation", "Specialization", "Mastery"}
		for i := 0; i < tier && i < 3; i++ {
			for _, f := range parts[i] {
				s.Features = append(s.Features, SheetFeature{Name: f.Name, Text: f.Text, Source: sc.Name + " · " + names[i], Kind: strings.ToLower(names[i])})
			}
		}
	}
	addSub(sub, subTier)
	if len(multi) == 3 {
		mc, msc := r.Class(multi[0]), r.Subclass(multi[2])
		if mc != nil {
			s.Multiclass = mc.Name
			s.Domains = append(s.Domains, multi[1])
			for _, f := range mc.Features {
				s.Features = append(s.Features, SheetFeature{Name: f.Name, Text: f.Text, Source: mc.Name + " (multiclass)", Kind: "class"})
			}
		}
		addSub(msc, multiTier)
		if s.Spellcast == "" && msc != nil {
			s.Spellcast = msc.Spellcast
		}
	}
	if anc != nil {
		f1 := anc.Features
		if anc2 != nil && anc2.Id != anc.Id && len(anc.Features) > 0 && len(anc2.Features) > 1 {
			s.Features = append(s.Features, SheetFeature{Name: anc.Features[0].Name, Text: anc.Features[0].Text, Source: anc.Name, Kind: "ancestry"})
			s.Features = append(s.Features, SheetFeature{Name: anc2.Features[1].Name, Text: anc2.Features[1].Text, Source: anc2.Name, Kind: "ancestry"})
		} else {
			for _, f := range f1 {
				s.Features = append(s.Features, SheetFeature{Name: f.Name, Text: f.Text, Source: anc.Name, Kind: "ancestry"})
			}
		}
	}
	if com != nil && com.Feature.Name != "" {
		s.Features = append(s.Features, SheetFeature{Name: com.Feature.Name, Text: com.Feature.Text, Source: com.Name, Kind: "community"})
	}
	// Domain cards: loadout first, the vault after.
	vault := map[string]bool{}
	for _, v := range c.Vault {
		vault[v] = true
	}
	seen := map[string]bool{}
	for _, id := range acquired {
		if seen[id] || id == "" {
			continue
		}
		seen[id] = true
		card := r.Card(id)
		if card == nil {
			s.Problems = append(s.Problems, fmt.Sprintf("no domain card called %q", id))
			continue
		}
		dn := card.Domain
		if d := r.Domain(card.Domain); d != nil {
			dn = d.Name
		}
		sc := SheetCard{Card: card, DomainName: dn, Vault: vault[card.Id]}
		if sc.Vault {
			s.VaultCards = append(s.VaultCards, sc)
		} else {
			s.Loadout = append(s.Loadout, sc)
		}
	}
	if len(s.Loadout) > 5 {
		// The loadout holds five; the rest are in the vault whatever the
		// sheet says, the newest first.
		s.VaultCards = append(s.Loadout[5:], s.VaultCards...)
		s.Loadout = s.Loadout[:5]
		for i := range s.VaultCards {
			s.VaultCards[i].Vault = true
		}
	}
	for _, d := range s.Domains {
		if dd := r.Domain(d); dd != nil {
			s.DomainNames = append(s.DomainNames, dd.Name)
		} else {
			s.DomainNames = append(s.DomainNames, d)
		}
	}

	// Equipment: armour gives the thresholds and the score; weapon and
	// armour features move Evasion and traits.
	mods := []string{}
	if a := r.ArmorById(c.Armor); a != nil {
		s.ArmorName, s.ArmorFeature = a.Name, a.Feature
		s.ArmorScore = a.Score
		s.Major, s.Severe = a.Major+c.Level, a.Severe+c.Level
		mods = append(mods, a.Feature)
	} else {
		s.Major, s.Severe = c.Level, 2*c.Level
	}
	weapons := []struct {
		id, slot string
	}{{c.Primary, "primary"}, {c.Secondary, "secondary"}}
	for _, sp := range c.Spare {
		weapons = append(weapons, struct{ id, slot string }{sp, "spare"})
	}
	for _, w := range weapons {
		wp := r.Weapon(w.id)
		if wp == nil {
			continue
		}
		if w.slot != "spare" {
			mods = append(mods, wp.Feature)
		}
	}
	for _, m := range mods {
		for _, x := range evasionMod.FindAllStringSubmatch(m, -1) {
			s.Evasion += signedInt(x[1])
		}
		for _, x := range traitMod.FindAllStringSubmatch(m, -1) {
			s.Traits[strings.ToLower(x[2])] += signedInt(x[1])
		}
	}
	for _, w := range weapons {
		wp := r.Weapon(w.id)
		if wp == nil {
			continue
		}
		trait := wp.Trait
		if trait == "spellcast" || trait == "" {
			trait = s.Spellcast
		}
		dmg := fmt.Sprintf("%d%s %s", s.Proficiency, wp.Damage, wp.Type)
		s.Attacks = append(s.Attacks, Attack{Name: wp.Name, Slot: w.slot, Trait: trait, Mod: s.Traits[trait],
			Range: wp.Range, Damage: dmg, Burden: wp.Burden, Feature: wp.Feature, Magic: wp.Magic})
	}
	// Brawler's Strike: the Brawler's own weapon while no other is held.
	if hasFeature(s, "I Am the Weapon") && c.Primary == "" && c.Secondary == "" {
		trait := Strength
		if v := c.Choices["brawler-strike"]; len(v) > 0 {
			trait = strings.ToLower(v[0])
		}
		s.Evasion++
		s.Attacks = append([]Attack{{Name: "Brawler's Strike", Slot: "primary", Trait: trait, Mod: s.Traits[trait], Range: "Melee",
			Damage: fmt.Sprintf("%dd8+%dd6 phy", s.Proficiency, s.Proficiency), Burden: "Barehanded", Feature: "+1 to Evasion while it is your only weapon"}}, s.Attacks...)
	}
	applyFeatures(s, c)
	s.ArmorSlots = s.ArmorScore
	applyExtras(s, c, r)

	// Play state, kept inside its tracks.
	s.HPMarked = clamp(c.HPMarked, 0, s.HPMax)
	s.StressMarked = clamp(c.StressMarked, 0, s.StressMax)
	s.Hope = clamp(c.Hope, 0, s.HopeMax)
	s.ArmorMarked = clamp(c.ArmorMarked, 0, s.ArmorSlots)
	s.Conditions = c.Conditions
	s.Gold = c.Gold
	if s.HPMax > 0 {
		s.HPPercent = 100 * (s.HPMax - s.HPMarked) / s.HPMax
	}
	s.Health = HealthWord(s.HPMarked, s.HPMax)
	return s
}

// HealthWord names how hurt a character with that many of their Hit Points
// marked is, in the bands every game's lists colour by.
func HealthWord(marked, max int) string {
	switch {
	case max <= 0 || marked <= 0:
		return "hale"
	case marked >= max:
		return "dying"
	case marked*2 >= max:
		return "bloodied"
	default:
		return "hurt"
	}
}

func clamp(n, lo, hi int) int {
	if n < lo {
		return lo
	}
	if n > hi {
		return hi
	}
	return n
}

// AllCards is every card the character has acquired, creation and levels.
func (c *Character) AllCards() []string {
	out := append([]string{}, c.Cards...)
	for _, lv := range c.Levels {
		for _, a := range lv.Advancements {
			if a.Id == AdvCard {
				out = append(out, a.Picks...)
			}
		}
		if lv.Card != "" {
			out = append(out, lv.Card)
		}
		if lv.ExchangeOut != "" && lv.ExchangeIn != "" {
			for i, id := range out {
				if id == lv.ExchangeOut {
					out[i] = lv.ExchangeIn
					break
				}
			}
		}
	}
	return out
}
