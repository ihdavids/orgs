package cosmere

import (
	"math/rand"
	"strings"
	"testing"

	"github.com/ihdavids/orgs/internal/common/dnd"
)

func TestDataLoads(t *testing.T) {
	r := Load()
	if len(r.Problems) > 0 {
		t.Fatalf("data problems: %v", r.Problems)
	}
	if n := len(r.CoreSkills()); n != 18 {
		t.Errorf("%d core skills, want 18", n)
	}
	for _, s := range []string{Stormlight, Mistborn} {
		heroic := 0
		for _, p := range r.PathsFor(s) {
			if p.Kind == "heroic" {
				heroic++
				if r.Talent(p.KeyTalent) == nil {
					t.Errorf("%s: %s's key talent %q is not a talent", s, p.Name, p.KeyTalent)
				}
				if len(p.Skills) == 0 || r.Skill(p.Skills[0]) == nil {
					t.Errorf("%s has no starting skill", p.Name)
				}
			}
		}
		if heroic != 6 {
			t.Errorf("%s: %d heroic paths, want 6", s, heroic)
		}
		if len(r.WeaponsFor(s)) == 0 || len(r.ArmorFor(s)) == 0 || len(r.CulturesFor(s)) < 2 || len(r.AncestriesFor(s)) == 0 {
			t.Errorf("%s is missing gear, cultures or ancestries", s)
		}
	}
	for _, w := range r.Weapons {
		if w.Damage != "" && !strings.Contains(w.Damage, "d") {
			t.Errorf("weapon %s damage %q", w.Id, w.Damage)
		}
	}
	if r.Metal("tin") == nil || r.Metal("coinshot") == nil {
		t.Errorf("metals")
	}
}

func TestAttributeTables(t *testing.T) {
	// The values the pregens print.
	for _, c := range []struct {
		n             int
		move, lift    int
		recov, senses string
	}{{1, 25, 200, "1d6", "10 ft."}, {2, 25, 200, "1d6", "10 ft."}, {3, 30, 500, "1d8", "20 ft."}, {5, 40, 1000, "1d10", "50 ft."}} {
		if Movement(c.n) != c.move || Lifting(c.n) != c.lift || RecoveryDie(c.n) != c.recov || SensesRange(c.n) != c.senses {
			t.Errorf("score %d: %d %d %s %s", c.n, Movement(c.n), Lifting(c.n), RecoveryDie(c.n), SensesRange(c.n))
		}
	}
	if TierOf(1) != 1 || TierOf(5) != 1 || TierOf(6) != 2 || TierOf(21) != 5 || TierOf(30) != 5 {
		t.Errorf("tiers")
	}
}

// Every pregen computes to what its sheet prints.
func TestPregensCompute(t *testing.T) {
	r := Load()
	if len(r.Pregens) < 10 {
		t.Fatalf("%d pregens", len(r.Pregens))
	}
	type printed struct {
		Defenses       map[string]int `yaml:"defenses"`
		Health, Focus  int
	}
	for _, pg := range r.Pregens {
		if len(pg.Attrs) != 6 {
			continue
		}
		c := FromPregen(pg, r)
		s := Compute(c, r)
		if s.Health.Max != 10+pg.Attrs["str"] {
			t.Errorf("%s health %d", pg.Name, s.Health.Max)
		}
		if s.Focus.Max != 2+pg.Attrs["wil"] {
			t.Errorf("%s focus %d", pg.Name, s.Focus.Max)
		}
		for k, v := range pg.Skills {
			if got := c.Ranks()[k]; got != v {
				t.Errorf("%s %s rank %d, printed %d", pg.Name, k, got, v)
			}
		}
		if len(s.Talents) != len(pg.Talents) {
			t.Errorf("%s talents %v", pg.Name, s.Talents)
		}
		for _, tl := range s.Talents {
			if tl.Custom {
				t.Errorf("%s: talent %s is not in the data", pg.Name, tl.Id)
			}
		}
	}
	// Abena, printed: shortbow +5 (1d6 + 5 keen), unarmed +2 (3 impact).
	for _, pg := range r.Pregens {
		if pg.Id != "abena" {
			continue
		}
		s := Compute(FromPregen(pg, r), r)
		got := map[string]string{}
		for _, w := range s.Weapons {
			got[w.Id] = signed(w.Mod) + " " + w.Hit
		}
		if got["shortbow"] != "+5 1d6 + 5 keen" || got["unarmed"] != "+2 3 impact" {
			t.Errorf("Abena's attacks: %v", got)
		}
		if s.Defenses["physical"] != 15 || s.Movement != 30 || s.Recovery != "1d6" || s.Senses != "20 ft." {
			t.Errorf("Abena: %+v %d %s %s", s.Defenses, s.Movement, s.Recovery, s.Senses)
		}
	}
}

