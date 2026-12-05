package orgs

import (
	"fmt"
	"os"
	"sort"
	"testing"
)

// The link index keeps each file's resolved links and uses them again while
// what they were resolved against is unchanged. Each step here changes one of
// those things - a heading renamed where a link lands, an id moving between
// files, a file appearing that a link named before it existed - and the index
// must then be the one a build from nothing gives.
func TestResolvedLinksFollowWhatTheyDependOn(t *testing.T) {
	paths := loadOrg(t, map[string]string{
		"a.org": "* Links\n[[id:b1][by id]] [[file:b.org::*Beta][by title]] [[file:c.org][later]] [[id:nowhere][gone]] [[Beta]]\n",
		"b.org": "* Beta\n:PROPERTIES:\n:ID: b1\n:END:\n",
		"d.org": "* Delta\n",
		"e.org": "* Elsewhere\n",
	})
	edit := func(name, text string) {
		t.Helper()
		if err := os.WriteFile(paths[name], []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		GetDb().LoadFile(paths[name], true)
	}
	same := func(step string) map[string]string {
		t.Helper()
		got := linkRows(getLinkIndex())
		linkCacheLock.Lock()
		linkResolved.parts = map[string]*resolvedPart{}
		linkCache = nil
		linkCacheLock.Unlock()
		want := linkRows(getLinkIndex())
		if fmt.Sprint(got) != fmt.Sprint(want) {
			t.Fatalf("%s: kept index differs from a fresh one\n got: %v\nwant: %v", step, got, want)
		}
		to := map[string]string{}
		for _, l := range getLinkIndex().links {
			to[l.Raw] = fmt.Sprintf("%s|%s|%v", l.To.Filename, l.To.Headline, l.Broken)
		}
		return to
	}
	at := func(to map[string]string, raw, file, title string, broken bool) {
		t.Helper()
		want := fmt.Sprintf("%s|%s|%v", file, title, broken)
		if to[raw] != want {
			t.Errorf("%s -> %s, want %s", raw, to[raw], want)
		}
	}

	to := same("loaded")
	at(to, "id:b1", paths["b.org"], "Beta", false)
	at(to, "file:c.org", "", "", true)

	// An unrelated file saved: a.org's links are used as they were.
	before := linkResolved.parts[paths["a.org"]]
	edit("e.org", "* Elsewhere again\n")
	getLinkIndex()
	if linkResolved.parts[paths["a.org"]] != before {
		t.Errorf("a.org was resolved again after a file it does not link to changed")
	}
	same("unrelated edit")

	// The heading a link lands on is renamed.
	edit("b.org", "* Gamma\n:PROPERTIES:\n:ID: b1\n:END:\n")
	to = same("renamed")
	at(to, "id:b1", paths["b.org"], "Gamma", false)
	at(to, "file:b.org::*Beta", paths["b.org"], "", true)

	// The id moves to another file.
	edit("b.org", "* Gamma\n")
	edit("d.org", "* Delta\n:PROPERTIES:\n:ID: b1\n:END:\n")
	to = same("id moved")
	at(to, "id:b1", paths["d.org"], "Delta", false)

	// A file a link named before it existed.
	cp := paths["a.org"][:len(paths["a.org"])-len("a.org")] + "c.org"
	if err := os.WriteFile(cp, []byte("* See\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	GetDb().LoadFile(cp, true)
	to = same("file appeared")
	at(to, "file:c.org", cp, "", false)
}

// The index's links as sortable strings: everything a reader sees of them.
func linkRows(idx *linkIndex) []string {
	var out []string
	for _, l := range idx.links {
		out = append(out, fmt.Sprintf("%s %q from=%v to=%v kind=%s broken=%v", l.Raw, l.Desc, l.From, l.To, l.Kind, l.Broken))
	}
	sort.Strings(out)
	return out
}
