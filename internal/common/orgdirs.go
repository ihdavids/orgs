package common

import (
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
)

// A server reads any number of org directories (`server.orgDirs`). The first is
// the home for things made with nowhere else to go (a new file, a configured
// relative folder), but a file in any of them belongs to its own: a link in it
// resolves against its own folder and then its own org directory, and its
// pictures are served from there. These are the helpers every part of the
// server, the command line and (through GET /orgdirs) worg use to say which
// org directory a path is in.

// OrgDir is one configured org directory as GET /orgdirs answers it.
type OrgDir struct {
	Index int    // place in server.orgDirs; 0 is the home directory
	Path  string // absolute
	Name  string // short and unique among the directories, for showing
	Files int    // org files the server has loaded from it
	// The url path its files are served under: /images/ for the first,
	// /images/~N/ for the others.
	Media string
}

func absDir(d string) string {
	if strings.HasPrefix(d, "~") {
		if home, err := os.UserHomeDir(); err == nil {
			d = filepath.Join(home, strings.TrimPrefix(strings.TrimPrefix(d, "~"), "/"))
		}
	}
	if a, err := filepath.Abs(d); err == nil {
		return a
	}
	return filepath.Clean(d)
}

// AbsOrgDirs is the list made absolute, in the same order.
func AbsOrgDirs(dirs []string) []string {
	out := make([]string, len(dirs))
	for i, d := range dirs {
		out[i] = absDir(d)
	}
	return out
}

func within(dir, p string) (string, bool) {
	rel, err := filepath.Rel(dir, p)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", false
	}
	return rel, true
}

// OrgDirIndex is which of dirs holds p, -1 for none. When one org directory
// is inside another the deeper one wins, so a file is shown and served under
// the directory nearest it.
func OrgDirIndex(dirs []string, p string) int {
	if p == "" {
		return -1
	}
	p = absDir(p)
	best, bestLen := -1, -1
	for i, d := range AbsOrgDirs(dirs) {
		if _, ok := within(d, p); ok && len(d) > bestLen {
			best, bestLen = i, len(d)
		}
	}
	return best
}

// OrgDirOf is the absolute org directory holding p, "" for none.
func OrgDirOf(dirs []string, p string) string {
	if i := OrgDirIndex(dirs, p); i >= 0 {
		return absDir(dirs[i])
	}
	return ""
}

// HomeOrgDir is the org directory a file is about, or the first one when the
// file is in none (or not given): where a relative name the file uses, or one
// a setting gives, is looked for. "." with no org directories at all.
func HomeOrgDir(dirs []string, file string) string {
	if d := OrgDirOf(dirs, file); d != "" {
		return d
	}
	if len(dirs) > 0 {
		return absDir(dirs[0])
	}
	return absDir(".")
}

// RelToOrgDir is p relative to its own org directory (slashes), with the
// index of that directory; p itself and -1 when it is in none.
func RelToOrgDir(dirs []string, p string) (string, int) {
	i := OrgDirIndex(dirs, p)
	if i < 0 {
		return p, -1
	}
	rel, _ := within(absDir(dirs[i]), absDir(p))
	return filepath.ToSlash(rel), i
}

// OrgDirNames gives each directory a short name that tells it from the
// others: its last folder, with as many parents as it takes to be unique.
func OrgDirNames(dirs []string) []string {
	abs := AbsOrgDirs(dirs)
	parts := make([][]string, len(abs))
	for i, d := range abs {
		parts[i] = strings.FieldsFunc(filepath.ToSlash(d), func(r rune) bool { return r == '/' })
	}
	take := make([]int, len(abs))
	for i := range take {
		take[i] = 1
	}
	name := func(i int) string {
		p := parts[i]
		n := take[i]
		if n > len(p) {
			n = len(p)
		}
		if n == 0 {
			return "/"
		}
		return strings.Join(p[len(p)-n:], "/")
	}
	for round := 0; round < 64; round++ {
		clash := false
		seen := map[string][]int{}
		for i := range abs {
			seen[name(i)] = append(seen[name(i)], i)
		}
		for _, idx := range seen {
			if len(idx) < 2 {
				continue
			}
			for _, i := range idx {
				if take[i] < len(parts[i]) {
					take[i]++
					clash = true
				}
			}
		}
		if !clash {
			break
		}
	}
	out := make([]string, len(abs))
	for i := range abs {
		out[i] = name(i)
	}
	return out
}

