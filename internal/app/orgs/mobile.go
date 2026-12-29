package orgs

// The phone app's half of the server.
//
// The phone is a thin client: every file is read, every edit is made and
// every date is worked out here, as for worg and the command line. What the
// phone needs that they did not:
//
//  1. **Asking cheaply whether anything changed.** A phone that wakes up
//     asks GET /changes?since=<the reload counter it last saw> - one small
//     answer - and fetches a view again only when its files moved. It holds no
//     /events stream while it is in somebody's pocket.
//  2. **Edits made offline, sent later.** POST /mobile/batch takes the edits
//     the phone queued, each naming the heading as the phone last saw it. One
//     whose heading has changed since is refused as a conflict, not applied to
//     whatever heading now has that hash. Each op has an id, so a batch sent
//     twice (the answer to the first was lost in a tunnel) applies once.
//  3. **Dates read relative to when they were typed.** "tomorrow" typed at
//     11pm and sent the next morning is still the day after it was typed: the
//     op carries the phone's wall clock and the date is read against that, by
//     the same parser as `orgs sched` (internal/orgdate) - no third copy of the
//     grammar on the phone.
//
// Pairing (mobilepair.go) and Web Push (mobilepush.go) are beside this. The
// app itself is mobile/ at the top of the repo, served at /m/.

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/mux"
	"github.com/ihdavids/go-org/org"
	"github.com/ihdavids/orgs/internal/common"
	"github.com/ihdavids/orgs/internal/orgdate"
	"github.com/ihdavids/orgs/mobile"
)

func mobileConf() common.MobileSettings {
	if Conf().Server == nil {
		return common.MobileSettings{}
	}
	return Conf().Server.Mobile
}

// ---------------------------------------------------------------------------
// What changed: a short memory of which files were read again at which index.
// ---------------------------------------------------------------------------

type fileChange struct {
	index uint64
	file  string
}

const changeLogSize = 2048

var changeLog = struct {
	sync.Mutex
	ring []fileChange
	// Every change after floor is in ring. Zero until the ring first fills,
	// then the index of the last change pushed out: a client asking from
	// before it is told to start again.
	floor uint64
	// Set once the first change is noted. A client holding an index from a
	// previous run of the server has numbers that mean nothing now.
	started bool
	first   uint64
}{}

// noteFileChange remembers that file was read again at index. Called where
// ReloadIndex goes up (orgdb.go, canvas.go), under the database's lock.
func noteFileChange(index uint64, file string) {
	changeLog.Lock()
	defer changeLog.Unlock()
	if !changeLog.started {
		changeLog.started, changeLog.first = true, index
	}
	if len(changeLog.ring) >= changeLogSize {
		changeLog.floor = changeLog.ring[0].index
		changeLog.ring = append(changeLog.ring[:0], changeLog.ring[1:]...)
	}
	changeLog.ring = append(changeLog.ring, fileChange{index, file})
}

// changesSince is the answer to GET /changes for since, at the database's
// current index.
func changesSince(since, now uint64) common.MobileChanges {
	out := common.MobileChanges{Ok: true, Index: now, Since: since, Files: []string{}}
	if since == now {
		return out
	}
	changeLog.Lock()
	defer changeLog.Unlock()
	// Ahead of the server (it restarted and has not counted that far yet), or
	// further back than remembered: everything may have changed.
	if since > now || since < changeLog.floor || since == 0 || (changeLog.started && since+1 < changeLog.first) {
		out.Full = true
		return out
	}
	seen := map[string]bool{}
	for _, c := range changeLog.ring {
		if c.index > since && !seen[c.file] {
			seen[c.file] = true
			out.Files = append(out.Files, c.file)
		}
	}
	return out
}

