package pf2e

import (
	"fmt"
	"math/rand"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/ihdavids/orgs/internal/common/dnd"
)

// The builder and the level-up are one walk over the questions a character
// needs answered, replayed from the start on every answer, as Daggerheart's
// is: a step whose answer is known is applied, and the first that is not is
// the next question. The questions are dnd.Prompts, so the D&D builder's
// clients (worg's PromptView, `orgs dnd new -game pf2e`) draw them.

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
	p.Step, p.Game = id, "pf2e"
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

// pick answers a prompt the way a quick build would: recommended options
// first, then random open ones.
func (w *walker) pick(p *dnd.Prompt) dnd.Answer {
	switch p.Kind {
	case "select", "multiselect":
		// An optional question with nothing to suggest is left alone.
		if p.AllowSkip && !slices.ContainsFunc(p.Options, func(o dnd.Option) bool { return o.Recommended }) {
			return dnd.Answer{Skip: true}
		}
		n := max(p.Max, p.Min, 1)
		if p.Kind == "select" {
			n = 1
		}
		// The recommended options, in a random order, then the rest.
		rec := []string{}
		for _, o := range p.Options {
			if o.Recommended && !o.Disabled {
				rec = append(rec, o.Id)
			}
		}
		w.rng.Shuffle(len(rec), func(i, j int) { rec[i], rec[j] = rec[j], rec[i] })
		vals := rec[:min(n, len(rec))]
		open := []string{}
		for _, o := range p.Options {
			if !o.Disabled && !slices.Contains(vals, o.Id) {
				open = append(open, o.Id)
			}
		}
		w.rng.Shuffle(len(open), func(i, j int) { open[i], open[j] = open[j], open[i] })
		for _, o := range open {
			if len(vals) >= n {
				break
			}
			vals = append(vals, o)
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

func pickN(a dnd.Answer, n int, what string) ([]string, error) {
	seen := map[string]bool{}
	out := []string{}
	for _, v := range a.Values {
		if v = strings.TrimSpace(v); v != "" && !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	if len(out) != n {
		return nil, fmt.Errorf("choose %d different %s", n, what)
	}
	return out, nil
}

// ---- options ---------------------------------------------------------------------

func short(s string, n int) string {
	s = strings.SplitN(s, "\n", 2)[0]
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	cut := string(r[:n])
	if i := strings.LastIndex(cut, " "); i > len(cut)/2 {
		cut = cut[:i]
	}
	return strings.TrimRight(cut, " ,;:.") + "…"
}

func attrOptions(disabled map[string]string, recommended ...string) []dnd.Option {
	out := []dnd.Option{}
	for _, a := range Attrs {
		o := dnd.Option{Id: a, Name: AttrNames[a], Summary: attrHint[a], Recommended: slices.Contains(recommended, a)}
		if why, ok := disabled[a]; ok {
			o.Disabled, o.Reason = true, why
		}
		out = append(out, o)
	}
	return out
}

var attrHint = map[string]string{
	"str": "Melee damage, Athletics, carrying.",
	"dex": "AC, Reflex, ranged attacks, finesse weapons, Acrobatics, Stealth, Thievery.",
	"con": "Hit Points and Fortitude.",
	"int": "More trained skills and languages; Arcana, Crafting, Occultism, Society.",
	"wis": "Perception, Will; Medicine, Nature, Religion, Survival.",
	"cha": "Deception, Diplomacy, Intimidation, Performance.",
}

func ancestryOption(a *Ancestry) dnd.Option {
	boosts := []string{}
	for _, b := range a.Boosts {
		boosts = append(boosts, AttrNames[b])
	}
	if a.FreeBoosts > 0 {
		boosts = append(boosts, fmt.Sprintf("%d free", a.FreeBoosts))
	}
	flaw := []string{}
	for _, f := range a.Flaws {
		flaw = append(flaw, AttrNames[f])
	}
	meta := map[string]string{"HP": strconv.Itoa(a.HP), "Size": sizeName[a.Size], "Speed": fmt.Sprintf("%d ft", a.Speed),
		"Boosts": strings.Join(boosts, ", ")}
	if len(flaw) > 0 {
		meta["Flaw"] = strings.Join(flaw, ", ")
	}
	if a.Vision != "" {
		meta["Senses"] = strings.ReplaceAll(a.Vision, "-", " ")
	}
	tags := []string{}
	if a.Rarity != "common" {
		tags = append(tags, a.Rarity)
	}
	return dnd.Option{Id: a.Id, Name: a.Name, Summary: short(a.Text, 140), Detail: a.Text, Meta: meta, Tags: tags}
}

var sizeName = map[string]string{"tiny": "Tiny", "sm": "Small", "med": "Medium", "lg": "Large"}

func featOption(f *Feature) dnd.Option {
	meta := map[string]string{"Level": strconv.Itoa(f.Level)}
	if f.Actions != "" {
		meta["Actions"] = f.Actions
	}
	if len(f.Prereqs) > 0 {
		meta["Prerequisites"] = strings.Join(f.Prereqs, "; ")
	}
	tags := []string{}
	for _, t := range f.Traits {
		if t != "general" && t != "skill" {
			tags = append(tags, t)
		}
	}
	return dnd.Option{Id: f.Id, Name: f.Name, Summary: short(f.Text, 150), Detail: f.Text, Meta: meta, Tags: tags}
}

// ---- prerequisites ------------------------------------------------------------------

var (
	rankRe = regexp.MustCompile(`(?i)^(?:at least )?(trained|expert|master|legendary) in (.+)$`)
	attrRe = regexp.MustCompile(`(?i)^(strength|dexterity|constitution|intelligence|wisdom|charisma) \+(\d)$`)
)

var orSplit = regexp.MustCompile(`(?i), or |, | or `)

var attrByName = map[string]string{"strength": "str", "dexterity": "dex", "constitution": "con",
	"intelligence": "int", "wisdom": "wis", "charisma": "cha"}

// Met says whether a feat's prerequisites hold, and which do not.
func Met(c *Character, r *Rules, f *Feature) (bool, string) {
	return newHolds(c, r).met(f)
}

// holds is what prerequisites are judged against, worked out once for the
// whole feat list.
type holds struct {
	c     *Character
	r     *Rules
	rk    map[string]int
	mods  map[string]int
	names map[string]bool
}

func newHolds(c *Character, r *Rules) *holds {
	h := &holds{c: c, r: r, rk: Ranks(c, r), names: map[string]bool{}}
	h.mods, _ = AttrMods(c, r)
	for _, t := range c.Taken() {
		if x := r.Feat(t.Id); x != nil {
			h.names[strings.ToLower(x.Name)] = true
		}
	}
	if b := r.Background(c.Background); b != nil {
		for _, id := range b.Feat {
			if x := r.Feat(id); x != nil {
				h.names[strings.ToLower(x.Name)] = true
			}
		}
	}
	for _, x := range ClassFeatures(c, r) {
		h.names[strings.ToLower(x.Name)] = true
	}
	for _, x := range ancestryFeatures(c, r) {
		h.names[strings.ToLower(x.Name)] = true
	}
	if hr := r.Heritage(c.Heritage); hr != nil {
		h.names[strings.ToLower(hr.Name)] = true
	}
	return h
}

func (h *holds) met(f *Feature) (bool, string) {
	for _, p := range f.Prereqs {
		if !prereq(p, h.c, h.r, h.rk, h.mods, h.names) {
			return false, p
		}
	}
	return true, ""
}

func prereq(p string, c *Character, r *Rules, rk map[string]int, mods map[string]int, names map[string]bool) bool {
	lp := strings.ToLower(strings.TrimSpace(p))
	if names[lp] {
		return true
	}
	for n := range names {
		// "enigma muse" is the Enigma muse; "leaf order" the Leaf Order.
		if strings.HasPrefix(lp, n+" ") || strings.HasPrefix(n, lp) {
			return true
		}
	}
	if m := attrRe.FindStringSubmatch(p); m != nil {
		return mods[attrByName[strings.ToLower(m[1])]] >= atoi(m[2])
	}
	if m := rankRe.FindStringSubmatch(p); m != nil {
		need := slices.Index(RankNames, strings.ToLower(m[1]))
		for _, what := range orSplit.Split(m[2], -1) {
			what = strings.ToLower(strings.TrimSpace(what))
			switch {
			case what == "at least one skill":
				return true
			case slices.Contains(Skills, what):
				if rk["skill:"+what] >= need {
					return true
				}
			case what == "perception" || what == "fortitude" || what == "reflex" || what == "will":
				if rk[what] >= need {
					return true
				}
			case strings.HasSuffix(what, " lore") || what == "lore":
				if need <= Trained {
					for _, l := range c.Lore {
						if strings.EqualFold(l, what) || what == "lore" {
							return true
						}
					}
					if b := r.Background(c.Background); b != nil && len(b.Lore) > 0 {
						return true
					}
				}
			default:
				return true // a rank in something not tracked: not checked
			}
		}
		return false
	}
	// A feat or class feature the character does not have.
	if r.featByName(lp) != nil || r.classFeatureByName(lp) != nil {
		return false
	}
	return true // words the builder cannot check: left to the table
}

func (r *Rules) featByName(n string) *Feature {
	for _, f := range r.Feats {
		if strings.EqualFold(f.Name, n) {
			return f
		}
	}
	return nil
}

func (r *Rules) classFeatureByName(n string) *Feature {
	for _, f := range r.ClassFeatures {
		if strings.EqualFold(f.Name, n) {
			return f
		}
	}
	return nil
}

// featTraits are the traits whose feats a character may take as ancestry
// feats: the ancestry's, its heritage's and what a versatile heritage
// grants (an aiuvarin takes elf feats).
func featTraits(c *Character, r *Rules) []string {
	out := []string{c.Ancestry}
	if h := r.Heritage(c.Heritage); h != nil {
		out = append(out, h.Traits...)
		out = append(out, h.Id)
		switch h.Id {
		case "aiuvarin":
			out = append(out, "elf")
		case "dromaar":
			out = append(out, "orc")
		}
	}
	return out
}

func repeatable(f *Feature) bool {
	return strings.Contains(f.Text, "select this feat multiple times") || strings.Contains(f.Text, "take this feat multiple times")
}

// FeatsFor are the feats a slot can take at a level, with those whose
// prerequisites fail disabled.
func FeatsFor(c *Character, r *Rules, slot string, lv int) []dnd.Option {
	return featsFor(c, r, slot, slot, lv)
}

// BonusFeats are feats that give another feat at the level they are taken,
// and the kind of that feat.
var BonusFeats = map[string]string{"ancestral-paragon": "ancestry", "general-training": "general", "natural-ambition": "class"}

func featsFor(c *Character, r *Rules, slot, kind string, lv int) []dnd.Option {
	traits := featTraits(c, r)
	taken := map[string]bool{}
	for _, t := range c.Taken() {
		if t.Level != lv || t.Slot != slot {
			taken[t.Id] = true
		}
	}
	saved := c.Level
	c.Level = lv // prerequisites are judged at the level the feat is taken
	defer func() { c.Level = saved }()
	good, bad := []dnd.Option{}, []dnd.Option{}
	h := newHolds(c, r)
	for _, f := range r.Feats {
		if f.Level > lv || f.Rarity != "common" && f.Rarity != "" {
			continue
		}
		ok := false
		switch kind {
		case "ancestry":
			ok = f.Kind == "ancestry" && hasAny(f.Traits, traits)
		case "class":
			ok = f.Kind == "class" && (has(f.Traits, c.Class) || has(f.Traits, "archetype") && lv >= 2)
		case "skill":
			ok = f.Kind == "skill"
		case "general":
			ok = f.Kind == "general" || f.Kind == "skill"
		}
		if !ok || (taken[f.Id] && !repeatable(f)) {
			continue
		}
		o := featOption(f)
		if met, why := h.met(f); !met {
			o.Disabled, o.Reason = true, "needs "+why
			bad = append(bad, o)
			continue
		}
		if has(f.Traits, "archetype") {
			o.Tags = append([]string{"archetype"}, o.Tags...)
		}
		good = append(good, o)
	}
	// Highest level first: the feats only now open are the news.
	sort.SliceStable(good, func(a, b int) bool {
		la, lb := atoi(good[a].Meta["Level"]), atoi(good[b].Meta["Level"])
		aa, ab := slices.Contains(good[a].Tags, "archetype"), slices.Contains(good[b].Tags, "archetype")
		if aa != ab {
			return ab
		}
		if la != lb {
			return la > lb
		}
		return good[a].Name < good[b].Name
	})
	return append(good, bad...)
}

func hasAny(list, want []string) bool {
	for _, w := range want {
		if has(list, w) {
			return true
		}
	}
	return false
}

// ---- creation ----------------------------------------------------------------------

// BuildRequest starts a character.
type BuildRequest struct {
	Name   string `json:"name"`
	Player string `json:"player"`
	Level  int    `json:"level"`
	Random bool   `json:"random"`
	Seed   int64  `json:"seed"`
}

// Build walks character creation (and the levels to req.Level) as far as
// the answers go.
func Build(r *Rules, req BuildRequest, answers Answers) *Flow {
	if answers == nil {
		answers = Answers{}
	}
	c := &Character{Name: req.Name, Player: req.Player, Level: 1, Choices: map[string]string{}, HeroPoints: 1}
	w := &walker{r: r, c: c, answers: answers, auto: req.Random, rng: rand.New(rand.NewSource(req.Seed))}
	if c.Name == "" {
		w.step("name", func() *dnd.Prompt {
			return &dnd.Prompt{Kind: "text", Title: "Name", Question: "What is your character called?",
				Help: "A name for the sheet; change it whenever you like.", Default: randomName(w.rng)}
		}, func(a dnd.Answer) error {
			c.Name = strings.TrimSpace(a.Text)
			if c.Name == "" {
				c.Name = one(a)
			}
			if c.Name == "" {
				return fmt.Errorf("a name, please")
			}
			return nil
		})
	}
	w.creation()
	target := max(req.Level, 1)
	for lv := 2; lv <= target && w.next == nil; lv++ {
		c.Level = lv
		w.climb(lv)
	}
	f := &Flow{Character: c, Next: w.next, Asked: w.asked, Done: w.next == nil}
	if f.Done {
		c.Level = target
		c.Id = dnd.Slugify(c.Name)
	}
	return f
}

var names = []string{"Amiri", "Ezren", "Kyra", "Merisiel", "Seoni", "Valeros", "Harsk", "Lem", "Fumbus", "Ostilli",
	"Lini", "Jirelle", "Seelah", "Sajan", "Feiya", "Alahazra", "Imrijka", "Quinn", "Korakai", "Droogami"}

func randomName(rng *rand.Rand) string { return names[rng.Intn(len(names))] }

func (w *walker) creation() {
	r, c := w.r, w.c
	// Ancestry.
	w.step("ancestry", func() *dnd.Prompt {
		p := &dnd.Prompt{Kind: "select", Title: "Ancestry", Question: "Where do you come from?",
			Help: "Your ancestry gives your Hit Points at the start, size, Speed, senses and languages, attribute boosts and its own feats."}
		for _, a := range r.Ancestries {
			o := ancestryOption(a)
			o.Recommended = a.Rarity == "common"
			p.Options = append(p.Options, o)
		}
		return p
	}, func(a dnd.Answer) error {
		if r.Ancestry(one(a)) == nil {
			return fmt.Errorf("no ancestry called %q", one(a))
		}
		c.Ancestry = one(a)
		return nil
	})
	w.step("heritage", func() *dnd.Prompt {
		p := &dnd.Prompt{Kind: "select", Title: "Heritage", Question: "Which heritage?",
			Help: "Your heritage is the kind of " + strings.ToLower(nameOf(r.Ancestry(c.Ancestry))) + " you are, or a versatile heritage from another lineage."}
		for _, h := range r.HeritagesOf(c.Ancestry) {
			o := dnd.Option{Id: h.Id, Name: h.Name, Summary: short(h.Text, 150), Detail: h.Text, Recommended: h.Ancestry != ""}
			if h.Ancestry == "" {
				o.Tags = []string{"versatile"}
			}
			p.Options = append(p.Options, o)
		}
		return p
	}, func(a dnd.Answer) error {
		h := r.Heritage(one(a))
		if h == nil || h.Ancestry != "" && h.Ancestry != c.Ancestry {
			return fmt.Errorf("%q is not a heritage a %s can have", one(a), c.Ancestry)
		}
		c.Heritage = h.Id
		return nil
	})
	w.step("ancestry-boosts", func() *dnd.Prompt {
		anc := r.Ancestry(c.Ancestry)
		if anc == nil || anc.FreeBoosts == 0 {
			return nil
		}
		dis := map[string]string{}
		for _, b := range anc.Boosts {
			dis[b] = "already boosted by your ancestry"
		}
		return &dnd.Prompt{Kind: "multiselect", Title: "Ancestry boosts", Min: anc.FreeBoosts, Max: anc.FreeBoosts,
			Question: fmt.Sprintf("Your ancestry's %s.", plural(anc.FreeBoosts, "free boost", "free boosts")),
			Help:     "Each boost adds 1 to an attribute's modifier. A free boost can go to any attribute your ancestry does not already boost.",
			Options:  attrOptions(dis)}
	}, func(a dnd.Answer) error {
		anc := r.Ancestry(c.Ancestry)
		v, err := pickN(a, anc.FreeBoosts, "attributes")
		if err != nil {
			return err
		}
		for _, x := range v {
			if has(anc.Boosts, x) || AttrNames[x] == "" {
				return fmt.Errorf("%s is not a free boost here", x)
			}
		}
		c.AncestryBoosts = v
		return nil
	})
	// Background.
	w.step("background", func() *dnd.Prompt {
		p := &dnd.Prompt{Kind: "select", Title: "Background", Question: "What did you do before adventuring?",
			Help: "A background trains a skill and a Lore, grants a skill feat and two attribute boosts."}
		for _, b := range r.Backgrounds {
			meta := map[string]string{}
			bs := []string{}
			for _, x := range b.Boosts {
				bs = append(bs, AttrNames[x])
			}
			if len(bs) > 0 {
				meta["Boosts"] = strings.Join(bs, " or ") + ", and one free"
			}
			sk := append(append([]string{}, b.Skills...), b.Lore...)
			if len(sk) > 0 {
				meta["Trained"] = titleAll(sk)
			}
			for _, id := range b.Feat {
				if f := r.Feat(id); f != nil {
					meta["Feat"] = f.Name
				}
			}
			p.Options = append(p.Options, dnd.Option{Id: b.Id, Name: b.Name, Summary: short(b.Text, 140), Detail: b.Text, Meta: meta,
				Recommended: b.Rarity == "common"})
		}
		return p
	}, func(a dnd.Answer) error {
		if r.Background(one(a)) == nil {
			return fmt.Errorf("no background called %q", one(a))
		}
		c.Background = one(a)
		return nil
	})
	w.step("background-boosts", func() *dnd.Prompt {
		b := r.Background(c.Background)
		pair := b.Boosts
		help := "Two boosts to two different attributes, at least one of them " + orList(pair) + "."
		if len(pair) == 0 {
			help = "Two boosts to two different attributes."
		}
		return &dnd.Prompt{Kind: "multiselect", Title: "Background boosts", Min: 2, Max: 2,
			Question: "Your background's boosts.", Help: help, Options: attrOptions(nil, pair...)}
	}, func(a dnd.Answer) error {
		v, err := pickN(a, 2, "attributes")
		if err != nil {
			return err
		}
		if pair := r.Background(c.Background).Boosts; len(pair) > 0 && !has(pair, v[0]) && !has(pair, v[1]) {
			return fmt.Errorf("one of the two must be %s", orList(pair))
		}
		c.BackgroundBoosts = v
		return nil
	})
	// Class.
	w.step("class", func() *dnd.Prompt {
		p := &dnd.Prompt{Kind: "select", Title: "Class", Question: "What do you do on an adventure?",
			Help: "Your class sets your Hit Points per level, what you are trained in and how it grows, and its own feats and features."}
		for _, cl := range r.Classes {
			keys := []string{}
			for _, k := range cl.Key {
				keys = append(keys, AttrNames[k])
			}
			meta := map[string]string{"Key": strings.Join(keys, " or "), "HP": fmt.Sprintf("%d + Con a level", cl.HP)}
			if cl.Casting != "" {
				trad := cl.Tradition
				if trad == "bloodline" || trad == "patron" {
					trad = "by " + trad
				}
				meta["Spells"] = cl.Casting + ", " + trad
			}
			p.Options = append(p.Options, dnd.Option{Id: cl.Id, Name: cl.Name, Summary: short(cl.Text, 150), Detail: cl.Text, Meta: meta, Recommended: true})
		}
		return p
	}, func(a dnd.Answer) error {
		if r.Class(one(a)) == nil {
			return fmt.Errorf("no class called %q", one(a))
		}
		c.Class = one(a)
		return nil
	})
	w.step("key", func() *dnd.Prompt {
		cl := r.Class(c.Class)
		if len(cl.Key) < 2 {
			c.Key = cl.Key[0]
			return nil
		}
		dis := map[string]string{}
		for _, a := range Attrs {
			if !has(cl.Key, a) {
				dis[a] = "not a " + cl.Name + " key attribute"
			}
		}
		return &dnd.Prompt{Kind: "select", Title: "Key attribute", Question: "Which is your key attribute?",
			Help: "Your class boosts it, and it sets your class DC.", Options: attrOptions(dis)}
	}, func(a dnd.Answer) error {
		if !has(r.Class(c.Class).Key, one(a)) {
			return fmt.Errorf("%s is not a key attribute of this class", one(a))
		}
		c.Key = one(a)
		return nil
	})
	w.featureChoices(1)
	w.step("deity", func() *dnd.Prompt {
		need := c.Class == "cleric" || c.Class == "champion"
		p := &dnd.Prompt{Kind: "select", Title: "Deity", Question: "Whom do you worship?", AllowSkip: !need,
			Help: "A cleric's or champion's deity sets their divine font, favored weapon, skill and edicts. Anyone may follow a god."}
		if !need {
			p.Help = "Optional: anyone may follow a god. A cleric's or champion's must."
		}
		for _, d := range r.Deities {
			meta := map[string]string{"Font": strings.Join(d.Font, " or "), "Skill": titleAll(d.Skill), "Weapon": titleAll(d.Weapons),
				"Domains": strings.Join(d.Domains, ", ")}
			p.Options = append(p.Options, dnd.Option{Id: d.Id, Name: d.Name, Summary: short(d.Text, 140),
				Detail: strings.TrimSpace(d.Text + "\nEdicts: " + d.Edicts + "\nAnathema: " + d.Anathema), Meta: meta})
		}
		return p
	}, func(a dnd.Answer) error {
		if r.Deity(one(a)) == nil {
			return fmt.Errorf("no deity called %q", one(a))
		}
		c.Deity = one(a)
		return nil
	})
	w.step("free-boosts", func() *dnd.Prompt {
		rec := []string{c.Key}
		if cl := r.Class(c.Class); cl != nil && c.Key == "" {
			rec = cl.Key[:1]
		}
		rec = append(rec, "con", "dex", "wis")
		return &dnd.Prompt{Kind: "multiselect", Title: "Four free boosts", Min: 4, Max: 4,
			Question: "Four boosts, to four different attributes.",
			Help:     "Your key attribute is boosted by your class already. Con (Hit Points), Dex (AC) and Wis (Perception and Will) help everyone.",
			Options:  attrOptions(nil, rec...)}
	}, func(a dnd.Answer) error {
		v, err := pickN(a, 4, "attributes")
		if err != nil {
			return err
		}
		c.FreeBoosts = v
		mods, _ := AttrMods(c, r)
		for _, x := range Attrs {
			if mods[x] > 4 {
				return fmt.Errorf("%s would be %s; +4 is the most at level 1", AttrNames[x], signed(mods[x]))
			}
		}
		return nil
	})
	w.skills()
	w.step("languages", func() *dnd.Prompt {
		anc := r.Ancestry(c.Ancestry)
		mods, _ := AttrMods(c, r)
		n := mods["int"]
		if anc == nil || n <= 0 {
			return nil
		}
		p := &dnd.Prompt{Kind: "multiselect", Title: "Languages", Min: 0, Max: n, AllowSkip: true,
			Question: fmt.Sprintf("You know %s. Your Intelligence adds %s.", humanList(titleAll2(anc.Languages)), plural(n, "language", "languages")),
			Help:     "Your ancestry lists the languages its people commonly learn."}
		for _, l := range append(append([]string{}, anc.MoreLanguages...), commonLanguages...) {
			if !has(anc.Languages, l) && !slices.ContainsFunc(p.Options, func(o dnd.Option) bool { return o.Id == l }) {
				p.Options = append(p.Options, dnd.Option{Id: l, Name: title(l), Recommended: has(anc.MoreLanguages, l)})
			}
		}
		return p
	}, func(a dnd.Answer) error {
		c.Languages = a.Values
		return nil
	})
	w.levelChoices(1)
	w.gear()
}

var commonLanguages = []string{"draconic", "dwarven", "elven", "fey", "gnomish", "goblin", "halfling", "jotun", "orcish", "sakvroth", "chthonian", "diabolic", "empyrean", "necril", "petran", "pyric", "sussuran", "thalassic"}

func nameOf(a *Ancestry) string {
	if a == nil {
		return "person"
	}
	return a.Name
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "one " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

func orList(attrs []string) string {
	out := []string{}
	for _, a := range attrs {
		out = append(out, AttrNames[a])
	}
	return strings.Join(out, " or ")
}

func titleAll(list []string) string { return strings.Join(titleAll2(list), ", ") }

func titleAll2(list []string) []string {
	out := []string{}
	for _, x := range list {
		out = append(out, title(strings.ReplaceAll(x, "-", " ")))
	}
	return out
}

func humanList(list []string) string {
	switch len(list) {
	case 0:
		return "no languages"
	case 1:
		return list[0]
	}
	return strings.Join(list[:len(list)-1], ", ") + " and " + list[len(list)-1]
}

// featureChoices asks what the class's features at a level ask picked: an
// arcane school, a bloodline, a fighter's weapon group.
func (w *walker) featureChoices(lv int) {
	r, c := w.r, w.c
	cl := r.Class(c.Class)
	if cl == nil {
		return
	}
	for _, ref := range cl.Features {
		if ref.Level != lv {
			continue
		}
		f := r.ClassFeature(ref.Id)
		if f == nil {
			continue
		}
		if f.Choose != "" {
			fid := f.Id
			w.step("feature-"+fid, func() *dnd.Prompt {
				p := &dnd.Prompt{Kind: "select", Title: f.Name, Question: "Choose your " + strings.ToLower(f.Name) + ".", Help: short(f.Text, 400)}
				for _, o := range r.Tagged(f.Choose) {
					meta := map[string]string{}
					if o.Tradition != "" && o.Tradition != "variable" {
						meta["Spells"] = o.Tradition
					}
					sk := []string{}
					for k := range o.Profs {
						if strings.HasPrefix(k, "skill:") {
							sk = append(sk, title(strings.TrimPrefix(k, "skill:")))
						}
					}
					sort.Strings(sk)
					if len(sk) > 0 {
						meta["Trained"] = strings.Join(sk, ", ")
					}
					p.Options = append(p.Options, dnd.Option{Id: o.Id, Name: strings.TrimPrefix(o.Name, "Bloodline: "),
						Summary: short(o.Text, 160), Detail: o.Text, Meta: meta, Recommended: true})
				}
				if len(p.Options) == 0 {
					return nil
				}
				return p
			}, func(a dnd.Answer) error {
				o := r.ClassFeature(one(a))
				if o == nil || !has(o.Tags, f.Choose) {
					return fmt.Errorf("%q is not a %s", one(a), strings.ToLower(f.Name))
				}
				c.Choices[fid] = o.Id
				return nil
			})
			if o := r.ClassFeature(c.Choices[fid]); o != nil && o.Tradition == "variable" {
				w.step("tradition", func() *dnd.Prompt {
					p := &dnd.Prompt{Kind: "select", Title: "Spell tradition", Question: "Which tradition does your blood draw on?",
						Help: "Your dragon's kind decides: arcane, divine, occult or primal."}
					for _, t := range []string{"arcane", "divine", "occult", "primal"} {
						p.Options = append(p.Options, dnd.Option{Id: t, Name: title(t), Summary: traditionHint[t], Recommended: t == "arcane"})
					}
					return p
				}, func(a dnd.Answer) error {
					if traditionHint[one(a)] == "" {
						return fmt.Errorf("no tradition called %q", one(a))
					}
					c.Choices["tradition"] = one(a)
					return nil
				})
			}
		}
		if f.Id == "fighter-weapon-mastery" {
			w.step("weapon-group", func() *dnd.Prompt {
				p := &dnd.Prompt{Kind: "select", Title: "Fighter weapon mastery", Question: "Which weapon group have you mastered?",
					Help: "You become a master with the simple and martial weapons of that group, and legendary at level 13."}
				for _, g := range weaponGroups(r) {
					p.Options = append(p.Options, dnd.Option{Id: g, Name: title(g), Recommended: g == "sword" || g == "axe" || g == "bow"})
				}
				return p
			}, func(a dnd.Answer) error {
				c.Choices["fighter-weapon-mastery"] = one(a)
				return nil
			})
		}
	}
}

var traditionHint = map[string]string{
	"arcane": "Logic and the laws of magic: force, transformation.",
	"divine": "Faith and the gods: healing, holy and unholy.",
	"occult": "The mind and the unexplained: illusion, the spirit.",
	"primal": "Nature and instinct: elements, beasts, plants.",
}

func weaponGroups(r *Rules) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, w := range r.Equipment.Weapons {
		if w.Group != "" && w.Level == 0 && !seen[w.Group] && w.Category != "advanced" {
			seen[w.Group] = true
			out = append(out, w.Group)
		}
	}
	sort.Strings(out)
	return out
}

// skills asks the class's trained skills: a fixed pick (a fighter's
// Acrobatics or Athletics), then as many more as the class gives plus Int.
func (w *walker) skills() {
	r, c := w.r, w.c
	w.step("class-skill", func() *dnd.Prompt {
		cl := r.Class(c.Class)
		if cl == nil || len(cl.SkillChoice) == 0 {
			return nil
		}
		p := &dnd.Prompt{Kind: "select", Title: "Class skill", Question: "Your class trains you in one of these."}
		for _, s := range cl.SkillChoice {
			p.Options = append(p.Options, dnd.Option{Id: s, Name: title(s), Summary: skillHint[s], Recommended: true})
		}
		return p
	}, func(a dnd.Answer) error {
		if !has(r.Class(c.Class).SkillChoice, one(a)) {
			return fmt.Errorf("%q is not one of the choices", one(a))
		}
		c.Skills = []string{one(a)}
		return nil
	})
	w.step("skills", func() *dnd.Prompt {
		cl := r.Class(c.Class)
		mods, _ := AttrMods(c, r)
		n := cl.TrainedMore + max(mods["int"], 0)
		// A skill already trained twice over (class and background) lets
		// you train another.
		rk := Ranks(c, r)
		trained := []string{}
		for _, s := range Skills {
			if rk["skill:"+s] > 0 {
				trained = append(trained, title(s))
			}
		}
		p := &dnd.Prompt{Kind: "multiselect", Title: "Trained skills", Min: n, Max: n,
			Question: fmt.Sprintf("Choose %s to be trained in.", plural(n, "more skill", "more skills")),
			Help:     fmt.Sprintf("Already trained: %s. %s gives %d, and your Intelligence %s.", strings.Join(trained, ", "), cl.Name, cl.TrainedMore, signed(max(mods["int"], 0)))}
		for _, s := range Skills {
			o := dnd.Option{Id: s, Name: title(s), Summary: skillHint[s], Meta: map[string]string{"Uses": AttrNames[SkillAttr[s]]}}
			if rk["skill:"+s] > 0 {
				o.Disabled, o.Reason = true, "already trained"
			} else if mods[SkillAttr[s]] >= 2 {
				o.Recommended = true
			}
			p.Options = append(p.Options, o)
		}
		return p
	}, func(a dnd.Answer) error {
		cl := r.Class(c.Class)
		mods, _ := AttrMods(c, r)
		n := cl.TrainedMore + max(mods["int"], 0)
		v, err := pickN(a, n, "skills")
		if err != nil {
			return err
		}
		rk := Ranks(c, r)
		for _, s := range v {
			if SkillAttr[s] == "" {
				return fmt.Errorf("no skill called %q", s)
			}
			if rk["skill:"+s] > 0 {
				return fmt.Errorf("you are already trained in %s", s)
			}
		}
		c.Skills = append(c.Skills, v...)
		return nil
	})
}

var skillHint = map[string]string{
	"acrobatics": "Balance, Tumble Through, Maneuver in Flight.", "arcana": "Recall Knowledge of magic and constructs; read magic.",
	"athletics": "Climb, Swim, Grapple, Shove, Trip.", "crafting": "Make and Repair items; alchemy.",
	"deception": "Lie, Feint, Create a Diversion, Impersonate.", "diplomacy": "Make an Impression, Request, Gather Information.",
	"intimidation": "Demoralize, Coerce.", "medicine": "Treat Wounds, Battle Medicine, Administer First Aid.",
	"nature": "Animals, plants, weather; Command an Animal.", "occultism": "The esoteric, spirits, aberrations.",
	"performance": "Perform to entertain or earn.", "religion": "Gods, undead, the divine.",
	"society": "Cultures, history, laws; decipher writing.", "stealth": "Hide, Sneak, Avoid Notice.",
	"survival": "Track, Sense Direction, Subsist.", "thievery": "Pick a Lock, Disable a Device, Steal, Palm.",
}

// levelChoices are a level's feats and spells (and, past level 1, its
// boosts and skill increase), in the order the sheet lists them.
func (w *walker) levelChoices(lv int) {
	r, c := w.r, w.c
	cl := r.Class(c.Class)
	if cl == nil {
		return
	}
	climb := func() *Climb { return c.ClimbAt(lv) }
	if lv > 1 && lv%5 == 0 {
		w.step(fmt.Sprintf("boosts-%d", lv), func() *dnd.Prompt {
			mods, partial := AttrMods(c, r)
			opts := attrOptions(nil)
			for i := range opts {
				a := opts[i].Id
				if mods[a] >= 4 {
					opts[i].Summary = "At +4 or more a boost is partial: two make +1."
					if partial[a] {
						opts[i].Summary = "Half way there: this boost makes +1."
						opts[i].Recommended = true
					}
				} else if a == c.Key || a == "con" || a == "dex" || a == "wis" {
					opts[i].Recommended = true
				}
			}
			return &dnd.Prompt{Kind: "multiselect", Title: fmt.Sprintf("Level %d boosts", lv), Min: 4, Max: 4,
				Question: "Boost four different attributes.", Help: "Each boost adds 1, or half of 1 to an attribute already at +4.", Options: opts}
		}, func(a dnd.Answer) error {
			v, err := pickN(a, 4, "attributes")
			if err != nil {
				return err
			}
			climb().Boosts = v
			return nil
		})
	}
	if has(cl.SkillUps, lv) {
		w.step(fmt.Sprintf("increase-%d", lv), func() *dnd.Prompt {
			rk := Ranks(c, r)
			// The increase being asked is not counted yet.
			if old := climb().Skill; old != "" {
				rk["skill:"+old]--
			}
			p := &dnd.Prompt{Kind: "select", Title: fmt.Sprintf("Level %d skill increase", lv), Question: "Raise one skill a rank.",
				Help: "Trained to expert from level 2, expert to master from level 7, master to legendary from 15; or train a new skill."}
			for _, s := range Skills {
				cur := rk["skill:"+s]
				o := dnd.Option{Id: s, Name: title(s), Summary: fmt.Sprintf("%s → %s", RankNames[cur], RankNames[min(cur+1, 4)]),
					Meta: map[string]string{"Uses": AttrNames[SkillAttr[s]]}}
				switch {
				case cur >= Legendary:
					o.Disabled, o.Reason = true, "already legendary"
				case cur == Expert && lv < 7:
					o.Disabled, o.Reason = true, "master from level 7"
				case cur == Master && lv < 15:
					o.Disabled, o.Reason = true, "legendary from level 15"
				default:
					o.Recommended = cur >= Trained
				}
				p.Options = append(p.Options, o)
			}
			return p
		}, func(a dnd.Answer) error {
			if SkillAttr[one(a)] == "" {
				return fmt.Errorf("no skill called %q", one(a))
			}
			climb().Skill = one(a)
			if Ranks(c, r)["skill:"+one(a)] > max(Legendary, 0) {
				return fmt.Errorf("%s is already legendary", one(a))
			}
			return nil
		})
	}
	if lv > 1 {
		w.featureChoices(lv)
	}
	slots := map[string][]int{"ancestry": cl.FeatLevels.Ancestry, "class": cl.FeatLevels.Class, "skill": cl.FeatLevels.Skill, "general": cl.FeatLevels.General}
	if lv == 1 {
		slots["class"] = append([]int{}, cl.FeatLevels.Class...)
	}
	queue := []string{}
	for _, slot := range []string{"ancestry", "class", "skill", "general"} {
		if has(slots[slot], lv) {
			queue = append(queue, slot)
		}
	}
	bonus := ""
	for i := 0; i < len(queue); i++ {
		slot, kind := queue[i], queue[i]
		if slot == "bonus" {
			kind = bonus
		}
		w.step(fmt.Sprintf("%s-feat-%d", slot, lv), func() *dnd.Prompt {
			label := map[string]string{"ancestry": "Ancestry feat", "class": "Class feat", "skill": "Skill feat", "general": "General feat"}[kind]
			if slot == "bonus" {
				label = "Extra " + strings.ToLower(label)
			}
			help := map[string]string{
				"ancestry": "A feat of your ancestry or heritage.",
				"class":    "A feat of your class (from level 2, an archetype's feats too).",
				"skill":    "A feat that makes a skill you are trained in do more.",
				"general":  "A general feat, or a skill feat.",
			}[kind]
			if slot == "bonus" {
				help = "The feat you just took gives you another: " + help
			}
			p := &dnd.Prompt{Kind: "select", Title: fmt.Sprintf("%s, level %d", label, lv), Question: "Choose " + article(label) + " " + strings.ToLower(label) + ".",
				Help: help, Options: featsFor(c, r, slot, kind, lv)}
			recommendFeats(p.Options)
			return p
		}, func(a dnd.Answer) error {
			f := r.Feat(one(a))
			if f == nil {
				return fmt.Errorf("no feat called %q", one(a))
			}
			ok := false
			for _, o := range featsFor(c, r, slot, kind, lv) {
				if o.Id == f.Id {
					if o.Disabled {
						return fmt.Errorf("%s %s", f.Name, o.Reason)
					}
					ok = true
				}
			}
			if !ok {
				return fmt.Errorf("%s is not a %s feat you can take at level %d", f.Name, kind, lv)
			}
			climb().Feats[slot] = f.Id
			return nil
		})
		if k := BonusFeats[climb().Feats[slot]]; k != "" && bonus == "" {
			bonus = k
			queue = append(queue, "bonus")
		}
		if id := climb().Feats[slot]; id == "canny-acumen" {
			w.step(fmt.Sprintf("canny-acumen-%d", lv), func() *dnd.Prompt {
				p := &dnd.Prompt{Kind: "select", Title: "Canny Acumen", Question: "Which becomes expert?"}
				for _, k := range []string{"fortitude", "reflex", "will", "perception"} {
					p.Options = append(p.Options, dnd.Option{Id: k, Name: title(k), Recommended: true})
				}
				return p
			}, func(a dnd.Answer) error {
				c.Choices["canny-acumen"] = one(a)
				return nil
			})
		}
	}
	w.spells(lv)
}

// spells asks for the spells a level adds to a repertoire or spellbook.
func (w *walker) spells(lv int) {
	r, c := w.r, w.c
	learn := SpellsToLearn(c.Class, lv)
	ranks := []int{}
	for k := range learn {
		ranks = append(ranks, k)
	}
	sort.Ints(ranks)
	for _, rank := range ranks {
		n, rank := learn[rank], rank
		w.step(fmt.Sprintf("spells-%d-%d", lv, rank), func() *dnd.Prompt {
			trad := Tradition(c, r)
			if trad == "" {
				return nil
			}
			known := map[string]bool{}
			for _, l := range c.Levels {
				if l.Level != lv {
					for _, s := range l.Spells {
						known[s] = true
					}
				}
			}
			what := map[int]string{0: "cantrips", -1: "spells for your book"}[rank]
			if what == "" {
				what = fmt.Sprintf("rank %d spells", rank)
			}
			title := "Cantrips"
			if rank != 0 {
				title = fmt.Sprintf("Rank %d spells", rank)
			}
			help := fmt.Sprintf("From the %s list.", trad)
			if rank == -1 {
				title, help = "Spellbook", fmt.Sprintf("Two %s spells of any rank you can cast.", trad)
			}
			p := &dnd.Prompt{Kind: "multiselect", Title: fmt.Sprintf("%s (level %d)", title, lv), Min: n, Max: n,
				Question: fmt.Sprintf("Learn %d %s.", n, what), Help: help}
			list := []*Spell{}
			if rank == -1 {
				top := (lv + 1) / 2
				for k := min(top, 9); k >= 1; k-- {
					list = append(list, r.SpellsFor(trad, k)...)
				}
			} else {
				list = r.SpellsFor(trad, rank)
			}
			for _, sp := range list {
				if known[sp.Id] {
					continue
				}
				meta := map[string]string{"Cast": castWords(sp.Cast)}
				if sp.Rank > 0 && !sp.Cantrip {
					meta["Rank"] = strconv.Itoa(sp.Rank)
				}
				if sp.Defense != "" {
					meta["Defense"] = sp.Defense
				}
				if len(sp.Damage) > 0 {
					meta["Damage"] = strings.Join(sp.Damage, ", ")
				}
				if sp.Range != "" {
					meta["Range"] = sp.Range
				}
				o := dnd.Option{Id: sp.Id, Name: sp.Name, Summary: short(sp.Text, 140), Detail: sp.Text, Meta: meta, Tags: spellTags(sp)}
				if sp.Rarity != "common" {
					o.Disabled, o.Reason = true, sp.Rarity+": only with the GM's leave"
				} else {
					o.Recommended = popularSpells[sp.Id]
				}
				p.Options = append(p.Options, o)
			}
			return p
		}, func(a dnd.Answer) error {
			v, err := pickN(a, n, "spells")
			if err != nil {
				return err
			}
			for _, id := range v {
				if r.Spell(id) == nil {
					return fmt.Errorf("no spell called %q", id)
				}
			}
			cl := c.ClimbAt(lv)
			// Spells of other ranks asked at this level are kept.
			keep := []string{}
			for _, id := range cl.Spells {
				if sp := r.Spell(id); sp != nil && spellRankKey(sp, rank) != rank {
					keep = append(keep, id)
				}
			}
			cl.Spells = append(keep, v...)
			return nil
		})
	}
}

func spellRankKey(sp *Spell, asked int) int {
	if asked == -1 {
		return -1
	}
	if sp.Cantrip {
		return 0
	}
	return sp.Rank
}

func spellTags(sp *Spell) []string {
	out := []string{}
	for _, t := range sp.Traits {
		if t != "concentrate" && t != "manipulate" && t != "cantrip" {
			out = append(out, t)
		}
	}
	if len(out) > 4 {
		out = out[:4]
	}
	return out
}

func castWords(n string) string {
	switch n {
	case "1":
		return "1 action"
	case "2":
		return "2 actions"
	case "3":
		return "3 actions"
	case "reaction":
		return "reaction"
	case "free":
		return "free action"
	}
	return n
}

// popularSpells are suggested first in a quick build.
var popularSpells = map[string]bool{
	"electric-arc": true, "shield": true, "detect-magic": true, "light": true, "telekinetic-projectile": true, "ignition": true,
	"frostbite": true, "daze": true, "vitality-lash": true, "guidance": true, "stabilize": true, "tangle-vine": true,
	"force-barrage": true, "fear": true, "heal": true, "bless": true, "sleep": true, "grease": true, "command": true,
	"soothe": true, "runic-weapon": true, "breathe-fire": true, "illusory-disguise": true, "sure-strike": true,
	"mystic-armor": true, "harm": true, "summon-animal": true, "gust-of-wind": true, "enfeeble": true,
	"fireball": true, "haste": true, "slow": true, "blindness": true, "invisibility": true, "dispel-magic": true,
	"mirror-image": true, "see-the-unseen": true, "resist-energy": true, "laughing-fit": true, "fly": true,
}

// gear asks armor, weapons and a shield, then spends the 15 gp a new
// character starts with, an adventurer's pack first.
func (w *walker) gear() {
	r, c := w.r, w.c
	rk := func() map[string]int { return Ranks(c, r) }
	w.step("armor", func() *dnd.Prompt {
		p := &dnd.Prompt{Kind: "select", Title: "Armor", Question: "What do you wear?",
			Help: "Armor you are trained in adds its bonus to AC; heavier armor caps your Dex and may slow you."}
		ranks := rk()
		mods, _ := AttrMods(c, r)
		best, bestAC := "", -1
		for _, a := range r.Equipment.Armor {
			if a.Level > 0 || a.Rarity != "common" || a.Category == "light-barding" || a.Category == "heavy" && a.Price > 15 {
				continue
			}
			o := dnd.Option{Id: a.Id, Name: a.Name, Summary: short(a.Text, 120),
				Meta: map[string]string{"AC": fmt.Sprintf("+%d", a.AC), "Dex cap": dexCapWord(a), "Price": priceWord(a.Price), "Category": a.Category}}
			if a.Strength > 0 {
				o.Meta["Strength"] = signed(a.Strength)
			}
			if ranks[a.Category] == 0 {
				o.Disabled, o.Reason = true, "not trained in "+a.Category+" armor"
			} else if ac := a.AC + min(mods["dex"], dexCapOf(a)); ac > bestAC && a.Price <= 8 {
				best, bestAC = a.Id, ac
			}
			p.Options = append(p.Options, o)
		}
		for i := range p.Options {
			p.Options[i].Recommended = p.Options[i].Id == best
		}
		return p
	}, func(a dnd.Answer) error {
		it := r.Item(one(a))
		if it == nil || it.AC == 0 && it.Category != "unarmored" {
			return fmt.Errorf("no armor called %q", one(a))
		}
		c.Armor = it.Id
		if it.Category == "unarmored" {
			c.Armor = it.Id
		}
		return nil
	})
	w.step("weapons", func() *dnd.Prompt {
		ranks := rk()
		mods, _ := AttrMods(c, r)
		p := &dnd.Prompt{Kind: "multiselect", Title: "Weapons", Min: 1, Max: 2,
			Question: "Choose one or two weapons.", Help: "Weapons you are trained in add your proficiency to the attack roll."}
		for _, it := range r.Equipment.Weapons {
			if it.Level > 0 || it.Rarity != "common" || it.Category == "advanced" || has(it.Traits, "consumable") || it.Group == "bomb" {
				continue
			}
			meta := map[string]string{"Damage": it.Damage + " " + it.DamageType, "Price": priceWord(it.Price), "Hands": handsWord(it.Hands)}
			if it.Range > 0 {
				meta["Range"] = fmt.Sprintf("%d ft", it.Range)
			}
			o := dnd.Option{Id: it.Id, Name: it.Name, Summary: strings.Join(it.Traits, ", "), Detail: it.Text, Meta: meta, Tags: []string{it.Category, it.Group}}
			if ranks[it.Category] == 0 {
				o.Disabled, o.Reason = true, "not trained in "+it.Category+" weapons"
			} else {
				o.Recommended = goodWeapon(c, it, mods)
			}
			p.Options = append(p.Options, o)
		}
		return p
	}, func(a dnd.Answer) error {
		if len(a.Values) == 0 || len(a.Values) > 2 {
			return fmt.Errorf("one or two weapons")
		}
		c.Weapons = nil
		for _, v := range a.Values {
			if it := r.Item(v); it == nil || it.Damage == "" {
				return fmt.Errorf("no weapon called %q", v)
			}
			c.Weapons = append(c.Weapons, v)
		}
		return nil
	})
	w.step("shield", func() *dnd.Prompt {
		p := &dnd.Prompt{Kind: "select", Title: "Shield", Question: "A shield?", AllowSkip: true,
			Help: "Raise a Shield for its bonus to AC; with Shield Block it soaks a hit."}
		for _, s := range r.Equipment.Shields {
			if s.Level > 0 || s.Rarity != "common" {
				continue
			}
			p.Options = append(p.Options, dnd.Option{Id: s.Id, Name: s.Name, Summary: short(s.Text, 120),
				Meta:        map[string]string{"AC": fmt.Sprintf("+%d", s.AC), "Hardness": strconv.Itoa(s.Hardness), "HP": strconv.Itoa(s.HP), "Price": priceWord(s.Price)},
				Recommended: s.Id == "steel-shield" && hasShieldBlock(c, r)})
		}
		return p
	}, func(a dnd.Answer) error {
		if r.Item(one(a)) == nil {
			return fmt.Errorf("no shield called %q", one(a))
		}
		c.Shield = one(a)
		return nil
	})
	// What is left of 15 gp, after the pack.
	spent := 0.0
	for _, id := range append(append([]string{c.Armor, c.Shield}, c.Weapons...), "adventurers-pack") {
		if it := r.Item(id); it != nil {
			spent += it.Price
		}
	}
	if len(c.Inventory) == 0 {
		c.Inventory = []string{"Adventurer's Pack"}
	}
	c.Coins = GPToCoins(max(15-spent, 0))
}

func hasShieldBlock(c *Character, r *Rules) bool {
	for _, f := range ClassFeatures(c, r) {
		if f.Id == "shield-block" {
			return true
		}
	}
	return false
}

func goodWeapon(c *Character, it *Item, mods map[string]int) bool {
	dexy := mods["dex"] > mods["str"]
	switch {
	case it.Range > 0:
		return dexy && (it.Id == "shortbow" || it.Id == "longbow" || it.Id == "crossbow") || it.Id == "javelin" && !dexy
	case dexy:
		return has(it.Traits, "finesse") && (it.Id == "rapier" || it.Id == "shortsword" || it.Id == "dagger" || it.Id == "whip")
	}
	return it.Id == "longsword" || it.Id == "greataxe" || it.Id == "warhammer" || it.Id == "mace" || it.Id == "spear" || it.Id == "greatsword" || it.Id == "staff"
}

func dexCapOf(a *Item) int {
	if a.Category == "unarmored" || a.DexCap == 0 && a.AC == 0 {
		return 99
	}
	return a.DexCap
}

func dexCapWord(a *Item) string {
	if dexCapOf(a) >= 99 {
		return "none"
	}
	return signed(a.DexCap)
}

func handsWord(h string) string {
	switch h {
	case "held-in-one-hand":
		return "1"
	case "held-in-two-hands":
		return "2"
	case "held-in-one-plus-hands":
		return "1+"
	}
	return h
}

func priceWord(gp float64) string {
	switch {
	case gp == 0:
		return "—"
	case gp < 0.1:
		return fmt.Sprintf("%d cp", int(gp*100+0.5))
	case gp < 1:
		return fmt.Sprintf("%d sp", int(gp*10+0.5))
	}
	return strconv.FormatFloat(gp, 'f', -1, 64) + " gp"
}

// ---- level up -------------------------------------------------------------------------

// climb asks one level's choices.
func (w *walker) climb(lv int) {
	w.levelChoices(lv)
}

// LevelUp walks the next levels' choices for a character.
func LevelUp(r *Rules, c *Character, levels int, answers Answers, auto bool, seed int64) *Flow {
	if answers == nil {
		answers = Answers{}
	}
	if levels < 1 {
		levels = 1
	}
	before := Compute(cloneChar(c), r)
	w := &walker{r: r, c: c, answers: answers, auto: auto, rng: rand.New(rand.NewSource(seed))}
	if c.Choices == nil {
		c.Choices = map[string]string{}
	}
	from := c.Level
	for lv := from + 1; lv <= min(from+levels, 20) && w.next == nil; lv++ {
		c.Level = lv
		w.climb(lv)
	}
	f := &Flow{Character: c, Next: w.next, Asked: w.asked, Done: w.next == nil}
	if f.Done {
		f.Gained = gained(before, Compute(c, r))
	} else {
		c.Level = from
	}
	return f
}

func cloneChar(c *Character) *Character {
	x := *c
	x.Levels = append([]Climb{}, c.Levels...)
	return &x
}

// gained says what a level-up came to.
func gained(a, b *Sheet) []string {
	out := []string{}
	num := func(name string, x, y int, show func(int) string) {
		if x != y {
			out = append(out, fmt.Sprintf("%s %s to %s", name, show(x), show(y)))
		}
	}
	plain := strconv.Itoa
	num("Hit Points", a.HPMax, b.HPMax, plain)
	num("AC", a.AC.Bonus, b.AC.Bonus, plain)
	num("Perception", a.Perception.Bonus, b.Perception.Bonus, signed)
	for i := range b.Saves {
		if i < len(a.Saves) {
			num(b.Saves[i].Name, a.Saves[i].Bonus, b.Saves[i].Bonus, signed)
		}
	}
	num("Class DC", a.ClassDC.Bonus, b.ClassDC.Bonus, plain)
	for _, at := range Attrs {
		num(AttrNames[at], a.Attrs[at], b.Attrs[at], signed)
	}
	if a.Casting != nil && b.Casting != nil {
		num("Spell DC", a.Casting.DC, b.Casting.DC, plain)
		if b.Casting.MaxRank > a.Casting.MaxRank {
			out = append(out, fmt.Sprintf("rank %d spells", b.Casting.MaxRank))
		}
	}
	feats := map[string]bool{}
	for _, f := range a.Feats {
		feats[f.Id] = true
	}
	for _, f := range b.Feats {
		if !feats[f.Id] {
			out = append(out, f.Name+" ("+f.From+" feat)")
		}
	}
	feat := map[string]bool{}
	for _, f := range a.Features {
		feat[f.Id] = true
	}
	for _, f := range b.Features {
		if !feat[f.Id] {
			out = append(out, f.Name)
		}
	}
	return out
}

// recommendFeats stars the feats a quick build picks among: the newest ones
// open to you (the highest level, which do the most), never an archetype's,
// which only suit a character built toward them.
func recommendFeats(opts []dnd.Option) {
	level := func(o dnd.Option) int { n, _ := strconv.Atoi(o.Meta["Level"]); return n }
	top := 0
	for _, o := range opts {
		if !o.Disabled && !slices.Contains(o.Tags, "archetype") {
			top = max(top, level(o))
		}
	}
	n := 0
	for lv := top; lv >= 0 && n < 6; lv-- {
		for i := range opts {
			o := &opts[i]
			if level(*o) == lv && !o.Disabled && !slices.Contains(o.Tags, "archetype") && n < 8 {
				o.Recommended = true
				n++
			}
		}
	}
}
