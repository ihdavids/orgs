package orgs

import (
	"fmt"
	"math/rand/v2"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/ihdavids/orgs/internal/common/daggerheart"
	"github.com/ihdavids/orgs/internal/common/dnd"
	"github.com/ihdavids/orgs/internal/common/ttrpg"
)

// Daggerheart on the server. Building and levelling go through the D&D
// builder's endpoints (/dnd/session, /dnd/answer, /dnd/save, /dnd/levelup),
// which hand a request here when it names the game, holds a session made
// here, or is about a Daggerheart sheet: so `orgs rpg new -game daggerheart`
// and worg's builder need nothing new to speak. The rest is under
// /ttrpg/daggerheart/: the rules to browse, adversaries, and the encounter
// budget.

func init() {
	ttrpg.SetReady(ttrpg.Daggerheart)
	addSheetReader(ttrpg.Daggerheart, func(file, data string) (sheetSummary, bool) {
		if !strings.Contains(data, ":DH_CLASS:") {
			return sheetSummary{}, false
		}
		c, err := daggerheart.Parse(strings.Split(data, "\n"))
		if err != nil {
			return sheetSummary{}, false
		}
		return dhSummary(daggerheart.Compute(c, daggerheart.Load())), true
	})
}

func dhSummary(s *daggerheart.Sheet) sheetSummary {
	// In a Beastform the form's Evasion is the one attacks roll against.
	evasion := s.Evasion
	if s.Beastform != nil {
		evasion = s.BeastEvasion
	}
	return sheetSummary{
		Game: ttrpg.Daggerheart, Name: s.Name, Player: s.Character.Player, Level: s.Level,
		// The class without the level the line ends in: every card already
		// says "Level N", and a Daggerheart character has one class line.
		Ancestry: s.Heritage, Class: strings.TrimSuffix(s.ClassLine, fmt.Sprintf(" %d", s.Level)),
		HP: s.HPMax, HPCurrent: s.HPMax - s.HPMarked, Defense: evasion, Health: s.Health,
		Stats: map[string]int{
			"stress": s.StressMarked, "stressMax": s.StressMax, "hope": s.Hope, "hopeMax": s.HopeMax,
			"major": s.Major, "severe": s.Severe, "armor": s.ArmorSlots - s.ArmorMarked, "armorMax": s.ArmorSlots,
			"evasion": evasion, "proficiency": s.Proficiency, "tier": s.Tier, "hpMarked": s.HPMarked,
		},
	}
}

// ---- builder sessions ------------------------------------------------------

type dhSession struct {
	id, owner string
	req       daggerheart.BuildRequest
	answers   daggerheart.Answers
	order     []string // answer order, for going back
	filename  string
	touched   time.Time
}

var dhSessions = struct {
	sync.Mutex
	m map[string]*dhSession
}{m: map[string]*dhSession{}}

func dhSessionGet(id, owner string) *dhSession {
	dhSessions.Lock()
	defer dhSessions.Unlock()
	for k, s := range dhSessions.m {
		if time.Since(s.touched) > 6*time.Hour {
			delete(dhSessions.m, k)
		}
	}
	s := dhSessions.m[id]
	if s == nil || (s.owner != "" && owner != "" && s.owner != owner) {
		return nil
	}
	s.touched = time.Now()
	return s
}

