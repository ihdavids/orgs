package orgs

import (
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	"github.com/ihdavids/orgs/internal/common"
	"gopkg.in/yaml.v2"
)

func TestDndSharedPathYaml(t *testing.T) {
	for _, c := range []struct {
		in   string
		want []string
	}{
		{`dndSharedPath: "/a/common"`, []string{"/a/common"}},
		{"dndSharedPath:\n  - /a/common\n  - /a\n", []string{"/a/common", "/a"}},
		{`dndSharedPath: ""`, nil},
		{`other: 1`, nil},
	} {
		var s common.ServerSettings
		if err := yaml.Unmarshal([]byte(c.in), &s); err != nil {
			t.Fatalf("%q: %v", c.in, err)
		}
		if len(s.DndSharedPath) != len(c.want) {
			t.Fatalf("%q: got %v, want %v", c.in, s.DndSharedPath, c.want)
		}
		for i := range c.want {
			if s.DndSharedPath[i] != c.want[i] {
				t.Fatalf("%q: got %v, want %v", c.in, s.DndSharedPath, c.want)
			}
		}
	}
}

// Several shared folders: each one's tokens are listed, a path in two is the
// first's, and @shared/ paths are found in whichever folder has them.
func TestDndSharedPathSeveral(t *testing.T) {
	root := t.TempDir()
	notes := filepath.Join(root, "notes")
	common1 := filepath.Join(root, "dnd", "common")
	dnd := filepath.Join(root, "dnd")
	write := func(p, s string) {
		t.Helper()
		os.MkdirAll(filepath.Dir(p), 0755)
		if err := os.WriteFile(p, []byte(s), 0644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(notes, "map.org"), "* Map\n")
	write(filepath.Join(common1, "tokens", "goblin.png"), "first")
	write(filepath.Join(common1, "tokens", "both.png"), "first")
	write(filepath.Join(dnd, "tokens", "wolf.png"), "second")
	write(filepath.Join(dnd, "tokens", "both.png"), "second")

	oldDirs, oldShared := Conf().Server.OrgDirs, Conf().Server.DndSharedPath
	Conf().Server.OrgDirs = []string{notes, dnd}
	Conf().Server.DndSharedPath = common.PathList{common1, dnd}
	t.Cleanup(func() { Conf().Server.OrgDirs, Conf().Server.DndSharedPath = oldDirs, oldShared })

	q := url.Values{"file": {filepath.Join(notes, "map.org")}, "folder": {"tokens"}}
	rec := httptest.NewRecorder()
	RequestDndDungeonPictures(rec, httptest.NewRequest("GET", "/dnd/dungeon/pictures?"+q.Encode(), nil))
	var got struct {
		Ok       bool
		Shared   bool
		Pictures []showPicture
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || !got.Ok || !got.Shared {
		t.Fatalf("listing: %v %s", err, rec.Body.String())
	}
	paths := map[string]int{}
	for _, p := range got.Pictures {
		paths[p.Path]++
	}
	for _, want := range []string{"@shared/tokens/goblin.png", "@shared/tokens/wolf.png", "@shared/tokens/both.png"} {
		if paths[want] != 1 {
			t.Errorf("%s listed %d times: %v", want, paths[want], paths)
		}
	}

	for rel, want := range map[string]string{
		"@shared/tokens/goblin.png": filepath.Join(common1, "tokens", "goblin.png"),
		"@shared/tokens/wolf.png":   filepath.Join(dnd, "tokens", "wolf.png"),
		"@shared/tokens/both.png":   filepath.Join(common1, "tokens", "both.png"),
	} {
		p, _, ok := resolveShow("", "tokens", rel)
		if !ok || p != want {
			t.Errorf("%s: got %q %v, want %q", rel, p, ok, want)
		}
	}
	// Not in any: the first's, so the caller answers "no picture".
	if p, _, ok := resolveShow("", "tokens", "@shared/tokens/none.png"); !ok || p != filepath.Join(common1, "tokens", "none.png") {
		t.Errorf("missing: got %q %v", p, ok)
	}
	if d, ok := sharedDir(); !ok || d != common1 {
		t.Errorf("first shared folder: %q", d)
	}
}
