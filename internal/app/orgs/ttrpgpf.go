package orgs

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/ihdavids/orgs/internal/common/dnd"
	"github.com/ihdavids/orgs/internal/common/pf2e"
	"github.com/ihdavids/orgs/internal/common/ttrpg"
)

// Pathfinder 2e on the server, built as Daggerheart's is (ttrpgdh.go):
// building and levelling go through the D&D builder's endpoints, which hand
// a request here when it names the game, holds a session made here or is
// about a Pathfinder sheet. The rest is under /ttrpg/pf2e/: the core books
// to browse, creatures (elite and weak), the encounter budget and treasure.

func init() {
	ttrpg.SetReady(ttrpg.PF2e)
	addSheetReader(ttrpg.PF2e, func(file, data string) (sheetSummary, bool) {
		if !strings.Contains(data, ":PF_CLASS:") {
			return sheetSummary{}, false
		}
		c, err := pf2e.Parse(strings.Split(data, "\n"))
		if err != nil {
			return sheetSummary{}, false
		}
		return pfSummary(pf2e.Compute(c, pf2e.Load())), true
	})
}

func pfSummary(s *pf2e.Sheet) sheetSummary {
	class := s.Class
	if s.Subclass != "" {
		class += " · " + s.Subclass
	}
	stats := map[string]int{
		"ac": s.AC.Bonus, "perception": s.Perception.Bonus, "classDC": s.ClassDC.Bonus, "speed": s.Speed,
		"hero": s.Hero, "dying": s.Dying, "dyingMax": s.DyingMax, "wounded": s.Wounded, "doomed": s.Doomed,
		"tempHP": s.TempHP, "damage": s.Character.Damage,
	}
	for _, sv := range s.Saves {
		stats[sv.Id] = sv.Bonus
	}
	if cs := s.Casting; cs != nil {
		stats["spellDC"] = cs.DC
		stats["focus"] = cs.FocusMax - cs.FocusSpent
		stats["focusMax"] = cs.FocusMax
	}
	anc := s.Ancestry
	if s.Heritage != "" {
		anc = s.Heritage
		if !strings.Contains(anc, s.Ancestry) {
			anc += " " + s.Ancestry
		}
	}
	return sheetSummary{
		Game: ttrpg.PF2e, Name: s.Name, Player: s.Character.Player, Level: s.Level,
		Ancestry: anc, Class: class, HP: s.HPMax, HPCurrent: s.HP, Defense: s.AC.Bonus, Health: s.Health,
		Init: s.Perception.Bonus, Passive: 10 + s.Perception.Bonus,
		Stats: stats,
	}
}

// ---- builder sessions -------------------------------------------------------

type pfSession struct {
	id, owner string
	req       pf2e.BuildRequest
	answers   pf2e.Answers
	order     []string
	filename  string
	touched   time.Time
}

var pfSessions = struct {
	sync.Mutex
	m map[string]*pfSession
}{m: map[string]*pfSession{}}

func pfSessionGet(id, owner string) *pfSession {
	pfSessions.Lock()
	defer pfSessions.Unlock()
	for k, s := range pfSessions.m {
		if time.Since(s.touched) > 6*time.Hour {
			delete(pfSessions.m, k)
		}
	}
	s := pfSessions.m[id]
	if s == nil || (s.owner != "" && owner != "" && s.owner != owner) {
		return nil
	}
	s.touched = time.Now()
	return s
}

func (s *pfSession) prompt() dnd.Prompt {
	r := pf2e.Load()
	f := pf2e.Build(r, s.req, s.answers)
	all := pf2e.Answers{}
	for k, v := range s.answers {
		all[k] = v
	}
	full := pf2e.Build(r, pf2e.BuildRequest{Name: s.req.Name, Player: s.req.Player, Level: s.req.Level, Random: true, Seed: s.req.Seed}, all)
	var p dnd.Prompt
	if f.Next != nil {
		p = *f.Next
	}
	p.Session, p.Game = s.id, ttrpg.PF2e
	p.Progress = dnd.Progress{Step: len(s.order) + 1, Total: len(full.Asked), Completed: append([]string{}, s.order...)}
	sheet := pf2e.Compute(f.Character, r)
	parts := []string{f.Character.Name, strings.TrimSpace(sheet.Heritage), sheet.Background}
	if sheet.Class != "" {
		parts = append(parts, fmt.Sprintf("%s %d", sheet.Class, f.Character.Level))
	}
	p.Summary = strings.Trim(strings.Join(parts, " · "), " ·")
	for strings.Contains(p.Summary, " ·  · ") {
		p.Summary = strings.ReplaceAll(p.Summary, " ·  · ", " · ")
	}
	if f.Done {
		f.Character.Player = s.req.Player
		p.Kind, p.Done, p.Step = "done", true, "done"
		p.Title = f.Character.Name
		p.Question = "Your character is ready."
		p.Org = pf2e.Org(f.Character, r)
		p.SheetText = pf2e.Terminal(sheet, false)
		p.GameSheet = sheet
		p.Filename = s.filename
		if p.Filename == "" {
			p.Filename = "characters/" + dnd.Slugify(f.Character.Name) + ".org"
		}
	}
	return p
}

