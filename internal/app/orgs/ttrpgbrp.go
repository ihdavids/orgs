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
	"github.com/ihdavids/orgs/internal/common/brp"
	"github.com/ihdavids/orgs/internal/common/daggerheart"
	"github.com/ihdavids/orgs/internal/common/dnd"
	"github.com/ihdavids/orgs/internal/common/ttrpg"
)

// Basic Roleplaying on the server, registered through ttrpggames.go: the
// builder and the experience rolls through the D&D builder's endpoints, the
// sheet through /ttrpg/sheet[/state], the rest under /ttrpg/brp/. Every
// package-level name here starts with brp.

func init() {
	registerGame(ttrpg.BRP, gameHooks{
		Start: brpStart, Answer: brpAnswer, Save: brpSave, LevelUp: brpLevelUp,
		Sheet: brpSheet, State: brpState, Routes: brpRoutes,
	})
	addSheetReader(ttrpg.BRP, func(file, data string) (sheetSummary, bool) {
		if !strings.Contains(data, ":BRP_CHARS:") {
			return sheetSummary{}, false
		}
		c, err := brp.Parse(strings.Split(data, "\n"))
		if err != nil {
			return sheetSummary{}, false
		}
		return brpSummary(brp.Compute(c, brpRules())), true
	})
}

var brpPaths struct {
	sync.Mutex
	key string
}

// brpRules is the BRP data with ~/.orgs/brp on top, when there is one.
func brpRules() *brp.Rules {
	dirs := []string{}
	if home, err := os.UserHomeDir(); err == nil {
		if st, err := os.Stat(filepath.Join(home, ".orgs", "brp")); err == nil && st.IsDir() {
			dirs = append(dirs, filepath.Join(home, ".orgs", "brp"))
		}
	}
	key := strings.Join(dirs, "\x00")
	brpPaths.Lock()
	if key != brpPaths.key {
		brpPaths.key = key
		brp.SetPaths(dirs)
	}
	brpPaths.Unlock()
	return brp.Load()
}

func brpSummary(s *brp.Sheet) sheetSummary {
	stats := map[string]int{"pp": s.PP.Current, "ppMax": s.PP.Max, "armor": s.ArmorPoints, "majorWound": s.MajorWoundAt,
		"damage": s.Character.Damage, "move": s.Move}
	for _, ch := range s.Chars {
		stats[ch.Id] = ch.Value
	}
	for _, sk := range s.Skills {
		if sk.Id == "dodge" {
			stats["dodge"] = sk.Value
		}
		if sk.Id == "spot" {
			stats["spot"] = sk.Value
		}
	}
	// The best weapon, for the tracker's weighing (average damage × 10:
	// stats are whole numbers).
	hero := brp.HeroOf(s)
	stats["bestChance"], stats["bestDamage10"] = hero.Chance, int(hero.Damage*10+0.5)
	// No levels in BRP: Level stays 0. DEX is the order fights go in.
	return sheetSummary{
		Game: ttrpg.BRP, Name: s.Name, Player: s.Character.Player, Ancestry: s.Character.Culture, Class: s.ProfessionName,
		HP: s.HP.Max, HPCurrent: s.HP.Current, Defense: s.ArmorPoints, Init: s.DexRank, Passive: stats["spot"],
		Health: daggerheart.HealthWord(s.HP.Max-s.HP.Current, s.HP.Max), Stats: stats,
	}
}

// ---- builder sessions -------------------------------------------------------

type brpSession struct {
	id, owner string
	req       brp.BuildRequest
	answers   brp.Answers
	order     []string
	filename  string
	touched   time.Time
}

var brpSessions = struct {
	sync.Mutex
	m map[string]*brpSession
}{m: map[string]*brpSession{}}

func brpSessionGet(id, owner string) *brpSession {
	brpSessions.Lock()
	defer brpSessions.Unlock()
	for k, s := range brpSessions.m {
		if time.Since(s.touched) > 6*time.Hour {
			delete(brpSessions.m, k)
		}
	}
	s := brpSessions.m[id]
	if s == nil || (s.owner != "" && owner != "" && s.owner != owner) {
		return nil
	}
	s.touched = time.Now()
	return s
}

