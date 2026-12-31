package daggerheart

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/ihdavids/orgs/internal/common/dnd"
)

// Some features and cards ask for a decision when you take them: an element,
// a patron, which Experience a Clank was built for, the two benefits of
// Vitality. Each is a Choice, asked by the builder the moment the character
// gains the feature (at creation, or on the level that brings it), kept in
// DH_CHOICES (`elementalist=fire; patron=The Hollow King`), shown beside its
// feature on the sheet, and, for the ones that change a number, applied by
// Compute.

// Choice is one such decision.
type Choice struct {
	Id      string // the key in DH_CHOICES
	Feature string // the feature or card it belongs to (by name)
	Title   string
	Ask     string
	Kind    string   // select, multiselect, text, fields
	Options []string // fixed options; "experiences" and "traits" are filled in
	From    string   // "experiences", "traits": options from the character
	Min     int
	Max     int
	Fields  []string // a fields prompt's lines
	Custom  bool     // free text allowed beside the options
	Card    bool     // Feature is a domain card, not a feature
}

// Choices, by the feature they belong to.
var Choices = []Choice{
	{Id: "elementalist", Feature: "Elementalist", Title: "Elementalist", Ask: "Which element do you shape?", Kind: "select",
		Options: []string{"Air", "Earth", "Fire", "Lightning", "Water"}},
	{Id: "breath", Feature: "Elemental Breath", Title: "Elemental Breath", Ask: "What element is your breath?", Kind: "select",
		Options: []string{"Fire", "Ice", "Lightning", "Acid", "Poison", "Thunder"}, Custom: true},
	{Id: "purposeful-design", Feature: "Purposeful Design", Title: "Purposeful Design", Ask: "Which Experience best fits the purpose you were made for? It gains a permanent +1.",
		Kind: "select", From: "experiences"},
	{Id: "patron", Feature: "Patron's Pact", Title: "Your patron", Ask: "Name your patron and their sphere of influence.", Kind: "fields",
		Fields: []string{"Patron", "Sphere of influence"},
		Options: []string{"Ambition", "Artists", "Chaos", "Darkness", "Death", "Gamblers", "Honor", "Justice", "Leaders", "Love", "Mercy", "Mischief",
			"Nature", "Protectors", "Revenge", "Scholars", "Secrets", "Soldiers", "Strength", "Travelers", "Tricksters", "Truth", "War", "Wisdom"}},
	{Id: "brawler-strike", Feature: "I Am the Weapon", Title: "Brawler's Strike", Ask: "Which trait do your barehanded attacks use?", Kind: "select", From: "traits"},
	{Id: "companion", Feature: "Companion", Title: "Your companion", Ask: "Describe your animal companion.", Kind: "fields",
		Fields: []string{"Name", "Kind of animal", "Experience 1", "Experience 2", "Standard attack"}},
	{Id: "vitality", Feature: "Vitality", Card: true, Title: "Vitality", Ask: "Choose two permanent benefits.", Kind: "multiselect", Min: 2, Max: 2,
		Options: []string{"One Stress slot", "One Hit Point slot", "+2 to your damage thresholds"}},
	{Id: "master-of-the-craft", Feature: "Master of the Craft", Card: true, Title: "Master of the Craft",
		Ask: "Choose two Experiences to gain +2, or one to gain +3.", Kind: "multiselect", Min: 1, Max: 2, From: "experiences"},
}

// Suggestions for the lines of a fields choice (ours, not the SRD's).
var fieldIdeas = map[string][]string{
	"patron/patron":             {"The Hollow King", "Mother of Thorns", "The Lantern Below", "Seventh Bell", "The Ash Saint", "Velkarion the Patient", "The Laughing Tide"},
	"companion/name":            {"Bramble", "Ash", "Pip", "Thistle", "Moss", "Ember", "Sable", "Wick", "Juniper", "Gale"},
	"companion/kind-of-animal":  {"Wolf", "Hawk", "Fox", "Bear cub", "Raven", "Lynx", "Boar", "Owl", "Stag", "Otter"},
	"companion/experience-1":    {"Expert Tracker", "Loyal Until the End", "Navigation", "Scout", "Intimidating", "Nimble Fingers", "Vigilant"},
	"companion/experience-2":    {"Friendly", "Guardian of the Forest", "Protective", "Ruthless", "Stealthy", "Climber", "We Always Find Our Way"},
	"companion/standard-attack": {"Bite", "Claws", "Talons", "Horns", "Tusks", "Wing buffet"},
}

