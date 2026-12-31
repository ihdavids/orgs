package bitd

import (
	"fmt"
	"math/rand"
	"strings"
)

// Downtime, as the "rests" of POST /ttrpg/sheet/state: each kind changes the
// character (or crew) and says what happened. Dice are rolled here, seeded,
// so a test (and a replay) gets the same result.

// DowntimeKinds are a scoundrel's: the SRD's activities that touch the
// sheet, plus the bookkeeping of a score.
var DowntimeKinds = []string{"indulge", "recover", "train", "project", "resist", "score", "trauma", "harm", "push", "armor", "xp"}

// CrewDowntimeKinds are the crew's.
var CrewDowntimeKinds = []string{"payoff", "heat", "entanglement", "reduce_heat", "acquire", "develop"}

func argInt(args map[string]string, k string, def int) int {
	if v, ok := args[k]; ok && strings.TrimSpace(v) != "" {
		return atoi(v)
	}
	return def
}

// spend raises a downtime result with coin spent after the roll; what it cost.
func spend(o *Outcome, coin int, have *int) string {
	if coin <= 0 {
		return ""
	}
	coin = min(coin, *have)
	if coin <= 0 {
		return ""
	}
	o.Result = ShiftResult(o.Result, coin)
	*have -= coin
	return fmt.Sprintf(" Spent %d coin: now %s.", coin, ResultWord(o.Result))
}

