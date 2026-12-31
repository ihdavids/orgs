package orgs

import (
	"fmt"
	"math/rand"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/ihdavids/orgs/internal/common/cosmere"
	"github.com/ihdavids/orgs/internal/common/daggerheart"
	"github.com/ihdavids/orgs/internal/common/dnd"
	"github.com/ihdavids/orgs/internal/common/ttrpg"
)

// The Cosmere RPG on the server, built as Pathfinder's is (ttrpgpf.go):
// building and levelling through the D&D builder's endpoints, the sheet
// through /ttrpg/sheet, the rest under /ttrpg/cosmere/. One game, two
// settings (Stormlight, Mistborn): a character's own :COS_SETTING: says
// which, and a new one takes its campaign's (#+RULESET: mistborn).

func init() {
	ttrpg.SetReady(ttrpg.Cosmere)
	addSheetReader(ttrpg.Cosmere, func(file, data string) (sheetSummary, bool) {
		if !strings.Contains(data, ":COS_SETTING:") {
			return sheetSummary{}, false
		}
		c, err := cosmere.Parse(strings.Split(data, "\n"))
		if err != nil {
			return sheetSummary{}, false
		}
		return cosSummary(cosmere.Compute(c, cosRules())), true
	})
}

var cosPaths struct {
	sync.Mutex
	key string
}

// cosRules is the Cosmere data with the configured folders on top.
func cosRules() *cosmere.Rules {
	dirs := append([]string{}, Conf().Server.CosmerePaths...)
	if home, err := os.UserHomeDir(); err == nil {
		if st, err := os.Stat(filepath.Join(home, ".orgs", "cosmere")); err == nil && st.IsDir() {
			dirs = append(dirs, filepath.Join(home, ".orgs", "cosmere"))
		}
	}
	key := strings.Join(dirs, "\x00")
	cosPaths.Lock()
	if key != cosPaths.key {
		cosPaths.key = key
		cosmere.SetPaths(dirs)
	}
	cosPaths.Unlock()
	return cosmere.Load()
}

func cosSummary(s *cosmere.Sheet) sheetSummary {
	paths := []string{}
	for _, p := range s.Paths {
		paths = append(paths, p.Name)
	}
	stats := map[string]int{
		"physical": s.Defenses["physical"], "cognitive": s.Defenses["cognitive"], "spiritual": s.Defenses["spiritual"],
		"focus": s.Focus.Current, "focusMax": s.Focus.Max, "deflect": s.Deflect, "movement": s.Movement,
		"tier": s.Tier, "damage": s.Character.Damage,
	}
	if s.Investiture != nil {
		stats["investiture"], stats["investitureMax"] = s.Investiture.Current, s.Investiture.Max
	}
	for _, a := range cosmere.Attrs {
		stats[a] = s.Attrs[a]
	}
	// Initiative is not rolled: players pick fast or slow turns. The
	// tracker still sorts by something, so Speed stands in.
	return sheetSummary{
		Game: ttrpg.Cosmere, Name: s.Name, Player: s.Character.Player, Level: s.Level,
		Ancestry: s.Ancestry, Class: strings.Join(paths, " / "), HP: s.Health.Max, HPCurrent: s.Health.Current,
		Defense: s.Defenses["physical"], Health: daggerheart.HealthWord(s.Health.Max-s.Health.Current, s.Health.Max), Init: s.Attrs["spd"], Passive: 10 + cosSkill(s, "perception"),
		Stats: stats,
	}
}

func cosSkill(s *cosmere.Sheet, id string) int {
	for _, k := range s.Skills {
		if k.Id == id {
			return k.Mod
		}
	}
	return 0
}

// cosSettingFor is the setting a file is played in: its own #+RULESET: or
// #+SETTING: word, else its campaign's, else "".
func cosSettingFor(file string) string {
	read := func(f string) string {
		kw, _, _ := preamble(headerLines(f))
		for _, k := range []string{"SETTING", "RULESET"} {
			if s := ttrpg.SettingOf(kw[k]); s != "" {
				return s
			}
		}
		return ""
	}
	if file == "" {
		return ""
	}
	if s := read(file); s != "" {
		return s
	}
	if c, ok := campaignOf(file); ok {
		return read(c.File)
	}
	return ""
}

// ---- builder sessions -------------------------------------------------------

type cosSession struct {
	id, owner string
	req       cosmere.BuildRequest
	answers   cosmere.Answers
	order     []string
	filename  string
	touched   time.Time
}