// prompt is where a session stands, as a builder prompt.
func (s *dhSession) prompt() dnd.Prompt {
	r := daggerheart.Load()
	f := daggerheart.Build(r, s.req, s.answers)
	// How long the walk is: the same answers with the rest taken for us.
	all := daggerheart.Answers{}
	for k, v := range s.answers {
		all[k] = v
	}
	full := daggerheart.Build(r, daggerheart.BuildRequest{Name: s.req.Name, Player: s.req.Player, Level: s.req.Level, Random: true, Seed: s.req.Seed}, all)
	var p dnd.Prompt
	if f.Next != nil {
		p = *f.Next
	}
	p.Session, p.Game = s.id, ttrpg.Daggerheart
	p.Progress = dnd.Progress{Step: len(s.order) + 1, Total: len(full.Asked), Completed: append([]string{}, s.order...)}
	sheet := daggerheart.Compute(f.Character, r)
	p.Summary = strings.Trim(strings.Join([]string{f.Character.Name, sheet.Heritage, strings.TrimSuffix(sheet.ClassLine, " "+strconv.Itoa(sheet.Level))}, " · "), " ·")
	if f.Done {
		f.Character.Player = s.req.Player
		p.Kind, p.Done, p.Step = "done", true, "done"
		p.Title = f.Character.Name
		p.Question = "Your character is ready."
		p.Org = daggerheart.Org(f.Character, r)
		p.SheetText = daggerheart.Terminal(sheet, false)
		p.GameSheet = sheet
		p.Filename = s.filename
		if p.Filename == "" {
			p.Filename = "characters/" + dnd.Slugify(f.Character.Name) + ".org"
		}
	}
	return p
}

func dhStartSession(w http.ResponseWriter, r *http.Request, req *dnd.NewSessionRequest) {
	s := &dhSession{id: uuid.New().String(), owner: GetUsername(r), answers: daggerheart.Answers{},
		filename: req.Filename, touched: time.Now(),
		req: daggerheart.BuildRequest{Name: req.Name, Player: req.Player, Level: req.Level, Random: req.Random, Seed: time.Now().UnixNano() & 0xffffff}}
	if s.req.Player == "" {
		s.req.Player = GetUsername(r)
	}
	dhSessions.Lock()
	dhSessions.m[s.id] = s
	dhSessions.Unlock()
	dndJson(w, s.prompt())
}

func dhAnswer(w http.ResponseWriter, s *dhSession, ans *dnd.Answer) {
	answerStep(s.answers, &s.order, ans)
	p := s.prompt()
	// A refused answer is not kept, so Back after it goes where it should.
	if p.Error != "" && p.Step == ans.Step && len(s.order) > 0 && s.order[len(s.order)-1] == ans.Step {
		s.order = s.order[:len(s.order)-1]
		delete(s.answers, ans.Step)
		w.WriteHeader(http.StatusBadRequest)
	}
	dndJson(w, p)
}

func dhSave(w http.ResponseWriter, s *dhSession, req *dnd.SaveRequest) {
	r := daggerheart.Load()
	f := daggerheart.Build(r, s.req, s.answers)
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
	org := daggerheart.Org(f.Character, r)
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
	dhSessions.Lock()
	delete(dhSessions.m, s.id)
	dhSessions.Unlock()
	dndJson(w, dnd.SaveResponse{Ok: true, Filename: fname, Org: org, Msg: "wrote " + fname})
}

// ---- level up --------------------------------------------------------------

// dhLevelUp answers /dnd/levelup for a Daggerheart sheet, in the D&D
// plan's shape so the clients draw it the same way.
func dhLevelUp(w http.ResponseWriter, req *dndLevelUpRequest, fname string) {
	lines, err := readFileLines(fname)
	if err != nil {
		dndError(w, http.StatusNotFound, "%s", err)
		return
	}
	c, err := daggerheart.Parse(lines)
	if err != nil {
		dndError(w, http.StatusBadRequest, "%s", err)
		return
	}
	r := daggerheart.Load()
	from := c.Level
	if from >= 10 {
		dndError(w, http.StatusBadRequest, "%s is level 10, the highest there is", c.Name)
		return
	}
	ans := daggerheart.Answers{}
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
	f := daggerheart.LevelUp(r, c, req.Levels, ans, false, seed)
	cls := ""
	if cl := r.Class(c.Class); cl != nil {
		cls = cl.Name
	}
	plan := dnd.LevelUpPlan{Character: c.Name, Class: c.Class, ClassName: cls, FromLevel: from,
		ToLevel: from + max(req.Levels, 1), Next: f.Next, Asked: f.Asked, Done: f.Done, Gained: f.Gained, Seed: seed}
	if plan.ToLevel > 10 {
		plan.ToLevel = 10
	}
	if plan.Next != nil {
		plan.Next.Game = ttrpg.Daggerheart
	}
	if !f.Done || !req.Commit {
		dndJson(w, plan)
		return
	}
	out := daggerheart.Refresh(lines, f.Character, r)
	if err := writeLines(fname, out); err != nil {
		dndError(w, http.StatusInternalServerError, "could not write %s: %s", fname, err)
		return
	}
	forgetCampaigns()
	dndJson(w, plan)
}

