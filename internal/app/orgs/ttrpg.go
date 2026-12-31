package orgs

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/ihdavids/orgs/internal/common/ttrpg"
)

// Games: which tabletop game a file is played under. One keyword names it in
// any file - a campaign, a map, a character sheet:
//
//	#+RULESET: daggerheart
//
// A map that names none is played under the campaign whose areas list it; a
// character sheet under the campaign whose party lists it; anything else is
// ttrpg.Default (D&D 5e), so every file written before there were games keeps
// its meaning. The campaign is the hub: its game reaches its areas, maps,
// party, the DM screen and the generators opened from it.

// The game a file's own preamble names, "" when it names none.
func ownGame(lines []string) string {
	kw, _, _ := preamble(lines)
	return ttrpg.Normalize(kw["RULESET"])
}

// gameOf is the game a file says it is played under, else its campaign's,
// else the default.
func gameOf(file string) string {
	if g := ownGame(headerLines(file)); g != "" {
		return g
	}
	if c, ok := campaignOf(file); ok && c.Game != "" {
		return c.Game
	}
	return ttrpg.Default
}

// ---- which campaign a file belongs to ------------------------------------

// campaignRef is a campaign as the files it gathers see it.
type campaignRef struct {
	File  string `json:"file"`
	Title string `json:"title"`
	Icon  string `json:"icon"`
	Game  string `json:"game"`
	Setting string `json:"setting,omitempty"` // the game's world, when the campaign names one
	Area  string `json:"area,omitempty"` // the area a map is in
}

var campIdx struct {
	sync.Mutex
	at     time.Time
	byFile map[string]campaignRef // a map's or a party member's file → its campaign
	all    []campaign
}

// campaignsNow reads every campaign, at most once every few seconds: a DM
// screen asks on every map it opens, and a walk of the org directories is not
// free. A campaign write forgets it at once (forgetCampaigns).
func campaignsNow() ([]campaign, map[string]campaignRef) {
	campIdx.Lock()
	defer campIdx.Unlock()
	if campIdx.byFile != nil && time.Since(campIdx.at) < 4*time.Second {
		return campIdx.all, campIdx.byFile
	}
	all := []campaign{}
	by := map[string]campaignRef{}
	walkOrg(func(p string) {
		kw, _, _ := preamble(headerLines(p))
		if !isCampaignHeader(kw) {
			return
		}
		c, ok := readCampaign(p, fileLinesFresh(p))
		if !ok {
			return
		}
		all = append(all, c)
		ref := campaignRef{File: c.File, Title: c.Title, Icon: c.Icon, Game: c.Game, Setting: c.Setting}
		for _, a := range c.Areas {
			for _, m := range a.Maps {
				if _, seen := by[m.File]; !seen {
					r := ref
					r.Area = a.Name
					by[m.File] = r
				}
			}
		}
		for _, m := range c.Party {
			if _, seen := by[m.File]; !seen {
				by[m.File] = ref
			}
		}
	})
	campIdx.all, campIdx.byFile, campIdx.at = all, by, time.Now()
	return all, by
}

func forgetCampaigns() {
	campIdx.Lock()
	campIdx.byFile = nil
	campIdx.Unlock()
}

// campaignOf is the campaign a map or character file belongs to.
func campaignOf(file string) (campaignRef, bool) {
	_, by := campaignsNow()
	r, ok := by[filepath.Clean(file)]
	return r, ok
}

// campaignNamed is a campaign by its file.
func campaignNamed(file string) (campaign, bool) {
	all, _ := campaignsNow()
	file = filepath.Clean(file)
	for _, c := range all {
		if c.File == file {
			return c, true
		}
	}
	return campaign{}, false
}

// ---- character sheets of every game --------------------------------------

// sheetSummary is one character, whatever the game: what the characters
// window, a campaign's party and the DM screen's tracker need of a sheet.
type sheetSummary struct {
	Game      string         `json:"game"`
	Name      string         `json:"name"`
	Player    string         `json:"player,omitempty"`
	Level     int            `json:"level"`
	Ancestry  string         `json:"race"`  // race, ancestry, heritage
	Class     string         `json:"class"` // the class line ("Wizard 3", "Bard · Troubadour")
	Background string        `json:"background,omitempty"`
	HP        int            `json:"hp"`
	HPCurrent int            `json:"hpCurrent"`
	Defense   int            `json:"ac"` // AC, Evasion, Physical defense
	Init      int            `json:"init"`
	Passive   int            `json:"passive,omitempty"`
	Health    string         `json:"health,omitempty"`
	// Stats are the game's other numbers by ttrpg.Stat id (stress, focus,
	// thresholds): the tracker shows the ones its game lists.
	Stats map[string]int `json:"stats,omitempty"`
}