// Downtime does one downtime activity (or score bookkeeping) for a scoundrel.
//
//	indulge  roll the lowest attribute; clear stress equal to the highest die
//	recover  heal: by=healer (dice=quality), self (dice = an action, 2 stress)
//	         or tough (1 stress, 0d); marks the healing clock, a full clock
//	         lowers every harm a level
//	train    mark xp on track= (1, or 2 with training=t)
//	project  roll action= on project= (size= for a new one), mark its clock
//	resist   roll attribute=; take 6 - highest in stress (a critical clears 1)
//	score    a new score: load= (3, 5 or 6), armor and items cleared
//	trauma   take trauma=NAME when the stress track is full: stress clears
//	harm     write harm level= text=: moves up a full row, clears the healing clock
//	push     push yourself: 2 stress
//	armor    mark armor= (standard, heavy, special) used
//	xp       mark n= xp (default 1) on track= (a desperate roll, the session's end)
//
// Any roll takes dice= to override the pool and coin= to raise the result.
func Downtime(c *Character, r *Rules, kind string, args map[string]string, seed int64) ([]string, error) {
	if args == nil {
		args = map[string]string{}
	}
	rng := rand.New(rand.NewSource(seed))
	if c.Xp == nil {
		c.Xp = map[string]int{}
	}
	roll := func(n int) Outcome {
		n = argInt(args, "dice", n)
		return Roll(rng, n)
	}
	switch kind {
	case "indulge", "vice":
		low := 99
		for _, a := range Attributes {
			low = min(low, AttributeRating(c.Actions, a))
		}
		o := roll(low)
		clear := o.Highest
		msg := fmt.Sprintf("Indulged %s: rolled %s, %s.", strings.ToLower(firstNonEmpty(c.Vice, "your vice")), DiceText(o.Dice), plural(clear, "stress"))
		if clear > c.Stress {
			msg += " Overindulged: clearing more than you had. Choose: attract trouble, brag (+2 heat), lost, or tapped."
		}
		c.Stress = max(c.Stress-clear, 0)
		return []string{msg, fmt.Sprintf("Stress %d.", c.Stress)}, nil
	case "recover":
		by := strings.ToLower(args["by"])
		out := []string{}
		var o Outcome
		switch by {
		case "self":
			o = roll(argInt(args, "dice", max(c.Actions["tinker"], c.Actions["attune"])))
			c.Stress += 2
			out = append(out, "Treated yourself: 2 stress.")
		case "tough":
			o = Read(RollPool(rng, 0), true)
			c.Stress++
			out = append(out, "Toughed it out with no treatment: 1 stress, 0d.")
		default:
			n := argInt(args, "dice", 2)
			if c.HasAbility("vigorous") {
				n++ // +1d to healing treatment rolls
			}
			o = Roll(rng, n)
		}
		out = append(out, fmt.Sprintf("Recovery roll %s: %s.", DiceText(o.Dice), ResultWord(o.Result))+spend(&o, argInt(args, "coin", 0), &c.Coin))
		size := HealingClock
		if c.HasAbility("vigorous") {
			size = 3
		}
		c.Healing += Ticks(o.Result)
		for c.Healing >= size {
			c.Healing -= size
			c.Harm = HealHarm(c.Harm)
			out = append(out, "The healing clock fills: every harm drops a level.")
			if len(c.Harm) == 0 {
				c.Healing = 0
				break
			}
		}
		out = append(out, fmt.Sprintf("Healing clock %d/%d.", c.Healing, size))
		return out, nil
	case "train":
		t := strings.ToLower(args["track"])
		size := AttrXp
		if t == "playbook" {
			size = PlaybookXp
		} else if !contains(Attributes, t) {
			return nil, fmt.Errorf("train which track: insight, prowess, resolve or playbook")
		}
		n := 1
		if args["training"] == "t" || args["training"] == "true" {
			n = 2
		}
		c.Xp[t] = min(c.Xp[t]+n, size)
		msg := fmt.Sprintf("Trained %s: %d/%d xp.", ActionNames[t], c.Xp[t], size)
		if c.Xp[t] >= size {
			msg += " The track is full: take an advance."
		}
		return []string{msg}, nil
	case "project":
		name := strings.TrimSpace(args["project"])
		if name == "" {
			return nil, fmt.Errorf("name the project")
		}
		i := -1
		for j, p := range c.Projects {
			if strings.EqualFold(p.Name, name) {
				i = j
			}
		}
		if i < 0 {
			c.Projects = append(c.Projects, Project{Name: name, Size: max(argInt(args, "size", 8), 2)})
			i = len(c.Projects) - 1
		}
		ac := strings.ToLower(args["action"])
		o := roll(c.Actions[ac])
		out := []string{fmt.Sprintf("%s: rolled %s %s, %s.", c.Projects[i].Name, firstNonEmpty(ActionNames[ac], "the dice"), DiceText(o.Dice), ResultWord(o.Result)) +
			spend(&o, argInt(args, "coin", 0), &c.Coin)}
		p := &c.Projects[i]
		p.Filled = min(p.Filled+Ticks(o.Result), p.Size)
		out = append(out, fmt.Sprintf("%s %d/%d.", p.Name, p.Filled, p.Size))
		if p.Filled >= p.Size {
			out = append(out, "Done!")
		}
		return out, nil
	case "resist":
		at := strings.ToLower(args["attribute"])
		if !contains(Attributes, at) {
			return nil, fmt.Errorf("resist with insight, prowess or resolve")
		}
		n := AttributeRating(c.Actions, at)
		if args["bonus"] != "" {
			n += atoi(args["bonus"])
		}
		o := roll(n)
		cost := ResistCost(o)
		c.Stress = max(c.Stress+cost, 0)
		out := []string{fmt.Sprintf("Resisted with %s %s: ", ActionNames[at], DiceText(o.Dice))}
		if cost < 0 {
			out[0] += "critical, clear 1 stress."
		} else {
			out[0] += fmt.Sprintf("%s.", plural(cost, "stress"))
		}
		if c.Stress >= StressMax {
			c.Stress = StressMax
			out = append(out, "Your stress is full: you take a trauma and are out of the action.")
		}
		return out, nil
	case "score":
		c.ArmorUsed, c.Items = []string{}, []string{}
		c.Load = argInt(args, "load", 0)
		msg := "A new score: armor restored, items cleared."
		if c.Load > 0 {
			msg += fmt.Sprintf(" Load %d (%s).", c.Load, LoadWord(c.Load, c.HasAbility("mule")))
		}
		return []string{msg}, nil
	case "trauma":
		t := strings.TrimSpace(args["trauma"])
		e := entry(r.Lists.Traumas, t)
		if e == nil {
			return nil, fmt.Errorf("no trauma called %q", t)
		}
		if has(c.Trauma, e.Name) {
			return nil, fmt.Errorf("%s is already %s", c.Name, e.Name)
		}
		c.Trauma = append(c.Trauma, e.Name)
		c.Stress = 0
		out := []string{fmt.Sprintf("Trauma: %s. Stress clears.", e.Name)}
		if len(c.Trauma) >= TraumaMax {
			out = append(out, "A fourth trauma: this scoundrel must retire.")
		}
		return out, nil
	case "harm":
		lv := argInt(args, "level", 1)
		text := strings.TrimSpace(args["text"])
		if text == "" {
			text = []string{"", "Battered", "Deep cut", "Broken bones", "Mortal wound"}[max(1, min(lv, 4))]
		}
		var at int
		c.Harm, at = AddHarm(c.Harm, lv, text)
		c.Healing = 0
		switch {
		case at > 4:
			return []string{"No room even for fatal harm: a catastrophic, permanent consequence."}, nil
		case at == 4:
			return []string{fmt.Sprintf("%s: fatal harm.", text)}, nil
		case at > lv:
			return []string{fmt.Sprintf("%s: that row is full, so it is level %d harm (%s).", text, at, HarmPenalty(at))}, nil
		}
		return []string{fmt.Sprintf("%s: level %d harm (%s).", text, at, HarmPenalty(at))}, nil
	case "push":
		c.Stress += 2
		out := []string{fmt.Sprintf("Pushed yourself: 2 stress (%d).", min(c.Stress, StressMax))}
		if c.Stress >= StressMax {
			c.Stress = StressMax
			out = append(out, "Your stress is full: you take a trauma and are out of the action.")
		}
		return out, nil
	case "armor":
		a := strings.ToLower(args["armor"])
		if a != "standard" && a != "heavy" && a != "special" {
			return nil, fmt.Errorf("mark standard, heavy or special armor")
		}
		if has(c.ArmorUsed, a) {
			return nil, fmt.Errorf("%s armor is already used", a)
		}
		c.ArmorUsed = append(c.ArmorUsed, a)
		return []string{"Armor used: " + a + "."}, nil
	case "xp":
		t := strings.ToLower(args["track"])
		size := AttrXp
		if t == "playbook" {
			size = PlaybookXp
		} else if !contains(Attributes, t) {
			return nil, fmt.Errorf("mark xp on insight, prowess, resolve or playbook")
		}
		c.Xp[t] = max(0, min(c.Xp[t]+argInt(args, "n", 1), size))
		msg := fmt.Sprintf("%s xp %d/%d.", ActionNames[t], c.Xp[t], size)
		if c.Xp[t] >= size {
			msg += " Full: take an advance."
		}
		return []string{msg}, nil
	}
	return nil, fmt.Errorf("no downtime called %q (%s)", kind, strings.Join(DowntimeKinds, ", "))
}