/* SDOC: API
* GET /changes — What Changed Since
	What a client that went away (a phone in a pocket) needs to know when it
	comes back, in one small answer instead of an open =/events= stream.

	| Parameter | Description |
	|-----------+-------------|
	| =since=   | the =Index= from the last answer (or an event's =index=) |

	*Response:* a =MobileChanges=: =Index= (now), =Files= (each file read
	again since, once) and =Full=, set when the server does not remember that
	far back - it restarted, or more than two thousand reloads ago - and the
	client should fetch whatever it shows again. Nothing changed is =Files= empty
	and =Index= equal to =since=.
EDOC */
func RequestChanges(w http.ResponseWriter, r *http.Request) {
	since, _ := strconv.ParseUint(r.URL.Query().Get("since"), 10, 64)
	w.Header().Set("Cache-Control", "no-store")
	dynJson(w, changesSince(since, GetDb().ReloadIndex))
}

// ---------------------------------------------------------------------------
// The app's starting facts.
// ---------------------------------------------------------------------------

// mobileCapture is the template quick add files with: the configured one,
// else the first entry template.
func mobileCapture(user string) (common.CaptureTemplate, []string) {
	temps, _ := QueryCaptureTemplates(user)
	names := []string{}
	var pick *common.CaptureTemplate
	want := mobileConf().Capture
	for i := range temps {
		t := &temps[i]
		ty := strings.ToLower(t.Type)
		if ty != "" && ty != "entry" {
			continue
		}
		names = append(names, t.Name)
		if pick == nil && (want == "" || t.Name == want) {
			pick = t
		}
	}
	if pick == nil {
		return common.CaptureTemplate{}, names
	}
	return *pick, names
}

// mobileInbox is the Inbox tab's query: the configured one, else the open
// tasks in the file quick add files into.
func mobileInbox(t common.CaptureTemplate) string {
	if q := strings.TrimSpace(mobileConf().Inbox); q != "" {
		return q
	}
	f := t.CapTarget.Filename
	if f == "" || strings.Contains(f, "{{") {
		return "IsTask()"
	}
	return fmt.Sprintf(`IsTask() && InFile(%q)`, regexp.QuoteMeta(filepath.Base(f))+"$")
}

/* SDOC: API
* GET /mobile/config — The Phone App's Settings
	What the phone app (=/m/=) reads when it starts: who is logged in, the
	server's version and reload counter, the capture template quick add uses
	and the others it may offer, the Inbox query, the default keywords, the
	Web Push key (empty when push is off) and whether the map and voice notes
	are there. See =mobile:= in the settings.
EDOC */
func RequestMobileConfig(w http.ResponseWriter, r *http.Request) {
	user := GetUsername(r)
	t, names := mobileCapture(user)
	active, done := ParseTodoStates(Conf().Server.DefaultTodoStates)
	cfg := common.MobileConfig{Ok: true, User: user, Version: common.Version, Index: GetDb().ReloadIndex,
		Capture: t.Name, Templates: names, Inbox: mobileInbox(t), TodoKeys: active, DoneKeys: done,
		Map: featureOn(mapFeature), Voice: whisperManaged() || strings.TrimSpace(voiceSettings().Url) != "", Ledger: featureOn("ledger")}
	if pushOn() {
		if k, err := pushKeys(); err == nil {
			cfg.PushKey = k.Public
		}
	}
	touchDevice(r)
	w.Header().Set("Cache-Control", "no-store")
	dynJson(w, cfg)
}

// ---------------------------------------------------------------------------
// Quick add: one line, read into a heading.
// ---------------------------------------------------------------------------

// mobileNow reads the phone's wall clock, falling back to the server's.
func mobileNow(at string) time.Time {
	for _, f := range []string{"2006-01-02T15:04:05", "2006-01-02T15:04"} {
		if t, err := time.ParseInLocation(f, at, time.Local); err == nil {
			return t
		}
	}
	return time.Now()
}

var quickPrioRe = regexp.MustCompile(`^(?:!([A-Za-z0-9])|\[#([A-Za-z0-9])\])$`)

// The words that join a date to what comes before it: "dentist on fri",
// "call at 2pm".
var quickJoiners = map[string]bool{"on": true, "at": true}

