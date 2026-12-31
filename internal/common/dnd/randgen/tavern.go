package randgen

import (
	"fmt"
	"strconv"
	"strings"
)

// ---- taverns with people in them ------------------------------------------------
//
// A tavern for the DM screen's forge: a name and a sign, what it looks, sounds
// and smells like, what it is known for, a menu with prices, the bartender as
// a whole character with a story, the patrons with their quirks (a few of
// them whole characters too), gossip from the rumour mill - each rumour true,
// false or half-true - and what is going wrong today.
//
// Saving it (internal/app/orgs/dndtavern.go) writes one heading in
// taverns.org with its people under it, tagged with the tavern's Slug, so the
// roster knows where each was met.

// MenuLine is one thing on the board.
type MenuLine struct {
	Name  string `json:"name"`
	Price string `json:"price"`
	Note  string `json:"note,omitempty"`
}

// TavernPatron is someone in the room.
type TavernPatron struct {
	Who   string `json:"who"`
	Doing string `json:"doing"`
	Quirk string `json:"quirk"`
	Npc   *Item  `json:"npc,omitempty"` // a whole character, for the interesting ones
}

// Tavern is a tavern.
type Tavern struct {
	Name      string         `json:"name"`
	Slug      string         `json:"slug"` // the tag its people are filed under
	Theme     string         `json:"theme"`
	ThemeName string         `json:"themeName"`
	Place     string         `json:"place"`
	Quality   string         `json:"quality"`
	Prices    string         `json:"prices"`
	Sign      string         `json:"sign"`
	Sight     string         `json:"sight"`
	Sound     string         `json:"sound"`
	Smell     string         `json:"smell"`
	Known     string         `json:"known"`
	Food      []MenuLine     `json:"food"`
	Drink     []MenuLine     `json:"drink"`
	Bartender Item           `json:"bartender"`
	Staff     []string       `json:"staff"`
	Patrons   []TavernPatron `json:"patrons"`
	Gossip    []Rumour       `json:"gossip"`
	Trouble   []string       `json:"trouble"`
	Tonight   string         `json:"tonight"`
}

var tavernQualities = []string{"squalid", "poor", "modest", "comfortable", "wealthy"}

func (c *ctx) tavernTitle(th *storyTheme) string {
	adj := c.mix(th.tavernAdjs(), tavernAdjectives, 25)
	noun := c.mix(th.tavernNouns(), tavernNouns, 30)
	switch c.r.IntN(9) {
	case 0, 1:
		return "The " + capital(adj) + " " + capital(noun)
	case 2:
		return "The " + capital(noun) + " and " + capital(c.pick(tavernNouns))
	case 3:
		return "The " + capital(noun) + "'s " + capital(c.pick(tavernParts))
	case 4:
		return strings.Fields(c.npcName(""))[0] + "'s " + capital(c.pick(tavernPlaces))
	case 5:
		return "The " + capital(c.pick(tavernNumbers)) + " " + capital(c.pick(tavernPlurals))
	case 6:
		return "The " + capital(noun) + " in the " + capital(c.pick(tavernWheres))
	case 7:
		return capital(c.pick(tavernOddNames))
	}
	return "The " + capital(adj) + " " + capital(c.pick(tavernPlaces))
}

func tavernSlug(name string) string {
	n := strings.TrimPrefix(strings.ToLower(name), "the ")
	var b strings.Builder
	under := false
	for _, r := range n {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
			under = false
		case r == '\'':
		default:
			if !under && b.Len() > 0 {
				b.WriteByte('_')
				under = true
			}
		}
	}
	return strings.Trim(b.String(), "_")
}

// The price of a thing in the game's money. Daggerheart counts gold in
// handfuls, bags and chests, and a night's food and drink is part of a
// handful: a price there is a word of how dear it is, not coins.
func (c *ctx) price(quality string, base int) string {
	if c.game != "daggerheart" {
		return tavernPrice(quality, base)
	}
	cp := float64(base) * map[string]float64{"squalid": 0.3, "poor": 0.6, "modest": 1, "comfortable": 1.8, "wealthy": 4}[quality]
	switch {
	case cp >= 120:
		return "dear"
	case cp >= 40:
		return "a fair coin"
	case cp >= 12:
		return "a few coins"
	}
	return "cheap"
}

