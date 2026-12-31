package fate

import (
	"math/rand"
	"reflect"
	"strings"
	"testing"

	"github.com/ihdavids/orgs/internal/common/dnd"
	"github.com/ihdavids/orgs/internal/common/ttrpg"
)

func TestDataLoads(t *testing.T) {
	r := Load()
	if len(r.Problems) > 0 {
		t.Fatalf("problems: %v", r.Problems)
	}
	if len(r.Skills) != 18 {
		t.Fatalf("want the 18 default skills, got %d", len(r.Skills))
	}
	for _, s := range r.Skills {
		if s.Summary == "" || len(s.Actions) == 0 || len(s.Stunts) < 2 {
			t.Errorf("%s is missing something: %+v", s.Id, s)
		}
	}
	if s := r.Stunt("ninja vanish"); s == nil || s.Skill != "stealth" {
		t.Errorf("Ninja Vanish: %+v", s)
	}
	if r.Skill("Fight") == nil || r.Skill("fight").Name != "Fight" {
		t.Error("Fight by name")
	}
	if len(r.Ideas.Roles) < 5 || len(r.Ideas.HighConcepts) < 5 {
		t.Error("ideas did not load")
	}
	if !ttrpg.Of(ttrpg.Fate).Ready {
		t.Error("fate is not marked ready")
	}
	if !strings.Contains(Notice, "Creative Commons Attribution 3.0") {
		t.Errorf("notice: %s", Notice)
	}
}

func TestLadder(t *testing.T) {
	for in, want := range map[string]int{"+4": 4, "Great": 4, "Great (+4)": 4, "great": 4, "-2": -2, "Terrible": -2, "0": 0, "Legendary": 8, "Poor (−1)": -1} {
		if got, ok := LadderValue(in); !ok || got != want {
			t.Errorf("%q: %d %v, want %d", in, got, ok, want)
		}
	}
	if _, ok := LadderValue("Mighty"); ok {
		t.Error("Mighty is not on the ladder")
	}
	if LadderLabel(3) != "Good (+3)" || LadderLabel(0) != "Mediocre (0)" || LadderName(10) != "Legendary+2" {
		t.Errorf("labels: %s %s %s", LadderLabel(3), LadderLabel(0), LadderName(10))
	}
	if len(Ladder()) != 11 || Ladder()[0].Name != "Legendary" {
		t.Error("ladder")
	}
}

func TestOutcome(t *testing.T) {
	for shifts, want := range map[int]string{-3: "fail", -1: "fail", 0: "tie", 1: "succeed", 2: "succeed", 3: "style", 7: "style"} {
		if got := Outcome(shifts); got != want {
			t.Errorf("%d: %s, want %s", shifts, got, want)
		}
	}
	rng := rand.New(rand.NewSource(3))
	for i := 0; i < 200; i++ {
		r := RollDice(rng)
		sum := 0
		for _, d := range r.Dice {
			if d < -1 || d > 1 {
				t.Fatal("a Fate die is -1, 0 or +1")
			}
			sum += d
		}
		if sum != r.Total || len(strings.Fields(r.Faces())) != 4 {
			t.Fatal("total or faces")
		}
	}
}

func TestStressAndSlots(t *testing.T) {
	for skill, want := range map[int][]int{0: {1, 2}, 1: {1, 2, 3}, 2: {1, 2, 3}, 3: {1, 2, 3, 4}, 4: {1, 2, 3, 4}, 5: {1, 2, 3, 4}} {
		if got := StressBoxes(skill); !reflect.DeepEqual(got, want) {
			t.Errorf("%d: %v, want %v", skill, got, want)
		}
	}
	ids := func(l []Slot) []string {
		out := []string{}
		for _, s := range l {
			out = append(out, s.Id)
		}
		return out
	}
	if got := ids(Slots(4, 2)); !reflect.DeepEqual(got, []string{"mild", "moderate", "severe", "extreme"}) {
		t.Errorf("slots: %v", got)
	}
	if got := ids(Slots(5, 6)); !reflect.DeepEqual(got, []string{"mild", "moderate", "severe", "mild-physical", "mild-mental", "extreme"}) {
		t.Errorf("superb slots: %v", got)
	}
}

