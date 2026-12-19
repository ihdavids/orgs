package orgs

import (
	"bytes"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/gorilla/mux"
	"github.com/ihdavids/orgs/internal/common/dnd"
)

// Prep: the DM's loose threads and NPC roster, and the notes typed at the
// table that feed both (the grammar is in internal/common/dnd/prep.go).
//
// Both are ordinary org headings, found by tag in any org file:
//
//	** TODO [#A] Who paid the assassins?  :thread:     a loose thread
//	* Bram Ashgrove  :npc:                              someone the party met
//
// A thread raised at the table goes under "* Loose threads" in that evening's
// session file; one written while preparing goes into threads.org beside the
// sessions. New NPCs go into npcs.org there. A heading keeps its history as
// dated lines in its body ("- [2026-12-06 Sun 19:32] owes us 20gp"), each
// naming the session it was said in. The random generator's NPCs (tagged
// :npc:, particulars as "- Race :: dwarf" lines) are on the roster as they
// are.
//
// As with the map journal, a heading is named by file, line and its heading
// text, checked before every write so a page drawn before somebody else's
// edit cannot write into the wrong heading, and every write is a line edit
// (see Traps: line edits).

// Files beside the sessions that are not sessions.
const (
	dndNpcFile    = "npcs.org"
	dndThreadFile = "threads.org"
)

func isDndPrepFile(name string) bool {
	n := strings.ToLower(name)
	return n == dndNpcFile || n == dndThreadFile || n == dndTavernFile
}

// prepItem is a loose thread or an NPC as the prep page shows it.
type prepItem struct {
	File    string            `json:"file"`
	Rel     string            `json:"rel"`
	Line    int               `json:"line"`  // zero based
	Title   string            `json:"title"` // the heading line without its stars, checked on write
	Name    string            `json:"name"`  // the title without keyword, priority and tags
	Status  string            `json:"status,omitempty"`
	Done    bool              `json:"done,omitempty"`
	Dropped bool              `json:"dropped,omitempty"`
	Star    bool              `json:"star,omitempty"`
	Tags    []string          `json:"tags"`
	Props   map[string]string `json:"props"`
	Opened  string            `json:"opened,omitempty"` // YYYY-MM-DD
	Closed  string            `json:"closed,omitempty"`
	Session string            `json:"session,omitempty"` // the session file it is in
	Text    string            `json:"text"`              // its own words, less drawers and history
	Log     []dnd.LogEntry    `json:"log"`
	Fields  [][2]string       `json:"fields,omitempty"` // "- Label :: value" lines
	Seen    string            `json:"seen,omitempty"`   // the latest date it was written about
}

type prepStates struct {
	Open    string   `json:"open"`
	Done    string   `json:"done"`
	Dropped string   `json:"dropped"` // empty: done plus a :dropped: tag
	Active  []string `json:"active"`
	Closed  []string `json:"closed"`
}

var (
	prepTagsRe        = regexp.MustCompile(`\s+(:(?:[^\s:]+:)+)\s*$`)
	prepPrioRe        = regexp.MustCompile(`^\[#([A-Za-z0-9])\]\s*`)
	prepTodoRe        = regexp.MustCompile(`(?m)^#\+(?:TODO|SEQ_TODO|TYP_TODO):\s*(.*)$`)
	prepClosedRe      = regexp.MustCompile(`CLOSED:\s*\[(\d{4}-\d\d-\d\d)[^\]]*\]`)
	prepDropRe        = regexp.MustCompile(`(?i)^(CANCEL+ED|DROPPED|ABANDONED|WONTDO|KILLED)$`)
	prepDateRe        = regexp.MustCompile(`\d{4}-\d\d-\d\d`)
	prepDrawerRe      = regexp.MustCompile(`^:[A-Za-z_-]+:$`)
	prepClosedStampRe = regexp.MustCompile(`CLOSED:\s*\[[^\]]*\]`)
	prepStampRe       = regexp.MustCompile(`CLOSED:\s*\[[^\]]*\]\s*`)
)