func (s *brpSession) prompt() dnd.Prompt {
	r := brpRules()
	f := brp.Build(r, s.req, s.answers)
	all := brp.Answers{}
	for k, v := range s.answers {
		all[k] = v
	}
	quick := s.req
	quick.Random = true
	full := brp.Build(r, quick, all)
	var p dnd.Prompt
	if f.Next != nil {
		p = *f.Next
	}
	p.Session, p.Game = s.id, ttrpg.BRP
	p.Progress = dnd.Progress{Step: len(s.order) + 1, Total: len(full.Asked), Completed: append([]string{}, s.order...)}
	sheet := brp.Compute(f.Character, r)
	parts := []string{}
	for _, x := range []string{f.Character.Name, f.Character.Concept, sheet.ProfessionName} {
		if strings.TrimSpace(x) != "" {
			parts = append(parts, x)
		}
	}
	p.Summary = strings.Join(parts, " · ")
	if f.Done {
		f.Character.Player = s.req.Player
		p.Kind, p.Done, p.Step = "done", true, "done"
		p.Title = f.Character.Name
		p.Question = "Your character is ready."
		p.Org = brp.Org(f.Character, r)
		p.SheetText = brp.Terminal(sheet, false)
		p.GameSheet = sheet
		p.Filename = s.filename
		if p.Filename == "" {
			p.Filename = "characters/" + dnd.Slugify(f.Character.Name) + ".org"
		}
	}
	return p
}

func brpStart(w http.ResponseWriter, r *http.Request, req *dnd.NewSessionRequest) {
	s := &brpSession{id: uuid.New().String(), owner: GetUsername(r), answers: brp.Answers{},
		filename: req.Filename, touched: time.Now(),
		req: brp.BuildRequest{Name: req.Name, Player: req.Player, Random: req.Random, Seed: time.Now().UnixNano() & 0xffffff}}
	if s.req.Player == "" {
		s.req.Player = GetUsername(r)
	}
	brpSessions.Lock()
	brpSessions.m[s.id] = s
	brpSessions.Unlock()
	dndJson(w, s.prompt())
}

func brpAnswer(w http.ResponseWriter, r *http.Request, ans *dnd.Answer) bool {
	s := brpSessionGet(ans.Session, GetUsername(r))
	if s == nil {
		return false
	}
	answerStep(s.answers, &s.order, ans)
	p := s.prompt()
	if p.Error != "" && p.Step == ans.Step && len(s.order) > 0 && s.order[len(s.order)-1] == ans.Step {
		s.order = s.order[:len(s.order)-1]
		delete(s.answers, ans.Step)
		w.WriteHeader(http.StatusBadRequest)
	}
	dndJson(w, p)
	return true
}

func brpSave(w http.ResponseWriter, r *http.Request, req *dnd.SaveRequest) bool {
	s := brpSessionGet(req.Session, GetUsername(r))
	if s == nil {
		return false
	}
	rules := brpRules()
	f := brp.Build(rules, s.req, s.answers)
	if !f.Done {
		dndError(w, http.StatusBadRequest, "the character is not finished: %s is still to answer", f.Next.Title)
		return true
	}
	f.Character.Player = s.req.Player
	name := req.Filename
	if name == "" {
		name = s.filename
	}
	fname, err := dndResolveFilename(name, f.Character.Name)
	if err != nil {
		dndError(w, http.StatusBadRequest, "%s", err)
		return true
	}
	abs, ok := insideOrgDirs(fname)
	if !ok {
		dndError(w, http.StatusBadRequest, "%s is outside the org directories", fname)
		return true
	}
	fname = abs
	if _, err := os.Stat(fname); err == nil && !req.Overwrite {
		dndError(w, http.StatusConflict, "%s already exists, pass overwrite to replace it", fname)
		return true
	}
	org := brp.Org(f.Character, rules)
	if err := os.MkdirAll(filepath.Dir(fname), 0755); err != nil {
		dndError(w, http.StatusInternalServerError, "could not create directory: %s", err)
		return true
	}
	if err := os.WriteFile(fname, []byte(org), 0644); err != nil {
		dndError(w, http.StatusInternalServerError, "could not write %s: %s", fname, err)
		return true
	}
	GetDb().ReloadFile(fname)
	forgetCampaigns()
	brpSessions.Lock()
	delete(brpSessions.m, s.id)
	brpSessions.Unlock()
	dndJson(w, dnd.SaveResponse{Ok: true, Filename: fname, Org: org, Msg: "wrote " + fname})
	return true
}

