package bitd

import (
	"strings"
)

// ActionRow is one action on the sheet.
type ActionRow struct {
	Id   string `json:"id"`
	Name string `json:"name"`
	Attr string `json:"attr"`
	Dots int    `json:"dots"`
}

// AttrRow is an attribute: its rating and xp track.
type AttrRow struct {
	Id      string      `json:"id"`
	Name    string      `json:"name"`
	Rating  int         `json:"rating"`
	Xp      int         `json:"xp"`
	XpMax   int         `json:"xpMax"`
	Actions []ActionRow `json:"actions"`
}

// AbilityRow is an ability on the sheet: the playbook's seven, marked when
// taken, then any taken from elsewhere.
type AbilityRow struct {
	Id     string `json:"id"`
	Name   string `json:"name"`
	Text   string `json:"text"`
	Detail string `json:"detail,omitempty"`
	Have   bool   `json:"have"`
	Armor  bool   `json:"armor,omitempty"`
	Own    bool   `json:"own"` // the playbook's own
}

// FriendRow is one of the playbook's people: friend, rival or neither.
type FriendRow struct {
	Name string `json:"name"`
	Mark string `json:"mark,omitempty"` // friend, rival
}

// ItemRow is an item that may be carried.
type ItemRow struct {
	Name    string `json:"name"`
	Load    int    `json:"load"`
	Special bool   `json:"special"` // the playbook's own item
	Checked bool   `json:"checked"`
	Armor   string `json:"armor,omitempty"`
}

// HarmRow is one level of the harm track.
type HarmRow struct {
	Level   int      `json:"level"`
	Penalty string   `json:"penalty"`
	Slots   int      `json:"slots"`
	Harm    []string `json:"harm"`
}

// Sheet is a character worked out: everything a sheet shows.
type Sheet struct {
	Character    *Character   `json:"character"`
	Name         string       `json:"name"`
	PlaybookName string       `json:"playbookName"`
	Summary      string       `json:"summary"`
	XpTrigger    string       `json:"xpTrigger"`
	Heritage     string       `json:"heritage"`
	Background   string       `json:"background"`
	Vice         string       `json:"vice"`
	ViceText     string       `json:"viceText"`
	Attributes   []AttrRow    `json:"attributes"`
	Playbook     AttrRow      `json:"playbook"` // its xp track
	Stress       int          `json:"stress"`
	StressMax    int          `json:"stressMax"`
	Trauma       []Entry      `json:"trauma"`
	TraumaMax    int          `json:"traumaMax"`
	Broken       bool         `json:"broken"`  // stress full: a trauma to take
	Retired      bool         `json:"retired"` // four traumas
	Harm         []HarmRow    `json:"harm"`
	Worst        int          `json:"worst"`
	Healing      int          `json:"healing"`
	HealingMax   int          `json:"healingMax"`
	Armor        []string     `json:"armor"` // the armor boxes the character may use
	ArmorUsed    []string     `json:"armorUsed"`
	Load         int          `json:"load"`
	LoadUsed     int          `json:"loadUsed"`
	LoadWord     string       `json:"loadWord"`
	LoadLimits   [3]int       `json:"loadLimits"`
	Items        []ItemRow    `json:"items"`
	Abilities    []AbilityRow `json:"abilities"`
	Friends      []FriendRow  `json:"friends"`
	Coin         int          `json:"coin"`
	Stash        int          `json:"stash"`
	Lifestyle    int          `json:"lifestyle"` // stash / 10
	Projects     []Project    `json:"projects"`
	Advances     int          `json:"advances"`
	MaxRating    int          `json:"maxRating"`
	Notice       string       `json:"notice"`
}

func has(list []string, s string) bool {
	for _, x := range list {
		if strings.EqualFold(x, s) || Slug(x) == Slug(s) {
			return true
		}
	}
	return false
}

// HasAbility says whether a character has an ability, by id or name.
func (c *Character) HasAbility(id string) bool { return has(c.Abilities, id) }