func pfStartSession(w http.ResponseWriter, r *http.Request, req *dnd.NewSessionRequest) {
	s := &pfSession{id: uuid.New().String(), owner: GetUsername(r), answers: pf2e.Answers{},
		filename: req.Filename, touched: time.Now(),
		req: pf2e.BuildRequest{Name: req.Name, Player: req.Player, Level: req.Level, Random: req.Random, Seed: time.Now().UnixNano() & 0xffffff}}
	if s.req.Player == "" {
		s.req.Player = GetUsername(r)
	}
	pfSessions.Lock()
	pfSessions.m[s.id] = s
	pfSessions.Unlock()
	dndJson(w, s.prompt())
}

// answerStep keeps a builder session's answers in the order given: going
// back forgets the last, answering an earlier step again forgets the rest.
func answerStep(answers map[string]dnd.Answer, order *[]string, ans *dnd.Answer) {
	switch {
	case ans.Back:
		if n := len(*order); n > 0 {
			delete(answers, (*order)[n-1])
			*order = (*order)[:n-1]
		}
	case ans.Step != "":
		for i, st := range *order {
			if st == ans.Step {
				for _, later := range (*order)[i:] {
					delete(answers, later)
				}
				*order = (*order)[:i]
				break
			}
		}
		answers[ans.Step] = dnd.Answer{Values: ans.Values, Text: ans.Text, Numbers: ans.Numbers, Random: ans.Random, Skip: ans.Skip}
		*order = append(*order, ans.Step)
	}
}

func pfAnswer(w http.ResponseWriter, s *pfSession, ans *dnd.Answer) {
	answerStep(s.answers, &s.order, ans)
	p := s.prompt()
	if p.Error != "" && p.Step == ans.Step && len(s.order) > 0 && s.order[len(s.order)-1] == ans.Step {
		s.order = s.order[:len(s.order)-1]
		delete(s.answers, ans.Step)
		w.WriteHeader(http.StatusBadRequest)
	}
	dndJson(w, p)
}

func pfSave(w http.ResponseWriter, s *pfSession, req *dnd.SaveRequest) {
	r := pf2e.Load()
	f := pf2e.Build(r, s.req, s.answers)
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
	org := pf2e.Org(f.Character, r)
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
	pfSessions.Lock()
	delete(pfSessions.m, s.id)
	pfSessions.Unlock()
	dndJson(w, dnd.SaveResponse{Ok: true, Filename: fname, Org: org, Msg: "wrote " + fname})
}

// pfLevelUp answers /dnd/levelup for a Pathfinder sheet, in the D&D plan's
// shape.
func pfLevelUp(w http.ResponseWriter, req *dndLevelUpRequest, fname string) {
	lines, err := readFileLines(fname)
	if err != nil {
		dndError(w, http.StatusNotFound, "%s", err)
		return
	}
	c, err := pf2e.Parse(lines)
	if err != nil {
		dndError(w, http.StatusBadRequest, "%s", err)
		return
	}
	r := pf2e.Load()
	from := c.Level
	if from >= 20 {
		dndError(w, http.StatusBadRequest, "%s is level 20, the highest there is", c.Name)
		return
	}
	ans := pf2e.Answers{}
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
	f := pf2e.LevelUp(r, c, req.Levels, ans, false, seed)
	cls := ""
	if cl := r.Class(c.Class); cl != nil {
		cls = cl.Name
	}
	plan := dnd.LevelUpPlan{Character: c.Name, Class: c.Class, ClassName: cls, FromLevel: from,
		ToLevel: min(from+max(req.Levels, 1), 20), Next: f.Next, Asked: f.Asked, Done: f.Done, Gained: f.Gained, Seed: seed}
	if plan.Next != nil {
		plan.Next.Game = ttrpg.PF2e
	}
	if !f.Done || !req.Commit {
		dndJson(w, plan)
		return
	}
	out := pf2e.Refresh(lines, f.Character, r)
	if err := writeLines(fname, out); err != nil {
		dndError(w, http.StatusInternalServerError, "could not write %s: %s", fname, err)
		return
	}
	forgetCampaigns()
	dndJson(w, plan)
}