// The TODO states a file's headings may carry.
func prepStatesOf(text string) prepStates {
	line := ""
	if m := prepTodoRe.FindStringSubmatch(text); m != nil {
		line = m[1]
	} else if Conf().Server != nil {
		line = Conf().Server.DefaultTodoStates
	}
	active, done := ParseTodoStates(line)
	if len(active) == 0 {
		active = []string{"TODO"}
	}
	if len(done) == 0 {
		done = []string{"DONE"}
	}
	st := prepStates{Open: active[0], Done: done[0], Active: active, Closed: done}
	for _, a := range active {
		if a == "TODO" {
			st.Open = a
		}
	}
	for _, d := range done {
		if d == "DONE" {
			st.Done = d
		}
		if prepDropRe.MatchString(d) && st.Dropped == "" {
			st.Dropped = d
		}
	}
	return st
}

// prepHead is a heading line taken apart.
type prepHead struct {
	Stars, Kw, Prio, Name string
	Tags                  []string
}

func parsePrepHead(line string, st prepStates) (prepHead, bool) {
	m := jHeadRe.FindStringSubmatch(line)
	if m == nil {
		return prepHead{}, false
	}
	h := prepHead{Stars: m[1]}
	rest := m[2]
	if t := prepTagsRe.FindStringSubmatch(rest); t != nil {
		rest = rest[:len(rest)-len(t[0])]
		for _, tag := range strings.Split(strings.Trim(t[1], ":"), ":") {
			if tag != "" {
				h.Tags = append(h.Tags, tag)
			}
		}
	} else if strings.HasPrefix(rest, ":") && prepTagsRe.MatchString(" "+rest) {
		// A heading that is nothing but tags.
		t := prepTagsRe.FindStringSubmatch(" " + rest)
		h.Tags = strings.Split(strings.Trim(t[1], ":"), ":")
		rest = ""
	}
	word, after, _ := strings.Cut(rest, " ")
	for _, k := range append(append([]string{}, st.Active...), st.Closed...) {
		if word == k {
			h.Kw, rest = k, strings.TrimSpace(after)
			break
		}
	}
	if p := prepPrioRe.FindStringSubmatch(rest); p != nil {
		h.Prio, rest = strings.ToUpper(p[1]), rest[len(p[0]):]
	}
	h.Name = strings.TrimSpace(rest)
	return h, true
}

func (h prepHead) line() string {
	out := h.Stars
	if h.Kw != "" {
		out += " " + h.Kw
	}
	if h.Prio != "" {
		out += " [#" + h.Prio + "]"
	}
	out += " " + h.Name
	if len(h.Tags) > 0 {
		out += "  :" + strings.Join(h.Tags, ":") + ":"
	}
	return out
}

func (h prepHead) has(tag string) bool {
	for _, t := range h.Tags {
		if strings.EqualFold(t, tag) {
			return true
		}
	}
	return false
}

func (h *prepHead) setTag(tag string, on bool) {
	out := []string{}
	for _, t := range h.Tags {
		if !strings.EqualFold(t, tag) {
			out = append(out, t)
		}
	}
	if on {
		out = append(out, tag)
	}
	h.Tags = out
}

