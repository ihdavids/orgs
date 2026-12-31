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
	"github.com/ihdavids/orgs/internal/common/bitd"
	"github.com/ihdavids/orgs/internal/common/daggerheart"
	"github.com/ihdavids/orgs/internal/common/dnd"
	"github.com/ihdavids/orgs/internal/common/ttrpg"
)

// Blades in the Dark on the server. A scoundrel and a crew are each an org
// file (#+RULESET: bitd); a character's drawer is marked :BITD_PLAYBOOK:, a
// crew's :BITD_CREW:. Built through the shared builder endpoints and
// registered in ttrpggames.go's table, not by name in each handler.

func init() {
	addSheetReader(ttrpg.Blades, func(file, data string) (sheetSummary, bool) {
		lines := strings.Split(data, "\n")
		r := bitd.Load()
		if strings.Contains(data, ":BITD_PLAYBOOK:") {
			c, err := bitd.Parse(lines)
			if err != nil {
				return sheetSummary{}, false
			}
			return bitdSummary(bitd.Compute(c, r)), true
		}
		if strings.Contains(data, ":BITD_CREW:") {
			c, err := bitd.ParseCrew(lines)
			if err != nil {
				return sheetSummary{}, false
			}
			return bitdCrewSummary(bitd.ComputeCrew(c, r)), true
		}
		return sheetSummary{}, false
	})
	registerGame(ttrpg.Blades, gameHooks{
		Start:   bitdStart,
		Answer:  bitdAnswer,
		Save:    bitdSave,
		LevelUp: bitdLevelUp,
		Sheet:   bitdSheet,
		State:   bitdState,
		Routes: func(api *mux.Router) {
			api.HandleFunc("/ttrpg/bitd/roll", PostTtrpgBitdRoll).Methods("POST")
			api.HandleFunc("/ttrpg/bitd/npc", PostTtrpgBitdNpc).Methods("POST")
			api.HandleFunc("/ttrpg/bitd/{kind}", RequestTtrpgBitd).Methods("GET")
		},
	})
}

// bitdSummary is a scoundrel as the party and the tracker see it: stress
// stands where hit points do (nine boxes, counting up), the attributes and
// the worst harm in the stats.
func bitdSummary(s *bitd.Sheet) sheetSummary {
	stats := map[string]int{"stress": s.Stress, "stressMax": s.StressMax, "trauma": len(s.Trauma), "harm": s.Worst,
		"healing": s.Healing, "coin": s.Coin, "stash": s.Stash, "load": s.Load}
	for _, a := range s.Attributes {
		stats[a.Id] = a.Rating
		for _, ac := range a.Actions {
			stats[ac.Id] = ac.Dots
		}
	}
	return sheetSummary{Game: ttrpg.Blades, Name: s.Name, Player: s.Character.Player, Level: s.Advances,
		Ancestry: s.Heritage, Class: s.PlaybookName, Background: s.Background,
		HP: s.StressMax, HPCurrent: s.StressMax - s.Stress,
		Health: daggerheart.HealthWord(s.Stress, s.StressMax), Init: bitd.AttributeRating(s.Character.Actions, "insight"),
		Stats: stats}
}

// bitdCrewSummary is a crew in the characters list, so a client can tell it
// apart (stats.crew is 1) and open its sheet.
func bitdCrewSummary(s *bitd.CrewSheet) sheetSummary {
	return sheetSummary{Game: ttrpg.Blades, Name: s.Name, Level: s.Tier, Class: "Crew: " + s.KindName,
		Ancestry: s.Crew.Reputation, Stats: map[string]int{"crew": 1, "tier": s.Tier, "heat": s.Heat, "wanted": s.Wanted,
			"rep": s.Rep, "coin": s.Coin, "xp": s.Xp}}
}

// ---- builder sessions ----------------------------------------------------------

type bitdSession struct {
	id, owner string
	req       bitd.BuildRequest
	answers   bitd.Answers
	order     []string
	filename  string
	touched   time.Time
}

var bitdSessions = struct {
	sync.Mutex
	m map[string]*bitdSession
}{m: map[string]*bitdSession{}}