// ---- the sheet -----------------------------------------------------------------

func pfFile(name string) (string, []string, *pf2e.Character, error) {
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
	c, err := pf2e.Parse(lines)
	return fname, lines, c, err
}

// pfSheet answers /ttrpg/sheet for a Pathfinder character.
func pfSheet(w http.ResponseWriter, name string) {
	_, _, c, err := pfFile(name)
	if err != nil {
		dndError(w, http.StatusBadRequest, "%s", err)
		return
	}
	s := pf2e.Compute(c, pf2e.Load())
	camp, _ := campaignOf(name)
	dndJson(w, map[string]interface{}{"ok": true, "game": ttrpg.PF2e, "sheet": s, "summary": pfSummary(s), "campaign": camp})
}

// pfPostState answers /ttrpg/sheet/state for a Pathfinder character.
func pfPostState(w http.ResponseWriter, file string, set map[string]string, rest string, dc int, seed int64) {
	fname, lines, c, err := pfFile(file)
	if err != nil {
		dndError(w, http.StatusBadRequest, "%s", err)
		return
	}
	rules := pf2e.Load()
	out := map[string]string{}
	msg := ""
	if rest != "" {
		if seed == 0 {
			seed = time.Now().UnixNano()
		}
		res, err := pf2e.TakeRest(c, rules, rest, dc, seed)
		if err != nil {
			dndError(w, http.StatusBadRequest, "%s", err)
			return
		}
		out = pf2e.PlayState(c)
		msg = strings.Join(res, " ")
	}
	for k, v := range set {
		k = strings.TrimPrefix(strings.ToUpper(k), "PF_")
		if !pf2e.StateKeys[k] {
			dndError(w, http.StatusBadRequest, "%s is not something play changes", k)
			return
		}
		out[k] = strings.ReplaceAll(v, "\n", " ")
	}
	if len(out) == 0 {
		dndError(w, http.StatusBadRequest, "nothing to set")
		return
	}
	next, err := pf2e.SetProps(lines, out)
	if err != nil {
		dndError(w, http.StatusBadRequest, "%s", err)
		return
	}
	if err := writeLines(fname, next); err != nil {
		dndError(w, http.StatusInternalServerError, "could not write %s: %s", fname, err)
		return
	}
	c, _ = pf2e.Parse(next)
	dndJson(w, map[string]interface{}{"ok": true, "msg": msg, "sheet": pf2e.Compute(c, rules)})
}

// ---- rules to browse, creatures, encounters, treasure ---------------------------

/* SDOC: API
* GET /ttrpg/pf2e/{kind} — Pathfinder 2e's Core Rules
	The Pathfinder Remaster's core books (Player Core 1 and 2, GM Core, Monster Core),
	to browse and to build with: =classes=, =ancestries=, =heritages=, =backgrounds=,
	=deities=, =conditions=, =feats=, =spells=, =equipment=, =creatures=, =traits= (the
	creature traits, most used first).

	*Method:* =GET=

	*Parameters:* =q= (words that must all appear); feats: =kind= (=ancestry=, =class=,
	=general=, =skill=), =trait=, =level= (at or below); spells: =tradition=, =rank= (0
	for cantrips); equipment: =kind= (=weapons=, =armor=, =shields=, =gear=), =level=;
	creatures: =min= and =max= level, =trait=, =size=, =adjust= (=elite= or =weak=),
	=limit=; =id= answers one record.

	*Response:* ={ok, kind, items, notice}=. The content is under the ORC License;
	=notice= is the line to show with it.
	EDOC */
