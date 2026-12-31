package daggerheart

import (
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/ihdavids/orgs/internal/common/dnd"
)

func TestDataIsWhole(t *testing.T) {
	r := Load()
	if len(r.Classes) != 13 || len(r.Subclasses) != 26 || len(r.Domains) != 10 {
		t.Fatalf("classes %d subclasses %d domains %d", len(r.Classes), len(r.Subclasses), len(r.Domains))
	}
	if len(r.Ancestries) != 24 || len(r.Communities) != 15 {
		t.Fatalf("ancestries %d communities %d", len(r.Ancestries), len(r.Communities))
	}
	for _, c := range r.Classes {
		if len(r.SubclassesOf(c.Id)) != 2 {
			t.Errorf("%s has %d subclasses", c.Name, len(r.SubclassesOf(c.Id)))
		}
		for _, d := range c.Domains {
			if r.Domain(d) == nil {
				t.Errorf("%s names unknown domain %s", c.Name, d)
			}
		}
		sg := c.Suggest
		if r.Weapon(sg.Primary) == nil || r.ArmorById(sg.Armor) == nil || (sg.Secondary != "" && r.Weapon(sg.Secondary) == nil) {
			t.Errorf("%s suggests gear that is not in the tables: %+v", c.Name, sg)
		}
		if len(r.CardsIn(c.Domains, 1)) < 2 {
			t.Errorf("%s has too few level 1 cards", c.Name)
		}
	}
}

// answer walks a flow answering each prompt the way a player who wants the
// first legal choice would, so the test exercises validation, not luck.
func walk(t *testing.T, next func(Answers) *Flow) *Flow {
	t.Helper()
	ans := Answers{}
	for i := 0; i < 80; i++ {
		f := next(ans)
		if f.Done {
			return f
		}
		p := f.Next
		if p.Error != "" {
			t.Fatalf("step %s refused: %s", p.Step, p.Error)
		}
		ans[p.Step] = choose(p)
	}
	t.Fatal("flow never finished")
	return nil
}

func choose(p *dnd.Prompt) dnd.Answer {
	switch p.Kind {
	case "text":
		return dnd.Answer{Text: "Test " + p.Step}
	case "abilities":
		nums := map[string]int{}
		for _, f := range p.Fields {
			nums[f.Id] = f.Value
		}
		return dnd.Answer{Numbers: nums}
	case "fields":
		vals := []string{}
		for i := range p.Fields {
			vals = append(vals, []string{"Sellsword", "Scholar", "they/them", "Simple", "Like ice", "Wiry"}[i%6])
		}
		return dnd.Answer{Values: vals}
	}
	n := p.Min
	if n < 1 {
		n = 1
	}
	vals := []string{}
	if strings.HasSuffix(p.Step, "advance") {
		// Prefer the expensive advancements so multiclass and proficiency
		// get walked too.
		for _, o := range p.Options {
			if !o.Disabled && o.Meta["cost"] == "2" {
				return dnd.Answer{Values: []string{o.Id}}
			}
		}
		n = 2
	}
	for _, o := range p.Options {
		if !o.Disabled && len(vals) < n {
			vals = append(vals, o.Id)
		}
	}
	return dnd.Answer{Values: vals}
}

