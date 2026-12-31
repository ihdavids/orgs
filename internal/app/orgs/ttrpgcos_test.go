package orgs

import (
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/gorilla/mux"
	"github.com/ihdavids/orgs/internal/common"
	"github.com/ihdavids/orgs/internal/common/dnd"
)

// cosAnswerFor rolls each step, or leaves one the rules print nothing for.
func cosAnswerFor(p map[string]interface{}) dnd.Answer {
	a := dnd.Answer{Session: p["session"].(string), Step: p["step"].(string), Random: true}
	if r, _ := p["allowRandom"].(bool); !r {
		a.Random, a.Skip = false, true
		if p["step"] == "start" {
			a.Skip, a.Values = false, []string{"new"}
		}
	}
	return a
}

// A Mistborn character is built through the D&D builder's endpoints (the
// setting from the campaign's #+RULESET:), saved, read as a party member,
// played, rested and levelled; and the GM's side answers.
func TestCosmereThroughTheBuilder(t *testing.T) {
	dir := t.TempDir()
	config.Server = &common.ServerSettings{OrgDirs: []string{dir}}
	odb = nil
	forgetCampaigns()
	t.Cleanup(func() { odb = nil; forgetCampaigns() })
	os.WriteFile(filepath.Join(dir, "kell.org"), []byte("#+RULESET: mistborn\n"), 0644)

	p, code := postJson(t, PostDndSession, dnd.NewSessionRequest{Game: "cosmere", Name: "Kell", Filename: filepath.Join(dir, "kell.org")})
	if code != 200 || p["game"] != "cosmere" || p["step"] != "start" {
		t.Fatalf("session: %d %v", code, p)
	}
	for i := 0; i < 40 && p["done"] != true; i++ {
		a := cosAnswerFor(p)
		if p["step"] == "path" {
			a.Random, a.Values = false, []string{"misting"}
		}
		next, code := postJson(t, PostDndAnswer, a)
		if code != 200 {
			t.Fatalf("%s refused: %v", p["step"], next["error"])
		}
		p = next
	}
	if !strings.Contains(p["org"].(string), "- Purpose ::") {
		t.Errorf("a rolled character has no story:\n%s", p["org"])
	}
	if p["done"] != true || !strings.Contains(p["sheetText"].(string), "Allomancy") || !strings.Contains(p["sheetText"].(string), "Mistborn") {
		t.Fatalf("not done: %v", p)
	}
	saved, code := postJson(t, PostDndSave, dnd.SaveRequest{Session: p["session"].(string), Filename: "kell.org", Overwrite: true})
	if code != 200 {
		t.Fatalf("save: %d %v", code, saved)
	}
	file := saved["filename"].(string)
	if s, ok := readSheet(file); !ok || s.Game != "cosmere" || s.Defense < 12 || s.Stats["investitureMax"] < 3 {
		t.Fatalf("readSheet: %v %+v", ok, s)
	}
	sh := getJson(t, RequestTtrpgSheet, "/ttrpg/sheet?file="+file)
	if sh["game"] != "cosmere" {
		t.Fatalf("sheet: %v", sh)
	}

	out, code := postJson(t, PostTtrpgSheetState, map[string]interface{}{"file": file, "set": map[string]string{"DAMAGE": "4", "FOCUS_SPENT": "1", "CONDITIONS": "Exhausted -1, Depleted [tin]"}})
	if code != 200 {
		t.Fatalf("state: %d %v", code, out)
	}
	if _, code := postJson(t, PostTtrpgSheetState, map[string]interface{}{"file": file, "set": map[string]string{"ATTRIBUTES": "str=9"}}); code != 400 {
		t.Errorf("an attribute change went through as play state")
	}
	out, _ = postJson(t, PostTtrpgSheetState, map[string]interface{}{"file": file, "rest": "vial"})
	if !strings.Contains(out["msg"].(string), "vial") {
		t.Fatalf("vial: %v", out)
	}
	out, _ = postJson(t, PostTtrpgSheetState, map[string]interface{}{"file": file, "rest": "long"})
	if !strings.Contains(out["msg"].(string), "full") {
		t.Fatalf("rest: %v", out)
	}
	before, _ := os.ReadFile(file)
	if strings.Contains(string(before), "Depleted") || !regexp.MustCompile(`:COS_DAMAGE:\s+0\n`).Match(before) {
		t.Errorf("after the rests:\n%s", before)
	}
	os.WriteFile(file, []byte(strings.Replace(string(before), "** Notes\n", "** Notes\nOwes Dockson a favour.\n", 1)), 0644)

	answers := map[string][]string{}
	var plan map[string]interface{}
	for i := 0; i < 20; i++ {
		plan, code = postJson(t, PostDndLevelUp, map[string]interface{}{"filename": file, "levels": 2, "answers": answers, "seed": 7, "commit": true})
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
		if next["kind"] == "points" {
			// The suggestion the fields carry.
			vals := []string{}
			for _, f := range next["fields"].([]interface{}) {
				fm := f.(map[string]interface{})
				if v, _ := fm["value"].(float64); v > 0 {
					vals = append(vals, fm["id"].(string)+"="+strconv.Itoa(int(v)))
				}
			}
			answers[next["step"].(string)] = vals
			continue
		}
		// Take the first option, as many as asked.
		n := int(next["min"].(float64))
		vals := []string{}
		for _, o := range next["options"].([]interface{}) {
			om := o.(map[string]interface{})
			if d, _ := om["disabled"].(bool); !d && len(vals) < max(n, 1) {
				vals = append(vals, om["id"].(string))
			}
		}
		answers[next["step"].(string)] = vals
	}
	after, _ := os.ReadFile(file)
	if plan["done"] != true || !regexp.MustCompile(`:COS_LEVEL:\s+3\n`).Match(after) || !strings.Contains(string(after), "Owes Dockson a favour.") {
		t.Fatalf("levelup did not write, or lost the notes: %v\n%s", plan, after)
	}

	ad := getJson(t, func(w http.ResponseWriter, r *http.Request) {
		RequestTtrpgCosmere(w, mux.SetURLVars(r, map[string]string{"kind": "adversaries"}))
	}, "/ttrpg/cosmere/adversaries?setting=stormlight&tier=1")
	if items := ad["items"].([]interface{}); len(items) == 0 || items[0].(map[string]interface{})["name"] != "Spear Infantry" {
		t.Fatalf("adversaries: %v", ad)
	}
	rt, _ := postJson(t, PostTtrpgCosmereEncounter, map[string]interface{}{"partyTier": 1, "partySize": 4,
		"foes": []map[string]interface{}{{"id": "spear_infantry", "count": 4}}})
	if r := rt["rating"].(map[string]interface{}); r["threat"].(float64) != 2 || r["difficulty"] != "easy" {
		t.Fatalf("encounter: %v", rt)
	}
	mk, code := postJson(t, PostTtrpgCosmereAdversary, map[string]interface{}{"setting": "mistborn", "kind": "brute", "role": "boss", "tier": 2, "seed": 4, "save": "foes.org"})
	// A relative name is under the org directory (worg sends one), not beside the server.
	foes, _ := os.ReadFile(filepath.Join(dir, "foes.org"))
	if code != 200 || !strings.Contains(string(foes), ":adversary:") || !strings.Contains(string(foes), ":COS_ROLE: boss") {
		t.Fatalf("adversary: %d %v\n%s", code, mk, foes)
	}
}