func RequestTtrpgPf2e(w http.ResponseWriter, r *http.Request) {
	AccessControl(&w)
	kind := mux.Vars(r)["kind"]
	q := r.URL.Query()
	rules := pf2e.Load()
	words := strings.Fields(strings.ToLower(q.Get("q")))
	atoi := func(k string) int { n, _ := strconv.Atoi(q.Get(k)); return n }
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
	var items interface{}
	switch kind {
	case "classes":
		items = filterList(rules.Classes, func(x *pf2e.Class) bool { return (id == "" || x.Id == id) && keep(x.Name+" "+x.Text) })
	case "ancestries":
		items = filterList(rules.Ancestries, func(x *pf2e.Ancestry) bool { return (id == "" || x.Id == id) && keep(x.Name+" "+x.Text) })
	case "heritages":
		anc := q.Get("ancestry")
		items = filterList(rules.Heritages, func(x *pf2e.Heritage) bool {
			return (id == "" || x.Id == id) && (anc == "" || x.Ancestry == anc || x.Ancestry == "") && keep(x.Name+" "+x.Text)
		})
	case "backgrounds":
		items = filterList(rules.Backgrounds, func(x *pf2e.Background) bool { return (id == "" || x.Id == id) && keep(x.Name+" "+x.Text) })
	case "deities":
		items = filterList(rules.Deities, func(x *pf2e.Deity) bool { return (id == "" || x.Id == id) && keep(x.Name+" "+x.Text) })
	case "conditions":
		items = filterList(rules.Conditions, func(x *pf2e.Condition) bool { return (id == "" || x.Id == id) && keep(x.Name+" "+x.Text) })
	case "feats":
		fk, trait, lv := q.Get("kind"), strings.ToLower(q.Get("trait")), atoi("level")
		items = filterList(rules.Feats, func(x *pf2e.Feature) bool {
			return (id == "" || x.Id == id) && (fk == "" || x.Kind == fk) && (lv == 0 || x.Level <= lv) &&
				(trait == "" || containsStr(x.Traits, trait)) && keep(x.Name+" "+x.Text)
		})
	case "spells":
		trad, rank := q.Get("tradition"), q.Get("rank")
		items = filterList(rules.Spells, func(x *pf2e.Spell) bool {
			if rank != "" {
				n, _ := strconv.Atoi(rank)
				if (n == 0) != x.Cantrip || n > 0 && x.Rank != n {
					return false
				}
			}
			return (id == "" || x.Id == id) && (trad == "" || containsStr(x.Traditions, trad)) && keep(x.Name+" "+x.Text)
		})
	case "equipment":
		ek, lv := q.Get("kind"), q.Get("level")
		lists := map[string][]*pf2e.Item{"weapons": rules.Equipment.Weapons, "armor": rules.Equipment.Armor,
			"shields": rules.Equipment.Shields, "gear": rules.Equipment.Gear}
		out := []*pf2e.Item{}
		for k, list := range lists {
			if ek != "" && k != ek {
				continue
			}
			out = append(out, filterList(list, func(x *pf2e.Item) bool {
				return (id == "" || x.Id == id) && (lv == "" || strconv.Itoa(x.Level) == lv) && keep(x.Name+" "+x.Text)
			})...)
		}
		items = out
	case "creatures":
		limit := atoi("limit")
		if limit == 0 {
			limit = 200
		}
		found := rules.FindCreatures(pf2e.CreatureQuery{Q: q.Get("q"), MinLevel: atoi("min"), MaxLevel: atoi("max"),
			Trait: q.Get("trait"), Size: q.Get("size"), Limit: limit})
		if id != "" {
			found = nil
			if c := rules.Creature(id); c != nil {
				found = []*pf2e.Creature{c}
			}
		}
		if adj := q.Get("adjust"); adj != "" {
			for i, c := range found {
				found[i] = pf2e.Adjusted(c, adj)
			}
		}
		items = found
	case "traits":
		items = rules.CreatureTraits()
	default:
		dndError(w, http.StatusNotFound, "Pathfinder has no %q", kind)
		return
	}
	dndJson(w, map[string]interface{}{"ok": true, "kind": kind, "items": items, "notice": pf2e.Notice})
}

func filterList[T any](list []*T, keep func(*T) bool) []*T {
	out := []*T{}
	for _, x := range list {
		if keep(x) {
			out = append(out, x)
		}
	}
	return out
}

