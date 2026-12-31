package daggerheart

import (
	"fmt"
	"math/rand"
	"sort"
	"strconv"
	"strings"

	"github.com/ihdavids/orgs/internal/common/dnd"
)

// The builder and the level-up are one walk over the questions a character
// needs answered, replayed from the start on every answer: a step whose
// answer is known is applied, and the first one that is not is the next
// question. Nothing is held between requests but the answers, so going back
// is forgetting the last one, and the same answers always build the same
// character. The questions are dnd.Prompts, the protocol every game's builder
// speaks, so `orgs dnd new -game daggerheart` and worg's builder draw them
// with the code that draws D&D's.

// Answers are what has been chosen, by step id.
type Answers map[string]dnd.Answer

// Flow is where a walk got to.
type Flow struct {
	Character *Character  `json:"character"`
	Next      *dnd.Prompt `json:"next,omitempty"`
	Asked     []string    `json:"asked"`
	Done      bool        `json:"done"`
	// Gained is what a level-up came to, in words: "Evasion 10 to 11".
	Gained []string `json:"gained,omitempty"`
}

type walker struct {
	r       *Rules
	c       *Character
	answers Answers
	next    *dnd.Prompt
	asked   []string
	// auto answers every unanswered question with its recommended (or a
	// random) choice: a random character, or the rest of a build skipped.
	auto bool
	rng  *rand.Rand
}

// step asks one question. It reports whether the walk may go on.
func (w *walker) step(id string, build func() *dnd.Prompt, apply func(a dnd.Answer) error) bool {
	if w.next != nil {
		return false
	}
	p := build()
	if p == nil { // nothing to ask
		return true
	}
	p.Step = id
	p.Game = "daggerheart"
	w.asked = append(w.asked, id)
	a, ok := w.answers[id]
	if !ok && (w.auto || a.Random) {
		a, ok = w.pick(p), true
		w.answers[id] = a
	}
	if !ok {
		w.next = p
		return false
	}
	if a.Random {
		a = w.pick(p)
		w.answers[id] = a
	}
	if a.Skip && p.AllowSkip {
		return true
	}
	if err := apply(a); err != nil {
		p.Error = err.Error()
		w.next = p
		return false
	}
	return true
}

// pick answers a prompt the way a quick build would: the recommended
// options, else random ones, else its defaults.
func (w *walker) pick(p *dnd.Prompt) dnd.Answer {
	switch p.Kind {
	case "select", "multiselect":
		n := p.Max
		if n <= 0 {
			n = 1
		}
		if p.Min > n {
			n = p.Min
		}
		if len(p.Defaults) >= n && n > 0 {
			return dnd.Answer{Values: p.Defaults[:n]}
		}
		vals := []string{}
		for _, o := range p.Options {
			if o.Recommended && !o.Disabled && len(vals) < n {
				vals = append(vals, o.Id)
			}
		}
		open := []string{}
		for _, o := range p.Options {
			if !o.Disabled && !contains(vals, o.Id) {
				open = append(open, o.Id)
			}
		}
		w.rng.Shuffle(len(open), func(i, j int) { open[i], open[j] = open[j], open[i] })
		if costs := optionCosts(p); costs != nil {
			// advancements: spend exactly two points
			vals = vals[:0]
			spent := 0
			for _, o := range open {
				if c := costs[o]; spent+c <= 2 {
					vals = append(vals, o)
					spent += c
				}
			}
			return dnd.Answer{Values: vals}
		}
		for _, o := range open {
			if len(vals) >= n {
				break
			}
			vals = append(vals, o)
		}
		return dnd.Answer{Values: vals}
	case "abilities":
		nums := map[string]int{}
		for _, f := range p.Fields {
			nums[f.Id] = f.Value
		}
		return dnd.Answer{Numbers: nums}
	case "fields":
		vals := []string{}
		for _, f := range p.Fields {
			v := f.Text
			for try := 0; v == "" && len(f.Options) > 0 && try < 20; try++ {
				if o := f.Options[w.rng.Intn(len(f.Options))].Name; !contains(vals, o) {
					v = o
				}
			}
			vals = append(vals, v)
		}
		return dnd.Answer{Values: vals}
	}
	if p.AllowSkip {
		return dnd.Answer{Skip: true}
	}
	return dnd.Answer{Text: p.Default}
}

