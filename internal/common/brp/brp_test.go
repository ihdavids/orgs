package brp

import (
	"math/rand"
	"strings"
	"testing"

	"github.com/ihdavids/orgs/internal/common/dnd"
	"github.com/ihdavids/orgs/internal/common/ttrpg"
)

// The same cases are in worg/src/brp.test.ts: keep them together.

func TestSuccessLevels(t *testing.T) {
	for _, c := range []struct {
		chance, roll int
		want         Level
	}{
		{50, 1, Critical}, {50, 3, Critical}, {50, 4, Special}, {50, 10, Special}, {50, 11, Success}, {50, 50, Success},
		{50, 51, Failure}, {50, 97, Failure}, {50, 98, Fumble}, {50, 100, Fumble},
		{45, 3, Critical}, {45, 4, Special}, {45, 9, Special}, {45, 10, Success}, {45, 98, Fumble}, {45, 97, Failure},
		{5, 1, Critical}, {5, 2, Success}, {5, 6, Failure}, {5, 95, Failure}, {5, 96, Fumble},
		{100, 99, Success}, {100, 100, Fumble}, {120, 100, Fumble}, {120, 6, Critical},
		{0, 1, Critical}, {0, 2, Failure},
	} {
		if got := LevelOf(c.roll, c.chance); got != c.want {
			t.Errorf("%d against %d%%: %s, want %s", c.roll, c.chance, got, c.want)
		}
	}
}

func TestResistanceAndModifiers(t *testing.T) {
	for _, c := range [][3]int{{10, 10, 50}, {12, 10, 60}, {10, 12, 40}, {20, 10, 100}, {30, 10, 100}, {5, 15, 0}, {6, 15, 5}} {
		if got := Resistance(c[0], c[1]); got != c[2] {
			t.Errorf("resistance %d vs %d: %d, want %d", c[0], c[1], got, c[2])
		}
	}
	for _, c := range []struct {
		str, siz int
		want     string
	}{{6, 6, "-1d6"}, {8, 8, "-1d4"}, {12, 12, ""}, {13, 12, "+1d4"}, {16, 16, "+1d4"}, {20, 20, "+1d6"}, {28, 28, "+2d6"}, {36, 36, "+3d6"}} {
		if got := DamageModifier(c.str, c.siz); got != c.want {
			t.Errorf("damage modifier %d+%d: %q, want %q", c.str, c.siz, got, c.want)
		}
	}
	if HitPoints(11, 14) != 13 || HitPoints(12, 12) != 12 || MajorWound(13) != 7 {
		t.Errorf("hit points: %d %d %d", HitPoints(11, 14), HitPoints(12, 12), MajorWound(13))
	}
	if HalfModifier("+1d6") != "+1d3" || HalfModifier("+2d6") != "+1d6" || HalfModifier("-1d4") != "-1d4" {
		t.Errorf("half modifiers")
	}
	if a := AverageDamage("1d8+1", "+1d4"); a != 8 {
		t.Errorf("1d8+1+1d4 averages %v", a)
	}
}

func TestRating(t *testing.T) {
	hero := Fighter{Name: "hero", HP: 13, Chance: 50, Damage: 5.5}
	if w := Worth(hero); w != 1 {
		t.Fatalf("a fresh hero is worth %v", w)
	}
	party := []Fighter{hero, hero, hero, hero}
	for _, c := range []struct {
		foes []Fighter
		want string
	}{
		{[]Fighter{{Name: "rat", HP: 4, Chance: 40, Damage: 2, Count: 3}}, "easy"},
		{[]Fighter{{Name: "bandit", HP: 13, Chance: 50, Damage: 5.5, Count: 4}}, "fair"},
		{[]Fighter{{Name: "bandit", HP: 13, Chance: 50, Damage: 5.5, Count: 6}}, "hard"},
		{[]Fighter{{Name: "troll", HP: 30, Armor: 4, Chance: 70, Damage: 12}}, "deadly"},
	} {
		if got := Rate(party, c.foes); got.Difficulty != c.want {
			t.Errorf("%v: %s (%v), want %s", c.foes, got.Difficulty, got.Ratio, c.want)
		}
	}
}

