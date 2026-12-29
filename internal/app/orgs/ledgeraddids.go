package orgs

// The ids of /ledger/add requests already written, so a retry writes
// nothing twice. Kept beside the other caches (not in the org files), 30
// days or 5000 ids; called under ledgerWriteMu.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

type ledgerAddIdEntry struct {
	At     time.Time
	Answer map[string]interface{}
}

type ledgerAddIdStore struct {
	mu     sync.Mutex
	loaded bool
	ids    map[string]ledgerAddIdEntry
}

var ledgerAddIds = &ledgerAddIdStore{}

// ledgerAddIdsFile is where they are kept ("" keeps them in memory only).
var ledgerAddIdsFile = func() string {
	d, err := os.UserCacheDir()
	if err != nil {
		return ""
	}
	return filepath.Join(d, "orgs", "ledger-add-ids.json")
}

const ledgerAddIdKeep = 30 * 24 * time.Hour

func (s *ledgerAddIdStore) load() {
	if s.loaded {
		return
	}
	s.loaded = true
	s.ids = map[string]ledgerAddIdEntry{}
	if f := ledgerAddIdsFile(); f != "" {
		if b, err := os.ReadFile(f); err == nil {
			json.Unmarshal(b, &s.ids)
		}
	}
}

func (s *ledgerAddIdStore) get(id string) (map[string]interface{}, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.load()
	e, ok := s.ids[id]
	if !ok || time.Since(e.At) > ledgerAddIdKeep {
		return nil, false
	}
	out := map[string]interface{}{}
	for k, v := range e.Answer {
		out[k] = v
	}
	return out, true
}

func (s *ledgerAddIdStore) put(id string, answer map[string]interface{}) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.load()
	// Round trip through json, so what is answered later is what a
	// client would have read the first time.
	var copy map[string]interface{}
	if b, err := json.Marshal(answer); err == nil {
		json.Unmarshal(b, &copy)
	}
	s.ids[id] = ledgerAddIdEntry{At: time.Now(), Answer: copy}
	keys := []string{}
	for k, e := range s.ids {
		if time.Since(e.At) > ledgerAddIdKeep {
			delete(s.ids, k)
		} else {
			keys = append(keys, k)
		}
	}
	if len(keys) > 5000 {
		sort.Slice(keys, func(a, b int) bool { return s.ids[keys[a]].At.Before(s.ids[keys[b]].At) })
		for _, k := range keys[:len(keys)-5000] {
			delete(s.ids, k)
		}
	}
	f := ledgerAddIdsFile()
	if f == "" {
		return
	}
	b, err := json.Marshal(s.ids)
	if err != nil {
		return
	}
	os.MkdirAll(filepath.Dir(f), 0o700)
	tmp := f + ".tmp"
	if os.WriteFile(tmp, b, 0o600) == nil {
		os.Rename(tmp, f)
	}
}
