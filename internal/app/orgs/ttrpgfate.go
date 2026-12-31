package orgs

import (
	"fmt"
	"math/rand"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/ihdavids/orgs/internal/common/dnd"
	"github.com/ihdavids/orgs/internal/common/fate"
	"github.com/ihdavids/orgs/internal/common/ttrpg"
)

// Fate Core on the server: building and milestones through the D&D
// builder's endpoints, the sheet through /ttrpg/sheet[/state], the rest under
// /ttrpg/fate/. Registered through registerGame (ttrpggames.go), so the
// shared handlers name no Fate function.

func init() {
	registerGame(ttrpg.Fate, gameHooks{
		Start: fateStart,
		Answer: func(w http.ResponseWriter, r *http.Request, ans *dnd.Answer) bool {
			s := fateSessionGet(ans.Session, GetUsername(r))
			if s == nil {
				return false
			}
			fateAnswer(w, s, ans)
			return true
		},
		Save: func(w http.ResponseWriter, r *http.Request, req *dnd.SaveRequest) bool {
			s := fateSessionGet(req.Session, GetUsername(r))
			if s == nil {
				return false
			}
			fateSave(w, s, req)
			return true
		},
		LevelUp: fateLevelUp,
		Sheet:   fateSheet,
		State:   fateState,
		Routes: func(api *mux.Router) {
			api.HandleFunc("/ttrpg/fate/npc", PostTtrpgFateNpc).Methods("POST")
			api.HandleFunc("/ttrpg/fate/conflict", PostTtrpgFateConflict).Methods("POST")
			api.HandleFunc("/ttrpg/fate/{kind}", RequestTtrpgFate).Methods("GET")
		},
	})
	addSheetReader(ttrpg.Fate, func(file, data string) (sheetSummary, bool) {
		if !strings.Contains(data, ":FATE_HIGH_CONCEPT:") {
			return sheetSummary{}, false
		}
		c, err := fate.Parse(strings.Split(data, "\n"))
		if err != nil {
			return sheetSummary{}, false
		}
		return fateSummary(fate.Compute(c, fateRules())), true
	})
}

var fatePaths struct {
	sync.Mutex
	key string
}

// fateRules is the Fate data with ~/.orgs/fate on top (a table's own skill
// list).
func fateRules() *fate.Rules {
	dirs := []string{}
	if home, err := os.UserHomeDir(); err == nil {
		if st, err := os.Stat(filepath.Join(home, ".orgs", "fate")); err == nil && st.IsDir() {
			dirs = append(dirs, filepath.Join(home, ".orgs", "fate"))
		}
	}
	key := strings.Join(dirs, "\x00")
	fatePaths.Lock()
	if key != fatePaths.key {
		fatePaths.key = key
		fate.SetPaths(dirs)
	}
	fatePaths.Unlock()
	return fate.Load()
}

// fateSummary is a Fate sheet for the party and the tracker: physical
// stress boxes as hit points, Notice as initiative (the turn order in a
// physical conflict), the top skills in Stats.
func fateSummary(s *fate.Sheet) sheetSummary {
	marked := 0
	for _, b := range s.Stress {
		if b.Marked {
			marked++
		}
	}
	mental := 0
	for _, b := range s.Mental {
		if b.Marked {
			mental++
		}
	}
	taken := 0
	for _, sl := range s.Consequences {
		if sl.Text != "" {
			taken++
		}
	}
	stats := map[string]int{
		"stress": marked, "stressMax": len(s.Stress), "mental": mental, "mentalMax": len(s.Mental),
		"notice": s.Notice, "empathy": s.Empathy, "refresh": s.Refresh, "fatePoints": s.FatePoints,
		"peak": s.Cap, "consequences": taken,
	}
	for i, sk := range s.Skills {
		if i >= 5 {
			break
		}
		stats[sk.Id] = sk.Rating
	}
	top := ""
	if len(s.Skills) > 0 {
		top = s.Skills[0].Label + " " + s.Skills[0].Name
	}
	return sheetSummary{
		Game: ttrpg.Fate, Name: s.Name, Player: s.Character.Player, Level: len(s.Milestones) + 1,
		Ancestry: s.HighConcept, Class: top, Background: s.Trouble,
		HP: len(s.Stress), HPCurrent: len(s.Stress) - marked, Init: s.Notice, Passive: s.Notice,
		Health: fateHealth(len(s.Stress)-marked, len(s.Stress), taken), Stats: stats,
	}
}

