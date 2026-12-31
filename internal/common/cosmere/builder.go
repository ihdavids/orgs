package cosmere

import (
	"fmt"
	"math/rand"
	"regexp"
	"sort"
	"strings"

	"github.com/ihdavids/orgs/internal/common/dnd"
)

// The builder and the level-up are one walk over the questions a character
// needs answered, replayed from the start on every answer (as Daggerheart's
// and Pathfinder's are): a step whose answer is known is applied, the first
// one that is not is the next question. The questions are dnd.Prompts, so
// `orgs rpg new -game cosmere` and worg's builder draw them with the code
// every game shares. Attribute points and skill ranks are "points" prompts:
// fields with bounds and a number of points to spend in all (Max).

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
	Name    string `json:"name"`
	Player  string `json:"player"`
	Setting string `json:"setting"`
	Level   int    `json:"level"`
	Random  bool   `json:"random"`
	Seed    int64  `json:"seed"`
}

// MaxLevel is as high as the builder goes; past 20 every level is the same.
const MaxLevel = 30

type walker struct {
	r       *Rules
	c       *Character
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
	p.Game = "cosmere"
	w.asked = append(w.asked, id)
	a, ok := w.answers[id]
	if !ok && w.auto && !p.AllowRandom && p.AllowSkip {
		// Nothing to pick from (a talent the free rules don't print): leave it.
		a, ok = dnd.Answer{Skip: true}, true
		w.answers[id] = a
	} else if !ok && w.auto {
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

// pick answers a prompt the way a quick build would: its defaults, else the
// recommended options, else random ones.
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

// Build walks character creation as far as the answers go, then each level
// up to the one asked for.
func Build(r *Rules, req BuildRequest, answers Answers) *Flow {
	if answers == nil {
		answers = Answers{}
	}
	seed := req.Seed
	if seed == 0 {
		seed = 1
	}
	c := &Character{Name: strings.TrimSpace(req.Name), Player: req.Player, Level: 1, Attrs: map[string]int{}}
	switch strings.ToLower(req.Setting) {
	case Stormlight, Mistborn:
		c.Setting = strings.ToLower(req.Setting)
	}
	w := &walker{r: r, c: c, answers: answers, auto: req.Random, rng: rand.New(rand.NewSource(seed))}
	target := min(max(req.Level, 1), MaxLevel)
	w.creation()
	for lv := 2; lv <= target && w.next == nil; lv++ {
		c.Level = lv
		w.levelUp(lv)
	}
	f := &Flow{Character: c, Next: w.next, Asked: w.asked, Done: w.next == nil}
	if c.Id == "" && c.Name != "" {
		c.Id = fmt.Sprintf("%s-%06x", strings.ReplaceAll(Slug(c.Name), "_", "-"), uint32(seed)&0xffffff)
	}
	return f
}

// LevelUp takes a written character up some levels.
func LevelUp(r *Rules, c *Character, levels int, answers Answers, auto bool, seed int64) *Flow {
	if answers == nil {
		answers = Answers{}
	}
	if seed == 0 {
		seed = 1
	}
	before := Compute(c, r)
	w := &walker{r: r, c: c, answers: answers, auto: auto, rng: rand.New(rand.NewSource(seed))}
	from := c.Level
	for lv := from + 1; lv <= min(from+max(levels, 1), MaxLevel) && w.next == nil; lv++ {
		c.Level = lv
		w.levelUp(lv)
	}
	f := &Flow{Character: c, Next: w.next, Asked: w.asked, Done: w.next == nil}
	if f.Done {
		after := Compute(c, r)
		f.Gained = gained(before, after)
	}
	return f
}

func gained(a, b *Sheet) []string {
	out := []string{fmt.Sprintf("Level %d to %d", a.Level, b.Level)}
	if b.Health.Max != a.Health.Max {
		out = append(out, fmt.Sprintf("Health %d to %d", a.Health.Max, b.Health.Max))
	}
	if b.Tier != a.Tier {
		out = append(out, fmt.Sprintf("Tier %d to %d", a.Tier, b.Tier))
	}
	for _, at := range Attrs {
		if a.Attrs[at] != b.Attrs[at] {
			out = append(out, fmt.Sprintf("%s %d to %d", AttrNames[at], a.Attrs[at], b.Attrs[at]))
		}
	}
	for _, d := range Defenses {
		if a.Defenses[d.Id] != b.Defenses[d.Id] {
			out = append(out, fmt.Sprintf("%s defense %d to %d", d.Name, a.Defenses[d.Id], b.Defenses[d.Id]))
		}
	}
	if b.Focus.Max != a.Focus.Max {
		out = append(out, fmt.Sprintf("Focus %d to %d", a.Focus.Max, b.Focus.Max))
	}
	have := map[string]bool{}
	for _, t := range a.Talents {
		have[t.Id] = true
	}
	for _, t := range b.Talents {
		if !have[t.Id] {
			out = append(out, "Talent: "+t.Name)
		}
	}
	ranks := map[string]int{}
	for _, s := range a.Skills {
		ranks[s.Id] = s.Rank
	}
	for _, s := range b.Skills {
		if s.Rank != ranks[s.Id] {
			out = append(out, fmt.Sprintf("%s rank %d to %d", s.Name, ranks[s.Id], s.Rank))
		}
	}
	return out
}

// climb is the level's choices, made if missing.
func (w *walker) climb(lv int) *Climb {
	for i := range w.c.Levels {
		if w.c.Levels[i].Level == lv {
			return &w.c.Levels[i]
		}
	}
	w.c.Levels = append(w.c.Levels, Climb{Level: lv})
	return &w.c.Levels[len(w.c.Levels)-1]
}

// ---- creation ---------------------------------------------------------------

func (w *walker) creation() {
	r, c := w.r, w.c
	if c.Setting == "" {
		w.step("setting", func() *dnd.Prompt {
			return &dnd.Prompt{Title: "Setting", Question: "Which world is the story set in?", Kind: "select", Min: 1, Max: 1,
				Help: "Both settings use the same rules; they differ in peoples, gear, money and the magic a character can learn.",
				Options: []dnd.Option{
					{Id: Stormlight, Name: "Stormlight", Summary: "Roshar: highstorms, spren, the Knights Radiant and their surges. Money in marks.", Recommended: true},
					{Id: Mistborn, Name: "Mistborn", Summary: "Scadrial: the Final Empire, the mists, Mistings who burn metals. Money in boxings."},
				}}
		}, func(a dnd.Answer) error {
			v := strings.ToLower(one(a))
			if v != Stormlight && v != Mistborn {
				return fmt.Errorf("choose stormlight or mistborn")
			}
			c.Setting = v
			return nil
		})
	}
	if c.Setting == "" {
		return
	}
	// Begin from a pregenerated character, or from nothing.
	pre := ""
	w.step("start", func() *dnd.Prompt {
		list := []*Pregen{}
		for _, pg := range r.Pregens {
			if pg.Setting == c.Setting && pg.Level <= 1 && len(pg.Attrs) == len(Attrs) {
				list = append(list, pg)
			}
		}
		if len(list) == 0 || w.auto {
			return nil
		}
		p := &dnd.Prompt{Title: "Start", Question: "Build a new character, or play one of the adventure's?", Kind: "select", Min: 1, Max: 1,
			Help:     "The pregenerated characters come from the free adventures. You can rename one and change anything on its sheet later.",
			Defaults: []string{"new"}}
		p.Options = append(p.Options, dnd.Option{Id: "new", Name: "A new character", Summary: "Every choice is yours.", Recommended: true})
		for _, pg := range list {
			ps := []string{}
			for _, id := range pg.Paths {
				if pa := r.Path(id); pa != nil {
					ps = append(ps, pa.Name)
				}
			}
			p.Options = append(p.Options, dnd.Option{Id: pg.Id, Name: pg.Name, Summary: strings.Join(ps, " / ") + ". " + pg.Purpose,
				Detail: strings.TrimSpace(pg.Background + "\nObstacle: " + pg.Obstacle), Tags: ps})
		}
		return p
	}, func(a dnd.Answer) error {
		pre = one(a)
		return nil
	})
	if pre != "" && pre != "new" {
		for _, pg := range r.Pregens {
			if pg.Id == pre {
				name := c.Name
				*c = *FromPregen(pg, r)
				if name != "" {
					c.Name = name
				}
				return
			}
		}
	}
	if c.Name == "" {
		w.step("name", func() *dnd.Prompt {
			return &dnd.Prompt{Title: "Name", Question: "What is your character called?", Kind: "text", AllowRandom: true,
				Help: "You can change it later on the sheet."}
		}, func(a dnd.Answer) error {
			n := one(a)
			if n == "" {
				n = RandomName(w.rng, c.Setting, c.Ancestry)
			}
			c.Name = n
			return nil
		})
	}

	// Ancestry.
	w.step("ancestry", func() *dnd.Prompt {
		list := r.AncestriesFor(c.Setting)
		if len(list) == 0 {
			return nil
		}
		p := &dnd.Prompt{Title: "Ancestry", Question: "Who are your people?", Kind: "select", Min: 1, Max: 1, AllowRandom: true,
			Help: "Your ancestry gives you a bonus talent now and at levels 6, 11, 16 and 21."}
		for _, a := range list {
			// Humans are the ones the free rules spell out, so a quick build
			// picks them in Mistborn.
			p.Options = append(p.Options, dnd.Option{Id: a.Id, Name: a.Name, Summary: a.Summary, Detail: a.Bonus,
				Recommended: c.Setting == Mistborn && a.Id == "human"})
		}
		if len(list) == 1 {
			p.Defaults = []string{list[0].Id}
		}
		return p
	}, func(a dnd.Answer) error {
		an := r.Ancestry(one(a), c.Setting)
		if an == nil {
			return fmt.Errorf("no ancestry called %q", one(a))
		}
		c.Ancestry = an.Id
		return nil
	})
	if c.Ancestry == "" && len(r.AncestriesFor(c.Setting)) == 0 {
		c.Ancestry = "human"
	}

	// Culture: two cultural expertises.
	w.step("culture", func() *dnd.Prompt {
		p := &dnd.Prompt{Title: "Culture", Question: "Choose two cultural expertises.", Kind: "multiselect", Min: 2, Max: 2,
			AllowRandom: true, AllowCustom: true,
			Help: "Where you were raised and whose ways you know: their languages and customs. Write your own if yours is not listed."}
		for _, x := range r.CulturesFor(c.Setting) {
			p.Options = append(p.Options, dnd.Option{Id: x.Id, Name: x.Name, Summary: x.Summary})
		}
		return p
	}, func(a dnd.Answer) error {
		vals := cleanList(a.Values)
		if len(vals) != 2 {
			return fmt.Errorf("choose two cultures (%d chosen)", len(vals))
		}
		c.Expertises = []string{}
		for _, v := range vals {
			c.Expertises = append(c.Expertises, expertiseName(r, v))
		}
		return nil
	})

	// The starting path, its key talent and its free skill rank.
	l1 := w.climb(1)
	w.step("path", func() *dnd.Prompt {
		p := &dnd.Prompt{Title: "Starting path", Question: "Choose your starting path.", Kind: "select", Min: 1, Max: 1, AllowRandom: true,
			Help: "Your path is your calling. You gain its key talent and a rank in one of its skills; later levels may take talents from any path."}
		for _, pa := range r.PathsFor(c.Setting) {
			if pa.Kind != "heroic" && !startable(pa) {
				continue
			}
			o := dnd.Option{Id: pa.Id, Name: pa.Name, Summary: pa.Summary, Tags: []string{pa.Kind}}
			if k := r.Talent(pa.KeyTalent); k != nil {
				o.Detail = "Key talent: " + k.Name + ". " + k.Text
			}
			if len(pa.Skills) > 0 {
				o.Detail = strings.TrimSpace(o.Detail + "\nSkills: " + skillNames(r, pa.Skills))
			}
			p.Options = append(p.Options, o)
		}
		return p
	}, func(a dnd.Answer) error {
		pa := r.Path(one(a))
		if pa == nil {
			return fmt.Errorf("no path called %q", one(a))
		}
		l1.Path, l1.Talent = pa.Id, pa.KeyTalent
		if l1.Talent == "" && len(pa.Talents) > 0 {
			l1.Talent = pa.Talents[0].Id
		}
		return nil
	})
	if l1.Path == "" {
		return
	}
	path := r.Path(l1.Path)
	if path != nil && path.Kind == "metalborn" && c.Setting == Mistborn {
		w.step("metal", func() *dnd.Prompt {
			p := &dnd.Prompt{Title: "Metal", Question: "Which metal can you burn?", Kind: "select", Min: 1, Max: 1, AllowRandom: true,
				Help: "A Misting burns one metal. You begin with the nascent form of its power; a Metalborn goal unlocks the rest."}
			for _, m := range r.Metals {
				p.Options = append(p.Options, dnd.Option{Id: m.Id, Name: m.Name + " (" + m.Misting + ")", Summary: m.Summary})
			}
			return p
		}, func(a dnd.Answer) error {
			m := r.Metal(one(a))
			if m == nil {
				return fmt.Errorf("no metal called %q", one(a))
			}
			c.Power = m.Id
			return nil
		})
	}
	if path != nil && len(path.Skills) > 0 {
		w.step("pathskill", func() *dnd.Prompt {
			if len(path.Skills) == 1 {
				l1.PathSkill = Slug(path.Skills[0])
				return nil
			}
			p := &dnd.Prompt{Title: "Path skill", Question: "Your path's free skill rank goes to…", Kind: "select", Min: 1, Max: 1, AllowRandom: true}
			for _, s := range path.Skills {
				if sk := r.Skill(s); sk != nil {
					p.Options = append(p.Options, dnd.Option{Id: sk.Id, Name: sk.Name, Summary: sk.Summary, Tags: []string{strings.ToUpper(sk.Attr)}})
				}
			}
			return p
		}, func(a dnd.Answer) error {
			if sk := r.Skill(one(a)); sk != nil && contains(slugs(path.Skills), sk.Id) {
				l1.PathSkill = sk.Id
				return nil
			}
			return fmt.Errorf("choose one of %s", skillNames(r, path.Skills))
		})
	}

	// Attributes: twelve points, none above three.
	w.step("attributes", func() *dnd.Prompt {
		p := &dnd.Prompt{Title: "Attributes", Question: "Spend 12 points on your six attributes.", Kind: "points", Min: 12, Max: 12,
			AllowRandom: true,
			Help: "No attribute above 3 to begin with. Defenses are 10 + the two attributes of a kind; Strength gives health, Willpower focus and the recovery die, Speed movement, Awareness the senses range, Intellect expertises."}
		sug := w.suggestAttrs(path)
		for _, a := range Attrs {
			p.Fields = append(p.Fields, dnd.Field{Id: a, Name: AttrNames[a], Min: 0, Max: 3, Value: sug[a], Hint: attrHint(a)})
		}
		return p
	}, func(a dnd.Answer) error {
		a.Numbers = numbersOf(a)
		total := 0
		for _, at := range Attrs {
			n := a.Numbers[at]
			if n < 0 || n > 3 {
				return fmt.Errorf("%s must be 0 to 3", AttrNames[at])
			}
			total += n
		}
		if total != 12 {
			return fmt.Errorf("spend exactly 12 points (%d spent)", total)
		}
		c.Attrs = map[string]int{}
		for _, at := range Attrs {
			c.Attrs[at] = a.Numbers[at]
		}
		return nil
	})

	// Skills: four ranks, none past two.
	w.skillStep(1, 4, 2)

	// The ancestry's bonus talent.
	w.bonusStep(1)

	// Expertises: as many as Intellect.
	w.step("expertises", func() *dnd.Prompt {
		n := c.AttrsAt()["int"]
		if n <= 0 {
			return nil
		}
		p := &dnd.Prompt{Title: "Expertises", Question: fmt.Sprintf("Choose %d expertise%s.", n, plural(n)), Kind: "multiselect",
			Min: n, Max: n, AllowRandom: true, AllowCustom: true,
			Help: "One for each point of Intellect: things you know well - another culture, a craft, a weapon or armor (which unlocks its expert traits), a field of study."}
		for _, x := range r.ExpertisesFor(c.Setting) {
			if containsFold(c.Expertises, x.Name) {
				continue
			}
			o := dnd.Option{Id: x.Id, Name: x.Name, Summary: x.Summary, Tags: []string{x.Kind}}
			p.Options = append(p.Options, o)
		}
		return p
	}, func(a dnd.Answer) error {
		n := c.AttrsAt()["int"]
		vals := cleanList(a.Values)
		if len(vals) != n {
			return fmt.Errorf("choose %d (%d chosen)", n, len(vals))
		}
		for _, v := range vals {
			c.Expertises = append(c.Expertises, expertiseName(r, v))
		}
		return nil
	})

	// Gear.
	w.step("weapons", func() *dnd.Prompt {
		p := &dnd.Prompt{Title: "Weapons", Question: "Choose up to two weapons to start with.", Kind: "multiselect", Min: 0, Max: 2,
			AllowRandom: true, AllowSkip: true}
		ranks := c.Ranks()
		for _, wp := range r.WeaponsFor(c.Setting) {
			o := dnd.Option{Id: wp.Id, Name: wp.Name, Summary: weaponLine(wp), Tags: wp.Traits}
			if ranks[Slug(wp.Skill)] > 0 {
				o.Recommended = true
			}
			p.Options = append(p.Options, o)
		}
		if len(p.Options) == 0 {
			return nil
		}
		return p
	}, func(a dnd.Answer) error {
		c.Weapons = cleanList(a.Values)
		if len(c.Weapons) > 2 {
			return fmt.Errorf("two weapons at most")
		}
		return nil
	})
	w.step("armor", func() *dnd.Prompt {
		p := &dnd.Prompt{Title: "Armor", Question: "Do you wear armor?", Kind: "select", Min: 1, Max: 1, AllowRandom: true, AllowSkip: true}
		p.Options = append(p.Options, dnd.Option{Id: "none", Name: "None", Summary: "Deflect 0."})
		for _, ar := range r.ArmorFor(c.Setting) {
			p.Options = append(p.Options, dnd.Option{Id: ar.Id, Name: ar.Name,
				Summary: fmt.Sprintf("Deflect %d. %s", ar.Deflect, strings.Join(ar.Traits, ", ")), Recommended: ar.Deflect <= 2})
		}
		if len(p.Options) == 1 {
			return nil
		}
		return p
	}, func(a dnd.Answer) error {
		if v := one(a); v != "none" {
			c.Armor = v
		}
		return nil
	})

	// Story.
	w.step("story", func() *dnd.Prompt {
		return &dnd.Prompt{Title: "Story", Question: "Who is your character, and what do they want?", Kind: "fields", AllowSkip: true, AllowRandom: true,
			Help: "A purpose drives them, an obstacle stands in their way; goals are what advance their story (and earn rewards), connections the people in it.",
			Fields: []dnd.Field{
				{Id: "purpose", Name: "Purpose", Hint: "Why they adventure", Options: suggest(purposes)},
				{Id: "obstacle", Name: "Obstacle", Hint: "What holds them back", Options: suggest(obstacles)},
				{Id: "goal1", Name: "Goal", Hint: "Something to achieve", Options: suggest(goalIdeas)},
				{Id: "goal2", Name: "Goal", Hint: "Another, if you have one"},
				{Id: "connection", Name: "Connection", Hint: "Someone who matters to them", Options: suggest(connectionIdeas)},
			}}
	}, func(a dnd.Answer) error {
		get := func(i int) string {
			if i < len(a.Values) {
				return strings.TrimSpace(a.Values[i])
			}
			return ""
		}
		c.Purpose, c.Obstacle = get(0), get(1)
		c.Goals = cleanList([]string{get(2), get(3)})
		c.Connections = cleanList([]string{get(4)})
		return nil
	})
	if c.Money == 0 {
		c.Money = startingMoney(c.Setting)
	}
}

// startable is a path one may begin in other than a heroic one: the
// Mistborn Misting (a character who has Snapped).
func startable(p *Path) bool {
	return p.Kind == "metalborn"
}

func startingMoney(setting string) float64 {
	if setting == Mistborn {
		return 10
	}
	return 10
}

func (w *walker) suggestAttrs(path *Path) map[string]int {
	want := map[string]int{}
	if path != nil {
		for _, s := range path.Skills {
			if sk := w.r.Skill(s); sk != nil {
				want[sk.Attr] += 2
			}
		}
	}
	order := append([]string{}, Attrs...)
	w.rng.Shuffle(len(order), func(i, j int) { order[i], order[j] = order[j], order[i] })
	sort.SliceStable(order, func(i, j int) bool { return want[order[i]] > want[order[j]] })
	out := map[string]int{}
	left := 12
	for _, a := range order {
		out[a] = 2
		left -= 2
	}
	// two 3s from the favoured, two 1s from the least
	out[order[0]], out[order[1]] = 3, 3
	out[order[4]], out[order[5]] = 1, 1
	_ = left
	return out
}

func attrHint(a string) string {
	return map[string]string{
		"str": "Health, lifting, Athletics, Heavy Weaponry",
		"spd": "Movement, Agility, Light Weaponry, Stealth, Thievery",
		"int": "Expertises, Crafting, Deduction, Lore, Medicine",
		"wil": "Focus, recovery die, Discipline, Intimidation",
		"awa": "Senses range, Insight, Perception, Survival",
		"pre": "Deception, Leadership, Persuasion",
	}[a]
}

// skillStep spends a level's skill ranks.
func (w *walker) skillStep(lv, ranks, cap int) {
	r, c := w.r, w.c
	id := "skills"
	if lv > 1 {
		id = fmt.Sprintf("skills-%d", lv)
	}
	l := w.climb(lv)
	w.step(id, func() *dnd.Prompt {
		have := c.Ranks()
		for _, s := range l.Skills {
			have[s]--
		}
		p := &dnd.Prompt{Title: "Skills", Question: fmt.Sprintf("Spend %d skill rank%s.", ranks, plural(ranks)), Kind: "points",
			Min: ranks, Max: ranks, AllowRandom: true,
			Help: fmt.Sprintf("No skill past %d rank%s at this level. A skill's modifier is its attribute plus its ranks.", cap, plural(cap))}
		pref := map[string]bool{}
		for _, pid := range c.PathIds() {
			if pa := r.Path(pid); pa != nil {
				for _, s := range pa.Skills {
					pref[Slug(s)] = true
				}
			}
		}
		skills := r.CoreSkills()
		for _, pid := range c.PathIds() {
			if pa := r.Path(pid); pa != nil && (pa.Kind == "metalborn" || pa.Kind == "radiant") {
				for _, sk := range r.Skills {
					if sk.Power && (sk.Id == "allomancy" && pa.Kind == "metalborn" || contains(slugs(pa.Surges), sk.Id)) {
						skills = append(skills, sk)
					}
				}
			}
		}
		// A suggestion: the path's skills first, then the character's best
		// attributes'.
		at := c.AttrsAt()
		order := append([]*Skill{}, skills...)
		w.rng.Shuffle(len(order), func(i, j int) { order[i], order[j] = order[j], order[i] })
		sort.SliceStable(order, func(i, j int) bool {
			si, sj := at[order[i].Attr], at[order[j].Attr]
			if pref[order[i].Id] {
				si += 3
			}
			if pref[order[j].Id] {
				sj += 3
			}
			return si > sj
		})
		sug := map[string]int{}
		left := ranks
		for pass := 0; left > 0 && pass < 6; pass++ {
			for _, sk := range order {
				if left == 0 {
					break
				}
				if have[sk.Id]+sug[sk.Id] < cap {
					sug[sk.Id]++
					left--
				}
			}
		}
		for _, sk := range skills {
			room := max(0, cap-have[sk.Id])
			p.Fields = append(p.Fields, dnd.Field{Id: sk.Id, Name: sk.Name, Min: 0, Max: room, Value: sug[sk.Id],
				Bonus: have[sk.Id], Hint: fmt.Sprintf("%s, rank %d", strings.ToUpper(sk.Attr), have[sk.Id])})
		}
		return p
	}, func(a dnd.Answer) error {
		have := c.Ranks()
		for _, s := range l.Skills {
			have[s]--
		}
		a.Numbers = numbersOf(a)
		total := 0
		keys := []string{}
		for k, n := range a.Numbers {
			if n < 0 {
				return fmt.Errorf("no negative ranks")
			}
			if n == 0 {
				continue
			}
			sk := r.Skill(k)
			if sk == nil {
				return fmt.Errorf("no skill called %q", k)
			}
			if have[sk.Id]+n > cap {
				return fmt.Errorf("%s would be rank %d; %d is the most at this level", sk.Name, have[sk.Id]+n, cap)
			}
			total += n
			keys = append(keys, sk.Id)
		}
		if total != ranks {
			return fmt.Errorf("spend exactly %d rank%s (%d spent)", ranks, plural(ranks), total)
		}
		sort.Strings(keys)
		l.Skills = nil
		for _, k := range keys {
			for i := 0; i < a.Numbers[k]; i++ {
				l.Skills = append(l.Skills, k)
			}
		}
		return nil
	})
}

// bonusStep is the ancestry's bonus talent at levels 1, 6, 11, 16 and 21.
func (w *walker) bonusStep(lv int) {
	if !w.r.Row(lv).Ancestry || (lv > 21) {
		return
	}
	l := w.climb(lv)
	id := "bonus"
	if lv > 1 {
		id = fmt.Sprintf("bonus-%d", lv)
	}
	w.step(id, func() *dnd.Prompt {
		an := w.r.Ancestry(w.c.Ancestry, w.c.Setting)
		help := "Your ancestry's bonus talent: any talent whose prerequisites you meet."
		if an != nil && an.Bonus != "" {
			help = an.Name + ": " + an.Bonus
		}
		p := w.talentPrompt(lv, "Ancestry talent", "Choose your ancestry's bonus talent.", help, l.Talent, false)
		return p
	}, func(a dnd.Answer) error {
		t, err := w.takeTalent(one(a), lv, l.Talent)
		if err == nil {
			l.Bonus = t
		}
		return err
	})
}

// levelUp asks one level's choices.
func (w *walker) levelUp(lv int) {
	r, c := w.r, w.c
	row := r.Row(lv)
	l := w.climb(lv)
	if row.Attribute > 0 && lv > 1 {
		w.step(fmt.Sprintf("attr-%d", lv), func() *dnd.Prompt {
			p := &dnd.Prompt{Title: fmt.Sprintf("Level %d", lv), Question: "Raise one attribute by 1.", Kind: "select", Min: 1, Max: 1, AllowRandom: true,
				Help: "Attributes go as high as 5."}
			at := c.AttrsAt()
			if l.Attr != "" {
				at[l.Attr]--
			}
			best := ""
			for _, a := range Attrs {
				o := dnd.Option{Id: a, Name: AttrNames[a], Summary: fmt.Sprintf("%d to %d. %s", at[a], at[a]+1, attrHint(a))}
				if at[a] >= 5 {
					o.Disabled, o.Reason = true, "already 5"
				} else if best == "" || at[a] > at[best] {
					best = a
				}
				p.Options = append(p.Options, o)
			}
			for i := range p.Options {
				if p.Options[i].Id == best {
					p.Options[i].Recommended = true
				}
			}
			return p
		}, func(a dnd.Answer) error {
			v := strings.ToLower(one(a))
			if _, ok := AttrNames[v]; !ok {
				for k, n := range AttrNames {
					if strings.EqualFold(n, v) {
						v = k
					}
				}
			}
			if _, ok := AttrNames[v]; !ok {
				return fmt.Errorf("no attribute %q", one(a))
			}
			at := c.AttrsAt()
			if l.Attr != "" {
				at[l.Attr]--
			}
			if at[v] >= 5 {
				return fmt.Errorf("%s is already 5", AttrNames[v])
			}
			l.Attr = v
			return nil
		})
	}

	// Past 20 a level is a rank or a talent.
	talent, ranks := row.Talents > 0, row.SkillRanks
	if lv > 20 {
		choice := ""
		w.step(fmt.Sprintf("either-%d", lv), func() *dnd.Prompt {
			return &dnd.Prompt{Title: fmt.Sprintf("Level %d", lv), Question: "A skill rank or a talent?", Kind: "select", Min: 1, Max: 1, AllowRandom: true,
				Options: []dnd.Option{{Id: "talent", Name: "A talent", Recommended: true}, {Id: "rank", Name: "A skill rank"}}}
		}, func(a dnd.Answer) error {
			choice = one(a)
			return nil
		})
		talent, ranks = choice != "rank", 0
		if choice == "rank" {
			ranks = 1
		}
		if choice == "" {
			return
		}
	}
	if talent {
		w.step(fmt.Sprintf("talent-%d", lv), func() *dnd.Prompt {
			return w.talentPrompt(lv, fmt.Sprintf("Level %d talent", lv), "Choose a talent.",
				"From a path you walk, or a new path's key talent to start walking it.", l.Bonus, true)
		}, func(a dnd.Answer) error {
			t, err := w.takeTalent(one(a), lv, l.Bonus)
			if err != nil {
				return err
			}
			l.Talent, l.Path = t, ""
			if tt := r.Talent(t); tt != nil && !contains(c.PathIds(), tt.Path) {
				l.Path = tt.Path
			}
			return nil
		})
	}
	w.bonusStep(lv)
	if ranks > 0 {
		w.skillStep(lv, ranks, row.MaxRank)
	}
	// More Intellect, more expertises.
	w.step(fmt.Sprintf("expertises-%d", lv), func() *dnd.Prompt {
		n := 2 + w.c.AttrsAt()["int"] - len(w.c.Expertises)
		if n <= 0 {
			return nil
		}
		p := &dnd.Prompt{Title: "Expertises", Question: fmt.Sprintf("Your Intellect rose: choose %d more expertise%s.", n, plural(n)), Kind: "multiselect",
			Min: n, Max: n, AllowRandom: true, AllowCustom: true}
		for _, x := range w.r.ExpertisesFor(w.c.Setting) {
			if !containsFold(w.c.Expertises, x.Name) {
				p.Options = append(p.Options, dnd.Option{Id: x.Id, Name: x.Name, Summary: x.Summary, Tags: []string{x.Kind}})
			}
		}
		return p
	}, func(a dnd.Answer) error {
		vals := cleanList(a.Values)
		for _, v := range vals {
			w.c.Expertises = append(w.c.Expertises, expertiseName(w.r, v))
		}
		return nil
	})
}

var skillReqRe = regexp.MustCompile(`(?i)^([a-z][a-z ]*?)\s+(\d)\+?$`)
var levelReqRe = regexp.MustCompile(`(?i)^level\s+(\d+)\+?$`)

// unmet says why a character can't take a talent yet, "" when they can.
func (w *walker) unmet(t *Talent, lv int, also string) string {
	c, r := w.c, w.r
	have := c.TalentIds()
	if also != "" {
		have = append(have, also)
	}
	if contains(have, t.Id) {
		return "already taken"
	}
	walks := contains(c.PathIds(), t.Path)
	if p := r.Path(t.Path); p != nil && !walks && !t.Key && p.KeyTalent != "" {
		return "take " + p.Name + "'s key talent first"
	}
	ranks := c.Ranks()
	for _, req := range t.Prereqs {
		for _, part := range strings.Split(req, ",") {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			if m := levelReqRe.FindStringSubmatch(part); m != nil {
				if lv < atoi(m[1]) {
					return part
				}
				continue
			}
			if m := skillReqRe.FindStringSubmatch(part); m != nil {
				if sk := r.Skill(m[1]); sk != nil {
					if ranks[sk.Id] < atoi(m[2]) {
						return fmt.Sprintf("needs %s %s", sk.Name, m[2])
					}
					continue
				}
			}
			if pt := r.Talent(part); pt != nil && !contains(have, pt.Id) {
				return "needs " + pt.Name
			}
		}
	}
	return ""
}

// talentPrompt lists the talents a character may take at a level.
func (w *walker) talentPrompt(lv int, title, q, help, also string, newPaths bool) *dnd.Prompt {
	r, c := w.r, w.c
	p := &dnd.Prompt{Title: title, Question: q, Help: help, Kind: "select", Min: 1, Max: 1, AllowRandom: true, AllowCustom: true}
	walking := c.PathIds()
	add := func(t *Talent, pa *Path) {
		o := dnd.Option{Id: t.Id, Name: t.Name, Summary: talentSummary(t), Detail: t.Text, Tags: []string{pa.Name}}
		if t.Key {
			o.Tags = append(o.Tags, "key talent")
		}
		if why := w.unmet(t, lv, also); why != "" {
			o.Disabled, o.Reason = true, why
		} else if contains(walking, pa.Id) {
			o.Recommended = true
		}
		p.Options = append(p.Options, o)
	}
	for _, pa := range r.PathsFor(c.Setting) {
		if !contains(walking, pa.Id) {
			continue
		}
		for _, t := range pa.Talents {
			add(t, pa)
		}
	}
	if newPaths {
		for _, pa := range r.PathsFor(c.Setting) {
			if contains(walking, pa.Id) || pa.Kind == "radiant" {
				continue
			}
			if k := r.Talent(pa.KeyTalent); k != nil {
				add(k, pa)
			}
		}
	} else {
		// A bonus talent may come from any heroic path whose prerequisites
		// are met.
		for _, pa := range r.PathsFor(c.Setting) {
			if contains(walking, pa.Id) || pa.Kind != "heroic" {
				continue
			}
			for _, t := range pa.Talents {
				add(t, pa)
			}
		}
	}
	open := 0
	for _, o := range p.Options {
		if !o.Disabled {
			open++
		}
	}
	if open == 0 {
		// The free rules print only a few talents: past them, write one
		// from the handbook or leave it to choose later (the sheet says so).
		p.Help += " The rules here list no talent you can take: write the one you chose from your handbook, or skip it for now."
		p.AllowRandom, p.AllowSkip = false, true
	}
	return p
}

func talentSummary(t *Talent) string {
	bits := []string{}
	if a := activationWords(t.Activation); a != "" {
		bits = append(bits, strings.TrimSuffix(a, "."))
	}
	if t.Cost != "" {
		bits = append(bits, t.Cost)
	}
	if len(t.Prereqs) > 0 {
		bits = append(bits, "needs "+strings.Join(t.Prereqs, ", "))
	}
	return strings.Join(bits, " · ")
}

// takeTalent checks a talent answer; a name the rules don't know is kept as
// written (a talent from the player's own handbook).
func (w *walker) takeTalent(v string, lv int, also string) (string, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return "", fmt.Errorf("choose a talent")
	}
	t := w.r.Talent(v)
	if t == nil {
		return v, nil
	}
	if why := w.unmet(t, lv, also); why != "" {
		return "", fmt.Errorf("%s: %s", t.Name, why)
	}
	return t.Id, nil
}

// ---- helpers ------------------------------------------------------------------

func cleanList(vals []string) []string {
	out := []string{}
	for _, v := range vals {
		if v = strings.TrimSpace(v); v != "" && !contains(out, v) {
			out = append(out, v)
		}
	}
	return out
}

func containsFold(list []string, s string) bool {
	for _, x := range list {
		if strings.EqualFold(x, s) || Slug(x) == Slug(s) {
			return true
		}
	}
	return false
}

func slugs(l []string) []string {
	out := []string{}
	for _, s := range l {
		out = append(out, Slug(s))
	}
	return out
}

func expertiseName(r *Rules, v string) string {
	if x := r.Expertise(v); x != nil {
		return x.Name
	}
	return v
}

func skillNames(r *Rules, ids []string) string {
	out := []string{}
	for _, id := range ids {
		if sk := r.Skill(id); sk != nil {
			out = append(out, sk.Name)
		} else {
			out = append(out, id)
		}
	}
	return strings.Join(out, ", ")
}

func weaponLine(w *Weapon) string {
	bits := []string{}
	if sk := w.Skill; sk != "" {
		bits = append(bits, title(strings.ReplaceAll(sk, "_", " ")))
	}
	if w.Damage != "" {
		bits = append(bits, w.Damage+" "+w.Type)
	}
	if w.RangeText != "" {
		bits = append(bits, w.RangeText)
	}
	if w.PriceText != "" {
		bits = append(bits, w.PriceText)
	}
	return strings.Join(bits, " · ")
}

func suggest(l []string) []dnd.Option {
	out := []dnd.Option{}
	for _, s := range l {
		out = append(out, dnd.Option{Id: Slug(s), Name: s})
	}
	return out
}

// Our own suggestions for a character's purpose and obstacle.
var purposes = []string{
	"Protect the people who cannot protect themselves", "Pay back a debt that can never be repaid",
	"Find out what really happened to my family", "Prove I am more than what I was born to",
	"Learn the truth behind the old stories", "Earn enough to buy my freedom",
	"Keep my crew alive, whatever it costs", "Bring down the ones who hold the chains",
}

var obstacles = []string{
	"I trust no one, not even myself", "A secret that would ruin me if it came out",
	"Old wounds that will not close", "A rival who knows all my weaknesses",
	"I owe the wrong people", "My temper outruns my sense",
	"I cannot leave anyone behind", "Fear of what I might become",
}

// FromPregen is a pregenerated character as a Character: its ranks all at
// level 1, its first talent the path's, the second the ancestry's.
func FromPregen(pg *Pregen, r *Rules) *Character {
	c := &Character{Id: strings.ReplaceAll(Slug(pg.Name), "_", "-"), Name: pg.Name, Setting: pg.Setting, Level: 1,
		Ancestry: pg.Ancestry, Attrs: map[string]int{}, Purpose: pg.Purpose, Obstacle: pg.Obstacle,
		Goals: append([]string{}, pg.Goals...), Connections: append([]string{}, pg.Connections...),
		Equipment: append([]string{}, pg.Equipment...), Armor: pg.Armor, Power: pg.Power, Money: ParseMoney(pg.MoneyText)}
	for _, a := range Attrs {
		c.Attrs[a] = pg.Attrs[a]
	}
	for _, e := range pg.Expertises {
		c.Expertises = append(c.Expertises, expertiseName(r, e))
	}
	for _, wid := range pg.Weapons {
		if wid != "unarmed" {
			c.Weapons = append(c.Weapons, wid)
		}
	}
	l := Climb{Level: 1}
	if len(pg.Paths) > 0 {
		l.Path = pg.Paths[0]
	}
	if len(pg.Talents) > 0 {
		l.Talent = pg.Talents[0]
	}
	if len(pg.Talents) > 1 {
		l.Bonus = pg.Talents[1]
	}
	from := map[string]int{}
	for _, t := range pg.Talents {
		if sk := TalentRanks[t]; sk != "" {
			from[sk]++
		}
	}
	keys := []string{}
	for k := range pg.Skills {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		for i := from[k]; i < pg.Skills[k]; i++ {
			l.Skills = append(l.Skills, k)
		}
	}
	c.Levels = []Climb{l}
	// More paths than talents to show for them: keep them walked.
	for i, p := range pg.Paths {
		if i > 0 && !contains(c.PathIds(), p) {
			c.Levels[0].Bonus = firstNonEmpty(c.Levels[0].Bonus, r.pathKey(p))
		}
	}
	return c
}

func (r *Rules) pathKey(id string) string {
	if p := r.Path(id); p != nil {
		return p.KeyTalent
	}
	return ""
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

var goalIdeas = []string{
	"Earn the respect of someone who doubts me", "Pay back a debt I can't afford",
	"Find out what happened to a lost friend", "Master a skill no one would teach me",
	"Bring someone who wronged me to justice", "Win a place among people I admire",
	"Keep a promise made to someone now gone", "Learn the truth about my family",
}

var connectionIdeas = []string{
	"A mentor who expects more than I can give", "A sibling who chose the other side",
	"An old crewmate who still owes me", "A merchant who trusts me with too much",
	"A rival who is better than me and knows it", "A friend from childhood I left behind",
}

// numbersOf reads a points answer: its numbers, else its values as
// "skill=2" or a skill named once for each rank (a level-up plan's form).
func numbersOf(a dnd.Answer) map[string]int {
	if len(a.Numbers) > 0 {
		return a.Numbers
	}
	out := map[string]int{}
	for _, v := range a.Values {
		for _, part := range strings.FieldsFunc(v, func(r rune) bool { return r == ',' || r == ' ' }) {
			if k, n, ok := strings.Cut(part, "="); ok {
				out[Slug(k)] += atoi(n)
			} else if part != "" {
				out[Slug(part)]++
			}
		}
	}
	return out
}