func bitdSessionGet(id, owner string) *bitdSession {
	bitdSessions.Lock()
	defer bitdSessions.Unlock()
	for k, s := range bitdSessions.m {
		if time.Since(s.touched) > 6*time.Hour {
			delete(bitdSessions.m, k)
		}
	}
	s := bitdSessions.m[id]
	if s == nil || (s.owner != "" && owner != "" && s.owner != owner) {
		return nil
	}
	s.touched = time.Now()
	return s
}

func (s *bitdSession) prompt() dnd.Prompt {
	r := bitd.Load()
	f := bitd.Build(r, s.req, s.answers)
	all := bitd.Answers{}
	for k, v := range s.answers {
		all[k] = v
	}
	quick := s.req
	quick.Random = true
	full := bitd.Build(r, quick, all)
	var p dnd.Prompt
	if f.Next != nil {
		p = *f.Next
	}
	p.Session, p.Game = s.id, ttrpg.Blades
	p.Progress = dnd.Progress{Step: len(s.order) + 1, Total: len(full.Asked), Completed: append([]string{}, s.order...)}
	switch {
	case f.Character != nil:
		sh := bitd.Compute(f.Character, r)
		p.Summary = strings.Join(nonEmptyStrings(f.Character.Name, sh.PlaybookName, sh.Heritage, sh.Background), " · ")
		if f.Done {
			f.Character.Player = s.req.Player
			p.Org = bitd.Org(f.Character, r)
			p.SheetText = bitd.Terminal(sh, false)
			p.GameSheet = map[string]interface{}{"kind": "character", "sheet": sh}
			p.Title = f.Character.Name
			p.Filename = s.filename
			if p.Filename == "" {
				p.Filename = "characters/" + dnd.Slugify(f.Character.Name) + ".org"
			}
		}
	case f.Crew != nil:
		sh := bitd.ComputeCrew(f.Crew, r)
		p.Summary = strings.Join(nonEmptyStrings(f.Crew.Name, sh.KindName, f.Crew.Reputation), " · ")
		if f.Done {
			p.Org = bitd.CrewOrg(f.Crew, r)
			p.SheetText = bitd.CrewTerminal(sh, false)
			p.GameSheet = map[string]interface{}{"kind": "crew", "sheet": sh}
			p.Title = f.Crew.Name
			p.Filename = s.filename
			if p.Filename == "" {
				p.Filename = "crews/" + dnd.Slugify(f.Crew.Name) + ".org"
			}
		}
	}
	if f.Done {
		p.Kind, p.Done, p.Step = "done", true, "done"
		p.Question = "Ready."
	}
	return p
}

func nonEmptyStrings(s ...string) []string {
	out := []string{}
	for _, x := range s {
		if strings.TrimSpace(x) != "" {
			out = append(out, x)
		}
	}
	return out
}

// bitdStart starts a build. The request's Setting may say "crew" or
// "character" (the command line's -setting) to skip the first question.
func bitdStart(w http.ResponseWriter, r *http.Request, req *dnd.NewSessionRequest) {
	kind := strings.ToLower(req.Setting)
	if kind != "crew" && kind != "character" {
		kind = ""
	}
	s := &bitdSession{id: uuid.New().String(), owner: GetUsername(r), answers: bitd.Answers{}, filename: req.Filename, touched: time.Now(),
		req: bitd.BuildRequest{Kind: kind, Name: req.Name, Player: req.Player, Random: req.Random, Seed: time.Now().UnixNano() & 0xffffff}}
	if s.req.Player == "" {
		s.req.Player = GetUsername(r)
	}
	bitdSessions.Lock()
	bitdSessions.m[s.id] = s
	bitdSessions.Unlock()
	dndJson(w, s.prompt())
}