// trailingDate takes the longest run of words at the end of words (four at
// most) that reads as a date, and hands back the rest and the stamp.
func trailingDate(words []string, now time.Time) ([]string, string) {
	for k := min(4, len(words)); k >= 1; k-- {
		cand := words[len(words)-k:]
		// A date phrase starts with something that could start one: a lone
		// number ("chapter 3") is a word, not the third of the month.
		if _, err := strconv.Atoi(cand[0]); err == nil {
			continue
		}
		d, set, err := orgdate.ParseDate(strings.Join(cand, " "), now)
		if err != nil || !set || d.Raw != "" {
			continue
		}
		rest := words[:len(words)-k]
		if len(rest) > 0 && quickJoiners[strings.ToLower(rest[len(rest)-1])] {
			rest = rest[:len(rest)-1]
		}
		if len(rest) == 0 {
			// The whole line is a date: it is a title that happens to read as
			// one ("Monday"), not a heading with no words.
			return words, ""
		}
		return rest, d.String()
	}
	return words, ""
}

// parseQuick reads a quick add line: `#tag`s, a priority (`!a`, `[#A]`), a
// trailing date (scheduled), and `due <date>` (deadline). Everything else is
// the title. A task gets the first keyword unless it starts with one.
func parseQuick(text string, task bool, now time.Time) common.MobileQuickParse {
	out := common.MobileQuickParse{Ok: true, Tags: []string{}}
	active, done := ParseTodoStates(Conf().Server.DefaultTodoStates)
	keys := map[string]bool{}
	for _, k := range append(append([]string{}, active...), done...) {
		keys[k] = true
	}
	var words []string
	for _, w := range strings.Fields(text) {
		switch {
		case strings.HasPrefix(w, "#") && len(w) > 1 && !strings.HasPrefix(w, "#+"):
			for _, t := range strings.Split(w[1:], ":") {
				if t != "" && !containsString(out.Tags, t) {
					out.Tags = append(out.Tags, t)
				}
			}
		case quickPrioRe.MatchString(w):
			m := quickPrioRe.FindStringSubmatch(w)
			out.Priority = strings.ToUpper(m[1] + m[2])
		default:
			words = append(words, w)
		}
	}
	// `due fri`: the words after the last "due" that read as a date.
	for i := len(words) - 2; i >= 0; i-- {
		if !strings.EqualFold(words[i], "due") {
			continue
		}
		tail := words[i+1:]
		if d, set, err := orgdate.ParseDate(strings.Join(tail, " "), now); err == nil && set && d.Raw == "" {
			if i > 0 {
				out.Deadline = d.String()
				words = words[:i]
			}
		}
		break
	}
	words, out.Scheduled = trailingDate(words, now)
	title := strings.Join(words, " ")
	if strings.TrimSpace(title) == "" {
		out.Ok, out.Msg = false, "nothing to file"
		return out
	}
	first, _, _ := strings.Cut(title, " ")
	if task && !keys[first] && len(active) > 0 {
		title = active[0] + " " + title
	}
	out.Headline = strings.TrimSpace(title)
	return out
}

func containsString(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

/* SDOC: API
* POST /mobile/quick — Read a Quick Add Line
	How a line typed into the phone's quick add will be filed, for the preview
	under the box: the title (with the keyword a task gets), =#tags=, a
	priority (=!a= or =[#A]=), a date at the end (=call the dentist fri 2pm=,
	scheduled) and =due <date>= (a deadline). Dates are read the way =orgs
	sched= reads them, relative to =At=, the phone's wall clock.

	*Request Body (JSON):* a =MobileQuick=: =Text=, =At= (=2006-01-02T15:04=),
	=Task=.

	*Response:* a =MobileQuickParse=.
EDOC */
func PostMobileQuick(w http.ResponseWriter, r *http.Request) {
	var q common.MobileQuick
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&q); err != nil {
		answerErr(w, err)
		return
	}
	dynJson(w, parseQuick(q.Text, q.Task, mobileNow(q.At)))
}

// ---------------------------------------------------------------------------
// The outbox: edits made on the phone, applied in order.
// ---------------------------------------------------------------------------

// Ops already applied, by id, so a batch sent twice applies once. Kept in
// memory: a retry comes seconds after the first try, not across a restart.
var appliedOps = struct {
	sync.Mutex
	m     map[string]common.MobileOpResult
	order []string
}{m: map[string]common.MobileOpResult{}}

const appliedOpsKeep = 4096