// brpLevelUp answers /dnd/levelup for a BRP sheet: the experience rolls for
// the ticked skills, in the D&D plan's shape. Level stays the number of
// experience checks made.
func brpLevelUp(w http.ResponseWriter, req *dndLevelUpRequest, fname string) {
	lines, err := readFileLines(fname)
	if err != nil {
		dndError(w, http.StatusNotFound, "%s", err)
		return
	}
	c, err := brp.Parse(lines)
	if err != nil {
		dndError(w, http.StatusBadRequest, "%s", err)
		return
	}
	if len(c.Checks) == 0 {
		dndError(w, http.StatusBadRequest, "%s has no skills ticked: tick a skill on the sheet when it succeeds in play", c.Name)
		return
	}
	ans := brp.Answers{}
	for k, v := range req.Answers {
		ans[k] = dnd.Answer{Values: v}
	}
	seed := req.Seed
	if seed == 0 {
		seed = time.Now().UnixNano() & 0xffffff
	}
	rules := brpRules()
	from := c.Sessions
	f := brp.LevelUp(rules, c, ans, false, seed)
	prof := brp.Compute(c, rules).ProfessionName
	plan := dnd.LevelUpPlan{Character: c.Name, Class: c.Profession, ClassName: prof, FromLevel: from, ToLevel: from + 1,
		Next: f.Next, Asked: f.Asked, Done: f.Done, Gained: f.Gained, Seed: seed}
	if plan.Next != nil {
		plan.Next.Game = ttrpg.BRP
	}
	if !f.Done || !req.Commit {
		dndJson(w, plan)
		return
	}
	if err := writeLines(fname, brp.Refresh(lines, f.Character, rules)); err != nil {
		dndError(w, http.StatusInternalServerError, "could not write %s: %s", fname, err)
		return
	}
	forgetCampaigns()
	dndJson(w, plan)
}

// ---- the sheet -----------------------------------------------------------------

func brpFile(name string) (string, []string, *brp.Character, error) {
	fname := name
	if f := GetDb().GetFile(name); f != nil && f.Filename != "" {
		fname = f.Filename
	}
	abs, ok := insideOrgDirs(fname)
	if !ok {
		return "", nil, nil, fmt.Errorf("%s is not in the org directories", name)
	}
	lines, err := readFileLines(abs)
	if err != nil {
		return "", nil, nil, err
	}
	c, err := brp.Parse(lines)
	return abs, lines, c, err
}

func brpSheet(w http.ResponseWriter, name string) {
	_, _, c, err := brpFile(name)
	if err != nil {
		dndError(w, http.StatusBadRequest, "%s", err)
		return
	}
	s := brp.Compute(c, brpRules())
	camp, _ := campaignOf(name)
	dndJson(w, map[string]interface{}{"ok": true, "game": ttrpg.BRP, "sheet": s, "summary": brpSummary(s), "campaign": camp,
		"notice": brp.Notice})
}

// brpState answers /ttrpg/sheet/state for a BRP character. Rest is one of
// brp.RestKinds or "hurt" (Args: damage, armor, wound); a session's
// experience rolls take Args how ("d6" or "3").
func brpState(w http.ResponseWriter, req *ttrpgStateRequest) {
	fname, lines, c, err := brpFile(req.File)
	if err != nil {
		dndError(w, http.StatusBadRequest, "%s", err)
		return
	}
	rules := brpRules()
	out := map[string]string{}
	msg := ""
	if req.Rest != "" {
		seed := req.Seed
		if seed == 0 {
			seed = time.Now().UnixNano()
		}
		if req.Rest == "hurt" {
			dmg, _ := strconv.Atoi(req.Args["damage"])
			armor := brp.Compute(c, rules).ArmorPoints
			if a, ok := req.Args["armor"]; ok {
				armor, _ = strconv.Atoi(a)
			}
			msg = brp.Hurt(c, rules, dmg, armor, req.Args["wound"])
		} else {
			res, err := brp.TakeRest(c, rules, req.Rest, seed, req.Args["how"])
			if err != nil {
				dndError(w, http.StatusBadRequest, "%s", err)
				return
			}
			msg = strings.Join(res, " ")
		}
		out = brp.PlayState(c)
	}
	for k, v := range req.Set {
		k = strings.TrimPrefix(strings.ToUpper(k), "BRP_")
		if !brp.StateKeys[k] {
			dndError(w, http.StatusBadRequest, "%s is not something play changes", k)
			return
		}
		out[k] = strings.ReplaceAll(v, "\n", " ")
	}
	if len(out) == 0 {
		dndError(w, http.StatusBadRequest, "nothing to set")
		return
	}
	next, err := brp.SetProps(lines, out)
	if err != nil {
		dndError(w, http.StatusBadRequest, "%s", err)
		return
	}
	if err := writeLines(fname, next); err != nil {
		dndError(w, http.StatusInternalServerError, "could not write %s: %s", fname, err)
		return
	}
	c, _ = brp.Parse(next)
	dndJson(w, map[string]interface{}{"ok": true, "msg": msg, "sheet": brp.Compute(c, rules)})
}

