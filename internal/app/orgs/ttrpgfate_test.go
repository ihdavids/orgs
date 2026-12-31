package orgs

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gorilla/mux"
	"github.com/ihdavids/orgs/internal/common"
	"github.com/ihdavids/orgs/internal/common/dnd"
	"github.com/ihdavids/orgs/internal/common/fate"
)

// A Fate character is built through the D&D builder's endpoints (rolled),
// saved with a relative name, read as a party member, played (a hit, a
// recovery, the end of a scene), given a milestone; and the GM's side
// answers.
func TestFateThroughTheBuilder(t *testing.T) {
	dir := t.TempDir()
	config.Server = &common.ServerSettings{OrgDirs: []string{dir}}
	odb = nil
	forgetCampaigns()
	t.Cleanup(func() { odb = nil; forgetCampaigns() })

	p, code := postJson(t, PostDndSession, dnd.NewSessionRequest{Game: "Fate Core", Name: "Wren"})
	if code != 200 || p["game"] != "fate" || p["step"] != "high_concept" {
		t.Fatalf("session: %d %v", code, p)
	}
	for i := 0; i < 20 && p["done"] != true; i++ {
		a := dnd.Answer{Session: p["session"].(string), Step: p["step"].(string), Random: true}
		if p["step"] == "high_concept" {
			a.Random, a.Text = false, "Cat Burglar of the Upper City"
		}
		next, code := postJson(t, PostDndAnswer, a)
		if code != 200 {
			t.Fatalf("%s refused: %v", p["step"], next["error"])
		}
		p = next
	}
	if p["done"] != true || !strings.Contains(p["sheetText"].(string), "Cat Burglar") || !strings.Contains(p["org"].(string), "#+RULESET: fate") {
		t.Fatalf("not done: %v", p)
	}
	saved, code := postJson(t, PostDndSave, dnd.SaveRequest{Session: p["session"].(string), Filename: "wren.org"})
	if code != 200 {
		t.Fatalf("save: %d %v", code, saved)
	}
	file := saved["filename"].(string)
	if file != filepath.Join(dir, "wren.org") {
		t.Errorf("a relative name is under the org directory: %s", file)
	}
	s, ok := readSheet(file)
	if !ok || s.Game != "fate" || s.Ancestry != "Cat Burglar of the Upper City" || s.HP < 2 || s.Stats["peak"] != 4 {
		t.Fatalf("readSheet: %v %+v", ok, s)
	}
	sh := getJson(t, RequestTtrpgSheet, "/ttrpg/sheet?file="+file)
	if sh["game"] != "fate" || sh["sheet"] == nil {
		t.Fatalf("sheet: %v", sh)
	}

	// Every box marked first, so a 2-shift hit takes the mild consequence
	// whatever Physique was rolled.
	out, code := postJson(t, PostTtrpgSheetState, map[string]interface{}{"file": file, "set": map[string]string{"STRESS": "1 2 3 4"}, "rest": "hit",
		"args": map[string]string{"track": "physical", "shifts": "2", "names": "Black Eye"}})
	if code != 200 || !strings.Contains(out["msg"].(string), "2 shifts taken with a mild consequence") {
		t.Fatalf("hit: %d %v", code, out)
	}
	if _, code := postJson(t, PostTtrpgSheetState, map[string]interface{}{"file": file, "set": map[string]string{"SKILLS": "fight=8"}}); code != 400 {
		t.Error("a skill change went through as play state")
	}
	out, code = postJson(t, PostTtrpgSheetState, map[string]interface{}{"file": file, "rest": "recover", "args": map[string]string{"slot": "mild", "name": "Bruised"}})
	if code != 200 {
		t.Fatalf("recover: %d %v", code, out)
	}
	out, code = postJson(t, PostTtrpgSheetState, map[string]interface{}{"file": file, "rest": "scene"})
	if code != 200 || !strings.Contains(out["msg"].(string), "Bruised") {
		t.Fatalf("scene: %d %v", code, out)
	}
	out, _ = postJson(t, PostTtrpgSheetState, map[string]interface{}{"file": file, "set": map[string]string{"POINTS": "1"}, "rest": "spend"})
	if sheet := out["sheet"].(map[string]interface{}); sheet["fatePoints"].(float64) != 0 {
		t.Errorf("spend after set: %v", sheet["fatePoints"])
	}
	after, _ := os.ReadFile(file)
	if !strings.Contains(string(after), ":FATE_POINTS:       0") || strings.Contains(string(after), "Bruised") {
		t.Errorf("state not written:\n%s", after)
	}

	// A minor milestone: the plan asks, then a stunt change is written.
	os.WriteFile(file, append(after, []byte("Met the fence at the docks.\n")...), 0644)
	plan, code := postJson(t, PostDndLevelUp, map[string]interface{}{"filename": file, "answers": map[string][]string{}, "seed": 3})
	if code != 200 || plan["next"].(map[string]interface{})["step"] != "milestone" {
		t.Fatalf("levelup asks: %d %v", code, plan)
	}
	plan, code = postJson(t, PostDndLevelUp, map[string]interface{}{"filename": file, "seed": 3, "commit": true,
		"answers": map[string][]string{"milestone": {"minor"}, "change": {"rename"}, "rename_which": {"trouble"}, "rename_to": {"Hunted by the Guild"}}})
	if code != 200 || plan["done"] != true {
		t.Fatalf("levelup: %d %v", code, plan)
	}
	after, _ = os.ReadFile(file)
	if !strings.Contains(string(after), ":FATE_TROUBLE:      Hunted by the Guild") || !strings.Contains(string(after), ":FATE_MILESTONE_1:") ||
		!strings.Contains(string(after), "Met the fence at the docks.") {
		t.Fatalf("milestone did not write, or lost the notes:\n%s", after)
	}

	sk := getJson(t, func(w http.ResponseWriter, r *http.Request) {
		RequestTtrpgFate(w, mux.SetURLVars(r, map[string]string{"kind": "stunts"}))
	}, "/ttrpg/fate/stunts?skill=stealth")
	if items := sk["items"].([]interface{}); len(items) != 3 || !strings.Contains(sk["notice"].(string), "Evil Hat") {
		t.Fatalf("stunts: %v", sk)
	}
	if r := getJson(t, func(w http.ResponseWriter, r *http.Request) {
		RequestTtrpgFate(w, mux.SetURLVars(r, map[string]string{"kind": "nonsense"}))
	}, "/ttrpg/fate/nonsense"); r["ok"] == true {
		t.Error("an unknown kind answers")
	}
	mk, code := postJson(t, PostTtrpgFateNpc, map[string]interface{}{"kind": "nameless", "quality": "fair", "role": "thug", "count": 3, "seed": 2, "save": "foes.org"})
	if code != 200 || !strings.Contains(mk["text"].(string), "a mob rolling at +2") {
		t.Fatalf("npc: %d %v", code, mk)
	}
	foes, _ := os.ReadFile(filepath.Join(dir, "foes.org"))
	if !strings.Contains(string(foes), "#+RULESET: fate") || !strings.Contains(string(foes), ":FATE_NPC_COUNT: 3") {
		t.Fatalf("npc save:\n%s", foes)
	}
	rt, _ := postJson(t, PostTtrpgFateConflict, map[string]interface{}{"partySize": 3, "partyPeak": 4,
		"foes": []fate.Foe{{Kind: "main", Peak: 5}, {Kind: "nameless", Quality: "fair", Count: 2}}})
	if r := rt["rating"].(map[string]interface{}); r["threat"].(float64) != 5.5 || r["difficulty"] != "overwhelming" {
		t.Fatalf("conflict: %v", rt)
	}
	if _, ok := gameHooksFor("fate"); !ok {
		t.Error("fate is not registered")
	}
	_ = http.StatusOK
}
