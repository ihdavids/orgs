// Package fate is Fate Core for orgs: the ladder and 4dF, characters (aspects,
// the skill pyramid, stunts and refresh, stress tracks and consequences), the
// builder and milestones, the org file a character lives in, recovery and the
// GM's opposition. Pure: no server, no network.
//
// The rules and the default skill list with its example stunts come from the
// Fate Core System Reference Document, which Evil Hat Productions releases
// under the Creative Commons Attribution 3.0 Unported license; Notice is the
// attribution every sheet and listing carries. The NPC roles, aspect ideas,
// names and the weighing of a conflict are ours.
package fate

import (
	"embed"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"

	"github.com/ihdavids/orgs/internal/common/ttrpg"
	"gopkg.in/yaml.v3"
)

func init() { ttrpg.SetReady(ttrpg.Fate) }

// Notice is the attribution the SRD's licence asks for.
var Notice = ttrpg.Of(ttrpg.Fate).Notice

//go:embed data/*.yaml
var dataFS embed.FS

// The ladder, from the SRD: Terrible (-2) to Legendary (+8).
var ladder = map[int]string{
	-2: "Terrible", -1: "Poor", 0: "Mediocre", 1: "Average", 2: "Fair", 3: "Good",
	4: "Great", 5: "Superb", 6: "Fantastic", 7: "Epic", 8: "Legendary",
}

// Rung is one step of the ladder.
type Rung struct {
	Value int    `json:"value"`
	Name  string `json:"name"`
}

// Ladder is every named step, from the top down.
func Ladder() []Rung {
	out := []Rung{}
	for v := 8; v >= -2; v-- {
		out = append(out, Rung{v, ladder[v]})
	}
	return out
}

// LadderName is a value's adjective; past either end the nearest one with
// how far past it ("Legendary+2").
func LadderName(v int) string {
	if n, ok := ladder[v]; ok {
		return n
	}
	if v > 8 {
		return fmt.Sprintf("Legendary+%d", v-8)
	}
	return fmt.Sprintf("Terrible%d", v+2)
}

// LadderLabel is "Great (+4)", as the SRD writes a rating.
func LadderLabel(v int) string {
	return fmt.Sprintf("%s (%s)", LadderName(v), Signed(v))
}

// Signed is +4, 0, -1.
func Signed(v int) string {
	if v > 0 {
		return "+" + strconv.Itoa(v)
	}
	return strconv.Itoa(v)
}

// LadderValue reads a rating as a person writes it: "+4", "4", "Great",
// "Great (+4)"; false when it is none of these.
func LadderValue(s string) (int, bool) {
	s = strings.TrimSpace(s)
	if i := strings.Index(s, "("); i >= 0 {
		if j := strings.Index(s[i:], ")"); j > 0 {
			if v, err := strconv.Atoi(strings.TrimSpace(strings.ReplaceAll(s[i+1:i+j], "−", "-"))); err == nil {
				return v, true
			}
		}
		s = strings.TrimSpace(s[:i])
	}
	if v, err := strconv.Atoi(strings.ReplaceAll(s, "−", "-")); err == nil {
		return v, true
	}
	for v, n := range ladder {
		if strings.EqualFold(n, s) {
			return v, true
		}
	}
	return 0, false
}

// The four actions.
var Actions = []string{"overcome", "advantage", "attack", "defend"}

// ActionNames are their names as the SRD writes them.
var ActionNames = map[string]string{"overcome": "Overcome", "advantage": "Create an Advantage", "attack": "Attack", "defend": "Defend"}

// Skill is one skill of the list, with what it does for each action.
type Skill struct {
	Id        string   `yaml:"id" json:"id"`
	Name      string   `yaml:"name" json:"name"`
	Summary   string   `yaml:"summary" json:"summary"`
	Text      string   `yaml:"text,omitempty" json:"text,omitempty"`
	Actions   []string `yaml:"actions" json:"actions"`
	Overcome  string   `yaml:"overcome,omitempty" json:"overcome,omitempty"`
	Advantage string   `yaml:"advantage,omitempty" json:"advantage,omitempty"`
	Attack    string   `yaml:"attack,omitempty" json:"attack,omitempty"`
	Defend    string   `yaml:"defend,omitempty" json:"defend,omitempty"`
	Special   string   `yaml:"special,omitempty" json:"special,omitempty"`
	Stunts    []Stunt  `yaml:"stunts" json:"stunts"`
}

// Stunt is a stunt: one of the examples or a player's own.
type Stunt struct {
	Name  string `yaml:"name" json:"name"`
	Text  string `yaml:"text" json:"text"`
	Skill string `yaml:"skill,omitempty" json:"skill,omitempty"`
}

// Ideas are our own seeds for the builder's random answers and the NPC
// generator.
type Ideas struct {
	HighConcepts []string            `yaml:"highConcepts" json:"highConcepts"`
	Troubles     []string            `yaml:"troubles" json:"troubles"`
	Adventures   []string            `yaml:"adventures" json:"adventures"`
	Crossings    []string            `yaml:"crossings" json:"crossings"`
	Descriptions []string            `yaml:"descriptions" json:"descriptions"`
	FirstNames   []string            `yaml:"firstNames" json:"firstNames"`
	Epithets     []string            `yaml:"epithets" json:"epithets"`
	Roles        []Role              `yaml:"roles" json:"roles"`
	Consequences map[string][]string `yaml:"consequences" json:"consequences"`
}

