package randgen

import (
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/ihdavids/orgs/internal/common/dnd"
)

var unfilled = regexp.MustCompile(`\{[A-Za-z0-9_]+\}`)

func noTokens(t *testing.T, what string, v any) {
	t.Helper()
	b, _ := json.Marshal(v)
	if m := unfilled.FindString(string(b)); m != "" {
		t.Errorf("%s: %s left unfilled in %s", what, m, b)
	}
}

// Every rumour says which it is and what is really so; a false one says why
// it is going round, a half-true one what believing it costs.
func TestRumoursCarryTheirTruth(t *testing.T) {
	rs := srd(t)
	seen := map[string]int{}
	told := map[string]bool{}
	for seed := uint64(1); seed <= 300; seed++ {
		res, err := Generate(rs, Request{Type: "rumour", Seed: seed, Count: 1})
		if err != nil {
			t.Fatal(err)
		}
		r := res.Items[0].Data.(Rumour)
		noTokens(t, "rumour", r)
		seen[r.Truth]++
		told[r.Told] = true
		if r.Told == "" || r.Really == "" || r.Source == "" {
			t.Errorf("an empty part: %+v", r)
		}
		if (r.Truth == "false" || r.Truth == "half") && r.Why == "" {
			t.Errorf("%s rumour with no why: %+v", r.Truth, r)
		}
	}
	for _, k := range []string{"true", "false", "half"} {
		if seen[k] < 60 {
			t.Errorf("only %d %s rumours in 300", seen[k], k)
		}
	}
	if len(told) < 290 {
		t.Errorf("only %d different rumours in 300", len(told))
	}
	only, _ := Generate(rs, Request{Type: "rumour", Seed: 5, Count: 10, Options: map[string]string{"truth": "half"}})
	for _, it := range only.Items {
		if it.Data.(Rumour).Truth != "half" {
			t.Errorf("asked for half-truths, got %s", it.Data.(Rumour).Truth)
		}
	}
}

// The odd chance: never at 0, nearly always something at 100, and each odd
// thing says what it does.
func TestLootOddChance(t *testing.T) {
	rs := srd(t)
	count := func(odd int, kind string) (int, map[string]int) {
		n, kinds := 0, map[string]int{}
		for seed := uint64(1); seed <= 120; seed++ {
			for _, cr := range []int{0, 3, 8, 14, 21} {
				res, _ := Generate(rs, Request{Type: "loot", Seed: seed, Options: map[string]string{"cr": strconv.Itoa(cr), "odd": strconv.Itoa(odd), "kind": kind}})
				l := res.Items[0].Data.(Loot)
				noTokens(t, "loot", l)
				if l.CR != cr || l.Coins == nil {
					t.Fatalf("CR %d came back as %+v", cr, l)
				}
				for _, f := range l.Finds {
					if f.Odd != "" {
						n++
						kinds[f.Odd]++
						if f.Lore == "" || f.Tell == "" || (f.Odd == "cursed" && f.Undo == "") {
							t.Errorf("an odd thing that says too little: %+v", f)
						}
					}
				}
			}
		}
		return n, kinds
	}
	if n, _ := count(0, "hoard"); n != 0 {
		t.Errorf("odd 0 gave %d odd things", n)
	}
	n, kinds := count(100, "hoard")
	if n < 600 || kinds["cursed"] == 0 || kinds["special"] == 0 || kinds["silly"] == 0 {
		t.Errorf("odd 100: %d odd things, %v", n, kinds)
	}
	if n, _ := count(10, "individual"); n == 0 || n > 200 {
		t.Errorf("odd 10 on bodies: %d odd things in 600 purses", n)
	}
}

// A tavern: its people tagged by a tag org accepts, the asked-for number of
// patrons and of patrons with a story, gossip with truths.
func TestTaverns(t *testing.T) {
	rs := srd(t)
	tag := regexp.MustCompile(`^[a-z0-9_]+$`)
	names := map[string]bool{}
	for seed := uint64(1); seed <= 60; seed++ {
		res, err := Generate(rs, Request{Type: "tavernstory", Seed: seed, Options: map[string]string{"patrons": "7", "npcs": "3"}})
		if err != nil {
			t.Fatal(err)
		}
		tv := res.Items[0].Data.(Tavern)
		noTokens(t, "tavern", tv)
		names[tv.Name] = true
		if !tag.MatchString(tv.Slug) {
			t.Errorf("%q is not a tag", tv.Slug)
		}
		if len(tv.Patrons) != 7 {
			t.Errorf("%d patrons", len(tv.Patrons))
		}
		with := 0
		for _, p := range tv.Patrons {
			if p.Npc != nil {
				with++
				if !strings.HasPrefix(p.Who, p.Npc.Title) {
					t.Errorf("patron %q is not their character %q", p.Who, p.Npc.Title)
				}
			}
		}
		if with != 3 || tv.Bartender.Title == "" || storyField(tv.Bartender.Body, "Secret") == "" {
			t.Errorf("people: %d with stories, bartender %q", with, tv.Bartender.Title)
		}
		if len(tv.Gossip) < 3 || len(tv.Trouble) < 2 || len(tv.Food) < 3 || len(tv.Drink) < 3 {
			t.Errorf("a thin tavern: %+v", tv)
		}
	}
	if len(names) < 55 {
		t.Errorf("only %d tavern names in 60", len(names))
	}
}

