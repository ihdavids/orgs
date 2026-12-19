package orgs

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ihdavids/orgs/internal/common"
)

// Choosing an inbox, opening it (made when missing), and {{inbox}} in a
// capture target and a template answering with it.
func TestInbox(t *testing.T) {
	paths := loadOrg(t, map[string]string{"notes.org": "* Notes\n"})
	dir := filepath.Dir(paths["notes.org"])
	oldDirs, oldExt := Conf().Server.OrgDirs, extensions
	Conf().Server.OrgDirs = []string{dir}
	extensions = &ExtensionsConfig{path: filepath.Join(t.TempDir(), "ext.yaml"), Users: map[string]*UserExt{}}
	t.Cleanup(func() { Conf().Server.OrgDirs, extensions = oldDirs, oldExt })

	call := func(method, path, body string) common.InboxAnswer {
		t.Helper()
		w := httptest.NewRecorder()
		r := httptest.NewRequest(method, path, bytes.NewReader([]byte(body)))
		switch path {
		case "/ext/inbox":
			if method == "GET" {
				RequestInbox(w, r)
			} else {
				PostInbox(w, r)
			}
		case "/ext/inbox/open":
			PostInboxOpen(w, r)
		}
		var res common.InboxAnswer
		if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
			t.Fatalf("%s %s: %v: %s", method, path, err, w.Body.String())
		}
		return res
	}

	if res := call("GET", "/ext/inbox", ""); res.File != "" {
		t.Errorf("nothing chosen yet, got %+v", res)
	}
	if res := call("POST", "/ext/inbox/open", ""); res.Ok {
		t.Errorf("open with nothing chosen should not be Ok: %+v", res)
	}
	if _, ok := common.CapAutoValue("inbox", time.Now(), ""); ok {
		t.Errorf("{{inbox}} answered with nothing chosen")
	}
	if fn, err := common.CapExpandFilename("{{inbox|=inbox.org}}", time.Now(), ""); err != nil || fn != "inbox.org" {
		t.Errorf("the default should stand in for no inbox: %q %v", fn, err)
	}
	if res := call("POST", "/ext/inbox", `{"File": "../elsewhere.org"}`); res.Ok {
		t.Errorf("outside the org dirs should be refused: %+v", res)
	}
	if res := call("POST", "/ext/inbox", `{"File": "inbox.txt"}`); res.Ok {
		t.Errorf("not an org file should be refused: %+v", res)
	}

	res := call("POST", "/ext/inbox", `{"File": "gtd/inbox.org"}`)
	want := filepath.Join(dir, "gtd", "inbox.org")
	if !res.Ok || res.File != want || res.Name != "gtd/inbox.org" || res.Exists {
		t.Fatalf("choose: %+v", res)
	}
	res = call("POST", "/ext/inbox/open", "")
	if !res.Ok || !res.Exists {
		t.Fatalf("open: %+v", res)
	}
	if _, err := os.Stat(want); err != nil {
		t.Errorf("open did not make the file: %v", err)
	}
	if GetDb().FindByFile(want) == nil {
		t.Errorf("the new inbox is not in the database")
	}

	if v, ok := common.CapAutoValue("inbox", time.Now(), ""); !ok || v != "gtd/inbox.org" {
		t.Errorf("{{inbox}} = %q %v", v, ok)
	}
	fn, err := common.CapExpandFilename("{{inbox}}", time.Now(), "")
	if err != nil || fn != "gtd/inbox.org" {
		t.Errorf("target filename {{inbox}} = %q %v (its / must stay)", fn, err)
	}
	if !common.IsCapAutoName("inbox") {
		t.Errorf("inbox should be an auto name")
	}
	saved, _ := os.ReadFile(extensions.path)
	if !strings.Contains(string(saved), "inbox: "+want) {
		t.Errorf("not remembered in the extensions file:\n%s", saved)
	}

	if res := call("POST", "/ext/inbox", `{"File": ""}`); !res.Ok || res.File != "" {
		t.Errorf("forget: %+v", res)
	}
}
