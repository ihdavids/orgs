package bitd

import (
	"math/rand"
	"strings"
	"testing"

	"github.com/ihdavids/orgs/internal/common/dnd"
)

// The pool cases are also in worg/src/bitd.test.ts: change both.
func TestRead(t *testing.T) {
	for _, c := range []struct {
		dice    []int
		zero    bool
		result  string
		highest int
		cost    int
	}{
		{[]int{1, 2, 3}, false, Bad, 3, 3},
		{[]int{4}, false, Partial, 4, 2},
		{[]int{2, 5}, false, Partial, 5, 1},
		{[]int{6, 3}, false, Success, 6, 0},
		{[]int{6, 6, 1}, false, Crit, 6, -1},
		{[]int{6, 6}, true, Success, 6, 0}, // zero dice: the lowest counts, and no critical
		{[]int{6, 2}, true, Bad, 2, 4},
		{[]int{5, 4}, true, Partial, 4, 2},
	} {
		o := Read(c.dice, c.zero)
		if o.Result != c.result || o.Highest != c.highest {
			t.Errorf("%v zero=%v: %s %d, want %s %d", c.dice, c.zero, o.Result, o.Highest, c.result, c.highest)
		}
		if got := ResistCost(o); got != c.cost {
			t.Errorf("%v: resist cost %d, want %d", c.dice, got, c.cost)
		}
	}
	if n := len(RollPool(rand.New(rand.NewSource(1)), 0)); n != 2 {
		t.Errorf("zero rating rolls %d dice, want 2", n)
	}
	for res, want := range map[string]int{Bad: 1, Partial: 2, Success: 3, Crit: 5} {
		if Ticks(res) != want {
			t.Errorf("ticks %s = %d, want %d", res, Ticks(res), want)
		}
	}
	for eff, want := range map[string]int{"zero": 0, "limited": 1, "standard": 2, "great": 3} {
		if EffectTicks(eff) != want {
			t.Errorf("effect %s = %d, want %d", eff, EffectTicks(eff), want)
		}
	}
	if ShiftEffect("great", 2) != "extreme" || ShiftEffect("limited", -3) != "zero" {
		t.Errorf("shift effect")
	}
	if HarmPenalty(2) != "-1d" || HarmPenalty(3) != "need help" {
		t.Errorf("harm penalties")
	}
}

func TestHarmMovesUp(t *testing.T) {
	h := []Harm{}
	h, lv := AddHarm(h, 1, "Battered")
	h, _ = AddHarm(h, 1, "Drained")
	h, lv = AddHarm(h, 1, "Scared")
	if lv != 2 {
		t.Errorf("a third lesser harm lands at %d, want 2", lv)
	}
	h, _ = AddHarm(h, 3, "Broken leg")
	h, lv = AddHarm(h, 3, "Shot")
	if lv != 4 {
		t.Errorf("a second severe harm lands at %d, want 4 (fatal)", lv)
	}
	_, lv = AddHarm(h, 4, "Again")
	if lv != 5 {
		t.Errorf("past fatal is %d, want 5", lv)
	}
	healed := HealHarm([]Harm{{3, "Broken leg"}, {1, "Battered"}, {2, "Cut"}})
	if len(healed) != 2 || healed[0].Level != 2 || healed[1].Level != 1 {
		t.Errorf("healed %+v", healed)
	}
	if got := ParseHarm(HarmText([]Harm{{1, "Battered"}, {3, "Broken; leg"}})); len(got) != 2 || got[0].Level != 3 || got[0].Text != "Broken, leg" {
		t.Errorf("harm round trip %+v", got)
	}
}