func TestBuildAndLevel(t *testing.T) {
	r := Load()
	f := walk(t, func(a Answers) *Flow { return Build(r, BuildRequest{Name: "Wren", Level: 1}, a) })
	c := f.Character
	s := Compute(c, r)
	if s.Level != 1 || s.Proficiency != 1 || s.Hope != 2 || s.HopeMax != 6 || s.StressMax < 6 {
		t.Fatalf("level 1 sheet wrong: %+v", s)
	}
	if len(s.Loadout) != 2 || len(s.Experiences) != 2 || len(s.Attacks) == 0 {
		t.Fatalf("loadout %d experiences %d attacks %d", len(s.Loadout), len(s.Experiences), len(s.Attacks))
	}
	if s.Major <= 1 || s.Severe <= s.Major {
		t.Fatalf("thresholds %d/%d", s.Major, s.Severe)
	}
	if len(s.Problems) > 0 {
		t.Fatalf("problems: %v", s.Problems)
	}

	// The org file reads back as the same character.
	text := Org(c, r)
	back, err := Parse(strings.Split(text, "\n"))
	if err != nil {
		t.Fatal(err)
	}
	if Org(back, r) != text {
		t.Fatalf("round trip differs:\n%s\n----\n%s", text, Org(back, r))
	}

	// Climb to 6: tier achievements at 2 and 5, a card a level.
	for lv := 2; lv <= 6; lv++ {
		g := walk(t, func(a Answers) *Flow {
			cc, _ := Parse(strings.Split(Org(back, r), "\n"))
			return LevelUp(r, cc, 1, a, false, 1)
		})
		back = g.Character
		if len(g.Gained) == 0 {
			t.Errorf("level %d gained nothing", lv)
		}
	}
	s = Compute(back, r)
	if s.Level != 6 || s.Proficiency < 3 || len(s.Experiences) != 4 {
		t.Fatalf("level 6: proficiency %d experiences %d", s.Proficiency, len(s.Experiences))
	}
	if n := len(s.Loadout) + len(s.VaultCards); n < 7 {
		t.Fatalf("level 6 has %d cards", n)
	}
	if len(s.Loadout) > 5 {
		t.Fatalf("loadout holds %d", len(s.Loadout))
	}
	if len(s.Problems) > 0 {
		t.Fatalf("problems: %v", s.Problems)
	}
	// Refresh keeps the player's own sections.
	lines := strings.Split(Org(back, r), "\n")
	for i, l := range lines {
		if l == "** Notes" {
			lines = append(lines[:i+1], append([]string{"Owes Marlowe ten gold."}, lines[i+1:]...)...)
			break
		}
	}
	again := strings.Join(Refresh(lines, back, r), "\n")
	if !strings.Contains(again, "Owes Marlowe ten gold.") || strings.Count(again, "** Features") != 1 {
		t.Fatalf("refresh lost or doubled something:\n%s", again)
	}
}

func TestBuildStraightToLevel(t *testing.T) {
	r := Load()
	for seed := int64(1); seed <= 25; seed++ {
		f := Build(r, BuildRequest{Level: 8, Random: true, Seed: seed}, nil)
		if !f.Done {
			t.Fatalf("seed %d stopped at %s: %s", seed, f.Next.Step, f.Next.Error)
		}
		text := Org(f.Character, r)
		back, _ := Parse(strings.Split(text, "\n"))
		if Org(back, r) != text {
			t.Fatalf("seed %d does not read back as written", seed)
		}
		s := Compute(f.Character, r)
		if s.Level != 8 || s.Proficiency < 4 || len(s.Problems) > 0 {
			t.Fatalf("seed %d: level %d prof %d problems %v", seed, s.Level, s.Proficiency, s.Problems)
		}
	}
}

func TestRefusals(t *testing.T) {
	r := Load()
	a := Answers{"class": {Values: []string{"bard"}}, "subclass": {Values: []string{r.SubclassesOf("bard")[0].Id}},
		"ancestry": {Values: []string{"elf"}}, "community": {Values: []string{"loreborne"}},
		"traits": {Numbers: map[string]int{Agility: 2, Strength: 2, Finesse: 1, Instinct: 0, Presence: 0, Knowledge: -1}}}
	f := Build(r, BuildRequest{Name: "X"}, a)
	if f.Next == nil || f.Next.Step != "traits" || f.Next.Error == "" {
		t.Fatalf("two +2s were taken: %+v", f.Next)
	}
}

func TestGold(t *testing.T) {
	g := Gold{Handfuls: 9, Bags: 9}.Add(1)
	if g != (Gold{Chests: 1}) {
		t.Fatalf("%+v", g)
	}
	if g.Add(-1) != (Gold{Bags: 9, Handfuls: 9}) {
		t.Fatalf("%+v", g.Add(-1))
	}
}

func TestSetProps(t *testing.T) {
	r := Load()
	f := Build(r, BuildRequest{Name: "Wren", Random: true, Seed: 3}, nil)
	lines := strings.Split(Org(f.Character, r), "\n")
	out, err := SetProps(lines, map[string]string{"HP_MARKED": "3", "HOPE": "5", "NEW_THING": "x"})
	if err != nil {
		t.Fatal(err)
	}
	c, _ := Parse(out)
	if c.HPMarked != 3 || c.Hope != 5 || len(out) != len(lines)+1 {
		t.Fatalf("hp %d hope %d lines %d→%d", c.HPMarked, c.Hope, len(lines), len(out))
	}
}

