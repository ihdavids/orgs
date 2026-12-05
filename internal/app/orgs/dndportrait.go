package orgs

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/ihdavids/orgs/internal/common/dnd"
	dndplug "github.com/ihdavids/orgs/internal/app/orgs/plugs/dnd"
)

/* SDOC: API
* GET /dnd/character/portrait — A Character's Face
	The portrait of one character sheet, for a list of characters: the picture
	its =DND_IMAGE= names (shrunk to =w= pixels wide, 360 by default) or, with
	none or one that cannot be read, the drawing for its race. The crop
	(=DND_IMAGE_FOCUS=, =DND_IMAGE_ZOOM=) is not applied; =/dnd/characters=
	carries it for the page to apply.

	*Method:* =GET=

	*Parameters:* =file= (an org file inside the org directories), =w=
	EDOC */
func RequestDndCharacterPortrait(w http.ResponseWriter, r *http.Request) {
	AccessControl(&w)
	org, ok := insideOrgDirs(strings.TrimSpace(r.URL.Query().Get("file")))
	if !ok || filepath.Ext(org) != ".org" {
		dndError(w, http.StatusBadRequest, "the file has to be an org file inside one of the org directories")
		return
	}
	data, err := os.ReadFile(org)
	if err != nil || !strings.Contains(string(data), "DND_CLASSES") {
		dndError(w, http.StatusNotFound, "%s is not a character sheet", org)
		return
	}
	c, _, err := dndplug.ParseCharacter(string(data))
	if err != nil {
		dndError(w, http.StatusNotFound, "%s", err)
		return
	}
	if ref := dnd.ParseImageRef(c.Image); ref != "" {
		if dnd.ImageIsRemote(ref) {
			if strings.HasPrefix(strings.ToLower(ref), "data:") {
				if servePortraitData(w, ref) {
					return
				}
			} else {
				http.Redirect(w, r, ref, http.StatusFound)
				return
			}
		} else if p := dnd.ImagePath(ref, filepath.Dir(org)); p != "" {
			if info, err := os.Stat(p); err == nil && !info.IsDir() {
				serveThumb(w, r, p)
				return
			}
		}
	}
	// No picture of their own, or one that is not there: their race's.
	if !servePortraitData(w, dnd.DefaultPortrait(c.Race, c.Subrace)) {
		dndError(w, http.StatusNotFound, "no portrait for %s", org)
	}
}

// servePortraitData writes a data uri out as the picture it holds.
func servePortraitData(w http.ResponseWriter, uri string) bool {
	if !strings.HasPrefix(strings.ToLower(uri), "data:") {
		return false
	}
	mt, b, ok := decodeDataURI(uri)
	if !ok || !strings.HasPrefix(mt, "image/") {
		return false
	}
	w.Header().Set("Content-Type", mt)
	if mt == "image/svg+xml" {
		w.Header().Set("Content-Security-Policy", svgPolicy)
	}
	w.Header().Set("Cache-Control", "private, max-age=600")
	w.Write(b)
	return true
}