// prepItemAt reads the heading at a line into a prep item.
func prepItemAt(file string, lines []string, at int, h prepHead, st prepStates, sessionDir string) prepItem {
	it := prepItem{File: file, Rel: orgRel(file), Line: at, Title: strings.TrimSpace(strings.TrimLeft(lines[at], "*")),
		Name: h.Name, Status: h.Kw, Star: h.Prio == "A", Tags: h.Tags, Props: ownProps(lines, at), Log: []dnd.LogEntry{}}
	if it.Tags == nil {
		it.Tags = []string{}
	}
	for _, d := range st.Closed {
		if h.Kw == d {
			it.Done = true
		}
	}
	it.Dropped = it.Done && (h.Kw == st.Dropped && st.Dropped != "" || h.has("dropped"))
	if filepath.Dir(file) == sessionDir && !isDndPrepFile(filepath.Base(file)) {
		it.Session = dndSessionId(file)
	}
	end := noteOwnEnd(lines, at)
	text := []string{}
	inDrawer := false
	for i := at + 1; i <= end; i++ {
		l := lines[i]
		t := strings.TrimSpace(l)
		switch {
		case inDrawer:
			if strings.EqualFold(t, ":END:") {
				inDrawer = false
			}
			continue
		case prepDrawerRe.MatchString(t) && !strings.EqualFold(t, ":END:"):
			inDrawer = true
			continue
		case planningRe.MatchString(l):
			if m := prepClosedRe.FindStringSubmatch(l); m != nil {
				it.Closed = m[1]
			}
			continue
		}
		if e, ok := dnd.ParseLogLine(l); ok {
			it.Log = append(it.Log, e)
			continue
		}
		if k, v, ok := dnd.ParseFieldLine(l); ok {
			it.Fields = append(it.Fields, [2]string{k, v})
			continue
		}
		text = append(text, strings.TrimRight(l, " \t"))
	}
	it.Text = strings.TrimSpace(prepDedent(text))
	if d := prepDateRe.FindString(it.Props["OPENED"]); d != "" {
		it.Opened = d
	} else if d := prepDateRe.FindString(it.Props["MET"]); d != "" {
		it.Opened = d
	} else if it.Session != "" {
		it.Opened = dnd.DateFromSessionId(it.Session)
	}
	it.Seen = it.Opened
	for _, e := range it.Log {
		if e.Date > it.Seen {
			it.Seen = e.Date
		}
	}
	return it
}

// prepDedent takes off the indent every non blank line shares.
func prepDedent(lines []string) string {
	pre := -1
	for _, l := range lines {
		if strings.TrimSpace(l) == "" {
			continue
		}
		n := len(l) - len(strings.TrimLeft(l, " \t"))
		if pre < 0 || n < pre {
			pre = n
		}
	}
	out := make([]string, len(lines))
	for i, l := range lines {
		if len(l) >= pre && pre > 0 {
			out[i] = l[pre:]
		} else {
			out[i] = strings.TrimLeft(l, " \t")
		}
	}
	return strings.Join(out, "\n")
}

// prepScan finds every loose thread and NPC in the org directories.
func prepScan() (threads, npcs []prepItem) {
	threads, npcs = []prepItem{}, []prepItem{}
	sessionDir, _ := dndSessionDir()
	walkOrg(func(p string) {
		b, err := os.ReadFile(p)
		if err != nil || (!bytes.Contains(b, []byte(":thread:")) && !bytes.Contains(b, []byte(":npc:"))) {
			return
		}
		text := string(b)
		st := prepStatesOf(text)
		lines := fileLinesFresh(p)
		for i, l := range lines {
			if !strings.HasPrefix(l, "*") {
				continue
			}
			h, ok := parsePrepHead(l, st)
			if !ok {
				continue
			}
			switch {
			case h.has("thread"):
				threads = append(threads, prepItemAt(p, lines, i, h, st, sessionDir))
			case h.has("npc"):
				npcs = append(npcs, prepItemAt(p, lines, i, h, st, sessionDir))
			}
		}
	})
	// The NPCs seen most lately first: the order a typed name is matched in.
	sort.SliceStable(npcs, func(a, b int) bool { return npcs[a].Seen > npcs[b].Seen })
	return threads, npcs
}

/* SDOC: API
* GET /dnd/prep — Loose Threads and the NPC Roster
	Everything the DM's prep page shows: every heading tagged =:thread:= (a loose thread) or
	=:npc:= (someone the party met), in any org file, and the latest sessions.

	*Method:* =GET=

	*Response:* ={Ok, Threads, Npcs, Sessions, States, Dir}=. Each thread and NPC is
	={file, rel, line, title, name, status, done, dropped, star, tags, props, opened, closed, session,
	text, log: [{date, stamp, text, session}], fields: [[label, value]], seen}=: =title= the heading
	line without its stars (named back on every write), =star= priority A (for the next session),
	=session= the session file it is in, =log= its dated history lines, =seen= the latest date it
	was written about. NPCs come most lately seen first. =States= are the TODO states a thread opens,
	closes and is dropped in; =Dir= is the session folder, where =threads.org= and =npcs.org= live.
	EDOC */
func RequestDndPrep(w http.ResponseWriter, r *http.Request) {
	AccessControl(&w)
	answerPrep(w, "", nil)
}

