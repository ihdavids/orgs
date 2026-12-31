package fate

import (
	"fmt"
	"sort"
	"strings"
)

// Character is what a Fate Core character file holds: the choices, and the
// state of play (fate points, marked stress, consequences).
type Character struct {
	Id          string `json:"id"`
	Name        string `json:"name"`
	Player      string `json:"player,omitempty"`
	Pronouns    string `json:"pronouns,omitempty"`
	HighConcept string `json:"highConcept"`
	Trouble     string `json:"trouble"`
	// Aspects are the rest: the phase trio, at first.
	Aspects []string `json:"aspects"`
	// Skills are ratings by skill id; a skill not listed is Mediocre (+0).
	Skills map[string]int `json:"skills"`
	Stunts []Stunt         `json:"stunts"`
	// Refresh is the sheet's refresh: 3, less one for each stunt past three,
	// plus one for each major milestone.
	Refresh    int `json:"refresh"`
	FatePoints int `json:"fatePoints"`
	// Stress and Mental are the marked boxes, by their value.
	Stress []int `json:"stress"`
	Mental []int `json:"mental"`
	// Consequences are the taken ones, by slot.
	Consequences []Consequence `json:"consequences"`
	// SkillPoints are points banked at milestones, not yet spent.
	SkillPoints int         `json:"skillPoints,omitempty"`
	Milestones  []Milestone `json:"milestones,omitempty"`
	Description string      `json:"description,omitempty"`
	Image       string      `json:"image,omitempty"`
	SheetSkin   string      `json:"sheetSkin,omitempty"`
}

// Consequence is one taken: the slot it fills, its aspect, and whether its
// recovery has begun (the SRD's star).
type Consequence struct {
	Slot       string `json:"slot"`
	Text       string `json:"text"`
	Recovering bool   `json:"recovering,omitempty"`
}

// Milestone is one milestone reached, with what was done at it in words.
type Milestone struct {
	N    int    `json:"n"`
	Kind string `json:"kind"` // minor, significant, major
	Text string `json:"text"`
}

// Slot is a consequence slot on the sheet.
type Slot struct {
	Id     string `json:"id"`     // mild, moderate, severe, mild-physical, mild-mental, extreme
	Name   string `json:"name"`   // "Mild", "Mild (physical)"
	Shifts int    `json:"shifts"` // 2, 4, 6, 8
	// Track: the only track it may absorb a hit from ("physical", "mental"),
	// "" for either.
	Track      string `json:"track,omitempty"`
	Text       string `json:"text,omitempty"`
	Recovering bool   `json:"recovering,omitempty"`
	// Recover is what recovery takes, in the SRD's words.
	Recover string `json:"recover"`
	// Difficulty of the recovery action (harder by two on oneself).
	Difficulty int `json:"difficulty"`
}

// Box is one stress box.
type Box struct {
	Value  int  `json:"value"`
	Marked bool `json:"marked"`
}

// SkillRating is a rated skill on a sheet.
type SkillRating struct {
	Id      string   `json:"id"`
	Name    string   `json:"name"`
	Rating  int      `json:"rating"`
	Label   string   `json:"label"`
	Actions []string `json:"actions,omitempty"`
}

// Tier is one rung of the pyramid: every skill rated there.
type Tier struct {
	Rating int      `json:"rating"`
	Label  string   `json:"label"`
	Skills []string `json:"skills"`
}

// Sheet is a character worked out.
type Sheet struct {
	Character    *Character    `json:"character"`
	Name         string        `json:"name"`
	HighConcept  string        `json:"highConcept"`
	Trouble      string        `json:"trouble"`
	Aspects      []string      `json:"aspects"`
	Skills       []SkillRating `json:"skills"`
	Pyramid      []Tier        `json:"pyramid"`
	Stunts       []Stunt       `json:"stunts"`
	Refresh      int           `json:"refresh"`
	FatePoints   int           `json:"fatePoints"`
	Stress       []Box         `json:"stress"`
	Mental       []Box         `json:"mental"`
	Consequences []Slot        `json:"consequences"`
	// Notice and Empathy set the turn order in physical and mental conflicts.
	Notice  int `json:"notice"`
	Empathy int `json:"empathy"`
	// Cap is the highest skill rating.
	Cap         int         `json:"cap"`
	SkillPoints int         `json:"skillPoints,omitempty"`
	Milestones  []Milestone `json:"milestones,omitempty"`
	// Problems are where the sheet breaks the rules (columns, refresh).
	Problems []string `json:"problems,omitempty"`
	Licence  string   `json:"licence"`
}

