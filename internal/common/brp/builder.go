package brp

import (
	"fmt"
	"math/rand"
	"sort"
	"strings"

	"github.com/ihdavids/orgs/internal/common/dnd"
)

// The builder is one walk over the questions a character needs answered,
// replayed from the start on every answer (as the other games' are): a step
// whose answer is known is applied, the first one that is not is the next
// question. The questions are dnd.Prompts, so `orgs rpg new -game brp` and
// worg's builder draw them with the code every game shares. Characteristics
// and skill points are "points" prompts: fields with bounds and a number of
// points to spend in all (Max).

// Answers are what has been chosen, by step id.
type Answers map[string]dnd.Answer

// Flow is where a walk got to.
type Flow struct {
	Character *Character  `json:"character"`
	Next      *dnd.Prompt `json:"next,omitempty"`
	Asked     []string    `json:"asked"`
	Done      bool        `json:"done"`
	Gained    []string    `json:"gained,omitempty"`
}

// BuildRequest starts a character.
type BuildRequest struct {
	Name   string `json:"name"`
	Player string `json:"player"`
	Random bool   `json:"random"`
	Seed   int64  `json:"seed"`
}

// Creation's numbers (ours where the rules leave a choice):
const (
	// PointBuy is the characteristic total when they are bought, not rolled.
	PointBuy = 80
	// ProfessionalPoints go to the profession's skills.
	ProfessionalPoints = 300
	// SkillCap is the highest a skill may start.
	SkillCap = 75
)

// Eras pick the weapons and armor offered.
var Eras = []dnd.Option{
	{Id: "ancient", Name: "Swords and sorcery", Summary: "Blades, bows and mail."},
	{Id: "modern", Name: "Modern", Summary: "Guns, cars and telephones."},
	{Id: "future", Name: "Future", Summary: "Starships and lasers."},
}

type walker struct {
	r       *Rules
	c       *Character
	answers Answers
	next    *dnd.Prompt
	asked   []string
	auto    bool
	rng     *rand.Rand
	seed    int64
	gained  []string
}