func TestDataReads(t *testing.T) {
	r := Load()
	if len(r.Problems) > 0 {
		t.Fatalf("problems: %v", r.Problems)
	}
	if len(r.Abilities) != 42 || len(r.CrewAbilities) != 16 || len(r.Archetypes) != 7 || len(r.CrewKinds) != 6 {
		t.Errorf("abilities %d, crew %d, playbooks %d, crews %d", len(r.Abilities), len(r.CrewAbilities), len(r.Archetypes), len(r.CrewKinds))
	}
	for _, a := range r.Archetypes {
		if len(a.Abilities) != 7 {
			t.Errorf("%s has %d abilities", a.Id, len(a.Abilities))
		}
		n := 0
		for ac, d := range a.Actions {
			if AttrOf(ac) == "" {
				t.Errorf("%s: no action %q", a.Id, ac)
			}
			n += d
		}
		if n != 3 {
			t.Errorf("%s starts with %d dots, want 3", a.Id, n)
		}
		for _, id := range a.Abilities {
			if r.Ability(id) == nil {
				t.Errorf("%s: no ability %q", a.Id, id)
			}
		}
		if len(a.Friends) != 5 || len(a.Items) != 5 {
			t.Errorf("%s: %d friends, %d items", a.Id, len(a.Friends), len(a.Items))
		}
	}
	for _, k := range r.CrewKinds {
		for _, id := range k.Abilities {
			if r.CrewAbility(id) == nil {
				t.Errorf("%s: no crew ability %q", k.Id, id)
			}
		}
		for _, id := range k.Upgrades {
			if r.Upgrade(id) == nil {
				t.Errorf("%s: no upgrade %q", k.Id, id)
			}
		}
	}
	for _, row := range r.Entanglements.Table {
		for _, n := range append(append(append([]string{}, row.Low...), row.Mid...), row.Six...) {
			if r.Entanglement(n) == nil {
				t.Errorf("entanglement %q has no entry", n)
			}
		}
	}
	// Nothing of the book's own setting.
	for _, w := range []string{"Doskvol", "Duskwall", "Bluecoat", "Spirit Warden", "leviathan", "Cutter", "Lurk", "Whisper"} {
		b, _ := dataFS.ReadFile("data/core-archetypes.yaml")
		c, _ := dataFS.ReadFile("data/core-lists.yaml")
		k, _ := dataFS.ReadFile("data/core-crewkinds.yaml")
		if strings.Contains(string(b)+string(c)+string(k), w) {
			t.Errorf("our own data mentions %q", w)
		}
	}
}

func answer(vals ...string) dnd.Answer { return dnd.Answer{Values: vals} }

func TestBuildACharacter(t *testing.T) {
	r := Load()
	ans := Answers{"start": answer("character"), "playbook": answer("sneak"), "name": {Text: "Vesna Thorne"},
		"heritage": answer("islanders"), "background": answer("labor"), "story": answer("Salt-fishers", "Dock hand"),
		"actions": {Numbers: map[string]int{"survey": 1, "study": 1, "consort": 1, "skirmish": 1}},
		"ability": answer("infiltrator"), "friend": answer("Ottile"), "rival": answer("Brann"), "vice": answer("gambling"),
		"look": answer("Moth", "Lean, long scarf", "Madame Orrery's")}
	f := Build(r, BuildRequest{Seed: 5}, ans)
	if !f.Done {
		t.Fatalf("not done: %+v", f.Next)
	}
	c := f.Character
	if c.Actions["prowl"] != 2 || c.Actions["finesse"] != 1 || c.Actions["survey"] != 1 {
		t.Errorf("actions %v", c.Actions)
	}
	s := Compute(c, r)
	if s.Attributes[0].Rating != 2 || s.Attributes[1].Rating != 3 || s.Attributes[2].Rating != 1 {
		t.Errorf("ratings insight %d prowess %d resolve %d", s.Attributes[0].Rating, s.Attributes[1].Rating, s.Attributes[2].Rating)
	}
	org := Org(c, r)
	back, err := Parse(strings.Split(org, "\n"))
	if err != nil {
		t.Fatal(err)
	}
	if back.Name != "Vesna Thorne" || back.Friend != "Ottile" || back.Vice != "Gambling" || back.Alias != "Moth" || !back.HasAbility("infiltrator") {
		t.Errorf("read back %+v", back)
	}
	if Org(back, r) != org {
		t.Errorf("a character does not write back as it was read:\n%s\n---\n%s", org, Org(back, r))
	}

	// Too many dots in one action is refused.
	bad := Answers{}
	for k, v := range ans {
		bad[k] = v
	}
	bad["actions"] = dnd.Answer{Numbers: map[string]int{"prowl": 1, "study": 1, "consort": 1, "skirmish": 1}}
	if f := Build(r, BuildRequest{Seed: 5}, bad); f.Done || f.Next.Error == "" {
		t.Errorf("Prowl 3 at creation was accepted")
	}
}

func TestRandomBuilds(t *testing.T) {
	r := Load()
	for seed := int64(1); seed < 30; seed++ {
		f := Build(r, BuildRequest{Random: true, Seed: seed}, nil)
		if !f.Done || f.Character == nil {
			t.Fatalf("seed %d: not done: %+v", seed, f.Next)
		}
		total := 0
		for _, d := range f.Character.Actions {
			if d > StartRating {
				t.Errorf("seed %d: a rating of %d", seed, d)
			}
			total += d
		}
		if total != 7 {
			t.Errorf("seed %d: %d dots, want 7", seed, total)
		}
		f2 := Build(r, BuildRequest{Kind: "crew", Random: true, Seed: seed}, nil)
		if !f2.Done || f2.Crew == nil || len(f2.Crew.Upgrades) < 3 {
			t.Fatalf("seed %d: crew %+v %+v", seed, f2.Crew, f2.Next)
		}
		org := CrewOrg(f2.Crew, r)
		back, err := ParseCrew(strings.Split(org, "\n"))
		if err != nil || CrewOrg(back, r) != org {
			t.Errorf("seed %d: crew does not round trip: %v", seed, err)
		}
	}
}