// StressBoxes are a track's box values: 1 and 2, then 3 at Average or Fair
// in its skill (Physique, Will), 3 and 4 at Good or better.
func StressBoxes(skill int) []int {
	switch {
	case skill >= 3:
		return []int{1, 2, 3, 4}
	case skill >= 1:
		return []int{1, 2, 3}
	}
	return []int{1, 2}
}

// The consequence slots every character has.
var baseSlots = []Slot{
	{Id: "mild", Name: "Mild", Shifts: 2, Recover: "one whole scene after the recovery action", Difficulty: 2},
	{Id: "moderate", Name: "Moderate", Shifts: 4, Recover: "one whole session after the recovery action", Difficulty: 4},
	{Id: "severe", Name: "Severe", Shifts: 6, Recover: "one whole scenario after the recovery action", Difficulty: 6},
}

// Slots are a character's consequence slots: mild, moderate and severe, an
// extra mild one for physical harm at Superb (+5) Physique and one for mental
// harm at Superb Will, and the extreme consequence.
func Slots(physique, will int) []Slot {
	out := append([]Slot{}, baseSlots...)
	if physique >= 5 {
		out = append(out, Slot{Id: "mild-physical", Name: "Mild (physical)", Shifts: 2, Track: "physical",
			Recover: "one whole scene after the recovery action", Difficulty: 2})
	}
	if will >= 5 {
		out = append(out, Slot{Id: "mild-mental", Name: "Mild (mental)", Shifts: 2, Track: "mental",
			Recover: "one whole scene after the recovery action", Difficulty: 2})
	}
	return append(out, Slot{Id: "extreme", Name: "Extreme", Shifts: 8,
		Recover: "no recovery: it replaces an aspect until the next major milestone", Difficulty: 0})
}

// SlotShifts is the shifts a slot id absorbs; 0 when unknown.
func SlotShifts(id string) int {
	switch id {
	case "mild", "mild-physical", "mild-mental":
		return 2
	case "moderate":
		return 4
	case "severe":
		return 6
	case "extreme":
		return 8
	}
	return 0
}

// Pyramid is the starting skills: one Great, two Good, three Fair, four
// Average.
var Pyramid = map[int]int{4: 1, 3: 2, 2: 3, 1: 4}

// StartingCap is the highest rating a new character starts with.
const StartingCap = 4

// StartingRefresh is a new character's refresh with three stunts.
const StartingRefresh = 3

// FreeStunts are the stunts that cost no refresh at creation.
const FreeStunts = 3

// MaxStunts at creation: two more at a refresh each.
const MaxStunts = 5

// IsPyramid says whether ratings are exactly the starting pyramid.
func IsPyramid(skills map[string]int) bool {
	count := map[int]int{}
	for _, v := range skills {
		if v != 0 {
			count[v]++
		}
	}
	if len(count) != len(Pyramid) {
		return false
	}
	for r, n := range Pyramid {
		if count[r] != n {
			return false
		}
	}
	return true
}

// ColumnProblems are the breaks of the column rule (no more skills at a
// rating than at the rating below it), in words; none for a good sheet.
func ColumnProblems(skills map[string]int) []string {
	count := map[int]int{}
	top := 0
	for _, v := range skills {
		if v > 0 {
			count[v]++
			top = max(top, v)
		}
	}
	out := []string{}
	for r := top; r > 1; r-- {
		if count[r] > count[r-1] {
			out = append(out, fmt.Sprintf("%d skills at %s but only %d at %s", count[r], LadderLabel(r), count[r-1], LadderLabel(r-1)))
		}
	}
	return out
}

