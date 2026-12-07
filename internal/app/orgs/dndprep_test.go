package orgs

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type prepAnswer struct {
	Ok      bool
	Msg     string
	Threads []prepItem
	Npcs    []prepItem
	Made    *prepItem
	States  prepStates
}

func readPrep(t *testing.T, h http.HandlerFunc, method string, body interface{}) prepAnswer {
	t.Helper()
	code, raw := call(t, h, method, "/", nil, body)
	var a prepAnswer
	if err := json.Unmarshal(raw, &a); err != nil || code != 200 || !a.Ok {
		t.Fatalf("%d %s in %.400s", code, err, raw)
	}
	return a
}

func read(t *testing.T, f string) string {
	t.Helper()
	b, err := os.ReadFile(f)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// A thread and an NPC typed at the table land in the session, the thread under
// the session's own "Loose threads", the NPC on the roster, and both are
// logged as notes the recap can read back.
func TestQuickNotesAtTheTable(t *testing.T) {
	id, file := timelineDir(t)
	vars := map[string]string{"id": id}
	code, raw := call(t, PostDndPlayQuick, "POST", "/", vars, quickRequest{Text: "? Who paid the assassins?"})
	if code != 200 || !strings.Contains(string(raw), `"Kind":"thread"`) {
		t.Fatalf("thread: %d %s", code, raw)
	}
	text := read(t, file)
	if !strings.Contains(text, "* Loose threads\n** TODO Who paid the assassins?  :thread:") ||
		!strings.Contains(text, "*Loose thread.* Who paid the assassins?") {
		t.Fatalf("session after a thread:\n%s", text)
	}

	code, raw = call(t, PostDndPlayQuick, "POST", "/", vars, quickRequest{Text: "@Bram Ashgrove: runs the Goose"})
	if code != 200 || !strings.Contains(string(raw), `"New":true`) {
		t.Fatalf("new npc: %d %s", code, raw)
	}
	code, raw = call(t, PostDndPlayQuick, "POST", "/", vars, quickRequest{Text: "@bram owes us 20gp"})
	if code != 200 || strings.Contains(string(raw), `"New":true`) {
		t.Fatalf("known npc: %d %s", code, raw)
	}
	npcs := filepath.Join(filepath.Dir(file), dndNpcFile)
	roster := read(t, npcs)
	if !strings.Contains(roster, "* Bram Ashgrove  :npc:") || strings.Count(roster, "([[file:"+id+".org][20 Sep]])") != 2 ||
		!strings.Contains(roster, "] owes us 20gp (") {
		t.Fatalf("roster:\n%s", roster)
	}
	if !strings.Contains(read(t, file), "*NPC: Bram Ashgrove.* owes us 20gp") {
		t.Fatalf("npc note not logged")
	}

	a := readPrep(t, RequestDndPrep, "GET", nil)
	if len(a.Threads) != 1 || a.Threads[0].Session != id || a.Threads[0].Name != "Who paid the assassins?" || a.Threads[0].Done {
		t.Fatalf("threads %+v", a.Threads)
	}
	if len(a.Npcs) != 1 || len(a.Npcs[0].Log) != 2 || a.Npcs[0].Log[1].Session != id || a.Npcs[0].Props["MET"] == "" {
		t.Fatalf("npcs %+v", a.Npcs)
	}
	// The roster is not a session.
	list, _ := ListDndSessions("", "")
	if len(list) != 1 {
		t.Fatalf("sessions %+v", list)
	}
}

func TestThreadLifecycle(t *testing.T) {
	timelineDir(t)
	a := readPrep(t, PostDndThread, "POST", prepRequest{Op: "new", Text: "The bell that rang at midnight"})
	th := a.Made
	if th == nil || th.Status != "TODO" {
		t.Fatalf("made %+v", th)
	}
	ref := func(it prepItem) prepRequest { return prepRequest{File: it.File, Line: it.Line, Title: it.Title} }
	op := func(r prepRequest) prepItem {
		t.Helper()
		a := readPrep(t, PostDndThread, "POST", r)
		for _, x := range a.Threads {
			if x.Line == th.Line && x.File == th.File {
				return x
			}
		}
		t.Fatalf("thread gone: %+v", a.Threads)
		return prepItem{}
	}
	r := ref(*th)
	r.Op, r.On = "star", true
	got := op(r)
	if !got.Star || got.Title != "TODO [#A] The bell that rang at midnight  :thread:" {
		t.Fatalf("star %+v", got)
	}
	r = ref(got)
	r.Op, r.Text = "follow", "The sexton swears it was never hung."
	got = op(r)
	if len(got.Log) != 1 || got.Log[0].Text != "The sexton swears it was never hung." {
		t.Fatalf("follow %+v", got)
	}
	r = ref(got)
	r.Op, r.To = "status", "done"
	got = op(r)
	if !got.Done || got.Closed == "" || got.Status != "DONE" {
		t.Fatalf("done %+v", got)
	}
	r = ref(got)
	r.Op, r.To = "status", "dropped"
	got = op(r)
	if !got.Dropped {
		t.Fatalf("dropped %+v", got)
	}
	r = ref(got)
	r.Op, r.To = "status", "open"
	got = op(r)
	if got.Done || got.Dropped || got.Closed != "" || strings.Contains(read(t, got.File), "CLOSED") {
		t.Fatalf("reopened %+v\n%s", got, read(t, got.File))
	}
	// A page drawn before an edit cannot write into the heading.
	stale := ref(*th)
	stale.Op, stale.Text = "rename", "nope"
	if code, _ := call(t, PostDndThread, "POST", "/", nil, stale); code != 400 {
		t.Fatalf("stale title written: %d", code)
	}
	r = ref(got)
	r.Op = "delete"
	a = readPrep(t, PostDndThread, "POST", r)
	if len(a.Threads) != 0 {
		t.Fatalf("deleted %+v", a.Threads)
	}
}

func TestClosedLineKeepsOtherPlanning(t *testing.T) {
	lines := []string{"** TODO x", "DEADLINE: <2026-12-10 Thu>", "body"}
	when := time.Date(2026, 12, 6, 20, 0, 0, 0, time.UTC)
	out := setClosed(append([]string{}, lines...), 0, when)
	if out[1] != "CLOSED: [2026-12-06 Sun 20:00] DEADLINE: <2026-12-10 Thu>" {
		t.Fatalf("closed %q", out[1])
	}
	back := setClosed(out, 0, time.Time{})
	if strings.Join(back, "\n") != strings.Join(lines, "\n") {
		t.Fatalf("reopened %q", back)
	}
	fresh := setClosed([]string{"** TODO x", "body"}, 0, when)
	if fresh[1] != "CLOSED: [2026-12-06 Sun 20:00]" || len(setClosed(fresh, 0, time.Time{})) != 2 {
		t.Fatalf("fresh %q", fresh)
	}
}

// The random generator's NPCs are on the roster as they are written, their
// particulars read as fields, and @name finds them.
func TestGeneratedNpcsAreOnTheRoster(t *testing.T) {
	id, _ := timelineDir(t)
	dir := config.Server.OrgDirs[0]
	gen := "* Campaign\n** Ulgrim Granitebeard  :dnd:npc:\n:PROPERTIES:\n:GENERATOR: npc\n:RACE: dwarf\n:END:\nOld dwarf male, smith\n\n- Occupation :: smith\n- Attitude :: wary\n** Not a person\n"
	if err := os.WriteFile(filepath.Join(dir, "world.org"), []byte(gen), 0644); err != nil {
		t.Fatal(err)
	}
	a := readPrep(t, RequestDndPrep, "GET", nil)
	if len(a.Npcs) != 1 || a.Npcs[0].Name != "Ulgrim Granitebeard" || a.Npcs[0].Text != "Old dwarf male, smith" ||
		len(a.Npcs[0].Fields) != 2 || a.Npcs[0].Fields[1] != [2]string{"Attitude", "wary"} {
		t.Fatalf("npcs %+v", a.Npcs)
	}
	if code, raw := call(t, PostDndPlayQuick, "POST", "/", map[string]string{"id": id}, quickRequest{Text: "@ulgrim: forged the key"}); code != 200 {
		t.Fatalf("%d %s", code, raw)
	}
	world := read(t, filepath.Join(dir, "world.org"))
	if !strings.Contains(world, "- Attitude :: wary\n- [") || !strings.Contains(world, "forged the key ([[file:sessions/"+id+".org]") ||
		!strings.HasSuffix(world, "** Not a person\n") {
		t.Fatalf("world:\n%s", world)
	}
	n := readPrep(t, RequestDndPrep, "GET", nil).Npcs[0]
	r := prepRequest{Op: "set", File: n.File, Line: n.Line, Title: n.Title, Props: map[string]string{"attitude": "friendly", "where": "Saltmarsh"}}
	a = readPrep(t, PostDndNpc, "POST", r)
	if a.Made == nil || a.Made.Props["ATTITUDE"] != "friendly" || a.Made.Props["WHERE"] != "Saltmarsh" || a.Made.Props["RACE"] != "dwarf" {
		t.Fatalf("set %+v", a.Made)
	}
}

func TestSessionRecapIsKept(t *testing.T) {
	id, file := timelineDir(t)
	code, raw := call(t, PostDndPlayRecap, "POST", "/", map[string]string{"id": id}, map[string]string{"text": "Previously on...\nThings happened."})
	d := readDetail(t, raw)
	if code != 200 || d.Recap != "Previously on...\nThings happened." || !strings.Contains(read(t, file), "* Recap\nPreviously on...") {
		t.Fatalf("%d %+v", code, d)
	}
}

// An NPC's token kept beside the NPC is drawn on a map in another folder by a
// path up from the map, never by one that climbs out of the org directories.
func TestNpcTokenSeenFromAnotherFolder(t *testing.T) {
	_, file := timelineDir(t)
	dir := filepath.Dir(filepath.Dir(file))
	for _, d := range []string{"sessions/tokens", "maps"} {
		if err := os.MkdirAll(filepath.Join(dir, d), 0755); err != nil {
			t.Fatal(err)
		}
	}
	png := []byte("\x89PNG\r\n\x1a\n0000")
	if err := os.WriteFile(filepath.Join(dir, "sessions/tokens/bram.png"), png, 0644); err != nil {
		t.Fatal(err)
	}
	mapFile := filepath.Join(dir, "maps", "cellar.org")
	if err := os.WriteFile(mapFile, []byte("* Map\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if p, ok := seenPicture(filepath.Dir(mapFile), "../sessions/tokens/bram.png"); !ok || p != filepath.Join(dir, "sessions/tokens/bram.png") {
		t.Fatalf("up and across: %q %v", p, ok)
	}
	for _, bad := range []string{"../../outside.png", "../sessions/notes.org", "/etc/x.png"} {
		if _, ok := seenPicture(filepath.Dir(mapFile), bad); ok {
			t.Errorf("%s was let through", bad)
		}
	}
	// The save keeps its own rule: a backdrop beside the map, never up.
	if _, ok := relPicture(filepath.Dir(mapFile), "../sessions/tokens/bram.png"); ok {
		t.Error("a backdrop may not climb out of the map's folder")
	}
}