// The same cases are in worg's fate.test.ts (planHit).
var hitCases = []struct {
	shifts int
	boxes  []int
	slots  []string
	want   Plan
}{
	{0, []int{1, 2}, []string{"mild"}, Plan{}},
	{1, []int{1, 2}, []string{"mild", "moderate", "severe"}, Plan{Box: 1}},
	{2, []int{1, 2, 3}, []string{"mild"}, Plan{Box: 2}},
	{2, []int{1, 3}, []string{"mild"}, Plan{Box: 3}},
	{3, []int{1, 2}, []string{"mild", "moderate", "severe"}, Plan{Box: 1, Consequences: []string{"mild"}}},
	{4, []int{1, 2}, []string{"mild", "moderate", "severe"}, Plan{Box: 2, Consequences: []string{"mild"}}},
	{6, []int{1, 2}, []string{"mild", "moderate", "severe"}, Plan{Box: 2, Consequences: []string{"moderate"}}},
	{6, []int{}, []string{"mild", "moderate", "severe"}, Plan{Consequences: []string{"severe"}}},
	{9, []int{1, 2}, []string{"mild", "moderate", "severe"}, Plan{Box: 1, Consequences: []string{"mild", "severe"}}},
	{14, []int{1, 2}, []string{"mild", "moderate", "severe"}, Plan{Box: 2, Consequences: []string{"mild", "moderate", "severe"}}},
	{15, []int{1, 2}, []string{"mild", "moderate", "severe", "extreme"}, Plan{TakenOut: true}},
	{1, []int{}, []string{}, Plan{TakenOut: true}},
}

func TestPlanHit(t *testing.T) {
	for _, c := range hitCases {
		got := PlanHit(c.shifts, c.boxes, c.slots)
		if len(got.Consequences) == 0 {
			got.Consequences = nil
		}
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%d shifts, boxes %v, slots %v: %+v, want %+v", c.shifts, c.boxes, c.slots, got, c.want)
		}
	}
}

func TestColumnsAndPyramid(t *testing.T) {
	p := map[string]int{"fight": 4, "athletics": 3, "notice": 3, "will": 2, "physique": 2, "shoot": 2, "lore": 1, "rapport": 1, "stealth": 1, "contacts": 1}
	if !IsPyramid(p) || len(ColumnProblems(p)) != 0 {
		t.Error("the pyramid is a pyramid")
	}
	bad := map[string]int{"fight": 3, "athletics": 3, "notice": 2, "will": 1, "physique": 1, "shoot": 1}
	if probs := ColumnProblems(bad); len(probs) != 1 || !strings.Contains(probs[0], "2 skills at Good (+3) but only 1 at Fair (+2)") {
		t.Errorf("columns: %v", probs)
	}
	if RefreshFor(3) != 3 || RefreshFor(4) != 2 || RefreshFor(5) != 1 || RefreshFor(1) != 3 {
		t.Error("refresh by stunts")
	}
}

func sample() *Character {
	return &Character{Id: "wren-1", Name: "Wren Ashdown", Player: "sam", HighConcept: "Cat Burglar of the Upper City",
		Trouble: "Owes the Wrong People Money", Aspects: []string{"Stole the Map", "I Owe Them My Life"},
		Skills:  map[string]int{"burglary": 4, "stealth": 3, "athletics": 3, "notice": 2, "deceive": 2, "physique": 2, "contacts": 1, "will": 1, "fight": 1, "rapport": 1},
		Stunts:  []Stunt{{Name: "Always a Way Out"}, {Name: "Ninja Vanish"}, {Name: "Second-Story Girl", Text: "+2 to Athletics when climbing; it costs no fate point."}, {Name: "Sprinter"}},
		Refresh: 2, FatePoints: 1, Stress: []int{1}, Consequences: []Consequence{{Slot: "moderate", Text: "Deep Cut", Recovering: true}, {Slot: "mild", Text: "Winded"}},
		Milestones: []Milestone{{N: 1, Kind: "minor", Text: "swapped Fight and Shoot"}}, Description: "Small and quick."}
}