// ---- rules to browse, creatures, encounters ------------------------------------

func brpRoutes(api *mux.Router) {
	api.HandleFunc("/ttrpg/brp/encounter", PostTtrpgBrpEncounter).Methods("POST")
	api.HandleFunc("/ttrpg/brp/creature", PostTtrpgBrpCreature).Methods("POST")
	api.HandleFunc("/ttrpg/brp/{kind}", RequestTtrpgBrp).Methods("GET")
}

/* SDOC: API
* GET /ttrpg/brp/{kind} — Basic Roleplaying's Rules
	Basic Roleplaying's data: =skills= (with their base chances), =professions=,
	=weapons=, =armor=, =creatures= (ready stat blocks), =kinds= (what the creature
	generator makes), =characteristics=, =rests=, =levels= (how a d100 roll is read
	against a chance, worked out for =chance=).

	All of it is our own list and wording: the engine's rules text is under the ORC
	License but was not to hand, so only facts are used. Extra yaml in =~/.orgs/brp=
	(=skills.yaml=, =professions.yaml=, =weapons.yaml=, =armor.yaml=,
	=creatures.yaml=, or one of those names with a suffix) is added, an id already
	known replacing ours.

	*Method:* =GET=

	*Parameters:* =q= (words that must all appear), =id= (one record); weapons and
	armor: =era= (=ancient=, =modern=, =future=); creatures: =kind=, =tier=, =limit=;
	levels: =chance= (default 50).

	*Response:* ={ok, kind, items, notice}=.
	EDOC */
func RequestTtrpgBrp(w http.ResponseWriter, r *http.Request) {
	AccessControl(&w)
	kind := mux.Vars(r)["kind"]
	q := r.URL.Query()
	rules := brpRules()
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
	id := q.Get("id")
	era := q.Get("era")
	inEra := func(e string) bool { return era == "" || e == "any" || e == era }
	var items interface{}
	switch kind {
	case "skills":
		items = filterList(rules.Skills, func(x *brp.Skill) bool { return (id == "" || x.Id == id) && keep(x.Name+" "+x.Summary+" "+x.Group) })
	case "professions":
		items = filterList(rules.Professions, func(x *brp.Profession) bool { return (id == "" || x.Id == id) && keep(x.Name+" "+x.Summary) })
	case "weapons":
		items = filterList(rules.Weapons, func(x *brp.Weapon) bool { return (id == "" || x.Id == id) && inEra(x.Era) && keep(x.Name+" "+x.Skill) })
	case "armor":
		items = filterList(rules.Armor, func(x *brp.Armor) bool { return (id == "" || x.Id == id) && inEra(x.Era) && keep(x.Name) })
	case "creatures":
		tier, _ := strconv.Atoi(q.Get("tier"))
		limit, _ := strconv.Atoi(q.Get("limit"))
		found := rules.FindCreatures(q.Get("q"), q.Get("kind"), tier, limit)
		if id != "" {
			found = nil
			if c := rules.Creature(id); c != nil {
				found = []*brp.Creature{c}
			}
		}
		items = found
	case "kinds":
		items = brp.CreatureKindNames()
	case "characteristics":
		list := []map[string]string{}
		for _, k := range brp.Chars {
			list = append(list, map[string]string{"id": k, "name": brp.CharNames[k], "roll": brp.CharRolls[k]})
		}
		items = list
	case "rests":
		items = brp.RestKinds
	case "levels":
		chance := 50
		if c, err := strconv.Atoi(q.Get("chance")); err == nil {
			chance = c
		}
		crit, special, success, fumble := brp.Thresholds(chance)
		items = []map[string]int{{"chance": chance, "critical": crit, "special": special, "success": success, "fumble": fumble}}
	default:
		dndError(w, http.StatusNotFound, "Basic Roleplaying has no %q", kind)
		return
	}
	dndJson(w, map[string]interface{}{"ok": true, "kind": kind, "items": items, "notice": brp.Notice})
}

// brpEncounterFoe is a foe in an encounter: a ready creature by id, or its
// numbers.
type brpEncounterFoe struct {
	Id     string  `json:"id"`
	Name   string  `json:"name"`
	Count  int     `json:"count"`
	HP     int     `json:"hp"`
	Armor  int     `json:"armor"`
	Chance int     `json:"chance"`
	Damage float64 `json:"damage"`
}

