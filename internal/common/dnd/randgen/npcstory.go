package randgen

import (
	"hash/fnv"
	"math/rand/v2"
	"strconv"
	"strings"
)

// ---- characters with a story -------------------------------------------------
//
// The NPC generator's richer sibling: someone with a past, a present trouble,
// a quirk to play, a voice to put on and a secret to keep. The tables are in
// npcstorytables.go, one set per theme over a common set.
//
// Two things make it read as a person rather than a column of rolls:
//
//  1. A small cast is rolled first - a home place, a faction, someone from
//     their past, an object they keep - and every part draws on it, so the
//     sister in the backstory is the sister in the secret.
//  2. Each part has its own seed. The character's seed (Item.Seed, or the
//     "npcseed" option) fixes the cast; "vary.<part>" moves one part to
//     another roll, so the DM can keep the backstory and roll a new secret.
//     The parts are: name, look, backstory, situation, wants, quirk, voice,
//     secret.

// NpcStoryParts are the parts a client may roll again on their own, in the
// order the body lists them.
var NpcStoryParts = []string{"name", "look", "backstory", "situation", "wants", "quirk", "voice", "secret"}

// pronouns, and the verbs that agree with them.
type pronouns struct {
	they, them, their, theirs, self string
	is, was, has, does, s, es        string
}

var (
	pronShe  = pronouns{"she", "her", "her", "hers", "herself", "is", "was", "has", "does", "s", "es"}
	pronHe   = pronouns{"he", "him", "his", "his", "himself", "is", "was", "has", "does", "s", "es"}
	pronThey = pronouns{"they", "them", "their", "theirs", "themself", "are", "were", "have", "do", "", ""}
)

// storyCast is who and what a character's parts are about.
type storyCast struct {
	theme  *storyTheme
	name   string
	first  string
	race   string
	gender string // woman, man or person
	age    string
	job    string
	pr     pronouns
	place  string
	place2 string // somewhere else they have been
	fact   string
	object string
	// someone from their past
	other    string
	ofirst   string
	rel      string // her sister, his old captain
	relWord  string // sister, old captain
	opr      pronouns
	attitude string
}

func partSeed(seed uint64, part string, vary int) *rand.Rand {
	h := fnv.New64a()
	h.Write([]byte(part))
	return rand.New(rand.NewPCG(seed^h.Sum64(), uint64(vary)*0x9e3779b97f4a7c15+1))
}

// part is a context whose randomness is this character's for one part.
func (c *ctx) part(seed uint64, name string) *ctx {
	v, _ := strconv.Atoi(c.opt("vary." + name))
	return &ctx{r: partSeed(seed, name, v), rs: c.rs, opts: c.opts, game: c.game}
}

func (c *ctx) storyTheme() *storyTheme {
	id := c.opt("theme")
	for i := range storyThemes {
		if storyThemes[i].id == id {
			return &storyThemes[i]
		}
	}
	return &storyThemes[c.r.IntN(len(storyThemes))]
}

// mix picks from a theme's own list most of the time, and from the common
// one otherwise, so a theme has its colour without every line being on the
// nose.
func (c *ctx) mix(own, common []string, ownPct int) string {
	if len(own) > 0 && (len(common) == 0 || c.chance(ownPct)) {
		return c.pick(own)
	}
	return c.pick(common)
}

func (c *ctx) storyGender() (string, pronouns) {
	switch c.opt("gender") {
	case "woman":
		return "woman", pronShe
	case "man":
		return "man", pronHe
	case "person":
		return "person", pronThey
	}
	switch c.weighted([]string{"woman", "man", "person"}, []int{46, 46, 8}) {
	case "woman":
		return "woman", pronShe
	case "man":
		return "man", pronHe
	}
	return "person", pronThey
}

// relation picks someone from the past and what they were to the character.
func (c *ctx) relation(g string) (string, pronouns) {
	r := storyRelations[c.r.IntN(len(storyRelations))]
	var w string
	switch g {
	case "woman":
		w = r.f
	case "man":
		w = r.m
	default:
		w = r.n
	}
	pr := pronThey
	switch g {
	case "woman":
		pr = pronShe
	case "man":
		pr = pronHe
	}
	return w, pr
}