var cosSessions = struct {
	sync.Mutex
	m map[string]*cosSession
}{m: map[string]*cosSession{}}

func cosSessionGet(id, owner string) *cosSession {
	cosSessions.Lock()
	defer cosSessions.Unlock()
	for k, s := range cosSessions.m {
		if time.Since(s.touched) > 6*time.Hour {
			delete(cosSessions.m, k)
		}
	}
	s := cosSessions.m[id]
	if s == nil || (s.owner != "" && owner != "" && s.owner != owner) {
		return nil
	}
	s.touched = time.Now()
	return s
}

func (s *cosSession) prompt() dnd.Prompt {
	r := cosRules()
	f := cosmere.Build(r, s.req, s.answers)
	all := cosmere.Answers{}
	for k, v := range s.answers {
		all[k] = v
	}
	quick := s.req
	quick.Random = true
	full := cosmere.Build(r, quick, all)
	var p dnd.Prompt
	if f.Next != nil {
		p = *f.Next
	}
	p.Session, p.Game = s.id, ttrpg.Cosmere
	p.Progress = dnd.Progress{Step: len(s.order) + 1, Total: len(full.Asked), Completed: append([]string{}, s.order...)}
	sheet := cosmere.Compute(f.Character, r)
	parts := []string{f.Character.Name, sheet.Ancestry}
	for _, pa := range sheet.Paths {
		parts = append(parts, pa.Name)
	}
	if f.Character.Setting != "" {
		parts = append(parts, sheet.SettingName)
	}
	clean := []string{}
	for _, x := range parts {
		if strings.TrimSpace(x) != "" {
			clean = append(clean, x)
		}
	}
	p.Summary = strings.Join(clean, " · ")
	if f.Done {
		f.Character.Player = s.req.Player
		p.Kind, p.Done, p.Step = "done", true, "done"
		p.Title = f.Character.Name
		p.Question = "Your character is ready."
		p.Org = cosmere.Org(f.Character, r)
		p.SheetText = cosmere.Terminal(sheet, false)
		p.GameSheet = sheet
		p.Filename = s.filename
		if p.Filename == "" {
			p.Filename = "characters/" + dnd.Slugify(f.Character.Name) + ".org"
		}
	}
	return p
}

func cosStartSession(w http.ResponseWriter, r *http.Request, req *dnd.NewSessionRequest) {
	setting := req.Setting
	if setting == "" {
		for _, word := range []string{req.Game, req.Ruleset} {
			if st := ttrpg.SettingOf(word); st != "" {
				setting = st
			}
		}
	}
	if setting == "" {
		setting = cosSettingFor(req.Filename)
	}
	if st := ttrpg.SettingOf(setting); setting != "" && st == "" {
		dndError(w, http.StatusBadRequest, "the Cosmere RPG has no setting %q (stormlight or mistborn)", setting)
		return
	} else if st != "" {
		setting = st
	}
	s := &cosSession{id: uuid.New().String(), owner: GetUsername(r), answers: cosmere.Answers{},
		filename: req.Filename, touched: time.Now(),
		req: cosmere.BuildRequest{Name: req.Name, Player: req.Player, Setting: setting, Level: req.Level, Random: req.Random,
			Seed: time.Now().UnixNano() & 0xffffff}}
	if s.req.Player == "" {
		s.req.Player = GetUsername(r)
	}
	cosSessions.Lock()
	cosSessions.m[s.id] = s
	cosSessions.Unlock()
	dndJson(w, s.prompt())
}

func cosAnswer(w http.ResponseWriter, s *cosSession, ans *dnd.Answer) {
	answerStep(s.answers, &s.order, ans)
	p := s.prompt()
	if p.Error != "" && p.Step == ans.Step && len(s.order) > 0 && s.order[len(s.order)-1] == ans.Step {
		s.order = s.order[:len(s.order)-1]
		delete(s.answers, ans.Step)
		w.WriteHeader(http.StatusBadRequest)
	}
	dndJson(w, p)
}

