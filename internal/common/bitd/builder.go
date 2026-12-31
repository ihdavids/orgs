package bitd

import (
	"fmt"
	"math/rand"
	"strings"

	"github.com/ihdavids/orgs/internal/common/dnd"
)

// The builder is one walk over the questions a scoundrel or a crew needs
// answered, replayed from the start on every answer as the other games' are:
// a step whose answer is known is applied, the first one that is not is the
// next question. The questions are dnd.Prompts, so `orgs rpg new -game bitd`
// and worg's builder draw them with the code every game shares. Action dots
// are a "points" prompt: each field's Bonus is the dots the playbook placed,
// Max per field what may be added, the prompt's Max the four to spend.

// Answers are what has been chosen, by step id.
type Answers map[string]dnd.Answer

// Flow is where a walk got to: a character or a crew.
type Flow struct {
	Character *Character  `json:"character,omitempty"`
	Crew      *Crew       `json:"crew,omitempty"`
	Next      *dnd.Prompt `json:"next,omitempty"`
	Asked     []string    `json:"asked"`
	Done      bool        `json:"done"`
	Gained    []string    `json:"gained,omitempty"`
}

// BuildRequest starts a build. Kind is "character" or "crew"; empty asks.
type BuildRequest struct {
	Kind   string `json:"kind"`
	Name   string `json:"name"`
	Player string `json:"player"`
	Random bool   `json:"random"`
	Seed   int64  `json:"seed"`
}

