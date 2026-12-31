package orgs

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ihdavids/orgs/internal/common"
	"github.com/ihdavids/orgs/internal/common/ttrpg"
)

func getJson(t *testing.T, h func(w http.ResponseWriter, r *http.Request), path string) map[string]interface{} {
	t.Helper()
	r := httptest.NewRequest("GET", path, nil)
	w := httptest.NewRecorder()
	h(w, r)
	var out map[string]interface{}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatalf("%s: %d %s", path, w.Code, w.Body.String())
	}
	return out
}

// The campaign is the hub: the game it names reaches the maps its areas list
// and the characters its party lists, and the DM screen's party is its party.
func TestCampaignGameReachesMapsAndParty(t *testing.T) {
	dir := t.TempDir()
	config.Server = &common.ServerSettings{OrgDirs: []string{dir}}
	odb = nil
	forgetCampaigns()
	t.Cleanup(func() { odb = nil; forgetCampaigns() })
	// A stand-in for a game's sheet reader, so the test needs no game engine.
	old, had := sheetReaders[ttrpg.Daggerheart]
	addSheetReader(ttrpg.Daggerheart, func(file, data string) (sheetSummary, bool) {
		if !strings.Contains(data, ":TEST_CLASS:") {
			return sheetSummary{}, false
		}
		return sheetSummary{Game: ttrpg.Daggerheart, Name: "Marlowe", Class: "Bard 2", Level: 2, HP: 6, Defense: 10,
			Stats: map[string]int{"stress": 6}}, true
	})
	t.Cleanup(func() {
		if had {
			sheetReaders[ttrpg.Daggerheart] = old
		} else {
			delete(sheetReaders, ttrpg.Daggerheart)
		}
	})
	grotto := writeMap(t, filepath.Join(dir, "dungeons"), "grotto", "The Drowned Grotto")
	lone := writeMap(t, filepath.Join(dir, "dungeons"), "lone", "A Map of No Campaign")
	sheet := filepath.Join(dir, "characters", "marlowe.org")
	os.MkdirAll(filepath.Dir(sheet), 0755)
	os.WriteFile(sheet, []byte("#+TITLE: Marlowe\n#+RULESET: daggerheart\n:PROPERTIES:\n:TEST_CLASS: bard\n:END:\n* Marlowe\n"), 0644)

	if _, code := campaignPost(t, map[string]interface{}{"op": "new", "name": "Bad", "game": "gurps"}); code != 400 {
		t.Errorf("an unknown game was taken: %d", code)
	}
	out, code := campaignPost(t, map[string]interface{}{"op": "new", "name": "The Witherwild", "game": "Daggerheart"})
	if code != 200 {
		t.Fatalf("new: %d %v", code, out)
	}
	file := out["File"].(string)
	if !strings.Contains(strings.Join(fileLinesFresh(file), "\n"), "#+RULESET: daggerheart") {
		t.Errorf("no #+RULESET: line:\n%s", strings.Join(fileLinesFresh(file), "\n"))
	}
	campaignPost(t, map[string]interface{}{"op": "area", "file": file, "name": "Sablewood"})
	campaignPost(t, map[string]interface{}{"op": "maps", "file": file, "area": "Sablewood", "maps": []string{grotto}})
	out, _ = campaignPost(t, map[string]interface{}{"op": "join", "file": file, "character": sheet})
	if out["Msg"] != "Marlowe joined the party" {
		t.Errorf("join: %v", out)
	}
	// Joining twice is still one of them.
	out, _ = campaignPost(t, map[string]interface{}{"op": "join", "file": file, "character": sheet})
	c := out["Campaign"].(map[string]interface{})
	if party := c["party"].([]interface{}); len(party) != 1 || party[0].(map[string]interface{})["name"] != "Marlowe" {
		t.Errorf("party: %v", c["party"])
	}
	if c["game"] != ttrpg.Daggerheart {
		t.Errorf("campaign game %v", c["game"])
	}
	// The party heading is written after the area, and the area keeps its map.
	text := strings.Join(fileLinesFresh(file), "\n")
	if !strings.Contains(text, ":party:") || !strings.Contains(text, "[[file:../characters/marlowe.org][Marlowe]]") ||
		strings.Index(text, ":party:") < strings.Index(text, "grotto.org") {
		t.Errorf("campaign file:\n%s", text)
	}

	// The map takes the campaign's game; a map of no campaign is the default's.
	ctx := getJson(t, RequestTtrpgContext, "/ttrpg/context?file="+url.QueryEscape(grotto))
	if ctx["game"] != ttrpg.Daggerheart || ctx["campaign"].(map[string]interface{})["area"] != "Sablewood" {
		t.Errorf("grotto context: %v", ctx)
	}
	if ctx := getJson(t, RequestTtrpgContext, "/ttrpg/context?file="+url.QueryEscape(lone)); ctx["game"] != ttrpg.Default || ctx["campaign"] != nil {
		t.Errorf("lone context: %v", ctx)
	}
	// A map's own #+RULESET: wins over its campaign's.
	os.WriteFile(lone, []byte("#+TITLE: Lone\n#+RULESET: pf2e\n* Map\n"), 0644)
	if ctx := getJson(t, RequestTtrpgContext, "/ttrpg/context?file="+url.QueryEscape(lone)); ctx["game"] != ttrpg.PF2e {
		t.Errorf("own ruleset: %v", ctx)
	}
	maps := getJson(t, RequestDndMaps, "/dnd/maps")
	for _, m := range maps["Maps"].([]interface{}) {
		m := m.(map[string]interface{})
		want := map[string]string{grotto: ttrpg.Daggerheart, lone: ttrpg.PF2e}[m["file"].(string)]
		if m["game"] != want {
			t.Errorf("map %v game %v, want %s", m["file"], m["game"], want)
		}
	}
	// The DM screen asks for the party with the map it shows.
	party := getJson(t, RequestDndParty, "/dnd/party?map="+url.QueryEscape(grotto))
	members, _ := party["members"].([]interface{})
	if party["campaign"] == nil || len(members) != 1 {
		t.Fatalf("party: %v", party)
	}
	m := members[0].(map[string]interface{})
	if m["name"] != "Marlowe" || m["game"] != ttrpg.Daggerheart || m["fromSheet"] != true || m["stats"].(map[string]interface{})["stress"] != 6.0 {
		t.Errorf("member: %v", m)
	}
	// Changing the game is one keyword.
	campaignPost(t, map[string]interface{}{"op": "edit", "file": file, "game": "cosmere"})
	if ctx := getJson(t, RequestTtrpgContext, "/ttrpg/context?file="+url.QueryEscape(grotto)); ctx["game"] != ttrpg.Cosmere {
		t.Errorf("after edit: %v", ctx)
	}
}