func cosSave(w http.ResponseWriter, s *cosSession, req *dnd.SaveRequest) {
	r := cosRules()
	f := cosmere.Build(r, s.req, s.answers)
	if !f.Done {
		dndError(w, http.StatusBadRequest, "the character is not finished: %s is still to answer", f.Next.Title)
		return
	}
	f.Character.Player = s.req.Player
	name := req.Filename
	if name == "" {
		name = s.filename
	}
	fname, err := dndResolveFilename(name, f.Character.Name)
	if err != nil {
		dndError(w, http.StatusBadRequest, "%s", err)
		return
	}
	if _, ok := insideOrgDirs(fname); !ok {
		dndError(w, http.StatusBadRequest, "%s is outside the org directories", fname)
		return
	}
	if _, err := os.Stat(fname); err == nil && !req.Overwrite {
		dndError(w, http.StatusConflict, "%s already exists, pass overwrite to replace it", fname)
		return
	}
	org := cosmere.Org(f.Character, r)
	if err := os.MkdirAll(filepath.Dir(fname), 0755); err != nil {
		dndError(w, http.StatusInternalServerError, "could not create directory: %s", err)
		return
	}
	if err := os.WriteFile(fname, []byte(org), 0644); err != nil {
		dndError(w, http.StatusInternalServerError, "could not write %s: %s", fname, err)
		return
	}
	GetDb().ReloadFile(fname)
	forgetCampaigns()
	cosSessions.Lock()
	delete(cosSessions.m, s.id)
	cosSessions.Unlock()
	dndJson(w, dnd.SaveResponse{Ok: true, Filename: fname, Org: org, Msg: "wrote " + fname})
}

// cosLevelUp answers /dnd/levelup for a Cosmere sheet, in the D&D plan's
// shape.
func cosLevelUp(w http.ResponseWriter, req *dndLevelUpRequest, fname string) {
	lines, err := readFileLines(fname)
	if err != nil {
		dndError(w, http.StatusNotFound, "%s", err)
		return
	}
	c, err := cosmere.Parse(lines)
	if err != nil {
		dndError(w, http.StatusBadRequest, "%s", err)
		return
	}
	r := cosRules()
	from := c.Level
	if from >= cosmere.MaxLevel {
		dndError(w, http.StatusBadRequest, "%s is level %d, as high as this goes", c.Name, from)
		return
	}
	ans := cosmere.Answers{}
	for k, v := range req.Answers {
		ans[k] = dnd.Answer{Values: v}
		switch len(v) {
		case 0: // left for later: a talent the built in data doesn't have
			ans[k] = dnd.Answer{Skip: true}
		case 1:
			ans[k] = dnd.Answer{Values: v, Text: v[0]}
		}
	}
	seed := req.Seed
	if seed == 0 {
		seed = time.Now().UnixNano() & 0xffffff
	}
	f := cosmere.LevelUp(r, c, req.Levels, ans, false, seed)
	paths := strings.Join(c.PathIds(), " / ")
	plan := dnd.LevelUpPlan{Character: c.Name, Class: paths, ClassName: paths, FromLevel: from,
		ToLevel: min(from+max(req.Levels, 1), cosmere.MaxLevel), Next: f.Next, Asked: f.Asked, Done: f.Done, Gained: f.Gained, Seed: seed}
	if plan.Next != nil {
		plan.Next.Game = ttrpg.Cosmere
	}
	if !f.Done || !req.Commit {
		dndJson(w, plan)
		return
	}
	out := cosmere.Refresh(lines, f.Character, r)
	if err := writeLines(fname, out); err != nil {
		dndError(w, http.StatusInternalServerError, "could not write %s: %s", fname, err)
		return
	}
	forgetCampaigns()
	dndJson(w, plan)
}

// ---- the sheet -----------------------------------------------------------------

func cosFile(name string) (string, []string, *cosmere.Character, error) {
	fname := name
	if f := GetDb().GetFile(name); f != nil && f.Filename != "" {
		fname = f.Filename
	}
	if _, ok := insideOrgDirs(fname); !ok {
		return "", nil, nil, fmt.Errorf("%s is not in the org directories", name)
	}
	lines, err := readFileLines(fname)
	if err != nil {
		return "", nil, nil, err
	}
	c, err := cosmere.Parse(lines)
	return fname, lines, c, err
}

// cosSheet answers /ttrpg/sheet for a Cosmere character.
func cosSheet(w http.ResponseWriter, name string) {
	_, _, c, err := cosFile(name)
	if err != nil {
		dndError(w, http.StatusBadRequest, "%s", err)
		return
	}
	r := cosRules()
	s := cosmere.Compute(c, r)
	camp, _ := campaignOf(name)
	dndJson(w, map[string]interface{}{"ok": true, "game": ttrpg.Cosmere, "sheet": s, "summary": cosSummary(s), "campaign": camp,
		"notice": cosmere.Notice})
}