func answerPrep(w http.ResponseWriter, msg string, made *prepItem) {
	threads, npcs := prepScan()
	sessions, _ := ListDndSessions("", "")
	if len(sessions) > 24 {
		sessions = sessions[:24]
	}
	dir, _ := dndSessionDir()
	res := map[string]interface{}{"Ok": true, "Msg": msg, "Threads": threads, "Npcs": npcs,
		"Sessions": sessions, "States": prepStatesOf(""), "Dir": dir}
	if made != nil {
		res["Made"] = made
	}
	dndJson(w, res)
}

// prepFile reads a heading named by file, line and heading text.
func prepFile(file string, line int, title string) (string, []string, prepStates, error) {
	fname, ok := insideOrgDirs(strings.TrimSpace(file))
	if !ok || filepath.Ext(fname) != ".org" {
		return "", nil, prepStates{}, fmt.Errorf("that has to be an org file inside one of the org directories")
	}
	b, err := os.ReadFile(fname)
	if err != nil {
		return "", nil, prepStates{}, fmt.Errorf("could not read %s", filepath.Base(fname))
	}
	lines := fileLinesFresh(fname)
	if line < 0 || line >= len(lines) || strings.TrimSpace(strings.TrimLeft(lines[line], "*")) != strings.TrimSpace(title) || headingLevel(lines[line]) == 0 {
		return "", nil, prepStates{}, fmt.Errorf("%s has changed since the page was drawn: refresh and try again", filepath.Base(fname))
	}
	return fname, lines, prepStatesOf(string(b)), nil
}

// writePrep writes a prep file back, keeping a copy for undo.
func writePrep(fname string, before, after []string, what string) error {
	if err := writeLines(fname, after); err != nil {
		return err
	}
	dndRemember(fname, strings.Join(before, "\n")+"\n", strings.Join(after, "\n")+"\n", what)
	PublishReload(fname)
	return nil
}

// addLogLine puts a history line at the end of a heading's own text.
func addLogLine(lines []string, at int, line string) []string {
	end := noteOwnEnd(lines, at)
	for end > at && strings.TrimSpace(lines[end]) == "" {
		end--
	}
	return splice(lines, end+1, []string{line})
}

// sessionLink is how a line in file names a session: a relative link and "6 Dec".
func sessionLink(file, session string) (string, string) {
	if session == "" || !dnd.ValidSessionId(session) {
		return "", ""
	}
	sf, err := dndSessionFile(session)
	if err != nil {
		return "", ""
	}
	if _, err := os.Stat(sf); err != nil {
		return "", ""
	}
	return mapLink(file, sf), dnd.SessionLabel(session)
}

// prepNewFile makes threads.org or npcs.org in the session folder.
func prepNewFile(name, title string) (string, []string, error) {
	dir, err := dndSessionDir()
	if err != nil {
		return "", nil, err
	}
	fname := filepath.Join(dir, name)
	lines := fileLinesFresh(fname)
	if lines == nil {
		lines = []string{"#+TITLE: " + title, "#+FILETAGS: :dnd:", ""}
	}
	return fname, lines, nil
}