// ChoiceFor is the choice a feature or card asks, if any.
func ChoiceFor(feature string) *Choice {
	for i := range Choices {
		if strings.EqualFold(Choices[i].Feature, feature) {
			return &Choices[i]
		}
	}
	return nil
}

// ParseChoices reads DH_CHOICES.
func ParseChoices(s string) map[string][]string {
	out := map[string][]string{}
	for _, part := range list(s, ";") {
		k, v, _ := strings.Cut(part, "=")
		out[strings.TrimSpace(k)] = list(v, "|")
	}
	return out
}

// ChoicesText writes them back, in Choices' order.
func ChoicesText(m map[string][]string) string {
	parts := []string{}
	for _, c := range Choices {
		if v, ok := m[c.Id]; ok && len(v) > 0 {
			parts = append(parts, c.Id+"="+strings.Join(v, "|"))
		}
	}
	return strings.Join(parts, "; ")
}

// pending is the first choice a character's features and cards ask that is
// not yet made.
func pendingChoices(s *Sheet, c *Character) []*Choice {
	out := []*Choice{}
	seen := map[string]bool{}
	add := func(name string) {
		if ch := ChoiceFor(name); ch != nil && !seen[ch.Id] && len(c.Choices[ch.Id]) == 0 {
			seen[ch.Id] = true
			out = append(out, ch)
		}
	}
	for _, f := range s.Features {
		add(f.Name)
	}
	for _, cd := range append(append([]SheetCard{}, s.Loadout...), s.VaultCards...) {
		add(cd.Name)
	}
	return out
}

// askChoices asks every choice the character's features now want.
func (w *walker) askChoices(prefix string) bool {
	for {
		s := Compute(w.c, w.r)
		pend := pendingChoices(s, w.c)
		if len(pend) == 0 {
			return true
		}
		ch := pend[0]
		ok := w.step(prefix+"choice."+ch.Id, func() *dnd.Prompt { return w.choicePrompt(ch, s) }, func(a dnd.Answer) error {
			vals := []string{}
			if ch.Kind == "fields" {
				for _, v := range a.Values {
					vals = append(vals, strings.ReplaceAll(strings.TrimSpace(v), "|", "/"))
				}
				if len(vals) == 0 || vals[0] == "" {
					return fmt.Errorf("%s needs at least its first line", ch.Title)
				}
			} else if ch.Kind == "text" {
				vals = []string{strings.TrimSpace(one(a))}
			} else {
				vals = a.Values
				if len(vals) == 0 && a.Text != "" {
					vals = []string{a.Text}
				}
			}
			min, max := ch.Min, ch.Max
			if min == 0 {
				min = 1
			}
			if max == 0 {
				max = 1
			}
			if ch.Kind != "fields" && (len(vals) < min || len(vals) > max) {
				return fmt.Errorf("choose %d", min)
			}
			if w.c.Choices == nil {
				w.c.Choices = map[string][]string{}
			}
			w.c.Choices[ch.Id] = vals
			return nil
		})
		if !ok {
			return false
		}
	}
}

func (w *walker) choicePrompt(ch *Choice, s *Sheet) *dnd.Prompt {
	p := &dnd.Prompt{Title: ch.Title, Question: ch.Ask, Kind: ch.Kind, Min: ch.Min, Max: ch.Max, AllowCustom: ch.Custom, AllowRandom: true}
	if p.Min == 0 {
		p.Min = 1
	}
	if p.Max == 0 {
		p.Max = 1
	}
	for _, f := range s.Features {
		if strings.EqualFold(f.Name, ch.Feature) {
			p.Help = f.Text
		}
	}
	opts := ch.Options
	switch ch.From {
	case "experiences":
		opts = nil
		for _, e := range s.Experiences {
			opts = append(opts, e.Name)
		}
	case "traits":
		opts = nil
		for _, t := range TraitOrder {
			opts = append(opts, TraitNames[t])
		}
	}
	if ch.Kind == "fields" {
		for i, f := range ch.Fields {
			fl := dnd.Field{Id: Slug(f), Name: f, AllowCustom: true}
			ideas := fieldIdeas[ch.Id+"/"+Slug(f)]
			if i == 1 && ch.Id == "patron" {
				ideas = opts
			}
			for _, o := range ideas {
				fl.Options = append(fl.Options, dnd.Option{Id: o, Name: o})
			}
			p.Fields = append(p.Fields, fl)
		}
		return p
	}
	for _, o := range opts {
		p.Options = append(p.Options, dnd.Option{Id: o, Name: o})
	}
	return p
}

