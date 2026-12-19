package randgen

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/ihdavids/orgs/internal/common/dnd"
)

// ---- loot ----------------------------------------------------------------------
//
// What is on the body or in the hoard, by challenge rating, for the DM
// screen's forge. Built on the treasure generator's coins, gems, art and
// magic items, with the things a table remembers added: gear worth taking,
// trinkets, the place it is found, and - at the "odd" chance, 10% unless
// asked otherwise - something truly cursed, special or silly.
//
// The odd chance is rolled once for the pile (a standalone oddity) and once
// for each magic item and piece of gear (that item turned odd), so a big
// hoard is more likely to hold something strange than a purse is.

// LootFind is one thing in the pile.
type LootFind struct {
	Kind   string `json:"kind"`          // gem, art, magic, gear, trinket, odd
	Odd    string `json:"odd,omitempty"` // cursed, special, silly
	Name   string `json:"name"`
	Detail string `json:"detail,omitempty"`
	// For an odd thing: what it really does, how anyone would notice, and how
	// to be rid of it (a curse) or what it once was (a special thing).
	Lore   string `json:"lore,omitempty"`
	Tell   string `json:"tell,omitempty"`
	Undo   string `json:"undo,omitempty"`
	Gp     int    `json:"gp,omitempty"`
	Value  string `json:"value,omitempty"` // when not a plain number of gp
	Rarity string `json:"rarity,omitempty"`
	Attune bool   `json:"attune,omitempty"`
}

// Loot is a pile.
type Loot struct {
	CR       int            `json:"cr"`
	Band     int            `json:"band"`
	Kind     string         `json:"kind"` // individual, hoard
	Where    string         `json:"where"`
	Guard    string         `json:"guard,omitempty"`
	Coins    map[string]int `json:"coins"`
	CoinNote string         `json:"coinNote,omitempty"`
	Finds    []LootFind     `json:"finds"`
	Gp       int            `json:"gp"`
	Odd      int            `json:"odd"` // the chance it was rolled with
}

func lootBand(cr int) int {
	switch {
	case cr <= 4:
		return 0
	case cr <= 10:
		return 1
	case cr <= 16:
		return 2
	}
	return 3
}

func (c *ctx) lootGear(band int) LootFind {
	q := c.pick(gearQualities[band])
	item := c.pick(gearItems)
	det := c.pick(gearDetails)
	gp := []int{c.between(5, 40), c.between(40, 200), c.between(150, 900), c.between(600, 4000)}[band]
	return LootFind{Kind: "gear", Name: capital(article(q + " " + item)), Detail: capital(det), Gp: gp}
}

func (c *ctx) lootTrinket() LootFind {
	return LootFind{Kind: "trinket", Name: capital(c.pick(trinkets)), Detail: c.pick(trinketTakes), Value: "worthless, or so it seems"}
}

// oddKind picks which way strange: cursed, special or silly.
func (c *ctx) oddKind() string {
	return c.weighted([]string{"cursed", "special", "silly"}, []int{38, 34, 28})
}

// makeOdd turns a find (or a fresh base object) strange.
func (c *ctx) makeOdd(f *LootFind, band int) {
	kind := c.oddKind()
	f.Odd = kind
	base := f.Name
	if base == "" {
		b := c.pick(oddBases)
		base = capital(article(b))
		f.Name = base
	}
	switch kind {
	case "cursed":
		f.Detail = joinSent(f.Detail, c.pick(cursedSeems))
		f.Lore = sentence(c.pick(curseEffects)) + " " + sentence("It takes hold "+c.pick(curseTriggers))
		f.Tell = sentence(c.pick(curseTells))
		f.Undo = sentence(c.pick(curseEnds))
		if f.Gp == 0 && f.Value == "" {
			f.Gp = []int{c.between(20, 150), c.between(150, 800), c.between(600, 3000), c.between(2000, 9000)}[band]
		}
	case "special":
		f.Name = c.specialName() + " (" + strings.TrimPrefix(strings.TrimPrefix(strings.ToLower(base), "a "), "an ") + ")"
		f.Lore = sentence(c.pick(specialGifts))
		if c.chance(30) {
			f.Lore += " " + sentence(c.pick(specialMinds))
		}
		f.Tell = sentence(c.pick(specialHistories))
		f.Undo = ""
		f.Gp = []int{c.between(100, 500), c.between(500, 3000), c.between(3000, 15000), c.between(12000, 60000)}[band]
	case "silly":
		if c.chance(50) {
			// Not the find any more: something silly in its place.
			f.Name = capital(c.pick(sillyThings))
			f.Detail, f.Rarity, f.Attune, f.Kind = "", "", false, "odd"
		}
		f.Lore = sentence(c.pick(sillyQuirks))
		f.Tell = sentence(c.pick(sillyTells))
		f.Undo = ""
		f.Gp = 0
		f.Value = c.pick(sillyValues)
	}
}