// sheetReader reads a file as one game's character sheet; false when it is
// not one. Each game's package adds its reader in an init() (dndgames.go and
// beside each game's endpoints).
type sheetReader func(file string, data string) (sheetSummary, bool)

var sheetReaders = map[string]sheetReader{}

func addSheetReader(game string, r sheetReader) { sheetReaders[game] = r }

// readSheet is the character in a file, whichever game it is.
func readSheet(file string) (sheetSummary, bool) {
	b, err := os.ReadFile(file)
	if err != nil {
		return sheetSummary{}, false
	}
	return readSheetData(file, string(b))
}

// readSheetData is readSheet on a file's text already read.
func readSheetData(file, data string) (sheetSummary, bool) {
	// A sheet that names its game is read only as that one.
	if g := ownGame(headerLinesOf(data)); g != "" {
		if r, ok := sheetReaders[g]; ok {
			return r(file, data)
		}
		return sheetSummary{}, false
	}
	for _, g := range ttrpg.Ids() {
		if r, ok := sheetReaders[g]; ok {
			if s, ok := r(file, data); ok {
				return s, true
			}
		}
	}
	return sheetSummary{}, false
}

// The lines above the first heading of a text.
func headerLinesOf(data string) []string {
	out := []string{}
	for _, l := range strings.SplitN(data, "\n", 400) {
		if cpHeadingRe.MatchString(l) {
			break
		}
		out = append(out, l)
	}
	return out
}

/* SDOC: API
* GET /ttrpg/systems — The Games
	Every tabletop game orgs knows: what a campaign may name with =#+RULESET:=, and what the
	shared tools need of each - how a fight takes turns (=initiative=, =spotlight=, =phases=),
	the dice of a test, what an attack is rolled against, the conditions a creature can carry
	(=valued= ones carry a number), the stats the tracker shows, the coins, the GM's resource
	and the licence notice its material carries. =ready= says its character engine is built.

	*Method:* =GET=

	*Response:* ={ok, default, systems: [{id, name, short, icon, colour, publisher, tagline,
	notice, turns, actions, dice, defense, initiative, foe, stats, conditions, coins, levels, gm,
	setting, ready}]}=
	EDOC */
func RequestTtrpgSystems(w http.ResponseWriter, r *http.Request) {
	AccessControl(&w)
	dndJson(w, map[string]interface{}{"ok": true, "default": ttrpg.Default, "systems": ttrpg.All()})
}

/* SDOC: API
* GET /ttrpg/context — What a File Is Played Under
	The game a map, character sheet or campaign is played under, and the campaign it belongs to:
	its own =#+RULESET:= first, then the campaign whose areas list the map (or whose party lists
	the character), then the default game. The DM screen asks this for the map it opens, and every
	tool it opens follows the answer.

	*Method:* =GET=

	*Query Parameters:* =file= (an org file inside the org directories).

	*Response:* ={ok, game, system, campaign: {file, title, icon, game, area}}=, =campaign= absent
	when the file belongs to none (a campaign file is its own).
	EDOC */
func RequestTtrpgContext(w http.ResponseWriter, r *http.Request) {
	AccessControl(&w)
	f, ok := insideOrgDirs(strings.TrimSpace(r.URL.Query().Get("file")))
	if !ok {
		dndError(w, http.StatusBadRequest, "the file has to be inside one of the org directories")
		return
	}
	f = strings.TrimSuffix(f, ".dungeon.json")
	if !strings.HasSuffix(f, ".org") {
		f += ".org"
	}
	out := map[string]interface{}{"ok": true}
	game := ""
	if c, ok := campaignNamed(f); ok {
		out["campaign"] = campaignRef{File: c.File, Title: c.Title, Icon: c.Icon, Game: c.Game, Setting: c.Setting}
		game = c.Game
	} else {
		game = ownGame(headerLines(f))
		if c, ok := campaignOf(f); ok {
			out["campaign"] = c
			if game == "" {
				game = c.Game
			}
		}
	}
	if game == "" {
		game = ttrpg.Default
	}
	out["game"], out["system"] = game, ttrpg.Of(game)
	dndJson(w, out)
}