func TestAdvance(t *testing.T) {
	r := Load()
	c := Build(r, BuildRequest{Random: true, Seed: 3}, nil).Character
	if _, err := Advance(r, c, nil, false, 1, false); err == nil {
		t.Errorf("an advance with no full track")
	}
	c.Xp["prowess"] = AttrXp
	f, err := Advance(r, c, Answers{"track": answer("prowess")}, false, 1, false)
	if err != nil || f.Done || f.Next.Step != "dot" {
		t.Fatalf("%v %+v", err, f)
	}
	before := c.Actions["wreck"]
	f, _ = Advance(r, c, Answers{"track": answer("prowess"), "dot": answer("wreck")}, false, 1, false)
	if !f.Done || c.Actions["wreck"] != before+1 || c.Xp["prowess"] != 0 || c.Advances != 1 {
		t.Errorf("advance: %+v wreck %d xp %d", f, c.Actions["wreck"], c.Xp["prowess"])
	}
	c.Xp["playbook"] = PlaybookXp
	f, _ = Advance(r, c, Answers{"track": answer("playbook"), "ability": answer("reflexes")}, false, 1, false)
	if !f.Done || !c.HasAbility("reflexes") {
		t.Errorf("playbook advance %+v", f)
	}

	crew := Build(r, BuildRequest{Kind: "crew", Random: true, Seed: 3}, nil).Crew
	crew.Xp = CrewXp
	f, _ = AdvanceCrew(r, crew, Answers{"advance": answer("upgrades"), "upgrades": answer("vault")}, false, 1)
	if !f.Done || crew.Upgrades["vault"] != 2 || crew.Xp != 0 {
		t.Errorf("crew advance %+v vault %d", f, crew.Upgrades["vault"])
	}
	if ComputeCrew(crew, r).Vault != 16 {
		t.Errorf("vault 2 holds %d", ComputeCrew(crew, r).Vault)
	}
}

func TestDowntime(t *testing.T) {
	r := Load()
	c := Build(r, BuildRequest{Random: true, Seed: 7}, nil).Character
	c.Stress = 5
	if _, err := Downtime(c, r, "indulge", nil, 1); err != nil || c.Stress >= 5 {
		t.Errorf("indulge left stress %d (%v)", c.Stress, err)
	}
	c.Harm = []Harm{{3, "Broken leg"}, {1, "Battered"}}
	c.Healing = 3
	msg, _ := Downtime(c, r, "recover", map[string]string{"dice": "1"}, 1)
	if WorstHarm(c.Harm) != 2 {
		t.Errorf("a full healing clock leaves %+v (%v)", c.Harm, msg)
	}
	c.Stress = 8
	msg, _ = Downtime(c, r, "resist", map[string]string{"attribute": "prowess", "dice": "1"}, 4)
	if !strings.Contains(strings.Join(msg, " "), "Resisted") {
		t.Errorf("resist said %v", msg)
	}
	if _, err := Downtime(c, r, "trauma", map[string]string{"trauma": "Cold"}, 1); err != nil || c.Stress != 0 || !has(c.Trauma, "Cold") {
		t.Errorf("trauma: %v %d %v", err, c.Stress, c.Trauma)
	}
	c.Healing = 2
	c.Harm = []Harm{{1, "Battered"}, {1, "Drained"}}
	msg, _ = Downtime(c, r, "harm", map[string]string{"level": "1", "text": "Scared"}, 1)
	if c.Healing != 0 || WorstHarm(c.Harm) != 2 || !strings.Contains(msg[0], "level 2") {
		t.Errorf("harm moving up: %v %+v healing %d", msg, c.Harm, c.Healing)
	}
	Downtime(c, r, "project", map[string]string{"project": "Learn the rite", "size": "6", "action": "study"}, 2)
	if len(c.Projects) != 1 || c.Projects[0].Filled == 0 || c.Projects[0].Size != 6 {
		t.Errorf("project %+v", c.Projects)
	}
	got := ParseProjects(ProjectsText(c.Projects))
	if len(got) != 1 || got[0] != c.Projects[0] {
		t.Errorf("projects round trip %+v", got)
	}

	crew := &Crew{Name: "The Brass Moths", Kind: "shades", Hold: "strong", Coin: 2, Upgrades: map[string]int{}}
	CrewDowntime(crew, r, "heat", map[string]string{"heat": "6", "killing": "t", "war": "t"}, 1)
	if crew.Wanted != 1 || crew.Heat != 0 {
		t.Errorf("heat 9 should be wanted 1, heat 0: %d %d", crew.Wanted, crew.Heat)
	}
	CrewDowntime(crew, r, "payoff", map[string]string{"coin": "6", "rep": "12"}, 1)
	if crew.Rep != 12 || crew.Coin != 8 {
		t.Errorf("payoff: rep %d coin %d", crew.Rep, crew.Coin)
	}
	if _, err := CrewDowntime(crew, r, "develop", nil, 1); err != nil || crew.Tier != 1 || crew.Hold != "weak" || crew.Coin != 0 {
		t.Errorf("develop: %v tier %d hold %s coin %d", err, crew.Tier, crew.Hold, crew.Coin)
	}
}

