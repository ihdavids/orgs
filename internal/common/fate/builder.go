package fate

import (
	"fmt"
	"math/rand"
	"strconv"
	"strings"

	"github.com/ihdavids/orgs/internal/common/dnd"
	"github.com/ihdavids/orgs/internal/common/ttrpg"
)

// The builder and the milestones are one walk over the questions, replayed
// from the start on every answer (as the other games' are): a step whose
// answer is known is applied, the first one that is not is the next
// question. The questions are dnd.Prompts, so `orgs rpg new -game fate` and
// worg's builder draw them with the code every game shares.
//
// Creation follows the SRD's order: high concept, trouble, name, the three
// phases (an aspect each), the skill pyramid (a "points" prompt: ratings 0 to
// 4 that must make one Great, two Good, three Fair, four Average), stunts
// (three free, up to five at a refresh each), then a description.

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
	p.Game = ttrpg.Fate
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

// pick answers a prompt the way a quick build would: its defaults, else the
// recommended options, else random ones.
func (w *walker) pick(p *dnd.Prompt) dnd.Answer {
	switch p.Kind {
	case "select", "multiselect":
		if len(p.Defaults) > 0 {
			return dnd.Answer{Values: append([]string{}, p.Defaults...)}
		}
		n := max(p.Min, 1)
		open := []string{}
		for _, o := range p.Options {
			if !o.Disabled {
				open = append(open, o.Id)
			}
		}
		w.rng.Shuffle(len(open), func(i, j int) { open[i], open[j] = open[j], open[i] })
		if len(open) > n {
			open = open[:n]
		}
		return dnd.Answer{Values: open}
	case "points":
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
				// Never the same idea twice (two fields share a list).
				open := []string{}
				for _, o := range f.Options {
					if !containsStr(vals, o.Name) {
						open = append(open, o.Name)
					}
				}
				if len(open) > 0 {
					v = open[w.rng.Intn(len(open))]
				}
			}
			vals = append(vals, v)
		}
		return dnd.Answer{Values: vals}
	}
	if p.Default != "" {
		return dnd.Answer{Text: p.Default}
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

func (w *walker) idea(l []string) string {
	if len(l) == 0 {
		return ""
	}
	return l[w.rng.Intn(len(l))]
}

func ideaOptions(l []string) []dnd.Option {
	out := []dnd.Option{}
	for _, x := range l {
		out = append(out, dnd.Option{Id: x, Name: x})
	}
	return out
}

// RandomName is one of our invented names, with an epithet now and then.
func RandomName(rng *rand.Rand, r *Rules) string {
	if len(r.Ideas.FirstNames) == 0 {
		return "Nameless"
	}
	n := r.Ideas.FirstNames[rng.Intn(len(r.Ideas.FirstNames))]
	if len(r.Ideas.Epithets) > 0 {
		n += " " + r.Ideas.Epithets[rng.Intn(len(r.Ideas.Epithets))]
	}
	return n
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
	c := &Character{Name: strings.TrimSpace(req.Name), Player: req.Player, Skills: map[string]int{},
		Refresh: StartingRefresh, FatePoints: StartingRefresh}
	w := &walker{r: r, c: c, answers: answers, auto: req.Random, rng: rand.New(rand.NewSource(seed))}
	w.creation()
	f := &Flow{Character: c, Next: w.next, Asked: w.asked, Done: w.next == nil}
	if c.Id == "" && c.Name != "" {
		c.Id = fmt.Sprintf("%s-%06x", strings.ReplaceAll(SkillId(c.Name), "_", "-"), uint32(seed)&0xffffff)
	}
	return f
}

func (w *walker) creation() {
	c, r := w.c, w.r
	w.step("high_concept", func() *dnd.Prompt {
		return &dnd.Prompt{Title: "High concept", Kind: "text", AllowRandom: true, Default: w.idea(r.Ideas.HighConcepts),
			Question: "Who is your character, in a phrase? A job and a twist: what you are and what makes you more than that.",
			Help:     "The high concept is an aspect: true, and something you can invoke for a +2 or a reroll, or be compelled by for a fate point.",
			Advice:   pickN(w.rng, r.Ideas.HighConcepts, 4), Options: ideaOptions(r.Ideas.HighConcepts), AllowCustom: true}
	}, func(a dnd.Answer) error {
		if c.HighConcept = one(a); c.HighConcept == "" {
			return fmt.Errorf("a high concept is needed")
		}
		return nil
	})
	w.step("trouble", func() *dnd.Prompt {
		return &dnd.Prompt{Title: "Trouble", Kind: "text", AllowRandom: true, Default: w.idea(r.Ideas.Troubles),
			Question: "What keeps complicating your life? A personal struggle, a weakness, an enemy, an obligation.",
			Help:     "Your trouble is the aspect the GM compels most: every compel you accept pays a fate point.",
			Advice:   pickN(w.rng, r.Ideas.Troubles, 4), Options: ideaOptions(r.Ideas.Troubles), AllowCustom: true}
	}, func(a dnd.Answer) error {
		if c.Trouble = one(a); c.Trouble == "" {
			return fmt.Errorf("a trouble is needed")
		}
		return nil
	})
	w.step("name", func() *dnd.Prompt {
		if c.Name != "" {
			return nil
		}
		return &dnd.Prompt{Title: "Name", Kind: "text", AllowRandom: true, Default: RandomName(w.rng, r),
			Question: "What is your character called?"}
	}, func(a dnd.Answer) error {
		if c.Name = one(a); c.Name == "" {
			return fmt.Errorf("a name is needed")
		}
		return nil
	})
	w.step("phases", func() *dnd.Prompt {
		return &dnd.Prompt{Title: "The phase trio", Kind: "fields", AllowRandom: true, AllowSkip: true,
			Question: "Three more aspects, one from each phase: your own adventure, and the two times your path crossed another character's.",
			Help:     "At the table each player writes their first adventure, then passes it on twice for the others to join. Leave one blank to fill in during play.",
			Fields: []dnd.Field{
				{Id: "adventure", Name: "Phase one: your adventure", Options: ideaOptions(r.Ideas.Adventures), AllowCustom: true},
				{Id: "crossing", Name: "Phase two: crossing paths", Options: ideaOptions(r.Ideas.Crossings), AllowCustom: true},
				{Id: "again", Name: "Phase three: crossing paths again", Options: ideaOptions(r.Ideas.Crossings), AllowCustom: true},
			}}
	}, func(a dnd.Answer) error {
		c.Aspects = nil
		for _, v := range a.Values {
			if v = strings.TrimSpace(v); v != "" && !containsStr(c.Aspects, v) {
				c.Aspects = append(c.Aspects, v)
			}
		}
		return nil
	})
	w.step("skills", func() *dnd.Prompt {
		p := &dnd.Prompt{Title: "Skills", Kind: "points", AllowRandom: true, Min: 20, Max: 20,
			Question: "Rate ten skills in a pyramid: one Great (+4), two Good (+3), three Fair (+2), four Average (+1).",
			Help:     "A skill left at 0 is Mediocre (+0). Physique and Will add stress boxes (3 at Average or Fair, 3 and 4 at Good or better); Notice sets your turn in a physical conflict, Empathy in a mental one."}
		sug := w.suggestPyramid()
		for _, s := range r.Skills {
			p.Fields = append(p.Fields, dnd.Field{Id: s.Id, Name: s.Name, Min: 0, Max: StartingCap, Value: sug[s.Id], Hint: s.Summary})
		}
		return p
	}, func(a dnd.Answer) error {
		nums := numbersOf(a)
		sk := map[string]int{}
		for k, v := range nums {
			if v < 0 || v > StartingCap {
				return fmt.Errorf("%s must be 0 to %d", r.SkillName(k), StartingCap)
			}
			if v > 0 {
				sk[SkillId(k)] = v
			}
		}
		if !IsPyramid(sk) {
			return fmt.Errorf("that is not the pyramid: %s", pyramidWords(sk))
		}
		c.Skills = sk
		return nil
	})
	w.step("stunts", func() *dnd.Prompt {
		p := &dnd.Prompt{Title: "Stunts", Kind: "multiselect", Min: 1, Max: MaxStunts, AllowRandom: true, AllowCustom: true,
			Question: "Pick three stunts. A fourth and fifth cost a refresh each (refresh never below 1).",
			Help:     "A stunt changes how a skill works for you: +2 in a narrow situation, a skill used in place of another, or a rule bent once a session. Write your own as \"Name: what it does\"."}
		top := c.Rated(r)
		rec := map[string]bool{}
		for i, s := range top {
			if i < 3 {
				rec[s.Id] = true
			}
		}
		for _, s := range r.Skills {
			for _, st := range s.Stunts {
				p.Options = append(p.Options, dnd.Option{Id: st.Name, Name: st.Name, Summary: st.Text, Tags: []string{s.Name},
					Meta: map[string]string{"skill": s.Id}, Recommended: rec[s.Id]})
			}
		}
		// A quick build takes one stunt of each of its top three skills.
		for _, s := range top {
			if len(p.Defaults) >= FreeStunts {
				break
			}
			if sk := r.Skill(s.Id); sk != nil && len(sk.Stunts) > 0 {
				p.Defaults = append(p.Defaults, sk.Stunts[w.rng.Intn(len(sk.Stunts))].Name)
			}
		}
		return p
	}, func(a dnd.Answer) error {
		c.Stunts = nil
		for _, v := range a.Values {
			if v = strings.TrimSpace(v); v == "" {
				continue
			}
			if ex := r.Stunt(v); ex != nil {
				c.Stunts = append(c.Stunts, *ex)
			} else if n, t, ok := strings.Cut(v, ":"); ok {
				c.Stunts = append(c.Stunts, Stunt{Name: strings.TrimSpace(n), Text: strings.TrimSpace(t)})
			} else {
				c.Stunts = append(c.Stunts, Stunt{Name: v})
			}
		}
		if len(c.Stunts) == 0 {
			return fmt.Errorf("pick at least one stunt (the rest can come in play)")
		}
		if len(c.Stunts) > MaxStunts {
			return fmt.Errorf("at most %d stunts to begin with", MaxStunts)
		}
		c.Refresh = RefreshFor(len(c.Stunts))
		c.FatePoints = c.Refresh
		return nil
	})
	w.step("description", func() *dnd.Prompt {
		return &dnd.Prompt{Title: "Description", Kind: "longtext", AllowRandom: true, AllowSkip: true, Default: w.idea(r.Ideas.Descriptions),
			Question: "What do people notice about your character? A line or two."}
	}, func(a dnd.Answer) error {
		c.Description = one(a)
		return nil
	})
}

// suggestPyramid fills the pyramid at random: a quick build's skills.
func (w *walker) suggestPyramid() map[string]int {
	ids := []string{}
	for _, s := range w.r.Skills {
		ids = append(ids, s.Id)
	}
	w.rng.Shuffle(len(ids), func(i, j int) { ids[i], ids[j] = ids[j], ids[i] })
	out := map[string]int{}
	i := 0
	for _, rating := range []int{4, 3, 2, 1} {
		for n := 0; n < Pyramid[rating] && i < len(ids); n++ {
			out[ids[i]] = rating
			i++
		}
	}
	return out
}

func pyramidWords(sk map[string]int) string {
	count := map[int]int{}
	for _, v := range sk {
		count[v]++
	}
	return fmt.Sprintf("%d Great, %d Good, %d Fair, %d Average", count[4], count[3], count[2], count[1])
}

func numbersOf(a dnd.Answer) map[string]int {
	if len(a.Numbers) > 0 {
		return a.Numbers
	}
	out := map[string]int{}
	for _, v := range a.Values {
		for _, part := range strings.FieldsFunc(v, func(r rune) bool { return r == ',' || r == ' ' }) {
			if k, n, ok := strings.Cut(part, "="); ok {
				out[SkillId(k)] += atoi(n)
			}
		}
	}
	return out
}

func containsStr(l []string, s string) bool {
	for _, x := range l {
		if strings.EqualFold(x, s) {
			return true
		}
	}
	return false
}

func pickN(rng *rand.Rand, l []string, n int) []string {
	c := append([]string{}, l...)
	rng.Shuffle(len(c), func(i, j int) { c[i], c[j] = c[j], c[i] })
	if len(c) > n {
		c = c[:n]
	}
	return c
}

// ---- milestones ------------------------------------------------------------

// Milestone kinds, and what each allows (the SRD's Long Game).
var MilestoneKinds = []dnd.Option{
	{Id: "minor", Name: "Minor milestone", Summary: "End of a session: change one thing - swap two skills' ratings or replace an Average skill, change a stunt, buy a stunt with refresh, or rename an aspect that isn't the high concept. A moderate consequence may be renamed to start its recovery."},
	{Id: "significant", Name: "Significant milestone", Summary: "End of a scenario: a minor milestone's change, plus a skill point (a new skill at Average or one rank up, keeping the columns), and a severe consequence may be renamed to start its recovery."},
	{Id: "major", Name: "Major milestone", Summary: "End of an arc: a significant milestone, plus a point of refresh, a skill may go past the cap, the high concept may be renamed, and an extreme consequence is renamed so another can be taken."},
}

// LevelUp walks a milestone for a written character. levels is how many
// milestones (each asked in turn; usually 1).
func LevelUp(r *Rules, c *Character, levels int, answers Answers, auto bool, seed int64) *Flow {
	if answers == nil {
		answers = Answers{}
	}
	if seed == 0 {
		seed = 1
	}
	if c.Skills == nil {
		c.Skills = map[string]int{}
	}
	before := Compute(c, r)
	w := &walker{r: r, c: c, answers: answers, auto: auto, rng: rand.New(rand.NewSource(seed))}
	for i := 1; i <= max(levels, 1) && w.next == nil; i++ {
		w.milestone(i)
	}
	f := &Flow{Character: c, Next: w.next, Asked: w.asked, Done: w.next == nil}
	if f.Done {
		f.Gained = gained(before, Compute(c, r))
	}
	return f
}

func gained(a, b *Sheet) []string {
	out := []string{}
	for _, m := range b.Milestones {
		if m.N > len(a.Milestones) {
			out = append(out, title(m.Kind)+" milestone: "+m.Text)
		}
	}
	if a.Refresh != b.Refresh {
		out = append(out, fmt.Sprintf("Refresh %d to %d", a.Refresh, b.Refresh))
	}
	was := map[string]int{}
	for _, s := range a.Skills {
		was[s.Id] = s.Rating
	}
	for _, s := range b.Skills {
		if s.Rating != was[s.Id] {
			out = append(out, fmt.Sprintf("%s %s to %s", s.Name, Signed(was[s.Id]), Signed(s.Rating)))
		}
	}
	return out
}

// milestone asks for one milestone, the i'th of this climb.
func (w *walker) milestone(i int) {
	c := w.c
	key := func(s string) string {
		if i == 1 {
			return s
		}
		return fmt.Sprintf("%s_%d", s, i)
	}
	kind := ""
	done := []string{}
	if !w.step(key("milestone"), func() *dnd.Prompt {
		return &dnd.Prompt{Title: "Milestone", Kind: "select", Options: MilestoneKinds, Defaults: []string{"minor"},
			Question: "Which milestone has the character reached?"}
	}, func(a dnd.Answer) error {
		kind = one(a)
		for _, k := range MilestoneKinds {
			if k.Id == kind {
				return nil
			}
		}
		return fmt.Errorf("no milestone called %q", kind)
	}) {
		return
	}
	if kind == "major" {
		c.Refresh++
		done = append(done, "refresh +1")
		w.step(key("high_concept"), func() *dnd.Prompt {
			return &dnd.Prompt{Title: "High concept", Kind: "text", Default: c.HighConcept, AllowSkip: true,
				Question: "A major milestone may change who the character is: rename the high concept, or keep it."}
		}, func(a dnd.Answer) error {
			if v := one(a); v != "" && v != c.HighConcept {
				done = append(done, fmt.Sprintf("high concept now %q", v))
				c.HighConcept = v
			}
			return nil
		})
		for j := range c.Consequences {
			if c.Consequences[j].Slot == "extreme" {
				done = append(done, fmt.Sprintf("extreme consequence %q left behind", c.Consequences[j].Text))
			}
		}
		kept := []Consequence{}
		for _, q := range c.Consequences {
			if q.Slot != "extreme" {
				kept = append(kept, q)
			}
		}
		c.Consequences = kept
	}
	if kind == "significant" || kind == "major" {
		c.SkillPoints++
		w.skillPoint(key("skill_point"), kind == "major", &done)
	}
	w.minorChange(key, &done)
	if w.next != nil {
		return
	}
	if len(done) == 0 {
		done = append(done, "nothing changed")
	}
	c.Milestones = append(c.Milestones, Milestone{N: len(c.Milestones) + 1, Kind: kind, Text: strings.Join(done, "; ")})
}

// skillPoint spends (or banks) the skill point a significant milestone gives.
func (w *walker) skillPoint(id string, pastCap bool, done *[]string) {
	c, r := w.c, w.r
	cp := 0
	for _, v := range c.Skills {
		cp = max(cp, v)
	}
	cp = max(cp, StartingCap)
	w.step(id, func() *dnd.Prompt {
		p := &dnd.Prompt{Title: "Skill point", Kind: "select", AllowSkip: true,
			Question: fmt.Sprintf("Spend a skill point (%d banked with this one): a new skill at Average (+1), or one skill a rank up. No rank may hold more skills than the rank below it.", c.SkillPoints),
			Help:     "Skip to bank the point for later."}
		for _, s := range r.Skills {
			v := c.Skills[s.Id]
			try := copyMap(c.Skills)
			try[s.Id] = v + 1
			o := dnd.Option{Id: s.Id, Name: fmt.Sprintf("%s %s → %s", s.Name, Signed(v), LadderLabel(v+1)), Summary: s.Summary}
			if probs := ColumnProblems(try); len(probs) > 0 {
				o.Disabled, o.Reason = true, probs[0]
			} else if v+1 > cp && !pastCap {
				o.Disabled, o.Reason = true, "past the skill cap: only at a major milestone"
			}
			p.Options = append(p.Options, o)
		}
		for _, o := range p.Options {
			if !o.Disabled && c.Skills[o.Id] == 0 {
				p.Defaults = []string{o.Id}
				break
			}
		}
		return p
	}, func(a dnd.Answer) error {
		s := SkillId(one(a))
		if s == "" {
			*done = append(*done, "skill point banked")
			return nil
		}
		try := copyMap(c.Skills)
		try[s]++
		if probs := ColumnProblems(try); len(probs) > 0 {
			return fmt.Errorf("%s", probs[0])
		}
		if try[s] > cp && !pastCap {
			return fmt.Errorf("%s would pass the skill cap: only at a major milestone", r.SkillName(s))
		}
		c.Skills = try
		c.SkillPoints--
		*done = append(*done, fmt.Sprintf("%s to %s", r.SkillName(s), LadderLabel(try[s])))
		return nil
	})
}

func copyMap(m map[string]int) map[string]int {
	out := map[string]int{}
	for k, v := range m {
		out[k] = v
	}
	return out
}

// minorChange is the one change a minor milestone allows.
func (w *walker) minorChange(key func(string) string, done *[]string) {
	c, r := w.c, w.r
	change := ""
	if !w.step(key("change"), func() *dnd.Prompt {
		p := &dnd.Prompt{Title: "One change", Kind: "select", Defaults: []string{"none"},
			Question: "A milestone allows one change to the sheet (or none).",
			Options: []dnd.Option{
				{Id: "swap", Name: "Swap two skills' ratings"},
				{Id: "replace", Name: "Replace an Average skill with one not on the sheet"},
				{Id: "stunt", Name: "Change a stunt for another"},
				{Id: "buy", Name: "Buy a new stunt with a refresh"},
				{Id: "rename", Name: "Rename an aspect (not the high concept)"},
				{Id: "none", Name: "Nothing this time"},
			}}
		if c.Refresh <= 1 {
			p.Options[3].Disabled, p.Options[3].Reason = true, "refresh can never be less than 1"
		}
		return p
	}, func(a dnd.Answer) error {
		change = one(a)
		return nil
	}) {
		return
	}
	rated := c.Rated(r)
	skillOpts := func(filter func(id string, v int) bool) []dnd.Option {
		out := []dnd.Option{}
		for _, s := range r.Skills {
			if filter(s.Id, c.Skills[s.Id]) {
				out = append(out, dnd.Option{Id: s.Id, Name: fmt.Sprintf("%s (%s)", s.Name, Signed(c.Skills[s.Id]))})
			}
		}
		return out
	}
	switch change {
	case "swap":
		w.step(key("swap"), func() *dnd.Prompt {
			p := &dnd.Prompt{Title: "Swap two skills", Kind: "multiselect", Min: 2, Max: 2,
				Options: skillOpts(func(id string, v int) bool { return true }),
				Question: "Which two skills trade ratings?"}
			if len(rated) >= 2 {
				p.Defaults = []string{rated[0].Id, rated[1].Id}
			}
			return p
		}, func(a dnd.Answer) error {
			if len(a.Values) != 2 {
				return fmt.Errorf("pick two skills")
			}
			x, y := SkillId(a.Values[0]), SkillId(a.Values[1])
			c.Skills[x], c.Skills[y] = c.Skills[y], c.Skills[x]
			for k, v := range c.Skills {
				if v == 0 {
					delete(c.Skills, k)
				}
			}
			*done = append(*done, fmt.Sprintf("swapped %s and %s", r.SkillName(x), r.SkillName(y)))
			return nil
		})
	case "replace":
		out, in := "", ""
		w.step(key("replace_out"), func() *dnd.Prompt {
			return &dnd.Prompt{Title: "Skill to drop", Kind: "select", Question: "Which Average (+1) skill goes?",
				Options: skillOpts(func(id string, v int) bool { return v == 1 })}
		}, func(a dnd.Answer) error {
			out = SkillId(one(a))
			if c.Skills[out] != 1 {
				return fmt.Errorf("only an Average (+1) skill can be replaced")
			}
			return nil
		})
		w.step(key("replace_in"), func() *dnd.Prompt {
			return &dnd.Prompt{Title: "Skill to take", Kind: "select", Question: "Which skill takes its place at Average (+1)?",
				Options: skillOpts(func(id string, v int) bool { return v == 0 })}
		}, func(a dnd.Answer) error {
			in = SkillId(one(a))
			if c.Skills[in] != 0 {
				return fmt.Errorf("%s is already on the sheet", r.SkillName(in))
			}
			delete(c.Skills, out)
			c.Skills[in] = 1
			*done = append(*done, fmt.Sprintf("%s replaced by %s", r.SkillName(out), r.SkillName(in)))
			return nil
		})
	case "stunt", "buy":
		drop := -1
		if change == "stunt" {
			w.step(key("stunt_out"), func() *dnd.Prompt {
				p := &dnd.Prompt{Title: "Stunt to change", Kind: "select", Question: "Which stunt goes?"}
				for i, st := range c.Stunts {
					p.Options = append(p.Options, dnd.Option{Id: strconv.Itoa(i), Name: st.Name, Summary: st.Text})
				}
				return p
			}, func(a dnd.Answer) error {
				n, err := strconv.Atoi(one(a))
				if err != nil {
					for i, st := range c.Stunts {
						if stuntKey(st.Name) == stuntKey(one(a)) {
							n, err = i, nil
						}
					}
				}
				if err != nil || n < 0 || n >= len(c.Stunts) {
					return fmt.Errorf("no such stunt")
				}
				drop = n
				return nil
			})
		}
		w.step(key("stunt_in"), func() *dnd.Prompt {
			p := &dnd.Prompt{Title: "New stunt", Kind: "select", AllowCustom: true,
				Question: "Which stunt? Pick an example or write your own as \"Name: what it does\"."}
			for _, st := range r.AllStunts() {
				if !hasStunt(c.Stunts, st.Name) {
					p.Options = append(p.Options, dnd.Option{Id: st.Name, Name: st.Name, Summary: st.Text, Tags: []string{r.SkillName(st.Skill)}})
				}
			}
			return p
		}, func(a dnd.Answer) error {
			v := one(a)
			var st Stunt
			if ex := r.Stunt(v); ex != nil {
				st = *ex
			} else if n, t, ok := strings.Cut(v, ":"); ok {
				st = Stunt{Name: strings.TrimSpace(n), Text: strings.TrimSpace(t)}
			} else if v != "" {
				st = Stunt{Name: v}
			} else {
				return fmt.Errorf("name the stunt")
			}
			if drop >= 0 {
				*done = append(*done, fmt.Sprintf("stunt %s changed for %s", c.Stunts[drop].Name, st.Name))
				c.Stunts[drop] = st
				return nil
			}
			if c.Refresh <= 1 {
				return fmt.Errorf("refresh can never be less than 1")
			}
			c.Stunts = append(c.Stunts, st)
			c.Refresh--
			*done = append(*done, fmt.Sprintf("bought stunt %s (refresh %d)", st.Name, c.Refresh))
			return nil
		})
	case "rename":
		idx := -1
		w.step(key("rename_which"), func() *dnd.Prompt {
			p := &dnd.Prompt{Title: "Aspect to rename", Kind: "select", Question: "Which aspect changes?",
				Options: []dnd.Option{{Id: "trouble", Name: c.Trouble, Summary: "Trouble"}}}
			for i, a := range c.Aspects {
				p.Options = append(p.Options, dnd.Option{Id: strconv.Itoa(i), Name: a})
			}
			return p
		}, func(a dnd.Answer) error {
			if one(a) == "trouble" {
				idx = -2
				return nil
			}
			n, err := strconv.Atoi(one(a))
			if err != nil || n < 0 || n >= len(c.Aspects) {
				return fmt.Errorf("no such aspect")
			}
			idx = n
			return nil
		})
		w.step(key("rename_to"), func() *dnd.Prompt {
			old := c.Trouble
			if idx >= 0 {
				old = c.Aspects[idx]
			}
			return &dnd.Prompt{Title: "New aspect", Kind: "text", Default: old, Question: fmt.Sprintf("What does %q become?", old)}
		}, func(a dnd.Answer) error {
			v := one(a)
			if v == "" {
				return fmt.Errorf("an aspect needs words")
			}
			if idx == -2 {
				*done = append(*done, fmt.Sprintf("trouble now %q", v))
				c.Trouble = v
			} else if idx >= 0 {
				*done = append(*done, fmt.Sprintf("%q now %q", c.Aspects[idx], v))
				c.Aspects[idx] = v
			}
			return nil
		})
	}
}

func hasStunt(l []Stunt, name string) bool {
	for _, s := range l {
		if stuntKey(s.Name) == stuntKey(name) {
			return true
		}
	}
	return false
}
