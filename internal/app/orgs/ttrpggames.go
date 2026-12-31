package orgs

// What a game plugs into the shared tabletop endpoints, so a new game is its
// own files and an init(), not a case added to every handler. The older games
// (Daggerheart, Pathfinder, Cosmere) are still called by name where they were
// first wired; Basic Roleplaying, Fate and Blades in the Dark register here.
//
//   - Start, Answer, Save: the character builder behind /dnd/session,
//     /dnd/answer and /dnd/save (the dnd.Prompt protocol). Answer and Save
//     answer false when the session is not one of theirs.
//   - LevelUp: /dnd/levelup for a file of the game (fname resolved).
//   - Sheet: GET /ttrpg/sheet for a file of the game.
//   - State: POST /ttrpg/sheet/state for a file of the game.
//   - Routes: the game's own endpoints (/ttrpg/<id>/...), added by RestApi.
//
// The sheet summary a party or a character list shows is addSheetReader's
// (ttrpg.go), registered from the same init().

import (
	"net/http"
	"sort"

	"github.com/gorilla/mux"
	"github.com/ihdavids/orgs/internal/common/dnd"
)

type gameHooks struct {
	Start   func(w http.ResponseWriter, r *http.Request, req *dnd.NewSessionRequest)
	Answer  func(w http.ResponseWriter, r *http.Request, ans *dnd.Answer) bool
	Save    func(w http.ResponseWriter, r *http.Request, req *dnd.SaveRequest) bool
	LevelUp func(w http.ResponseWriter, req *dndLevelUpRequest, fname string)
	Sheet   func(w http.ResponseWriter, file string)
	State   func(w http.ResponseWriter, req *ttrpgStateRequest)
	Routes  func(api *mux.Router)
}

// ttrpgStateRequest is POST /ttrpg/sheet/state's body. Args carries what a
// game's own moves need beyond the shared fields (Blades' push, Fate's
// concede), so a new game needs no new field here.
type ttrpgStateRequest struct {
	File  string            `json:"file"`
	Set   map[string]string `json:"set"`
	Rest  string            `json:"rest"`
	Moves []string          `json:"moves"`
	DC    int               `json:"dc"`
	Seed  int64             `json:"seed"`
	Split string            `json:"split"`
	Bonus int               `json:"bonus"`
	Args  map[string]string `json:"args"`
}

var registeredGames = map[string]gameHooks{}

// registerGame is called from a game's init(), with its ttrpg id.
func registerGame(id string, h gameHooks) { registeredGames[id] = h }

// gameHooksFor is the hooks of a game id, false for one that registered none.
func gameHooksFor(id string) (gameHooks, bool) {
	h, ok := registeredGames[id]
	return h, ok
}

// gameHookList is every registered game's hooks, in id order (so a session
// lookup is the same on every run).
func gameHookList() []gameHooks {
	ids := make([]string, 0, len(registeredGames))
	for id := range registeredGames {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	out := make([]gameHooks, 0, len(ids))
	for _, id := range ids {
		out = append(out, registeredGames[id])
	}
	return out
}

// registerGameRoutes adds every registered game's own endpoints.
func registerGameRoutes(api *mux.Router) {
	for _, h := range gameHookList() {
		if h.Routes != nil {
			h.Routes(api)
		}
	}
}