// ---- the sheet -------------------------------------------------------------

// dhFile is a Daggerheart character's file and its parsed state.
func dhFile(name string) (string, []string, *daggerheart.Character, error) {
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
	c, err := daggerheart.Parse(lines)
	return fname, lines, c, err
}

/* SDOC: API
* GET /ttrpg/sheet — A Character Sheet, Any Game
	The character in an org file, worked out by its game's rules: every number the
	official sheet shows. For a D&D sheet use =/dnd/sheet=; this answers the other games.

	*Method:* =GET=

	*Parameters:* =file= - the character's org file.

	*Response:* ={ok, game, sheet, summary, campaign}=. For Daggerheart =sheet= has the
	traits (and which are marked), Evasion, Armor Score and slots, thresholds, the Hit
	Point, Stress and Hope tracks with what is marked, Proficiency, Experiences, attacks
	with their damage at the character's Proficiency, features with where each came from,
	the loadout and vault, the class's background and connection questions, and any
	=problems= (choices the rules do not allow). For Pathfinder 2e it has the attributes,
	every proficiency with its rank and bonus (AC, saves, Perception, class DC, skills,
	Lore), strikes with the multiple attack penalty, spellcasting (slots, DC, what is
	known), feats and features, Bulk and coin.
	EDOC */
func RequestTtrpgSheet(w http.ResponseWriter, r *http.Request) {
	AccessControl(&w)
	name := r.URL.Query().Get("file")
	switch g := gameOf(name); g {
	case ttrpg.Daggerheart:
		_, _, c, err := dhFile(name)
		if err != nil {
			dndError(w, http.StatusBadRequest, "%s", err)
			return
		}
		s := daggerheart.Compute(c, daggerheart.Load())
		camp, _ := campaignOf(name)
		dndJson(w, map[string]interface{}{"ok": true, "game": g, "sheet": s, "summary": dhSummary(s), "campaign": camp})
	case ttrpg.PF2e:
		pfSheet(w, name)
	case ttrpg.Cosmere:
		cosSheet(w, name)
	default:
		if h, ok := gameHooksFor(g); ok && h.Sheet != nil {
			h.Sheet(w, name)
			return
		}
		dndError(w, http.StatusBadRequest, "%s is not a character sheet this endpoint reads (game %q)", name, g)
	}
}

/* SDOC: API
* POST /ttrpg/sheet/state — Mark a Character Sheet in Play
	Changes the state of play on a sheet: the boxes and tokens a player marks at the
	table, written into the sheet's property drawer line by line (nothing else in the
	file moves).

	*Method:* =POST=

	*Body:* ={file, set: {NAME: value}}= with Daggerheart's names: =HP_MARKED=,
	=STRESS_MARKED=, =HOPE=, =ARMOR_MARKED=, =SCARS=, =CONDITIONS=, =HANDFULS=, =BAGS=,
	=CHESTS=, =VAULT=, =INVENTORY=, =SHORT_RESTS=, =IMAGE=, the look (=CLOTHES=, =EYES=...)
	and =PRONOUNS=; and the class extras: =BEASTFORM= (a form's id, empty to drop out),
	=COMPANION_STRESS=, =RALLY= (=used= or empty), =UNSTOPPABLE= (the die's face, 0 when
	not), =PRAYER= (the rolled dice, =3,1,4=), =FAVOR=, =PATTERN= and =MARKED= (a name). A choice made in the builder (class, traits, a level's advancements)
	is not state; use the level up, or edit the file. Either game takes =SHEET_SKIN=, the
	look worg's sheet wears (=wildwood=, =gilded-tome=...; empty for the plain paper),
	kept as =DH_SHEET_SKIN= or =PF_SHEET_SKIN= as the D&D sheet keeps =DND_SHEET_SKIN=.

	Also ={file, rest: "short"|"long", moves: [...]}= to take a rest: the moves are
	=hp=, =stress=, =armor=, =hope= (on a long rest =hp= and =stress= clear all,
	=armor= all slots), and the answer says what each did.

	A Pathfinder sheet takes =DAMAGE= (Hit Points lost), =TEMP_HP=, =HERO=, =DYING=,
	=WOUNDED=, =DOOMED=, =CONDITIONS= (=frightened 2, off-guard=), =FOCUS_SPENT=,
	=SLOTS_USED= (=1:2 2:1=, by spell rank), =PREPARED= (=1=fear,heal; 2=...=),
	=SHIELD_DAMAGE=, =COINS= (=12 gp 5 sp=), =INVENTORY=, =WEAPONS=, =ARMOR=, =SHIELD=,
	=IMAGE= and =PRONOUNS=; its rests are =long=, =refocus=, =treat= (Treat Wounds, at
	=dc= 15, 20, 30 or 40, rolled on the server) and =session= (a Hero Point).

	*Response:* ={ok, msg, sheet}=, the sheet as it now stands.
	EDOC */