func TestRandomBuildsToTwentyOne(t *testing.T) {
	r := Load()
	for _, setting := range []string{Stormlight, Mistborn} {
		for seed := int64(1); seed <= 12; seed++ {
			f := Build(r, BuildRequest{Setting: setting, Level: 21, Random: true, Seed: seed}, nil)
			if !f.Done {
				t.Fatalf("%s seed %d stopped at %s: %s", setting, seed, f.Next.Step, f.Next.Error)
			}
			c := f.Character
			s := Compute(c, r)
			if c.Level != 21 {
				t.Fatalf("level %d", c.Level)
			}
			total := 0
			for _, a := range Attrs {
				total += s.Attrs[a]
				if s.Attrs[a] > 5 {
					t.Errorf("%s above 5", a)
				}
			}
			if total != 12+6 {
				t.Errorf("%s seed %d: %d attribute points", setting, seed, total)
			}
			for _, sk := range s.Skills {
				if sk.Rank > 5 {
					t.Errorf("%s rank %d", sk.Name, sk.Rank)
				}
			}
			// 10+str at 1, then 4*5 + 5*4 + 5*3 + 5*2 ... and str at 6/11/16, +1 at 21
			want := 10 + 4*5 + 5*4 + 5*3 + 5*2 + 1 + 4*s.Attrs["str"]
			if s.Health.Max != want {
				t.Errorf("%s seed %d: health %d, want %d", setting, seed, s.Health.Max, want)
			}
			// Round trip through the org file.
			back, err := Parse(strings.Split(Org(c, r), "\n"))
			if err != nil {
				t.Fatal(err)
			}
			if Terminal(Compute(back, r), false) != Terminal(s, false) {
				t.Errorf("%s seed %d does not round trip", setting, seed)
			}
		}
	}
}

func TestBuildAsks(t *testing.T) {
	r := Load()
	ans := Answers{}
	req := BuildRequest{Name: "Tess", Setting: Stormlight, Seed: 7}
	f := Build(r, req, ans)
	if f.Next.Step != "start" {
		t.Fatalf("first question %s", f.Next.Step)
	}
	ans["start"] = dnd.Answer{Values: []string{"new"}}
	ans["ancestry"] = dnd.Answer{Values: []string{"human"}}
	ans["culture"] = dnd.Answer{Values: []string{"alethi", "My Own Village"}}
	ans["path"] = dnd.Answer{Values: []string{"hunter"}}
	f = Build(r, req, ans)
	if f.Next.Step != "attributes" || f.Next.Kind != "points" {
		t.Fatalf("then %s (%s)", f.Next.Step, f.Next.Kind)
	}
	ans["attributes"] = dnd.Answer{Numbers: map[string]int{"str": 4, "spd": 3, "int": 2, "wil": 1, "awa": 1, "pre": 1}}
	if f = Build(r, req, ans); f.Next.Error == "" {
		t.Errorf("a 4 was taken")
	}
	ans["attributes"] = dnd.Answer{Numbers: map[string]int{"str": 2, "spd": 3, "int": 2, "wil": 1, "awa": 3, "pre": 1}}
	ans["skills"] = dnd.Answer{Numbers: map[string]int{"perception": 2, "light_weaponry": 2}}
	if f = Build(r, req, ans); f.Next.Step != "skills" || !strings.Contains(f.Next.Error, "rank 3") {
		t.Fatalf("perception 3 at level 1 was taken: %s %q", f.Next.Step, f.Next.Error)
	}
	ans["skills"] = dnd.Answer{Numbers: map[string]int{"perception": 1, "light_weaponry": 2, "survival": 1}}
	ans["bonus"] = dnd.Answer{Values: []string{"tagging_shot"}}
	ans["expertises"] = dnd.Answer{Values: []string{"shortbow", "Botany"}}
	ans["weapons"] = dnd.Answer{Values: []string{"shortbow"}}
	ans["armor"] = dnd.Answer{Skip: true}
	ans["story"] = dnd.Answer{Values: []string{"Help those who suffer", "Reckless", "Earn respect", "", ""}}
	f = Build(r, req, ans)
	if !f.Done {
		t.Fatalf("stopped at %s: %s", f.Next.Step, f.Next.Error)
	}
	s := Compute(f.Character, r)
	if s.Skills[0].Name == "" || s.Health.Max != 12 || s.Focus.Max != 3 || len(s.Expertises) != 4 || s.Expertises[1].Name != "My Own Village" {
		t.Errorf("sheet: health %d focus %d expertises %+v", s.Health.Max, s.Focus.Max, s.Expertises)
	}
	if r := c(s, "perception"); r != 2 {
		t.Errorf("perception rank %d (1 from the path)", r)
	}
	// Level up: level 3 brings an attribute point.
	ch := f.Character
	lf := LevelUp(r, ch, 2, Answers{}, true, 3)
	if !lf.Done || ch.Level != 3 || len(lf.Gained) == 0 {
		t.Fatalf("level up: %+v", lf)
	}
	if Compute(ch, r).Health.Max != 22 {
		t.Errorf("level 3 health %d", Compute(ch, r).Health.Max)
	}
}

func c(s *Sheet, id string) int {
	for _, sk := range s.Skills {
		if sk.Id == id {
			return sk.Rank
		}
	}
	return -1
}

