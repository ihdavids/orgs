package orgs

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ihdavids/orgs/internal/common"
)

// Two org directories: a file in the second resolves its links, serves its
// pictures and is found by name in its own directory, not the first.
func TestTwoOrgDirs(t *testing.T) {
	a, b := filepath.Join(t.TempDir(), "home"), filepath.Join(t.TempDir(), "work")
	for _, d := range []string{a, filepath.Join(b, "img"), filepath.Join(b, "sub")} {
		os.MkdirAll(d, 0755)
	}
	old := Conf().Server.OrgDirs
	Conf().Server.OrgDirs = []string{a, b}
	t.Cleanup(func() { Conf().Server.OrgDirs = old })

	os.WriteFile(filepath.Join(a, "plan.org"), []byte("* Home plan\n"), 0644)
	plan := filepath.Join(b, "sub", "plan.org")
	os.WriteFile(plan, []byte("* Work plan\n[[file:img/p.png]]\n"), 0644)
	os.WriteFile(filepath.Join(b, "img", "p.png"), []byte("PNG"), 0644)
	GetDb().LoadFile(filepath.Join(a, "plan.org"))
	GetDb().LoadFile(plan)
	t.Cleanup(func() {
		GetDb().UnloadFile(filepath.Join(a, "plan.org"))
		GetDb().UnloadFile(plan)
	})

	// The picture is named relative to the work root, from a file below it.
	if got := mediaURL("img/p.png", plan); got != "/images/~1/img/p.png" {
		t.Errorf("mediaURL = %q", got)
	}
	// And served from there.
	w := httptest.NewRecorder()
	orgMediaHandler().ServeHTTP(w, httptest.NewRequest("GET", "/images/~1/img/p.png", nil))
	if w.Code != 200 || w.Body.String() != "PNG" {
		t.Errorf("serve ~1: %d %q", w.Code, w.Body.String())
	}
	// An unmarked path is looked for in every directory.
	w = httptest.NewRecorder()
	orgMediaHandler().ServeHTTP(w, httptest.NewRequest("GET", "/images/img/p.png", nil))
	if w.Code != 200 {
		t.Errorf("serve unmarked: %d", w.Code)
	}
	w = httptest.NewRecorder()
	orgMediaHandler().ServeHTTP(w, httptest.NewRequest("GET", "/images/~7/img/p.png", nil))
	if w.Code != 404 {
		t.Errorf("unknown directory: %d", w.Code)
	}

	// Found by its label and by its path under its own directory.
	if f := GetDb().FindByFile("work/sub/plan.org"); f == nil || f.Filename != plan {
		t.Errorf("by label: %v", f)
	}
	if f := GetDb().FindByFile("sub/plan.org"); f == nil || f.Filename != plan {
		t.Errorf("by path under its dir: %v", f)
	}
	if got := GetDb().GetFilepath("sub/plan.org"); got != plan {
		t.Errorf("GetFilepath = %q", got)
	}

	// Pasted pictures go beside the file's own org directory.
	if d, err := imageDir(plan); err != nil || !strings.HasPrefix(d, b) {
		t.Errorf("imageDir = %q %v", d, err)
	}

	w = httptest.NewRecorder()
	RequestOrgDirs(w, httptest.NewRequest("GET", "/orgdirs", nil))
	var dirs []common.OrgDir
	json.Unmarshal(w.Body.Bytes(), &dirs)
	if len(dirs) != 2 || dirs[1].Name != "work" || dirs[1].Media != "/images/~1/" || dirs[1].Files != 1 || dirs[0].Files != 1 {
		t.Errorf("/orgdirs = %s", w.Body.String())
	}
}
