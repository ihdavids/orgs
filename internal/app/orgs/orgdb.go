//lint:file-ignore ST1006 allow the use of self
package orgs

import (
	"crypto/sha1"
	b64 "encoding/base64"
	"fmt"
	"io/fs"
	"io/ioutil"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	//"github.com/fsnotify/fsnotify"
	"github.com/flosch/pongo2/v5"
	"github.com/ihdavids/go-org/org"
	"github.com/ihdavids/orgs/internal/common"
	"github.com/ihdavids/orgs/internal/common/rfsnotify"
)

type TableFile struct {
	Table *org.Table
	File  *common.OrgFile
}

type OrgDb struct {
	ByFile       map[string]*common.OrgFile
	ByHash       map[string]*org.Section
	ById         map[string]*org.Section
	ByCustomId   map[string]*org.Section
	ByHashToFile map[string]*common.OrgFile
	NamedTables  map[string][]*TableFile
	Tags         []string
	Filenames    []string
	ReloadIndex  uint64
	// How many times each file has been read, one counter per file.
	//
	// `ReloadIndex` is the whole database's version and every index here is
	// gated on it, so one saved file invalidates all of them - which is the
	// difference between a save costing one file and a save costing the
	// database. This is the number a per-file cache can be keyed on instead.
	fileVersion map[string]uint64
	// When each file was last changed on disk as of its last read, for
	// ReloadChanged.
	loadedMod map[string]time.Time
	// Which version of each file the hash/id registries hold its sections
	// at, and the ids a re-read took out of them. See buildHashIndex.
	hashRegistered map[string]uint64
	idsDropped     map[string]bool
	hashChecked    bool
	hashCheckedAt  uint64
	// Hashes a re-read of a file changed, old to new (hashforward.go), so a
	// hash a client read before an edit still finds its heading.
	movedHash map[string]string

	dblock      sync.RWMutex
	watcher     *rfsnotify.RWatcher
	watcherdone chan bool
}

func NewOrgDb() *OrgDb {
	var db *OrgDb = new(OrgDb)
	db.ByFile = make(map[string]*common.OrgFile)
	db.ByHashToFile = make(map[string]*common.OrgFile)
	db.ByHash = make(map[string]*org.Section)
	db.ById = make(map[string]*org.Section)
	db.ByCustomId = make(map[string]*org.Section)
	db.NamedTables = make(map[string][]*TableFile)
	db.fileVersion = make(map[string]uint64)
	db.ReloadIndex = 0
	return db
}

func (self *OrgDb) ConvertTargetToOlp(t *common.Target) error {
	file, sec := self.GetFromTarget(t, false)
	if sec != nil {
		t.Type = "file+olp"
		t.Filename = file.Filename
		t.Id = common.BuildOutlinePath(sec, "::")
		return nil
	}
	return fmt.Errorf("failed to find target in database")
}

func (self *OrgDb) FileFromSection(v *org.Section) *common.OrgFile {
	self.dblock.RLock()
	defer self.dblock.RUnlock()
	if f, ok := self.ByHashToFile[v.Hash]; ok {
		return f
	}
	return nil
}

func GetProp(self *org.Section, name ...string) string {
	if self != nil && self.Headline != nil && self.Headline.Properties != nil && len(self.Headline.Properties.Properties) > 0 {
		for _, p := range self.Headline.Properties.Properties {
			k := p[0]
			for _, n := range name {
				if k == n {
					return p[1]
				}
			}
		}
	}
	return ""
}

func (self *OrgDb) RegisterSection(hash string, v *org.Section, d *common.OrgFile) {
	self.dblock.Lock()
	defer self.dblock.Unlock()
	self.ByHash[hash] = v
	self.ByHashToFile[hash] = d
	id := GetProp(v, "ID", "Id", "id")
	if id != "" {
		self.ById[id] = v
	}
	cid := GetProp(v, "CUSTOM_ID", "custom_id", "Custom_Id")
	if cid != "" {
		self.ByCustomId[cid] = v
	}
}

// FindByAnyId is the section a hash, an ID or a CUSTOM_ID names, building the
// index first if nothing has built it yet.
//
// The same lazy-registry trap FindByHash below documents, in its sibling: the
// three maps fill in as queries walk them, so on a server that has not answered
// a query yet they are empty and every id lookup answers "no such heading" -
// which reads like a dead link rather than an empty index. That is every
// request to a freshly started server, and every `-local` run, which is a fresh
// server by definition.
//
// It is what `[[id:...]]` resolves through, so it reaches the id link endpoint,
// the link index, the gantt and mermaid exporters' :AFTER: chains and the
// markdown exporter's cross-file anchors. None of them was wrong about the id;
// there was simply nothing to find it in.
func (self *OrgDb) FindByAnyId(hash string) *org.Section {
	if v := self.findAnyId(hash); v != nil {
		return v
	}
	self.buildHashIndex()
	return self.findAnyId(hash)
}

func (self *OrgDb) findAnyId(hash string) *org.Section {
	self.dblock.RLock()
	defer self.dblock.RUnlock()
	if v, ok := self.ByHash[hash]; ok {
		return v
	}
	if v, ok := self.ById[hash]; ok {
		return v
	}
	if v, ok := self.ByCustomId[hash]; ok {
		return v
	}
	return self.movedTo(hash)
}