func fateHealth(free, boxes, consequences int) string {
	switch {
	case consequences >= 2:
		return "badly hurt"
	case consequences == 1:
		return "hurt"
	case free == boxes:
		return "fresh"
	case free == 0:
		return "out of stress"
	}
	return "stressed"
}

// ---- builder sessions -------------------------------------------------------

type fateSession struct {
	id, owner string
	req       fate.BuildRequest
	answers   fate.Answers
	order     []string
	filename  string
	touched   time.Time
}

var fateSessions = struct {
	sync.Mutex
	m map[string]*fateSession
}{m: map[string]*fateSession{}}

func fateSessionGet(id, owner string) *fateSession {
	if id == "" {
		return nil
	}
	fateSessions.Lock()
	defer fateSessions.Unlock()
	for k, s := range fateSessions.m {
		if time.Since(s.touched) > 6*time.Hour {
			delete(fateSessions.m, k)
		}
	}
	s := fateSessions.m[id]
	if s == nil || (s.owner != "" && owner != "" && s.owner != owner) {
		return nil
	}
	s.touched = time.Now()
	return s
}

func (s *fateSession) prompt() dnd.Prompt {
	r := fateRules()
	f := fate.Build(r, s.req, s.answers)
	all := fate.Answers{}
	for k, v := range s.answers {
		all[k] = v
	}
	quick := s.req
	quick.Random = true
	full := fate.Build(r, quick, all)
	var p dnd.Prompt
	if f.Next != nil {
		p = *f.Next
	}
	p.Session, p.Game = s.id, ttrpg.Fate
	p.Progress = dnd.Progress{Step: len(s.order) + 1, Total: len(full.Asked), Completed: append([]string{}, s.order...)}
	parts := []string{}
	for _, x := range []string{f.Character.Name, f.Character.HighConcept} {
		if strings.TrimSpace(x) != "" {
			parts = append(parts, x)
		}
	}
	p.Summary = strings.Join(parts, " · ")
	sheet := fate.Compute(f.Character, r)
	if f.Done {
		f.Character.Player = s.req.Player
		p.Kind, p.Done, p.Step = "done", true, "done"
		p.Title = f.Character.Name
		p.Question = "Your character is ready."
		p.Org = fate.Org(f.Character, r)
		p.SheetText = fate.Terminal(sheet, false)
		p.Filename = s.filename
		if p.Filename == "" {
			p.Filename = "characters/" + dnd.Slugify(f.Character.Name) + ".org"
		}
	}
	p.GameSheet = sheet
	return p
}

func fateStart(w http.ResponseWriter, r *http.Request, req *dnd.NewSessionRequest) {
	s := &fateSession{id: uuid.New().String(), owner: GetUsername(r), answers: fate.Answers{},
		filename: req.Filename, touched: time.Now(),
		req: fate.BuildRequest{Name: req.Name, Player: req.Player, Random: req.Random, Seed: time.Now().UnixNano() & 0xffffff}}
	if s.req.Player == "" {
		s.req.Player = GetUsername(r)
	}
	fateSessions.Lock()
	fateSessions.m[s.id] = s
	fateSessions.Unlock()
	dndJson(w, s.prompt())
}

func fateAnswer(w http.ResponseWriter, s *fateSession, ans *dnd.Answer) {
	answerStep(s.answers, &s.order, ans)
	p := s.prompt()
	if p.Error != "" && p.Step == ans.Step && len(s.order) > 0 && s.order[len(s.order)-1] == ans.Step {
		s.order = s.order[:len(s.order)-1]
		delete(s.answers, ans.Step)
		w.WriteHeader(http.StatusBadRequest)
	}
	dndJson(w, p)
}