/* SDOC: API
* POST /ttrpg/brp/encounter — Weigh a Basic Roleplaying Fight
	How hard a fight is. Basic Roleplaying has no encounter budget, so this weighing
	is ours: a fighter is worth (hit points + 2 × armor) / 13 × (best chance / 50) ×
	(its average damage / 5.5), a fresh hero being 1. Against the party's worth a fight
	is =easy= under 0.5, =fair= to 1, =hard= to 1.6, then =deadly=.

	*Method:* =POST=

	*Body:* ={party: [{name, hp, armor, chance, damage}], foes: [{id, name, count, hp, armor, chance, damage}]}=.
	With =map= or =campaign= instead of =party=, the party is the campaign's BRP
	characters, as they stand (their current hit points, best weapon). A foe with an
	=id= takes its numbers from the ready creatures.

	*Response:* ={ok, rating: {threat, party, ratio, difficulty, lines, warnings}}=.
	EDOC */
func PostTtrpgBrpEncounter(w http.ResponseWriter, r *http.Request) {
	AccessControl(&w)
	var req struct {
		Party    []brp.Fighter     `json:"party"`
		Map      string            `json:"map"`
		Campaign string            `json:"campaign"`
		Foes     []brpEncounterFoe `json:"foes"`
	}
	if !dndBody(w, r, &req) {
		return
	}
	rules := brpRules()
	if len(req.Party) == 0 {
		req.Party = brpParty(rules, req.Map, req.Campaign)
	}
	foes := []brp.Fighter{}
	for _, f := range req.Foes {
		if c := rules.Creature(f.Id); c != nil {
			x := brp.FighterOf(c, f.Count)
			if f.Name != "" {
				x.Name = f.Name
			}
			foes = append(foes, x)
			continue
		}
		foes = append(foes, brp.Fighter{Name: f.Name, HP: f.HP, Armor: f.Armor, Chance: f.Chance, Damage: f.Damage, Count: f.Count})
	}
	dndJson(w, map[string]interface{}{"ok": true, "rating": brp.Rate(req.Party, foes)})
}

// brpParty is a campaign's BRP characters as fighters.
func brpParty(rules *brp.Rules, mapFile, campFile string) []brp.Fighter {
	camp := campFile
	if camp == "" && mapFile != "" {
		if ref, ok := campaignOf(mapFile); ok {
			camp = ref.File
		}
	}
	c, ok := campaignNamed(camp)
	if !ok {
		return nil
	}
	out := []brp.Fighter{}
	for _, m := range c.Party {
		if m.Missing || m.File == "" {
			continue
		}
		lines, err := readFileLines(m.File)
		if err != nil {
			continue
		}
		ch, err := brp.Parse(lines)
		if err != nil {
			continue
		}
		out = append(out, brp.HeroOf(brp.Compute(ch, rules)))
	}
	return out
}

/* SDOC: API
* POST /ttrpg/brp/creature — Make a Basic Roleplaying Creature
	A stat block of our own design for a kind (=beast=, =bandit=, =soldier=, =brute=,
	=cultist=, =monster=) and a tier (1 ordinary, 2 tough, 3 deadly, 4 legendary):
	characteristics around the kind's middle, more for each tier, attack chances 15
	more a tier. With no name, an invented one.

	*Method:* =POST=

	*Body:* ={name, kind, tier, seed, save}=. =save= (a file in the org directories;
	a relative name is under the first one) appends the stat block there as a heading
	tagged =:creature:=.

	*Response:* ={ok, seed, creature, text, org, saved}=.
	EDOC */
func PostTtrpgBrpCreature(w http.ResponseWriter, r *http.Request) {
	AccessControl(&w)
	var req struct {
		Name string `json:"name"`
		Kind string `json:"kind"`
		Tier int    `json:"tier"`
		Seed int64  `json:"seed"`
		Save string `json:"save"`
	}
	if !dndBody(w, r, &req) {
		return
	}
	if req.Seed == 0 {
		req.Seed = time.Now().UnixNano() & 0x1fffffffffffff
	}
	rng := rand.New(rand.NewSource(req.Seed))
	name := req.Name
	if name == "" {
		name = brp.CreatureName(rng, req.Kind)
	}
	c := brp.MakeCreature(rng, name, req.Kind, max(req.Tier, 1))
	org := brp.CreatureOrg(c)
	saved := ""
	if req.Save != "" {
		fname := req.Save
		if f := GetDb().GetFile(fname); f != nil && f.Filename != "" {
			fname = f.Filename
		}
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
			lines = []string{"#+TITLE: Creatures", "#+RULESET: brp", ""}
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
		saved = fname
	}
	dndJson(w, map[string]interface{}{"ok": true, "seed": req.Seed, "creature": c, "text": brp.CreatureText(c, false), "org": org, "saved": saved})
}
