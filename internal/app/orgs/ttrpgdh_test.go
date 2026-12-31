package orgs

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/gorilla/mux"
	"github.com/ihdavids/orgs/internal/common"
	"github.com/ihdavids/orgs/internal/common/dnd"
)

func postJson(t *testing.T, h func(w http.ResponseWriter, r *http.Request), body interface{}) (map[string]interface{}, int) {
	t.Helper()
	b, _ := json.Marshal(body)
	r := httptest.NewRequest("POST", "/", bytes.NewReader(b))
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h(w, r)
	var out map[string]interface{}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	return out, w.Code
}

// answerFor picks the first legal answer a prompt offers, the way a player
// in a hurry would.
func answerFor(p map[string]interface{}) dnd.Answer {
	a := dnd.Answer{Session: p["session"].(string), Step: p["step"].(string)}
	opts, _ := p["options"].([]interface{})
	fields, _ := p["fields"].([]interface{})
	n := int(p["min"].(float64))
	if p["kind"] == "multiselect" {
		n = int(p["max"].(float64))
	}
	if n < 1 {
		n = 1
	}
	switch p["kind"] {
	case "text":
		a.Text = "Words"
	case "abilities":
		a.Numbers = map[string]int{}
		for _, f := range fields {
			fm := f.(map[string]interface{})
			a.Numbers[fm["id"].(string)] = int(fm["value"].(float64))
		}
	case "fields":
		for i := range fields {
			a.Values = append(a.Values, []string{"Sellsword", "Scholar", "she/her", "", "", "", ""}[i])
		}
	default:
		for _, o := range opts {
			om := o.(map[string]interface{})
			if dis, _ := om["disabled"].(bool); !dis && len(a.Values) < n {
				a.Values = append(a.Values, om["id"].(string))
			}
		}
	}
	return a
}

// A Daggerheart character is built through the D&D builder's endpoints,
// saved, read by every tool that reads sheets, played, and levelled.
func TestDaggerheartThroughTheBuilder(t *testing.T) {
	dir := t.TempDir()
	config.Server = &common.ServerSettings{OrgDirs: []string{dir}}
	odb = nil
	forgetCampaigns()
	t.Cleanup(func() { odb = nil; forgetCampaigns() })

	p, code := postJson(t, PostDndSession, dnd.NewSessionRequest{Game: "daggerheart", Name: "Wren"})
	if code != 200 || p["game"] != "daggerheart" || p["step"] != "class" {
		t.Fatalf("session: %d %v", code, p)
	}
	// A refused answer comes back with the same question and an error.
	bad, code := postJson(t, PostDndAnswer, dnd.Answer{Session: p["session"].(string), Step: "class", Values: []string{"paladin"}})
	if code != 400 || bad["step"] != "class" || bad["error"] == "" {
		t.Fatalf("paladin was taken: %d %v", code, bad)
	}
	// Back undoes the last answer.
	p, _ = postJson(t, PostDndAnswer, answerFor(p))
	if p["step"] != "subclass" {
		t.Fatalf("after class: %v", p["step"])
	}
	p, _ = postJson(t, PostDndAnswer, dnd.Answer{Session: p["session"].(string), Back: true})
	if p["step"] != "class" {
		t.Fatalf("back went to %v", p["step"])
	}
	for i := 0; i < 40 && p["done"] != true; i++ {
		next, code := postJson(t, PostDndAnswer, answerFor(p))
		if code != 200 {
			t.Fatalf("%s refused: %v", p["step"], next["error"])
		}
		p = next
	}
	if p["done"] != true || !strings.Contains(p["sheetText"].(string), "Evasion") || p["gameSheet"] == nil {
		t.Fatalf("not done: %v", p)
	}
	saved, code := postJson(t, PostDndSave, dnd.SaveRequest{Session: p["session"].(string), Filename: "wren.org"})
	if code != 200 || saved["ok"] != true {
		t.Fatalf("save: %d %v", code, saved)
	}
	file := saved["filename"].(string)

	// Every reader of sheets knows it.
	if s, ok := readSheet(file); !ok || s.Game != "daggerheart" || s.Name != "Wren" || s.Stats["stressMax"] < 6 {
		t.Fatalf("readSheet: %v %+v", ok, s)
	}
	sh := getJson(t, RequestTtrpgSheet, "/ttrpg/sheet?file="+file)
	if sh["game"] != "daggerheart" || sh["sheet"].(map[string]interface{})["evasion"].(float64) < 8 {
		t.Fatalf("sheet: %v", sh)
	}

	// Play: take some damage, spend Hope, rest.
	out, code := postJson(t, PostTtrpgSheetState, map[string]interface{}{"file": file, "set": map[string]string{"HP_MARKED": "3", "STRESS_MARKED": "2", "HOPE": "0"}})
	if code != 200 || out["sheet"].(map[string]interface{})["hpMarked"].(float64) != 3 {
		t.Fatalf("state: %d %v", code, out)
	}
	if _, code := postJson(t, PostTtrpgSheetState, map[string]interface{}{"file": file, "set": map[string]string{"CLASS": "wizard"}}); code != 400 {
		t.Errorf("a class change went through as play state")
	}
	out, _ = postJson(t, PostTtrpgSheetState, map[string]interface{}{"file": file, "rest": "long", "moves": []string{"hp", "hope2"}})
	st := out["sheet"].(map[string]interface{})
	if st["hpMarked"].(float64) != 0 || st["hope"].(float64) != 2 || st["stressMarked"].(float64) != 2 {
		t.Fatalf("long rest: %v", out)
	}
	before, _ := os.ReadFile(file)
	if !strings.Contains(string(before), "** Notes") {
		t.Fatal("no notes section")
	}
	os.WriteFile(file, []byte(strings.Replace(string(before), "** Notes\n", "** Notes\nOwes the ferryman.\n", 1)), 0644)

	// Level up through /dnd/levelup, answering until done, then commit.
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
		if next["error"] != nil && next["error"] != "" {
			t.Fatalf("levelup refused %s: %v", next["step"], next["error"])
		}
		next["session"] = ""
		a := answerFor(next)
		if a.Text != "" {
			a.Values = []string{"Ferry Rat"}
		}
		answers[a.Step] = a.Values
	}
	after, _ := os.ReadFile(file)
	if plan["done"] != true || !strings.Contains(string(after), ":DH_LEVEL_2:") || !strings.Contains(string(after), "Owes the ferryman.") {
		t.Fatalf("levelup did not write, or lost the notes: %v\n%s", plan, after)
	}
	if s, _ := readSheet(file); s.Level != 2 {
		t.Fatalf("level after: %d", s.Level)
	}

	// The rules to browse, and an encounter priced.
	ad := getJson(t, func(w http.ResponseWriter, r *http.Request) {
		RequestTtrpgDaggerheart(w, mux.SetURLVars(r, map[string]string{"kind": "adversaries"}))
	}, "/ttrpg/daggerheart/adversaries?tier=1&type=solo")
	items := ad["items"].([]interface{})
	if len(items) == 0 || !strings.Contains(ad["notice"].(string), "") {
		t.Fatalf("adversaries: %v", ad)
	}
	id := items[0].(map[string]interface{})["id"].(string)
	rt, _ := postJson(t, PostTtrpgDaggerheartEncounter, map[string]interface{}{"pcs": 3, "tier": 1, "foes": []map[string]interface{}{{"id": id, "count": 1}}})
	rating := rt["rating"].(map[string]interface{})
	if rating["budget"].(float64) != 11 || rating["spent"].(float64) != 5 {
		t.Fatalf("encounter: %v", rt)
	}
}
