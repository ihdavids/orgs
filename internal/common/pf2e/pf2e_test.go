package pf2e

import (
	"reflect"
	"strings"
	"testing"

	"github.com/ihdavids/orgs/internal/common/dnd"
)

func TestDataLoads(t *testing.T) {
	r := Load()
	if len(r.Classes) != 16 || len(r.Ancestries) < 16 || len(r.Feats) < 1000 || len(r.Spells) < 500 || len(r.Creatures) < 400 {
		t.Fatalf("short data: %d classes, %d ancestries, %d feats, %d spells, %d creatures",
			len(r.Classes), len(r.Ancestries), len(r.Feats), len(r.Spells), len(r.Creatures))
	}
	for _, c := range r.Classes {
		for _, f := range c.Features {
			if r.ClassFeature(f.Id) == nil {
				t.Errorf("%s: feature %s missing", c.Id, f.Id)
			}
		}
	}
}

func TestProficiencyMaths(t *testing.T) {
	for _, c := range []struct{ rank, level, want int }{{0, 5, 0}, {1, 1, 3}, {2, 5, 9}, {3, 13, 19}, {4, 20, 28}} {
		if got := ProfBonus(c.rank, c.level); got != c.want {
			t.Errorf("ProfBonus(%d,%d) = %d, want %d", c.rank, c.level, got, c.want)
		}
	}
	// A wizard's slots: 2 at level 1 (+1 curriculum), and a 10th rank at 19.
	if s := SlotsAt("wizard", 1); s[1] != 3 {
		t.Errorf("wizard 1: %v", s)
	}
	if s := SlotsAt("sorcerer", 2); s[1] != 4 {
		t.Errorf("sorcerer 2: %v", s)
	}
	if s := SlotsAt("cleric", 19); s[9] != 3 || s[10] != 1 {
		t.Errorf("cleric 19: %v", s)
	}
	if s := SlotsAt("bard", 17); s[9] != 2 || s[8] != 3 {
		t.Errorf("bard 17: %v", s)
	}
}

// A level-1 fighter, built by hand, has the numbers Player Core gives.
func TestFighterNumbers(t *testing.T) {
	r := Load()
	c := &Character{Name: "Valeros", Level: 1, Ancestry: "human", Heritage: "skilled-human", Background: "warrior",
		Class: "fighter", Key: "str", AncestryBoosts: []string{"str", "con"}, BackgroundBoosts: []string{"str", "con"},
		FreeBoosts: []string{"str", "dex", "con", "wis"}, Skills: []string{"athletics", "intimidation", "survival", "medicine"},
		Weapons: []string{"longsword"}, Armor: "chain-mail", Shield: "steel-shield", Choices: map[string]string{}}
	s := Compute(c, r)
	if s.Attrs["str"] != 4 || s.Attrs["con"] != 3 || s.Attrs["dex"] != 1 {
		t.Fatalf("attrs %v", s.Attrs)
	}
	// 8 (human) + 10 + 3 (Con)
	if s.HPMax != 21 {
		t.Errorf("HP %d, want 21", s.HPMax)
	}
	// 10 + Dex 1 (cap 1) + trained 3 + chain mail 4
	if s.AC.Bonus != 18 {
		t.Errorf("AC %d (%v), want 18", s.AC.Bonus, s.AC.Parts)
	}
	// expert 5 + Str 4
	if st := s.Strikes[0]; st.Attack != 9 || st.Damage != "1d8+4" || st.MAP != [2]int{4, -1} {
		t.Errorf("longsword %+v", st)
	}
	if s.Perception.Bonus != 6 || s.Perception.Rank != Expert {
		t.Errorf("perception %+v", s.Perception)
	}
	if s.Saves[0].Bonus != 8 { // Fortitude: expert 5 + Con 3
		t.Errorf("fortitude %+v", s.Saves[0])
	}
	if s.ClassDC.Bonus != 17 { // 10 + trained 3 + Str 4
		t.Errorf("class DC %d", s.ClassDC.Bonus)
	}
	if s.Speed != 25 { // chain mail -5, Strength met: 0... human 25
		t.Errorf("speed %d %s", s.Speed, s.SpeedNote)
	}
	if len(s.Problems) > 0 {
		t.Errorf("problems %v", s.Problems)
	}
}

