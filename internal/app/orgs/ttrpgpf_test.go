package orgs

import (
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/gorilla/mux"
	"github.com/ihdavids/orgs/internal/common"
	"github.com/ihdavids/orgs/internal/common/dnd"
)

// A Pathfinder character is built through the D&D builder's endpoints,
// saved, read as a party member, played, rested and levelled; and the GM's
// side answers.
func TestPathfinderThroughTheBuilder(t *testing.T) {
	dir := t.TempDir()
	config.Server = &common.ServerSettings{OrgDirs: []string{dir}}
	odb = nil
	forgetCampaigns()
	t.Cleanup(func() { odb = nil; forgetCampaigns() })

	p, code := postJson(t, PostDndSession, dnd.NewSessionRequest{Game: "pathfinder", Name: "Kyra"})
	if code != 200 || p["game"] != "pf2e" || p["step"] != "ancestry" {
		t.Fatalf("session: %d %v", code, p)
	}
	bad, code := postJson(t, PostDndAnswer, dnd.Answer{Session: p["session"].(string), Step: "ancestry", Values: []string{"tiefling"}})
	if code != 400 || bad["error"] == "" {
		t.Fatalf("tiefling was taken: %d %v", code, bad)
	}
	for i := 0; i < 60 && p["done"] != true; i++ {
		a := pfAnswerFor(p)
		if p["step"] == "class" {
			a.Values = []string{"cleric"}
		}
		next, code := postJson(t, PostDndAnswer, a)
		if code != 200 {
			t.Fatalf("%s refused: %v", p["step"], next["error"])
		}
		p = next
	}
	if p["done"] != true || !strings.Contains(p["sheetText"].(string), "Divine spells") {
		t.Fatalf("not done: %v", p)
	}
	saved, code := postJson(t, PostDndSave, dnd.SaveRequest{Session: p["session"].(string), Filename: "kyra.org"})
	if code != 200 {
		t.Fatalf("save: %d %v", code, saved)
	}
	file := saved["filename"].(string)
	if s, ok := readSheet(file); !ok || s.Game != "pf2e" || s.Defense < 14 || s.Stats["spellDC"] < 15 {
		t.Fatalf("readSheet: %v %+v", ok, s)
	}
	sh := getJson(t, RequestTtrpgSheet, "/ttrpg/sheet?file="+file)
	if sh["game"] != "pf2e" {
		t.Fatalf("sheet: %v", sh)
	}

	out, code := postJson(t, PostTtrpgSheetState, map[string]interface{}{"file": file, "set": map[string]string{"DAMAGE": "6", "CONDITIONS": "frightened 1", "SLOTS_USED": "1:1"}})
	if code != 200 || out["sheet"].(map[string]interface{})["hp"].(float64) <= 0 {
		t.Fatalf("state: %d %v", code, out)
	}
	if _, code := postJson(t, PostTtrpgSheetState, map[string]interface{}{"file": file, "set": map[string]string{"CLASS": "wizard"}}); code != 400 {
		t.Errorf("a class change went through as play state")
	}
	out, _ = postJson(t, PostTtrpgSheetState, map[string]interface{}{"file": file, "rest": "long"})
	if !strings.Contains(out["msg"].(string), "Regained") {
		t.Fatalf("rest: %v", out)
	}
	before, _ := os.ReadFile(file)
	os.WriteFile(file, []byte(strings.Replace(string(before), "** Notes\n", "** Notes\nPrays at dawn.\n", 1)), 0644)

	answers := map[string][]string{}
	var plan map[string]interface{}
	for i := 0; i < 20; i++ {
		plan, code = postJson(t, PostDndLevelUp, map[string]interface{}{"filename": file, "levels": 1, "answers": answers, "seed": 7, "commit": true})
		if code != 200 {
			t.Fatalf("levelup: %d %v", code, plan)
		}
		if plan["done"] == true {
			break
		}
		next := plan["next"].(map[string]interface{})
		if e, _ := next["error"].(string); e != "" {
			t.Fatalf("levelup refused %s: %v", next["step"], e)
		}
		next["session"] = ""
		a := pfAnswerFor(next)
		answers[a.Step] = a.Values
	}
	after, _ := os.ReadFile(file)
	if plan["done"] != true || !strings.Contains(string(after), ":PF_LEVEL_2:") || !strings.Contains(string(after), "Prays at dawn.") {
		t.Fatalf("levelup did not write, or lost the notes: %v\n%s", plan, after)
	}

	cr := getJson(t, func(w http.ResponseWriter, r *http.Request) {
		RequestTtrpgPf2e(w, mux.SetURLVars(r, map[string]string{"kind": "creatures"}))
	}, "/ttrpg/pf2e/creatures?q=goblin&max=1&adjust=elite")
	items := cr["items"].([]interface{})
	if len(items) == 0 || items[0].(map[string]interface{})["adjust"] != "elite" {
		t.Fatalf("creatures: %v", cr)
	}
	// Four goblin warriors (level -1, 20 XP each) against level 1: moderate.
	rt, _ := postJson(t, PostTtrpgPf2eEncounter, map[string]interface{}{"partyLevel": 1, "partySize": 4,
		"foes": []map[string]interface{}{{"id": "goblin-warrior", "count": 4}}})
	if r := rt["rating"].(map[string]interface{}); r["xp"].(float64) != 80 || r["threat"] != "moderate" {
		t.Fatalf("encounter: %v", rt)
	}
	tr, _ := postJson(t, PostTtrpgPf2eTreasure, map[string]interface{}{"level": 2, "seed": 3})
	if len(tr["loot"].(map[string]interface{})["items"].([]interface{})) < 6 {
		t.Fatalf("treasure: %v", tr)
	}
}

// pfAnswerFor answers as answerFor does, but takes the recommended options
// first (a background's boosts must include one of its pair).
func pfAnswerFor(p map[string]interface{}) dnd.Answer {
	a := answerFor(p)
	if p["kind"] != "multiselect" {
		return a
	}
	n := len(a.Values)
	rec := []string{}
	for _, o := range p["options"].([]interface{}) {
		om := o.(map[string]interface{})
		if r, _ := om["recommended"].(bool); r && len(rec) < n {
			if d, _ := om["disabled"].(bool); !d {
				rec = append(rec, om["id"].(string))
			}
		}
	}
	for _, v := range a.Values {
		if len(rec) < n && !containsStr(rec, v) {
			rec = append(rec, v)
		}
	}
	a.Values = rec
	return a
}