func PostTtrpgSheetState(w http.ResponseWriter, r *http.Request) {
	AccessControl(&w)
	var req ttrpgStateRequest
	if !dndBody(w, r, &req) {
		return
	}
	if h, ok := gameHooksFor(gameOf(req.File)); ok && h.State != nil {
		h.State(w, &req)
		return
	}
	if gameOf(req.File) == ttrpg.Cosmere {
		cosPostState(w, req.File, req.Set, req.Rest, req.Split, req.Bonus, req.Seed)
		return
	}
	if gameOf(req.File) == ttrpg.PF2e {
		pfPostState(w, req.File, req.Set, req.Rest, req.DC, req.Seed)
		return
	}
	if gameOf(req.File) != ttrpg.Daggerheart {
		dndError(w, http.StatusBadRequest, "%s is not a Daggerheart character", req.File)
		return
	}
	fname, lines, c, err := dhFile(req.File)
	if err != nil {
		dndError(w, http.StatusBadRequest, "%s", err)
		return
	}
	rules := daggerheart.Load()
	set := map[string]string{}
	msg := ""
	if req.Rest != "" {
		seed := req.Seed
		if seed == 0 {
			seed = time.Now().UnixNano()
		}
		res, err := daggerheart.TakeRest(c, rules, req.Rest, req.Moves, seed)
		if err != nil {
			dndError(w, http.StatusBadRequest, "%s", err)
			return
		}
		set = daggerheart.PlayState(c)
		msg = strings.Join(res, " ")
	}
	for k, v := range req.Set {
		k = strings.ToUpper(strings.TrimPrefix(strings.ToUpper(k), "DH_"))
		if !dhStateKeys[k] {
			dndError(w, http.StatusBadRequest, "%s is not something play changes", k)
			return
		}
		set[k] = strings.ReplaceAll(v, "\n", " ")
	}
	if len(set) == 0 {
		dndError(w, http.StatusBadRequest, "nothing to set")
		return
	}
	out, err := daggerheart.SetProps(lines, set)
	if err != nil {
		dndError(w, http.StatusBadRequest, "%s", err)
		return
	}
	if err := writeLines(fname, out); err != nil {
		dndError(w, http.StatusInternalServerError, "could not write %s: %s", fname, err)
		return
	}
	c, _ = daggerheart.Parse(out)
	dndJson(w, map[string]interface{}{"ok": true, "msg": msg, "sheet": daggerheart.Compute(c, rules)})
}