// ---- what features and choices do to the numbers -------------------------

var (
	permEvasion  = regexp.MustCompile(`(?i)^Gain a permanent \+(\d+) bonus to your Evasion`)
	permThresh   = regexp.MustCompile(`(?i)^Gain a permanent \+(\d+) bonus to your damage thresholds`)
	permSevere   = regexp.MustCompile(`(?i)^Gain a permanent \+(\d+) bonus to your Severe damage threshold`)
	permArmorThr = regexp.MustCompile(`(?i)^Gain a permanent \+(\d+) bonus to your Armor Score and damage thresholds`)
	profThresh   = regexp.MustCompile(`(?i)^Gain a bonus to your damage thresholds equal to your Proficiency`)
	addHP        = regexp.MustCompile(`(?i)(^|\. )Gain an additional Hit Point slot`)
	addStress    = regexp.MustCompile(`(?i)(^|\. )Gain an additional Stress slot`)
)

// applyFeatures adds what the character's features give for good: the
// "permanent" bonuses and extra slots their text states outright, and what
// the choices made for them come to. Conditional bonuses (while Channelling
// Earth, against your Focus) are not counted: they are the player's to add.
func applyFeatures(s *Sheet, c *Character) {
	for _, f := range s.Features {
		t := strings.TrimSpace(f.Text)
		if m := permArmorThr.FindStringSubmatch(t); m != nil {
			n, _ := strconv.Atoi(m[1])
			s.ArmorScore += n
			s.Major += n
			s.Severe += n
		} else if m := permThresh.FindStringSubmatch(t); m != nil {
			n, _ := strconv.Atoi(m[1])
			s.Major += n
			s.Severe += n
		}
		if m := permSevere.FindStringSubmatch(t); m != nil {
			n, _ := strconv.Atoi(m[1])
			s.Severe += n
		}
		if m := permEvasion.FindStringSubmatch(t); m != nil {
			n, _ := strconv.Atoi(m[1])
			s.Evasion += n
		}
		if profThresh.MatchString(t) {
			s.Major += s.Proficiency
			s.Severe += s.Proficiency
		}
		if addHP.MatchString(t) {
			s.HPMax++
		}
		if addStress.MatchString(t) {
			s.StressMax++
		}
		if ch := ChoiceFor(f.Name); ch != nil {
			s.Features[indexOfFeature(s, f.Name)].Choice = strings.Join(c.Choices[ch.Id], " · ")
		}
	}
	// Choices that change numbers.
	bump := func(name string, n int) {
		for i := range s.Experiences {
			if strings.EqualFold(s.Experiences[i].Name, name) {
				s.Experiences[i].Bonus += n
			}
		}
	}
	if v := c.Choices["purposeful-design"]; len(v) > 0 && hasFeature(s, "Purposeful Design") {
		bump(v[0], 1)
	}
	if v := c.Choices["master-of-the-craft"]; len(v) > 0 && hasCard(s, "Master of the Craft") {
		n := 3
		if len(v) > 1 {
			n = 2
		}
		for _, e := range v {
			bump(e, n)
		}
	}
	if v := c.Choices["vitality"]; hasCard(s, "Vitality") {
		for _, b := range v {
			switch {
			case strings.Contains(b, "Stress"):
				s.StressMax++
			case strings.Contains(b, "Hit Point"):
				s.HPMax++
			case strings.Contains(b, "thresholds"):
				s.Major += 2
				s.Severe += 2
			}
		}
	}
}

func indexOfFeature(s *Sheet, name string) int {
	for i, f := range s.Features {
		if f.Name == name {
			return i
		}
	}
	return 0
}

func hasFeature(s *Sheet, name string) bool {
	for _, f := range s.Features {
		if strings.EqualFold(f.Name, name) {
			return true
		}
	}
	return false
}

func hasCard(s *Sheet, name string) bool {
	for _, cd := range append(append([]SheetCard{}, s.Loadout...), s.VaultCards...) {
		if strings.EqualFold(cd.Name, name) {
			return true
		}
	}
	return false
}