func TestGMData(t *testing.T) {
	r := Load()
	if len(r.Adversaries) < 250 || len(r.Environments) < 40 {
		t.Fatalf("adversaries %d environments %d", len(r.Adversaries), len(r.Environments))
	}
	for _, a := range r.Adversaries {
		if a.Tier < 1 || a.Tier > 4 || a.Type == "" || len(a.Features) == 0 {
			t.Errorf("%s: tier %d type %q features %d", a.Name, a.Tier, a.Type, len(a.Features))
		}
	}
	acid := r.Adversary("Acid Burrower")
	if acid == nil || acid.Tier != 1 || acid.Type != "Solo" || acid.Major != 8 || acid.Severe != 15 || acid.HP != 8 {
		t.Fatalf("acid burrower: %+v", acid)
	}
}

func TestRate(t *testing.T) {
	r := Load()
	// Four PCs: 14 points. A Solo (5) and two Standards (4) leave 5.
	var solo, std *Adversary
	for _, a := range r.FindAdversaries(AdversaryFilter{Tier: 1}) {
		if a.Type == "Solo" && solo == nil {
			solo = a
		}
		if a.Type == "Standard" && std == nil {
			std = a
		}
	}
	rt := Rate(r, 1, EncounterOptions{PCs: 4}, []Foe{{solo.Id, 1}, {std.Id, 2}})
	if rt.Budget != 14 || rt.Spent != 9 || rt.Left != 5 || rt.Word != "light" {
		t.Fatalf("%+v", rt)
	}
	// Two Solos cost the budget 2; a harder fight adds 2.
	rt = Rate(r, 1, EncounterOptions{PCs: 4, Harder: true}, []Foe{{solo.Id, 2}})
	if rt.Budget != 14 || rt.Spent != 10 {
		t.Fatalf("%+v", rt)
	}
	// No heavy hitters: +1. A lower tier adversary for a tier 2 party: +1.
	rt = Rate(r, 2, EncounterOptions{PCs: 3}, []Foe{{std.Id, 1}})
	if rt.Budget != 13 {
		t.Fatalf("%+v", rt)
	}
	if DamageSeverity(7, 8, 15, false) != 1 || DamageSeverity(8, 8, 15, false) != 2 || DamageSeverity(15, 8, 15, false) != 3 || DamageSeverity(30, 8, 15, true) != 4 || DamageSeverity(30, 8, 15, false) != 3 {
		t.Fatal("severity")
	}
	if PartyTier([]int{1, 2, 2, 5}) != 2 {
		t.Fatal("party tier")
	}
}

func TestFeatureEffects(t *testing.T) {
	r := Load()
	base := func(anc string) *Character {
		return &Character{Name: "T", Level: 1, Class: "warrior", Subclass: r.SubclassesOf("warrior")[0].Id, Ancestry: anc,
			Community: "highborne", Armor: "leather-armor", Traits: map[string]int{}, Experiences: []string{"Sailor", "Brawler"}}
	}
	plain := Compute(base("human"), r)
	// Earthkin's Stoneskin: +1 Armor Score and thresholds.
	ek := Compute(base("earthkin"), r)
	if ek.ArmorScore != plain.ArmorScore+1 || ek.Major != plain.Major+1 || ek.Severe != plain.Severe+1 {
		t.Errorf("stoneskin: %d/%d/%d vs %d/%d/%d", ek.ArmorScore, ek.Major, ek.Severe, plain.ArmorScore, plain.Major, plain.Severe)
	}
	// Galapa's Shell: thresholds + Proficiency.
	ga := Compute(base("galapa"), r)
	if ga.Major != plain.Major+1 {
		t.Errorf("shell: %d vs %d", ga.Major, plain.Major)
	}
	// Giant's Endurance: one more Hit Point slot; Human's High Stamina a Stress.
	if gi := Compute(base("giant"), r); gi.HPMax != plain.HPMax+1 || gi.StressMax != plain.StressMax-1 {
		t.Errorf("giant hp %d stress %d, human hp %d stress %d", gi.HPMax, gi.StressMax, plain.HPMax, plain.StressMax)
	}
	// Clank's Purposeful Design: the chosen Experience +1, and it says so.
	cl := base("clank")
	cl.Choices = map[string][]string{"purposeful-design": {"Sailor"}}
	s := Compute(cl, r)
	if s.Experiences[0].Bonus != 3 || s.Experiences[1].Bonus != 2 {
		t.Errorf("purposeful design: %+v", s.Experiences)
	}
	if s.Features[indexOfFeature(s, "Purposeful Design")].Choice != "Sailor" {
		t.Errorf("the choice is not shown beside its feature")
	}
	// A Brawler with no weapon fights barehanded.
	br := base("human")
	br.Class, br.Subclass, br.Armor = "brawler", r.SubclassesOf("brawler")[0].Id, ""
	br.Choices = map[string][]string{"brawler-strike": {"Agility"}}
	br.Traits[Agility] = 2
	bs := Compute(br, r)
	if len(bs.Attacks) == 0 || bs.Attacks[0].Name != "Brawler's Strike" || bs.Attacks[0].Mod != 2 || bs.Attacks[0].Damage != "1d8+1d6 phy" {
		t.Errorf("brawler: %+v", bs.Attacks)
	}
	// Choices round trip through the file.
	cl.Choices["patron"] = []string{"The Hollow King", "Secrets"}
	back, _ := Parse(strings.Split(Org(cl, r), "\n"))
	if back.Choices["purposeful-design"][0] != "Sailor" || back.Choices["patron"][1] != "Secrets" {
		t.Errorf("choices: %v", back.Choices)
	}
}

