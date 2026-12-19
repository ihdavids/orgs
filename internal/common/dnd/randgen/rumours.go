package randgen

import (
	"strings"
)

// ---- the rumour mill -------------------------------------------------------------
//
// Rumours as a table hears them, each with what is really so. Every rumour is
// true, false or dangerously half-true, and the DM is told which:
//
//   - true: the rumour, and the detail that makes it useful;
//   - false: what really happened, and who started the story and why;
//   - half-true: which part holds, which does not, and what believing the
//     rest will cost.
//
// A rumour is a kernel (rumourtables.go) - a claim with its three realities -
// filled from a small local cast: two named people, a place nearby, a spot in
// it, a faction, a creature and a thing. The opener, the teller and the
// reason or the danger are rolled on their own tables, so the same kernel
// rarely comes round the same way twice. The tavern's gossip is this mill.

// Rumour is one rumour.
type Rumour struct {
	Told   string `json:"told"`   // what is said, as said
	Source string `json:"source"` // who is saying it
	Truth  string `json:"truth"`  // true, false or half
	Really string `json:"really"` // what is actually so
	Why    string `json:"why,omitempty"`
	Hook   string `json:"hook,omitempty"` // what the party could do with it
	Topic  string `json:"topic"`
}

type rumourKernel struct {
	topic string
	told  string // the claim, as it would follow "they say"
	yes   string // what is so, when it is true
	no    string // what is so, when it is false
	half  string // what is so, when it is half true
}

// rumourCast is what the kernels are filled from.
type rumourCast struct {
	who, who2       string // "Odo Brannock, the miller"
	whoName, who2Nm string
	place, spot     string
	faction         string
	beast, thing    string
	num             string
	when            string
	// The rumour as told did not name them: the first mention in what is
	// really so says who they are.
	introduce, introduce2 bool
}

func (c *ctx) rumourCastFor(th *storyTheme, place string) *rumourCast {
	rc := &rumourCast{place: place}
	if rc.place == "" {
		rc.place = c.placeName(th)
	}
	n1, n2 := c.npcName(""), c.npcName("")
	rc.whoName, rc.who2Nm = n1, n2
	rc.who = n1 + ", " + c.mix(rumourRoles, th.jobs, 60)
	rc.who2 = n2 + ", " + c.mix(rumourRoles, th.jobs, 60)
	if !strings.HasPrefix(strings.SplitN(rc.who, ", ", 2)[1], "the ") {
		rc.who = n1 + ", " + article(strings.SplitN(rc.who, ", ", 2)[1])
	}
	if !strings.HasPrefix(strings.SplitN(rc.who2, ", ", 2)[1], "the ") {
		rc.who2 = n2 + ", " + article(strings.SplitN(rc.who2, ", ", 2)[1])
	}
	rc.spot = c.pick(rumourSpots)
	rc.faction = c.pick(th.factions)
	rc.beast = c.pick(rumourBeasts)
	rc.thing = c.mix(th.objects, storyObjects, 50)
	rc.num = c.pick([]string{"three", "four", "five", "six", "seven", "a dozen", "nine", "twenty"})
	rc.when = c.pick(rumourWhens)
	return rc
}

func (rc *rumourCast) fill(t string) string {
	first := func(n string) string { return strings.Fields(n)[0] }
	if rc.introduce && strings.Contains(t, "{whoName}") {
		t = strings.Replace(t, "{whoName}", rc.who, 1)
	}
	if rc.introduce2 && strings.Contains(t, "{who2Name}") {
		t = strings.Replace(t, "{who2Name}", rc.who2, 1)
	}
	return strings.NewReplacer(
		"{who}", rc.who, "{who2}", rc.who2, "{whoName}", first(rc.whoName), "{who2Name}", first(rc.who2Nm),
		"{place}", rc.place, "{spot}", rc.spot, "{faction}", rc.faction, "{Faction}", capital(rc.faction),
		"{beast}", rc.beast, "{thing}", rc.thing, "{num}", rc.num, "{when}", rc.when,
	).Replace(t)
}

func (c *ctx) rumour(th *storyTheme, place, truth string) Rumour {
	rc := c.rumourCastFor(th, place)
	// Not the same story twice in one run (a tavern's gossip, a page of rumours).
	if c.seen == nil {
		c.seen = map[int]bool{}
	}
	ki := c.r.IntN(len(rumourKernels))
	for tries := 0; c.seen[ki] && tries < 20; tries++ {
		ki = c.r.IntN(len(rumourKernels))
	}
	c.seen[ki] = true
	k := rumourKernels[ki]
	if truth == "" || truth == "any" {
		truth = c.weighted([]string{"true", "false", "half"}, []int{36, 34, 30})
	}
	claim := rc.fill(k.told)
	rc.introduce = !strings.Contains(k.told, "{who}")
	rc.introduce2 = !strings.Contains(k.told, "{who2}")
	told := c.pick(rumourOpeners) + " " + claim
	told = strings.TrimSpace(told)
	if !strings.HasSuffix(told, ".") && !strings.HasSuffix(told, "!") && !strings.HasSuffix(told, "?") {
		told += "."
	}
	r := Rumour{Told: capital(told), Source: capital(c.pick(rumourSources)), Truth: truth, Topic: k.topic}
	// A line that names the rumour's person by first name only fits a
	// rumour that is about them; otherwise it would name a stranger.
	about := strings.Contains(k.told, "{who}")
	fits := func(list []string) []string {
		out := []string{}
		for _, l := range list {
			if about || !strings.Contains(l, "{whoName}") {
				out = append(out, l)
			}
		}
		return out
	}
	switch truth {
	case "true":
		r.Really = sentence(rc.fill(k.yes))
		r.Hook = sentence(rc.fill(c.pick(fits(rumourTrueHooks))))
	case "false":
		r.Really = sentence(rc.fill(k.no))
		r.Why = sentence(rc.fill(c.pick(fits(rumourLies))))
		r.Hook = sentence(rc.fill(c.pick(fits(rumourFalseHooks))))
	default:
		r.Really = sentence(rc.fill(k.half))
		r.Why = sentence(rc.fill(c.pick(fits(rumourDangers))))
	}
	return r
}

func rumourBody(r Rumour) string {
	label := map[string]string{"true": "True", "false": "False", "half": "Half-true"}[r.Truth]
	why := "Why"
	if r.Truth == "half" {
		why = "Danger"
	}
	return fields("Heard from", r.Source, "Truth", label, "Really", r.Really, why, r.Why, "Hook", r.Hook)
}

func runRumour(c *ctx) Item {
	th := c.storyTheme()
	r := c.rumour(th, c.opt("place"), c.opt("truth"))
	label := map[string]string{"true": "true", "false": "false", "half": "half-true"}[r.Truth]
	return Item{Title: r.Told, Summary: r.Source + " · " + label, Body: rumourBody(r), Tags: []string{"rumour", label}, Data: r}
}