// cosPostState answers /ttrpg/sheet/state for a Cosmere character. rest is
// one of cosmere.RestKinds; split and bonus say how a recovery roll is
// shared and what tending adds.
func cosPostState(w http.ResponseWriter, file string, set map[string]string, rest, split string, bonus int, seed int64) {
	fname, lines, c, err := cosFile(file)
	if err != nil {
		dndError(w, http.StatusBadRequest, "%s", err)
		return
	}
	rules := cosRules()
	out := map[string]string{}
	msg := ""
	if rest != "" {
		if seed == 0 {
			seed = time.Now().UnixNano()
		}
		res, err := cosmere.TakeRest(c, rules, rest, split, bonus, seed)
		if err != nil {
			dndError(w, http.StatusBadRequest, "%s", err)
			return
		}
		out = cosmere.PlayState(c)
		msg = strings.Join(res, " ")
	}
	for k, v := range set {
		k = strings.TrimPrefix(strings.ToUpper(k), "COS_")
		if !cosmere.StateKeys[k] {
			dndError(w, http.StatusBadRequest, "%s is not something play changes", k)
			return
		}
		out[k] = strings.ReplaceAll(v, "\n", " ")
	}
	if len(out) == 0 {
		dndError(w, http.StatusBadRequest, "nothing to set")
		return
	}
	next, err := cosmere.SetProps(lines, out)
	if err != nil {
		dndError(w, http.StatusBadRequest, "%s", err)
		return
	}
	if err := writeLines(fname, next); err != nil {
		dndError(w, http.StatusInternalServerError, "could not write %s: %s", fname, err)
		return
	}
	c, _ = cosmere.Parse(next)
	dndJson(w, map[string]interface{}{"ok": true, "msg": msg, "sheet": cosmere.Compute(c, rules)})
}

// ---- rules to browse, adversaries, encounters --------------------------------

/* SDOC: API
* GET /ttrpg/cosmere/{kind} — The Cosmere RPG's Rules
	The Cosmere RPG's data, for both settings: =skills=, =paths=, =talents=,
	=ancestries=, =cultures=, =expertises=, =weapons=, =armor=, =gear=, =traits=,
	=conditions=, =actions=, =metals=, =adversaries=, =pregens=, =settings=, =plot=
	(the plot die and what its faces may be spent on), =injuries=, =allomancy=,
	=advancement=, =kinds= (what the adversary generator makes).

	Built in are the facts of the free starter rules and adventures (the six
	heroic paths with the talents their pregenerated characters show, the
	Misting, the gear, two full stat blocks), in our own words; a handbook's
	talents and adversaries are added through =cosmerePaths=.

	*Method:* =GET=

	*Parameters:* =setting= (=stormlight= or =mistborn=; with none, both), =q=
	(words that must all appear), =id= (one record); paths: =kind=
	(=heroic=, =radiant=, =metalborn=); talents: =path=; adversaries: =tier=,
	=role= (=minion=, =rival=, =boss=), =limit=.

	*Response:* ={ok, kind, items, notice}=.
	EDOC */