// A value written into a line left empty lines up with the drawer again.
func TestSetPropsAlignsEmptyLines(t *testing.T) {
	lines := []string{
		"* Wren",
		"  :PROPERTIES:",
		"  :DH_CLASS:          sorcerer",
		"  :DH_CONDITIONS:",
		"  :END:",
	}
	out, err := SetProps(lines, map[string]string{"CONDITIONS": "Vulnerable", "SCARS": "1"})
	if err != nil {
		t.Fatal(err)
	}
	if out[3] != "  :DH_CONDITIONS:     Vulnerable" {
		t.Errorf("conditions line %q", out[3])
	}
	found := false
	for _, l := range out {
		if l == "  :DH_SCARS:          1" {
			found = true
		}
	}
	if !found {
		t.Errorf("added line not aligned: %q", out)
	}
}

// Minions are counted one by one and priced by groups the size of the party.
func TestRateMinionGroups(t *testing.T) {
	r := Load()
	var minion *Adversary
	for i := range r.Adversaries {
		if strings.EqualFold(r.Adversaries[i].Type, "minion") && r.Adversaries[i].Tier == 1 {
			minion = r.Adversaries[i]
			break
		}
	}
	if minion == nil {
		t.Fatal("no tier 1 minion in the data")
	}
	for _, c := range []struct{ count, pts int }{{1, 1}, {4, 1}, {5, 2}, {8, 2}} {
		rt := Rate(r, 1, EncounterOptions{PCs: 4}, []Foe{{Id: minion.Id, Count: c.count}})
		if rt.Spent != c.pts {
			t.Errorf("%d minions for 4 PCs cost %d, want %d (%s)", c.count, rt.Spent, c.pts, rt.Lines[0].Why)
		}
	}
}

func TestRollLoot(t *testing.T) {
	r := Load()
	for _, ra := range Rarities {
		for seed := uint64(1); seed < 40; seed++ {
			l, err := r.RollLoot(rand.New(rand.NewPCG(seed, seed)), ra.Id, "both", 3, true)
			if err != nil {
				t.Fatal(err)
			}
			if len(l.Finds) != 3 || l.Gold == "" {
				t.Fatalf("%s seed %d: %+v", ra.Id, seed, l)
			}
			for _, f := range l.Finds {
				if len(f.Dice) < ra.Low || len(f.Dice) > ra.Hi || f.Roll < ra.Low || f.Roll > 12*ra.Hi {
					t.Fatalf("%s rolled %v = %d", ra.Id, f.Dice, f.Roll)
				}
			}
		}
	}
	if _, err := r.RollLoot(rand.New(rand.NewPCG(1, 1)), "mythic", "", 1, false); err == nil {
		t.Fatal("an unknown rarity is refused")
	}
	l, _ := r.RollLoot(rand.New(rand.NewPCG(1, 1)), "common", "consumables", 4, false)
	for _, f := range l.Finds {
		if f.Kind != "consumable" {
			t.Fatalf("asked consumables, got %+v", f)
		}
	}
}

