package orgs

import (
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/gorilla/mux"
	"github.com/ihdavids/orgs/internal/common"
	"github.com/ihdavids/orgs/internal/common/dnd"
)

// A scoundrel and a crew are built through the shared builder endpoints
// (found through ttrpggames.go's table), saved, read as sheets, played
// (harm, stress, downtime), advanced; the GM's endpoints answer.
func TestBitdThroughTheBuilder(t *testing.T) {
	dir := t.TempDir()
	config.Server = &common.ServerSettings{OrgDirs: []string{dir}}
	odb = nil
	forgetCampaigns()
	t.Cleanup(func() { odb = nil; forgetCampaigns() })

	build := func(kind string, pick map[string][]string) string {
		p, code := postJson(t, PostDndSession, dnd.NewSessionRequest{Game: "blades in the dark"})
		if code != 200 || p["game"] != "bitd" || p["step"] != "start" {
			t.Fatalf("session: %d %v", code, p)
		}
		for i := 0; i < 30 && p["done"] != true; i++ {
			step := p["step"].(string)
			a := dnd.Answer{Session: p["session"].(string), Step: step, Random: true}
			if step == "start" {
				a.Random, a.Values = false, []string{kind}
			}
			if v, ok := pick[step]; ok {
				a.Random, a.Values = false, v
			}
			next, code := postJson(t, PostDndAnswer, a)
			if code != 200 {
				t.Fatalf("%s refused: %v", step, next["error"])
			}
			p = next
		}
		if p["done"] != true {
			t.Fatalf("not done: %v", p)
		}
		saved, code := postJson(t, PostDndSave, dnd.SaveRequest{Session: p["session"].(string)})
		if code != 200 {
			t.Fatalf("save: %d %v", code, saved)
		}
		return saved["filename"].(string)
	}
	file := build("character", map[string][]string{"playbook": {"bruiser"}, "name": {"Garrick Slate"}})
	crewFile := build("crew", map[string][]string{"crew": {"shades"}, "name": {"The Brass Moths"}})
	if !strings.HasPrefix(file, filepath.Join(dir, "characters")) || !strings.HasPrefix(crewFile, filepath.Join(dir, "crews")) {
		t.Errorf("saved as %s and %s", file, crewFile)
	}
	s, ok := readSheet(file)
	if !ok || s.Game != "bitd" || s.HP != 9 || s.HPCurrent != 9 || s.Class != "Bruiser" || s.Stats["skirmish"] < 2 {
		t.Fatalf("readSheet: %v %+v", ok, s)
	}
	if cs, ok := readSheet(crewFile); !ok || cs.Stats["crew"] != 1 {
		t.Fatalf("crew readSheet: %v %+v", ok, cs)
	}

	// Join the crew; the crew's sheet lists the member.
	if out, code := postJson(t, PostTtrpgSheetState, map[string]interface{}{"file": file, "set": map[string]string{"CREW_FILE": "../crews/the-brass-moths.org"}}); code != 200 {
		t.Fatalf("crew file: %v", out)
	}
	sh := getJson(t, RequestTtrpgSheet, "/ttrpg/sheet?file="+crewFile)
	if sh["kind"] != "crew" || len(sh["members"].([]interface{})) != 1 {
		t.Fatalf("crew sheet: %v", sh)
	}
	sh = getJson(t, RequestTtrpgSheet, "/ttrpg/sheet?file="+file)
	if sh["kind"] != "character" || sh["crew"] == nil {
		t.Fatalf("sheet: %v", sh)
	}

	// Play: harm moves up a full row, stress, a trauma, downtime.
	state := func(body map[string]interface{}) map[string]interface{} {
		body["file"] = file
		out, code := postJson(t, PostTtrpgSheetState, body)
		if code != 200 {
			t.Fatalf("state %v: %d %v", body, code, out)
		}
		return out
	}
	state(map[string]interface{}{"rest": "harm", "args": map[string]string{"level": "2", "text": "Deep cut"}})
	state(map[string]interface{}{"rest": "harm", "args": map[string]string{"level": "2", "text": "Concussion"}})
	out := state(map[string]interface{}{"rest": "harm", "args": map[string]string{"level": "2", "text": "Shot"}})
	if !strings.Contains(out["msg"].(string), "level 3") {
		t.Errorf("a third moderate harm: %v", out["msg"])
	}
	state(map[string]interface{}{"set": map[string]string{"STRESS": "9"}})
	state(map[string]interface{}{"rest": "trauma", "args": map[string]string{"trauma": "Reckless"}})
	state(map[string]interface{}{"rest": "recover", "args": map[string]string{"dice": "3"}, "seed": 4})
	if _, code := postJson(t, PostTtrpgSheetState, map[string]interface{}{"file": file, "set": map[string]string{"ACTIONS": "wreck=4"}}); code != 400 {
		t.Errorf("an action rating went through as play state")
	}
	data, _ := os.ReadFile(file)
	if !regexp.MustCompile(`:BITD_STRESS:\s+0\n`).Match(data) || !strings.Contains(string(data), ":BITD_TRAUMA:") ||
		!strings.Contains(string(data), "Reckless") || !strings.Contains(string(data), "3:Shot") {
		t.Errorf("after play:\n%s", data)
	}

	// An advance: refused with no full track, then a dot in Prowess.
	if _, code := postJson(t, PostDndLevelUp, map[string]interface{}{"filename": file, "commit": true}); code != 400 {
		t.Errorf("an advance with no full track was not refused")
	}
	state(map[string]interface{}{"rest": "xp", "args": map[string]string{"track": "prowess", "n": "6"}})
	os.WriteFile(file, []byte(strings.Replace(bitdRead(t, file), "** Notes\n", "** Notes\nOwes Hesk.\n", 1)), 0644)
	plan, code := postJson(t, PostDndLevelUp, map[string]interface{}{"filename": file, "commit": true, "seed": 3,
		"answers": map[string][]string{"track": {"prowess"}, "dot": {"wreck"}}})
	after := bitdRead(t, file)
	if code != 200 || plan["done"] != true || !strings.Contains(after, "wreck=1") || !strings.Contains(after, "Owes Hesk.") ||
		!regexp.MustCompile(`:BITD_ADVANCES:\s+1\n`).MatchString(after) {
		t.Fatalf("advance: %d %v\n%s", code, plan, after)
	}

	// The crew: heat to a wanted level, a payoff, its xp spent (stash to members).
	cs := func(body map[string]interface{}) map[string]interface{} {
		body["file"] = crewFile
		out, code := postJson(t, PostTtrpgSheetState, body)
		if code != 200 {
			t.Fatalf("crew state %v: %d %v", body, code, out)
		}
		return out
	}
	cs(map[string]interface{}{"rest": "heat", "args": map[string]string{"heat": "6", "killing": "t", "war": "t"}})
	out = cs(map[string]interface{}{"rest": "entanglement", "seed": 2})
	if !strings.Contains(out["msg"].(string), "Entanglement") {
		t.Errorf("entanglement: %v", out)
	}
	cs(map[string]interface{}{"set": map[string]string{"XP": "8"}})
	plan, code = postJson(t, PostDndLevelUp, map[string]interface{}{"filename": crewFile, "commit": true,
		"answers": map[string][]string{"advance": {"upgrades"}, "upgrades": {"vault"}}})
	crewData := bitdRead(t, crewFile)
	if code != 200 || plan["done"] != true || !strings.Contains(crewData, "vault=2") || !regexp.MustCompile(`:BITD_WANTED:\s+1\n`).MatchString(crewData) {
		t.Fatalf("crew advance: %d %v\n%s", code, plan, crewData)
	}
	if !regexp.MustCompile(`:BITD_STASH:\s+2\n`).MatchString(bitdRead(t, file)) {
		t.Errorf("a crew advance at Tier 0 gives each member 2 stash:\n%s", bitdRead(t, file))
	}

	// The GM's side.
	list := getJson(t, func(w http.ResponseWriter, r *http.Request) {
		RequestTtrpgBitd(w, mux.SetURLVars(r, map[string]string{"kind": "classes"}))
	}, "/ttrpg/bitd/classes")
	if items := list["items"].([]interface{}); len(items) != 7 || list["notice"] == "" {
		t.Fatalf("playbooks: %v", list)
	}
	roll, _ := postJson(t, PostTtrpgBitdRoll, map[string]interface{}{"kind": "entanglement", "crew": crewFile, "seed": 5})
	if g := roll["roll"].(map[string]interface{}); !strings.HasPrefix(g["band"].(string), "heat 0-3") {
		t.Errorf("entanglement for the crew (heat 0 after the wanted level): %v", roll)
	}
	zero := 0
	roll, _ = postJson(t, PostTtrpgBitdRoll, map[string]interface{}{"kind": "action", "dice": zero, "position": "desperate", "seed": 5})
	if g := roll["roll"].(map[string]interface{}); len(g["roll"].(map[string]interface{})["dice"].([]interface{})) != 2 || roll["xp"] != true {
		t.Errorf("a zero-dice desperate roll: %v", roll)
	}
	mk, code := postJson(t, PostTtrpgBitdNpc, map[string]interface{}{"kind": "threat", "threat": "gang", "tier": 2, "seed": 4, "save": "threats.org"})
	threats, _ := os.ReadFile(filepath.Join(dir, "threats.org"))
	if code != 200 || !strings.Contains(string(threats), ":threat:") || !strings.Contains(string(threats), "#+RULESET: bitd") {
		t.Fatalf("threat: %d %v\n%s", code, mk, threats)
	}
	mk, _ = postJson(t, PostTtrpgBitdNpc, map[string]interface{}{"kind": "seed", "crew": "knives", "seed": 4})
	if mk["text"] == "" || mk["score"] == nil {
		t.Errorf("seed: %v", mk)
	}
}

func bitdRead(t *testing.T, f string) string {
	t.Helper()
	b, err := os.ReadFile(f)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