func bitdAnswer(w http.ResponseWriter, r *http.Request, ans *dnd.Answer) bool {
	s := bitdSessionGet(ans.Session, GetUsername(r))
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

func bitdSave(w http.ResponseWriter, r *http.Request, req *dnd.SaveRequest) bool {
	s := bitdSessionGet(req.Session, GetUsername(r))
	if s == nil {
		return false
	}
	rules := bitd.Load()
	f := bitd.Build(rules, s.req, s.answers)
	if !f.Done {
		title := "the first question"
		if f.Next != nil {
			title = f.Next.Title
		}
		dndError(w, http.StatusBadRequest, "not finished: %s is still to answer", title)
		return true
	}
	name, org, dir := req.Filename, "", "characters/"
	who := ""
	if f.Character != nil {
		f.Character.Player = s.req.Player
		org, who = bitd.Org(f.Character, rules), f.Character.Name
	} else {
		org, who, dir = bitd.CrewOrg(f.Crew, rules), f.Crew.Name, "crews/"
	}
	if name == "" {
		name = s.filename
	}
	if name == "" {
		name = dir + dnd.Slugify(who) + ".org"
	}
	fname, err := dndResolveFilename(name, who)
	if err != nil {
		dndError(w, http.StatusBadRequest, "%s", err)
		return true
	}
	if _, ok := insideOrgDirs(fname); !ok {
		dndError(w, http.StatusBadRequest, "%s is outside the org directories", fname)
		return true
	}
	if _, err := os.Stat(fname); err == nil && !req.Overwrite {
		dndError(w, http.StatusConflict, "%s already exists, pass overwrite to replace it", fname)
		return true
	}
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
	bitdSessions.Lock()
	delete(bitdSessions.m, s.id)
	bitdSessions.Unlock()
	dndJson(w, dnd.SaveResponse{Ok: true, Filename: fname, Org: org, Msg: "wrote " + fname})
	return true
}

// ---- files -----------------------------------------------------------------------

func bitdFile(name string) (string, []string, error) {
	fname := name
	if f := GetDb().GetFile(name); f != nil && f.Filename != "" {
		fname = f.Filename
	}
	abs, ok := insideOrgDirs(fname)
	if !ok {
		return "", nil, fmt.Errorf("%s is not in the org directories", name)
	}
	lines, err := readFileLines(abs)
	return abs, lines, err
}

// bitdCrewOf is the crew file a character names (or "" when none reads).
func bitdCrewOf(c *bitd.Character, from string) (string, *bitd.Crew) {
	if c.Crew == "" {
		return "", nil
	}
	name := c.Crew
	if !filepath.IsAbs(name) {
		name = filepath.Join(filepath.Dir(from), name)
		if _, err := os.Stat(name); err != nil {
			name = c.Crew
		}
	}
	fname, lines, err := bitdFile(name)
	if err != nil {
		return "", nil
	}
	crew, err := bitd.ParseCrew(lines)
	if err != nil {
		return "", nil
	}
	return fname, crew
}

// bitdMembers are a crew's scoundrels: its MEMBERS, and any character file
// whose CREW_FILE names it.
func bitdMembers(crewFile string, crew *bitd.Crew) []map[string]interface{} {
	r := bitd.Load()
	out := []map[string]interface{}{}
	seen := map[string]bool{}
	add := func(fname string) {
		if seen[fname] {
			return
		}
		data, err := os.ReadFile(fname)
		if err != nil || !strings.Contains(string(data), ":BITD_PLAYBOOK:") {
			return
		}
		c, err := bitd.Parse(strings.Split(string(data), "\n"))
		if err != nil {
			return
		}
		seen[fname] = true
		s := bitd.Compute(c, r)
		out = append(out, map[string]interface{}{"file": fname, "name": s.Name, "alias": c.Alias, "playbook": s.PlaybookName,
			"stress": s.Stress, "stressMax": s.StressMax, "trauma": len(s.Trauma), "harm": s.Worst, "harmText": bitd.HarmText(c.Harm)})
	}
	for _, m := range crew.Members {
		p := m
		if !filepath.IsAbs(p) {
			p = filepath.Join(filepath.Dir(crewFile), m)
		}
		if abs, ok := insideOrgDirs(p); ok {
			add(abs)
		}
	}
	for _, fname := range GetDb().GetFiles() {
		data, err := os.ReadFile(fname)
		if err != nil || !strings.Contains(string(data), ":BITD_CREW_FILE:") {
			continue
		}
		c, err := bitd.Parse(strings.Split(string(data), "\n"))
		if err != nil || c.Crew == "" {
			continue
		}
		if cf, _ := bitdCrewOf(c, fname); cf == crewFile {
			add(fname)
		}
	}
	return out
}

func bitdSheet(w http.ResponseWriter, name string) {
	fname, lines, err := bitdFile(name)
	if err != nil {
		dndError(w, http.StatusBadRequest, "%s", err)
		return
	}
	r := bitd.Load()
	camp, _ := campaignOf(fname)
	if bitd.IsCrew(lines) {
		c, err := bitd.ParseCrew(lines)
		if err != nil {
			dndError(w, http.StatusBadRequest, "%s", err)
			return
		}
		s := bitd.ComputeCrew(c, r)
		dndJson(w, map[string]interface{}{"ok": true, "game": ttrpg.Blades, "kind": "crew", "sheet": s, "summary": bitdCrewSummary(s),
			"members": bitdMembers(fname, c), "campaign": camp, "notice": bitd.Notice})
		return
	}
	c, err := bitd.Parse(lines)
	if err != nil {
		dndError(w, http.StatusBadRequest, "%s", err)
		return
	}
	s := bitd.Compute(c, r)
	resp := map[string]interface{}{"ok": true, "game": ttrpg.Blades, "kind": "character", "sheet": s, "summary": bitdSummary(s),
		"campaign": camp, "notice": bitd.Notice}
	if cf, crew := bitdCrewOf(c, fname); crew != nil {
		cs := bitd.ComputeCrew(crew, r)
		resp["crew"] = map[string]interface{}{"file": cf, "name": crew.Name, "tier": crew.Tier, "heat": crew.Heat, "wanted": crew.Wanted,
			"mastery": cs.Mastery, "stressBonus": cs.StressBonus, "traumaBonus": cs.TraumaBonus}
	}
	dndJson(w, resp)
}

// bitdState answers /ttrpg/sheet/state for a scoundrel or a crew: rest is a
// downtime kind (bitd.DowntimeKinds, bitd.CrewDowntimeKinds) with its words
// in args; set writes properties play changes.
func bitdState(w http.ResponseWriter, req *ttrpgStateRequest) {
	fname, lines, err := bitdFile(req.File)
	if err != nil {
		dndError(w, http.StatusBadRequest, "%s", err)
		return
	}
	r := bitd.Load()
	seed := req.Seed
	if seed == 0 {
		seed = time.Now().UnixNano()
	}
	crew := bitd.IsCrew(lines)
	out := map[string]string{}
	msg := []string{}
	keys := bitd.StateKeys
	if crew {
		keys = bitd.CrewStateKeys
	}
	if req.Rest != "" {
		if crew {
			c, err := bitd.ParseCrew(lines)
			if err == nil {
				msg, err = bitd.CrewDowntime(c, r, req.Rest, req.Args, seed)
			}
			if err != nil {
				dndError(w, http.StatusBadRequest, "%s", err)
				return
			}
			out = bitd.CrewPlayState(c)
		} else {
			c, err := bitd.Parse(lines)
			if err == nil {
				msg, err = bitd.Downtime(c, r, req.Rest, req.Args, seed)
			}
			if err != nil {
				dndError(w, http.StatusBadRequest, "%s", err)
				return
			}
			out = bitd.PlayState(c)
		}
	}
	for k, v := range req.Set {
		k = strings.TrimPrefix(strings.ToUpper(k), "BITD_")
		if !keys[k] {
			dndError(w, http.StatusBadRequest, "%s is not something play changes", k)
			return
		}
		out[k] = strings.ReplaceAll(v, "\n", " ")
	}
	if len(out) == 0 {
		dndError(w, http.StatusBadRequest, "nothing to set")
		return
	}
	var next []string
	if crew {
		next, err = bitd.SetCrewProps(lines, out)
	} else {
		next, err = bitd.SetProps(lines, out)
	}
	if err != nil {
		dndError(w, http.StatusBadRequest, "%s", err)
		return
	}
	if err := writeLines(fname, next); err != nil {
		dndError(w, http.StatusInternalServerError, "could not write %s: %s", fname, err)
		return
	}
	resp := map[string]interface{}{"ok": true, "msg": strings.Join(msg, " "), "lines": msg}
	if crew {
		c, _ := bitd.ParseCrew(next)
		resp["sheet"] = bitd.ComputeCrew(c, r)
	} else {
		c, _ := bitd.Parse(next)
		resp["sheet"] = bitd.Compute(c, r)
	}
	dndJson(w, resp)
}

// bitdLevelUp answers /dnd/levelup: a scoundrel spends a full xp track, a
// crew its crew xp (and every member's stash grows by Tier+2).
func bitdLevelUp(w http.ResponseWriter, req *dndLevelUpRequest, fname string) {
	lines, err := readFileLines(fname)
	if err != nil {
		dndError(w, http.StatusNotFound, "%s", err)
		return
	}
	r := bitd.Load()
	ans := bitd.Answers{}
	for k, v := range req.Answers {
		ans[k] = dnd.Answer{Values: v}
		if len(v) == 1 {
			ans[k] = dnd.Answer{Values: v, Text: v[0]}
		}
	}
	seed := req.Seed
	if seed == 0 {
		seed = time.Now().UnixNano() & 0xffffff
	}
	if bitd.IsCrew(lines) {
		c, err := bitd.ParseCrew(lines)
		if err != nil {
			dndError(w, http.StatusBadRequest, "%s", err)
			return
		}
		f, err := bitd.AdvanceCrew(r, c, ans, false, seed)
		if err != nil {
			dndError(w, http.StatusBadRequest, "%s", err)
			return
		}
		plan := dnd.LevelUpPlan{Character: c.Name, Class: "crew", ClassName: c.Kind, FromLevel: c.Tier, ToLevel: c.Tier,
			Next: f.Next, Asked: f.Asked, Done: f.Done, Gained: f.Gained, Seed: seed}
		if plan.Next != nil {
			plan.Next.Game = ttrpg.Blades
		}
		if !f.Done || !req.Commit {
			dndJson(w, plan)
			return
		}
		if err := writeLines(fname, bitd.RefreshCrew(lines, c, r)); err != nil {
			dndError(w, http.StatusInternalServerError, "could not write %s: %s", fname, err)
			return
		}
		for _, m := range bitdMembers(fname, c) {
			mf := m["file"].(string)
			ml, err := readFileLines(mf)
			if err != nil {
				continue
			}
			mc, err := bitd.Parse(ml)
			if err != nil {
				continue
			}
			if next, err := bitd.SetProps(ml, map[string]string{"STASH": strconv.Itoa(mc.Stash + c.Tier + 2)}); err == nil {
				writeLines(mf, next)
			}
		}
		forgetCampaigns()
		dndJson(w, plan)
		return
	}
	c, err := bitd.Parse(lines)
	if err != nil {
		dndError(w, http.StatusBadRequest, "%s", err)
		return
	}
	mastery := false
	if _, crew := bitdCrewOf(c, fname); crew != nil {
		mastery = bitd.ComputeCrew(crew, r).Mastery
	}
	f, err := bitd.Advance(r, c, ans, false, seed, mastery)
	if err != nil {
		dndError(w, http.StatusBadRequest, "%s", err)
		return
	}
	plan := dnd.LevelUpPlan{Character: c.Name, Class: c.Playbook, ClassName: c.Playbook, FromLevel: c.Advances, ToLevel: c.Advances + 1,
		Next: f.Next, Asked: f.Asked, Done: f.Done, Gained: f.Gained, Seed: seed}
	if f.Done {
		plan.FromLevel, plan.ToLevel = c.Advances-1, c.Advances
	}
	if plan.Next != nil {
		plan.Next.Game = ttrpg.Blades
	}
	if !f.Done || !req.Commit {
		dndJson(w, plan)
		return
	}
	if err := writeLines(fname, bitd.Refresh(lines, c, r)); err != nil {
		dndError(w, http.StatusInternalServerError, "could not write %s: %s", fname, err)
		return
	}
	forgetCampaigns()
	dndJson(w, plan)
}

// ---- rules to browse, rolls, people and threats ----------------------------------

/* SDOC: API
* GET /ttrpg/bitd/{kind} — Blades in the Dark's Rules
	Blades in the Dark's material to browse: =playbooks= (also =classes=),
	=abilities=, =crews=, =crewabilities=, =upgrades=, =claims=, =heritages=,
	=backgrounds=, =vices=, =traumas=, =reputations=, =gangs=, =edges=, =flaws=,
	=items=, =factions=, =districts=, =entanglements=, =harm= (the levels and
	their penalties), =plans= (the six plans and the detail each needs),
	=downtime= (what the sheet's downtime kinds do), =threats= (what the threat
	generator makes).

	The abilities, crew abilities, upgrades, claims, vices, traumas and
	entanglements are the System Reference Document's (CC-BY 3.0, One Seven
	Design). The playbooks, crew kinds, heritages, factions and districts are our
	own: the book's playbooks and its city are not in the SRD.

	*Method:* =GET=

	*Parameters:* =q= (words that must all appear), =id= (one record).

	*Response:* ={ok, kind, items, notice}=.
	EDOC */
func RequestTtrpgBitd(w http.ResponseWriter, r *http.Request) {
	AccessControl(&w)
	kind := mux.Vars(r)["kind"]
	q := r.URL.Query()
	rules := bitd.Load()
	words := strings.Fields(strings.ToLower(q.Get("q")))
	id := q.Get("id")
	keep := func(i, text string) bool {
		if id != "" && i != id {
			return false
		}
		text = strings.ToLower(text)
		for _, w := range words {
			if !strings.Contains(text, w) {
				return false
			}
		}
		return true
	}
	entries := func(l []bitd.Entry) []bitd.Entry {
		out := []bitd.Entry{}
		for _, e := range l {
			if keep(e.Id, e.Name+" "+e.Summary+" "+e.Text) {
				out = append(out, e)
			}
		}
		return out
	}
	var items interface{}
	switch kind {
	case "playbooks", "classes", "archetypes":
		items = filterList(rules.Archetypes, func(x *bitd.Archetype) bool { return keep(x.Id, x.Name+" "+x.Summary+" "+x.Xp) })
	case "abilities":
		items = filterList(rules.Abilities, func(x *bitd.Ability) bool { return keep(x.Id, x.Name+" "+x.Text) })
	case "crews", "crewkinds":
		items = filterList(rules.CrewKinds, func(x *bitd.CrewKind) bool { return keep(x.Id, x.Name+" "+x.Summary) })
	case "crewabilities":
		items = filterList(rules.CrewAbilities, func(x *bitd.Ability) bool { return keep(x.Id, x.Name+" "+x.Text) })
	case "upgrades":
		items = filterList(rules.Upgrades, func(x *bitd.Upgrade) bool { return keep(x.Id, x.Name+" "+x.Text) })
	case "claims":
		items = filterList(rules.Claims, func(x *bitd.Entry) bool { return keep(x.Id, x.Name+" "+x.Text) })
	case "heritages":
		items = entries(rules.Lists.Heritages)
	case "backgrounds":
		items = entries(rules.Lists.Backgrounds)
	case "vices":
		items = entries(rules.Lists.Vices)
	case "traumas":
		items = entries(rules.Lists.Traumas)
	case "gangs":
		items = entries(rules.Lists.Gangs)
	case "edges":
		items = entries(rules.Lists.Edges)
	case "flaws":
		items = entries(rules.Lists.Flaws)
	case "entanglements":
		items = entries(rules.Entanglements.Entries)
	case "reputations":
		items = rules.Lists.Reputations
	case "items":
		items = rules.Lists.Items
	case "factions":
		items = rules.Lists.Factions
	case "districts":
		items = rules.Lists.Districts
	case "harm":
		rows := []map[string]interface{}{}
		for lv := 1; lv <= 4; lv++ {
			rows = append(rows, map[string]interface{}{"level": lv, "penalty": bitd.HarmPenalty(lv), "slots": bitd.HarmSlots[lv]})
		}
		items = rows
	case "plans":
		rows := []map[string]string{}
		for _, p := range bitd.Plans {
			rows = append(rows, map[string]string{"id": p[0], "name": strings.ToUpper(p[0][:1]) + p[0][1:], "detail": p[1]})
		}
		items = rows
	case "downtime":
		items = map[string][]string{"character": bitd.DowntimeKinds, "crew": bitd.CrewDowntimeKinds}
	case "threats":
		items = bitd.ThreatKinds
	default:
		dndError(w, http.StatusNotFound, "Blades in the Dark has no %q", kind)
		return
	}
	dndJson(w, map[string]interface{}{"ok": true, "kind": kind, "items": items, "notice": bitd.Notice})
}

/* SDOC: API
* POST /ttrpg/bitd/roll — Roll Blades in the Dark's Dice
	Rolls and reads a d6 pool the way the game does: the highest die counts, two
	sixes are a critical, a rating of zero rolls two and keeps the lowest.

	- =action= :: =dice=, =position= (=controlled=, =risky=, =desperate=),
	  =effect= (=limited=, =standard=, =great=): what the result means there.
	- =resistance= :: =dice=: the stress it costs (6 minus the highest; a critical
	  clears 1).
	- =fortune= :: =dice=: how well the unknown goes.
	- =engagement= :: =advantages=, =disadvantages= (or =dice=): the position the
	  score starts in.
	- =entanglement= :: =heat=, =wanted=, or =crew= (a crew file) to read them
	  from: the wanted-level roll on the heat band's column.
	- =acquire= :: =tier= (or =crew=): the quality of the asset.

	*Method:* =POST=

	*Body:* ={kind, dice, position, effect, advantages, disadvantages, heat, wanted, tier, crew, seed}=.

	*Response:* ={ok, seed, roll: {kind, roll: {dice, zero, highest, result}, says, band, options}, cost, ticks}=.
	EDOC */
func PostTtrpgBitdRoll(w http.ResponseWriter, r *http.Request) {
	AccessControl(&w)
	var req struct {
		Kind          string `json:"kind"`
		Dice          *int   `json:"dice"`
		Position      string `json:"position"`
		Effect        string `json:"effect"`
		Advantages    int    `json:"advantages"`
		Disadvantages int    `json:"disadvantages"`
		Heat          int    `json:"heat"`
		Wanted        int    `json:"wanted"`
		Tier          int    `json:"tier"`
		Crew          string `json:"crew"`
		Seed          int64  `json:"seed"`
	}
	if !dndBody(w, r, &req) {
		return
	}
	if req.Seed == 0 {
		req.Seed = time.Now().UnixNano() & 0x1fffffffffffff
	}
	rules := bitd.Load()
	if req.Crew != "" {
		_, lines, err := bitdFile(req.Crew)
		if err != nil {
			dndError(w, http.StatusBadRequest, "%s", err)
			return
		}
		c, err := bitd.ParseCrew(lines)
		if err != nil {
			dndError(w, http.StatusBadRequest, "%s", err)
			return
		}
		req.Heat, req.Wanted, req.Tier = c.Heat, c.Wanted, c.Tier
	}
	dice := func(def int) int {
		if req.Dice != nil {
			return *req.Dice
		}
		return def
	}
	rng := rand.New(rand.NewSource(req.Seed))
	resp := map[string]interface{}{"ok": true, "seed": req.Seed}
	var g bitd.GMRoll
	switch req.Kind {
	case "action", "":
		pos := req.Position
		if pos == "" {
			pos = "risky"
		}
		eff := req.Effect
		if eff == "" {
			eff = "standard"
		}
		o := bitd.Roll(rng, dice(1))
		g = bitd.GMRoll{Kind: "action", Roll: o, Says: bitd.ActionText(pos, o.Result)}
		if o.Result == bitd.Crit {
			eff = bitd.ShiftEffect(eff, 1)
		}
		if o.Result != bitd.Bad {
			resp["ticks"] = bitd.EffectTicks(eff)
		}
		resp["effect"] = eff
		resp["xp"] = pos == "desperate"
	case "resistance", "resist":
		o := bitd.Roll(rng, dice(1))
		cost := bitd.ResistCost(o)
		says := fmt.Sprintf("Costs %d stress.", cost)
		if cost < 0 {
			says = "Critical: clear 1 stress."
		}
		g = bitd.GMRoll{Kind: "resistance", Roll: o, Says: says}
		resp["cost"] = cost
	case "fortune":
		g = bitd.Fortune(rng, dice(1))
	case "engagement":
		g = bitd.Engagement(rng, dice(bitd.EngagementDice(req.Advantages, req.Disadvantages)))
	case "entanglement":
		g = bitd.RollEntanglement(rng, rules, req.Heat, req.Wanted)
	case "acquire":
		o := bitd.Roll(rng, dice(req.Tier))
		g = bitd.GMRoll{Kind: "acquire", Roll: o, Says: fmt.Sprintf("Quality %d.", bitd.AcquireQuality(req.Tier, o.Result))}
	case "downtime":
		o := bitd.Roll(rng, dice(1))
		g = bitd.GMRoll{Kind: "downtime", Roll: o, Says: fmt.Sprintf("%d segments.", bitd.Ticks(o.Result))}
		resp["ticks"] = bitd.Ticks(o.Result)
	default:
		dndError(w, http.StatusBadRequest, "no roll called %q (action, resistance, fortune, engagement, entanglement, acquire, downtime)", req.Kind)
		return
	}
	resp["roll"] = g
	dndJson(w, resp)
}

/* SDOC: API
* POST /ttrpg/bitd/npc — Blades in the Dark People, Threats and Scores
	Rolls a person of the city (=npc=, with an optional =role=), opposition
	(=threat=: a =gang=, =expert=, =beast=, =spirit= or =watch= at a =tier=), or the
	bones of a score (=seed=, with a crew kind as =crew= for its operations).
	Every name, faction and district is our own.

	*Method:* =POST=

	*Body:* ={kind, role, threat, tier, crew, seed, save}=. =save= (a file in the org
	directories) appends a person or threat there as a heading tagged =:npc:= or
	=:threat:=, a seed as a heading tagged =:score:=.

	*Response:* ={ok, seed, npc|threat|score, text, org}=.
	EDOC */
func PostTtrpgBitdNpc(w http.ResponseWriter, r *http.Request) {
	AccessControl(&w)
	var req struct {
		Kind   string `json:"kind"`
		Role   string `json:"role"`
		Threat string `json:"threat"`
		Tier   int    `json:"tier"`
		Crew   string `json:"crew"`
		Seed   int64  `json:"seed"`
		Save   string `json:"save"`
	}
	if !dndBody(w, r, &req) {
		return
	}
	if req.Seed == 0 {
		req.Seed = time.Now().UnixNano() & 0x1fffffffffffff
	}
	rng := rand.New(rand.NewSource(req.Seed))
	rules := bitd.Load()
	resp := map[string]interface{}{"ok": true, "seed": req.Seed}
	org, title := "", "People"
	switch req.Kind {
	case "npc", "person", "":
		n := bitd.MakeNPC(rng, rules, req.Role)
		resp["npc"], resp["text"] = n, bitd.NPCText(n)
		org = bitd.NPCOrg(n)
	case "threat":
		t := bitd.MakeThreat(rng, rules, req.Threat, req.Tier)
		resp["threat"], resp["text"] = t, bitd.ThreatText(t)
		org, title = bitd.ThreatOrg(t), "Threats"
	case "seed", "score":
		s := bitd.MakeSeed(rng, rules, req.Crew)
		resp["score"], resp["text"] = s, bitd.SeedText(s)
		org = fmt.Sprintf("* TODO %s: %s :score:\n:PROPERTIES:\n:BITD_PLAN: %s\n:BITD_PAYOFF: %d\n:END:\n%s\n", firstWord(s.Target, "A score"), s.Operation, s.Plan, s.Payoff, bitd.SeedText(s))
		title = "Scores"
	default:
		dndError(w, http.StatusBadRequest, "no %q to make (npc, threat, seed)", req.Kind)
		return
	}
	resp["org"] = org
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
		lines, err := readFileLines(abs)
		if err != nil && !os.IsNotExist(err) {
			dndError(w, http.StatusBadRequest, "%s", err)
			return
		}
		if len(lines) > 0 && lines[len(lines)-1] == "" {
			lines = lines[:len(lines)-1]
		}
		if len(lines) == 0 {
			lines = []string{"#+TITLE: " + title, "#+RULESET: bitd", ""}
		}
		lines = append(lines, strings.Split(strings.TrimRight(org, "\n"), "\n")...)
		if err := os.MkdirAll(filepath.Dir(abs), 0755); err != nil {
			dndError(w, http.StatusInternalServerError, "%s", err)
			return
		}
		if err := writeLines(abs, append(lines, "")); err != nil {
			dndError(w, http.StatusInternalServerError, "could not write %s: %s", abs, err)
			return
		}
		resp["file"] = abs
	}
	dndJson(w, resp)
}

func firstWord(s, def string) string {
	if s == "" {
		return def
	}
	return s
}
