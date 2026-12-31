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

// A BRP character is built through the D&D builder's endpoints (every step
// rolled), saved under a relative name, read as a party member, hurt,
// healed, ticked and improved; and the GM's side answers.
func TestBrpThroughTheBuilder(t *testing.T) {
	dir := t.TempDir()
	config.Server = &common.ServerSettings{OrgDirs: []string{dir}}
	odb = nil
	forgetCampaigns()
	t.Cleanup(func() { odb = nil; forgetCampaigns() })

	p, code := postJson(t, PostDndSession, dnd.NewSessionRequest{Game: "brp", Name: "Wren Calder"})
	if code != 200 || p["game"] != "brp" || p["step"] != "concept" {
		t.Fatalf("session: %d %v", code, p)
	}
	for i := 0; i < 30 && p["done"] != true; i++ {
		next, code := postJson(t, PostDndAnswer, dnd.Answer{Session: p["session"].(string), Step: p["step"].(string), Random: true})
		if code != 200 {
			t.Fatalf("%s refused: %v", p["step"], next["error"])
		}
		p = next
	}
	if p["done"] != true || !strings.Contains(p["sheetText"].(string), "Wren Calder") {
		t.Fatalf("not done: %v", p)
	}
	saved, code := postJson(t, PostDndSave, dnd.SaveRequest{Session: p["session"].(string), Filename: "wren.org"})
	if code != 200 {
		t.Fatalf("save: %d %v", code, saved)
	}
	file := saved["filename"].(string)
	if file != filepath.Join(dir, "wren.org") {
		t.Errorf("saved at %s, not under the org directory", file)
	}
	s, ok := readSheet(file)
	if !ok || s.Game != "brp" || s.HP < 6 || s.Init == 0 || s.Stats["str"] == 0 {
		t.Fatalf("readSheet: %v %+v", ok, s)
	}
	sh := getJson(t, RequestTtrpgSheet, "/ttrpg/sheet?file="+file)
	if sh["game"] != "brp" {
		t.Fatalf("sheet: %v", sh)
	}

	out, code := postJson(t, PostTtrpgSheetState, map[string]interface{}{"file": file, "rest": "hurt", "args": map[string]string{"damage": "40", "armor": "0", "wound": "broken leg"}})
	if code != 200 || !strings.Contains(out["msg"].(string), "major wound") {
		t.Fatalf("hurt: %d %v", code, out)
	}
	data, _ := os.ReadFile(file)
	if !strings.Contains(string(data), ":BRP_MAJOR_WOUNDS: broken leg") {
		t.Errorf("wound not written:\n%s", data)
	}
	if _, code := postJson(t, PostTtrpgSheetState, map[string]interface{}{"file": file, "set": map[string]string{"CHARS": "str=18"}}); code != 400 {
		t.Errorf("a characteristic changed as play state")
	}
	out, code = postJson(t, PostTtrpgSheetState, map[string]interface{}{"file": file, "set": map[string]string{"DAMAGE": "2", "CHECKS": "spot, dodge", "PP_SPENT": "3"}})
	if code != 200 {
		t.Fatalf("set: %d %v", code, out)
	}
	out, _ = postJson(t, PostTtrpgSheetState, map[string]interface{}{"file": file, "rest": "night", "seed": 3})
	if !strings.Contains(out["msg"].(string), "3 power points") {
		t.Errorf("night: %v", out)
	}
	os.WriteFile(file, []byte(strings.Replace(brpReadString(t, file), "** Notes\n", "** Notes\nOwes the harbourmaster.\n", 1)), 0644)

	plan, code := postJson(t, PostDndLevelUp, map[string]interface{}{"filename": file, "answers": map[string][]string{}, "seed": 7, "commit": true})
	if code != 200 || plan["done"] == true || plan["next"].(map[string]interface{})["step"] != "experience" {
		t.Fatalf("levelup asks: %d %v", code, plan)
	}
	plan, code = postJson(t, PostDndLevelUp, map[string]interface{}{"filename": file, "answers": map[string][]string{"experience": {"3"}}, "seed": 7, "commit": true})
	if code != 200 || plan["done"] != true || len(plan["gained"].([]interface{})) != 2 {
		t.Fatalf("levelup: %d %v", code, plan)
	}
	after := brpReadString(t, file)
	if !regexp.MustCompile(`:BRP_SESSIONS:\s+1\n`).MatchString(after) || !strings.Contains(after, "Owes the harbourmaster.") ||
		regexp.MustCompile(`:BRP_CHECKS:[ \t]+\S`).MatchString(after) {
		t.Fatalf("experience did not write, or lost the notes:\n%s", after)
	}
	if _, code := postJson(t, PostDndLevelUp, map[string]interface{}{"filename": file, "seed": 7}); code != 400 {
		t.Errorf("experience with nothing ticked went through")
	}

	cr := getJson(t, func(w http.ResponseWriter, r *http.Request) {
		RequestTtrpgBrp(w, mux.SetURLVars(r, map[string]string{"kind": "creatures"}))
	}, "/ttrpg/brp/creatures?kind=beast&tier=1")
	if items := cr["items"].([]interface{}); len(items) == 0 || cr["notice"] == "" {
		t.Fatalf("creatures: %v", cr)
	}
	lv := getJson(t, func(w http.ResponseWriter, r *http.Request) {
		RequestTtrpgBrp(w, mux.SetURLVars(r, map[string]string{"kind": "levels"}))
	}, "/ttrpg/brp/levels?chance=45")
	if l := lv["items"].([]interface{})[0].(map[string]interface{}); l["critical"].(float64) != 3 || l["special"].(float64) != 9 {
		t.Errorf("levels: %v", lv)
	}
	rt, _ := postJson(t, PostTtrpgBrpEncounter, map[string]interface{}{
		"party": []map[string]interface{}{{"name": "a", "hp": 13, "chance": 50, "damage": 5.5}, {"name": "b", "hp": 13, "chance": 50, "damage": 5.5}},
		"foes":  []map[string]interface{}{{"name": "c", "hp": 13, "chance": 50, "damage": 5.5, "count": 3}}})
	if r := rt["rating"].(map[string]interface{}); r["ratio"].(float64) != 1.5 || r["difficulty"] != "hard" {
		t.Fatalf("encounter: %v", rt)
	}
	mk, code := postJson(t, PostTtrpgBrpCreature, map[string]interface{}{"kind": "monster", "tier": 3, "seed": 4, "save": "foes.org"})
	foes, _ := os.ReadFile(filepath.Join(dir, "foes.org"))
	if code != 200 || !strings.Contains(string(foes), ":creature:") || !strings.Contains(string(foes), ":BRP_TIER: 3") ||
		!strings.Contains(string(foes), "#+RULESET: brp") {
		t.Fatalf("creature: %d %v\n%s", code, mk, foes)
	}
}

func brpReadString(t *testing.T, f string) string {
	t.Helper()
	b, err := os.ReadFile(f)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
