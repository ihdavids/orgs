package orgs

// The agenda's answer, file by file.
//
// agendaCache keeps whole answers against OrgDb.ReloadIndex, so saving any
// file made the next /agenda walk every file again: 11 ms warm, 50-60 ms
// straight after a save on 2000 files. Underneath it this keeps each file's
// share of an answer (its nodes and the days they land on) against that
// file's version, so after a save only the saved file is walked again and the
// rest are stitched back together.
//
// Stitched in the database's file order and each file's own heading order,
// which is the order the single walk visited them in, so node indexes and the
// stable day sorts come out exactly as before.
//
// A file's share is only its own when the query reads nothing outside the
// heading's file. A query naming a function that looks at other files
// (backlinks, links, blockers), or one this list does not know, is built in
// one walk as before.

import (
	"regexp"
	"sync"

	"github.com/ihdavids/go-org/org"
	"github.com/ihdavids/orgs/internal/common"
)

// Query functions whose answer depends only on the heading and its own file
// (and the clock, which is in every cache key to the minute). Missing from
// here on purpose: HasBacklinks, BacklinkCount, HasLinks, HasBrokenLinks,
// LinksTo (the link index), IsBlocked, IsBlockedProject (blockers by id,
// edna). A new function is left out until someone checks it, which costs
// speed, never a stale answer.
var agendaPerFileFuncs = map[string]bool{}

func init() {
	for _, n := range []string{"IsProject", "IsActive", "IsNextTask", "HasAStatus", "IsPartOfProject",
		"HasBlock", "HasDrawer", "HasTable", "ReviewDue", "HasReview", "IsRecurring", "HasChecklist",
		"HasBudget", "OverBudget", "ChecklistDone", "ChecklistCount", "ChecklistLeft", "HasTags",
		"HasTagMatching", "InTagGroup", "NoTags", "IsStatus", "IsTodo", "IsTask", "IsDone", "InFile",
		"IsArchived", "IsPriority", "IsRecord", "IsCollection", "InCollection", "IsHabit", "HabitStreak",
		"MissedHabit", "HasProperty", "PropCompare", "InheritedProperty", "MatchProperty",
		"MatchHeadline", "MatchContent", "OnDate", "DateBefore", "DateAfter", "HasScheduled",
		"HasDeadline", "HasTimestamp", "HasAnyDate", "DeadlinePast", "ScheduledPast", "HasClock",
		"DaysOld", "OlderThan", "Today", "Yesterday", "ThisWeek"} {
		agendaPerFileFuncs[n] = true
	}
}

var agendaCallRe = regexp.MustCompile(`([A-Za-z_][A-Za-z0-9_]*)\s*\(`)

// Whether each file's part of the query's answer can be kept on its own.
func agendaQueryPerFile(query string) bool {
	for _, m := range agendaCallRe.FindAllStringSubmatch(query, -1) {
		if !agendaPerFileFuncs[m[1]] {
			return false
		}
	}
	return true
}

// One file's share: its nodes, and the days they land on with Node counted
// from the file's first node.
type agendaPart struct {
	nodes []common.AgendaNode
	occs  []agendaOcc
}

type agendaPartsEntry struct {
	version uint64
	part    agendaPart
}

// Parts by cache key (the answer's key: query, rules, minute), then file.
type agendaPartsT struct {
	sync.Mutex
	db    *OrgDb
	order []string
	byKey map[string]map[string]agendaPartsEntry
}

var agendaParts agendaPartsT

// The most answers kept file by file. An agenda client asks for a handful of
// ranges; each key holds a part per file, and the minute in the key retires
// old ones anyway.
const agendaPartsKeys = 16

func (self *agendaPartsT) forKey(db *OrgDb, key string) map[string]agendaPartsEntry {
	self.Lock()
	defer self.Unlock()
	if self.db != db {
		self.db, self.order, self.byKey = db, nil, map[string]map[string]agendaPartsEntry{}
	}
	if m, ok := self.byKey[key]; ok {
		return m
	}
	if len(self.order) >= agendaPartsKeys {
		delete(self.byKey, self.order[0])
		self.order = self.order[1:]
	}
	m := map[string]agendaPartsEntry{}
	self.byKey[key] = m
	self.order = append(self.order, key)
	return m
}

func (self *agendaPartsT) forget() {
	self.Lock()
	defer self.Unlock()
	self.db, self.order, self.byKey = nil, nil, nil
}

func (self *agendaPartsT) get(m map[string]agendaPartsEntry, name string, v uint64) (agendaPart, bool) {
	self.Lock()
	defer self.Unlock()
	e, ok := m[name]
	return e.part, ok && e.version == v
}

func (self *agendaPartsT) put(m map[string]agendaPartsEntry, name string, v uint64, p agendaPart) {
	self.Lock()
	defer self.Unlock()
	m[name] = agendaPartsEntry{version: v, part: p}
}

// agendaEachPart calls take with each file's part, in the order one walk of
// the query would have visited them, building the parts a file's version
// says have moved. visit is what a walk calls for each heading it finds.
func agendaEachPart(key, query string, visit func(p *agendaPart, keys *agendaKeys, sec *org.Section, f *common.OrgFile), take func(agendaPart)) error {
	if !agendaQueryPerFile(query) {
		var p agendaPart
		keys := &agendaKeys{}
		err := agendaSections(query, func(sec *org.Section, f *common.OrgFile) { visit(&p, keys, sec, f) })
		if err == nil {
			take(p)
		}
		return err
	}
	db := GetDb()
	versions, _ := db.FileVersions()
	var exp *Expr
	files := db.GetFiles()
	if q := query; q != "" {
		var err error
		if exp, err = ParseString(&common.StringQuery{Query: q}); err != nil {
			return err
		}
		files, _ = filesForQuery(q)
	}
	registerAllSections()
	cache := agendaParts.forKey(db, key)
	for _, name := range files {
		f := db.GetFile(name)
		if f == nil || f.Doc == nil {
			continue
		}
		v := versions[name]
		if p, ok := agendaParts.get(cache, name, v); ok {
			take(p)
			continue
		}
		var p agendaPart
		keys := &agendaKeys{}
		if exp == nil {
			for _, sec := range flattenSections(f) {
				if sec.Headline != nil {
					visit(&p, keys, sec, f)
				}
			}
		} else {
			var walk func(s *org.Section)
			walk = func(s *org.Section) {
				if EvalString(exp, s, f) {
					visit(&p, keys, s, f)
				}
				for _, c := range s.Children {
					walk(c)
				}
			}
			for _, s := range f.Doc.Outline.Children {
				walk(s)
			}
			if exp.callErr != nil {
				return exp.callErr
			}
		}
		agendaParts.put(cache, name, v, p)
		take(p)
	}
	return nil
}