// Compute works a character out.
func Compute(c *Character, r *Rules) *Sheet {
	s := &Sheet{Character: c, Name: c.Name, StressMax: StressMax, TraumaMax: TraumaMax, HealingMax: HealingClock,
		Stress: c.Stress, Healing: c.Healing, Coin: c.Coin, Stash: c.Stash, Lifestyle: c.Stash / 10,
		Projects: c.Projects, Advances: c.Advances, MaxRating: MaxRating, Notice: Notice, ArmorUsed: c.ArmorUsed}
	if s.ArmorUsed == nil {
		s.ArmorUsed = []string{}
	}
	if s.Projects == nil {
		s.Projects = []Project{}
	}
	pb := r.Archetype(c.Playbook)
	if pb != nil {
		s.PlaybookName, s.Summary, s.XpTrigger = pb.Name, pb.Summary, pb.Xp
	} else {
		s.PlaybookName = c.Playbook
	}
	if h := entry(r.Lists.Heritages, c.Heritage); h != nil {
		s.Heritage = h.Name
	} else {
		s.Heritage = c.Heritage
	}
	if b := entry(r.Lists.Backgrounds, c.Background); b != nil {
		s.Background = b.Name
	} else {
		s.Background = c.Background
	}
	if v := entry(r.Lists.Vices, c.Vice); v != nil {
		s.Vice, s.ViceText = v.Name, v.Summary
	} else {
		s.Vice = c.Vice
	}
	for _, a := range Attributes {
		row := AttrRow{Id: a, Name: ActionNames[a], Rating: AttributeRating(c.Actions, a), Xp: c.Xp[a], XpMax: AttrXp}
		for _, ac := range ActionsOf(a) {
			row.Actions = append(row.Actions, ActionRow{Id: ac, Name: ActionNames[ac], Attr: a, Dots: c.Actions[ac]})
		}
		s.Attributes = append(s.Attributes, row)
	}
	s.Playbook = AttrRow{Id: "playbook", Name: "Playbook", Xp: c.Xp["playbook"], XpMax: PlaybookXp}

	// Trauma, and the crew upgrades that add boxes are the crew's: not here.
	for _, t := range c.Trauma {
		if e := entry(r.Lists.Traumas, t); e != nil {
			s.Trauma = append(s.Trauma, *e)
		} else {
			s.Trauma = append(s.Trauma, Entry{Id: Slug(t), Name: t})
		}
	}
	if s.Trauma == nil {
		s.Trauma = []Entry{}
	}
	s.Broken = c.Stress >= StressMax
	s.Retired = len(c.Trauma) >= TraumaMax

	for lv := 3; lv >= 1; lv-- {
		row := HarmRow{Level: lv, Penalty: HarmPenalty(lv), Slots: HarmSlots[lv], Harm: []string{}}
		for _, h := range c.Harm {
			if h.Level == lv {
				row.Harm = append(row.Harm, h.Text)
			}
		}
		s.Harm = append(s.Harm, row)
	}
	s.Worst = WorstHarm(c.Harm)

	// Abilities: the playbook's seven in its order, then the rest taken.
	seen := map[string]bool{}
	if pb != nil {
		for _, id := range pb.Abilities {
			if a := r.Ability(id); a != nil {
				s.Abilities = append(s.Abilities, AbilityRow{Id: a.Id, Name: a.Name, Text: a.Text, Detail: a.Detail, Armor: a.Armor,
					Have: c.HasAbility(a.Id) || c.HasAbility(a.Name), Own: true})
				seen[a.Id] = true
			}
		}
	}
	for _, x := range c.Abilities {
		if a := r.Ability(x); a != nil {
			if !seen[a.Id] {
				s.Abilities = append(s.Abilities, AbilityRow{Id: a.Id, Name: a.Name, Text: a.Text, Detail: a.Detail, Armor: a.Armor, Have: true})
				seen[a.Id] = true
			}
		} else if strings.TrimSpace(x) != "" {
			s.Abilities = append(s.Abilities, AbilityRow{Id: Slug(x), Name: x, Have: true})
		}
	}

	// Armor: standard and heavy come with the armor items carried; special
	// with an ability that uses it.
	s.Armor = []string{"standard", "heavy"}
	for _, ab := range s.Abilities {
		if ab.Have && ab.Armor {
			s.Armor = append(s.Armor, "special")
			break
		}
	}

	mule := c.HasAbility("mule")
	l, n, h := LoadLimits(mule)
	s.LoadLimits = [3]int{l, n, h}
	s.Load = c.Load
	if pb != nil {
		for _, it := range pb.Items {
			load := 1
			if strings.Contains(it, "(2 load)") {
				load = 2
			}
			name := strings.TrimSpace(strings.Replace(it, "(2 load)", "", 1))
			s.Items = append(s.Items, ItemRow{Name: name, Load: load, Special: true, Checked: has(c.Items, name)})
		}
	}
	for _, it := range r.Lists.Items {
		s.Items = append(s.Items, ItemRow{Name: it.Name, Load: it.Load, Armor: it.Armor, Checked: has(c.Items, it.Name)})
	}
	for _, x := range c.Items {
		known := false
		for _, it := range s.Items {
			if strings.EqualFold(it.Name, x) {
				known = true
			}
		}
		if !known && x != "" {
			s.Items = append(s.Items, ItemRow{Name: x, Load: 1, Checked: true})
		}
	}
	for _, it := range s.Items {
		if it.Checked {
			s.LoadUsed += it.Load
		}
	}
	s.LoadWord = LoadWord(s.LoadUsed, mule)

	if pb != nil {
		for _, f := range pb.Friends {
			row := FriendRow{Name: f}
			if c.Friend != "" && strings.HasPrefix(f, c.Friend) {
				row.Mark = "friend"
			} else if c.Rival != "" && strings.HasPrefix(f, c.Rival) {
				row.Mark = "rival"
			}
			s.Friends = append(s.Friends, row)
		}
	}
	for _, who := range []struct{ name, mark string }{{c.Friend, "friend"}, {c.Rival, "rival"}} {
		found := false
		for _, f := range s.Friends {
			if f.Mark == who.mark {
				found = true
			}
		}
		if !found && who.name != "" {
			s.Friends = append(s.Friends, FriendRow{Name: who.name, Mark: who.mark})
		}
	}
	if s.Friends == nil {
		s.Friends = []FriendRow{}
	}
	return s
}