func RequestTtrpgCosmere(w http.ResponseWriter, r *http.Request) {
	AccessControl(&w)
	kind := mux.Vars(r)["kind"]
	q := r.URL.Query()
	rules := cosRules()
	setting := q.Get("setting")
	if st := ttrpg.SettingOf(setting); st != "" {
		setting = st
	}
	words := strings.Fields(strings.ToLower(q.Get("q")))
	keep := func(text string) bool {
		text = strings.ToLower(text)
		for _, w := range words {
			if !strings.Contains(text, w) {
				return false
			}
		}
		return true
	}
	in := func(s string) bool { return setting == "" || s == "" || s == "all" || s == setting }
	id := q.Get("id")
	var items interface{}
	switch kind {
	case "skills":
		items = filterList(rules.Skills, func(x *cosmere.Skill) bool { return (id == "" || x.Id == id) && in(x.Setting) && keep(x.Name+" "+x.Summary) })
	case "paths":
		pk := q.Get("kind")
		items = filterList(rules.Paths, func(x *cosmere.Path) bool {
			return (id == "" || x.Id == id) && in(x.Setting) && (pk == "" || x.Kind == pk) && keep(x.Name+" "+x.Summary)
		})
	case "talents":
		path := q.Get("path")
		items = filterList(rules.AllTalents(), func(x *cosmere.Talent) bool {
			return (id == "" || x.Id == id) && (path == "" || x.Path == path) && keep(x.Name+" "+x.Text)
		})
	case "ancestries":
		items = filterList(rules.Ancestries, func(x *cosmere.Ancestry) bool { return (id == "" || x.Id == id) && in(x.Setting) && keep(x.Name+" "+x.Summary) })
	case "cultures":
		items = filterList(rules.Cultures, func(x *cosmere.Expertise) bool { return (id == "" || x.Id == id) && in(x.Setting) && keep(x.Name+" "+x.Summary) })
	case "expertises":
		items = filterList(rules.Expertises, func(x *cosmere.Expertise) bool { return (id == "" || x.Id == id) && in(x.Setting) && keep(x.Name+" "+x.Summary) })
	case "weapons":
		items = filterList(rules.Weapons, func(x *cosmere.Weapon) bool { return (id == "" || x.Id == id) && in(x.Setting) && keep(x.Name+" "+x.Summary) })
	case "armor":
		items = filterList(rules.Armor, func(x *cosmere.Armor) bool { return (id == "" || x.Id == id) && in(x.Setting) && keep(x.Name+" "+x.Summary) })
	case "gear", "equipment":
		items = filterList(rules.Gear, func(x *cosmere.Gear) bool { return (id == "" || x.Id == id) && in(x.Setting) && keep(x.Name+" "+x.Summary) })
	case "traits":
		items = filterList(rules.Traits, func(x *cosmere.Trait) bool { return (id == "" || x.Id == id) && keep(x.Name+" "+x.Summary) })
	case "conditions":
		items = filterList(rules.Conditions, func(x *cosmere.Rule) bool { return in(x.Setting) && keep(x.Name+" "+x.Summary) })
	case "actions":
		items = filterList(rules.Actions, func(x *cosmere.Rule) bool { return in(x.Setting) && keep(x.Name+" "+x.Summary) })
	case "metals":
		items = filterList(rules.Metals, func(x *cosmere.Metal) bool { return (id == "" || x.Id == id) && keep(x.Name+" "+x.Misting+" "+x.Summary) })
	case "adversaries":
		tier, _ := strconv.Atoi(q.Get("tier"))
		limit, _ := strconv.Atoi(q.Get("limit"))
		found := rules.FindAdversaries(cosmere.AdversaryQuery{Q: q.Get("q"), Setting: setting, Tier: tier, Role: q.Get("role"), Limit: limit})
		if id != "" {
			found = nil
			if a := rules.Adversary(id); a != nil {
				found = []*cosmere.Adversary{a}
			}
		}
		items = found
	case "pregens":
		items = filterList(rules.Pregens, func(x *cosmere.Pregen) bool { return (id == "" || x.Id == id) && in(x.Setting) && keep(x.Name+" "+x.Background) })
	case "settings":
		items = ttrpg.Of(ttrpg.Cosmere).Settings
	case "plot":
		items = rules.Plot
	case "injuries":
		items = rules.Injuries
	case "allomancy":
		items = rules.AllomancyRules
	case "advancement":
		items = rules.Advancement
	case "kinds":
		items = cosmere.AdversaryKindNames()
	default:
		dndError(w, http.StatusNotFound, "the Cosmere RPG has no %q", kind)
		return
	}
	dndJson(w, map[string]interface{}{"ok": true, "kind": kind, "items": items, "notice": cosmere.Notice})
}

/* SDOC: API
* POST /ttrpg/cosmere/encounter — Rate a Cosmere Encounter
	How hard a fight is. The rules say only that minions, rivals and bosses are
	very different threats, so this weighing is ours, not the book's: a rival is
	worth one hero of its tier, a minion half of one, a boss four, and each tier
	above the party's doubles that (each below halves it). Against the party's
	own worth (one per hero) a fight is =easy= under 0.6, =fair= to 1.15, =hard=
	to 1.6, then =deadly=.

	*Method:* =POST=

	*Body:* ={partyTier, partySize, foes: [{id, name, tier, role, count}]}=. With
	=map= or =campaign= instead, the party is the campaign's (the tier most of them
	are in). A foe with an =id= takes its tier and role from the adversaries.

	*Response:* ={ok, rating: {threat, party, difficulty, lines, warnings}, partyTier, partySize}=.
	EDOC */