var dhStateKeys = map[string]bool{
	"HP_MARKED": true, "STRESS_MARKED": true, "HOPE": true, "ARMOR_MARKED": true, "SCARS": true,
	"CONDITIONS": true, "HANDFULS": true, "BAGS": true, "CHESTS": true, "VAULT": true,
	"INVENTORY": true, "SHORT_RESTS": true, "IMAGE": true, "PRONOUNS": true, "SPARE": true,
	"CLOTHES": true, "EYES": true, "BODY": true, "SKIN": true, "ATTITUDE": true,
	"SHEET_SKIN": true,
}

func init() {
	for _, k := range daggerheart.ResourceKeys {
		dhStateKeys[k] = true
	}
}

// ---- rules to browse, adversaries, encounters --------------------------------

/* SDOC: API
* GET /ttrpg/daggerheart/{kind} — Daggerheart's Rules
	The Daggerheart SRD's content, to browse and to build with: =classes=, =subclasses=,
	=ancestries=, =communities=, =domains=, =cards=, =weapons=, =armor=, =items=,
	=adversaries=, =environments=, =beastforms=, =sidebars=, =tiers=.

	*Method:* =GET=

	*Parameters:* =q= (words that must all appear), =tier=, =type= (an adversary's or
	environment's type, a card's), =domain= and =level= (cards: at or below).

	*Response:* ={ok, kind, items, notice}=. The content is Public Game Content under the
	Darrington Press Community Gaming License; =notice= is the line to show with it.
	EDOC */
