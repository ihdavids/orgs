package orgs

// A person's inbox: the org file they file things into to sort later. Chosen
// in worg (its settings menu) and kept per user in the extensions file, as the
// D&D party file is. worg's palette jumps to it, and capture templates name it
// as {{inbox}} - in the target filename or anywhere in the template.

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/ihdavids/orgs/internal/common"
)

func init() {
	common.CapInbox = inboxRelPath
}

// inboxOf is the person's inbox as an absolute path, "" when none is chosen.
func inboxOf(username string) string {
	ext := GetExtensions()
	if ext == nil {
		return ""
	}
	ext.mu.RLock()
	defer ext.mu.RUnlock()
	if u, ok := ext.Users[username]; ok {
		return u.Inbox
	}
	return ""
}

// inboxRelPath answers {{inbox}}: relative to the first org directory, as
// {{daypage}} is, so a capture target reads the same either way.
func inboxRelPath(username string) (string, bool) {
	f := inboxOf(username)
	if f == "" || Conf().Server == nil || len(Conf().Server.OrgDirs) == 0 {
		return "", false
	}
	return relToFirstOrgDir(f)
}

func inboxAnswer(w http.ResponseWriter, status int, res common.InboxAnswer) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(res)
}

func inboxState(username string) common.InboxAnswer {
	f := inboxOf(username)
	res := common.InboxAnswer{Ok: true, File: f}
	if f != "" {
		res.Name, _ = relToFirstOrgDir(f)
		_, err := os.Stat(f)
		res.Exists = err == nil
	}
	return res
}

/* SDOC: API
* GET /ext/inbox — The Person's Inbox
	The org file this person files things into to sort later, chosen in worg.
	Capture templates name it as ={{inbox}}=.

	#+BEGIN_SRC json
	{ "Ok": true, "File": "/home/me/notes/inbox.org", "Name": "inbox.org", "Exists": true }
	#+END_SRC

	=File= is empty when none has been chosen.
EDOC */
func RequestInbox(w http.ResponseWriter, r *http.Request) {
	inboxAnswer(w, http.StatusOK, inboxState(GetUsername(r)))
}

/* SDOC: API
* POST /ext/inbox — Choose The Inbox
	={"File": "inbox.org"}=: an org file inside the org directories, relative to
	the first one or absolute. It need not exist yet; =POST /ext/inbox/open=
	makes it. An empty =File= forgets the choice. Answers as =GET /ext/inbox=.
EDOC */
func PostInbox(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	var req struct{ File string }
	if err := json.Unmarshal(body, &req); err != nil {
		inboxAnswer(w, http.StatusBadRequest, common.InboxAnswer{Msg: err.Error()})
		return
	}
	f := strings.TrimSpace(req.File)
	if f != "" {
		var ok bool
		f, ok = insideOrgDirs(f)
		if !ok || filepath.Ext(f) != ".org" {
			inboxAnswer(w, http.StatusBadRequest, common.InboxAnswer{Msg: "the inbox has to be an org file inside one of the org directories"})
			return
		}
	}
	ext := GetExtensions()
	if ext == nil {
		inboxAnswer(w, http.StatusInternalServerError, common.InboxAnswer{Msg: "no extensions file to remember the choice in"})
		return
	}
	username := GetUsername(r)
	ext.mu.Lock()
	ext.getUser(username).Inbox = f
	err := ext.save()
	ext.mu.Unlock()
	if err != nil {
		inboxAnswer(w, http.StatusInternalServerError, common.InboxAnswer{Msg: err.Error()})
		return
	}
	inboxAnswer(w, http.StatusOK, inboxState(username))
}

/* SDOC: API
* POST /ext/inbox/open — Make Sure The Inbox Is There
	For a client about to open the inbox: makes the file (from =newFileTemplate=,
	titled Inbox) when it is not there yet and answers as =GET /ext/inbox=.
	Not =Ok= when no inbox has been chosen.
EDOC */
func PostInboxOpen(w http.ResponseWriter, r *http.Request) {
	res := inboxState(GetUsername(r))
	if res.File == "" {
		res.Ok = false
		res.Msg = "no inbox chosen yet"
		inboxAnswer(w, http.StatusOK, res)
		return
	}
	if !res.Exists {
		if GetDb().CreateOrgFileFromTemplate(res.File, "Inbox", "") == nil {
			inboxAnswer(w, http.StatusInternalServerError, common.InboxAnswer{File: res.File, Msg: "could not make " + res.File})
			return
		}
		res.Exists = true
	} else if GetDb().FindByFile(res.File) == nil {
		GetDb().ReloadFile(res.File)
	}
	inboxAnswer(w, http.StatusOK, res)
}