func TestOrgRoundTrip(t *testing.T) {
	r := Load()
	c := sample()
	org := Org(c, r)
	for _, want := range []string{"#+RULESET: fate", ":FATE_HIGH_CONCEPT: Cat Burglar of the Upper City",
		":FATE_SKILLS:", "Great (+4): Burglary; Good (+3): Athletics, Stealth", ":FATE_STUNTS:", "Ninja Vanish; Second-Story Girl: +2 to Athletics",
		":FATE_CONSEQUENCES: mild=Winded; moderate=Deep Cut*", ":FATE_MILESTONE_1:  minor: swapped Fight and Shoot", "** Stunts", "- Ninja Vanish :: "} {
		if !strings.Contains(org, want) {
			t.Errorf("missing %q in\n%s", want, org)
		}
	}
	back, err := Parse(strings.Split(org, "\n"))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(back.Skills, c.Skills) || back.HighConcept != c.HighConcept || back.Refresh != 2 || back.FatePoints != 1 ||
		!reflect.DeepEqual(back.Stress, []int{1}) || len(back.Consequences) != 2 || !back.Consequences[1].Recovering ||
		len(back.Stunts) != 4 || back.Stunts[2].Text == "" || len(back.Milestones) != 1 || back.Description != c.Description {
		t.Errorf("round trip: %+v", back)
	}
	s := Compute(back, r)
	if s.Stunts[1].Text == "" {
		t.Error("an example stunt's text is looked up")
	}
	if len(s.Stress) != 3 || !s.Stress[0].Marked || s.Notice != 2 || s.Cap != 4 || len(s.Problems) != 0 {
		t.Errorf("sheet: stress %+v notice %d cap %d problems %v", s.Stress, s.Notice, s.Cap, s.Problems)
	}
	// Refresh keeps what is the player's.
	lines := strings.Split(strings.TrimRight(org, "\n"), "\n")
	lines = append(lines, "Met the fence at the docks.")
	back.Trouble = "Hunted by the Guild"
	out := strings.Join(Refresh(lines, back, r), "\n")
	if !strings.Contains(out, "Met the fence at the docks.") || !strings.Contains(out, "- Trouble :: Hunted by the Guild") ||
		strings.Count(out, "** Skills") != 1 {
		t.Errorf("refresh:\n%s", out)
	}
}

func TestSkillsTextForms(t *testing.T) {
	want := map[string]int{"fight": 4, "notice": 3, "will": 1}
	for _, in := range []string{"Great (+4): Fight; Good (+3): Notice; Average (+1): Will", "fight=4 notice=3 will=1", "Fight +4, Notice +3, Will +1", "Great: Fight; Good: Notice; Average: Will"} {
		if got := ParseSkills(in); !reflect.DeepEqual(got, want) {
			t.Errorf("%q: %v", in, got)
		}
	}
}

func TestSetPropsAndPlay(t *testing.T) {
	r := Load()
	c := sample()
	lines := strings.Split(Org(c, r), "\n")
	res, err := TakeRest(c, "scene")
	if err != nil || len(c.Stress) != 0 || len(c.Consequences) != 2 {
		t.Fatalf("scene: %v %v %+v", res, err, c)
	}
	res, _ = TakeRest(c, "session")
	if c.FatePoints != 2 || len(c.Consequences) != 1 || c.Consequences[0].Slot != "mild" {
		t.Errorf("session: %v %+v", res, c)
	}
	if err := Recover(c, "mild", "Catching My Breath"); err != nil || !c.Consequences[0].Recovering || c.Consequences[0].Text != "Catching My Breath" {
		t.Errorf("recover: %v %+v", err, c.Consequences)
	}
	TakeRest(c, "scene")
	if len(c.Consequences) != 0 {
		t.Error("a recovering mild consequence goes after a scene")
	}
	c.FatePoints = 5
	TakeRest(c, "session")
	if c.FatePoints != 5 {
		t.Error("a session never takes fate points away")
	}
	TakeRest(c, "scenario")
	if c.FatePoints != 2 {
		t.Error("a scenario resets fate points to refresh")
	}
	msg, err := Move(c, r, "hit", map[string]string{"track": "physical", "shifts": "4", "names": "Bloody Nose"})
	if err != nil || !strings.Contains(msg, "2-point box") || len(c.Consequences) != 1 || c.Consequences[0].Text != "Bloody Nose" {
		t.Errorf("hit: %s %v %+v %+v", msg, err, c.Stress, c.Consequences)
	}
	if msg := Concede(c, 1); c.FatePoints != 4 || !strings.Contains(msg, "2 fate points") {
		t.Errorf("concede: %s", msg)
	}
	next, err := SetProps(lines, PlayState(c))
	if err != nil {
		t.Fatal(err)
	}
	back, _ := Parse(next)
	if back.FatePoints != 4 || !reflect.DeepEqual(back.Stress, []int{2}) || len(back.Consequences) != 1 {
		t.Errorf("set props: %+v", back)
	}
	if len(next) != len(lines) {
		t.Errorf("a state change is a line edit: %d lines, was %d", len(next), len(lines))
	}
}