func rememberOp(res common.MobileOpResult) {
	appliedOps.Lock()
	defer appliedOps.Unlock()
	if _, ok := appliedOps.m[res.Id]; !ok {
		appliedOps.order = append(appliedOps.order, res.Id)
	}
	appliedOps.m[res.Id] = res
	for len(appliedOps.order) > appliedOpsKeep {
		delete(appliedOps.m, appliedOps.order[0])
		appliedOps.order = appliedOps.order[1:]
	}
}

func appliedOp(id string) (common.MobileOpResult, bool) {
	appliedOps.Lock()
	defer appliedOps.Unlock()
	r, ok := appliedOps.m[id]
	return r, ok
}

// sameFile is whether two names are one file: the phone has the name the
// server gave it, but a file loaded by a relative name may be asked for by
// its absolute one.
func sameFile(a, b string) bool {
	if a == b {
		return true
	}
	aa, err1 := filepath.Abs(a)
	bb, err2 := filepath.Abs(b)
	return err1 == nil && err2 == nil && aa == bb
}

// findHeading finds the heading an op names: by hash (which follows a
// heading through edits to its file, hashforward.go) when the title still
// matches, else by its title, if that is unique in the file. A heading that
// cannot be found for certain is a conflict, not a guess.
func findHeading(hash, file, title string) (*common.Todo, string) {
	if hash != "" {
		if sec := GetDb().FindByHash(hash); sec != nil {
			if t := SectionToTodo(sec, nil); t != nil && (title == "" || t.Headline == title) {
				return t, ""
			}
		}
	}
	if file == "" || title == "" {
		return nil, "the heading is gone"
	}
	var found []*common.Todo
	walkSections(func(f *common.OrgFile, sec *org.Section) {
		if !sameFile(f.Filename, file) {
			return
		}
		if t := SectionToTodo(sec, f); t != nil && t.Headline == title {
			found = append(found, t)
		}
	})
	switch len(found) {
	case 1:
		return found[0], ""
	case 0:
		return nil, fmt.Sprintf("%q is no longer in %s", title, filepath.Base(file))
	}
	return nil, fmt.Sprintf("%d headings in %s are called %q", len(found), filepath.Base(file), title)
}