// One run of the mill never tells the same story twice.
func TestRumourBatchesDoNotRepeat(t *testing.T) {
	rs := srd(t)
	for seed := uint64(1); seed <= 40; seed++ {
		res, _ := Generate(rs, Request{Type: "rumour", Seed: seed, Count: 12})
		seen := map[string]bool{}
		for _, it := range res.Items {
			r := it.Data.(Rumour)
			if seen[r.Really] {
				t.Errorf("seed %d: told twice: %s", seed, r.Really)
			}
			seen[r.Really] = true
		}
	}
}

// A faction may be one ("House Varennes") or many ("the Grey Sisters"), so no
// line puts a verb that has to agree straight after one.
func TestNoVerbAgreesWithAFaction(t *testing.T) {
	bad := regexp.MustCompile(`\{[Ff]action\} (is|has|was|are|have|were|wants|knows)\b`)
	check := func(where string, lines []string) {
		for _, l := range lines {
			if bad.MatchString(l) {
				t.Errorf("%s: %q", where, l)
			}
		}
	}
	for _, k := range rumourKernels {
		check("kernel", []string{k.told, k.yes, k.no, k.half})
	}
	check("lies", rumourLies)
	check("dangers", rumourDangers)
	check("hooks", append(append([]string{}, rumourTrueHooks...), rumourFalseHooks...))
	check("secrets", storySecrets)
	check("situations", storySituations)
	for _, th := range storyThemes {
		check(th.id, append(append(append(append([]string{}, th.turns...), th.situations...), th.secrets...), th.origins...))
	}
}

var coinPrice = regexp.MustCompile(`\d (gp|sp|cp)\b`)

// A Daggerheart campaign's people are its ancestries, and a tavern's prices
// are not in coins.
func TestDaggerheartForge(t *testing.T) {
	rs := dnd.NewLibrary(nil).Get("")
	dh := map[string]bool{}
	for _, a := range DaggerheartAncestries {
		dh[a] = true
	}
	for seed := uint64(1); seed < 30; seed++ {
		res, err := Generate(rs, Request{Type: "npcstory", Seed: seed, Game: "daggerheart"})
		if err != nil {
			t.Fatal(err)
		}
		if race := res.Items[0].Props["RACE"]; !dh[race] {
			t.Fatalf("seed %d: %q is no Daggerheart ancestry", seed, race)
		}
		tv, err := Generate(rs, Request{Type: "tavernstory", Seed: seed, Game: "daggerheart"})
		if err != nil {
			t.Fatal(err)
		}
		if b := tv.Items[0].Body; coinPrice.MatchString(b) {
			t.Fatalf("seed %d: a Daggerheart tavern priced in coins:\n%s", seed, b)
		}
	}
}

// A Pathfinder campaign's people are Player Core's ancestries, named in the
// family of the nearest D&D race.
func TestPathfinderForge(t *testing.T) {
	rs := dnd.NewLibrary(nil).Get("")
	pf := map[string]bool{}
	for _, a := range PathfinderAncestries {
		pf[a] = true
	}
	seen := map[string]bool{}
	for seed := uint64(1); seed < 60; seed++ {
		res, err := Generate(rs, Request{Type: "npcstory", Seed: seed, Game: "pf2e"})
		if err != nil {
			t.Fatal(err)
		}
		race := res.Items[0].Props["RACE"]
		if !pf[race] {
			t.Fatalf("seed %d: %q is no Pathfinder ancestry", seed, race)
		}
		seen[race] = true
		if strings.TrimSpace(res.Items[0].Title) == "" {
			t.Fatalf("seed %d: a %s with no name", seed, race)
		}
	}
	if len(seen) < 6 {
		t.Fatalf("only %d ancestries in 60 people", len(seen))
	}
	for _, g := range GeneratorsFor(rs, "pf2e") {
		for _, f := range g.Fields {
			if f.Id == "race" && (len(f.Choices) != len(PathfinderAncestries)+1 || f.Choices[1].Value != "Catfolk") {
				t.Fatalf("%s's race choices are not Pathfinder's: %v", g.Id, f.Choices)
			}
		}
	}
}