func TestMistingPregen(t *testing.T) {
	r := Load()
	for _, pg := range r.Pregens {
		if pg.Id != "toraven" {
			continue
		}
		s := Compute(FromPregen(pg, r), r)
		if s.Investiture == nil || s.Investiture.Max != 2+3 {
			t.Errorf("Toraven's Investiture %+v", s.Investiture)
		}
		if c(s, "allomancy") != 2 {
			t.Errorf("allomancy rank %d", c(s, "allomancy"))
		}
		if len(s.Paths) != 2 {
			t.Errorf("paths %+v", s.Paths)
		}
	}
}

func TestRests(t *testing.T) {
	r := Load()
	ch := Build(r, BuildRequest{Setting: Mistborn, Random: true, Seed: 3}, nil).Character
	ch.Damage, ch.FocusSpent, ch.Conditions = 5, 2, []string{"Exhausted -2", "Prone"}
	out, err := TakeRest(ch, r, "recover", "", 0, 1)
	if err != nil || !ch.Recovered || len(out) != 1 {
		t.Fatalf("recover: %v %v", out, err)
	}
	if _, err := TakeRest(ch, r, "recover", "", 0, 1); err == nil {
		t.Errorf("recovered twice in a scene")
	}
	TakeRest(ch, r, "long", "", 0, 1)
	if ch.Damage != 0 || ch.FocusSpent != 0 || ch.Conditions[0] != "Exhausted -1" || ch.Recovered {
		t.Errorf("after a long rest: %+v", ch)
	}
	if n, v := ConditionValue("Exhausted [−2]"); n != "Exhausted" || v != -2 {
		t.Errorf("%s %d", n, v)
	}
}

// Twin: worg/src/cosmere.test.ts has the same cases.
func TestRate(t *testing.T) {
	for _, c := range []struct {
		tier, size int
		foes       []EncounterFoe
		threat     float64
		diff       string
	}{
		{1, 4, []EncounterFoe{{Name: "a", Tier: 1, Role: "rival", Count: 4}}, 4, "fair"},
		{1, 4, []EncounterFoe{{Name: "a", Tier: 1, Role: "minion", Count: 4}}, 2, "easy"},
		{1, 4, []EncounterFoe{{Name: "a", Tier: 1, Role: "boss", Count: 1}, {Name: "b", Tier: 1, Role: "minion", Count: 4}}, 6, "hard"},
		{2, 3, []EncounterFoe{{Name: "a", Tier: 3, Role: "rival", Count: 2}}, 4, "hard"},
		{2, 5, []EncounterFoe{{Name: "a", Tier: 1, Role: "rival", Count: 4}}, 2, "easy"},
		{1, 2, []EncounterFoe{{Name: "a", Tier: 2, Role: "boss", Count: 1}}, 8, "deadly"},
	} {
		rt := Rate(c.tier, c.size, c.foes)
		if rt.Threat != c.threat || rt.Difficulty != c.diff {
			t.Errorf("%+v: %v %s, want %v %s", c, rt.Threat, rt.Difficulty, c.threat, c.diff)
		}
	}
	if PartyTier([]int{1, 5, 6, 7}) != 2 || PartyTier([]int{5, 6}) != 2 {
		t.Errorf("party tier")
	}
}

func TestMakeAdversary(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	for _, kind := range AdversaryKindNames() {
		for tier := 1; tier <= 4; tier++ {
			for _, role := range []string{"minion", "rival", "boss"} {
				a := MakeAdversary(rng, Stormlight, "", kind, role, tier)
				if a.Health <= 0 || a.Actions[0].Attack == nil || a.Defenses["physical"] < 12 {
					t.Errorf("%s %d %s: %+v", kind, tier, role, a)
				}
				if AdversaryText(a, false) == "" {
					t.Errorf("no text")
				}
			}
		}
	}
	// Close to the printed ones: a tier 1 minion soldier and a tier 2 rival brute.
	m := MakeAdversary(rng, Stormlight, "", "soldier", "minion", 1)
	if m.Health < 10 || m.Health > 20 || *m.Actions[0].Attack < 2 || *m.Actions[0].Attack > 5 {
		t.Errorf("tier 1 minion: health %d attack %d", m.Health, *m.Actions[0].Attack)
	}
	b := MakeAdversary(rng, Mistborn, "", "brute", "rival", 2)
	if b.Health < 40 || b.Health > 70 || *b.Actions[0].Attack < 6 || *b.Actions[0].Attack > 9 {
		t.Errorf("tier 2 rival: health %d attack %d", b.Health, *b.Actions[0].Attack)
	}
}

func TestInjury(t *testing.T) {
	for total, want := range map[int]string{-6: "death", 0: "permanent injury", 5: "vicious injury", 15: "shallow injury", 16: "flesh wound"} {
		if got, _ := InjuryResult(total); got != want {
			t.Errorf("%d: %s", total, got)
		}
	}
	if f, b := PlotFace(2); f != "complication" || b != 4 {
		t.Errorf("plot 2")
	}
}