// CrewDowntime does one of the crew's downtime steps.
//
//	payoff       coin= (2 minor, 4 small, 6 standard, 8 big, 10 major), rep=
//	             (2 by default, more or less by the target's Tier)
//	heat         heat= (0 smooth, 2 contained, 4 loud, 6 wild) plus
//	             profile=t, hostile=t, war=t (+1 each), killing=t (+2);
//	             9 or more heat is a wanted level
//	entanglement the entanglement roll: wanted level dice on the heat band
//	reduce_heat  roll dice=; take heat off by the result
//	acquire      roll the Tier; the quality of the asset got
//	develop      a full rep track: weak hold turns strong; strong pays
//	             (Tier+1)×8 coin for the next Tier, the hold turning weak
func CrewDowntime(c *Crew, r *Rules, kind string, args map[string]string, seed int64) ([]string, error) {
	if args == nil {
		args = map[string]string{}
	}
	rng := rand.New(rand.NewSource(seed))
	repMax := max(RepMax-c.Turf, 6)
	switch kind {
	case "payoff":
		coin := argInt(args, "coin", 4)
		rep := argInt(args, "rep", 2)
		c.Coin += coin
		c.Rep = min(c.Rep+rep, repMax)
		out := []string{fmt.Sprintf("Payoff: %s, %d rep.", plural(coin, "coin"), rep)}
		s := ComputeCrew(c, r)
		if c.Coin > s.Vault {
			out = append(out, fmt.Sprintf("The lair holds only %d coin: share the rest out as stash.", s.Vault))
		}
		if c.Rep >= repMax {
			out = append(out, "Rep is full: the crew may develop.")
		}
		return out, nil
	case "heat":
		h := argInt(args, "heat", 2)
		for _, k := range []string{"profile", "hostile", "war"} {
			if args[k] == "t" || args[k] == "true" {
				h++
			}
		}
		if args["killing"] == "t" || args["killing"] == "true" {
			h += 2
		}
		c.Heat += h
		out := []string{fmt.Sprintf("Heat +%d: %d.", h, c.Heat)}
		for c.Heat >= HeatMax {
			c.Heat -= HeatMax
			c.Wanted = min(c.Wanted+1, WantedMax)
			out = append(out, fmt.Sprintf("Heat full: wanted level %d, heat %d.", c.Wanted, c.Heat))
		}
		return out, nil
	case "entanglement":
		e := RollEntanglement(rng, r, c.Heat, c.Wanted)
		out := []string{fmt.Sprintf("Entanglement (heat %d, wanted %d): rolled %s, %s.", c.Heat, c.Wanted, DiceText(e.Roll.Dice), e.Band)}
		for _, x := range e.Options {
			out = append(out, x.Name+": "+x.Summary)
		}
		return out, nil
	case "reduce_heat":
		o := Roll(rng, argInt(args, "dice", 1))
		off := Ticks(o.Result)
		c.Heat = max(c.Heat-off, 0)
		return []string{fmt.Sprintf("Reduce heat: rolled %s, %d off; heat %d.", DiceText(o.Dice), off, c.Heat)}, nil
	case "acquire":
		o := Roll(rng, argInt(args, "dice", c.Tier))
		q := AcquireQuality(c.Tier, o.Result)
		return []string{fmt.Sprintf("Acquire an asset: rolled %s, %s: quality %d.", DiceText(o.Dice), ResultWord(o.Result), q)}, nil
	case "develop":
		if c.Rep < repMax {
			return nil, fmt.Errorf("rep is %d of %d: not yet", c.Rep, repMax)
		}
		if c.Hold != "strong" {
			c.Hold, c.Rep = "strong", 0
			return []string{"The crew develops: hold is strong now."}, nil
		}
		cost := (c.Tier + 1) * 8
		if c.Coin < cost {
			return nil, fmt.Errorf("Tier %d costs %d coin; the crew has %d", c.Tier+1, cost, c.Coin)
		}
		c.Coin -= cost
		c.Tier++
		c.Hold, c.Rep = "weak", 0
		return []string{fmt.Sprintf("The crew is Tier %d, for %d coin; hold is weak until it develops again.", c.Tier, cost)}, nil
	}
	return nil, fmt.Errorf("no crew downtime called %q (%s)", kind, strings.Join(CrewDowntimeKinds, ", "))
}

func plural(n int, what string) string {
	if what == "stress" || what == "coin" {
		return fmt.Sprintf("%d %s", n, what)
	}
	if n == 1 {
		return fmt.Sprintf("%d %s", n, what)
	}
	return fmt.Sprintf("%d %ss", n, what)
}

func firstNonEmpty(s ...string) string {
	for _, x := range s {
		if x != "" {
			return x
		}
	}
	return ""
}