type walker struct {
	r       *Rules
	answers Answers
	next    *dnd.Prompt
	asked   []string
	auto    bool
	rng     *rand.Rand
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
	p.Game = "bitd"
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

// pick answers a prompt as a quick build would: its defaults, the
// recommended options, then random ones.
func (w *walker) pick(p *dnd.Prompt) dnd.Answer {
	switch p.Kind {
	case "select", "multiselect":
		n := max(p.Max, p.Min, 1)
		if len(p.Defaults) >= n {
			return dnd.Answer{Values: p.Defaults[:n]}
		}
		vals := append([]string{}, p.Defaults...)
		rec, open := []string{}, []string{}
		for _, o := range p.Options {
			if o.Disabled || contains(vals, o.Id) {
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
	case "points":
		// Four dots where the playbook has none yet, at random.
		nums := map[string]int{}
		left := p.Max
		order := w.rng.Perm(len(p.Fields))
		for pass := 0; pass < 2 && left > 0; pass++ {
			for _, i := range order {
				f := p.Fields[i]
				if left > 0 && nums[f.Id] < f.Max && (pass > 0 || f.Bonus == 0) {
					nums[f.Id]++
					left--
				}
			}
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
	case "text":
		return dnd.Answer{Text: p.Default}
	}
	if p.AllowSkip {
		return dnd.Answer{Skip: true}
	}
	return dnd.Answer{Text: p.Default}
}

func contains(l []string, s string) bool {
	for _, x := range l {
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

func cleanList(vals []string) []string {
	out := []string{}
	for _, v := range vals {
		if v = strings.TrimSpace(v); v != "" && !contains(out, v) {
			out = append(out, v)
		}
	}
	return out
}

// numbersOf reads a points answer: Numbers, or "id=n" values (how a
// level-up answer travels).
func numbersOf(a dnd.Answer) map[string]int {
	if len(a.Numbers) > 0 {
		return a.Numbers
	}
	out := map[string]int{}
	for _, v := range a.Values {
		for _, part := range strings.FieldsFunc(v, func(r rune) bool { return r == ',' || r == ' ' }) {
			if k, n, ok := strings.Cut(part, "="); ok {
				out[strings.ToLower(k)] += atoi(n)
			} else if part != "" {
				out[strings.ToLower(part)]++
			}
		}
	}
	return out
}

// RandomName is a name of our city.
func RandomName(rng *rand.Rand, r *Rules) string {
	n := r.Lists.Names
	if len(n.First) == 0 || len(n.Family) == 0 {
		return "Nameless"
	}
	return n.First[rng.Intn(len(n.First))] + " " + n.Family[rng.Intn(len(n.Family))]
}

// RandomAlias is an underworld name.
func RandomAlias(rng *rand.Rand, r *Rules) string {
	if a := r.Lists.Names.Aliases; len(a) > 0 {
		return a[rng.Intn(len(a))]
	}
	return ""
}

// RandomCrewName is a crew's name.
func RandomCrewName(rng *rand.Rand, r *Rules) string {
	adj := []string{"Ashen", "Black", "Brass", "Crooked", "Gilded", "Grey", "Hollow", "Iron", "Lantern", "Midnight", "Quiet", "Red", "Salt", "Silver", "Smoke", "Velvet"}
	noun := []string{"Hands", "Knives", "Lamps", "Masks", "Moths", "Rats", "Ravens", "Saints", "Shadows", "Smiles", "Thorns", "Widows", "Wolves", "Wicks"}
	return "The " + adj[rng.Intn(len(adj))] + " " + noun[rng.Intn(len(noun))]
}

// copyAnswers keeps the walker's random picks out of the caller's answers:
// a pick stored there would not draw from the generator the next time, so
// the same seed would roll every later step differently (a saved character
// that was not the one shown).
func copyAnswers(a Answers) Answers {
	out := Answers{}
	for k, v := range a {
		out[k] = v
	}
	return out
}

// Build walks creation as far as the answers go.
func Build(r *Rules, req BuildRequest, answers Answers) *Flow {
	if answers == nil {
		answers = Answers{}
	}
	seed := req.Seed
	if seed == 0 {
		seed = 1
	}
	w := &walker{r: r, answers: copyAnswers(answers), auto: req.Random, rng: rand.New(rand.NewSource(seed))}
	kind := strings.ToLower(req.Kind)
	if kind != "character" && kind != "crew" {
		kind = ""
		if req.Random {
			kind = "character"
		}
	}
	if kind == "" {
		w.step("start", func() *dnd.Prompt {
			return &dnd.Prompt{Title: "Start", Question: "Make a scoundrel, or the crew they run with?", Kind: "select", Min: 1, Max: 1,
				Help:     "Each player makes a scoundrel; the table makes one crew together. Both are org files.",
				Defaults: []string{"character"},
				Options: []dnd.Option{
					{Id: "character", Name: "A scoundrel", Summary: "A playbook, action dots, a special ability, friends, a vice.", Recommended: true},
					{Id: "crew", Name: "A crew", Summary: "A kind of crew, a reputation, a lair, upgrades and a contact."},
				}}
		}, func(a dnd.Answer) error {
			v := one(a)
			if v != "character" && v != "crew" {
				return fmt.Errorf("choose character or crew")
			}
			kind = v
			return nil
		})
	}
	f := &Flow{}
	switch kind {
	case "character":
		c := &Character{Name: strings.TrimSpace(req.Name), Player: req.Player, Actions: map[string]int{}, Xp: map[string]int{},
			Coin: 2, Abilities: []string{}}
		w.character(c)
		f.Character = c
		if c.Id == "" && c.Name != "" {
			c.Id = fmt.Sprintf("%s-%06x", strings.ReplaceAll(Slug(c.Name), "_", "-"), uint32(seed)&0xffffff)
		}
	case "crew":
		c := &Crew{Name: strings.TrimSpace(req.Name), Hold: "strong", Coin: 2, Upgrades: map[string]int{}}
		w.crew(c)
		f.Crew = c
		if c.Id == "" && c.Name != "" {
			c.Id = fmt.Sprintf("%s-%06x", strings.ReplaceAll(Slug(c.Name), "_", "-"), uint32(seed)&0xffffff)
		}
	}
	f.Next, f.Asked, f.Done = w.next, w.asked, w.next == nil && kind != ""
	return f
}

func entryOptions(list []Entry) []dnd.Option {
	out := []dnd.Option{}
	for _, e := range list {
		out = append(out, dnd.Option{Id: e.Id, Name: e.Name, Summary: e.Summary})
	}
	return out
}

func entryName(list []Entry, v string) string {
	if e := entry(list, v); e != nil {
		return e.Id
	}
	return v
}

var familyIdeas = []string{"Ore miners, now war refugees", "Shopkeepers ruined by a fire", "A family of drowned sailors", "Respectable, and ashamed of you",
	"Servants to a great house", "Smugglers for three generations", "Pious, strict and many", "Gone: you were raised by the streets"}
var pastIdeas = []string{"Labor: dock hand, fired for theft", "Military: deserter after the last war", "Academic: expelled for forbidden study",
	"Trade: apprentice clockmaker", "Law: a constable who took one bribe too many", "Noble: a disinherited second son", "Underworld: a pickpocket since you could walk"}
var purveyorIdeas = []string{"Madame Orrery's card room, Old Market", "The Silent Chapel, Gallows Hill", "Fennick's smoke den, the Narrows",
	"The Velvet Room, Silkhaven", "The fighting pits under Ironworks", "A widow you send money to, Saltreach", "The rooftop shrine above Lantern Row"}

func (w *walker) character(c *Character) {
	r := w.r
	var pb *Archetype
	w.step("playbook", func() *dnd.Prompt {
		p := &dnd.Prompt{Title: "Playbook", Question: "What kind of scoundrel are you?", Kind: "select", Min: 1, Max: 1, AllowRandom: true,
			Help: "Your playbook gives you three action dots, seven special abilities to grow into, and how you earn xp. Any scoundrel can fight, sneak or talk; the playbook is what you are known for."}
		for _, a := range r.Archetypes {
			names := []string{}
			for _, id := range a.Abilities {
				if ab := r.Ability(id); ab != nil {
					names = append(names, ab.Name)
				}
			}
			dots := []string{}
			for _, ac := range Actions {
				if a.Actions[ac] > 0 {
					dots = append(dots, fmt.Sprintf("%s %d", ActionNames[ac], a.Actions[ac]))
				}
			}
			p.Options = append(p.Options, dnd.Option{Id: a.Id, Name: a.Name, Summary: a.Summary,
				Detail: "Starts with " + strings.Join(dots, ", ") + ". XP: " + a.Xp + "\nAbilities: " + strings.Join(names, ", ")})
		}
		return p
	}, func(a dnd.Answer) error {
		pb = r.Archetype(one(a))
		if pb == nil {
			return fmt.Errorf("no playbook called %q", one(a))
		}
		c.Playbook = pb.Id
		return nil
	})
	if pb == nil {
		return
	}
	if c.Name == "" {
		w.step("name", func() *dnd.Prompt {
			return &dnd.Prompt{Title: "Name", Question: "What is your scoundrel called?", Kind: "text", AllowRandom: true,
				Help: "A name, and later an alias the underworld knows you by."}
		}, func(a dnd.Answer) error {
			c.Name = one(a)
			if c.Name == "" {
				c.Name = RandomName(w.rng, r)
			}
			return nil
		})
	}
	w.step("heritage", func() *dnd.Prompt {
		return &dnd.Prompt{Title: "Heritage", Question: "Where is your family from?", Kind: "select", Min: 1, Max: 1, AllowRandom: true, AllowCustom: true,
			Help: "Write your own if none fits: the city is the table's.", Options: entryOptions(r.Lists.Heritages)}
	}, func(a dnd.Answer) error {
		if one(a) == "" {
			return fmt.Errorf("choose a heritage")
		}
		c.Heritage = entryName(r.Lists.Heritages, one(a))
		return nil
	})
	w.step("background", func() *dnd.Prompt {
		return &dnd.Prompt{Title: "Background", Question: "What did you do before the crew?", Kind: "select", Min: 1, Max: 1, AllowRandom: true, AllowCustom: true,
			Options: entryOptions(r.Lists.Backgrounds)}
	}, func(a dnd.Answer) error {
		if one(a) == "" {
			return fmt.Errorf("choose a background")
		}
		c.Background = entryName(r.Lists.Backgrounds, one(a))
		return nil
	})
	w.step("story", func() *dnd.Prompt {
		opts := func(l []string) []dnd.Option {
			out := []dnd.Option{}
			for _, x := range l {
				out = append(out, dnd.Option{Id: x, Name: x})
			}
			return out
		}
		return &dnd.Prompt{Title: "Details", Question: "A line about your family, and one about your past.", Kind: "fields", AllowRandom: true, AllowSkip: true,
			Fields: []dnd.Field{
				{Id: "family", Name: "Family life", Hint: "Ore miners, now war refugees", Options: opts(familyIdeas), AllowCustom: true},
				{Id: "past", Name: "Before the crew", Hint: "Labor: hunter, mutineer", Options: opts(pastIdeas), AllowCustom: true},
			}}
	}, func(a dnd.Answer) error {
		if len(a.Values) > 0 {
			c.HeritageNote = strings.TrimSpace(a.Values[0])
		}
		if len(a.Values) > 1 {
			c.BackgroundNote = strings.TrimSpace(a.Values[1])
		}
		return nil
	})
	for ac, n := range pb.Actions {
		c.Actions[ac] = n
	}
	w.step("actions", func() *dnd.Prompt {
		p := &dnd.Prompt{Title: "Action dots", Question: "Add four action dots.", Kind: "points", Min: 4, Max: 4, AllowRandom: true,
			Help: "Your playbook placed three. Put one where your heritage shows, one where your background does, and two anywhere; no action above 2 to begin with. An attribute's rating is how many of its four actions have a dot."}
		for _, ac := range Actions {
			b := pb.Actions[ac]
			p.Fields = append(p.Fields, dnd.Field{Id: ac, Name: ActionNames[ac], Hint: ActionNames[AttrOf(ac)], Bonus: b, Max: max(StartRating-b, 0)})
		}
		return p
	}, func(a dnd.Answer) error {
		nums := numbersOf(a)
		total := 0
		for _, ac := range Actions {
			n := nums[ac]
			if n < 0 || pb.Actions[ac]+n > StartRating {
				return fmt.Errorf("%s would be %d: no action above %d to begin with", ActionNames[ac], pb.Actions[ac]+n, StartRating)
			}
			total += n
		}
		for k := range nums {
			if AttrOf(k) == "" {
				return fmt.Errorf("no action called %q", k)
			}
		}
		if total != 4 {
			return fmt.Errorf("add four dots (%d added)", total)
		}
		for _, ac := range Actions {
			c.Actions[ac] = pb.Actions[ac] + nums[ac]
		}
		return nil
	})
	w.step("ability", func() *dnd.Prompt {
		p := &dnd.Prompt{Title: "Special ability", Question: "Choose your first special ability.", Kind: "select", Min: 1, Max: 1, AllowRandom: true,
			Help: "If you can't decide, take the first: it is a good default.", Defaults: []string{}}
		for i, id := range pb.Abilities {
			if ab := r.Ability(id); ab != nil {
				p.Options = append(p.Options, dnd.Option{Id: ab.Id, Name: ab.Name, Summary: ab.Text, Detail: ab.Detail, Recommended: i == 0})
			}
		}
		return p
	}, func(a dnd.Answer) error {
		ab := r.Ability(one(a))
		if ab == nil {
			return fmt.Errorf("no special ability called %q", one(a))
		}
		c.Abilities = []string{ab.Name}
		return nil
	})
	people := func(skip string) []dnd.Option {
		out := []dnd.Option{}
		for _, f := range pb.Friends {
			name, what, _ := strings.Cut(f, ", ")
			if name == skip {
				continue
			}
			out = append(out, dnd.Option{Id: name, Name: name, Summary: what})
		}
		return out
	}
	w.step("friend", func() *dnd.Prompt {
		return &dnd.Prompt{Title: "Close friend", Question: "Who is your close friend, ally, lover or family?", Kind: "select", Min: 1, Max: 1,
			AllowRandom: true, AllowCustom: true, Options: people("")}
	}, func(a dnd.Answer) error {
		c.Friend = one(a)
		return nil
	})
	w.step("rival", func() *dnd.Prompt {
		return &dnd.Prompt{Title: "Rival", Question: "And who is your rival or enemy?", Kind: "select", Min: 1, Max: 1,
			AllowRandom: true, AllowCustom: true, Options: people(c.Friend)}
	}, func(a dnd.Answer) error {
		if one(a) == c.Friend {
			return fmt.Errorf("your rival can't also be your friend")
		}
		c.Rival = one(a)
		return nil
	})
	w.step("vice", func() *dnd.Prompt {
		return &dnd.Prompt{Title: "Vice", Question: "What is your vice?", Kind: "select", Min: 1, Max: 1, AllowRandom: true,
			Help: "You indulge it in downtime to clear stress.", Options: entryOptions(r.Lists.Vices)}
	}, func(a dnd.Answer) error {
		v := entry(r.Lists.Vices, one(a))
		if v == nil {
			return fmt.Errorf("no vice called %q", one(a))
		}
		c.Vice = v.Name
		return nil
	})
	w.step("look", func() *dnd.Prompt {
		looks := []dnd.Option{}
		for _, l := range r.Lists.Looks {
			looks = append(looks, dnd.Option{Id: l, Name: l})
		}
		aliases := []dnd.Option{}
		for _, l := range r.Lists.Names.Aliases {
			aliases = append(aliases, dnd.Option{Id: l, Name: l})
		}
		pv := []dnd.Option{}
		for _, l := range purveyorIdeas {
			pv = append(pv, dnd.Option{Id: l, Name: l})
		}
		return &dnd.Prompt{Title: "Look", Question: "Your alias, your look, and where you take your vice.", Kind: "fields", AllowRandom: true, AllowSkip: true,
			Fields: []dnd.Field{
				{Id: "alias", Name: "Alias", Hint: "What the underworld calls you", Options: aliases, AllowCustom: true},
				{Id: "look", Name: "Look", Hint: "A few words: lean, scarred, long scarf", Options: looks, AllowCustom: true},
				{Id: "purveyor", Name: "Vice purveyor", Hint: "Who and where", Options: pv, AllowCustom: true},
			}}
	}, func(a dnd.Answer) error {
		get := func(i int) string {
			if i < len(a.Values) {
				return strings.TrimSpace(a.Values[i])
			}
			return ""
		}
		c.Alias, c.Look, c.Purveyor = get(0), get(1), get(2)
		return nil
	})
}

func (w *walker) crew(c *Crew) {
	r := w.r
	var k *CrewKind
	w.step("crew", func() *dnd.Prompt {
		p := &dnd.Prompt{Title: "Kind of crew", Question: "What does your crew do?", Kind: "select", Min: 1, Max: 1, AllowRandom: true,
			Help: "The kind of crew decides the scores you favour, how the crew earns xp and its special abilities. You begin at Tier 0, strong hold, 0 rep and 2 coin."}
		for _, x := range r.CrewKinds {
			p.Options = append(p.Options, dnd.Option{Id: x.Id, Name: x.Name, Summary: x.Summary,
				Detail: "Operations: " + strings.Join(x.Operations, ", ") + ".\nXP: " + x.Xp})
		}
		return p
	}, func(a dnd.Answer) error {
		k = r.CrewKind(one(a))
		if k == nil {
			return fmt.Errorf("no kind of crew called %q", one(a))
		}
		c.Kind = k.Id
		return nil
	})
	if k == nil {
		return
	}
	if c.Name == "" {
		w.step("name", func() *dnd.Prompt {
			return &dnd.Prompt{Title: "Name", Question: "What is the crew called?", Kind: "text", AllowRandom: true}
		}, func(a dnd.Answer) error {
			c.Name = one(a)
			if c.Name == "" {
				c.Name = RandomCrewName(w.rng, r)
			}
			return nil
		})
	}
	w.step("reputation", func() *dnd.Prompt {
		p := &dnd.Prompt{Title: "Reputation", Question: "How does the underworld see you?", Kind: "select", Min: 1, Max: 1, AllowRandom: true, AllowCustom: true,
			Help: "You earn crew xp when you bolster it."}
		for _, x := range r.Lists.Reputations {
			p.Options = append(p.Options, dnd.Option{Id: x, Name: x})
		}
		return p
	}, func(a dnd.Answer) error {
		c.Reputation = one(a)
		return nil
	})
	w.step("lair", func() *dnd.Prompt {
		ds := []dnd.Option{}
		for _, d := range r.Lists.Districts {
			ds = append(ds, dnd.Option{Id: d, Name: d})
		}
		lairs := []dnd.Option{}
		for _, l := range []string{"A flooded cellar under a chandler's", "The loft of a shut-down mill", "A barge moored by the locks", "The back rooms of a failing theatre",
			"A crypt beneath a deconsecrated chapel", "Rooms above a noisy tavern", "An abandoned lamplighters' station"} {
			lairs = append(lairs, dnd.Option{Id: l, Name: l})
		}
		return &dnd.Prompt{Title: "Lair and hunting grounds", Question: "Where is your lair, and where do you work?", Kind: "fields", AllowRandom: true,
			Help: "At Tier 0 the lair is modest or abandoned. The hunting grounds are three or four blocks that someone stronger already claims.",
			Fields: []dnd.Field{
				{Id: "lair", Name: "Lair", Options: lairs, AllowCustom: true},
				{Id: "grounds", Name: "Hunting grounds", Options: ds, AllowCustom: true},
			}}
	}, func(a dnd.Answer) error {
		if len(a.Values) > 0 {
			c.Lair = strings.TrimSpace(a.Values[0])
		}
		if len(a.Values) > 1 {
			c.HuntingGrounds = strings.TrimSpace(a.Values[1])
		}
		return nil
	})
	w.step("operation", func() *dnd.Prompt {
		p := &dnd.Prompt{Title: "Favoured operation", Question: "Which operation are your hunting grounds good for?", Kind: "select", Min: 1, Max: 1, AllowRandom: true,
			Help: "Preparing one there gives +1d to gather information and a free downtime activity toward it."}
		for _, o := range k.Operations {
			p.Options = append(p.Options, dnd.Option{Id: o, Name: o})
		}
		return p
	}, func(a dnd.Answer) error {
		c.Operation = one(a)
		return nil
	})
	w.step("crewability", func() *dnd.Prompt {
		p := &dnd.Prompt{Title: "Crew ability", Question: "Choose the crew's first special ability.", Kind: "select", Min: 1, Max: 1, AllowRandom: true,
			Help: "If you can't decide, the first is a good default."}
		for i, id := range k.Abilities {
			if ab := r.CrewAbility(id); ab != nil {
				p.Options = append(p.Options, dnd.Option{Id: ab.Id, Name: ab.Name, Summary: ab.Text, Detail: ab.Detail, Recommended: i == 0})
			}
		}
		return p
	}, func(a dnd.Answer) error {
		ab := r.CrewAbility(one(a))
		if ab == nil {
			return fmt.Errorf("no crew ability called %q", one(a))
		}
		c.Abilities = []string{ab.Name}
		return nil
	})
	for _, u := range k.Upgrades {
		c.Upgrades[u] = max(c.Upgrades[u], 1)
	}
	w.step("upgrades", func() *dnd.Prompt {
		p := &dnd.Prompt{Title: "Upgrades", Question: "Choose two more upgrades.", Kind: "multiselect", Min: 2, Max: 2, AllowRandom: true,
			Help: "Your crew has two already. An upgrade that costs more boxes than you have is only partly marked: finish it later."}
		for _, u := range r.Upgrades {
			if contains(k.Upgrades, u.Id) || u.Boxes > 2 {
				continue
			}
			o := dnd.Option{Id: u.Id, Name: u.Name, Summary: u.Text}
			if u.Boxes > 1 {
				o.Tags = []string{fmt.Sprintf("%d boxes", u.Boxes)}
			}
			p.Options = append(p.Options, o)
		}
		return p
	}, func(a dnd.Answer) error {
		vals := cleanList(a.Values)
		if len(vals) != 2 {
			return fmt.Errorf("choose two upgrades (%d chosen)", len(vals))
		}
		for _, v := range vals {
			u := r.Upgrade(v)
			if u == nil {
				return fmt.Errorf("no upgrade called %q", v)
			}
			c.Upgrades[u.Id]++
		}
		return nil
	})
	w.step("contact", func() *dnd.Prompt {
		p := &dnd.Prompt{Title: "Contact", Question: "Who is the crew's favourite contact?", Kind: "select", Min: 1, Max: 1, AllowRandom: true, AllowCustom: true,
			Help: "A close friend, long-time ally or partner in crime."}
		for _, ct := range k.Contacts {
			name, what, _ := strings.Cut(ct, ", ")
			p.Options = append(p.Options, dnd.Option{Id: name, Name: name, Summary: what})
		}
		return p
	}, func(a dnd.Answer) error {
		c.Contact = one(a)
		return nil
	})
}

// ---- advances -----------------------------------------------------------------

// Advance spends a full xp track: an action dot for an attribute's, a
// special ability for the playbook's.
func Advance(r *Rules, c *Character, answers Answers, auto bool, seed int64, mastery bool) (*Flow, error) {
	if answers == nil {
		answers = Answers{}
	}
	full := []string{}
	for _, t := range append(append([]string{}, Attributes...), "playbook") {
		size := AttrXp
		if t == "playbook" {
			size = PlaybookXp
		}
		if c.Xp[t] >= size {
			full = append(full, t)
		}
	}
	if len(full) == 0 {
		return nil, fmt.Errorf("%s has no full xp track to spend (attributes take %d xp, the playbook %d)", c.Name, AttrXp, PlaybookXp)
	}
	if seed == 0 {
		seed = 1
	}
	top := MaxRating
	if mastery {
		top = 4
	}
	before := Compute(c, r)
	w := &walker{r: r, answers: copyAnswers(answers), auto: auto, rng: rand.New(rand.NewSource(seed))}
	track := ""
	w.step("track", func() *dnd.Prompt {
		p := &dnd.Prompt{Title: "Advance", Question: "Which full xp track do you spend?", Kind: "select", Min: 1, Max: 1, AllowRandom: true}
		for _, t := range full {
			sum := "A new special ability."
			if t != "playbook" {
				sum = "A new dot in one of " + strings.Join(names(ActionsOf(t)), ", ") + "."
			}
			p.Options = append(p.Options, dnd.Option{Id: t, Name: ActionNames[t], Summary: sum})
		}
		if len(full) == 1 {
			p.Defaults = full
		}
		return p
	}, func(a dnd.Answer) error {
		t := strings.ToLower(one(a))
		if !contains(full, t) {
			return fmt.Errorf("%s is not a full xp track", one(a))
		}
		track = t
		return nil
	})
	if track != "" && track != "playbook" {
		w.step("dot", func() *dnd.Prompt {
			p := &dnd.Prompt{Title: "New dot", Question: "Which action gains a dot?", Kind: "select", Min: 1, Max: 1, AllowRandom: true,
				Help: fmt.Sprintf("No action above %d (4 once the crew has Mastery).", top)}
			for _, ac := range ActionsOf(track) {
				o := dnd.Option{Id: ac, Name: ActionNames[ac], Summary: fmt.Sprintf("%d to %d", c.Actions[ac], c.Actions[ac]+1)}
				if c.Actions[ac] >= top {
					o.Disabled, o.Reason = true, "already at the most it can be"
				}
				p.Options = append(p.Options, o)
			}
			return p
		}, func(a dnd.Answer) error {
			ac := strings.ToLower(one(a))
			if AttrOf(ac) != track {
				return fmt.Errorf("%s is not a %s action", one(a), ActionNames[track])
			}
			if c.Actions[ac] >= top {
				return fmt.Errorf("%s is already %d", ActionNames[ac], c.Actions[ac])
			}
			c.Actions[ac]++
			return nil
		})
	}
	if track == "playbook" {
		w.step("ability", func() *dnd.Prompt {
			p := &dnd.Prompt{Title: "New ability", Question: "Which special ability do you take?", Kind: "select", Min: 1, Max: 1, AllowRandom: true,
				Help: "Your playbook's are first; one from another playbook is allowed too."}
			own := map[string]bool{}
			if pb := r.Archetype(c.Playbook); pb != nil {
				for _, id := range pb.Abilities {
					own[id] = true
					if ab := r.Ability(id); ab != nil && !c.HasAbility(ab.Name) {
						p.Options = append(p.Options, dnd.Option{Id: ab.Id, Name: ab.Name, Summary: ab.Text, Recommended: true})
					}
				}
			}
			for _, ab := range r.Abilities {
				if !own[ab.Id] && !c.HasAbility(ab.Name) {
					p.Options = append(p.Options, dnd.Option{Id: ab.Id, Name: ab.Name, Summary: ab.Text, Tags: []string{"another playbook"}})
				}
			}
			return p
		}, func(a dnd.Answer) error {
			ab := r.Ability(one(a))
			if ab == nil {
				return fmt.Errorf("no special ability called %q", one(a))
			}
			if c.HasAbility(ab.Name) {
				return fmt.Errorf("%s already has %s", c.Name, ab.Name)
			}
			c.Abilities = append(c.Abilities, ab.Name)
			return nil
		})
	}
	f := &Flow{Character: c, Next: w.next, Asked: w.asked, Done: w.next == nil}
	if f.Done {
		c.Xp[track] = 0
		c.Advances++
		after := Compute(c, r)
		f.Gained = gainedChar(before, after, track)
	}
	return f, nil
}

func names(ids []string) []string {
	out := []string{}
	for _, id := range ids {
		out = append(out, ActionNames[id])
	}
	return out
}

func gainedChar(a, b *Sheet, track string) []string {
	out := []string{"Spent the " + ActionNames[track] + " xp track"}
	for i, at := range b.Attributes {
		for j, ac := range at.Actions {
			if ac.Dots != a.Attributes[i].Actions[j].Dots {
				out = append(out, fmt.Sprintf("%s %d to %d", ac.Name, a.Attributes[i].Actions[j].Dots, ac.Dots))
			}
		}
		if at.Rating != a.Attributes[i].Rating {
			out = append(out, fmt.Sprintf("%s %d to %d", at.Name, a.Attributes[i].Rating, at.Rating))
		}
	}
	had := map[string]bool{}
	for _, ab := range a.Abilities {
		if ab.Have {
			had[ab.Id] = true
		}
	}
	for _, ab := range b.Abilities {
		if ab.Have && !had[ab.Id] {
			out = append(out, "Special ability: "+ab.Name)
		}
	}
	return out
}

// AdvanceCrew spends a full crew xp track: a crew ability, or two upgrade
// boxes. Every member's stash grows by Tier+2 (the server writes that).
func AdvanceCrew(r *Rules, c *Crew, answers Answers, auto bool, seed int64) (*Flow, error) {
	if c.Xp < CrewXp {
		return nil, fmt.Errorf("%s has %d of %d crew xp: not yet", c.Name, c.Xp, CrewXp)
	}
	if answers == nil {
		answers = Answers{}
	}
	if seed == 0 {
		seed = 1
	}
	if c.Upgrades == nil {
		c.Upgrades = map[string]int{}
	}
	w := &walker{r: r, answers: copyAnswers(answers), auto: auto, rng: rand.New(rand.NewSource(seed))}
	what := ""
	gained := []string{"Spent the crew xp track"}
	w.step("advance", func() *dnd.Prompt {
		return &dnd.Prompt{Title: "Crew advance", Question: "A new crew ability, or two upgrade boxes?", Kind: "select", Min: 1, Max: 1, AllowRandom: true,
			Options: []dnd.Option{{Id: "ability", Name: "A special ability"}, {Id: "upgrades", Name: "Two upgrade boxes"}}}
	}, func(a dnd.Answer) error {
		what = one(a)
		if what != "ability" && what != "upgrades" {
			return fmt.Errorf("choose ability or upgrades")
		}
		return nil
	})
	k := r.CrewKind(c.Kind)
	if what == "ability" {
		w.step("crewability", func() *dnd.Prompt {
			p := &dnd.Prompt{Title: "Crew ability", Question: "Which crew ability?", Kind: "select", Min: 1, Max: 1, AllowRandom: true}
			own := map[string]bool{}
			if k != nil {
				for _, id := range k.Abilities {
					own[id] = true
					if ab := r.CrewAbility(id); ab != nil && !has(c.Abilities, ab.Name) {
						p.Options = append(p.Options, dnd.Option{Id: ab.Id, Name: ab.Name, Summary: ab.Text, Recommended: true})
					}
				}
			}
			for _, ab := range r.CrewAbilities {
				if !own[ab.Id] && !has(c.Abilities, ab.Name) {
					p.Options = append(p.Options, dnd.Option{Id: ab.Id, Name: ab.Name, Summary: ab.Text, Tags: []string{"another crew"}})
				}
			}
			return p
		}, func(a dnd.Answer) error {
			ab := r.CrewAbility(one(a))
			if ab == nil || has(c.Abilities, ab.Name) {
				return fmt.Errorf("choose a crew ability the crew does not have")
			}
			c.Abilities = append(c.Abilities, ab.Name)
			gained = append(gained, "Crew ability: "+ab.Name)
			return nil
		})
	}
	if what == "upgrades" {
		w.step("upgrades", func() *dnd.Prompt {
			p := &dnd.Prompt{Title: "Upgrades", Question: "Mark two upgrade boxes.", Kind: "multiselect", Min: 1, Max: 2, AllowRandom: true,
				Help: "Choosing one upgrade alone puts both boxes into it."}
			for _, u := range r.Upgrades {
				total := u.Boxes * max(u.Levels, 1)
				if c.Upgrades[u.Id] >= total {
					continue
				}
				p.Options = append(p.Options, dnd.Option{Id: u.Id, Name: u.Name, Summary: u.Text,
					Tags: []string{fmt.Sprintf("%d of %d", c.Upgrades[u.Id], total)}})
			}
			return p
		}, func(a dnd.Answer) error {
			vals := cleanList(a.Values)
			if len(vals) == 0 || len(vals) > 2 {
				return fmt.Errorf("choose one or two upgrades")
			}
			boxes := 2 / len(vals)
			for _, v := range vals {
				u := r.Upgrade(v)
				if u == nil {
					return fmt.Errorf("no upgrade called %q", v)
				}
				c.Upgrades[u.Id] = min(c.Upgrades[u.Id]+boxes, u.Boxes*max(u.Levels, 1))
				gained = append(gained, fmt.Sprintf("%s: %d boxes", u.Name, c.Upgrades[u.Id]))
			}
			return nil
		})
	}
	f := &Flow{Crew: c, Next: w.next, Asked: w.asked, Done: w.next == nil}
	if f.Done {
		c.Xp = 0
		f.Gained = append(gained, fmt.Sprintf("Each scoundrel's stash grows by %d (Tier + 2)", c.Tier+2))
	}
	return f, nil
}