func TestDataLoads(t *testing.T) {
	r := Load()
	if len(r.Skills) < 40 || len(r.Professions) < 12 || len(r.Creatures) < 8 {
		t.Fatalf("data: %d skills, %d professions, %d creatures", len(r.Skills), len(r.Professions), len(r.Creatures))
	}
	for _, p := range r.Professions {
		for _, s := range p.Skills {
			if r.Skill(s) == nil {
				t.Errorf("%s names an unknown skill %q", p.Id, s)
			}
		}
		for _, w := range p.Weapons {
			if r.Weapon(w) == nil {
				t.Errorf("%s names an unknown weapon %q", p.Id, w)
			}
		}
		if p.Armor != "" && r.ArmorOf(p.Armor) == nil {
			t.Errorf("%s names an unknown armor %q", p.Id, p.Armor)
		}
	}
	for _, w := range r.Weapons {
		if r.Skill(w.Skill) == nil {
			t.Errorf("%s uses an unknown skill %q", w.Id, w.Skill)
		}
	}
	if !ttrpg.Of(ttrpg.BRP).Ready {
		t.Errorf("not ready")
	}
}

func TestRandomBuildRoundTrips(t *testing.T) {
	r := Load()
	for seed := int64(1); seed <= 25; seed++ {
		f := Build(r, BuildRequest{Name: "Mara Voss", Random: true, Seed: seed}, nil)
		if !f.Done {
			t.Fatalf("seed %d: stuck at %s: %s", seed, f.Next.Step, f.Next.Error)
		}
		c := f.Character
		total := 0
		for _, v := range c.Skills {
			if v > SkillCap {
				t.Errorf("seed %d: a skill at %d", seed, v)
			}
		}
		for _, k := range Chars {
			total += c.Chars[k]
		}
		if total < 7*3 {
			t.Errorf("seed %d: characteristics %v", seed, c.Chars)
		}
		org := Org(c, r)
		back, err := Parse(strings.Split(org, "\n"))
		if err != nil {
			t.Fatal(err)
		}
		if Org(back, r) != org {
			t.Errorf("seed %d: the file does not read back as written:\n%s\n---\n%s", seed, org, Org(back, r))
		}
		s := Compute(back, r)
		if s.HP.Max != HitPoints(c.Chars["con"], c.Chars["siz"]) || len(s.Weapons) == 0 {
			t.Errorf("seed %d: sheet %+v", seed, s.HP)
		}
		if !strings.Contains(Terminal(s, false), "Mara Voss") {
			t.Errorf("terminal sheet has no name")
		}
	}
}

func TestBuildAsked(t *testing.T) {
	r := Load()
	ans := Answers{}
	f := Build(r, BuildRequest{Seed: 9}, ans)
	if f.Next == nil || f.Next.Step != "name" {
		t.Fatalf("first question %+v", f.Next)
	}
	ans["name"] = dnd.Answer{Text: "Ivo Pike"}
	ans["concept"] = dnd.Answer{Values: []string{"A tired detective", "The capital", "he/him"}}
	ans["era"] = dnd.Answer{Values: []string{"modern"}}
	ans["method"] = dnd.Answer{Values: []string{"points"}}
	ans["characteristics"] = dnd.Answer{Numbers: map[string]int{"str": 11, "con": 12, "siz": 12, "int": 14, "pow": 10, "dex": 12, "cha": 9}}
	f = Build(r, BuildRequest{Seed: 9}, ans)
	if f.Next.Step != "profession" || f.Next.Error != "" {
		t.Fatalf("after characteristics: %s %q", f.Next.Step, f.Next.Error)
	}
	ans["profession"] = dnd.Answer{Values: []string{"detective"}}
	f = Build(r, BuildRequest{Seed: 9}, ans)
	if f.Next.Step != "professional" || f.Next.Kind != "points" || f.Next.Max != 300 {
		t.Fatalf("professional: %+v", f.Next)
	}
	ans["professional"] = dnd.Answer{Numbers: map[string]int{"firearm": 50, "spot": 40, "insight": 40, "research": 40, "persuade": 40, "listen": 40, "knowledge": 50}}
	f = Build(r, BuildRequest{Seed: 9}, ans)
	if f.Next.Step != "personal" || f.Next.Max != 140 {
		t.Fatalf("personal: %s %d %q", f.Next.Step, f.Next.Max, f.Next.Error)
	}
	ans["personal"] = dnd.Answer{Numbers: map[string]int{"dodge": 40, "drive": 30, "brawl": 40, "stealth": 30}}
	ans["specialties"] = dnd.Answer{Values: []string{"", "Law"}} // firearm, knowledge
	ans["weapons"] = dnd.Answer{Values: []string{"revolver"}}
	ans["armor"] = dnd.Answer{Values: []string{"none"}}
	ans["story"] = dnd.Answer{Values: []string{"Twenty years on the force.", "Close the last case", "My old partner", "Rumpled"}}
	f = Build(r, BuildRequest{Seed: 9}, ans)
	if !f.Done {
		t.Fatalf("not done: %s %q", f.Next.Step, f.Next.Error)
	}
	c := f.Character
	if c.Skills["firearm"] != 70 || c.Skills["knowledge(law)"] != 55 || c.Skills["dodge"] != 64 {
		t.Errorf("skills %v", c.Skills)
	}
	s := Compute(c, r)
	if s.HP.Max != 12 || s.DamageMod != "" || s.Weapons[1].Name != "Revolver" || s.Weapons[1].Chance != 70 {
		t.Errorf("sheet: hp %d db %q weapons %+v", s.HP.Max, s.DamageMod, s.Weapons)
	}
	// A skill pushed past the cap is refused.
	ans["personal"] = dnd.Answer{Numbers: map[string]int{"firearm": 140}}
	f = Build(r, BuildRequest{Seed: 9}, ans)
	if f.Next == nil || f.Next.Step != "personal" || !strings.Contains(f.Next.Error, "past 75") {
		t.Errorf("cap not enforced: %+v", f.Next)
	}
}