func applyOp(op common.MobileOp, user string) common.MobileOpResult {
	res := common.MobileOpResult{Id: op.Id, Status: "error"}
	fail := func(status, msg string) common.MobileOpResult {
		res.Status, res.Msg = status, msg
		return res
	}
	now := mobileNow(op.At)
	switch op.Kind {
	case "state":
		t, why := findHeading(op.Hash, op.File, op.Title)
		if t == nil {
			return fail("conflict", why)
		}
		// From "*" (a notification's Done button, which cannot know) is
		// whatever it is now; To "*done" is the first finished keyword of the
		// heading's own file.
		to := op.To
		_, done := ValidStatusFromFile(GetDb().FindByFile(t.Filename))
		if to == "*done" {
			if len(done) == 0 {
				return fail("error", "that file has no finished keyword")
			}
			to = done[0]
			if containsString(done, t.Status) {
				res.Ok, res.Status = true, "already"
				return res
			}
		}
		if t.Status == to {
			res.Ok, res.Status = true, "already"
			return res
		}
		if op.From != "*" && t.Status != op.From {
			return fail("conflict", fmt.Sprintf("%q is %s now, not %s", op.Title, orNone(t.Status), orNone(op.From)))
		}
		r, err := ChangeStatus(&common.TodoItemChange{Hash: t.Hash, Value: to, Note: op.Note})
		if err != nil {
			if r.Msg != "" {
				return fail("conflict", r.Msg)
			}
			return fail("error", err.Error())
		}
		res.Ok, res.Status, res.Msg = true, "done", r.Msg
	case "date":
		name := strings.ToUpper(op.Name)
		if name != "SCHEDULED" && name != "DEADLINE" {
			return fail("error", "a date is SCHEDULED or DEADLINE, not "+op.Name)
		}
		t, why := findHeading(op.Hash, op.File, op.Title)
		if t == nil {
			return fail("conflict", why)
		}
		stamp, err := orgdate.ParseDateToOrg(op.When, now)
		if err != nil {
			return fail("error", err.Error())
		}
		r, err := ChangeDate(&common.TodoDateChange{Hash: t.Hash, Name: name, Value: stamp})
		if err != nil {
			return fail("error", err.Error())
		}
		if !r.Ok {
			return fail("error", r.Msg)
		}
		res.Ok, res.Status, res.Msg = true, "done", strings.ToLower(name)+" "+orNone(stamp)
	case "capture":
		q := parseQuick(op.Text, op.Task, now)
		if !q.Ok {
			return fail("error", q.Msg)
		}
		tname := op.Template
		if tname == "" {
			t, _ := mobileCapture(user)
			tname = t.Name
		}
		if tname == "" {
			return fail("error", "no capture template to file with: add one, or set mobile.capture")
		}
		body := ""
		if q.Scheduled != "" || q.Deadline != "" {
			var plan []string
			if q.Scheduled != "" {
				plan = append(plan, "SCHEDULED: "+q.Scheduled)
			}
			if q.Deadline != "" {
				plan = append(plan, "DEADLINE: "+q.Deadline)
			}
			body = strings.Join(plan, " ") + "\n"
		}
		body += strings.TrimSpace(op.Body)
		r, err := Capture(db, &common.Capture{Template: tname, NewNode: common.NewNode{
			Headline: q.Headline, Content: body, Tags: q.Tags, Priority: q.Priority}}, user)
		if err != nil {
			return fail("error", err.Error())
		}
		if !r.Ok {
			return fail("error", r.Msg)
		}
		res.Ok, res.Status, res.Msg = true, "done", "filed with "+tname
	case "clockin":
		t, why := findHeading(op.Hash, op.File, op.Title)
		if t == nil {
			return fail("conflict", why)
		}
		r, err := Clock().ClockIn(&common.Target{Type: "hash", Id: t.Hash})
		if err != nil {
			return fail("error", err.Error())
		}
		if !r.Ok {
			return fail("error", r.Msg)
		}
		res.Ok, res.Status = true, "done"
	case "clockout":
		r, err := Clock().ClockOut()
		if err != nil {
			return fail("error", err.Error())
		}
		res.Ok, res.Status, res.Msg = true, "done", r.Msg
	case "refile":
		t, why := findHeading(op.Hash, op.File, op.Title)
		if t == nil {
			return fail("conflict", why)
		}
		to, why := findHeading(op.Target, op.TargetFile, op.TargetTitle)
		if to == nil {
			return fail("conflict", "where it was going: "+why)
		}
		r, err := Refile(db, &common.Refile{FromId: common.Target{Type: "hash", Id: t.Hash},
			ToId: common.Target{Type: "hash", Id: to.Hash}}, nil, false)
		if err != nil {
			return fail("error", err.Error())
		}
		if !r.Ok {
			return fail("error", r.Msg)
		}
		res.Ok, res.Status = true, "done"
	default:
		return fail("error", "no such edit: "+op.Kind)
	}
	return res
}

