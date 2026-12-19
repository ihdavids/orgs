package orgs

import (
	"encoding/json"
	"net/http"

	"github.com/ihdavids/orgs/internal/common"
)

// server.checkboxMark as written in the yaml ("" when unset); read it
// through common.TickMark or common.CheckboxMarkOf.
func checkboxSetting() string {
	if c := Conf(); c != nil && c.Server != nil {
		return c.Server.CheckboxMark
	}
	return ""
}

/* SDOC: API
* GET /editor/settings — The Editor's Settings
	What an editor that changes org text itself (worg's file editor) has to
	write the way the server would. Read again on every request, so a
	reloaded yaml shows at once.

	#+BEGIN_SRC json
	{ "CheckboxMark": "x" }
	#+END_SRC

	=CheckboxMark= is the letter a tick is written with when the list has no
	ticked box yet to follow (=server.checkboxMark=): =X= or =x=.
EDOC */
func RequestEditorSettings(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(common.EditorSettings{CheckboxMark: common.CheckboxMarkOf(checkboxSetting())})
}