func TestRestsAndExperience(t *testing.T) {
	r := Load()
	c := &Character{Name: "Test", Chars: map[string]int{"str": 12, "con": 12, "siz": 12, "int": 12, "pow": 12, "dex": 12, "cha": 12},
		Skills: map[string]int{"spot": 40, "brawl": 97}, Checks: []string{"spot", "brawl"}, Damage: 5, PPSpent: 4}
	if msg := Hurt(c, r, 9, 2, "broken arm"); !strings.Contains(msg, "major wound") || c.Damage != 12 {
		t.Errorf("hurt: %s, damage %d, wounds %v", msg, c.Damage, c.MajorWounds)
	}
	if _, err := TakeRest(c, r, "firstaid", 3, ""); err != nil || c.Damage >= 12 || c.Damage < 9 {
		t.Errorf("first aid: %v damage %d", err, c.Damage)
	}
	TakeRest(c, r, "night", 1, "")
	if c.PPSpent != 0 {
		t.Errorf("a night did not refill power points")
	}
	got, err := TakeRest(c, r, "session", 42, ImproveFlat)
	if err != nil || len(got) != 2 || len(c.Checks) != 0 || c.Sessions != 1 {
		t.Fatalf("session: %v %v checks %v", got, err, c.Checks)
	}
	if c.Skills["brawl"] < 97 {
		t.Errorf("brawl went down")
	}
	again, _ := TakeRest(&Character{Name: "x", Chars: c.Chars, Skills: map[string]int{"spot": 40}, Checks: []string{"spot"}}, r, "session", 42, ImproveFlat)
	again2, _ := TakeRest(&Character{Name: "x", Chars: c.Chars, Skills: map[string]int{"spot": 40}, Checks: []string{"spot"}}, r, "session", 42, ImproveFlat)
	if strings.Join(again, "") != strings.Join(again2, "") {
		t.Errorf("not deterministic per seed")
	}
	if _, err := TakeRest(c, r, "session", 1, ""); err == nil {
		t.Errorf("experience with nothing ticked should say so")
	}
}

func TestCreatures(t *testing.T) {
	for tier := 1; tier <= 4; tier++ {
		for _, k := range CreatureKindNames() {
			c := MakeCreature(rand.New(rand.NewSource(int64(tier))), "Thing", k["id"], tier)
			if c.HP <= 0 || len(c.Attacks) == 0 || c.Tier != tier {
				t.Errorf("%s tier %d: %+v", k["id"], tier, c)
			}
			org := CreatureOrg(c)
			if !strings.Contains(org, ":BRP_HP:") || !strings.Contains(org, ":creature:") {
				t.Errorf("creature org: %s", org)
			}
		}
	}
	a := FighterOf(MakeCreature(rand.New(rand.NewSource(1)), "x", "beast", 1), 1)
	b := FighterOf(MakeCreature(rand.New(rand.NewSource(1)), "x", "beast", 3), 1)
	if Worth(b) <= Worth(a) {
		t.Errorf("a tier 3 beast is not worth more than a tier 1: %v %v", Worth(a), Worth(b))
	}
}

func TestLevelUp(t *testing.T) {
	r := Load()
	c := &Character{Name: "x", Chars: map[string]int{"int": 12}, Skills: map[string]int{"spot": 30}, Checks: []string{"spot"}}
	f := LevelUp(r, c, nil, false, 5)
	if f.Done || f.Next.Step != "experience" {
		t.Fatalf("first: %+v", f.Next)
	}
	f = LevelUp(r, c, Answers{"experience": {Values: []string{"3"}}}, false, 5)
	if !f.Done || len(f.Gained) != 1 || len(c.Checks) != 0 {
		t.Fatalf("done: %+v %v", f.Next, f.Gained)
	}
}