// Role is a kind of NPC: the skills it leans on, in order, and aspect ideas.
type Role struct {
	Id      string   `yaml:"id" json:"id"`
	Name    string   `yaml:"name" json:"name"`
	Skills  []string `yaml:"skills" json:"skills"`
	Aspects []string `yaml:"aspects" json:"aspects"`
	Stunts  []Stunt  `yaml:"stunts,omitempty" json:"stunts,omitempty"`
}

// Rules is the skill list and our ideas.
type Rules struct {
	Skills   []*Skill `json:"skills"`
	Ideas    Ideas    `json:"ideas"`
	Problems []string `json:"problems,omitempty"`
	byId     map[string]*Skill
}

var (
	loadMu   sync.Mutex
	loaded   *Rules
	extraDir []string
)

// SetPaths names folders of extra yaml read after ours (a table's own skill
// list: skills.yaml, a skill with the same id replaces ours).
func SetPaths(dirs []string) {
	loadMu.Lock()
	defer loadMu.Unlock()
	extraDir = append([]string(nil), dirs...)
	loaded = nil
}

// Load is the rules, read once.
func Load() *Rules {
	loadMu.Lock()
	defer loadMu.Unlock()
	if loaded != nil {
		return loaded
	}
	r := &Rules{}
	read := func(name string, b []byte) {
		var err error
		switch {
		case strings.HasSuffix(name, "skills.yaml"):
			var l []*Skill
			if err = yaml.Unmarshal(b, &l); err == nil {
				for _, s := range l {
					if s.Id == "" {
						s.Id = SkillId(s.Name)
					}
					for i := range s.Stunts {
						s.Stunts[i].Skill = s.Id
					}
					replaced := false
					for i, o := range r.Skills {
						if o.Id == s.Id {
							r.Skills[i], replaced = s, true
						}
					}
					if !replaced {
						r.Skills = append(r.Skills, s)
					}
				}
			}
		case strings.HasSuffix(name, "ideas.yaml"):
			err = yaml.Unmarshal(b, &r.Ideas)
		}
		if err != nil {
			r.Problems = append(r.Problems, fmt.Sprintf("%s: %s", name, err))
			fmt.Fprintf(os.Stderr, "fate: %s: %s\n", name, err)
		}
	}
	for _, n := range []string{"skills.yaml", "ideas.yaml"} {
		if b, err := dataFS.ReadFile("data/" + n); err == nil {
			read(n, b)
		}
	}
	for _, dir := range extraDir {
		for _, n := range []string{"skills.yaml", "ideas.yaml"} {
			if b, err := os.ReadFile(dir + string(os.PathSeparator) + n); err == nil {
				read(n, b)
			}
		}
	}
	r.byId = map[string]*Skill{}
	for _, s := range r.Skills {
		r.byId[s.Id] = s
	}
	loaded = r
	return r
}

// SkillId is the id a skill name goes by: lower case, no spaces.
func SkillId(name string) string {
	return strings.ToLower(strings.Join(strings.Fields(name), "_"))
}

// Skill is a skill by id or name; nil when unknown.
func (r *Rules) Skill(id string) *Skill {
	return r.byId[SkillId(id)]
}

// SkillName is a skill's name, the id made readable when the list lacks it
// (a table's own skill written onto a sheet).
func (r *Rules) SkillName(id string) string {
	if s := r.Skill(id); s != nil {
		return s.Name
	}
	w := strings.ReplaceAll(id, "_", " ")
	if w == "" {
		return ""
	}
	return strings.ToUpper(w[:1]) + w[1:]
}

// AllStunts is every example stunt, by skill in list order.
func (r *Rules) AllStunts() []Stunt {
	out := []Stunt{}
	for _, s := range r.Skills {
		out = append(out, s.Stunts...)
	}
	return out
}

// Stunt finds an example stunt by name, case and punctuation ignored.
func (r *Rules) Stunt(name string) *Stunt {
	k := stuntKey(name)
	for _, s := range r.Skills {
		for i := range s.Stunts {
			if stuntKey(s.Stunts[i].Name) == k {
				return &s.Stunts[i]
			}
		}
	}
	return nil
}

func stuntKey(s string) string {
	s = strings.ToLower(strings.ReplaceAll(s, "’", "'"))
	return strings.Trim(strings.Join(strings.Fields(s), " "), " .!")
}

// Role is an NPC role by id; the first one for an unknown id.
func (r *Rules) Role(id string) Role {
	for _, x := range r.Ideas.Roles {
		if x.Id == id {
			return x
		}
	}
	if len(r.Ideas.Roles) > 0 {
		return r.Ideas.Roles[0]
	}
	return Role{Id: "thug", Name: "Thug", Skills: []string{"fight", "athletics", "physique"}}
}