// optionCosts is each option's cost, when the options have one.
func optionCosts(p *dnd.Prompt) map[string]int {
	var out map[string]int
	for _, o := range p.Options {
		if c, ok := o.Meta["cost"]; ok {
			if out == nil {
				out = map[string]int{}
			}
			out[o.Id], _ = strconv.Atoi(c)
		}
	}
	return out
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func one(a dnd.Answer) string {
	if len(a.Values) > 0 {
		return strings.TrimSpace(a.Values[0])
	}
	return strings.TrimSpace(a.Text)
}

// ---- creation --------------------------------------------------------------

// BuildRequest starts a character.
type BuildRequest struct {
	Name   string `json:"name"`
	Player string `json:"player"`
	// Level builds the character straight to this level, asking each
	// level's choices in turn.
	Level  int   `json:"level"`
	Random bool  `json:"random"`
	Seed   int64 `json:"seed"`
}

// Build walks character creation as far as the answers go.
func Build(r *Rules, req BuildRequest, answers Answers) *Flow {
	if answers == nil {
		answers = Answers{}
	}
	seed := req.Seed
	if seed == 0 {
		seed = 1
	}
	c := &Character{Name: strings.TrimSpace(req.Name), Player: req.Player, Level: 1,
		Traits: map[string]int{}, Look: map[string]string{}, Gold: Gold{Handfuls: 1}}
	w := &walker{r: r, c: c, answers: answers, auto: req.Random, rng: rand.New(rand.NewSource(seed))}
	target := req.Level
	if target < 1 {
		target = 1
	}
	if target > 10 {
		target = 10
	}
	w.creation()
	for lv := 2; lv <= target && w.next == nil; lv++ {
		w.levelUp(lv)
	}
	if w.next == nil {
		w.describe()
	}
	f := &Flow{Character: c, Next: w.next, Asked: w.asked, Done: w.next == nil}
	if c.Id == "" && c.Name != "" {
		c.Id = fmt.Sprintf("%s-%06x", Slug(c.Name), uint32(seed)&0xffffff)
	}
	if f.Done {
		c.Hope = 2
	}
	return f
}

func (w *walker) creation() {
	r, c := w.r, w.c
	if c.Name == "" {
		w.step("name", func() *dnd.Prompt {
			return &dnd.Prompt{Title: "Name", Question: "What is your character called?", Kind: "text",
				Help: "You can change it later on the sheet.", AllowRandom: true}
		}, func(a dnd.Answer) error {
			n := one(a)
			if n == "" {
				n = randomName(w.rng)
			}
			c.Name = n
			return nil
		})
	}

	// Class.
	w.step("class", func() *dnd.Prompt {
		p := &dnd.Prompt{Title: "Class", Question: "Choose a class.", Kind: "select", Min: 1, Max: 1, AllowRandom: true,
			Help: "Your class decides your domains, starting Evasion and Hit Points, and your Hope feature."}
		for _, cl := range r.Classes {
			p.Options = append(p.Options, dnd.Option{Id: cl.Id, Name: cl.Name,
				Summary: fmt.Sprintf("%s · Evasion %d · HP %d", strings.Join(domainNames(r, cl.Domains), " & "), cl.Evasion, cl.HP),
				Detail:  classDetail(cl), Tags: domainNames(r, cl.Domains)})
		}
		return p
	}, func(a dnd.Answer) error {
		cl := r.Class(one(a))
		if cl == nil {
			return fmt.Errorf("there is no class called %q", one(a))
		}
		c.Class = cl.Id
		return nil
	})
	cls := r.Class(c.Class)
	if cls == nil {
		return
	}
	w.step("subclass", func() *dnd.Prompt {
		p := &dnd.Prompt{Title: cls.Name + " subclass", Question: "Choose a subclass.", Kind: "select", Min: 1, Max: 1, AllowRandom: true,
			Help: "You start with its foundation card; specialization and mastery come with level-up advancements."}
		for _, s := range r.SubclassesOf(cls.Id) {
			sum := s.Text
			if s.Spellcast != "" {
				sum += " Spellcast: " + TraitNames[s.Spellcast] + "."
			}
			p.Options = append(p.Options, dnd.Option{Id: s.Id, Name: s.Name, Summary: sum, Detail: featuresText(s.Foundation)})
		}
		return p
	}, func(a dnd.Answer) error {
		s := r.Subclass(one(a))
		if s == nil || (s.Class != "" && s.Class != cls.Id) {
			return fmt.Errorf("%q is not a %s subclass", one(a), cls.Name)
		}
		c.Subclass = s.Id
		return nil
	})

	// Heritage.
	w.step("ancestry", func() *dnd.Prompt {
		p := &dnd.Prompt{Title: "Ancestry", Question: "Choose an ancestry.", Kind: "select", Min: 1, Max: 1, AllowRandom: true,
			Help: "Each ancestry gives two features. A mixed ancestry takes the first feature of one and the second of another."}
		for _, an := range r.Ancestries {
			p.Options = append(p.Options, dnd.Option{Id: an.Id, Name: an.Name, Summary: featureNames(an.Features), Detail: an.Text + "\n\n" + featuresText(an.Features)})
		}
		p.Options = append(p.Options, dnd.Option{Id: "mixed", Name: "Mixed ancestry", Summary: "The first feature of one ancestry and the second of another."})
		return p
	}, func(a dnd.Answer) error {
		if one(a) == "mixed" {
			c.Ancestry = "mixed"
			return nil
		}
		an := r.Ancestry(one(a))
		if an == nil {
			return fmt.Errorf("there is no ancestry called %q", one(a))
		}
		c.Ancestry = an.Id
		return nil
	})
	if c.Ancestry == "mixed" {
		c.Ancestry = ""
		w.step("ancestry-first", func() *dnd.Prompt {
			p := &dnd.Prompt{Title: "Mixed ancestry", Question: "Which ancestry gives your first feature?", Kind: "select", Min: 1, Max: 1, AllowRandom: true}
			for _, an := range r.Ancestries {
				if len(an.Features) > 0 {
					p.Options = append(p.Options, dnd.Option{Id: an.Id, Name: an.Name, Summary: an.Features[0].Name, Detail: an.Features[0].Text})
				}
			}
			return p
		}, func(a dnd.Answer) error {
			if r.Ancestry(one(a)) == nil {
				return fmt.Errorf("there is no ancestry called %q", one(a))
			}
			c.Ancestry = r.Ancestry(one(a)).Id
			return nil
		})
		w.step("ancestry-second", func() *dnd.Prompt {
			p := &dnd.Prompt{Title: "Mixed ancestry", Question: "Which ancestry gives your second feature?", Kind: "select", Min: 1, Max: 1, AllowRandom: true}
			for _, an := range r.Ancestries {
				if len(an.Features) > 1 && an.Id != c.Ancestry {
					p.Options = append(p.Options, dnd.Option{Id: an.Id, Name: an.Name, Summary: an.Features[1].Name, Detail: an.Features[1].Text})
				}
			}
			return p
		}, func(a dnd.Answer) error {
			an := r.Ancestry(one(a))
			if an == nil || an.Id == c.Ancestry {
				return fmt.Errorf("choose a second, different ancestry")
			}
			c.Ancestry2 = an.Id
			return nil
		})
	}
	w.step("community", func() *dnd.Prompt {
		p := &dnd.Prompt{Title: "Community", Question: "Which community raised you?", Kind: "select", Min: 1, Max: 1, AllowRandom: true}
		for _, cm := range r.Communities {
			p.Options = append(p.Options, dnd.Option{Id: cm.Id, Name: cm.Name, Summary: cm.Feature.Name + ". " + strings.Join(cm.Adjectives, ", "),
				Detail: cm.Text + "\n\n" + cm.Feature.Name + ": " + cm.Feature.Text})
		}
		return p
	}, func(a dnd.Answer) error {
		cm := r.Community(one(a))
		if cm == nil {
			return fmt.Errorf("there is no community called %q", one(a))
		}
		c.Community = cm.Id
		return nil
	})

	// Traits.
	w.step("traits", func() *dnd.Prompt {
		p := &dnd.Prompt{Title: "Traits", Question: "Assign +2, +1, +1, +0, +0 and -1 to your six traits.", Kind: "abilities",
			Pool: append([]int{}, TraitPool...), AllowRandom: true,
			Help: "Each trait is used for its verbs. The suggestion suits a " + cls.Name + "."}
		sug := cls.Suggest.Traits
		for _, t := range TraitOrder {
			p.Fields = append(p.Fields, dnd.Field{Id: t, Name: TraitNames[t], Hint: strings.Join(TraitVerbs[t], ", "), Value: sug[t], Min: -1, Max: 2})
		}
		return p
	}, func(a dnd.Answer) error {
		got := []int{}
		for _, t := range TraitOrder {
			v, ok := a.Numbers[t]
			if !ok {
				return fmt.Errorf("%s has no value", TraitNames[t])
			}
			got = append(got, v)
		}
		want := append([]int{}, TraitPool...)
		sort.Ints(got)
		sort.Ints(want)
		for i := range got {
			if got[i] != want[i] {
				return fmt.Errorf("the six traits take +2, +1, +1, +0, +0 and -1, once each")
			}
		}
		for _, t := range TraitOrder {
			c.Traits[t] = a.Numbers[t]
		}
		return nil
	})

	// Equipment.
	w.step("primary", func() *dnd.Prompt {
		p := &dnd.Prompt{Title: "Primary weapon", Question: "Choose a primary weapon.", Kind: "select", Min: 1, Max: 1, AllowRandom: true,
			Help: "Tier 1 weapons. A two-handed weapon leaves no hand for a secondary."}
		if hasClassFeature(cls, "I Am the Weapon") {
			p.Options = append(p.Options, dnd.Option{Id: "barehanded", Name: "Brawler's Strike (barehanded)", Recommended: true,
				Summary: "Melee · d8+d6 phy · a trait of your choice · +1 Evasion while it is your only weapon"})
		}
		for _, wp := range r.Weapons {
			if wp.Tier == 1 && wp.Category == "primary" {
				o := weaponOption(wp)
				o.Recommended = wp.Id == cls.Suggest.Primary
				if wp.Magic && !casts(r, c) {
					o.Disabled, o.Reason = true, "Magic weapons need a Spellcast trait."
				}
				p.Options = append(p.Options, o)
			}
		}
		return p
	}, func(a dnd.Answer) error {
		if one(a) == "barehanded" && hasClassFeature(cls, "I Am the Weapon") {
			c.Primary = ""
			return nil
		}
		wp := r.Weapon(one(a))
		if wp == nil || wp.Category != "primary" {
			return fmt.Errorf("%q is not a primary weapon", one(a))
		}
		if wp.Magic && !casts(r, c) {
			return fmt.Errorf("%s is a magic weapon, and %s has no Spellcast trait", wp.Name, c.Name)
		}
		c.Primary = wp.Id
		return nil
	})
	if pw := r.Weapon(c.Primary); pw != nil && !strings.HasPrefix(strings.ToLower(pw.Burden), "two") {
		w.step("secondary", func() *dnd.Prompt {
			p := &dnd.Prompt{Title: "Secondary weapon", Question: "Choose a secondary weapon, or none.", Kind: "select", Min: 1, Max: 1, AllowSkip: true, AllowRandom: true}
			for _, wp := range r.Weapons {
				if wp.Tier == 1 && wp.Category == "secondary" {
					o := weaponOption(wp)
					o.Recommended = wp.Id == cls.Suggest.Secondary
					p.Options = append(p.Options, o)
				}
			}
			return p
		}, func(a dnd.Answer) error {
			if one(a) == "" {
				return nil
			}
			wp := r.Weapon(one(a))
			if wp == nil || wp.Category != "secondary" {
				return fmt.Errorf("%q is not a secondary weapon", one(a))
			}
			c.Secondary = wp.Id
			return nil
		})
	}
	w.step("armor", func() *dnd.Prompt {
		p := &dnd.Prompt{Title: "Armor", Question: "Choose your armor.", Kind: "select", Min: 1, Max: 1, AllowRandom: true,
			Help: "Your damage thresholds are the armor's plus your level; its score is how many Armor Slots you have."}
		for _, ar := range r.Armor {
			if ar.Tier == 1 {
				sum := fmt.Sprintf("Thresholds %d/%d · Score %d", ar.Major+1, ar.Severe+1, ar.Score)
				if ar.Feature != "" {
					sum += " · " + ar.Feature
				}
				p.Options = append(p.Options, dnd.Option{Id: ar.Id, Name: ar.Name, Summary: sum, Recommended: ar.Id == cls.Suggest.Armor})
			}
		}
		return p
	}, func(a dnd.Answer) error {
		ar := r.ArmorById(one(a))
		if ar == nil {
			return fmt.Errorf("there is no armor called %q", one(a))
		}
		c.Armor = ar.Id
		return nil
	})
	if len(cls.Items) > 0 {
		w.step("class-item", func() *dnd.Prompt {
			p := &dnd.Prompt{Title: "Class item", Question: "Take one of your class's items.", Kind: "select", Min: 1, Max: 1, AllowRandom: true}
			for _, it := range cls.Items {
				p.Options = append(p.Options, dnd.Option{Id: it, Name: it})
			}
			return p
		}, func(a dnd.Answer) error {
			c.ClassItem = one(a)
			return nil
		})
	}
	w.step("potion", func() *dnd.Prompt {
		return &dnd.Prompt{Title: "Potion", Question: "Take a Minor Health Potion or a Minor Stamina Potion.", Kind: "select", Min: 1, Max: 1, AllowRandom: true,
			Options: []dnd.Option{
				{Id: "Minor Health Potion", Name: "Minor Health Potion", Summary: "Clear 1d4 Hit Points."},
				{Id: "Minor Stamina Potion", Name: "Minor Stamina Potion", Summary: "Clear 1d4 Stress."},
			}}
	}, func(a dnd.Answer) error {
		c.Inventory = []string{"Torch", "50 feet of rope", "Basic supplies", one(a)}
		return nil
	})

	// Experiences.
	w.step("experiences", func() *dnd.Prompt {
		p := &dnd.Prompt{Title: "Experiences", Kind: "fields", AllowRandom: true,
			Question: "Name two Experiences, each at +2.",
			Help:     "An Experience is a word or phrase for a skill, trait, background or bond: Bodyguard, Royal Thief, Not On My Watch. Add it to a roll it applies to by spending a Hope."}
		for i := 1; i <= 2; i++ {
			f := dnd.Field{Id: fmt.Sprintf("exp%d", i), Name: fmt.Sprintf("Experience %d", i), AllowCustom: true}
			for _, e := range experienceIdeas {
				f.Options = append(f.Options, dnd.Option{Id: e, Name: e})
			}
			p.Fields = append(p.Fields, f)
		}
		return p
	}, func(a dnd.Answer) error {
		c.Experiences = nil
		for _, v := range a.Values {
			if v = strings.TrimSpace(v); v != "" {
				c.Experiences = append(c.Experiences, v)
			}
		}
		if len(c.Experiences) != 2 {
			return fmt.Errorf("name two Experiences")
		}
		if strings.EqualFold(c.Experiences[0], c.Experiences[1]) {
			return fmt.Errorf("the two Experiences must differ")
		}
		return nil
	})

	// Domain cards.
	w.step("cards", func() *dnd.Prompt {
		p := &dnd.Prompt{Title: "Domain cards", Question: fmt.Sprintf("Choose two level 1 cards from %s.", strings.Join(domainNames(r, cls.Domains), " and ")),
			Kind: "multiselect", Min: 2, Max: 2, AllowRandom: true,
			Help: "You can take both from one domain or one from each. Your loadout holds five cards; the rest wait in your vault."}
		for _, cd := range r.CardsIn(cls.Domains, 1) {
			p.Options = append(p.Options, cardOption(r, cd))
		}
		return p
	}, func(a dnd.Answer) error {
		if len(a.Values) != 2 || a.Values[0] == a.Values[1] {
			return fmt.Errorf("choose two different cards")
		}
		c.Cards = nil
		for _, v := range a.Values {
			cd := r.Card(v)
			if cd == nil || cd.Level > 1 || !contains(cls.Domains, cd.Domain) {
				return fmt.Errorf("%q is not a level 1 card of your domains", v)
			}
			c.Cards = append(c.Cards, cd.Id)
		}
		return nil
	})
	w.askChoices("")
}

// describe asks for the look last, as the sheet's description box: it is
// optional and does not change any number.
func (w *walker) describe() {
	c := w.c
	w.step("look", func() *dnd.Prompt {
		p := &dnd.Prompt{Title: "Description", Kind: "fields", AllowSkip: true, AllowRandom: true,
			Question: "Describe your character (any you leave blank stay blank)."}
		for _, f := range lookFields {
			fl := dnd.Field{Id: f.id, Name: f.name, AllowCustom: true, Text: c.Look[f.id]}
			for _, o := range f.ideas {
				fl.Options = append(fl.Options, dnd.Option{Id: o, Name: o})
			}
			p.Fields = append(p.Fields, fl)
		}
		return p
	}, func(a dnd.Answer) error {
		for i, f := range lookFields {
			if i < len(a.Values) && strings.TrimSpace(a.Values[i]) != "" {
				if f.id == "pronouns" {
					c.Pronouns = strings.TrimSpace(a.Values[i])
				} else {
					c.Look[f.id] = strings.TrimSpace(a.Values[i])
				}
			}
		}
		return nil
	})
}

type lookField struct {
	id, name string
	ideas    []string
}

// The character description lines of the official sheet, and a few ideas
// for each (ours).
var lookFields = []lookField{
	{"pronouns", "Pronouns", []string{"she/her", "he/him", "they/them"}},
	{"clothes", "Clothes", []string{"Fancy", "Simple", "Flowing", "Patchwork", "Tattered", "Practical", "Elegant", "Layered", "Armored"}},
	{"eyes", "Eyes", []string{"Like a clear sky", "Like the moon", "Like a raging storm", "Like old embers", "Like a deep forest", "Like ice"}},
	{"body", "Body", []string{"Broad shoulders", "Long limbs", "Short", "Sturdy", "Slight", "Towering", "Wiry"}},
	{"skin", "Skin", []string{"Ashes", "Clover", "Falling snow", "Fine sand", "Obsidian", "Rose", "Sapphire", "Wisteria"}},
	{"attitude", "Attitude", []string{"Like a hunter", "Like a mischievous child", "Like a knight", "Like a sage", "Like a storyteller", "Like a weary soldier"}},
}

var experienceIdeas = []string{
	"Bodyguard", "Merchant", "Pirate", "Scholar", "Royal Thief", "Sellsword", "Noble",
	"Acrobat", "Navigator", "Tracker", "Forger", "Healer", "Herbalist", "Gambler",
	"Silver Tongue", "Not On My Watch", "Quick Hands", "Light Sleeper", "Fast Learner",
	"Liar", "Survivor", "Mountaineer", "Wilderness Guide", "Streetwise", "Tinkerer",
}

var nameStarts = []string{"Ar", "Bel", "Cor", "Dae", "El", "Fen", "Gal", "Har", "Isa", "Jor", "Kae", "Lio", "Mar", "Nyx", "Ori", "Pell", "Quin", "Ros", "Syl", "Tor", "Una", "Vel", "Wren", "Yar", "Zeph"}
var nameEnds = []string{"a", "an", "ara", "eth", "ia", "in", "ion", "is", "ith", "o", "ora", "ric", "wyn", "yn", "ys"}

func randomName(rng *rand.Rand) string {
	return nameStarts[rng.Intn(len(nameStarts))] + nameEnds[rng.Intn(len(nameEnds))]
}

// ---- level up --------------------------------------------------------------

// LevelUpRequest climbs a saved character one or more levels.
type LevelUpRequest struct {
	Filename string  `json:"filename"`
	Levels   int     `json:"levels"`
	Answers  Answers `json:"answers"`
	Random   bool    `json:"random"`
	Seed     int64   `json:"seed"`
}

// LevelUp walks a character up `levels` levels. The character is changed in
// place only as far as the answers go; Done says whether they reached.
func LevelUp(r *Rules, c *Character, levels int, answers Answers, random bool, seed int64) *Flow {
	if answers == nil {
		answers = Answers{}
	}
	if seed == 0 {
		seed = 1
	}
	if levels < 1 {
		levels = 1
	}
	before := Compute(c, r)
	w := &walker{r: r, c: c, answers: answers, auto: random, rng: rand.New(rand.NewSource(seed))}
	from := c.Level
	for lv := from + 1; lv <= from+levels && lv <= 10 && w.next == nil; lv++ {
		w.levelUp(lv)
	}
	f := &Flow{Character: c, Next: w.next, Asked: w.asked, Done: w.next == nil}
	if f.Done {
		f.Gained = gained(before, Compute(c, r))
	}
	return f
}

// levelUp asks the choices one level brings: the tier achievement's
// Experience, two advancements and what they are spent on, and a domain card.
func (w *walker) levelUp(lv int) {
	r, c := w.r, w.c
	key := func(s string) string { return fmt.Sprintf("l%d.%s", lv, s) }
	up := Climb{Level: lv}
	tier := TierOf(lv)
	if lv == 2 || lv == 5 || lv == 8 {
		if !w.step(key("experience"), func() *dnd.Prompt {
			p := &dnd.Prompt{Title: fmt.Sprintf("Level %d · tier %d", lv, tier), Kind: "text", AllowRandom: true,
				Question: "Name a new Experience at +2.",
				Help:     fmt.Sprintf("Reaching tier %d also raises your Proficiency by 1%s.", tier, map[bool]string{true: " and clears your marked traits", false: ""}[lv >= 5])}
			had := map[string]bool{}
			for _, x := range Compute(c, r).Experiences {
				had[strings.ToLower(x.Name)] = true
			}
			for _, i := range w.rng.Perm(len(experienceIdeas)) {
				if !had[strings.ToLower(experienceIdeas[i])] {
					p.Default = experienceIdeas[i]
					break
				}
			}
			return p
		}, func(a dnd.Answer) error {
			e := one(a)
			if e == "" {
				return fmt.Errorf("name the new Experience")
			}
			for _, x := range Compute(c, r).Experiences {
				if strings.EqualFold(x.Name, e) {
					return fmt.Errorf("you already have %s", e)
				}
			}
			up.Experience = e
			return nil
		}) {
			return
		}
	}
	// Commit the tier achievement first, so the sheet the later questions
	// look at (marked traits, Experiences) is the one this level starts from.
	c.Levels = append(c.Levels, up)
	c.Level = lv
	at := len(c.Levels) - 1

	used := w.usedInTier(tier, lv)
	var taken []string
	if !w.step(key("advance"), func() *dnd.Prompt {
		p := &dnd.Prompt{Title: fmt.Sprintf("Level %d · advancements", lv), Kind: "multiselect", Min: 1, Max: 2, AllowRandom: true,
			Question: "Choose two advancements (Proficiency and multiclassing take both).",
			Help:     fmt.Sprintf("From tier %d or below. Each box on the sheet can be taken once.", tier)}
		for _, o := range w.advanceOptions(tier, used) {
			p.Options = append(p.Options, o)
		}
		return p
	}, func(a dnd.Answer) error {
		cost := 0
		opts := map[string]dnd.Option{}
		for _, o := range w.advanceOptions(tier, used) {
			opts[o.Id] = o
		}
		for _, v := range a.Values {
			o, ok := opts[v]
			if !ok || o.Disabled {
				return fmt.Errorf("%q is not open to you at level %d", v, lv)
			}
			n, _ := strconv.Atoi(o.Meta["cost"])
			cost += n
		}
		if cost != 2 {
			return fmt.Errorf("choose advancements worth two (Proficiency and multiclassing count as two)")
		}
		taken = append([]string{}, a.Values...)
		return nil
	}) {
		c.Levels, c.Level = c.Levels[:at], lv-1
		return
	}
	for i, id := range taken {
		base := strings.SplitN(id, "#", 2)[0]
		adv := Taken{Id: base}
		sk := key(fmt.Sprintf("%s%d", base, i+1))
		ok := true
		switch base {
		case AdvTraits:
			ok = w.step(sk, func() *dnd.Prompt {
				s := Compute(c, r)
				p := &dnd.Prompt{Title: "Raise two traits", Question: "Choose two unmarked traits to gain +1 and mark.", Kind: "multiselect", Min: 2, Max: 2, AllowRandom: true}
				for _, t := range TraitOrder {
					o := dnd.Option{Id: t, Name: TraitNames[t], Summary: fmt.Sprintf("%+d now", s.Traits[t])}
					if s.TraitMarked[t] || contains(adv.Picks, t) || markedThisLevel(c.Levels[at], t) {
						o.Disabled, o.Reason = true, "marked until your next tier"
					}
					p.Options = append(p.Options, o)
				}
				return p
			}, func(a dnd.Answer) error {
				s := Compute(c, r)
				if len(a.Values) != 2 || a.Values[0] == a.Values[1] {
					return fmt.Errorf("choose two different traits")
				}
				for _, t := range a.Values {
					if _, okT := TraitNames[t]; !okT || s.TraitMarked[t] || markedThisLevel(c.Levels[at], t) {
						return fmt.Errorf("%s is marked; choose unmarked traits", t)
					}
				}
				adv.Picks = a.Values
				return nil
			})
		case AdvExperiences:
			ok = w.step(sk, func() *dnd.Prompt {
				p := &dnd.Prompt{Title: "Improve two Experiences", Question: "Choose two Experiences to gain +1.", Kind: "multiselect", Min: 2, Max: 2, AllowRandom: true}
				for _, e := range Compute(c, r).Experiences {
					p.Options = append(p.Options, dnd.Option{Id: e.Name, Name: e.Name, Summary: fmt.Sprintf("+%d now", e.Bonus)})
				}
				return p
			}, func(a dnd.Answer) error {
				if len(a.Values) != 2 || a.Values[0] == a.Values[1] {
					return fmt.Errorf("choose two different Experiences")
				}
				adv.Picks = a.Values
				return nil
			})
		case AdvCard:
			ok = w.step(sk, func() *dnd.Prompt {
				return w.cardPrompt(lv, "Choose an additional domain card.")
			}, func(a dnd.Answer) error {
				id, err := w.checkCard(one(a), lv)
				adv.Picks = []string{id}
				return err
			})
		case AdvMulticlass:
			ok = w.multiclass(lv, &adv)
		}
		if !ok {
			c.Levels, c.Level = c.Levels[:at], lv-1
			return
		}
		c.Levels[at].Advancements = append(c.Levels[at].Advancements, adv)
	}

	if !w.step(key("card"), func() *dnd.Prompt {
		return w.cardPrompt(lv, fmt.Sprintf("Take a new domain card of level %d or lower.", lv))
	}, func(a dnd.Answer) error {
		id, err := w.checkCard(one(a), lv)
		c.Levels[at].Card = id
		return err
	}) {
		c.Levels, c.Level = c.Levels[:at], lv-1
		return
	}
	if !w.companionLevel(lv, at) {
		c.Levels, c.Level = c.Levels[:at], lv-1
		return
	}
	w.askChoices(fmt.Sprintf("l%d.", lv))
}

// companionLevel asks a Beastbound Ranger's companion questions for a
// level: a new Experience when the character gained one, and an upgrade
// from the companion sheet.
func (w *walker) companionLevel(lv, at int) bool {
	r, c := w.r, w.c
	s := Compute(c, r)
	if s.Companion == nil {
		return true
	}
	key := func(k string) string { return fmt.Sprintf("l%d.%s", lv, k) }
	name := s.Companion.Name
	if name == "" {
		name = "your companion"
	}
	if c.Levels[at].Experience != "" {
		if !w.step(key("companionexp"), func() *dnd.Prompt {
			p := &dnd.Prompt{Title: "Your companion", Kind: "text", AllowRandom: true,
				Question: fmt.Sprintf("%s gains an Experience too. Name it (+2).", name),
				Help:     "Bold Distraction, Expert Climber, Fetch, Nobody Left Behind, On High Alert, Trusted Mount..."}
			for _, i := range w.rng.Perm(len(companionExpIdeas)) {
				if !hasExperience(s.Companion.Experiences, companionExpIdeas[i]) {
					p.Default = companionExpIdeas[i]
					break
				}
			}
			return p
		}, func(a dnd.Answer) error {
			e := one(a)
			if e == "" {
				return fmt.Errorf("name your companion's new Experience")
			}
			if hasExperience(s.Companion.Experiences, e) {
				return fmt.Errorf("%s already has %s", name, e)
			}
			c.Levels[at].CompanionExp = e
			return nil
		}) {
			return false
		}
	}
	options := func() []dnd.Option {
		taken := map[string]bool{}
		for _, l := range c.Levels[:at] {
			taken[l.Companion.Id] = true
		}
		sb := r.sidebar("ranger-companion")
		out := []dnd.Option{}
		for _, o := range CompanionOptions {
			opt := dnd.Option{Id: o.Id, Name: o.Name}
			if sb != nil {
				for _, f := range sb.Features {
					if strings.EqualFold(f.Name, o.Name) {
						opt.Summary, opt.Detail = f.Text, f.Text
					}
				}
			}
			if !o.Repeat && taken[o.Id] {
				opt.Disabled, opt.Reason = true, "already taken"
			}
			out = append(out, opt)
		}
		return out
	}
	var picked string
	if !w.step(key("companion"), func() *dnd.Prompt {
		return &dnd.Prompt{Title: "Your companion", Kind: "select", AllowRandom: true, Options: options(),
			Question: fmt.Sprintf("Choose an upgrade for %s.", name),
			Help:     "From the companion sheet. Those that add to a number can be taken again."}
	}, func(a dnd.Answer) error {
		v := one(a)
		for _, o := range options() {
			if o.Id == v && !o.Disabled {
				picked = v
				c.Levels[at].Companion = Taken{Id: v}
				return nil
			}
		}
		return fmt.Errorf("%q is not open to your companion", v)
	}) {
		return false
	}
	o := companionOption(picked)
	if o == nil {
		return true
	}
	switch o.Pick {
	case "experience":
		return w.step(key("companionpick"), func() *dnd.Prompt {
			p := &dnd.Prompt{Title: "Intelligent", Kind: "select", AllowRandom: true, Question: "Which Companion Experience gains +1?"}
			for _, e := range Compute(c, r).Companion.Experiences {
				p.Options = append(p.Options, dnd.Option{Id: e.Name, Name: e.Name, Summary: fmt.Sprintf("+%d now", e.Bonus)})
			}
			return p
		}, func(a dnd.Answer) error {
			e := one(a)
			if !hasExperience(Compute(c, r).Companion.Experiences, e) {
				return fmt.Errorf("%s has no Experience called %q", name, e)
			}
			c.Levels[at].Companion.Picks = []string{e}
			return nil
		})
	case "dice-or-range":
		return w.step(key("companionpick"), func() *dnd.Prompt {
			co := Compute(c, r).Companion
			return &dnd.Prompt{Title: "Vicious", Kind: "select", AllowRandom: true, Question: "Step up the damage die or the range?",
				Options: []dnd.Option{
					{Id: "dice", Name: "Damage die", Summary: fmt.Sprintf("%s to %s", co.Die, stepUp(dieSteps, co.Die, 1))},
					{Id: "range", Name: "Range", Summary: fmt.Sprintf("%s to %s", co.Range, stepUp(rangeSteps, co.Range, 1))},
				}}
		}, func(a dnd.Answer) error {
			v := one(a)
			if v != "dice" && v != "range" {
				return fmt.Errorf("choose dice or range")
			}
			c.Levels[at].Companion.Picks = []string{v}
			return nil
		})
	}
	return true
}

var companionExpIdeas = []string{"Bold Distraction", "Expert Climber", "Fetch", "Friendly", "Guardian of the Forest", "Horrifying",
	"Intimidating", "Loyal Until the End", "Navigation", "Nimble", "Nobody Left Behind", "On High Alert", "Protective",
	"Royal Companion", "Scout", "Service Animal", "Trusted Mount", "Vigilant", "We Always Find Them", "You Can't Hit What You Can't Find"}

func hasExperience(es []SheetExperience, name string) bool {
	for _, e := range es {
		if strings.EqualFold(e.Name, name) {
			return true
		}
	}
	return false
}

func markedThisLevel(lv Climb, t string) bool {
	for _, a := range lv.Advancements {
		if a.Id == AdvTraits && contains(a.Picks, t) {
			return true
		}
	}
	return false
}

// usedInTier counts the boxes already ticked in a tier's advancements.
func (w *walker) usedInTier(tier, upTo int) map[string]int {
	used := map[string]int{}
	for _, lv := range w.c.Levels {
		if TierOf(lv.Level) == tier && lv.Level < upTo {
			for _, a := range lv.Advancements {
				used[a.Id]++
			}
		}
	}
	return used
}

// advanceOptions are the boxes still open at a tier, and below it. A box
// can be taken twice in one level only if it has two open slots, so it is
// offered twice ("traits", "traits#2").
func (w *walker) advanceOptions(tier int, used map[string]int) []dnd.Option {
	r, c := w.r, w.c
	out := []dnd.Option{}
	t := r.TierRules(tier)
	if t == nil {
		return out
	}
	multi := false
	subUpg := 0
	for _, lv := range c.Levels {
		for _, a := range lv.Advancements {
			if a.Id == AdvMulticlass {
				multi = true
			}
			if a.Id == AdvSubclass {
				subUpg++
			}
		}
	}
	for _, adv := range t.Advancements {
		left := adv.Slots - used[adv.Id]
		reason := ""
		switch adv.Id {
		case AdvMulticlass:
			if multi {
				reason = "You have already multiclassed."
			} else if used[AdvSubclass] > 0 {
				reason = "You took an upgraded subclass card this tier."
			}
		case AdvSubclass:
			if used[AdvMulticlass] > 0 {
				reason = "You multiclassed this tier."
			} else if subUpg >= 2 && !multi {
				reason = "You already have your mastery."
			}
		}
		for i := 0; i < left && i < 2; i++ {
			id := adv.Id
			if i > 0 {
				if adv.Cost > 1 {
					break
				}
				id += "#2"
			}
			o := dnd.Option{Id: id, Name: advName(adv.Id), Summary: adv.Text,
				Meta: map[string]string{"cost": strconv.Itoa(adv.Cost), "left": strconv.Itoa(left)}}
			if i > 0 {
				o.Name += " (again)"
			}
			if reason != "" {
				o.Disabled, o.Reason = true, reason
			}
			if adv.Id == AdvSubclass && reason == "" {
				o.Summary = "Take your " + map[bool]string{true: "mastery", false: "specialization"}[subUpg >= 1] + " card."
			}
			out = append(out, o)
		}
	}
	return out
}

func advName(id string) string {
	return map[string]string{
		AdvTraits: "+1 to two traits", AdvHP: "+1 Hit Point slot", AdvStress: "+1 Stress slot",
		AdvExperiences: "+1 to two Experiences", AdvCard: "An extra domain card", AdvEvasion: "+1 Evasion",
		AdvSubclass: "Upgraded subclass card", AdvProficiency: "+1 Proficiency", AdvMulticlass: "Multiclass",
	}[id]
}

// domains a character can draw cards from at a level, and the highest card
// level each allows (a multiclass domain's cards stop at half the level).
func (w *walker) cardDomains(lv int) map[string]int {
	r, c := w.r, w.c
	out := map[string]int{}
	if cl := r.Class(c.Class); cl != nil {
		for _, d := range cl.Domains {
			out[d] = lv
		}
	}
	for _, l := range c.Levels {
		for _, a := range l.Advancements {
			if a.Id == AdvMulticlass && len(a.Picks) >= 2 {
				if _, ok := out[a.Picks[1]]; !ok {
					out[a.Picks[1]] = (lv + 1) / 2
				}
			}
		}
	}
	return out
}

func (w *walker) cardPrompt(lv int, q string) *dnd.Prompt {
	r := w.r
	doms := w.cardDomains(lv)
	have := map[string]bool{}
	for _, id := range w.c.AllCards() {
		have[id] = true
	}
	names := []string{}
	for d := range doms {
		names = append(names, d)
	}
	sort.Strings(names)
	p := &dnd.Prompt{Title: "Domain card", Question: q, Kind: "select", Min: 1, Max: 1, AllowRandom: true,
		Help: "From " + strings.Join(domainNames(r, names), ", ") + ". Newer cards go to your vault once your loadout holds five."}
	for _, cd := range r.CardsIn(names, lv) {
		if cd.Level > doms[cd.Domain] {
			continue
		}
		o := cardOption(r, cd)
		if have[cd.Id] {
			o.Disabled, o.Reason = true, "already yours"
		}
		o.Recommended = !have[cd.Id] && cd.Level == lv
		p.Options = append(p.Options, o)
	}
	// newest first: the cards a level makes available are what a player
	// looks at first
	sort.SliceStable(p.Options, func(a, b int) bool {
		return p.Options[a].Meta["level"] > p.Options[b].Meta["level"]
	})
	return p
}

func (w *walker) checkCard(id string, lv int) (string, error) {
	cd := w.r.Card(id)
	if cd == nil {
		return "", fmt.Errorf("there is no domain card called %q", id)
	}
	max, ok := w.cardDomains(lv)[cd.Domain]
	if !ok {
		return "", fmt.Errorf("%s is a %s card, which is not one of your domains", cd.Name, cd.Domain)
	}
	if cd.Level > max {
		return "", fmt.Errorf("%s is a level %d card; you can take up to level %d from %s", cd.Name, cd.Level, max, cd.Domain)
	}
	if contains(w.c.AllCards(), cd.Id) {
		return "", fmt.Errorf("you already have %s", cd.Name)
	}
	return cd.Id, nil
}

// multiclass asks for the second class, one of its domains and its subclass.
func (w *walker) multiclass(lv int, adv *Taken) bool {
	r, c := w.r, w.c
	key := func(s string) string { return fmt.Sprintf("l%d.%s", lv, s) }
	var mc *Class
	if !w.step(key("multiclass"), func() *dnd.Prompt {
		p := &dnd.Prompt{Title: "Multiclass", Question: "Choose your second class.", Kind: "select", Min: 1, Max: 1, AllowRandom: true,
			Help: "You gain its class feature, one of its domains (cards up to half your level) and its foundation subclass card."}
		for _, cl := range r.Classes {
			if cl.Id != c.Class {
				p.Options = append(p.Options, dnd.Option{Id: cl.Id, Name: cl.Name, Summary: strings.Join(domainNames(r, cl.Domains), " & "), Detail: classDetail(cl)})
			}
		}
		return p
	}, func(a dnd.Answer) error {
		mc = r.Class(one(a))
		if mc == nil || mc.Id == c.Class {
			return fmt.Errorf("choose a class other than your own")
		}
		return nil
	}) {
		return false
	}
	dom := ""
	if !w.step(key("multidomain"), func() *dnd.Prompt {
		p := &dnd.Prompt{Title: "Multiclass domain", Question: "Which of its domains do you gain?", Kind: "select", Min: 1, Max: 1, AllowRandom: true}
		for _, d := range mc.Domains {
			o := dnd.Option{Id: d, Name: domainNames(r, []string{d})[0]}
			if cl := r.Class(c.Class); cl != nil && contains(cl.Domains, d) {
				o.Disabled, o.Reason = true, "already one of yours"
			}
			p.Options = append(p.Options, o)
		}
		return p
	}, func(a dnd.Answer) error {
		dom = one(a)
		if !contains(mc.Domains, dom) {
			return fmt.Errorf("%q is not a %s domain", dom, mc.Name)
		}
		return nil
	}) {
		return false
	}
	return w.step(key("multisub"), func() *dnd.Prompt {
		p := &dnd.Prompt{Title: "Multiclass subclass", Question: "Choose its subclass.", Kind: "select", Min: 1, Max: 1, AllowRandom: true}
		for _, s := range r.SubclassesOf(mc.Id) {
			p.Options = append(p.Options, dnd.Option{Id: s.Id, Name: s.Name, Summary: s.Text, Detail: featuresText(s.Foundation)})
		}
		return p
	}, func(a dnd.Answer) error {
		s := r.Subclass(one(a))
		if s == nil || (s.Class != "" && s.Class != mc.Id) {
			return fmt.Errorf("%q is not a %s subclass", one(a), mc.Name)
		}
		adv.Picks = []string{mc.Id, dom, s.Id}
		return nil
	})
}

// gained says what a level-up changed.
func gained(a, b *Sheet) []string {
	out := []string{}
	num := func(name string, x, y int) {
		if x != y {
			out = append(out, fmt.Sprintf("%s %d to %d", name, x, y))
		}
	}
	num("Level", a.Level, b.Level)
	num("Proficiency", a.Proficiency, b.Proficiency)
	num("Evasion", a.Evasion, b.Evasion)
	num("Hit Points", a.HPMax, b.HPMax)
	num("Stress", a.StressMax, b.StressMax)
	out = append(out, fmt.Sprintf("Thresholds %d/%d to %d/%d", a.Major, a.Severe, b.Major, b.Severe))
	for _, t := range TraitOrder {
		if a.Traits[t] != b.Traits[t] {
			out = append(out, fmt.Sprintf("%s %+d to %+d", TraitNames[t], a.Traits[t], b.Traits[t]))
		}
	}
	had := map[string]int{}
	for _, e := range a.Experiences {
		had[e.Name] = e.Bonus
	}
	for _, e := range b.Experiences {
		if x, ok := had[e.Name]; !ok {
			out = append(out, fmt.Sprintf("New Experience: %s +%d", e.Name, e.Bonus))
		} else if x != e.Bonus {
			out = append(out, fmt.Sprintf("%s +%d to +%d", e.Name, x, e.Bonus))
		}
	}
	feats := map[string]bool{}
	for _, f := range a.Features {
		feats[f.Source+f.Name] = true
	}
	for _, f := range b.Features {
		if !feats[f.Source+f.Name] {
			out = append(out, fmt.Sprintf("%s (%s)", f.Name, f.Source))
		}
	}
	cards := map[string]bool{}
	for _, cd := range append(a.Loadout, a.VaultCards...) {
		cards[cd.Id] = true
	}
	for _, cd := range append(b.Loadout, b.VaultCards...) {
		if !cards[cd.Id] {
			where := "loadout"
			if cd.Vault {
				where = "vault"
			}
			out = append(out, fmt.Sprintf("%s, level %d %s card (%s)", cd.Name, cd.Level, cd.DomainName, where))
		}
	}
	return out
}

// ---- option text -----------------------------------------------------------

func domainNames(r *Rules, ids []string) []string {
	out := []string{}
	for _, id := range ids {
		if d := r.Domain(id); d != nil {
			out = append(out, d.Name)
		} else {
			out = append(out, titleWord(id))
		}
	}
	return out
}

func classDetail(c *Class) string {
	var b strings.Builder
	b.WriteString(c.Text)
	if c.Hope.Name != "" {
		fmt.Fprintf(&b, "\n\nHope feature: %s. %s", c.Hope.Name, c.Hope.Text)
	}
	if len(c.Features) > 0 {
		b.WriteString("\n\n" + featuresText(c.Features))
	}
	return strings.TrimSpace(b.String())
}

func featuresText(fs []Feature) string {
	parts := []string{}
	for _, f := range fs {
		parts = append(parts, f.Name+": "+f.Text)
	}
	return strings.Join(parts, "\n\n")
}

func featureNames(fs []Feature) string {
	parts := []string{}
	for _, f := range fs {
		parts = append(parts, f.Name)
	}
	return strings.Join(parts, " · ")
}

func weaponOption(w *Weapon) dnd.Option {
	sum := fmt.Sprintf("%s · %s · %s %s · %s", TraitNames[w.Trait], w.Range, w.Damage, w.Type, w.Burden)
	if w.Trait == "spellcast" || TraitNames[w.Trait] == "" {
		sum = fmt.Sprintf("%s · %s · %s %s · %s", titleWord(w.Trait), w.Range, w.Damage, w.Type, w.Burden)
	}
	o := dnd.Option{Id: w.Id, Name: w.Name, Summary: sum, Detail: w.Feature, Tags: []string{w.Range, w.Burden}}
	if w.Magic {
		o.Tags = append(o.Tags, "magic")
	}
	return o
}

func cardOption(r *Rules, c *Card) dnd.Option {
	dn := domainNames(r, []string{c.Domain})[0]
	return dnd.Option{Id: c.Id, Name: c.Name,
		Summary: fmt.Sprintf("Level %d %s %s · Recall %d", c.Level, dn, c.Type, c.Recall),
		Detail:  c.Text, Tags: []string{dn, c.Type},
		Meta: map[string]string{"level": fmt.Sprintf("%02d", c.Level), "domain": c.Domain}}
}

// casts says whether the character has a Spellcast trait (from a subclass),
// which magic weapons need.
func casts(r *Rules, c *Character) bool {
	if s := r.Subclass(c.Subclass); s != nil && s.Spellcast != "" {
		return true
	}
	return false
}

func titleWord(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

func hasClassFeature(c *Class, name string) bool {
	for _, f := range c.Features {
		if strings.EqualFold(f.Name, name) {
			return true
		}
	}
	return false
}