// UpgradeRow is a crew upgrade on the crew sheet.
type UpgradeRow struct {
	Id    string `json:"id"`
	Name  string `json:"name"`
	Text  string `json:"text"`
	Boxes int    `json:"boxes"`
	Have  int    `json:"have"` // boxes marked
	Own   bool   `json:"own"`  // the crew kind's starting pair
}

// CohortRow is a cohort worked out: its quality and scale from the Tier.
type CohortRow struct {
	Cohort
	Quality int    `json:"quality"`
	Scale   int    `json:"scale"`
	HarmText string `json:"harmText"`
}

// CrewSheet is a crew worked out.
type CrewSheet struct {
	Crew          *Crew        `json:"crew"`
	Name          string       `json:"name"`
	KindName      string       `json:"kindName"`
	Summary       string       `json:"summary"`
	XpTrigger     string       `json:"xpTrigger"`
	Operations    []string     `json:"operations"`
	Tier          int          `json:"tier"`
	Hold          string       `json:"hold"`
	Rep           int          `json:"rep"`
	RepMax        int          `json:"repMax"` // 12 less turf (never under 6)
	Heat          int          `json:"heat"`
	HeatMax       int          `json:"heatMax"`
	Wanted        int          `json:"wanted"`
	WantedMax     int          `json:"wantedMax"`
	Coin          int          `json:"coin"`
	Vault         int          `json:"vault"` // coin the lair can hold
	Xp            int          `json:"xp"`
	XpMax         int          `json:"xpMax"`
	AdvanceCost   int          `json:"advanceCost"` // coin to develop to the next Tier
	Abilities     []AbilityRow `json:"abilities"`
	Upgrades      []UpgradeRow `json:"upgrades"`
	Claims        []Entry      `json:"claims"`
	Cohorts       []CohortRow  `json:"cohorts"`
	Contacts      []FriendRow  `json:"contacts"`
	Factions      []Status     `json:"factions"`
	Members       []string     `json:"members"`
	Mastery       bool         `json:"mastery"`
	TraumaBonus   int          `json:"traumaBonus"`
	StressBonus   int          `json:"stressBonus"`
	Notice        string       `json:"notice"`
}

var cohortHarm = []string{"", "weakened", "impaired", "broken", "dead"}

