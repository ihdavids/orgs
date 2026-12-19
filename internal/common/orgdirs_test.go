package common

import (
	"os"
	"path/filepath"
	"testing"
)

func TestOrgDirs(t *testing.T) {
	base := t.TempDir()
	a := filepath.Join(base, "home", "notes")
	b := filepath.Join(base, "work", "notes")
	c := filepath.Join(base, "projects")
	nested := filepath.Join(a, "deep")
	for _, d := range []string{a, b, c, nested, filepath.Join(b, "img")} {
		os.MkdirAll(d, 0755)
	}
	dirs := []string{a, b, c}

	if got := OrgDirIndex(dirs, filepath.Join(b, "x.org")); got != 1 {
		t.Errorf("index of a file in the second dir = %d", got)
	}
	if got := OrgDirIndex(dirs, filepath.Join(base, "elsewhere.org")); got != -1 {
		t.Errorf("index of a file in none = %d", got)
	}
	if got := OrgDirIndex([]string{a, nested}, filepath.Join(nested, "x.org")); got != 1 {
		t.Errorf("nested dir should win, got %d", got)
	}
	if got := OrgDirIndex(dirs, a+"-other/x.org"); got != -1 {
		t.Errorf("a sibling sharing a prefix is not inside: %d", got)
	}

	names := OrgDirNames(dirs)
	want := []string{"home/notes", "work/notes", "projects"}
	for i := range want {
		if names[i] != want[i] {
			t.Errorf("names = %v, want %v", names, want)
			break
		}
	}
	if got := OrgDirLabel(dirs, filepath.Join(b, "sub", "x.org")); got != "work/notes/sub/x.org" {
		t.Errorf("label = %q", got)
	}
	if got := OrgDirLabel(dirs[:1], filepath.Join(a, "x.org")); got != "x.org" {
		t.Errorf("one dir label = %q", got)
	}

	if got := MediaPath(dirs, filepath.Join(a, "img", "p.png")); got != "/images/img/p.png" {
		t.Errorf("first dir media = %q", got)
	}
	if got := MediaPath(dirs, filepath.Join(b, "img", "p.png")); got != "/images/~1/img/p.png" {
		t.Errorf("second dir media = %q", got)
	}
	if got := MediaPath(dirs, filepath.Join(base, "p.png")); got != "" {
		t.Errorf("outside media = %q", got)
	}
	if got := MediaFile(dirs, "/images/~1/img/p.png"); got != filepath.Join(b, "img", "p.png") {
		t.Errorf("media file = %q", got)
	}
	if got := MediaFile(dirs, "/images/~1/../../../etc/passwd"); got != filepath.Join(b, "etc", "passwd") {
		t.Errorf("climbing media file = %q", got)
	}
	if got := MediaFile(dirs, "/images/~9/x"); got != "" {
		t.Errorf("unknown dir = %q", got)
	}
	// Unmarked: found in whichever dir has it.
	os.WriteFile(filepath.Join(b, "img", "only.png"), []byte("x"), 0644)
	if got := MediaFile(dirs, "/images/img/only.png"); got != filepath.Join(b, "img", "only.png") {
		t.Errorf("unmarked media file = %q", got)
	}

	// A link resolves beside its file, then in its own org dir, not the first.
	os.MkdirAll(filepath.Join(b, "sub"), 0755)
	from := filepath.Join(b, "sub", "x.org")
	if got := ResolveFromFile(dirs, from, "img/only.png"); got != filepath.Join(b, "img", "only.png") {
		t.Errorf("resolve in own org dir = %q", got)
	}
	if got := ResolveFromFile(dirs, from, "missing.png"); got != filepath.Join(b, "sub", "missing.png") {
		t.Errorf("resolve missing = %q", got)
	}
	if got := HomeOrgDir(dirs, from); got != b {
		t.Errorf("home of a file = %q", got)
	}
	if got := HomeOrgDir(dirs, ""); got != a {
		t.Errorf("home of nothing = %q", got)
	}
}