func joinSent(a, b string) string {
	a, b = strings.TrimSpace(a), strings.TrimSpace(b)
	switch {
	case a == "":
		return sentence(b)
	case b == "":
		return a
	}
	return sentence(a) + " " + sentence(b)
}

func (c *ctx) specialName() string {
	switch c.r.IntN(5) {
	case 0:
		return "The " + c.pick(specialAdjs) + " " + c.pick(specialNouns)
	case 1:
		return c.npcName("") + "'s " + c.pick(specialNouns)
	case 2:
		return c.pick(specialNouns) + " of the " + c.pick(specialAdjs) + " " + c.pick(specialPlaces)
	case 3:
		return "The " + c.pick(specialNouns) + " of " + strings.Fields(c.npcName(""))[0]
	}
	return capital(c.pick(specialEpithets))
}

func (c *ctx) loot(cr int, kind string, odd int) Loot {
	band := lootBand(cr)
	l := Loot{CR: cr, Band: band, Kind: kind, Odd: odd}
	if kind == "hoard" {
		cs, vals, items := c.hoard(band)
		l.Coins = cs
		l.Where = sentence(c.pick(lootPlaces))
		if c.chance(35) {
			l.Guard = sentence(c.pick(lootGuards))
		}
		if c.chance(45) {
			l.CoinNote = sentence(c.pick(coinNotes))
		}
		for _, v := range vals {
			f := LootFind{Kind: "art", Name: v}
			if strings.Contains(v, "gp gem)") {
				f.Kind = "gem"
			}
			if i := strings.LastIndex(v, " ("); i >= 0 {
				f.Name = capital(v[:i])
				fmt.Sscanf(strings.ReplaceAll(v[i+2:], ",", ""), "%d", &f.Gp)
			}
			if f.Kind == "gem" {
				f.Detail = capital(c.pick(gemLooks))
			}
			l.Finds = append(l.Finds, f)
		}
		for _, it := range items {
			l.Finds = append(l.Finds, c.magicFind(it))
		}
		for i := c.between(1, 2+band); i > 0; i-- {
			l.Finds = append(l.Finds, c.lootGear(band))
		}
		for i := c.between(0, 2); i > 0; i-- {
			l.Finds = append(l.Finds, c.lootTrinket())
		}
	} else {
		l.Coins = c.purse(band)
		l.Where = sentence("Carried in " + c.pick(purseKinds))
		if c.chance(30) {
			l.CoinNote = sentence(c.pick(coinNotes))
		}
		if c.chance(40 + band*10) {
			l.Finds = append(l.Finds, c.lootGear(band))
		}
		if c.chance(35) {
			l.Finds = append(l.Finds, c.lootTrinket())
		}
		if c.chance(15) {
			v := []int{10, 50, 100, 500}[band]
			l.Finds = append(l.Finds, LootFind{Kind: "gem", Name: capital(c.gem(v)), Detail: capital(c.pick(gemLooks)), Gp: v})
		}
		if c.chance([]int{4, 10, 18, 30}[band]) {
			if it := c.magicItem(c.weighted(rarities, [][]int{{8, 2, 0, 0, 0}, {4, 6, 2, 0, 0}, {0, 4, 6, 2, 0}, {0, 1, 4, 6, 2}}[band]), "any"); it != nil {
				l.Finds = append(l.Finds, c.magicFind(it))
			}
		}
		if c.chance(25) {
			l.Finds = append(l.Finds, LootFind{Kind: "trinket", Name: capital(c.pick(pocketThings)), Value: "a keepsake"})
		}
	}
	// The odd chance: each magic item and piece of gear, then the pile itself.
	for i := range l.Finds {
		if (l.Finds[i].Kind == "magic" || l.Finds[i].Kind == "gear") && c.chance(odd) {
			c.makeOdd(&l.Finds[i], band)
		}
	}
	if c.chance(odd) {
		f := LootFind{Kind: "odd"}
		c.makeOdd(&f, band)
		l.Finds = append(l.Finds, f)
	}
	// Odd things first, then the most valuable.
	rank := map[string]int{"cursed": 0, "special": 0, "silly": 0}
	sort.SliceStable(l.Finds, func(i, j int) bool {
		_, oi := rank[l.Finds[i].Odd]
		_, oj := rank[l.Finds[j].Odd]
		if oi != oj {
			return oi
		}
		if (l.Finds[i].Kind == "magic") != (l.Finds[j].Kind == "magic") {
			return l.Finds[i].Kind == "magic"
		}
		return l.Finds[i].Gp > l.Finds[j].Gp
	})
	l.Gp = coins(l.Coins).gp()
	for _, f := range l.Finds {
		l.Gp += f.Gp
	}
	return l
}