func TestEntanglementBands(t *testing.T) {
	r := Load()
	rng := rand.New(rand.NewSource(1))
	for i := 0; i < 50; i++ {
		e := RollEntanglement(rng, r, 7, 2)
		if !strings.HasPrefix(e.Band, "heat 6+") || len(e.Options) == 0 {
			t.Fatalf("heat 7: %+v", e)
		}
		if e.Roll.Highest == 6 && e.Options[0].Name != "Arrest" {
			t.Errorf("a 6 at heat 7 is %s", e.Options[0].Name)
		}
	}
	e := RollEntanglement(rng, r, 0, 0)
	if len(e.Roll.Dice) != 2 || e.Roll.Result == Crit {
		t.Errorf("wanted 0 rolls two, keeping the lowest: %+v", e.Roll)
	}
}

func TestCohortsAndFactions(t *testing.T) {
	cs := ParseCohorts("gang Thugs +Loyal -Wild harm=1 name=The Lads; expert Physicker +Independent")
	if len(cs) != 2 || cs[0].Type != "Thugs" || cs[0].Name != "The Lads" || cs[0].Harm != 1 || cs[1].Kind != "expert" || cs[1].Edges[0] != "Independent" {
		t.Errorf("cohorts %+v", cs)
	}
	if again := ParseCohorts(CohortsText(cs)); len(again) != 2 || again[0].Name != "The Lads" || again[0].Flaws[0] != "Wild" {
		t.Errorf("cohorts round trip %+v", again)
	}
	fs := ParseFactions("The Watch=-1; The Copper Hands=+2; Bad=9")
	if len(fs) != 3 || fs[0].Status != -1 || fs[1].Status != 2 || fs[2].Status != 3 {
		t.Errorf("factions %+v", fs)
	}
}

func TestGenerators(t *testing.T) {
	r := Load()
	rng := rand.New(rand.NewSource(9))
	for _, k := range ThreatKinds {
		th := MakeThreat(rng, r, k, 2)
		if th.Name == "" || th.Clock == 0 || !strings.Contains(ThreatOrg(th), ":threat:") {
			t.Errorf("%s: %+v", k, th)
		}
	}
	n := MakeNPC(rng, r, "")
	if n.Name == "" || n.Role == "" || !strings.Contains(NPCOrg(n), ":BITD_NPC:") {
		t.Errorf("npc %+v", n)
	}
	s := MakeSeed(rng, r, "knives")
	if s.Plan == "" || s.Payoff == 0 || SeedText(s) == "" {
		t.Errorf("seed %+v", s)
	}
}

// The same seed and answers build the same scoundrel every time, and the
// caller's answers are left as they were: the server builds once to show
// the prompt and again to save.
func TestBuildIsRepeatable(t *testing.T) {
	r := Load()
	for _, kind := range []string{"character", "crew"} {
		ans := Answers{}
		a := Build(r, BuildRequest{Kind: kind, Random: true, Seed: 77}, ans)
		b := Build(r, BuildRequest{Kind: kind, Random: true, Seed: 77}, ans)
		if len(ans) != 0 {
			t.Errorf("%s: Build wrote into the answers: %v", kind, ans)
		}
		if kind == "character" && Org(a.Character, r) != Org(b.Character, r) {
			t.Errorf("two builds: %s, %s", a.Character.Name, b.Character.Name)
		}
		if kind == "crew" && CrewOrg(a.Crew, r) != CrewOrg(b.Crew, r) {
			t.Errorf("two builds: %s, %s", a.Crew.Name, b.Crew.Name)
		}
	}
}