func TestBuildEveryClassToTwenty(t *testing.T) {
	r := Load()
	for i, cl := range r.Classes {
		ans := Answers{"class": dnd.Answer{Values: []string{cl.Id}}}
		f := Build(r, BuildRequest{Name: "Test " + cl.Name, Level: 20, Random: true, Seed: int64(i + 1)}, ans)
		if !f.Done {
			t.Errorf("%s: stopped at %s: %s", cl.Id, f.Next.Step, f.Next.Error)
			continue
		}
		c := f.Character
		s := Compute(c, r)
		if c.Level != 20 || s.HPMax < 100 {
			t.Errorf("%s: level %d, HP %d", cl.Id, c.Level, s.HPMax)
		}
		if len(s.Problems) > 0 {
			t.Errorf("%s: problems %v", cl.Id, s.Problems)
		}
		if cl.Casting != "" && (s.Casting == nil || s.Casting.Tradition == "" || s.Casting.Slots[10] != 1) {
			t.Errorf("%s: casting %+v", cl.Id, s.Casting)
		}
		feats := len(c.Taken())
		want := len(cl.FeatLevels.Ancestry) + len(cl.FeatLevels.Class) + len(cl.FeatLevels.General) + len(cl.FeatLevels.Skill)
		for _, t := range c.Taken() {
			if t.Slot == "bonus" {
				want++ // a feat that gave another (Ancestral Paragon)
			}
		}
		if feats != want {
			t.Errorf("%s: %d feats, want %d", cl.Id, feats, want)
		}
		// Round trip through the org file.
		org := Org(c, r)
		back, err := Parse(strings.Split(org, "\n"))
		if err != nil {
			t.Fatalf("%s: %v", cl.Id, err)
		}
		s2 := Compute(back, r)
		if s2.HPMax != s.HPMax || s2.AC.Bonus != s.AC.Bonus || !reflect.DeepEqual(s2.Attrs, s.Attrs) || len(back.Taken()) != feats {
			t.Errorf("%s: round trip changed the sheet:\n%s", cl.Id, org)
		}
	}
}

func TestLevelUpAndState(t *testing.T) {
	r := Load()
	f := Build(r, BuildRequest{Name: "Seoni", Level: 4, Random: true, Seed: 7}, Answers{"class": {Values: []string{"sorcerer"}}})
	if !f.Done {
		t.Fatalf("stopped at %s", f.Next.Step)
	}
	c := f.Character
	up := LevelUp(r, c, 1, nil, true, 3)
	if !up.Done || c.Level != 5 {
		t.Fatalf("level up: done %v level %d", up.Done, c.Level)
	}
	joined := strings.Join(up.Gained, "; ")
	if !strings.Contains(joined, "Hit Points") || !strings.Contains(joined, "rank 3 spells") {
		t.Errorf("gained: %s", joined)
	}
	lines := strings.Split(Org(c, r), "\n")
	out, err := SetProps(lines, map[string]string{"DAMAGE": "7", "CONDITIONS": "frightened 1"})
	if err != nil {
		t.Fatal(err)
	}
	back, _ := Parse(out)
	if back.Damage != 7 || len(back.Conditions) != 1 || len(out) != len(lines) {
		t.Errorf("set props: damage %d conditions %v, %d lines → %d", back.Damage, back.Conditions, len(lines), len(out))
	}
}

// The same cases as worg's pfcombat.test.ts.
func TestRate(t *testing.T) {
	// Four level-3 characters against a level-3 creature and two level-1s:
	// 40 + 20 + 20 = 80, moderate.
	r := Rate(3, 4, []EncounterFoe{{Name: "a", Level: 3, Count: 1}, {Name: "b", Level: 1, Count: 2}})
	if r.XP != 80 || r.Threat != "moderate" {
		t.Errorf("rate %+v", r)
	}
	// Five characters: budgets go up by the adjustment.
	if Budget("severe", 5) != 150 || Budget("trivial", 3) != 30 {
		t.Errorf("budgets %d %d", Budget("severe", 5), Budget("trivial", 3))
	}
	// An elite level-2 creature counts as level 3.
	if r := Rate(1, 4, []EncounterFoe{{Name: "x", Level: 2, Adjust: "elite"}}); r.XP != 80 {
		t.Errorf("elite %+v", r)
	}
	if r := Rate(1, 4, []EncounterFoe{{Name: "x", Level: 6}}); len(r.Warnings) == 0 {
		t.Errorf("no warning for +5")
	}
	for _, c := range []struct{ total, nat, dc, want int }{{25, 10, 15, 3}, {15, 10, 15, 2}, {14, 20, 15, 2}, {5, 3, 15, 0}, {20, 1, 15, 1}, {24, 20, 15, 3}} {
		if got := Degree(c.total, c.nat, c.dc); got != c.want {
			t.Errorf("Degree(%d,%d,%d) = %d, want %d", c.total, c.nat, c.dc, got, c.want)
		}
	}
	if PartyLevel([]int{3, 3, 4, 4}) != 4 || PartyLevel([]int{2, 3, 3}) != 3 || PartyLevel(nil) != 1 {
		t.Errorf("party level")
	}
}