// magicFind is a magic item from the ruleset, with a look of its own: two
// +1 longswords in two hoards should not read the same.
func (c *ctx) magicFind(it *dnd.Item) LootFind {
	gp := map[string]int{"common": 75, "uncommon": 300, "rare": 2500, "very rare": 20000, "legendary": 75000}[strings.ToLower(it.RarityName())]
	return LootFind{Kind: "magic", Name: it.Name, Detail: capital(c.pick(magicLooks)), Gp: gp,
		Rarity: strings.ToLower(it.RarityName()), Attune: it.Attunement}
}

func lootBody(l Loot) string {
	var b strings.Builder
	b.WriteString(fields("Challenge", strconv.Itoa(l.CR), "Found", l.Where, "Guarded", l.Guard,
		"Coins", coins(l.Coins).String(), "The coins", l.CoinNote, "Worth", "about "+commas(l.Gp)+" gp, before magic"))
	if len(l.Finds) > 0 {
		b.WriteString("\n")
	}
	for _, f := range l.Finds {
		head := f.Name
		if f.Odd != "" {
			head = strings.ToUpper(f.Odd[:1]) + f.Odd[1:] + ": " + head
		}
		val := f.Value
		if val == "" && f.Gp > 0 {
			val = commas(f.Gp) + " gp"
		}
		line := head
		if f.Rarity != "" {
			line += " (" + f.Rarity
			if f.Attune {
				line += ", attunement"
			}
			line += ")"
		}
		if val != "" {
			line += " - " + val
		}
		b.WriteString("- " + line + "\n")
		for _, x := range []string{f.Detail, f.Lore, f.Tell, f.Undo} {
			if x != "" {
				b.WriteString("  " + x + "\n")
			}
		}
	}
	return b.String()
}

func runLoot(c *ctx) Item {
	cr := c.optInt("cr", 3, 0, 30)
	odd := c.optInt("odd", 10, 0, 100)
	kind := c.opt("kind")
	if kind != "hoard" {
		kind = "individual"
	}
	l := c.loot(cr, kind, odd)
	title := "Loot"
	if kind == "hoard" {
		title = "Hoard"
	}
	n := 0
	for _, f := range l.Finds {
		if f.Odd != "" {
			n++
		}
	}
	sum := fmt.Sprintf("Challenge %d · about %s gp", cr, commas(l.Gp))
	if n > 0 {
		sum += " · " + plural(n, "something odd", "odd things")
	}
	return Item{Title: title + " (CR " + strconv.Itoa(cr) + ")", Summary: sum, Body: lootBody(l), Tags: []string{"treasure", "loot"},
		Props: map[string]string{"CR": strconv.Itoa(cr), "VALUE": fmt.Sprintf("%d gp", l.Gp)}, Data: l}
}