func TestBuildRandom(t *testing.T) {
	r := Load()
	for seed := int64(1); seed < 30; seed++ {
		f := Build(r, BuildRequest{Random: true, Seed: seed}, nil)
		if !f.Done {
			t.Fatalf("seed %d stopped at %s: %s", seed, f.Next.Step, f.Next.Error)
		}
		c := f.Character
		if c.Name == "" || c.HighConcept == "" || c.Trouble == "" || len(c.Aspects) != 3 || !IsPyramid(c.Skills) ||
			len(c.Stunts) != 3 || c.Refresh != 3 || c.FatePoints != 3 {
			t.Fatalf("seed %d: %+v", seed, c)
		}
		back, err := Parse(strings.Split(Org(c, r), "\n"))
		if err != nil || !reflect.DeepEqual(back.Skills, c.Skills) {
			t.Fatalf("seed %d round trip: %v", seed, err)
		}
	}
}

func TestBuildAsked(t *testing.T) {
	r := Load()
	a := Answers{}
	f := Build(r, BuildRequest{Seed: 7}, a)
	if f.Next.Step != "high_concept" {
		t.Fatalf("first: %s", f.Next.Step)
	}
	a["high_concept"] = dnd.Answer{Text: "Duelist"}
	a["trouble"] = dnd.Answer{Text: "Proud"}
	a["name"] = dnd.Answer{Text: "Ines"}
	a["phases"] = dnd.Answer{Values: []string{"Held the Bridge", "", "Owes Me"}}
	a["skills"] = dnd.Answer{Numbers: map[string]int{"fight": 4, "athletics": 4}}
	f = Build(r, BuildRequest{Seed: 7}, a)
	if f.Next.Step != "skills" || !strings.Contains(f.Next.Error, "not the pyramid") {
		t.Fatalf("a bad pyramid is refused: %+v", f.Next)
	}
	a["skills"] = dnd.Answer{Values: []string{"fight=4 athletics=3 notice=3 will=2 physique=2 shoot=2 lore=1 rapport=1 stealth=1 contacts=1"}}
	a["stunts"] = dnd.Answer{Values: []string{"Heavy Hitter", "Sprinter", "Danger Sense", "Riposte: +2 hit on a stylish defence"}}
	a["description"] = dnd.Answer{Skip: true}
	f = Build(r, BuildRequest{Seed: 7}, a)
	if !f.Done {
		t.Fatalf("not done: %+v", f.Next)
	}
	c := f.Character
	if c.Refresh != 2 || len(c.Stunts) != 4 || c.Stunts[3].Name != "Riposte" || len(c.Aspects) != 2 || c.Skills["physique"] != 2 {
		t.Errorf("built: %+v", c)
	}
	s := Compute(c, r)
	if len(s.Stress) != 3 || len(s.Mental) != 3 {
		t.Errorf("Fair Physique and Will give a 3-point box: %+v %+v", s.Stress, s.Mental)
	}
}

func TestMilestones(t *testing.T) {
	r := Load()
	c := sample()
	// A significant milestone: a new skill at Average, and swap two skills.
	f := LevelUp(r, c, 1, Answers{"milestone": {Values: []string{"significant"}}, "skill_point": {Values: []string{"shoot"}},
		"change": {Values: []string{"swap"}}, "swap": {Values: []string{"fight", "notice"}}}, false, 1)
	if !f.Done {
		t.Fatalf("not done: %+v", f.Next)
	}
	if c.Skills["shoot"] != 1 || c.Skills["fight"] != 2 || c.Skills["notice"] != 1 || len(c.Milestones) != 2 || c.Milestones[1].Kind != "significant" {
		t.Errorf("significant: %+v %+v", c.Skills, c.Milestones)
	}
	// Raising a Fair skill to Good breaks the columns when there is no Fair
	// left to hold it up.
	c2 := &Character{Skills: map[string]int{"fight": 3, "notice": 2, "will": 1, "lore": 1}, Refresh: 3}
	f = LevelUp(r, c2, 1, Answers{"milestone": {Values: []string{"significant"}}, "skill_point": {Values: []string{"notice"}}}, false, 1)
	if f.Done || f.Next.Step != "skill_point" || f.Next.Error == "" {
		t.Errorf("columns: %+v", f.Next)
	}
	// A major milestone: refresh, and a stunt bought with it.
	c3 := sample()
	f = LevelUp(r, c3, 1, Answers{"milestone": {Values: []string{"major"}}, "high_concept": {Skip: true}, "skill_point": {Skip: true},
		"change": {Values: []string{"buy"}}, "stunt_in": {Values: []string{"Called Shot"}}}, false, 1)
	if !f.Done || c3.Refresh != 2 || len(c3.Stunts) != 5 || c3.SkillPoints != 1 {
		t.Errorf("major: done %v refresh %d stunts %d points %d %+v", f.Done, c3.Refresh, len(c3.Stunts), c3.SkillPoints, f.Next)
	}
	// Refresh never below 1.
	c4 := sample()
	c4.Refresh = 1
	f = LevelUp(r, c4, 1, Answers{"milestone": {Values: []string{"minor"}}, "change": {Values: []string{"buy"}}, "stunt_in": {Values: []string{"Called Shot"}}}, false, 1)
	if f.Done {
		t.Error("buying a stunt at refresh 1 is refused")
	}
}

