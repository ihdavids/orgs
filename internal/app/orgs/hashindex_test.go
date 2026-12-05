package orgs

import (
	"os"
	"testing"
)

// The hash and id registries are walked again only for files read again
// since. A heading added by a save is found, one removed is not, and an id two
// files share is still found after the file the registry held it for drops it
// - that file changed, the other did not, so only the whole walk finds it.
func TestHashIndexFollowsSaves(t *testing.T) {
	paths := loadOrg(t, map[string]string{
		"x.org": "* Ex\n:PROPERTIES:\n:ID: dup\n:END:\n* Solo\n:PROPERTIES:\n:ID: solo\n:END:\n",
		"y.org": "* Why\n:PROPERTIES:\n:ID: dup\n:END:\n",
	})
	db := GetDb()
	edit := func(name, text string) {
		t.Helper()
		if err := os.WriteFile(paths[name], []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		db.LoadFile(paths[name], true)
	}
	title := func(id string) string {
		if sec := db.FindByAnyId(id); sec != nil {
			return sectionTitle(sec)
		}
		return ""
	}

	if title("solo") != "Solo" {
		t.Fatalf("solo: %q", title("solo"))
	}
	holder := title("dup")
	if holder != "Ex" && holder != "Why" {
		t.Fatalf("dup: %q", holder)
	}

	// A heading added in a save is found by its id.
	edit("y.org", "* Why\n:PROPERTIES:\n:ID: dup\n:END:\n* New\n:PROPERTIES:\n:ID: fresh\n:END:\n")
	if title("fresh") != "New" {
		t.Errorf("fresh: %q", title("fresh"))
	}

	// The file holding dup drops it; the other still has it.
	if title("dup") == "Ex" {
		edit("x.org", "* Ex\n* Solo\n:PROPERTIES:\n:ID: solo\n:END:\n")
		if got := title("dup"); got != "Why" {
			t.Errorf("dup after x.org dropped it: %q, want Why", got)
		}
	} else {
		edit("y.org", "* Why\n* New\n:PROPERTIES:\n:ID: fresh\n:END:\n")
		if got := title("dup"); got != "Ex" {
			t.Errorf("dup after y.org dropped it: %q, want Ex", got)
		}
	}

	// A heading that has gone is not found.
	edit("x.org", "* Ex\n")
	if got := title("solo"); got != "" {
		t.Errorf("solo after it was deleted: %q", got)
	}
}