func tavernPrice(quality string, base int) string {
	mult := map[string]float64{"squalid": 0.3, "poor": 0.6, "modest": 1, "comfortable": 1.8, "wealthy": 4}[quality]
	cp := int(float64(base) * mult)
	if cp < 1 {
		cp = 1
	}
	switch {
	case cp >= 100 && cp%100 == 0:
		return fmt.Sprintf("%d gp", cp/100)
	case cp >= 100:
		return fmt.Sprintf("%d gp %d sp", cp/100, (cp%100)/10)
	case cp >= 10:
		return fmt.Sprintf("%d sp", cp/10)
	}
	return fmt.Sprintf("%d cp", cp)
}

func (c *ctx) tavernDish(th *storyTheme, quality string) MenuLine {
	var name string
	switch {
	case c.chance(30) && len(th.dishes()) > 0:
		name = c.pick(th.dishes())
	case c.chance(25):
		name = capital(c.pick(dishSignatures))
	default:
		name = capital(c.pick(dishPreps)) + " " + c.pick(dishBases) + " " + c.pick(dishSides)
	}
	n := ""
	if c.chance(45) {
		n = capital(c.pick(dishNotes))
	}
	return MenuLine{Name: name, Price: c.price(quality, c.between(3, 14)*5), Note: n}
}

func (c *ctx) tavernDrink(th *storyTheme, quality string) MenuLine {
	kind := c.pick(drinkKinds)
	var name string
	switch c.r.IntN(4) {
	case 0:
		name = title(c.pick(drinkNames)) + " " + kind
	case 1:
		name = strings.Fields(c.npcName(""))[0] + "'s " + capital(c.pick(drinkAdjs)) + " " + kind
	case 2:
		name = "House " + kind + ", " + c.pick(drinkAdjs)
	default:
		name = capital(c.pick(drinkAdjs)) + " " + title(c.pick(drinkNames)) + " " + kind
	}
	return MenuLine{Name: name, Price: c.price(quality, c.between(1, 8)*2), Note: capital(c.pick(drinkNotes))}
}

func (c *ctx) tavern() Tavern {
	th := c.storyTheme()
	quality := c.opt("quality")
	if quality == "" || quality == "any" {
		quality = c.weighted(tavernQualities, []int{1, 3, 5, 3, 1})
	}
	name := c.tavernTitle(th)
	t := Tavern{Name: name, Slug: tavernSlug(name), Theme: th.id, ThemeName: th.label, Place: c.placeName(th), Quality: quality}
	room := map[string]string{"squalid": "a cot in the common room for 1 cp", "poor": "a room for 1 sp", "modest": "a room for 5 sp",
		"comfortable": "a room for 8 sp", "wealthy": "a suite for 2 gp"}[quality]
	t.Prices = capital(room) + "; a meal for " + tavernPrice(quality, 30)
	if c.game == "daggerheart" {
		room = map[string]string{"squalid": "a cot in the common room for a copper or two", "poor": "a room for a few coins",
			"modest": "a room and a meal from a handful of gold", "comfortable": "a good room, paid from a handful of gold",
			"wealthy": "a suite that eats a whole handful of gold"}[quality]
		t.Prices = capital(room) + "; a meal is " + c.price(quality, 30)
	}
	t.Sign = sentence(c.pick(tavernSigns))
	t.Sight = sentence(c.mix(nil, tavernSights[quality], 0) + ". " + capital(c.pick(tavernSightDetails)))
	t.Sound = sentence(c.pick(tavernSounds))
	t.Smell = sentence(c.pick(tavernSmells))
	t.Known = sentence(c.pick(tavernKnownFor))
	for i := c.between(3, 5); i > 0; i-- {
		t.Food = append(t.Food, c.tavernDish(th, quality))
	}
	for i := c.between(3, 4); i > 0; i-- {
		t.Drink = append(t.Drink, c.tavernDrink(th, quality))
	}
	// "keeper of the Honest Tap": the name's own "The" is lower case mid-sentence.
	job := c.pick([]string{"bartender", "innkeeper", "tavern keeper", "keeper of " + strings.Replace(name, "The ", "the ", 1), "barkeep"})
	t.Bartender = c.storyNpcAt(th.id, job, t.Place)
	for i := c.between(1, 3); i > 0; i-- {
		t.Staff = append(t.Staff, sentence(capital(c.pick(tavernStaff))))
	}
	count := c.optInt("patrons", 6, 2, 12)
	// Nobody in the room shares a trade: a theme's own and everyone's, mixed.
	jobs := c.pickN(append(append([]string{}, th.jobs...), c.pickN(occupations, 12)...), count)
	npcs := c.optInt("npcs", 2, 0, 5)
	for i := 0; i < count; i++ {
		p := TavernPatron{Doing: sentence(c.pick(patronDoings)), Quirk: sentence(theyFill(c.mix(patronQuirks, storyQuirks, 60)))}
		if i < npcs {
			home := ""
			if c.chance(50) {
				home = t.Place
			}
			it := c.storyNpcAt(th.id, jobs[i%len(jobs)], home)
			race, job, age := storyField(it.Body, "Race"), storyField(it.Body, "Occupation"), storyField(it.Body, "Age")
			p.Who = fmt.Sprintf("%s, %s %s %s", it.Title, article(age), strings.ToLower(race), job)
			p.Quirk = sentence(storyField(it.Body, "Quirk"))
			p.Npc = &it
		} else {
			p.Who = capital(article(c.pick(npcAges) + " " + strings.ToLower(c.pick(c.raceNames())) + " " + jobs[i%len(jobs)]))
		}
		t.Patrons = append(t.Patrons, p)
	}
	for i := c.between(3, 5); i > 0; i-- {
		t.Gossip = append(t.Gossip, c.rumour(th, t.Place, ""))
	}
	for _, tr := range c.pickN(tavernTroubles, c.between(2, 3)) {
		t.Trouble = append(t.Trouble, sentence(strings.NewReplacer("{bartender}", strings.Fields(t.Bartender.Title)[0], "{tavern}", name).Replace(tr)))
	}
	t.Tonight = sentence(c.pick(tavernTonights))
	return t
}