// FindByHash is the section a hash names, building the index first if nothing
// has built it yet.
//
// Sections are registered into ByHash lazily - `ScanNode`'s RegisterSection call
// is commented out - so the map fills in as queries walk it. On a server that
// has answered a query that is invisible; on one that has not, every hash
// lookup answers "no heading with that hash", which reads like a stale hash
// rather than an empty index. That is every request to a freshly started
// server, and every request to a `-local` one, which is a fresh server by
// definition: `orgs search … | orgs tag +x -` looked up its first hash against
// an index nobody had built.
//
// Built per file (buildHashIndex): a file is walked again when it has been
// read again, so the walk costs nothing on the second lookup, a save costs one
// file's walk, and nothing goes stale behind a file that changed.
func (self *OrgDb) FindByHash(hash string) *org.Section {
	self.dblock.RLock()
	v, ok := self.ByHash[hash]
	self.dblock.RUnlock()
	if ok {
		return v
	}
	self.buildHashIndex()
	self.dblock.RLock()
	defer self.dblock.RUnlock()
	if v, ok := self.ByHash[hash]; ok {
		return v
	}
	// A hash from before the file was last edited (hashforward.go).
	return self.movedTo(hash)
}

// buildHashIndex walks the files into the hash, id and custom-id registries.
//
// Only the files that need it: a re-read of a file takes that file's sections
// out (forgetSectionsForFile) and leaves every other file's in place, so the
// files to walk are the ones not registered at the version the database holds.
// It used to be gated on ReloadIndex and walk the whole database after any
// save - which a single link to a missing id then paid on every request after
// an edit (50ms over 3000 files, cmd/orgbench).
//
// One case needs the whole walk: an ID or CUSTOM_ID that two files share. The
// maps hold one of them, and forgetting that one leaves the key empty although
// the other file still has it - and the other file has not changed, so it would
// not be walked. So the ids a forget dropped are kept, and if any is still
// missing after the changed files are walked, everything is walked again.
func (self *OrgDb) buildHashIndex() {
	// Nothing read since the last look: the common case, and the one a run
	// of lookups for missing ids hits every time, so it must not look at
	// every file to find that out.
	self.dblock.RLock()
	if self.hashChecked && self.hashCheckedAt == self.ReloadIndex {
		self.dblock.RUnlock()
		return
	}
	at := self.ReloadIndex
	work := self.hashWork(false)
	pending := len(self.idsDropped) > 0
	self.dblock.RUnlock()

	// Walked outside the lock, because RegisterSection takes the write lock
	// for each section it registers.
	self.walkHashWork(work)
	if pending && self.idDroppedForGood() {
		self.dblock.RLock()
		work = self.hashWork(true)
		self.dblock.RUnlock()
		self.walkHashWork(work)
	}

	self.dblock.Lock()
	self.hashChecked, self.hashCheckedAt = true, at
	self.dblock.Unlock()
}

// A file for buildHashIndex to walk, at the version it was taken at.
type hashTodo struct {
	f *common.OrgFile
	v uint64
}

// Under the read lock: the files not registered at their current version, or
// all of them.
func (self *OrgDb) hashWork(all bool) []hashTodo {
	var work []hashTodo
	for name, f := range self.ByFile {
		v := self.fileVersion[name]
		if all || v == 0 || self.hashRegistered[name] != v {
			work = append(work, hashTodo{f, v})
		}
	}
	return work
}

func (self *OrgDb) walkHashWork(work []hashTodo) {
	for _, w := range work {
		if w.f == nil || w.f.Doc == nil || w.f.Doc.Outline.Section == nil {
			continue
		}
		self.registerSections(w.f.Doc.Outline.Section.Children, w.f)
	}
	self.dblock.Lock()
	defer self.dblock.Unlock()
	if self.hashRegistered == nil {
		self.hashRegistered = map[string]uint64{}
	}
	for _, w := range work {
		// A file read again while it was walked is left to the next walk.
		if w.f != nil && w.v != 0 && self.fileVersion[w.f.Filename] == w.v {
			self.hashRegistered[w.f.Filename] = w.v
		}
	}
}

// Whether an id a re-read took out is still missing now the changed files
// are walked - either gone for good or held by a file that has not changed.
// Forgets the dropped ids either way.
func (self *OrgDb) idDroppedForGood() bool {
	self.dblock.Lock()
	defer self.dblock.Unlock()
	missing := false
	for key := range self.idsDropped {
		kind, id, _ := strings.Cut(key, "\x00")
		have := false
		if kind == "ID" {
			_, have = self.ById[id]
		} else {
			_, have = self.ByCustomId[id]
		}
		if !have {
			missing = true
			break
		}
	}
	self.idsDropped = nil
	return missing
}

func (self *OrgDb) registerSections(sections []*org.Section, f *common.OrgFile) {
	for _, v := range sections {
		if v == nil || v.Headline == nil {
			continue
		}
		if v.Hash != "" {
			self.RegisterSection(v.Hash, v, f)
		}
		self.registerSections(v.Children, f)
	}
}

// Returns the next sibling after this node
func (self *OrgDb) NextSibling(hash string) *org.Section {
	v := self.FindByHash(hash)
	self.dblock.RLock()
	defer self.dblock.RUnlock()
	if v != nil {
		if v.Parent != nil {
			have := false
			for _, x := range v.Parent.Children {
				if x == v {
					have = true
				} else if have {
					return x
				}
			}
		}
	}
	return nil
}

func (self *OrgDb) PrevSibling(hash string) *org.Section {
	v := self.FindByHash(hash)
	self.dblock.RLock()
	defer self.dblock.RUnlock()
	var prev *org.Section = nil
	if v != nil {
		if v.Parent != nil {
			for _, x := range v.Parent.Children {
				if x == v {
					return prev
				}
				prev = x
			}
		}
	}
	return nil
}

func (self *OrgDb) LastChild(hash string) *org.Section {
	v := self.FindByHash(hash)
	self.dblock.RLock()
	defer self.dblock.RUnlock()
	if v != nil {
		if v.Children != nil {
			l := len(v.Children)
			if l > 0 {
				return v.Children[l-1]
			}
		}
	}
	return nil
}