// RefreshFor is the refresh for a number of stunts at creation.
func RefreshFor(stunts int) int {
	return StartingRefresh - max(0, stunts-FreeStunts)
}

// Rated is the character's skills, highest first, then by name.
func (c *Character) Rated(r *Rules) []SkillRating {
	out := []SkillRating{}
	for id, v := range c.Skills {
		if v == 0 {
			continue
		}
		sr := SkillRating{Id: id, Name: r.SkillName(id), Rating: v, Label: LadderLabel(v)}
		if s := r.Skill(id); s != nil {
			sr.Actions = s.Actions
		}
		out = append(out, sr)
	}
	sort.Slice(out, func(a, b int) bool {
		if out[a].Rating != out[b].Rating {
			return out[a].Rating > out[b].Rating
		}
		return out[a].Name < out[b].Name
	})
	return out
}

func marks(values []int, marked []int) []Box {
	out := []Box{}
	for _, v := range values {
		out = append(out, Box{Value: v, Marked: containsInt(marked, v)})
	}
	return out
}

func containsInt(l []int, v int) bool {
	for _, x := range l {
		if x == v {
			return true
		}
	}
	return false
}

// Compute works a character out.
func Compute(c *Character, r *Rules) *Sheet {
	s := &Sheet{Character: c, Name: c.Name, HighConcept: c.HighConcept, Trouble: c.Trouble,
		Aspects: append([]string{}, c.Aspects...), Refresh: c.Refresh, FatePoints: c.FatePoints,
		SkillPoints: c.SkillPoints, Milestones: c.Milestones, Licence: Notice}
	s.Skills = c.Rated(r)
	byRating := map[int][]string{}
	for _, sk := range s.Skills {
		byRating[sk.Rating] = append(byRating[sk.Rating], sk.Name)
		s.Cap = max(s.Cap, sk.Rating)
	}
	for v := s.Cap; v >= 1; v-- {
		s.Pyramid = append(s.Pyramid, Tier{Rating: v, Label: LadderLabel(v), Skills: append([]string{}, byRating[v]...)})
	}
	for _, st := range c.Stunts {
		if st.Text == "" {
			if ex := r.Stunt(st.Name); ex != nil {
				st = *ex
			}
		}
		s.Stunts = append(s.Stunts, st)
	}
	s.Stress = marks(StressBoxes(c.Skills["physique"]), c.Stress)
	s.Mental = marks(StressBoxes(c.Skills["will"]), c.Mental)
	for _, sl := range Slots(c.Skills["physique"], c.Skills["will"]) {
		for _, t := range c.Consequences {
			if t.Slot == sl.Id {
				sl.Text, sl.Recovering = t.Text, t.Recovering
			}
		}
		s.Consequences = append(s.Consequences, sl)
	}
	s.Notice, s.Empathy = c.Skills["notice"], c.Skills["empathy"]
	s.Problems = ColumnProblems(c.Skills)
	if c.Refresh < 1 {
		s.Problems = append(s.Problems, fmt.Sprintf("refresh %d: it can never be less than 1", c.Refresh))
	}
	for _, t := range c.Consequences {
		if SlotShifts(t.Slot) == 0 {
			s.Problems = append(s.Problems, fmt.Sprintf("%q is not a consequence slot", t.Slot))
		}
	}
	return s
}

// Free says whether a slot is empty on a sheet.
func (s *Sheet) Free(slot string) bool {
	for _, x := range s.Consequences {
		if x.Id == slot {
			return x.Text == ""
		}
	}
	return false
}

// Words is the character's aspects in order: high concept, trouble, the rest.
func (c *Character) Words() []string {
	out := []string{}
	for _, a := range append([]string{c.HighConcept, c.Trouble}, c.Aspects...) {
		if strings.TrimSpace(a) != "" {
			out = append(out, a)
		}
	}
	return out
}