func tavernBody(t Tavern) string {
	var b strings.Builder
	b.WriteString(fields("Where", t.Place, "Quality", t.Quality+" ("+t.Prices+")", "Sign", t.Sign,
		"Sight", t.Sight, "Sound", t.Sound, "Smell", t.Smell, "Known for", t.Known,
		"Bartender", t.Bartender.Title+", "+storyField(t.Bartender.Body, "Occupation"), "Tonight", t.Tonight))
	b.WriteString("\nOn the board:\n")
	for _, m := range append(append([]MenuLine{}, t.Food...), t.Drink...) {
		b.WriteString("- " + m.Name + " :: " + m.Price)
		if m.Note != "" {
			b.WriteString(" - " + m.Note)
		}
		b.WriteString("\n")
	}
	b.WriteString("\nIn the room:\n")
	for _, p := range t.Patrons {
		b.WriteString("- " + p.Who + ". " + p.Doing + " " + p.Quirk + "\n")
	}
	b.WriteString("\nGossip:\n")
	for _, g := range t.Gossip {
		b.WriteString("- " + g.Told + " (" + map[string]string{"true": "true", "false": "false", "half": "half-true"}[g.Truth] + ": " + g.Really + ")\n")
	}
	b.WriteString("\nGoing wrong today:\n")
	for _, tr := range t.Trouble {
		b.WriteString("- " + tr + "\n")
	}
	return b.String()
}

func runTavernStory(c *ctx) Item {
	t := c.tavern()
	return Item{Title: t.Name, Summary: capital(t.Quality) + " tavern in " + t.Place + ", kept by " + t.Bartender.Title,
		Body: tavernBody(t), Tags: []string{"tavern", t.Slug}, Data: t, Props: map[string]string{"PATRONS": strconv.Itoa(len(t.Patrons))}}
}

// storyField reads one "- Label :: value" line of a body.
func storyField(body, label string) string {
	for _, l := range strings.Split(body, "\n") {
		if strings.HasPrefix(l, "- "+label+" :: ") {
			return strings.TrimPrefix(l, "- "+label+" :: ")
		}
	}
	return ""
}

// theyFill answers a story template for someone we know nothing about: they.
func theyFill(t string) string {
	return (&storyCast{pr: pronThey, opr: pronThey}).fill(t)
}