func fateSave(w http.ResponseWriter, s *fateSession, req *dnd.SaveRequest) {
	r := fateRules()
	f := fate.Build(r, s.req, s.answers)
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
	abs, ok := insideOrgDirs(fname)
	if !ok {
		dndError(w, http.StatusBadRequest, "%s is outside the org directories", fname)
		return
	}
	fname = abs
	if _, err := os.Stat(fname); err == nil && !req.Overwrite {
		dndError(w, http.StatusConflict, "%s already exists, pass overwrite to replace it", fname)
		return
	}
	org := fate.Org(f.Character, r)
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
	fateSessions.Lock()
	delete(fateSessions.m, s.id)
	fateSessions.Unlock()
	dndJson(w, dnd.SaveResponse{Ok: true, Filename: fname, Org: org, Msg: "wrote " + fname})
}

// fateLevelUp answers /dnd/levelup for a Fate sheet: a milestone, in the
// D&D plan's shape (levels are milestones).
func fateLevelUp(w http.ResponseWriter, req *dndLevelUpRequest, fname string) {
	lines, err := readFileLines(fname)
	if err != nil {
		dndError(w, http.StatusNotFound, "%s", err)
		return
	}
	c, err := fate.Parse(lines)
	if err != nil {
		dndError(w, http.StatusBadRequest, "%s", err)
		return
	}
	r := fateRules()
	from := len(c.Milestones)
	ans := fate.Answers{}
	for k, v := range req.Answers {
		switch len(v) {
		case 0:
			ans[k] = dnd.Answer{Skip: true}
		case 1:
			ans[k] = dnd.Answer{Values: v, Text: v[0]}
		default:
			ans[k] = dnd.Answer{Values: v}
		}
	}
	seed := req.Seed
	if seed == 0 {
		seed = time.Now().UnixNano() & 0xffffff
	}
	f := fate.LevelUp(r, c, req.Levels, ans, false, seed)
	plan := dnd.LevelUpPlan{Character: c.Name, Class: "milestone", ClassName: "Milestone", FromLevel: from + 1,
		ToLevel: from + 1 + max(req.Levels, 1), Next: f.Next, Asked: f.Asked, Done: f.Done, Gained: f.Gained, Seed: seed}
	if plan.Next != nil {
		plan.Next.Game = ttrpg.Fate
	}
	if !f.Done || !req.Commit {
		dndJson(w, plan)
		return
	}
	if err := writeLines(fname, fate.Refresh(lines, f.Character, r)); err != nil {
		dndError(w, http.StatusInternalServerError, "could not write %s: %s", fname, err)
		return
	}
	forgetCampaigns()
	dndJson(w, plan)
}

// ---- the sheet -----------------------------------------------------------------

func fateFile(name string) (string, []string, *fate.Character, error) {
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
	c, err := fate.Parse(lines)
	return abs, lines, c, err
}

func fateSheet(w http.ResponseWriter, name string) {
	_, _, c, err := fateFile(name)
	if err != nil {
		dndError(w, http.StatusBadRequest, "%s", err)
		return
	}
	s := fate.Compute(c, fateRules())
	camp, _ := campaignOf(name)
	dndJson(w, map[string]interface{}{"ok": true, "game": ttrpg.Fate, "sheet": s, "summary": fateSummary(s), "campaign": camp,
		"notice": fate.Notice})
}

