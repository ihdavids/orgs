package orgs

import (
	"encoding/json"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/ihdavids/orgs/internal/common/dnd"
	"github.com/ihdavids/orgs/internal/common/dnd/randgen"
)

// A kept tavern: one heading in taverns.org with its people under it, on the
// roster, tagged with the tavern, linked both ways; and taverns.org is never
// taken for a session.
func TestTavernSave(t *testing.T) {
	_, file := timelineDir(t)
	res, err := randgen.Generate(dnd.NewLibrary(nil).Get(""), randgen.Request{Type: "tavernstory", Seed: 4, Options: map[string]string{"npcs": "2"}})
	if err != nil {
		t.Fatal(err)
	}
	tv := res.Items[0].Data.(randgen.Tavern)
	code, raw := call(t, PostDndTavernSave, "POST", "/", nil, map[string]interface{}{"tavern": tv})
	var ans struct {
		Ok    bool
		File  string
		Line  int
		Names []string
	}
	if json.Unmarshal(raw, &ans); code != 200 || !ans.Ok || len(ans.Names) != 3 {
		t.Fatalf("%d %s", code, raw)
	}
	if ans.File != filepath.Join(filepath.Dir(file), dndTavernFile) {
		t.Errorf("written to %s", ans.File)
	}
	text := read(t, ans.File)
	lines := strings.Split(text, "\n")
	if !strings.HasPrefix(lines[ans.Line], "* "+tv.Name+"  :tavern:"+tv.Slug+":") {
		t.Errorf("line %d is %q", ans.Line, lines[ans.Line])
	}
	for _, s := range []string{"** On the board", "** In the room", "** Gossip", "** Going wrong today", "- Behind the bar :: [[id:"} {
		if !strings.Contains(text, s) {
			t.Errorf("no %q in\n%s", s, text)
		}
	}
	// Each person's id is linked from the tavern page.
	for _, m := range regexp.MustCompile(`(?m)^\*\* .*:npc:`+tv.Slug+`:\n:PROPERTIES:\n:ID:\s+(\S+)`).FindAllStringSubmatch(text, -1) {
		if strings.Count(text, "[[id:"+m[1]+"]") != 1 {
			t.Errorf("%s is not linked from the tavern once", m[1])
		}
	}

	a := readPrep(t, RequestDndPrep, "GET", nil)
	found := 0
	for _, n := range a.Npcs {
		for _, name := range ans.Names {
			if n.Name == name {
				found++
				if n.Props["WHERE"] != tv.Name || !strings.Contains(n.Props["TAVERN"], tv.Name) || !strings.Contains(strings.Join(n.Tags, " "), tv.Slug) {
					t.Errorf("%s: props %v tags %v", name, n.Props, n.Tags)
				}
				if len(n.Fields) < 6 {
					t.Errorf("%s has %d fields", name, len(n.Fields))
				}
			}
		}
	}
	if found != 3 {
		t.Errorf("%d of 3 on the roster", found)
	}
	if !isDndPrepFile(dndTavernFile) {
		t.Errorf("taverns.org would be listed as a session")
	}
}