// A campaign made for "mistborn" keeps the world in its #+RULESET:, so a
// character started in it is a Mistborn one; it is still a Cosmere campaign.
func TestCosmereCampaignKeepsItsSetting(t *testing.T) {
	dir := t.TempDir()
	config.Server = &common.ServerSettings{OrgDirs: []string{dir}}
	odb = nil
	forgetCampaigns()
	t.Cleanup(func() { odb = nil; forgetCampaigns() })
	game := "mistborn"
	r, code := postJson(t, PostDndCampaign, map[string]interface{}{"op": "new", "name": "ashfall", "game": game})
	if code != 200 {
		t.Fatalf("campaign: %d %v", code, r)
	}
	file := filepath.Join(dir, "campaigns", "ashfall.org")
	data, _ := os.ReadFile(file)
	if !strings.Contains(string(data), "#+RULESET: mistborn\n") {
		t.Errorf("campaign file:\n%s", data)
	}
	if c := r["Campaign"].(map[string]interface{}); c["game"] != "cosmere" || c["setting"] != "mistborn" {
		t.Errorf("game %v, setting %v", c["game"], c["setting"])
	}
	sheet := filepath.Join(dir, "campaigns", "kell.org")
	os.WriteFile(sheet, []byte("#+TITLE: Kell\n"), 0644)
	if r, code := postJson(t, PostDndCampaign, map[string]interface{}{"op": "join", "file": file, "character": sheet}); code != 200 {
		t.Fatalf("join: %d %v", code, r)
	}
	forgetCampaigns()
	if s := cosSettingFor(sheet); s != "mistborn" {
		t.Errorf("a sheet in the campaign is in %q", s)
	}
	// Editing the game to plain cosmere writes the game's id.
	game = "cosmere"
	if _, code := postJson(t, PostDndCampaign, map[string]interface{}{"op": "edit", "file": file, "game": game}); code != 200 {
		t.Fatalf("edit refused")
	}
	data, _ = os.ReadFile(file)
	if !strings.Contains(string(data), "#+RULESET: cosmere\n") {
		t.Errorf("after edit:\n%s", data)
	}
}