// fateState answers /ttrpg/sheet/state for a Fate character: set (FATE_
// properties play changes), then rest (a move: scene, session, scenario,
// recover, hit, concede, spend, gain) with its words in args.
func fateState(w http.ResponseWriter, req *ttrpgStateRequest) {
	fname, lines, c, err := fateFile(req.File)
	if err != nil {
		dndError(w, http.StatusBadRequest, "%s", err)
		return
	}
	rules := fateRules()
	out := map[string]string{}
	for k, v := range req.Set {
		k = strings.TrimPrefix(strings.ToUpper(k), "FATE_")
		if !fate.StateKeys[k] {
			dndError(w, http.StatusBadRequest, "%s is not something play changes", k)
			return
		}
		out[k] = strings.ReplaceAll(v, "\n", " ")
	}
	msg := ""
	if req.Rest != "" {
		if len(out) > 0 {
			// Moves start from the values just set.
			next, err := fate.SetProps(lines, out)
			if err != nil {
				dndError(w, http.StatusBadRequest, "%s", err)
				return
			}
			if c, err = fate.Parse(next); err != nil {
				dndError(w, http.StatusBadRequest, "%s", err)
				return
			}
		}
		if msg, err = fate.Move(c, rules, req.Rest, req.Args); err != nil {
			dndError(w, http.StatusBadRequest, "%s", err)
			return
		}
		for k, v := range fate.PlayState(c) {
			out[k] = v
		}
	}
	if len(out) == 0 {
		dndError(w, http.StatusBadRequest, "nothing to set")
		return
	}
	next, err := fate.SetProps(lines, out)
	if err != nil {
		dndError(w, http.StatusBadRequest, "%s", err)
		return
	}
	if err := writeLines(fname, next); err != nil {
		dndError(w, http.StatusInternalServerError, "could not write %s: %s", fname, err)
		return
	}
	c, _ = fate.Parse(next)
	dndJson(w, map[string]interface{}{"ok": true, "msg": msg, "sheet": fate.Compute(c, rules)})
}

// ---- rules to browse, NPCs, conflicts --------------------------------------

/* SDOC: API
* GET /ttrpg/fate/{kind} — Fate Core's Rules
	Fate Core's rules and the default skill list from the Fate Core System
	Reference Document (CC-BY 3.0, Evil Hat Productions): =skills= (what each
	does for the four actions, and its example stunts), =stunts=, =ladder=,
	=actions= (what each outcome gives), =outcomes=, =consequences= (the slots
	and their recovery), =milestones=, =rests=; and our own =roles= (what the
	NPC generator makes), =kinds= (=nameless=, =supporting=, =main=) and =ideas=
	(aspect ideas a rolled character draws on).

	A table's own skill list goes in =~/.orgs/fate/skills.yaml= (a skill with
	the same id replaces ours).

	*Method:* =GET=

	*Parameters:* =q= (words that must all appear), =id= (one skill); stunts:
	=skill=.

	*Response:* ={ok, kind, items, notice}=.
	EDOC */
func RequestTtrpgFate(w http.ResponseWriter, r *http.Request) {
	AccessControl(&w)
	kind := mux.Vars(r)["kind"]
	q := r.URL.Query()
	rules := fateRules()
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
	id := strings.ToLower(q.Get("id"))
	var items interface{}
	switch kind {
	case "skills":
		items = filterList(rules.Skills, func(x *fate.Skill) bool {
			return (id == "" || x.Id == id) && keep(x.Name+" "+x.Summary+" "+x.Overcome+" "+x.Advantage+" "+x.Attack+" "+x.Defend)
		})
	case "stunts":
		skill := fate.SkillId(q.Get("skill"))
		out := []fate.Stunt{}
		for _, s := range rules.AllStunts() {
			if (skill == "" || s.Skill == skill) && keep(s.Name+" "+s.Text+" "+s.Skill) {
				out = append(out, s)
			}
		}
		items = out
	case "ladder":
		items = fate.Ladder()
	case "actions":
		out := []map[string]interface{}{}
		for _, a := range fate.Actions {
			out = append(out, map[string]interface{}{"id": a, "name": fate.ActionNames[a], "outcomes": fate.ActionOutcomes[a]})
		}
		items = out
	case "outcomes":
		items = []map[string]string{
			{"id": "fail", "name": "Fail", "shifts": "below 0"}, {"id": "tie", "name": "Tie", "shifts": "0"},
			{"id": "succeed", "name": "Succeed", "shifts": "1 or 2"}, {"id": "style", "name": "Succeed with style", "shifts": "3 or more"},
		}
	case "consequences":
		items = fate.Slots(5, 5)
	case "milestones":
		items = fate.MilestoneKinds
	case "rests":
		out := []map[string]string{}
		for _, k := range fate.RestKinds {
			out = append(out, map[string]string{"id": k, "name": fate.RestNames[k]})
		}
		items = out
	case "roles":
		items = rules.Ideas.Roles
	case "kinds":
		items = fate.NPCKinds
	case "ideas":
		items = rules.Ideas
	default:
		dndError(w, http.StatusNotFound, "Fate Core has no %q", kind)
		return
	}
	dndJson(w, map[string]interface{}{"ok": true, "kind": kind, "items": items, "notice": fate.Notice})
}