func containsStr(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// pfParty is a campaign's party, as levels, for a map or campaign file.
func pfParty(mapFile, campFile string) ([]int, bool) {
	camp := campFile
	if camp == "" && mapFile != "" {
		if ref, ok := campaignOf(mapFile); ok {
			camp = ref.File
		}
	}
	c, ok := campaignNamed(camp)
	if !ok {
		return nil, false
	}
	levels := []int{}
	for _, m := range c.Party {
		if !m.Missing && m.Level > 0 {
			levels = append(levels, m.Level)
		}
	}
	return levels, len(levels) > 0
}

/* SDOC: API
* POST /ttrpg/pf2e/encounter — Rate a Pathfinder Encounter
	The encounter XP budget from GM Core: each creature is worth XP by how far its level
	is above or below the party's (10 at -4 to 160 at +4), and the total is read against
	the threats' budgets (trivial 40, low 60, moderate 80, severe 120, extreme 160 for four
	characters, more or less for each character past or short of four). Elite and weak
	creatures count at their new level.

	*Method:* =POST=

	*Body:* ={partyLevel, partySize, foes: [{id, name, level, count, adjust}]}=. With =map=
	or =campaign= instead of the party's level and size, the party is the campaign's
	(the level most of them are). A foe with an =id= takes its name and level from Monster
	Core.

	*Response:* ={ok, rating: {xp, threat, budgets, lines, warnings}, partyLevel, partySize}=.
	EDOC */
func PostTtrpgPf2eEncounter(w http.ResponseWriter, r *http.Request) {
	AccessControl(&w)
	var req struct {
		PartyLevel int                 `json:"partyLevel"`
		PartySize  int                 `json:"partySize"`
		Map        string              `json:"map"`
		Campaign   string              `json:"campaign"`
		Foes       []pf2e.EncounterFoe `json:"foes"`
	}
	if !dndBody(w, r, &req) {
		return
	}
	if levels, ok := pfParty(req.Map, req.Campaign); ok && (req.PartyLevel == 0 || req.PartySize == 0) {
		if req.PartySize == 0 {
			req.PartySize = len(levels)
		}
		if req.PartyLevel == 0 {
			req.PartyLevel = pf2e.PartyLevel(levels)
		}
	}
	if req.PartyLevel == 0 {
		req.PartyLevel = 1
	}
	if req.PartySize == 0 {
		req.PartySize = 4
	}
	rules := pf2e.Load()
	for i, f := range req.Foes {
		if c := rules.Creature(f.Id); c != nil {
			req.Foes[i].Level = c.Level
			if f.Name == "" {
				req.Foes[i].Name = c.Name
			}
		}
	}
	rt := pf2e.Rate(req.PartyLevel, req.PartySize, req.Foes)
	dndJson(w, map[string]interface{}{"ok": true, "rating": rt, "partyLevel": req.PartyLevel, "partySize": req.PartySize})
}

/* SDOC: API
* POST /ttrpg/pf2e/treasure — Roll Pathfinder Treasure
	Treasure as GM Core budgets it by party level: a whole level's worth (two permanent
	items of the level above, two of the level, consumables around it, and coin), or one
	encounter's share of it. Items are common ones from the core books.

	*Method:* =POST=

	*Body:* ={level, size, scope, seed}=; =scope= is =level= (the default) or =encounter=.
	With =map= or =campaign= the party is the campaign's.

	*Response:* ={ok, seed, loot: {level, scope, currency, items, value, budget, note}}=
	EDOC */
func PostTtrpgPf2eTreasure(w http.ResponseWriter, r *http.Request) {
	AccessControl(&w)
	var req struct {
		Level    int    `json:"level"`
		Size     int    `json:"size"`
		Scope    string `json:"scope"`
		Map      string `json:"map"`
		Campaign string `json:"campaign"`
		Seed     int64  `json:"seed"`
	}
	if !dndBody(w, r, &req) {
		return
	}
	if levels, ok := pfParty(req.Map, req.Campaign); ok {
		if req.Level == 0 {
			req.Level = pf2e.PartyLevel(levels)
		}
		if req.Size == 0 {
			req.Size = len(levels)
		}
	}
	if req.Level == 0 {
		req.Level = 1
	}
	if req.Size == 0 {
		req.Size = 4
	}
	if req.Seed == 0 {
		req.Seed = time.Now().UnixNano()
	}
	loot := pf2e.Load().Treasure(req.Level, req.Size, req.Scope, req.Seed)
	dndJson(w, map[string]interface{}{"ok": true, "seed": req.Seed, "loot": loot})
}