func (w *walker) step(id string, build func() *dnd.Prompt, apply func(a dnd.Answer) error) bool {
	if w.next != nil {
		return false
	}
	p := build()
	if p == nil {
		return true
	}
	p.Step = id
	p.Game = "brp"
	w.asked = append(w.asked, id)
	a, ok := w.answers[id]
	if !ok && w.auto {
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

// pick answers a prompt the way a quick build would.
func (w *walker) pick(p *dnd.Prompt) dnd.Answer {
	switch p.Kind {
	case "select", "multiselect":
		n := max(p.Min, 1)
		if p.Kind == "select" {
			n = 1
		}
		if len(p.Defaults) > 0 {
			return dnd.Answer{Values: p.Defaults[:min(len(p.Defaults), max(p.Max, 1))]}
		}
		vals := []string{}
		rec, open := []string{}, []string{}
		for _, o := range p.Options {
			if o.Disabled {
				continue
			}
			if o.Recommended {
				rec = append(rec, o.Id)
			} else {
				open = append(open, o.Id)
			}
		}
		w.rng.Shuffle(len(rec), func(i, j int) { rec[i], rec[j] = rec[j], rec[i] })
		w.rng.Shuffle(len(open), func(i, j int) { open[i], open[j] = open[j], open[i] })
		for _, o := range append(rec, open...) {
			if len(vals) >= n {
				break
			}
			vals = append(vals, o)
		}
		return dnd.Answer{Values: vals}
	case "points", "abilities":
		nums := map[string]int{}
		for _, f := range p.Fields {
			nums[f.Id] = f.Value
		}
		return dnd.Answer{Numbers: nums}
	case "fields":
		vals := []string{}
		for _, f := range p.Fields {
			v := f.Text
			if v == "" && len(f.Options) > 0 {
				v = f.Options[w.rng.Intn(len(f.Options))].Name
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

func one(a dnd.Answer) string {
	if len(a.Values) > 0 {
		return strings.TrimSpace(a.Values[0])
	}
	return strings.TrimSpace(a.Text)
}

// numbersOf reads a points answer: its numbers, else its values as
// "brawl=10" (a level-up plan's form).
func numbersOf(a dnd.Answer) map[string]int {
	if len(a.Numbers) > 0 {
		return a.Numbers
	}
	out := map[string]int{}
	for _, v := range a.Values {
		for _, part := range strings.FieldsFunc(v, func(r rune) bool { return r == ',' || r == ' ' }) {
			if k, n, ok := strings.Cut(part, "="); ok {
				out[Slug(k)] += atoi(n)
			}
		}
	}
	return out
}

// RollChars rolls the seven characteristics: 3d6, SIZ and INT 2d6+6.
func RollChars(rng *rand.Rand) map[string]int {
	d6 := func() int { return rng.Intn(6) + 1 }
	out := map[string]int{}
	for _, k := range Chars {
		if k == "siz" || k == "int" {
			out[k] = d6() + d6() + 6
		} else {
			out[k] = d6() + d6() + d6()
		}
	}
	return out
}

func charMin(k string) int {
	if k == "siz" || k == "int" {
		return 8
	}
	return 3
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
	c := &Character{Name: strings.TrimSpace(req.Name), Player: req.Player, Chars: map[string]int{}, Skills: map[string]int{}}
	w := &walker{r: r, c: c, answers: answers, auto: req.Random, rng: rand.New(rand.NewSource(seed)), seed: seed}
	w.creation()
	f := &Flow{Character: c, Next: w.next, Asked: w.asked, Done: w.next == nil}
	if c.Id == "" && c.Name != "" {
		c.Id = fmt.Sprintf("%s-%06x", strings.ReplaceAll(Slug(c.Name), "_", "-"), uint32(seed)&0xffffff)
	}
	return f
}

func (w *walker) creation() {
	r, c := w.r, w.c
	if c.Name == "" {
		w.step("name", func() *dnd.Prompt {
			return &dnd.Prompt{Title: "Name", Question: "What is your character called?", Kind: "text", AllowRandom: true,
				Default: RandomName(rand.New(rand.NewSource(w.seed + 7)))}
		}, func(a dnd.Answer) error {
			if n := one(a); n != "" {
				c.Name = n
				return nil
			}
			return fmt.Errorf("a character needs a name")
		})
	}

	w.step("concept", func() *dnd.Prompt {
		return &dnd.Prompt{Title: "Concept", Question: "Who are they, in a line?", Kind: "fields", AllowRandom: true,
			Help: "A concept is a few words a friend would use: a disgraced duellist, a nervous archivist with a secret.",
			Fields: []dnd.Field{
				{Id: "concept", Name: "Concept", Options: opts(conceptIdeas), AllowCustom: true},
				{Id: "culture", Name: "Where from", Options: opts(cultureIdeas), AllowCustom: true},
				{Id: "pronouns", Name: "Pronouns", Options: opts([]string{"she/her", "he/him", "they/them"}), AllowCustom: true},
			}}
	}, func(a dnd.Answer) error {
		v := append(a.Values, "", "", "")
		c.Concept, c.Culture, c.Pronouns = strings.TrimSpace(v[0]), strings.TrimSpace(v[1]), strings.TrimSpace(v[2])
		return nil
	})

	w.step("era", func() *dnd.Prompt {
		return &dnd.Prompt{Title: "The world", Question: "What sort of world is it played in?", Kind: "select", Min: 1, Max: 1,
			Options: Eras, Defaults: []string{"ancient"}, AllowRandom: true,
			Help: "Basic Roleplaying runs any world. This only picks which weapons and armor are offered."}
	}, func(a dnd.Answer) error {
		switch e := one(a); e {
		case "ancient", "modern", "future":
			c.Era = e
			return nil
		}
		return fmt.Errorf("choose ancient, modern or future")
	})

	method := "roll"
	w.step("method", func() *dnd.Prompt {
		return &dnd.Prompt{Title: "Characteristics", Question: "Roll the characteristics, or spend points on them?", Kind: "select", Min: 1, Max: 1,
			Options: []dnd.Option{
				{Id: "roll", Name: "Roll", Summary: "3d6 each; SIZ and INT 2d6+6. You may move points between them after.", Recommended: true},
				{Id: "points", Name: "Spend points", Summary: fmt.Sprintf("%d points, each 3 to 18 (SIZ and INT 8 to 18).", PointBuy)},
			}, Defaults: []string{"roll"}, AllowRandom: true}
	}, func(a dnd.Answer) error {
		method = one(a)
		if method != "roll" && method != "points" {
			return fmt.Errorf("choose roll or points")
		}
		return nil
	})

	rolled := RollChars(rand.New(rand.NewSource(w.seed*31 + 5)))
	total := PointBuy
	if method == "roll" {
		total = 0
		for _, k := range Chars {
			total += rolled[k]
		}
	}
	w.step("characteristics", func() *dnd.Prompt {
		q := fmt.Sprintf("Your rolls come to %d. Move points between them if you like.", total)
		if method == "points" {
			q = fmt.Sprintf("Spend %d points on the seven characteristics.", total)
		}
		p := &dnd.Prompt{Title: "Characteristics", Question: q, Kind: "points", Min: total, Max: total, AllowRandom: true,
			Help: "STR and SIZ make the damage modifier; CON and SIZ the hit points; POW the power points; DEX who acts first and Dodge; INT the personal skill points (×10); CHA how others take to you."}
		sug := rolled
		if method == "points" {
			sug = spreadChars(total)
		}
		for _, k := range Chars {
			p.Fields = append(p.Fields, dnd.Field{Id: k, Name: CharNames[k], Min: charMin(k), Max: 18, Value: sug[k], Hint: charHint(k)})
		}
		return p
	}, func(a dnd.Answer) error {
		n := numbersOf(a)
		sum := 0
		for _, k := range Chars {
			v := n[k]
			if v < charMin(k) || v > 18 {
				return fmt.Errorf("%s must be %d to 18", CharNames[k], charMin(k))
			}
			sum += v
		}
		if sum != total {
			return fmt.Errorf("the characteristics must come to %d (they come to %d)", total, sum)
		}
		for _, k := range Chars {
			c.Chars[k] = n[k]
		}
		return nil
	})

	w.step("profession", func() *dnd.Prompt {
		p := &dnd.Prompt{Title: "Profession", Question: "What do they do for a living?", Kind: "select", Min: 1, Max: 1, AllowRandom: true,
			Help: fmt.Sprintf("A profession's skills share %d points.", ProfessionalPoints)}
		for _, pr := range r.Professions {
			names := []string{}
			for _, s := range pr.Skills {
				names = append(names, r.SkillName(s))
			}
			p.Options = append(p.Options, dnd.Option{Id: pr.Id, Name: pr.Name, Summary: pr.Summary, Detail: strings.Join(names, ", ")})
		}
		return p
	}, func(a dnd.Answer) error {
		if pr := r.Profession(one(a)); pr != nil {
			c.Profession = pr.Id
			return nil
		}
		return fmt.Errorf("choose a profession")
	})

	prof := r.Profession(c.Profession)
	if prof != nil {
		w.pointsStep("professional", "Professional skills", ProfessionalPoints, prof.Skills,
			fmt.Sprintf("Spend %d points on the %s's skills.", ProfessionalPoints, prof.Name))
	}
	personal := c.Chars["int"] * 10
	all := []string{}
	for _, s := range r.Skills {
		all = append(all, s.Id)
	}
	if personal > 0 {
		w.pointsStep("personal", "Personal skills", personal, all,
			fmt.Sprintf("Spend %d personal points (INT × 10) on any skills.", personal))
	}

	// Specialties: what a Knowledge, a Craft or a Language is of.
	specs := []string{}
	for id := range c.Skills {
		if s := r.Skill(id); s != nil && s.Specialty && !strings.Contains(id, "(") {
			specs = append(specs, id)
		}
	}
	sort.Strings(specs)
	if len(specs) > 0 {
		w.step("specialties", func() *dnd.Prompt {
			p := &dnd.Prompt{Title: "Specialties", Question: "Which kind of each?", Kind: "fields", AllowRandom: true,
				Help: "Knowledge of what, which Language, which Craft. Leave one blank to keep it general."}
			for _, id := range specs {
				p.Fields = append(p.Fields, dnd.Field{Id: id, Name: r.SkillName(id), Options: opts(specialtyIdeas[id]), AllowCustom: true})
			}
			return p
		}, func(a dnd.Answer) error {
			for i, id := range specs {
				if i < len(a.Values) {
					if spec := strings.TrimSpace(a.Values[i]); spec != "" {
						v := c.Skills[id]
						delete(c.Skills, id)
						c.Skills[Slug(id+" ("+spec+")")] = v
					}
				}
			}
			return nil
		})
	}

	c.Weapons = []string{"fist"}
	w.step("weapons", func() *dnd.Prompt {
		p := &dnd.Prompt{Title: "Weapons", Question: "What do they fight with? (up to three)", Kind: "multiselect", Min: 0, Max: 3, AllowRandom: true, AllowSkip: true}
		for _, wp := range r.Weapons {
			if wp.Id == "fist" || wp.Id == "kick" || wp.Id == "grapple" || (wp.Era != "any" && wp.Era != c.Era) {
				continue
			}
			p.Options = append(p.Options, dnd.Option{Id: wp.Id, Name: wp.Name,
				Summary: fmt.Sprintf("%s, %s%s", r.SkillName(wp.Skill), wp.Damage, rangeWords(wp.Range)),
				Recommended: prof != nil && contains(prof.Weapons, wp.Id)})
		}
		if prof != nil {
			for _, id := range prof.Weapons {
				if wp := r.Weapon(id); wp != nil && (wp.Era == "any" || wp.Era == c.Era) {
					p.Defaults = append(p.Defaults, id)
				}
			}
		}
		return p
	}, func(a dnd.Answer) error {
		if len(a.Values) > 3 {
			return fmt.Errorf("three weapons at most")
		}
		c.Weapons = []string{"fist"}
		for _, v := range a.Values {
			if wp := r.Weapon(v); wp != nil {
				c.Weapons = append(c.Weapons, wp.Id)
			} else if v = strings.TrimSpace(v); v != "" {
				c.Weapons = append(c.Weapons, v)
			}
		}
		return nil
	})

	w.step("armor", func() *dnd.Prompt {
		p := &dnd.Prompt{Title: "Armor", Question: "What do they wear?", Kind: "select", Min: 1, Max: 1, AllowRandom: true,
			Options: []dnd.Option{{Id: "none", Name: "Nothing that stops a blow"}}}
		for _, a := range r.Armor {
			if a.Era != "any" && a.Era != c.Era {
				continue
			}
			p.Options = append(p.Options, dnd.Option{Id: a.Id, Name: a.Name, Summary: fmt.Sprintf("%d armor points", a.AP),
				Recommended: prof != nil && prof.Armor == a.Id})
		}
		def := "none"
		if prof != nil && prof.Armor != "" {
			if a := r.ArmorOf(prof.Armor); a != nil && (a.Era == "any" || a.Era == c.Era) {
				def = a.Id
			}
		}
		p.Defaults = []string{def}
		return p
	}, func(a dnd.Answer) error {
		v := one(a)
		if v == "none" || v == "" {
			c.Armor = ""
			return nil
		}
		if ar := r.ArmorOf(v); ar != nil {
			c.Armor = ar.Id
			return nil
		}
		c.Armor = v
		return nil
	})

	w.step("story", func() *dnd.Prompt {
		return &dnd.Prompt{Title: "Story", Question: "A little about them.", Kind: "fields", AllowRandom: true,
			Fields: []dnd.Field{
				{Id: "background", Name: "Background", Options: opts(backgroundIdeas), AllowCustom: true},
				{Id: "goal", Name: "A goal", Options: opts(goalIdeas), AllowCustom: true},
				{Id: "connection", Name: "Someone they know", Options: opts(connectionIdeas), AllowCustom: true},
				{Id: "appearance", Name: "Looks", Options: opts(appearanceIdeas), AllowCustom: true},
			}}
	}, func(a dnd.Answer) error {
		v := append(a.Values, "", "", "", "")
		c.Background = strings.TrimSpace(v[0])
		if g := strings.TrimSpace(v[1]); g != "" {
			c.Goals = []string{g}
		}
		if g := strings.TrimSpace(v[2]); g != "" {
			c.Connections = []string{g}
		}
		c.Appearance = strings.TrimSpace(v[3])
		return nil
	})

	if prof != nil {
		c.Gear = append([]string{}, prof.Gear...)
		c.Money = wealthWords[prof.Wealth]
	}
}

// pointsStep spends points on a set of skills, none past SkillCap.
func (w *walker) pointsStep(id, title string, points int, skills []string, question string) {
	r, c := w.r, w.c
	w.step(id, func() *dnd.Prompt {
		p := &dnd.Prompt{Title: title, Question: question, Kind: "points", Min: points, Max: points, AllowRandom: true,
			Help: fmt.Sprintf("A skill starts at its base chance; none may start above %d%%.", SkillCap)}
		sug := w.suggest(skills, points)
		for _, sid := range skills {
			have := c.Skill(r, sid)
			room := max(0, SkillCap-have)
			p.Fields = append(p.Fields, dnd.Field{Id: sid, Name: r.SkillName(sid), Min: 0, Max: room, Value: min(sug[sid], room),
				Bonus: have, Hint: fmt.Sprintf("now %d%%", have)})
		}
		// The suggestion may have lost points to the caps: put them back.
		left := points
		for _, f := range p.Fields {
			left -= f.Value
		}
		for i := 0; left > 0 && i < len(p.Fields)*20; i++ {
			f := &p.Fields[i%len(p.Fields)]
			if f.Value < f.Max {
				n := min(5, left, f.Max-f.Value)
				f.Value += n
				left -= n
			}
		}
		return p
	}, func(a dnd.Answer) error {
		n := numbersOf(a)
		sum := 0
		for k, v := range n {
			if v < 0 {
				return fmt.Errorf("no negative points")
			}
			if v == 0 {
				continue
			}
			if !contains(skills, k) {
				return fmt.Errorf("%s is not one of these skills", r.SkillName(k))
			}
			if c.Skill(r, k)+v > SkillCap {
				return fmt.Errorf("%s would be %d%%, past %d%%", r.SkillName(k), c.Skill(r, k)+v, SkillCap)
			}
			sum += v
		}
		if sum != points {
			return fmt.Errorf("spend exactly %d points (%d spent)", points, sum)
		}
		for k, v := range n {
			if v > 0 {
				c.Skills[k] = c.Skill(r, k) + v
			}
		}
		return nil
	})
}

// suggest spreads points over skills: most on a few, in fives.
func (w *walker) suggest(skills []string, points int) map[string]int {
	order := append([]string{}, skills...)
	w.rng.Shuffle(len(order), func(i, j int) { order[i], order[j] = order[j], order[i] })
	out := map[string]int{}
	if len(order) == 0 {
		return out
	}
	// The first few get the most.
	focus := order[:min(len(order), 6)]
	left := points
	for left > 0 {
		moved := false
		for i, s := range focus {
			if left == 0 {
				break
			}
			step := 5
			if i < 2 {
				step = 10
			}
			n := min(step, left)
			if w.c.Skill(w.r, s)+out[s]+n <= SkillCap {
				out[s] += n
				left -= n
				moved = true
			}
		}
		if !moved {
			if len(focus) < len(order) {
				focus = order[:min(len(order), len(focus)+3)]
				continue
			}
			break
		}
	}
	return out
}

func spreadChars(total int) map[string]int {
	out := map[string]int{}
	sum := 0
	for _, k := range Chars {
		out[k] = charMin(k)
		sum += out[k]
	}
	for i := 0; sum < total; i++ {
		k := Chars[i%len(Chars)]
		if out[k] < 18 {
			out[k]++
			sum++
		}
	}
	return out
}

func charHint(k string) string {
	switch k {
	case "str":
		return "damage modifier, Effort"
	case "con":
		return "hit points, Stamina"
	case "siz":
		return "hit points, damage modifier"
	case "int":
		return "personal skill points, Idea"
	case "pow":
		return "power points, Luck"
	case "dex":
		return "who acts first, Dodge, Agility"
	case "cha":
		return "Charm"
	}
	return ""
}

func rangeWords(r string) string {
	if r == "" || r == "touch" {
		return ""
	}
	return ", " + r
}

func opts(l []string) []dnd.Option {
	out := []dnd.Option{}
	for _, s := range l {
		out = append(out, dnd.Option{Id: s, Name: s})
	}
	return out
}

var wealthWords = map[string]string{"poor": "a few coins", "average": "enough to get by", "affluent": "comfortably off", "wealthy": "rich"}

var conceptIdeas = []string{"A disgraced duellist", "A nervous archivist with a secret", "A veteran who can't stop fighting",
	"A runaway heir", "A doctor who lost a patient", "A smuggler with a conscience", "A scholar of forbidden things", "A guide who knows every pass"}
var cultureIdeas = []string{"A river town", "The capital", "A mountain village", "A port city", "The frontier", "Nowhere in particular"}
var backgroundIdeas = []string{"Grew up poor and learned to take what was needed.", "Trained for one life and fell into another.",
	"Has been running from the same mistake for years.", "Comes from a family that expects great things.",
	"Lost everything in a single night and is starting again."}
var goalIdeas = []string{"Find who betrayed my family", "Pay off a dangerous debt", "Earn a name that outlives me",
	"Protect the people who took me in", "Learn the truth about what I saw"}
var connectionIdeas = []string{"A mentor who expects more than I can give", "A sibling who chose the other side",
	"An old comrade who still owes me", "A rival who is better than me and knows it", "A friend from childhood I left behind"}
var appearanceIdeas = []string{"Tall and weathered", "Small, quick, always watching", "Scarred hands, a quiet voice",
	"Well dressed and out of place", "Broad, cheerful, loud"}
var specialtyIdeas = map[string][]string{
	"knowledge": {"History", "Law", "Occult", "Geography", "Religion", "Politics"},
	"language":  {"Old tongue", "Trade speech", "A neighbour's language"},
	"craft":     {"Carpentry", "Smithing", "Tailoring", "Cooking"},
	"art":       {"Painting", "Poetry", "Sculpture", "Music"},
	"perform":   {"Acting", "Singing", "Dance", "An instrument"},
	"science":   {"Chemistry", "Biology", "Astronomy", "Physics"},
	"technical": {"Electronics", "Computers", "Demolitions"},
	"pilot":     {"Boat", "Aircraft", "Starship"},
	"repair":    {"Mechanical", "Electrical"},
	"ride":      {"Horse", "Camel"},
	"melee":     {"Sword", "Axe", "Spear", "Club"},
	"missile":   {"Bow", "Crossbow", "Sling"},
	"firearm":   {"Pistol", "Rifle", "Shotgun"},
}

// LevelUp is a BRP character's way of getting better: the experience rolls
// for its ticked skills. One question (a d6 or a flat 3 points); Gained says
// what each roll did.
func LevelUp(r *Rules, c *Character, answers Answers, auto bool, seed int64) *Flow {
	if answers == nil {
		answers = Answers{}
	}
	if seed == 0 {
		seed = 1
	}
	w := &walker{r: r, c: c, answers: answers, auto: auto, rng: rand.New(rand.NewSource(seed)), seed: seed}
	how := ImproveRoll
	names := []string{}
	for _, id := range c.Checks {
		names = append(names, r.SkillName(id))
	}
	w.step("experience", func() *dnd.Prompt {
		return &dnd.Prompt{Title: "Experience", Kind: "select", Min: 1, Max: 1, AllowRandom: true, Defaults: []string{ImproveRoll},
			Question: fmt.Sprintf("Roll for %s: each roll over the skill raises it.", strings.Join(names, ", ")),
			Help:     "A d100 over the skill (or 96 and up) improves it. The ticks are cleared either way.",
			Options: []dnd.Option{
				{Id: ImproveRoll, Name: "1d6 points", Summary: "Roll a d6 for each skill that improves.", Recommended: true},
				{Id: ImproveFlat, Name: "A flat 3 points", Summary: "Every skill that improves gains 3."},
			}}
	}, func(a dnd.Answer) error {
		how = one(a)
		if how != ImproveRoll && how != ImproveFlat {
			return fmt.Errorf("choose d6 or 3")
		}
		return nil
	})
	f := &Flow{Character: c, Next: w.next, Asked: w.asked, Done: w.next == nil}
	if f.Done {
		gained, err := Experience(c, r, rand.New(rand.NewSource(seed*7+3)), how)
		if err != nil {
			f.Done = false
			f.Next = &dnd.Prompt{Step: "experience", Game: "brp", Kind: "confirm", Title: "Experience", Error: err.Error()}
			return f
		}
		f.Gained = gained
	}
	return f
}