func PostTtrpgCosmereEncounter(w http.ResponseWriter, r *http.Request) {
	AccessControl(&w)
	var req struct {
		PartyTier int                    `json:"partyTier"`
		PartySize int                    `json:"partySize"`
		Map       string                 `json:"map"`
		Campaign  string                 `json:"campaign"`
		Foes      []cosmere.EncounterFoe `json:"foes"`
	}
	if !dndBody(w, r, &req) {
		return
	}
	if levels, ok := pfParty(req.Map, req.Campaign); ok {
		if req.PartySize == 0 {
			req.PartySize = len(levels)
		}
		if req.PartyTier == 0 {
			req.PartyTier = cosmere.PartyTier(levels)
		}
	}
	if req.PartyTier == 0 {
		req.PartyTier = 1
	}
	if req.PartySize == 0 {
		req.PartySize = 4
	}
	rules := cosRules()
	for i, f := range req.Foes {
		if a := rules.Adversary(f.Id); a != nil {
			req.Foes[i].Tier, req.Foes[i].Role = a.Tier, a.Role
			if f.Name == "" {
				req.Foes[i].Name = a.Name
			}
		}
	}
	rt := cosmere.Rate(req.PartyTier, req.PartySize, req.Foes)
	dndJson(w, map[string]interface{}{"ok": true, "rating": rt, "partyTier": req.PartyTier, "partySize": req.PartySize})
}

/* SDOC: API
* POST /ttrpg/cosmere/adversary — Make a Cosmere Adversary
	A stat block of our own design for a tier, role and kind of fighter
	(=soldier=, =brute=, =skirmisher=, =marksman=, =schemer=, =invested=), scaled
	to sit beside the starter rules' printed ones. Optionally a name; with no
	name, one from the setting's names.

	*Method:* =POST=

	*Body:* ={setting, name, kind, role, tier, seed, save}=. =save= (a file in the
	org directories) appends the stat block there as a heading tagged
	=:adversary:=.

	*Response:* ={ok, seed, adversary, text, org}=.
	EDOC */
func PostTtrpgCosmereAdversary(w http.ResponseWriter, r *http.Request) {
	AccessControl(&w)
	var req struct {
		Setting string `json:"setting"`
		Name    string `json:"name"`
		Kind    string `json:"kind"`
		Role    string `json:"role"`
		Tier    int    `json:"tier"`
		Seed    int64  `json:"seed"`
		Save    string `json:"save"`
	}
	if !dndBody(w, r, &req) {
		return
	}
	if st := ttrpg.SettingOf(req.Setting); st != "" {
		req.Setting = st
	} else {
		req.Setting = cosmere.Stormlight
	}
	if req.Seed == 0 {
		req.Seed = time.Now().UnixNano() & 0x1fffffffffffff
	}
	rng := rand.New(rand.NewSource(req.Seed))
	name := req.Name
	if name == "" {
		name = cosmere.RandomName(rng, req.Setting, "") + ", " + cosKindWord(req.Kind)
	}
	a := cosmere.MakeAdversary(rng, req.Setting, name, req.Kind, req.Role, max(req.Tier, 1))
	org := cosmere.AdversaryOrg(a)
	if req.Save != "" {
		fname := req.Save
		if f := GetDb().GetFile(fname); f != nil && f.Filename != "" {
			fname = f.Filename
		}
		// A relative name is under the first org directory, not the server's
		// working directory.
		abs, ok := insideOrgDirs(fname)
		if !ok {
			dndError(w, http.StatusBadRequest, "%s is outside the org directories", req.Save)
			return
		}
		fname = abs
		lines, err := readFileLines(fname)
		if err != nil && !os.IsNotExist(err) {
			dndError(w, http.StatusBadRequest, "%s", err)
			return
		}
		if len(lines) > 0 && lines[len(lines)-1] == "" {
			lines = lines[:len(lines)-1]
		}
		if len(lines) == 0 {
			lines = []string{"#+TITLE: Adversaries", "#+RULESET: " + req.Setting, ""}
		}
		lines = append(lines, strings.Split(strings.TrimRight(org, "\n"), "\n")...)
		if err := os.MkdirAll(filepath.Dir(fname), 0755); err != nil {
			dndError(w, http.StatusInternalServerError, "%s", err)
			return
		}
		if err := writeLines(fname, append(lines, "")); err != nil {
			dndError(w, http.StatusInternalServerError, "could not write %s: %s", fname, err)
			return
		}
	}
	dndJson(w, map[string]interface{}{"ok": true, "seed": req.Seed, "adversary": a, "text": cosmere.AdversaryText(a, false), "org": org})
}

func cosKindWord(k string) string {
	switch strings.ToLower(k) {
	case "brute":
		return "brute"
	case "skirmisher":
		return "skirmisher"
	case "marksman":
		return "marksman"
	case "schemer":
		return "schemer"
	case "invested":
		return "Invested"
	}
	return "soldier"
}