func RequestTtrpgDaggerheart(w http.ResponseWriter, r *http.Request) {
	AccessControl(&w)
	kind := mux.Vars(r)["kind"]
	q := r.URL.Query()
	rules := daggerheart.Load()
	tier, _ := strconv.Atoi(q.Get("tier"))
	level, _ := strconv.Atoi(q.Get("level"))
	words := strings.Fields(strings.ToLower(q.Get("q")))
	typ := strings.ToLower(q.Get("type"))
	keep := func(text string, t int, ty string) bool {
		if tier > 0 && t != tier {
			return false
		}
		if typ != "" && strings.ToLower(ty) != typ {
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
	var items interface{}
	switch kind {
	case "classes":
		items = rules.Classes
	case "subclasses":
		items = rules.Subclasses
	case "ancestries":
		items = rules.Ancestries
	case "communities":
		items = rules.Communities
	case "domains":
		items = rules.Domains
	case "tiers":
		items = rules.Tiers
	case "beastforms":
		out := []*daggerheart.Beastform{}
		for _, b := range rules.Beastforms {
			if keep(b.Name+" "+b.Examples, b.Tier, "") {
				out = append(out, b)
			}
		}
		items = out
	case "sidebars":
		items = rules.Sidebars
	case "cards":
		out := []*daggerheart.Card{}
		dom := q.Get("domain")
		for _, c := range rules.Cards {
			if (dom == "" || c.Domain == dom) && (level == 0 || c.Level <= level) && keep(c.Name+" "+c.Text, 0, c.Type) {
				out = append(out, c)
			}
		}
		items = out
	case "weapons":
		out := []*daggerheart.Weapon{}
		for _, x := range rules.Weapons {
			if keep(x.Name+" "+x.Feature, x.Tier, x.Category) {
				out = append(out, x)
			}
		}
		items = out
	case "armor":
		out := []*daggerheart.Armor{}
		for _, x := range rules.Armor {
			if keep(x.Name+" "+x.Feature, x.Tier, "") {
				out = append(out, x)
			}
		}
		items = out
	case "items":
		out := []*daggerheart.Item{}
		for _, x := range rules.Items {
			if keep(x.Name+" "+x.Text, 0, x.Kind) {
				out = append(out, x)
			}
		}
		items = out
	case "adversaries":
		items = rules.FindAdversaries(daggerheart.AdversaryFilter{Tier: tier, Type: q.Get("type"), Query: q.Get("q")})
	case "environments":
		out := []*daggerheart.Environment{}
		for _, x := range rules.Environments {
			if keep(x.Name+" "+x.Text+" "+x.Impulses, x.Tier, x.Type) {
				out = append(out, x)
			}
		}
		items = out
	default:
		dndError(w, http.StatusNotFound, "Daggerheart has no %q", kind)
		return
	}
	dndJson(w, map[string]interface{}{"ok": true, "kind": kind, "items": items, "notice": ttrpg.Of(ttrpg.Daggerheart).Notice})
}

/* SDOC: API
* POST /ttrpg/daggerheart/encounter — Price a Daggerheart Encounter
	Battle Points, as the SRD counts them: [(3 × PCs) + 2], adjusted for an easier or
	harder fight, extra damage, two or more Solos, a lower-tier adversary, or none of the
	heavy hitters, then spent on the adversaries. A minion's =count= is minions: they cost a
	point per group the size of the party.

	*Method:* =POST=

	*Body:* ={tier, pcs, easier, harder, damage, foes: [{id, count}]}=. With =map= (a map
	file) or =campaign= instead of =tier= and =pcs=, the party is the campaign's.

	*Response:* ={ok, rating: {budget, spent, left, word, notes, lines}, tier, pcs}=;
	=word= is =empty=, =light=, =close=, =even= or =overspent=.
	EDOC */
func PostTtrpgDaggerheartEncounter(w http.ResponseWriter, r *http.Request) {
	AccessControl(&w)
	var req struct {
		daggerheart.EncounterOptions
		Tier     int                `json:"tier"`
		Map      string             `json:"map"`
		Campaign string             `json:"campaign"`
		Foes     []daggerheart.Foe `json:"foes"`
	}
	if !dndBody(w, r, &req) {
		return
	}
	camp := req.Campaign
	if camp == "" && req.Map != "" {
		if ref, ok := campaignOf(req.Map); ok {
			camp = ref.File
		}
	}
	if c, ok := campaignNamed(camp); ok && (req.Tier == 0 || req.PCs == 0) {
		levels := []int{}
		for _, m := range c.Party {
			if !m.Missing {
				levels = append(levels, m.Level)
			}
		}
		if req.PCs == 0 {
			req.PCs = len(levels)
		}
		if req.Tier == 0 {
			req.Tier = daggerheart.PartyTier(levels)
		}
	}
	if req.Tier == 0 {
		req.Tier = 1
	}
	if req.PCs == 0 {
		req.PCs = 4
	}
	rt := daggerheart.Rate(daggerheart.Load(), req.Tier, req.EncounterOptions, req.Foes)
	dndJson(w, map[string]interface{}{"ok": true, "rating": rt, "tier": req.Tier, "pcs": req.PCs})
}

/* SDOC: API
* POST /ttrpg/daggerheart/loot — Roll Daggerheart Loot
	Loot the way the SRD rolls it: a rarity's number of d12s (common 1-2, uncommon 2-3,
	rare 3-4, legendary 4-5), added and read off the items or consumables table, and
	gold in handfuls, bags and chests if asked.

	*Method:* =POST=

	*Body:* ={rarity, kind, count, gold, seed}=; =kind= is =items=, =consumables= or
	=both= (the default); =count= is 0 to 12 (default 1).

	*Response:* ={ok, seed, loot: {rarity, where, gold, finds: [{id, name, kind, text, roll, dice, rarity}]}}=
	EDOC */
func PostTtrpgDaggerheartLoot(w http.ResponseWriter, r *http.Request) {
	AccessControl(&w)
	var req struct {
		Rarity string `json:"rarity"`
		Kind   string `json:"kind"`
		Count  *int   `json:"count"`
		Gold   bool   `json:"gold"`
		Seed   uint64 `json:"seed"`
	}
	if !dndBody(w, r, &req) {
		return
	}
	n := 1
	if req.Count != nil {
		n = *req.Count
	}
	if req.Rarity == "" {
		req.Rarity = "common"
	}
	seed := req.Seed
	if seed == 0 {
		seed = uint64(time.Now().UnixNano())
	}
	loot, err := daggerheart.Load().RollLoot(rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15)), req.Rarity, req.Kind, n, req.Gold)
	if err != nil {
		dndError(w, http.StatusBadRequest, "%s", err.Error())
		return
	}
	dndJson(w, map[string]interface{}{"ok": true, "seed": seed, "loot": loot})
}