func (self *OrgDb) _FindByFile(filename string) *common.OrgFile {
	self.dblock.RLock()
	defer self.dblock.RUnlock()
	if v, ok := self.ByFile[filename]; ok {
		return v
	}
	// A path relative to any org directory, not only the first: with
	// several, `work/plan.org` may be under the second.
	if !filepath.IsAbs(filename) {
		for _, d := range append(append([]string{}, orgDirList()...), common.AbsOrgDirs(orgDirList())...) {
			if v, ok := self.ByFile[filepath.Join(d, filename)]; ok {
				return v
			}
		}
		// The end of a path (`projects/plan.org`, or the label a client
		// showed: `work/projects/plan.org`) before the bare base name, so
		// two plan.org in different directories can be told apart.
		if strings.ContainsAny(filename, `/\`) {
			tail := string(filepath.Separator) + filepath.Clean(filename)
			for _, f := range self.Filenames {
				if strings.HasSuffix(f, tail) {
					return self.ByFile[f]
				}
			}
			if lbl := filepath.ToSlash(filename); lbl != "" {
				for _, f := range self.Filenames {
					if common.OrgDirLabel(orgDirList(), f) == lbl {
						return self.ByFile[f]
					}
				}
			}
		}
	}
	fn := filepath.Base(filename)
	for _, f := range self.Filenames {
		ff := filepath.Base(f)
		if ff == fn {
			return self.ByFile[f]
		}
	}
	return nil
}

func (self *OrgDb) FindByFile(filename string) *common.OrgFile {
	fn := self._FindByFile(filename)
	if fn == nil {
		fn = self._FindByFile(strings.ToLower(filename))
	}
	return fn
}

func GetConfig() *org.Configuration {
	return &org.Configuration{
		AutoLink:            true,
		MaxEmphasisNewLines: 1,
		DefaultSettings: map[string]string{
			"TODO":         Conf().Server.DefaultTodoStates,
			"NEXT":         Conf().Server.DefaultNextStates,
			"EXCLUDE_TAGS": "noexport",
			"OPTIONS":      "toc:t <:t e:t f:t pri:t todo:t tags:t title:t ealb:nil",
		},
		Log:      log.New(os.Stderr, "orgs: ", 0),
		ReadFile: ioutil.ReadFile,
	}
}

func IsOrgFile(filename string) bool {
	return filepath.Ext(filename) == ".org"
}

func IsInGitDir(filename string) bool {
	return strings.Contains(filename, ".git")
}

func (self *OrgDb) ListFilesInDir(dirname string) []string {
	var files []string
	err := filepath.Walk(dirname,
		func(path string, info os.FileInfo, err error) error {
			if err != nil {
				return err
			}
			// We only add files, and we should only add org files as well
			// NOTE: This will need to be configurable eventually.
			if !info.IsDir() && IsOrgFile(path) {
				files = append(files, path)
			}
			return nil
		})
	if err != nil {
		log.Println(err)
	}
	return files
}

func (self *OrgDb) ScanNode(v *org.Section, f *common.OrgFile) {
	//self.RegisterSection(v.Hash, v, f)
	for _, t := range v.Headline.Tags {
		if !contains(self.Tags, t) {
			self.Tags = append(self.Tags, t)
		}
	}
	for _, c := range v.Children {
		self.ScanNode(c, f)
	}
}

// Forget the sections a previous parse of this file left in the registries.
//
// The hash, id and custom-id maps hold `*org.Section` values, and a reload
// builds a whole new tree - so without this they go on pointing at the sections
// of the *old* parse. Those sections still answer, and every one of them
// carries the row it used to be on: a lookup by hash after a file has changed
// hands back a heading that is three lines from where the database says it is.
//
// That is not an abstract risk. It is how an endpoint that writes twice in one
// request - give a heading an id, then append a link to it - wrote the second
// edit into the heading above, because the first edit had moved everything
// below it and nothing had told the registry.
//
// Dropped rather than replaced, because the registries are filled in lazily as
// queries walk them: a miss now rebuilds (see FindByHash), and a hash whose
// heading has genuinely gone should answer with nothing rather than with where
// it used to be. Mirrors CleanupTableRefsForFile, which is here for the same
// reason a reload leaves named tables behind.
//
// Called with the write lock held.
func (self *OrgDb) forgetSectionsForFile(filename string) {
	old, ok := self.ByFile[filename]
	if !ok || old == nil || old.Doc == nil || old.Doc.Outline.Section == nil {
		return
	}
	// Walked out of the *old* file's own tree rather than found by scanning the
	// maps: the maps are keyed by hash and id, and the only thing that reliably
	// says which file a section came from is the tree it was parsed into.
	var forget func(secs []*org.Section)
	forget = func(secs []*org.Section) {
		for _, sec := range secs {
			if sec == nil {
				continue
			}
			if sec.Hash != "" {
				delete(self.ByHash, sec.Hash)
				delete(self.ByHashToFile, sec.Hash)
			}
			if sec.Headline != nil && sec.Headline.Properties != nil {
				for _, p := range sec.Headline.Properties.Properties {
					if len(p) < 2 {
						continue
					}
					switch strings.ToUpper(p[0]) {
					case "ID":
						if cur, ok := self.ById[p[1]]; ok && cur == sec {
							delete(self.ById, p[1])
							self.dropId("ID", p[1])
						}
					case "CUSTOM_ID":
						if cur, ok := self.ByCustomId[p[1]]; ok && cur == sec {
							delete(self.ByCustomId, p[1])
							self.dropId("CUSTOM_ID", p[1])
						}
					}
				}
			}
			forget(sec.Children)
		}
	}
	forget(old.Doc.Outline.Section.Children)
	// This file has to be walked again, since its sections have just gone.
	delete(self.hashRegistered, filename)
}

// Under the write lock: an id forgetSectionsForFile took out, which another
// file may also have (buildHashIndex).
func (self *OrgDb) dropId(kind, id string) {
	if self.idsDropped == nil {
		self.idsDropped = map[string]bool{}
	}
	self.idsDropped[kind+"\x00"+id] = true
}

func (self *OrgDb) CleanupTableRefsForFile(filename string) {
	for k, v := range self.NamedTables {
		didChange := false
		i := 0
		for _, n := range v {
			if n.File.Filename != filename {
				v[i] = n
				i += 1
			} else {
				didChange = true
			}
		}
		if didChange {
			for j := i; j < len(v); j++ {
				v[j] = nil
			}
			v = v[:i]
			self.NamedTables[k] = v
		}
	}
}

func (self *OrgDb) ScanFile(f *common.OrgFile) {
	// Remove old named entries from the list
	self.CleanupTableRefsForFile(f.Filename)
	for _, v := range f.Doc.Outline.Children {
		self.ScanNode(v, f)
	}
	for name, node := range f.Doc.NamedNodes {
		if ntbl, ok := node.(*org.Table); ok {
			if tbl, ok := self.NamedTables[name]; ok {
				self.NamedTables[name] = append(tbl, &TableFile{Table: ntbl, File: f})

			} else {
				self.NamedTables[name] = []*TableFile{&TableFile{Table: ntbl, File: f}}
			}
		}
	}
}

func (self *OrgDb) GetNamedTable(name string, filename string) *TableFile {
	if list, ok := self.NamedTables[name]; ok {
		if len(list) <= 0 {
			return nil
		}
		// For first match in file first
		for _, v := range list {
			if filename == v.File.Filename {
				return v
			}
		}
		// Then return a table outside of this file if not present
		return list[0]
	}
	return nil
}

// Returns the list of named tables
func (self *OrgDb) GetNamedTables(name string) []*TableFile {
	if list, ok := self.NamedTables[name]; ok {
		if len(list) <= 0 {
			return nil
		}
		return list
	}
	return nil
}

func (self *OrgDb) GetTableNames() map[string][]*TableFile {
	return self.NamedTables
}

func (self *OrgDb) GetAllTags() []string {
	return self.Tags
}

func (self *OrgDb) LoadFile(filename string, allowOutsideFiles ...bool) {
	defer func() {
		if err := recover(); err != nil {
			log.Println("PANIC PARSING ORG FILE:", filename, err)
			noteLoadError(filename, fmt.Sprintf("the parser panicked: %v", err))
		}
	}()
	doChecks := true
	if len(allowOutsideFiles) > 0 && allowOutsideFiles[0] {
		doChecks = false
	}
	// We expressely forbid trying to load anything that is not an org file.
	// That may bite us in the but later. We also DO NOT want to parse things
	// in our ignore directory, the notification system is indescriminate at the moment.
	if doChecks && (!IsOrgFile(filename) || IsInGitDir(filename)) {
		return
	}
	Conf().Out.Infof("LOAD FILE: %s\n", filename)
	if r, err := os.Open(filename); err == nil {
		var mod time.Time
		if st, serr := r.Stat(); serr == nil {
			mod = st.ModTime()
		}
		d := GetConfig().Parse(r, filename)
		r.Close()
		repairTableNames(d) // tablekeywords.go: #+NAME: above a #+PLOT: line
		ofile := new(common.OrgFile)
		ofile.Filename = filename
		ofile.Doc = d
		self.dblock.Lock()
		self.noteMovedHashes(self.ByFile[filename], ofile)
		// Anything the previous parse of this file left in the registries is
		// about to be wrong - a section carrying the row it used to be on.
		self.forgetSectionsForFile(filename)
		self.ByFile[filename] = ofile
		// Unique append to our filenames list.
		// NOTE: Reload, it's important to try to maintain the ordering of this list
		//       as it can impact the ordering of todos on requery
		have := false
		for _, f := range self.Filenames {
			if f == filename {
				have = true
				break
			}
		}
		if !have {
			self.Filenames = append(self.Filenames, filename)
		}
		self.ScanFile(ofile)
		// We increment this with each reload to tell if the DB is dirty or not.
		self.ReloadIndex += 1
		noteFileChange(self.ReloadIndex, filename) // GET /changes (mobile.go)
		if self.fileVersion == nil {
			self.fileVersion = map[string]uint64{}
		}
		self.fileVersion[filename] += 1
		if self.loadedMod == nil {
			self.loadedMod = map[string]time.Time{}
		}
		self.loadedMod[filename] = mod
		self.dblock.Unlock()
		noteLoadError(filename, "")
		// Anybody watching /events hears about it here, which is the one place
		// every re-read of a file goes through - a watcher event, a write from
		// a handler, or a file appearing in a watched directory.
		PublishReload(filename)
		// Keywords compared with the last reading: statechange events, for
		// hooks and the stream (hooks.go). The first reading is the baseline.
		noteStates(ofile)
		// A save of a file that asks to be tangled on save (#+auto_tangle: t).
		// Not the first load: a server starting up is not somebody saving.
		if have {
			autoTangleAfterLoad(ofile)
			autoTocAfterLoad(ofile) // tocserve.go: tables of contents (features.toc)
			autoLocalImagesAfterLoad(ofile) // localimages.go: web pictures on save (features.localImages)
		}
	} else if os.IsNotExist(err) {
		// Deleted, or the old name of a rename: the watcher reports both by
		// the name that is gone. Forget it - it used to stay in /files, and
		// in every query, until the server restarted.
		self.UnloadFile(filename)
		noteLoadError(filename, "")
	} else {
		fmt.Fprintln(os.Stderr, "could not read", filename+":", err)
		noteLoadError(filename, err.Error())
	}
}

// Forget a file the database holds: its sections, its named tables, its place
// in the file list and its version. Everything keyed per file (FileParts)
// drops it on its next pass, because it is no longer in GetFiles.
func (self *OrgDb) UnloadFile(filename string) {
	forgetStates(filename)
	self.dblock.Lock()
	if _, ok := self.ByFile[filename]; !ok {
		self.dblock.Unlock()
		return
	}
	self.forgetSectionsForFile(filename)
	self.CleanupTableRefsForFile(filename)
	delete(self.ByFile, filename)
	for i, f := range self.Filenames {
		if f == filename {
			self.Filenames = append(append([]string(nil), self.Filenames[:i]...), self.Filenames[i+1:]...)
			break
		}
	}
	delete(self.fileVersion, filename)
	self.ReloadIndex += 1
	noteFileChange(self.ReloadIndex, filename)
	self.dblock.Unlock()
	Conf().Out.Infof("UNLOAD FILE: %s\n", filename)
	PublishReload(filename)
}

func (self *OrgDb) Close() {
	self.watcher.Close()
}

func (self *OrgDb) Watch() {
	var err error
	self.watcher, err = rfsnotify.NewWatcher()
	if err != nil {
		log.Fatal("NewWatcher failed: ", err)
	}

	self.watcherdone = make(chan bool)
	go func() {
		defer close(self.watcherdone)

		for {
			select {
			case event, ok := <-self.watcher.Events:
				if !ok {
					return
				}
				//log.Printf("EVENT %s %s\n", event.Name, event.Op)
				if isCanvasFile(event.Name) {
					canvasChanged(event.Name) // canvas.go: a board changed (features.canvas)
					continue
				}
				// A folder that has gone may be reported only by its own
				// name: forget every file that was under it.
				if _, err := os.Stat(event.Name); os.IsNotExist(err) && !IsOrgFile(event.Name) {
					prefix := strings.TrimRight(event.Name, string(os.PathSeparator)) + string(os.PathSeparator)
					for _, f := range self.GetFiles() {
						if strings.HasPrefix(f, prefix) {
							self.UnloadFile(f)
						}
					}
					continue
				}
				self.LoadFile(event.Name)
			case err, ok := <-self.watcher.Errors:
				if !ok {
					return
				}
				log.Println("!!!!!!!!!!!!!!! error:", err)
			}
		}

	}()

	var dirs []string = Conf().Server.OrgDirs
	for _, dir := range dirs {
		fmt.Fprintf(os.Stderr, "WATCHING: %s\n", dir)
		err = self.watcher.AddRecursive(dir)
		if err != nil {
			if Conf().Server.CanFailWatch {
				log.Println("Watcher add failed:", err)
				noteWatchError(dir, err)
			} else {
				log.Fatal("Watcher add failed:", err)
			}
		}
	}
}

func (self *OrgDb) RebuildDb() {
	var dirs []string = Conf().Server.OrgDirs
	for _, dir := range dirs {
		files := self.ListFilesInDir(dir)
		for _, file := range files {
			// fmt.Fprintln(os.Stderr, "Loading: ", file)
			self.LoadFile(file)
		}
	}
}

// What version of one file the database is holding, and of all of them.
//
// A per-file cache asks the first and rebuilds only what has moved; the second
// is how it notices a file appearing or going away, which no per-file counter
// can say on its own.
func (self *OrgDb) FileVersion(filename string) uint64 {
	self.dblock.RLock()
	defer self.dblock.RUnlock()
	return self.fileVersion[filename]
}

func (self *OrgDb) FileVersions() (map[string]uint64, uint64) {
	self.dblock.RLock()
	defer self.dblock.RUnlock()
	out := make(map[string]uint64, len(self.fileVersion))
	for k, v := range self.fileVersion {
		out[k] = v
	}
	return out, self.ReloadIndex
}

func (self *OrgDb) GetFiles() []string {
	var filenames []string
	self.dblock.RLock()
	filenames = self.Filenames
	self.dblock.RUnlock()
	return filenames
}

// AVOID: Deprecated avoid using this externally use FindByFile instead
func (self *OrgDb) GetFile(filename string) *common.OrgFile {
	var file *common.OrgFile
	self.dblock.RLock()
	file = self.ByFile[filename]
	self.dblock.RUnlock()
	// Try to append the search path
	// to the file provided to find it!
	if file == nil {
		var dirs []string = Conf().Server.OrgDirs
		for _, dir := range dirs {
			fname := filepath.Join(dir, filename)
			self.dblock.RLock()
			file = self.ByFile[fname]
			self.dblock.RUnlock()
			if file != nil {
				break
			}
		}
	}
	return file
}

// TARGETTING APIs
/*
type Target struct {
	Filename string
	Id       string
	Line     int
	// File+ types use file and id fields except for line
	// id, customid and hash all just use the id field
	Type string // file+headline, id, customid, hash, file+line
}
*/
// TARGET TYPES
// file              "path/to/file"                               - Text will be placed at the beginning or end of that file.
// id                "id of existing org entry"                   - Filing as child of this entry, or in the body of the entry.
// customid          "customid of existing org entry"             - Filing as child of this entry, or in the body of the entry.
// file+headline     "filename" "node headline"                   - Fast configuration if the target heading is unique in the file.
// file+olp          "filename" "Level 1 heading" "Level 2" ...   - For non-unique headings, the full path is safer.
// file+regexp       "filename" "regexp to find location"         - Use a regular expression to position point.
// file+olp+datetree "filename" [ "Level 1 heading" ...]          - This target83 creates a heading in a date tree84 for today’s date. If the optional outline path is given, the tree will be built under the node it is pointing to, instead of at top level. Check out the :time-prompt and :tree-type properties below for additional options.
// clock                                                          - insert at position of active clock
// hash              dynamically assigned hash                    - during a run of the server nodes are dynamically assigned a hash
//                                                                  use the current dynamic hash to id the node
type EvalFunc func(n *org.Section) bool

func (self *OrgDb) EvalForNodes(nodes []*org.Section, eval EvalFunc) *org.Section {
	for _, n := range nodes {
		if eval(n) {
			return n
		}
		if x := self.EvalForNodes(n.Children, eval); x != nil {
			return x
		}
	}
	return nil
}
func FindChildByName(cur []*org.Section, name string) *org.Section {
	for _, c := range cur {
		title := common.GetSectionTitle(c)
		if title == name {
			return c
		}
	}
	return nil
}

// Create a DateTree path from the current time.
func DateTreeGenerate(curTime *time.Time) (*time.Time, []string) {
	var tree []string
	if curTime == nil {
		ct := time.Now()
		curTime = &ct
	}
	// Todo make this formatting configurable for those that want it
	year := curTime.Format(Conf().DateTreeYearFormat)
	tree = append(tree, year)
	month := curTime.Format(Conf().DateTreeMonthFormat)
	tree = append(tree, month)
	day := curTime.Format(Conf().DateTreeDayFormat)
	tree = append(tree, day)
	return curTime, tree
}

func FindInsertYear(cur []*org.Section, tm *time.Time) int {
	//for i, c := range cur {
	//}
	return -1
}

func (self *OrgDb) GetFilepath(file string) string {
	if filepath.IsAbs(file) {
		return file
	}
	// Relative to an org directory: the first one that has it, else the
	// first one (where a new file would go). Joined to the directory as
	// configured, so the path is spelt as the database's keys are.
	dirs := orgDirList()
	for _, d := range dirs {
		cand := filepath.Join(d, file)
		if _, err := os.Stat(cand); err == nil {
			return cand
		}
	}
	if len(dirs) == 0 {
		return file
	}
	return filepath.Join(dirs[0], file)
}

// Read again every file that has changed on disk since it was last read. The
// file watcher gets there too, but in its own time: a handler that wrote a file
// and answered, and a client asking about the file straight after, raced it -
// an archive straight after a refile looked the heading up in the file as it
// was before the refile. Run after every request that writes (rest.go).
func (self *OrgDb) ReloadChanged() {
	self.dblock.Lock()
	known := make(map[string]time.Time, len(self.ByFile))
	for f := range self.ByFile {
		known[f] = self.loadedMod[f]
	}
	self.dblock.Unlock()
	for f, was := range known {
		st, err := os.Stat(f)
		if err == nil && !st.ModTime().Equal(was) {
			self.LoadFile(f, true)
		} else if os.IsNotExist(err) {
			// Deleted behind our back: an archive into it would write into a
			// file that is not there any more.
			self.UnloadFile(f)
		}
	}
}

// ReloadIfChanged re-reads one file only when the disk has a different
// version from the one loaded. A reload is announced (PublishReload) and bumps
// ReloadIndex, so a reader that reloads unconditionally - an export, say -
// makes every client that redraws on reload ask for it again.
func (self *OrgDb) ReloadIfChanged(fname string) {
	self.dblock.RLock()
	was, ok := self.loadedMod[fname]
	self.dblock.RUnlock()
	if st, err := os.Stat(fname); !ok || err != nil || !st.ModTime().Equal(was) {
		self.LoadFile(fname, true)
	}
}

func (self *OrgDb) ReloadFile(fname string) *common.OrgFile {
	self.LoadFile(fname, true)
	file := self.FindByFile(fname)
	return file
}

func (self *OrgDb) CreateOrgFile(fname string, title string) *common.OrgFile {
	return self.CreateOrgFileFromTemplate(fname, title, "")
}

func (self *OrgDb) CreateOrgFileFromTemplate(fname string, title string, templateName string, answers ...map[string]string) *common.OrgFile {
	if _, err := os.Stat(fname); err != nil {
		if strings.TrimSpace(title) == "" {
			title = titleFromFilename(fname)
		}
		template := templateName
		if template == "" {
			template = Conf().NewFileTemplate
		}
		var given map[string]string
		if len(answers) > 0 {
			given = answers[0]
		}
		data, err := Conf().PlugManager.Tempo.RenderTemplateErr(template, newFileContext(fname, title, given, false))
		if err != nil {
			// The complaint used to be written as the file's first line.
			fmt.Fprintf(os.Stderr, "new file %s: template %q: %v; starting it with a title only\n", fname, template, err)
			data = "#+TITLE: " + title + "\n"
		}
		fmt.Fprintf(os.Stderr, "WRITING ORG FILE %s\n", fname)
		// A capture filename may name a folder that is not there yet
		// (tmp/{{shortuid}}.org).
		os.MkdirAll(filepath.Dir(fname), 0755)
		ioutil.WriteFile(fname, []byte(data), fs.ModePerm)
		return self.ReloadFile(fname)
	} else {
		fmt.Fprintf(os.Stderr, "RELOAD ATTEMPT: %s\n", fname)
		return self.ReloadFile(fname)
	}
}

// What a new file's template is given beyond the standard context ({{author}},
// the clock and the rest). The template editor's preview renders with the same.
//
// ask("Client") is answered from answers, the boxes the New File dialog showed
// for the template's questions; an unanswered one is its default, or nothing.
// A preview writes an unanswered question with no default as ‹Client›, so the
// author sees where the answer will go.
func newFileContext(fname, title string, answers map[string]string, preview bool) map[string]interface{} {
	ask := func(name string, dflt ...string) *pongo2.Value {
		if v, ok := answers[name]; ok && strings.TrimSpace(v) != "" {
			return pongo2.AsSafeValue(v)
		}
		if len(dflt) > 0 && dflt[0] != "" {
			return pongo2.AsSafeValue(dflt[0])
		}
		if preview {
			return pongo2.AsSafeValue("‹" + name + "›")
		}
		return pongo2.AsSafeValue("")
	}
	daypage := ""
	if Conf().Server != nil && len(Conf().Server.OrgDirs) > 0 {
		if dp, _ := getDayPageFilename(time.Now()); dp != "" {
			if abs, err := filepath.Abs(dp); err == nil {
				if rel, err := filepath.Rel(filepath.Dir(fname), abs); err == nil {
					daypage = filepath.ToSlash(rel)
				}
			}
		}
	}
	return map[string]interface{}{
		"day_page_title": title,
		"title":          title,
		"filename":       fname,
		"basename":       strings.TrimSuffix(filepath.Base(fname), filepath.Ext(fname)),
		"folder":         filepath.Base(filepath.Dir(fname)),
		"daypage":        daypage,
		"ask":            ask,
	}
}

// A file's title from its name - snippets.org is "Snippets", q3_plan-notes.org
// "Q3 plan notes" - for a file made with no title, rather than an empty
// #+TITLE: nobody comes back to fill in. Most of the paths that make a file
// (a capture target, a refile target, a date tree) have no title to give.
func titleFromFilename(fname string) string {
	base := strings.TrimSuffix(filepath.Base(fname), filepath.Ext(fname))
	title := strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(base, "_", " "), "-", " "))
	if title == "" {
		return ""
	}
	return strings.ToUpper(title[:1]) + title[1:]
}

func (self *OrgDb) FindNodeByHeadline(file *common.OrgFile, target *common.Target) *org.Section {
	node := self.EvalForNodes(file.Doc.Outline.Children, func(n *org.Section) bool {
		var title string = common.GetSectionTitle(n)
		// Hard level requirement in search
		if target.Lvl > 0 {
			return title == target.Id && target.Lvl == n.Headline.Lvl
		}
		return title == target.Id
	})
	return node
}

func (self *OrgDb) AppendNodeToFile(file *common.OrgFile, target *common.Target) (*common.OrgFile, *org.Section) {
	sec := new(org.Section)
	sec.Children = []*org.Section{}
	row := 0
	lvl := 1
	title := target.Id
	p := org.Pos{Row: row, Col: 0}
	ep := org.Pos{Row: row, Col: p.Col + len(title)}
	txt := org.Text{Pos: p, EndPos: ep, Content: title}
	h := org.Headline{}
	sec.Headline = &h
	sec.Headline.Title = []org.Node{txt}
	sec.Headline.Lvl = lvl

	tHash := sha1.New()
	tHash.Write([]byte(title))
	sec.Hash = b64.StdEncoding.EncodeToString(tHash.Sum(nil))
	res := common.ResultMsg{}
	InsertSection(file, sec, file.Doc.Outline.Section, &res)
	file = self.ReloadFile(file.Filename)
	node := self.FindNodeByHeadline(file, target)
	return file, node
}

// Find an olp path, if allowed to create recursively add nodes and reload file to make full olp path
func (self *OrgDb) FindByOlp(target *common.Target, allowCreate bool) (*common.OrgFile, *org.Section) {
	file := self.FindByFile(target.Filename)
	if file == nil && allowCreate {
		fname := self.GetFilepath(target.Filename)
		file = self.CreateOrgFile(fname, "")
	}
	if file == nil {
		return nil, nil
	}
	olp := strings.Split(target.Id, "::")
	if len(olp) == 0 {
		return file, file.Doc.Outline.Section
	}
	cur := file.Doc.Outline.Children
	var parent *org.Section
	var sec *org.Section = nil
	for _, name := range olp {
		sec = FindChildByName(cur, name)
		if sec == nil {
			if allowCreate {
				self.AppendNodeAtNode(file, target, parent, name)
				// Start over, the file got rewritten!
				return self.FindByOlp(target, allowCreate)
			} else {
				return nil, nil
			}
		} else {
			cur = sec.Children
			parent = sec
		}
	}
	return file, sec
}

func (self *OrgDb) AppendNodeAtNode(file *common.OrgFile, target *common.Target, parent *org.Section, name string) bool {
	sec := new(org.Section)
	sec.Children = []*org.Section{}
	row := 0
	lvl := 1
	if parent != nil {
		lvl = parent.Headline.Lvl + 1
	}
	title := name
	p := org.Pos{Row: row, Col: 0}
	ep := org.Pos{Row: row, Col: p.Col + len(title)}
	txt := org.Text{Pos: p, EndPos: ep, Content: title}
	h := org.Headline{}
	sec.Headline = &h
	sec.Headline.Title = []org.Node{txt}
	sec.Headline.Lvl = lvl

	tHash := sha1.New()
	tHash.Write([]byte(title))
	sec.Hash = b64.StdEncoding.EncodeToString(tHash.Sum(nil))
	res := common.ResultMsg{}
	InsertSection(file, sec, parent, &res)
	self.ReloadFile(file.Filename)

	return res.Ok
}

func (self *OrgDb) FindDateTree(target *common.Target, tree []string, parent *org.Section, allowCreate bool) (*common.OrgFile, *org.Section) {
	file := self.FindByFile(target.Filename)
	if file == nil && allowCreate {
		fname := self.GetFilepath(target.Filename)
		file = self.CreateOrgFile(fname, "")
	}
	cur := parent.Children
	sec := parent
	prv := parent
	for _, name := range tree {
		prv = sec
		sec = FindChildByName(cur, name)
		if sec == nil {
			if allowCreate {
				self.AppendNodeAtNode(file, target, prv, name)
				// Start over, the file got rewritten!
				return self.GetFromTarget(target, allowCreate)
			}
			return nil, nil
		} else {
			cur = sec.Children
		}
	}
	return file, sec
}

func (self *OrgDb) GetOrCreateFile(target *common.Target, allowCreate bool) *common.OrgFile {
	file := self.FindByFile(target.Filename)
	if file == nil && allowCreate {
		fname := self.GetFilepath(target.Filename)
		file = self.CreateOrgFile(fname, "")
	}
	return file
}

func DiffRows(a, b org.Pos) int {
	return b.Row - a.Row
}

func GetSubObject(cur org.Node, row int, typeId org.NodeType) org.Node {

	for _, c := range cur.GetChildren() {
		if row < c.GetPos().Row {
			return nil
		}
		if row >= c.GetPos().Row && row <= c.GetEnd().Row {
			if c.GetType() == typeId {
				return c
			}
		} else if typeId == org.TableNode && c.GetType() == typeId && row >= c.GetEnd().Row {
			if tbl, ok := c.(*org.Table); ok && tbl.Formulas != nil && len(tbl.Formulas.Keywords) > 0 {
				for _, frml := range tbl.Formulas.Keywords {
					if row >= frml.GetPos().Row && row <= frml.GetEnd().Row {
						return c
					}
				}
			}
		}

	}
	return nil
}

func (self *OrgDb) GetFromPreciseTarget(target *common.PreciseTarget, typeId org.NodeType) (*common.OrgFile, *org.Section, org.Node) {
	ofile, sec := self.GetFromTarget(&target.Target, false)
	var node org.Node = nil
	if sec != nil {
		if target.Row > sec.Headline.GetEnd().Row {
			return nil, nil, nil
		}
		node = sec.Headline
		for _, c := range sec.Headline.Children {
			if target.Row < c.GetPos().Row {
				return ofile, sec, node
			} else if target.Row >= c.GetPos().Row && target.Row <= c.GetEnd().Row {
				if c.GetType() == typeId {
					return ofile, sec, c
				}
				node = GetSubObject(c, target.Row, typeId)
				if node != nil {
					return ofile, sec, node
				}
				// Include formulas in tables
			} else if typeId == org.TableNode && c.GetType() == typeId && target.Row >= c.GetEnd().Row {
				if tbl, ok := c.(*org.Table); ok && tbl.Formulas != nil && len(tbl.Formulas.Keywords) > 0 {
					for _, frml := range tbl.Formulas.Keywords {
						if target.Row >= frml.GetPos().Row && target.Row <= frml.GetEnd().Row {
							return ofile, sec, c
						}
					}
				}
			}
		}
	}
	return nil, nil, nil
}

func (self *OrgDb) GetFromTarget(target *common.Target, allowCreate bool) (*common.OrgFile, *org.Section) {
	switch target.Type {
	case "file":
		file := self.GetOrCreateFile(target, allowCreate)
		if file == nil {
			return nil, nil
		}
		sec := file.Doc.Outline.Section
		if sec != nil && sec.Headline == nil {
			sec.Headline = &org.Headline{}
			if file.Doc.Outline.Children != nil && len(file.Doc.Outline.Children) > 0 {
				sec.Headline.EndPos = file.Doc.Outline.Children[len(file.Doc.Outline.Children)-1].Headline.EndPos
				sec.Headline.Pos = file.Doc.Outline.Children[len(file.Doc.Outline.Children)-1].Headline.Pos
			}
		}
		return file, file.Doc.Outline.Section
	case "hash":
		// FindByHash rather than the raw map: the registry fills lazily and is
		// dropped for a file when it is written, so straight after a write
		// (clocking out puts a CLOCK line in) the map misses a heading that is
		// there - and clocking back in failed with "could not convert target".
		if f := self.FindByHash(target.Id); f != nil {
			return self.FileFromSection(f), f
		}
		return nil, nil
	case "id":
		if f, ok := self.ById[target.Id]; ok {
			return self.FileFromSection(f), f
		}
		return nil, nil
	case "customid":
		if f, ok := self.ByCustomId[target.Id]; ok {
			return self.FileFromSection(f), f
		}
		return nil, nil
	case "file+olp":
		return self.FindByOlp(target, allowCreate)
	case "file+olp+datetree":
		file, sec := self.FindByOlp(target, allowCreate)
		if sec != nil {
			// Now do the datetree!
			_, dt := DateTreeGenerate(nil)
			return self.FindDateTree(target, dt, sec, allowCreate)
		}
		return file, sec
	case "file+datetree":
		_, dt := DateTreeGenerate(nil)
		file := self.GetOrCreateFile(target, allowCreate)
		if file == nil {
			return nil, nil
		}
		sec := file.Doc.Outline.Section
		return self.FindDateTree(target, dt, sec, allowCreate)
	case "file+headline":
		file := self.FindByFile(target.Filename)
		if file == nil && allowCreate {
			fname := self.GetFilepath(target.Filename)
			file = self.CreateOrgFile(fname, "")
		}
		if file != nil {
			node := self.FindNodeByHeadline(file, target)
			if node == nil && allowCreate {
				file, node = self.AppendNodeToFile(file, target)
			}
			return file, node
		}
		return nil, nil
	case "file+regexp":
		file := self.FindByFile(target.Filename)
		if file == nil && allowCreate {
			fname := self.GetFilepath(target.Filename)
			file = self.CreateOrgFile(fname, "")
		}
		re, err := regexp.Compile(target.Id)
		if err != nil {
			return nil, nil
		}
		node := self.EvalForNodes(file.Doc.Outline.Children, func(n *org.Section) bool {
			var title string = common.GetSectionTitle(n)
			if re.MatchString(title) {
				return true
			}
			for _, s := range n.Headline.Children {
				if re.MatchString(s.String()) {
					return true
				}
			}
			return false
		})
		return file, node
	}
	return nil, nil
}

var odb *OrgDb = nil

func GetDb() *OrgDb {
	if odb == nil {
		odb = NewOrgDb()
		odb.RebuildDb()
	}
	return odb
}