func TestClassExtras(t *testing.T) {
	r := Load()
	var ranger, druid, seraph *Character
	for seed := int64(1); seed <= 400 && (ranger == nil || druid == nil || seraph == nil); seed++ {
		f := Build(r, BuildRequest{Level: 8, Random: true, Seed: seed}, nil)
		if !f.Done {
			t.Fatalf("seed %d stopped at %s: %s", seed, f.Next.Step, f.Next.Error)
		}
		c := f.Character
		switch {
		case c.Subclass == "beastbound" && ranger == nil:
			ranger = c
		case c.Class == "druid" && druid == nil:
			druid = c
		case c.Class == "seraph" && seraph == nil:
			seraph = c
		}
	}
	if ranger == nil || druid == nil || seraph == nil {
		t.Fatalf("no beastbound ranger, druid or seraph in 400 builds")
	}

	// The companion levels with the Ranger: an Experience at 2, 5 and 8,
	// an upgrade every level, and all of it reads back from the file.
	text := Org(ranger, r)
	back, _ := Parse(strings.Split(text, "\n"))
	if Org(back, r) != text {
		t.Fatalf("ranger does not read back as written")
	}
	co := Compute(back, r).Companion
	if co == nil || co.Name == "" || len(co.Experiences) != 5 || len(co.Upgrades) != 7 {
		t.Fatalf("companion: %+v", co)
	}
	seen := map[string]int{}
	for _, u := range co.Upgrades {
		seen[u]++
		if o := companionOption(u); o == nil || (!o.Repeat && seen[u] > 1) {
			t.Fatalf("upgrade %s taken %d times", u, seen[u])
		}
	}
	if co.Evasion != 10+2*seen["Aware"] || co.StressMax != CompanionStress+seen["Resilient"] {
		t.Fatalf("evasion %d stress %d for %v", co.Evasion, co.StressMax, co.Upgrades)
	}
	// Clearing Stress on a rest clears the companion's too.
	back.StressMarked, back.Res["COMPANION_STRESS"] = 3, "2"
	if _, err := TakeRest(back, r, "short", []string{MoveStress}, 1); err != nil {
		t.Fatal(err)
	}
	if back.Res["COMPANION_STRESS"] != "0" {
		t.Fatalf("companion stress after a rest: %q", back.Res["COMPANION_STRESS"])
	}

	// A Druid in a form: its Evasion added, its trait and damage used.
	ds := Compute(druid, r)
	if len(ds.Beastforms) == 0 {
		t.Fatalf("a level 8 druid has no forms")
	}
	form := ds.Beastforms[len(ds.Beastforms)-1]
	setRes(druid, "BEASTFORM", form.Id)
	ds = Compute(druid, r)
	if ds.Beastform == nil || ds.BeastEvasion != ds.Evasion+form.Evasion || ds.BeastAttack == nil || ds.BeastAttack.Trait != form.Trait {
		t.Fatalf("in %s: %+v %+v", form.Name, ds.Beastform, ds.BeastAttack)
	}

	// Prayer Dice: as many as the Spellcast trait.
	ss := Compute(seraph, r)
	var pd *Resource
	for i := range ss.Resources {
		if ss.Resources[i].Id == "prayer" {
			pd = &ss.Resources[i]
		}
	}
	if pd == nil || pd.Max != max(0, ss.Traits[ss.Spellcast]) {
		t.Fatalf("prayer dice: %+v", pd)
	}
}

// The same cases as partyTier in worg's dhcombat.test.ts.
func TestPartyTier(t *testing.T) {
	for _, c := range []struct {
		levels []int
		want   int
	}{{nil, 1}, {[]int{1, 1, 2}, 1}, {[]int{1, 2}, 2}, {[]int{4, 5, 6, 2}, 3}, {[]int{8, 1, 1, 9}, 4}} {
		if got := PartyTier(c.levels); got != c.want {
			t.Errorf("PartyTier(%v) = %d, want %d", c.levels, got, c.want)
		}
	}
}

// The sheet's skin is play state worg writes; written only once chosen, and
// kept through a refresh (a level up rewrites the drawer).
func TestSheetSkinKept(t *testing.T) {
	r := Load()
	f := Build(r, BuildRequest{Name: "Wren", Random: true, Seed: 3}, nil)
	lines := strings.Split(Org(f.Character, r), "\n")
	if strings.Contains(strings.Join(lines, "\n"), "SHEET_SKIN") {
		t.Fatal("a new character writes no skin")
	}
	out, err := SetProps(lines, map[string]string{"SHEET_SKIN": "wildwood"})
	if err != nil {
		t.Fatal(err)
	}
	c, _ := Parse(out)
	if c.SheetSkin != "wildwood" {
		t.Fatalf("skin %q", c.SheetSkin)
	}
	again, _ := Parse(Refresh(out, c, r))
	if again.SheetSkin != "wildwood" {
		t.Fatalf("refresh lost the skin: %q", again.SheetSkin)
	}
}