func (c *ctx) storyCore(seed uint64) *storyCast {
	k := c.part(seed, "core")
	th := k.storyTheme()
	s := &storyCast{theme: th}
	s.gender, s.pr = k.storyGender()
	s.race = c.opt("race")
	if s.race == "" || s.race == "any" {
		races := k.raceNames()
		if k.chance(40) && contains(races, "Human") {
			s.race = "Human"
		} else {
			s.race = k.pick(races)
		}
	}
	s.age = k.pick(npcAges)
	s.job = k.pick(th.jobs)
	if j := strings.TrimSpace(c.opt("job")); j != "" {
		s.job = j
	}
	s.job = genderedJob(s.job, s.gender)
	s.place = k.placeName(th)
	if h := strings.TrimSpace(c.opt("home")); h != "" {
		s.place = h
	}
	s.place2 = k.placeName(&storyThemes[k.r.IntN(len(storyThemes))])
	for s.place2 == s.place {
		s.place2 = k.placeName(&storyThemes[k.r.IntN(len(storyThemes))])
	}
	s.fact = k.pick(th.factions)
	s.object = k.mix(th.objects, storyObjects, 60)
	og := k.weighted([]string{"woman", "man", "person"}, []int{46, 46, 8})
	s.relWord, s.opr = k.relation(og)
	s.other = k.npcName(k.pick(k.raceNames()))
	if k.chance(40) {
		s.other = k.npcName(s.race)
	}
	s.ofirst = strings.Fields(s.other)[0]
	s.rel = s.pr.their + " " + s.relWord
	s.attitude = k.weighted([]string{"hostile", "wary", "neutral", "friendly", "helpful"}, []int{1, 4, 5, 4, 2})
	n := c.part(seed, "name")
	s.name = n.npcName(s.race)
	s.first = strings.Fields(s.name)[0]
	return s
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func (c *ctx) placeName(th *storyTheme) string {
	if len(th.placeA) == 0 {
		return "Thornwick"
	}
	a, b := c.pick(th.placeA), c.pick(th.placeB)
	// "Saint " + "minster" is two words, each with its capital.
	if strings.HasSuffix(a, " ") {
		b = capital(b)
	}
	return a + b
}

// fill answers a template's {tokens} from the cast. Tokens starting with o
// are the other person's: {othey}, {ois}, {os}.
func (s *storyCast) fill(t string) string {
	p, o := s.pr, s.opr
	r := strings.NewReplacer(
		"{name}", s.name, "{first}", s.first, "{race}", strings.ToLower(s.race),
		"{job}", s.job, "{ajob}", s.ajob(),
		"{place}", s.place, "{place2}", s.place2, "{faction}", s.fact, "{object}", s.object,
		"{other}", s.other, "{ofirst}", s.ofirst, "{rel}", s.rel, "{relword}", s.relWord,
		"{Object_cap}", capital(s.object), "{Rel_cap}", capital(s.rel), "{Faction_cap}", capital(s.fact), "{Other}", s.other,
		"{They}", capital(p.they), "{Their}", capital(p.their),
		"{they}", p.they, "{them}", p.them, "{their}", p.their, "{theirs}", p.theirs, "{self}", p.self,
		"{is}", p.is, "{was}", p.was, "{has}", p.has, "{does}", p.does, "{s}", p.s, "{es}", p.es,
		"{oThey}", capital(o.they), "{othey}", o.they, "{othem}", o.them, "{otheir}", o.their,
		"{ois}", o.is, "{owas}", o.was, "{ohas}", o.has, "{os}", o.s,
	)
	return r.Replace(t)
}

func (c *ctx) line(s *storyCast, own, common []string, ownPct int) string {
	return sentence(s.fill(c.mix(own, common, ownPct)))
}

// sentence makes a line start with a capital and end with a stop.
func sentence(t string) string {
	t = strings.TrimSpace(t)
	if t == "" {
		return t
	}
	t = capital(t)
	// A closing quote ends a sentence only when what it closes does.
	end := strings.TrimRight(t, "\"'”’")
	if end != "" && strings.ContainsAny(end[len(end)-1:], ".!?") {
		return t
	}
	return t + "."
}

func (c *ctx) storyBackstory(s *storyCast) string {
	th := s.theme
	parts := []string{
		c.line(s, th.origins, storyOrigins, 65),
		c.line(s, th.turns, storyTurns, 60),
	}
	if c.chance(45) {
		parts = append(parts, c.line(s, nil, storyAfters, 0))
	}
	parts = append(parts, c.line(s, th.nows, storyNows, 60))
	return strings.Join(parts, " ")
}

func (c *ctx) storyVoice(s *storyCast) string {
	v := sentence(s.fill(c.pick(voiceDeliveries))) + " " + sentence(s.fill(c.pick(voiceHabits)))
	phrase := c.mix(s.theme.phrases, voicePhrases, 70)
	return v + " Often says: “" + s.fill(phrase) + "”"
}

func (c *ctx) storyLook(s *storyCast) string {
	return sentence(s.fill(c.pick(lookBuilds))) + " " + sentence(s.fill(c.mix(s.theme.looks, lookDetails, 50)))
}

func runNpcStory(c *ctx) Item {
	seed, _ := strconv.ParseUint(c.opt("npcseed"), 10, 64)
	if seed == 0 {
		// 53 bits: the seed goes through a browser, whose numbers stop
		// being exact above 2^53, and comes back to roll one part again.
		seed = c.r.Uint64()>>11 | 1
	}
	s := c.storyCore(seed)
	th := s.theme
	look := c.part(seed, "look").storyLook(s)
	back := c.part(seed, "backstory").storyBackstory(s)
	now := c.part(seed, "situation").line(s, th.situations, storySituations, 65)
	wants := c.part(seed, "wants").line(s, th.wants, storyWants, 50)
	quirk := c.part(seed, "quirk").line(s, th.quirks, storyQuirks, 40)
	voice := c.part(seed, "voice").storyVoice(s)
	secret := c.part(seed, "secret").line(s, th.secrets, storySecrets, 60)

	people := strings.ToLower(s.race) + " " + s.gender
	summary := capital(s.age) + " " + people + ", " + s.job + " of " + s.place
	return Item{
		Title:   s.name,
		Summary: summary,
		Body: fields(
			"Theme", th.label,
			"Race", s.race,
			"Occupation", s.job,
			"Age", s.age,
			"Home", s.place,
			"Look", look,
			"Backstory", back,
			"Right now", now,
			"Wants", wants,
			"Quirk", quirk,
			"Voice", voice,
			"Secret", secret,
			"Attitude", s.attitude,
		),
		Tags:  []string{"npc"},
		Props: map[string]string{"RACE": s.race},
		Seed:  seed,
	}
}

func storyThemeChoices() []Choice {
	out := []Choice{{Value: "any", Label: "Any theme"}}
	for _, t := range storyThemes {
		out = append(out, Choice{Value: t.id, Label: t.label})
	}
	return out
}

// storyNpc is a character with a story for another generator (a tavern's
// bartender and patrons): its own seed from this run, in a theme, with a job
// when one is given.
func (c *ctx) storyNpc(theme, job string) Item { return c.storyNpcAt(theme, job, "") }

// storyNpcAt is storyNpc for someone whose home is given.
func (c *ctx) storyNpcAt(theme, job, home string) Item {
	opts := map[string]string{"theme": theme, "race": "any", "gender": "any", "job": job, "home": home,
		"npcseed": strconv.FormatUint(c.r.Uint64()>>11|1, 10)}
	return runNpcStory(&ctx{r: c.r, rs: c.rs, opts: opts, game: c.game})
}

// ajob is the job with its article: "a smuggler", but "the keeper of the
// Rusty Kettle", there being one.
func (s *storyCast) ajob() string {
	if strings.Contains(s.job, " of ") {
		return "the " + s.job
	}
	return article(s.job)
}

// Jobs whose names say who does them, as each would be called.
var genderedJobs = map[string][3]string{ // woman, man, anyone
	"lady's maid":        {"lady's maid", "valet", "personal attendant"},
	"valet":              {"lady's maid", "valet", "personal attendant"},
	"war widow":          {"war widow", "war widower", "war widow"},
	"village wise-woman": {"village wise-woman", "village wise-man", "village wise one"},
	"midwife":            {"midwife", "midwife", "midwife"},
}

func genderedJob(job, gender string) string {
	g, ok := genderedJobs[job]
	if !ok {
		return job
	}
	switch gender {
	case "woman":
		return g[0]
	case "man":
		return g[1]
	}
	return g[2]
}