/* SDOC: API
* POST /ttrpg/fate/npc — Make a Fate NPC
	An NPC of one of the SRD's three kinds: =nameless= (=average=, =fair= or
	=good=, and a =count= for a mob, which rolls at +1 for each helper),
	=supporting= (a column of skills from =peak= down, a high concept, trouble,
	one more aspect, a stunt, two stress tracks, a mild consequence and a
	moderate one when its peak is past Great) or =main= (a full pyramid from
	=peak=, five aspects, stunts and every consequence). The roles (=thug=,
	=guard=, =sharpshooter=, =brute=, =schemer=, =scholar=, =thief=, =leader=,
	=mystic=, =beast=, =driver=), names and stunts of our own making.

	*Method:* =POST=

	*Body:* ={kind, quality, role, name, peak, count, seed, save}=. =save= (a
	file in the org directories; relative to the first) appends the NPC there as
	a heading tagged =:npc:=.

	*Response:* ={ok, seed, npc, text, org, file}=.
	EDOC */
func PostTtrpgFateNpc(w http.ResponseWriter, r *http.Request) {
	AccessControl(&w)
	var req struct {
		fate.NPCRequest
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
	n := fate.MakeNPC(rng, fateRules(), req.NPCRequest)
	org := fate.NPCOrg(n)
	file := ""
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
			lines = []string{"#+TITLE: Opposition", "#+RULESET: fate", ""}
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
		file = abs
	}
	dndJson(w, map[string]interface{}{"ok": true, "seed": req.Seed, "npc": n, "text": fate.NPCText(n), "org": org, "file": file})
}

/* SDOC: API
* POST /ttrpg/fate/conflict — Weigh a Fate Conflict
	How hard a conflict looks. Fate Core gives no budget, so this weighing is
	ours: against one per PC, a nameless NPC counts a quarter (Average), a half
	(Fair) or three quarters (Good), a supporting NPC one and a half and a main
	NPC three, each multiplied by 1.5 for every step its best skill stands
	above the party's peak (by 0.75 for every step below). Under 0.6 of the
	party it is =easy=, to 1.15 =even=, to 1.6 =hard=, then =overwhelming=.

	*Method:* =POST=

	*Body:* ={partySize, partyPeak, foes: [{name, kind, quality, peak, count}]}=.
	With =map= or =campaign= instead, the party is the campaign's (their most
	common peak skill).

	*Response:* ={ok, rating: {threat, party, difficulty, lines}, partySize, partyPeak}=.
	EDOC */
func PostTtrpgFateConflict(w http.ResponseWriter, r *http.Request) {
	AccessControl(&w)
	var req struct {
		PartySize int        `json:"partySize"`
		PartyPeak int        `json:"partyPeak"`
		Map       string     `json:"map"`
		Campaign  string     `json:"campaign"`
		Foes      []fate.Foe `json:"foes"`
	}
	if !dndBody(w, r, &req) {
		return
	}
	if peaks := fateParty(req.Map, req.Campaign); len(peaks) > 0 {
		if req.PartySize == 0 {
			req.PartySize = len(peaks)
		}
		if req.PartyPeak == 0 {
			req.PartyPeak = fate.PartyPeak(peaks)
		}
	}
	rt := fate.Rate(req.PartySize, req.PartyPeak, req.Foes)
	if req.PartySize <= 0 {
		req.PartySize = 4
	}
	if req.PartyPeak <= 0 {
		req.PartyPeak = fate.StartingCap
	}
	dndJson(w, map[string]interface{}{"ok": true, "rating": rt, "partySize": req.PartySize, "partyPeak": req.PartyPeak})
}

// fateParty is the peak skill of each Fate character in a campaign's party.
func fateParty(mapFile, campFile string) []int {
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
	out := []int{}
	for _, m := range c.Party {
		if m.Missing || m.Game != ttrpg.Fate {
			continue
		}
		if s, ok := readSheet(m.File); ok {
			if p := s.Stats["peak"]; p > 0 {
				out = append(out, p)
			}
		}
	}
	return out
}