func TestAdjustedAndTreasure(t *testing.T) {
	r := Load()
	g := r.Creature("goblin-warrior")
	if g == nil {
		t.Fatal("no goblin warrior")
	}
	e := Adjusted(g, "elite")
	if e.Level != g.Level+2 || e.AC != g.AC+2 || e.HP != g.HP+10 || e.Strikes[0].Bonus != g.Strikes[0].Bonus+2 {
		t.Errorf("elite goblin %+v from %+v", e, g)
	}
	if shiftDamage("2d8+6 slashing", 2) != "2d8+8 slashing" || shiftDamage("1d6 piercing", -2) != "1d6-2 piercing" {
		t.Errorf("shift damage")
	}
	l := r.Treasure(3, 4, "level", 1)
	if len(l.Items) < 8 || l.Currency.InGP() < 100 {
		t.Errorf("treasure %+v", l)
	}
	for _, it := range l.Items {
		if it.Level < 2 || it.Level > 4 {
			t.Errorf("level 3 treasure has a level %d %s", it.Level, it.Name)
		}
	}
}

func TestRests(t *testing.T) {
	r := Load()
	f := Build(r, BuildRequest{Name: "Kyra", Level: 3, Random: true, Seed: 5}, Answers{"class": {Values: []string{"cleric"}}})
	c := f.Character
	c.Damage, c.FocusSpent, c.SlotsUsed = 20, 1, map[int]int{1: 2}
	c.Conditions = []string{"fatigued", "drained 2", "frightened 1"}
	msg, err := TakeRest(c, r, "long", 0, 1)
	if err != nil {
		t.Fatal(err)
	}
	if c.FocusSpent != 0 || len(c.SlotsUsed) != 0 || strings.Join(c.Conditions, ",") != "drained 1,frightened 1" || c.Damage >= 20 {
		t.Errorf("after a night: %+v (%v)", c, msg)
	}
}

func TestBlurbSkipsActivation(t *testing.T) {
	got := blurb("Activate A (concentrate)\nRequirements You're trained in Athletics\nThis metal grasshopper is clasped to armor.\nWhen you activate it, make a Leap.", 200)
	if got != "This metal grasshopper is clasped to armor. When you activate it, make a Leap." {
		t.Fatalf("blurb = %q", got)
	}
	if blurb("Activate A", 50) != "Activate A" {
		t.Fatal("an item with only an activation line keeps it")
	}
}

// The sheet's skin, as Daggerheart's: kept through a refresh.
func TestSheetSkinKept(t *testing.T) {
	r := Load()
	f := Build(r, BuildRequest{Name: "Seoni", Level: 2, Random: true, Seed: 7}, Answers{"class": {Values: []string{"sorcerer"}}})
	lines := strings.Split(Org(f.Character, r), "\n")
	if !StateKeys["SHEET_SKIN"] {
		t.Fatal("SHEET_SKIN is not play state")
	}
	out, err := SetProps(lines, map[string]string{"SHEET_SKIN": "gilded-tome"})
	if err != nil {
		t.Fatal(err)
	}
	c, _ := Parse(out)
	if c.SheetSkin != "gilded-tome" {
		t.Fatalf("skin %q", c.SheetSkin)
	}
	again, _ := Parse(Refresh(out, c, r))
	if again.SheetSkin != "gilded-tome" {
		t.Fatalf("refresh lost the skin: %q", again.SheetSkin)
	}
}