// ComputeCrew works a crew out.
func ComputeCrew(c *Crew, r *Rules) *CrewSheet {
	s := &CrewSheet{Crew: c, Name: c.Name, Tier: c.Tier, Hold: c.Hold, Rep: c.Rep, Heat: c.Heat, HeatMax: HeatMax,
		Wanted: c.Wanted, WantedMax: WantedMax, Coin: c.Coin, Xp: c.Xp, XpMax: CrewXp, Notice: Notice,
		Members: c.Members, Factions: c.Factions}
	if s.Hold == "" {
		s.Hold = "strong"
	}
	if s.Members == nil {
		s.Members = []string{}
	}
	if s.Factions == nil {
		s.Factions = []Status{}
	}
	s.RepMax = max(RepMax-c.Turf, 6)
	if s.Hold == "strong" {
		s.AdvanceCost = (c.Tier + 1) * 8
	}
	k := r.CrewKind(c.Kind)
	if k != nil {
		s.KindName, s.Summary, s.XpTrigger, s.Operations = k.Name, k.Summary, k.Xp, k.Operations
	} else {
		s.KindName = c.Kind
	}
	seen := map[string]bool{}
	if k != nil {
		for _, id := range k.Abilities {
			if a := r.CrewAbility(id); a != nil {
				s.Abilities = append(s.Abilities, AbilityRow{Id: a.Id, Name: a.Name, Text: a.Text, Detail: a.Detail, Own: true,
					Have: has(c.Abilities, a.Id) || has(c.Abilities, a.Name)})
				seen[a.Id] = true
			}
		}
	}
	for _, x := range c.Abilities {
		if a := r.CrewAbility(x); a != nil && !seen[a.Id] {
			s.Abilities = append(s.Abilities, AbilityRow{Id: a.Id, Name: a.Name, Text: a.Text, Detail: a.Detail, Have: true})
			seen[a.Id] = true
		} else if a == nil && x != "" {
			s.Abilities = append(s.Abilities, AbilityRow{Id: Slug(x), Name: x, Have: true})
		}
	}
	own := map[string]bool{}
	if k != nil {
		for _, u := range k.Upgrades {
			own[u] = true
		}
	}
	for _, u := range r.Upgrades {
		row := UpgradeRow{Id: u.Id, Name: u.Name, Text: u.Text, Boxes: u.Boxes * max(u.Levels, 1), Have: c.Upgrades[u.Id], Own: own[u.Id]}
		s.Upgrades = append(s.Upgrades, row)
	}
	for id, n := range c.Upgrades {
		if r.Upgrade(id) == nil && n > 0 {
			s.Upgrades = append(s.Upgrades, UpgradeRow{Id: id, Name: id, Boxes: n, Have: n})
		}
	}
	upFull := func(id string) bool {
		u := r.Upgrade(id)
		return u != nil && c.Upgrades[u.Id] >= u.Boxes
	}
	s.Mastery = upFull("mastery")
	if upFull("hardened") {
		s.TraumaBonus = 1
	}
	if upFull("composed") {
		s.StressBonus = 1
	}
	s.Vault = 4
	if v := c.Upgrades["vault"]; v >= 2 {
		s.Vault = 16
	} else if v == 1 {
		s.Vault = 8
	}
	for _, x := range c.Claims {
		if e := r.Claim(x); e != nil {
			s.Claims = append(s.Claims, *e)
		} else if x != "" {
			s.Claims = append(s.Claims, Entry{Id: Slug(x), Name: x})
		}
	}
	if s.Claims == nil {
		s.Claims = []Entry{}
	}
	for _, co := range c.Cohorts {
		row := CohortRow{Cohort: co, Quality: c.Tier, Scale: c.Tier}
		if co.Kind == "expert" {
			row.Quality, row.Scale = c.Tier+1, 0
		}
		if co.Harm > 0 && co.Harm < len(cohortHarm) {
			row.HarmText = cohortHarm[co.Harm]
		}
		s.Cohorts = append(s.Cohorts, row)
	}
	if s.Cohorts == nil {
		s.Cohorts = []CohortRow{}
	}
	if k != nil {
		for _, ct := range k.Contacts {
			row := FriendRow{Name: ct}
			if c.Contact != "" && strings.HasPrefix(ct, c.Contact) {
				row.Mark = "friend"
			}
			s.Contacts = append(s.Contacts, row)
		}
	}
	if s.Contacts == nil {
		s.Contacts = []FriendRow{}
	}
	return s
}