func TestNPCs(t *testing.T) {
	r := Load()
	rng := rand.New(rand.NewSource(5))
	n := MakeNPC(rng, r, NPCRequest{Kind: "nameless", Quality: "good", Role: "thug", Count: 4})
	if n.Count != 4 || len(n.Stress) != 2 || n.Top() != 3 || len(n.Aspects) == 0 {
		t.Errorf("good thugs: %+v", n)
	}
	if n := MakeNPC(rng, r, NPCRequest{Kind: "nameless", Role: "guard"}); len(n.Stress) != 0 || n.Top() != 1 {
		t.Errorf("an Average NPC has no boxes: %+v", n)
	}
	s := MakeNPC(rng, r, NPCRequest{Kind: "supporting", Role: "brute", Peak: 5})
	if s.Top() != 5 || len(s.Skills) != 4 || s.HighConcept == "" || len(s.Stunts) != 1 || !reflect.DeepEqual(s.Consequences, []string{"mild", "moderate"}) {
		t.Errorf("supporting: %+v", s)
	}
	if len(s.Stress) != 4 {
		t.Errorf("a brute's Superb... Good Physique gives 3 and 4: %+v", s.Stress)
	}
	m := MakeNPC(rng, r, NPCRequest{Kind: "main", Role: "schemer"})
	if m.Top() != 4 || len(m.Skills) != 10 || len(m.Consequences) != 3 || len(m.Stunts) < 2 {
		t.Errorf("main: %+v", m)
	}
	if !strings.Contains(NPCText(n), "a mob rolling at +3") || !strings.Contains(NPCOrg(m), ":FATE_NPC_KIND: main") {
		t.Errorf("text:\n%s\n%s", NPCText(n), NPCOrg(m))
	}
	if out, left := MobHit(4, 2, 7); out != 2 || left != 1 {
		t.Errorf("mob hit: %d %d", out, left)
	}
	if out, _ := MobHit(3, 0, 5); out != 3 {
		t.Errorf("Average mob: %d", out)
	}
}

// The same cases are in worg's fate.test.ts (rate).
func TestRate(t *testing.T) {
	cases := []struct {
		size, peak int
		foes       []Foe
		threat     float64
		diff       string
	}{
		{4, 4, []Foe{{Kind: "nameless", Quality: "average", Count: 6}}, 1.5, "easy"},
		{4, 4, []Foe{{Kind: "nameless", Quality: "good", Count: 4}, {Kind: "supporting"}}, 4.5, "even"},
		{3, 4, []Foe{{Kind: "main", Peak: 5}, {Kind: "nameless", Quality: "fair", Count: 2}}, 5.5, "overwhelming"},
		{4, 4, []Foe{{Kind: "supporting", Peak: 3}, {Kind: "main", Peak: 4}}, 4.13, "even"},
		{4, 4, []Foe{{Kind: "main", Peak: 5}, {Kind: "supporting"}}, 6, "hard"},
	}
	for _, c := range cases {
		rt := Rate(c.size, c.peak, c.foes)
		if rt.Threat != c.threat || rt.Difficulty != c.diff {
			t.Errorf("%+v: %v %s, want %v %s", c.foes, rt.Threat, rt.Difficulty, c.threat, c.diff)
		}
	}
	if PartyPeak([]int{4, 4, 5}) != 4 || PartyPeak(nil) != 4 {
		t.Error("party peak")
	}
}

func TestTerminal(t *testing.T) {
	s := Compute(sample(), Load())
	out := Terminal(s, false)
	for _, want := range []string{"Wren Ashdown", "Great (+4)", "Burglary", "Ninja Vanish.", "[1]", "Moderate", "Deep Cut *", "Refresh 2"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in\n%s", want, out)
		}
	}
}