func trimEnd(lines []string) []string {
	for len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

type prepRequest struct {
	Op       string            `json:"op"`
	File     string            `json:"file"`
	Line     int               `json:"line"`
	Title    string            `json:"title"`
	Text     string            `json:"text"`
	Name     string            `json:"name"`
	Session  string            `json:"session"`
	On       bool              `json:"on"`
	To       string            `json:"to"`
	Props    map[string]string `json:"props"`
	Role     string            `json:"role"`
	Where    string            `json:"where"`
	Attitude string            `json:"attitude"`
}

/* SDOC: API
* POST /dnd/thread — Loose Threads
	Opens, follows up, closes and stars loose threads (headings tagged =:thread:=) as line edits.

	*Method:* =POST=

	*Request Body:* ={op, file, line, title, text, session, on, to}=; a thread is named by =file=,
	=line= (zero based) and =title= (the heading line without its stars, checked).
	- =new= :: a thread called =text=, at the end of =threads.org= in the session folder (made
	  when missing). Threads raised at the table go into the session instead (=/quick=).
	- =status= :: =to= =done=, =dropped= or =open=: changes the TODO state, writing or taking off
	  =CLOSED:=. A file with no dropped state (=CANCELLED= and the like) marks it =:dropped:=.
	- =star= :: =on= gives it priority A, "for the next session"; off takes it away.
	- =follow= :: adds =- [now] text= to its history, naming =session= when given.
	- =rename= :: calls it =text=.
	- =delete= :: takes the heading and everything under it out.

	*Response:* as =GET /dnd/prep=, with =Made= the thread made by =new=.
	EDOC */
func PostDndThread(w http.ResponseWriter, r *http.Request) {
	AccessControl(&w)
	var req prepRequest
	if !dndBody(w, r, &req) {
		return
	}
	dndLogLock.Lock()
	msg, made, err := threadOp(req, time.Now())
	dndLogLock.Unlock()
	if err != nil {
		dndError(w, http.StatusBadRequest, "%s", err)
		return
	}
	answerPrep(w, msg, made)
}

func threadOp(req prepRequest, now time.Time) (string, *prepItem, error) {
	if req.Op == "new" {
		text := strings.TrimSpace(req.Text)
		if text == "" {
			return "", nil, fmt.Errorf("a thread needs words")
		}
		fname, lines, err := prepNewFile(dndThreadFile, "Loose threads")
		if err != nil {
			return "", nil, err
		}
		st := prepStatesOf(strings.Join(lines, "\n"))
		before := append([]string{}, lines...)
		lines = trimEnd(lines)
		at := len(lines) + 1
		lines = append(lines, "")
		lines = append(lines, dnd.ThreadLines(1, st.Open, text, now)...)
		if err := writePrep(fname, before, lines, "a loose thread"); err != nil {
			return "", nil, err
		}
		h, _ := parsePrepHead(lines[at], st)
		sd, _ := dndSessionDir()
		it := prepItemAt(fname, lines, at, h, st, sd)
		return "Tied a knot in it.", &it, nil
	}
	fname, lines, st, err := prepFile(req.File, req.Line, req.Title)
	if err != nil {
		return "", nil, err
	}
	before := append([]string{}, lines...)
	h, _ := parsePrepHead(lines[req.Line], st)
	msg := ""
	switch req.Op {
	case "status":
		switch req.To {
		case "done", "dropped":
			h.Kw = st.Done
			if req.To == "dropped" {
				if st.Dropped != "" {
					h.Kw = st.Dropped
				} else {
					h.setTag("dropped", true)
				}
				msg = "Dropped. Nobody will ever know."
			} else {
				h.setTag("dropped", false)
				msg = "Tied off. The bards will sing of it."
			}
			lines[req.Line] = h.line()
			lines = setClosed(lines, req.Line, now)
		case "open":
			h.Kw = st.Open
			h.setTag("dropped", false)
			lines[req.Line] = h.line()
			lines = setClosed(lines, req.Line, time.Time{})
			msg = "It dangles once more."
		default:
			return "", nil, fmt.Errorf("a thread is done, dropped or open, not %q", req.To)
		}
	case "star":
		h.Prio = ""
		if req.On {
			h.Prio = "A"
			msg = "On the list for next session."
		}
		lines[req.Line] = h.line()
	case "follow":
		text := strings.TrimSpace(req.Text)
		if text == "" {
			return "", nil, fmt.Errorf("a follow up needs words")
		}
		link, label := sessionLink(fname, req.Session)
		lines = addLogLine(lines, req.Line, dnd.LogLine(now, text, link, label))
		msg = "Added to the thread."
	case "rename":
		text := strings.Join(strings.Fields(req.Text), " ")
		if text == "" {
			return "", nil, fmt.Errorf("a thread needs a name")
		}
		h.Name = text
		lines[req.Line] = h.line()
	case "delete":
		lines = append(lines[:req.Line:req.Line], lines[subtreeEnd(lines, req.Line):]...)
		msg = "Snipped."
	default:
		return "", nil, fmt.Errorf("no thread operation %q", req.Op)
	}
	return msg, nil, writePrep(fname, before, lines, "a loose thread")
}

// setClosed writes CLOSED: on a heading's planning line, or with a zero time
// takes it off.
func setClosed(lines []string, at int, when time.Time) []string {
	next := at + 1
	has := next < len(lines) && planningRe.MatchString(lines[next])
	if when.IsZero() {
		if !has || !prepClosedRe.MatchString(lines[next]) {
			return lines
		}
		rest := strings.TrimSpace(prepStampRe.ReplaceAllString(lines[next], ""))
		if rest == "" {
			return append(lines[:next:next], lines[next+1:]...)
		}
		lines[next] = leading(lines[next]) + rest
		return lines
	}
	stamp := "CLOSED: " + dnd.OrgStamp(when)
	switch {
	case has && prepClosedRe.MatchString(lines[next]):
		lines[next] = prepClosedStampRe.ReplaceAllString(lines[next], stamp)
	case has:
		lines[next] = leading(lines[next]) + stamp + " " + strings.TrimSpace(lines[next])
	default:
		lines = splice(lines, next, []string{stamp})
	}
	return lines
}

func leading(s string) string {
	return s[:len(s)-len(strings.TrimLeft(s, " \t"))]
}

/* SDOC: API
* POST /dnd/npc — The NPC Roster
	Adds people to the roster (headings tagged =:npc:=) and writes down what happens to them.

	*Method:* =POST=

	*Request Body:* ={op, file, line, title, name, text, session, role, where, attitude, props}=; an
	NPC is named by =file=, =line= and =title= as a thread is, or for =note= by =name= alone (the
	best match among the roster, as =@name= at the table).
	- =new= :: a heading called =name= at the end of =npcs.org= in the session folder, with =ROLE=,
	  =WHERE=, =ATTITUDE= and =MET= properties; =text= is its description, or with =session= the first
	  line of its history.
	- =note= :: adds =- [now] text= to its history, naming =session= when given.
	- =set= :: =props= (an empty value takes one off) and, with =name=, a new name. Worg keeps an
	  NPC's pictures this way: =TOKEN= (the token they stand on a map as), =PICTURES= (portraits and
	  handouts) and =TILES= (what they turn up with: a cart, a stall), paths relative to the NPC's
	  org file, several separated by spaces as org's multi-valued properties are (a space in one
	  written =%20=).
	- =delete= :: takes the heading and everything under it out.

	*Response:* as =GET /dnd/prep=, with =Made= the NPC made or written to.
	EDOC */
func PostDndNpc(w http.ResponseWriter, r *http.Request) {
	AccessControl(&w)
	var req prepRequest
	if !dndBody(w, r, &req) {
		return
	}
	dndLogLock.Lock()
	msg, made, err := npcOp(req, time.Now())
	dndLogLock.Unlock()
	if err != nil {
		dndError(w, http.StatusBadRequest, "%s", err)
		return
	}
	answerPrep(w, msg, made)
}

// findNpc is the roster's best match for a typed name.
func findNpc(name string) (*prepItem, []prepItem) {
	_, npcs := prepScan()
	names := make([]string, len(npcs))
	for i, n := range npcs {
		names[i] = n.Name
	}
	if i := dnd.MatchName(names, name); i >= 0 {
		return &npcs[i], npcs
	}
	return nil, npcs
}

func npcOp(req prepRequest, now time.Time) (string, *prepItem, error) {
	sd, _ := dndSessionDir()
	reread := func(fname string, at int) *prepItem {
		lines := fileLinesFresh(fname)
		b, _ := os.ReadFile(fname)
		st := prepStatesOf(string(b))
		if at < 0 || at >= len(lines) {
			return nil
		}
		h, _ := parsePrepHead(lines[at], st)
		it := prepItemAt(fname, lines, at, h, st, sd)
		return &it
	}
	switch req.Op {
	case "new":
		name := strings.Join(strings.Fields(strings.NewReplacer("*", "", ":", " ").Replace(req.Name)), " ")
		if name == "" {
			return "", nil, fmt.Errorf("an NPC needs a name")
		}
		fname, lines, err := prepNewFile(dndNpcFile, "Non-player characters")
		if err != nil {
			return "", nil, err
		}
		before := append([]string{}, lines...)
		lines = trimEnd(lines)
		at := len(lines) + 1
		lines = append(lines, "", "* "+name+"  :npc:")
		props := map[string]string{"MET": dnd.OrgStamp(now), "ROLE": req.Role, "WHERE": req.Where, "ATTITUDE": req.Attitude}
		for k, v := range req.Props {
			props[strings.ToUpper(k)] = v
		}
		lines, _ = setPropsIn(lines, at, len(lines)-1, "", props)
		if text := strings.TrimSpace(req.Text); text != "" {
			if link, label := sessionLink(fname, req.Session); link != "" {
				lines = append(lines, dnd.LogLine(now, text, link, label))
			} else {
				lines = append(lines, strings.Split(text, "\n")...)
			}
		}
		if err := writePrep(fname, before, lines, "an NPC"); err != nil {
			return "", nil, err
		}
		return "A new face: " + name + ".", reread(fname, at), nil
	case "note", "set", "delete":
	default:
		return "", nil, fmt.Errorf("no NPC operation %q", req.Op)
	}
	if req.Op == "note" && req.File == "" {
		found, _ := findNpc(req.Name)
		if found == nil {
			return "", nil, fmt.Errorf("nobody on the roster answers to %q", req.Name)
		}
		req.File, req.Line, req.Title = found.File, found.Line, found.Title
	}
	fname, lines, st, err := prepFile(req.File, req.Line, req.Title)
	if err != nil {
		return "", nil, err
	}
	before := append([]string{}, lines...)
	h, _ := parsePrepHead(lines[req.Line], st)
	switch req.Op {
	case "note":
		text := strings.TrimSpace(req.Text)
		if text == "" {
			return "", nil, fmt.Errorf("a note needs words")
		}
		link, label := sessionLink(fname, req.Session)
		lines = addLogLine(lines, req.Line, dnd.LogLine(now, text, link, label))
		if err := writePrep(fname, before, lines, "an NPC"); err != nil {
			return "", nil, err
		}
		return "Noted against " + h.Name + ".", reread(fname, req.Line), nil
	case "set":
		if name := strings.Join(strings.Fields(req.Name), " "); name != "" {
			h.Name = name
			lines[req.Line] = h.line()
		}
		props := map[string]string{}
		for k, v := range req.Props {
			k = strings.ToUpper(strings.TrimSpace(k))
			if k != "" && !strings.ContainsAny(k, ": \t") {
				props[k] = strings.TrimSpace(strings.ReplaceAll(v, "\n", " "))
			}
		}
		if len(props) > 0 {
			lines, _ = setPropsIn(lines, req.Line, noteOwnEnd(lines, req.Line), "", props)
		}
		if err := writePrep(fname, before, lines, "an NPC"); err != nil {
			return "", nil, err
		}
		return "", reread(fname, req.Line), nil
	default: // delete
		lines = append(lines[:req.Line:req.Line], lines[subtreeEnd(lines, req.Line):]...)
		return "Struck from the roster.", nil, writePrep(fname, before, lines, "an NPC")
	}
}

type quickRequest struct {
	Text string `json:"text"`
	Kind string `json:"kind"` // note, thread, npc; empty reads the text's sigil
	Npc  string `json:"npc"`
}

/* SDOC: API
* POST /dnd/play/session/{id}/quick — A Note Typed at the Table
	One line from the DM's note box: an ordinary note, a loose thread or something about an NPC,
	logged in the session either way.

	*Method:* =POST=

	*Request Body:* ={text, kind, npc}=. With no =kind= the text says what it is: =? words= is a
	loose thread, =@Name: words= (or =@Name words=, the name one word) is about an NPC, anything else
	a note. With =kind= (=note=, =thread=, =npc=) and =npc= the text is taken as it is.
	- a thread is filed under the session's =* Loose threads= and logged as =*Loose thread.* words=;
	- an NPC note goes into the history of the roster's best match for the name, or a new NPC in
	  =npcs.org= when nobody matches, and is logged as =*NPC: Name.* words=.

	*Response:* ={Ok, Msg, Kind, New, Item, Session}=: =Item= the thread or NPC written, =New= true for
	an NPC met for the first time, =Session= the session record.
	EDOC */
func PostDndPlayQuick(w http.ResponseWriter, r *http.Request) {
	AccessControl(&w)
	var req quickRequest
	if !dndBody(w, r, &req) {
		return
	}
	id := mux.Vars(r)["id"]
	res, err := quickNote(id, req, time.Now())
	if err != nil {
		dndError(w, http.StatusBadRequest, "%s", err)
		return
	}
	dndJson(w, res)
}

func quickNote(id string, req quickRequest, now time.Time) (map[string]interface{}, error) {
	if _, _, err := dndSessionText(id); err != nil {
		return nil, err
	}
	kind, npc, text := req.Kind, strings.TrimSpace(req.Npc), strings.TrimSpace(req.Text)
	if kind == "" {
		kind, npc, text = dnd.ParseQuickNote(req.Text)
	}
	res := map[string]interface{}{"Ok": true, "Kind": kind}
	stamp := now.Format(dnd.SessionNoteTimeFormat)
	switch kind {
	case dnd.QuickThread:
		if text == "" {
			return nil, fmt.Errorf("a loose thread needs words")
		}
		st := prepStatesOf("")
		info, err := updateDndSession(id, func(t string) string {
			t = dnd.AddSessionThread(t, st.Open, text, now)
			return dnd.AppendNotes(t, []dnd.SessionNote{{Time: stamp, Text: dnd.ThreadNote(text)}})
		}, "a loose thread")
		if err != nil {
			return nil, err
		}
		file, _ := dndSessionFile(id)
		PublishReload(file)
		threads, _ := prepScan()
		for i := len(threads) - 1; i >= 0; i-- {
			if threads[i].File == file && threads[i].Name == strings.Join(strings.Fields(text), " ") {
				res["Item"] = threads[i]
				break
			}
		}
		res["Session"], res["Msg"] = info, "A loose thread, for later."
	case dnd.QuickNpc:
		if npc == "" {
			return nil, fmt.Errorf("who is it about? @Name: words")
		}
		dndLogLock.Lock()
		found, _ := findNpc(npc)
		var msg string
		var item *prepItem
		var err error
		if found == nil {
			msg, item, err = npcOp(prepRequest{Op: "new", Name: npc, Text: text, Session: id}, now)
			res["New"] = true
		} else if text != "" {
			msg, item, err = npcOp(prepRequest{Op: "note", File: found.File, Line: found.Line, Title: found.Title, Text: text, Session: id}, now)
		} else {
			item, msg = found, "Seen again: "+found.Name+"."
		}
		dndLogLock.Unlock()
		if err != nil {
			return nil, err
		}
		name := npc
		if item != nil {
			name = item.Name
			res["Item"] = item
		}
		info, err := updateDndSession(id, func(t string) string {
			return dnd.AppendNotes(t, []dnd.SessionNote{{Time: stamp, Text: dnd.NpcNote(name, text)}})
		}, "an NPC note")
		if err != nil {
			return nil, err
		}
		res["Session"], res["Msg"] = info, msg
	default:
		if text == "" {
			return nil, fmt.Errorf("an empty note")
		}
		info, err := updateDndSession(id, func(t string) string {
			return dnd.AppendNotes(t, []dnd.SessionNote{{Time: stamp, Text: text}})
		})
		if err != nil {
			return nil, err
		}
		res["Kind"], res["Session"], res["Msg"] = dnd.QuickNote, info, "Noted."
	}
	return res, nil
}

/* SDOC: API
* POST /dnd/play/session/{id}/recap — Keep a Session's Recap
	Writes the "previously on" of a session into its =* Recap= section, replacing what was there;
	an empty =text= takes the section away.

	*Method:* =POST=

	*Request Body:* ={text}= org text.

	*Response:* The session detail, its =recap= the section as written.
	EDOC */
func PostDndPlayRecap(w http.ResponseWriter, r *http.Request) {
	AccessControl(&w)
	var req struct {
		Text string `json:"text"`
	}
	if !dndBody(w, r, &req) {
		return
	}
	id := mux.Vars(r)["id"]
	if _, err := updateDndSession(id, func(t string) string { return dnd.SetSessionRecap(t, req.Text) }, "a recap"); err != nil {
		dndError(w, http.StatusNotFound, "%s", err)
		return
	}
	d, err := GetDndSession(id)
	if err != nil {
		dndError(w, http.StatusNotFound, "%s", err)
		return
	}
	dndJson(w, d)
}