// OrgDirLabel is how a file is shown to a person: its org directory's name
// and the path under it (`work/projects/plan.org`), or the path itself when
// it is in no org directory. With one org directory there is nothing to tell
// apart, so it is the path under it alone.
func OrgDirLabel(dirs []string, p string) string {
	rel, i := RelToOrgDir(dirs, p)
	if i < 0 {
		return p
	}
	if len(dirs) < 2 {
		return rel
	}
	return OrgDirNames(dirs)[i] + "/" + rel
}

// MediaPrefix is the url path a directory's files are served under.
func MediaPrefix(i int) string {
	if i <= 0 {
		return "/images/"
	}
	return "/images/~" + strconv.Itoa(i) + "/"
}

// MediaPath is the url path (`/images/...`) an absolute file is served at by
// this server, "" when it is in no org directory and so is not served. The
// first directory keeps the plain `/images/<path>` it always had; the others
// are `/images/~N/<path>`.
func MediaPath(dirs []string, abs string) string {
	rel, i := RelToOrgDir(dirs, abs)
	if i < 0 {
		return ""
	}
	return MediaPrefix(i) + rel
}

// SplitMediaPath reads a served path (with or without the leading /images/)
// back into the index of its org directory and the path under it. A path
// with no `~N/` names the first directory, and index -1 says it was not
// marked at all, so a caller may look for it in the others too.
func SplitMediaPath(u string) (int, string) {
	u = strings.TrimPrefix(u, "/images/")
	u = strings.TrimPrefix(u, "/")
	if strings.HasPrefix(u, "~") {
		if j := strings.Index(u, "/"); j > 1 {
			if n, err := strconv.Atoi(u[1:j]); err == nil && n >= 0 {
				return n, u[j+1:]
			}
		}
	}
	return -1, u
}

// MediaFile is the file a served path names: in the directory it is marked
// with, else the first directory holding it, else the first directory. ""
// when the path climbs out of its directory or names one not configured.
func MediaFile(dirs []string, u string) string {
	i, rel := SplitMediaPath(u)
	// Cleaned from a root, so `..` can never climb out of the directory.
	rel = strings.TrimPrefix(path.Clean("/"+rel), "/")
	if len(dirs) == 0 {
		return ""
	}
	abs := AbsOrgDirs(dirs)
	if i >= 0 {
		if i >= len(abs) {
			return ""
		}
		return filepath.Join(abs[i], filepath.FromSlash(rel))
	}
	for _, d := range abs {
		p := filepath.Join(d, filepath.FromSlash(rel))
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return filepath.Join(abs[0], filepath.FromSlash(rel))
}

// ResolveFromFile finds a file a link in fromFile names: beside fromFile,
// then in fromFile's own org directory, then in each org directory in turn.
// The first that exists wins; when none does the answer is the one beside
// fromFile (or in the home directory with no fromFile), so a caller that
// makes the file makes it where the link says.
func ResolveFromFile(dirs []string, fromFile, target string) string {
	target = filepath.FromSlash(target)
	if filepath.IsAbs(target) {
		return filepath.Clean(target)
	}
	cands := []string{}
	if fromFile != "" {
		cands = append(cands, filepath.Join(filepath.Dir(absDir(fromFile)), target))
		if d := OrgDirOf(dirs, fromFile); d != "" {
			cands = append(cands, filepath.Join(d, target))
		}
	}
	for _, d := range AbsOrgDirs(dirs) {
		cands = append(cands, filepath.Join(d, target))
	}
	for _, c := range cands {
		if _, err := os.Stat(c); err == nil {
			return c
		}
	}
	if len(cands) > 0 {
		return cands[0]
	}
	return absDir(target)
}