/* SDOC: API
* POST /mobile/batch — Apply Edits Made on a Phone
	The phone app's outbox: edits made while offline (or online - every edit
	goes this way), applied in order. Each names the heading as the phone last
	saw it, so one whose heading changed since is refused, not applied to
	whatever heading has that hash now.

	*Request Body (JSON):* ={"Ops": [MobileOp, ...]}=. Every op has an =Id=
	(unique; a batch sent twice applies each op once), a =Kind= and =At=, the
	phone's wall clock when it was made (=2006-01-02T15:04=). Heading ops name
	it by =Hash=, =File= and =Title=.

	| Kind       | Fields | Does |
	|------------+--------+------|
	| =state=    | =From=, =To=, =Note= | change the keyword; a conflict when it is no longer =From= (=*= for any); =To= =*done= is the file's first finished keyword |
	| =date=     | =Name= (=SCHEDULED=, =DEADLINE=), =When= (=fri 2pm=, =+1w=, empty to clear) | set a date, read relative to =At= |
	| =capture=  | =Text= (a quick add line, see =/mobile/quick=), =Body=, =Template=, =Task= | file a new heading |
	| =clockin=  | | start the clock on it |
	| =clockout= | | stop the clock |
	| =refile=   | =Target=, =TargetFile=, =TargetTitle= | move it under another heading |

	*Response:* a =MobileBatchResult=: one =MobileOpResult= per op, in order,
	with =Status= =done=, =already= (it was so already, or applied before),
	=conflict= (=Msg= says what changed) or =error=, and the reload counter
	after.
EDOC */
func PostMobileBatch(w http.ResponseWriter, r *http.Request) {
	var b common.MobileBatch
	if err := json.NewDecoder(io.LimitReader(r.Body, 4<<20)).Decode(&b); err != nil {
		answerErr(w, err)
		return
	}
	user := GetUsername(r)
	out := common.MobileBatchResult{Ok: true, Results: []common.MobileOpResult{}}
	for _, op := range b.Ops {
		if op.Id == "" {
			out.Results = append(out.Results, common.MobileOpResult{Status: "error", Msg: "an op needs an Id"})
			continue
		}
		if prev, ok := appliedOp(op.Id); ok {
			if prev.Ok {
				prev.Status = "already"
			}
			out.Results = append(out.Results, prev)
			continue
		}
		res := applyOp(op, user)
		// Conflicts and errors are not remembered: the person may fix things
		// on the server and the phone send the same op again.
		if res.Ok {
			rememberOp(res)
		}
		out.Results = append(out.Results, res)
		// Read what that wrote before the next op looks for its heading.
		GetDb().ReloadChanged()
	}
	touchDevice(r)
	out.Index = GetDb().ReloadIndex
	dynJson(w, out)
}

// ---------------------------------------------------------------------------
// Routes and the app.
// ---------------------------------------------------------------------------

func registerMobileRoutes(router, api *mux.Router) {
	router.HandleFunc("/mobile/pair/redeem", PostMobileRedeem).Methods("POST") // public: the code is the credential
	router.HandleFunc("/mobile/ca.crt", RequestMobileCA).Methods("GET")         // public: fetched before the phone trusts https
	api.HandleFunc("/changes", RequestChanges).Methods("GET")
	api.HandleFunc("/mobile/config", RequestMobileConfig).Methods("GET")
	api.HandleFunc("/mobile/quick", PostMobileQuick).Methods("POST")
	api.HandleFunc("/mobile/batch", PostMobileBatch).Methods("POST")
	api.HandleFunc("/mobile/pair", PostMobilePair).Methods("POST")
	api.HandleFunc("/mobile/devices", RequestMobileDevices).Methods("GET")
	api.HandleFunc("/mobile/devices", DeleteMobileDevice).Methods("DELETE")
	api.HandleFunc("/mobile/push/subscribe", PostPushSubscribe).Methods("POST")
	api.HandleFunc("/mobile/push/unsubscribe", PostPushUnsubscribe).Methods("POST")
	api.HandleFunc("/mobile/push/test", PostPushTest).Methods("POST")
}

// mobileHandler serves the app under /m/. The page and the service worker
// are always revalidated (a new build must reach the phone on its next
// open); everything else may be cached for a day, the service worker
// keeping its own copy besides.
func mobileHandler() http.Handler {
	files := http.FileServer(http.FS(mobile.Content))
	return http.StripPrefix("/m", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/", "/index.html", "/sw.js", "/manifest.webmanifest":
			w.Header().Set("Cache-Control", "no-cache")
		default:
			w.Header().Set("Cache-Control", "max-age=86400")
		}
		if r.URL.Path == "/sw.js" {
			w.Header().Set("Service-Worker-Allowed", "/m/")
		}
		if r.URL.Path == "/manifest.webmanifest" {
			w.Header().Set("Content-Type", "application/manifest+json")
		}
		// A shared link or picture arrives as a POST (the manifest's
		// share_target); the service worker answers it, but a phone whose
		// worker has not started yet lands here and gets the page.
		if r.Method == http.MethodPost {
			r.Method = http.MethodGet
			r.URL.Path = "/"
		}
		files.ServeHTTP(w, r)
	}))
}
