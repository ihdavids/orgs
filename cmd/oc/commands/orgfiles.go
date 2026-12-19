package commands

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/ihdavids/orgs/internal/common"
)

// ResolveOrgFiles turns what somebody typed into the server's names for org
// files: a path that exists here (made absolute), or a name the server knows
// by its base name or the end of its path. A word matching nothing fails the
// command, naming the word.
func ResolveOrgFiles(core *Core, words []string) []string {
	known := SendReceiveGetOr[common.FileList](core, "files", nil)
	var dirs []common.OrgDir
	out := []string{}
	for _, w := range words {
		if abs, err := filepath.Abs(w); err == nil {
			if _, err := os.Stat(abs); err == nil {
				out = append(out, abs)
				continue
			}
		}
		// Exactly: the server's path, the label a listing shows
		// (`work/plan.org`), or the path under its own org directory. Only
		// when nothing is named exactly, the end of a path or a base name -
		// which may be in several org directories at once.
		if dirs == nil {
			dirs = OrgDirs(core)
			if dirs == nil {
				dirs = []common.OrgDir{}
			}
		}
		paths := OrgDirPaths(dirs)
		exact := []string{}
		loose := []string{}
		for _, k := range known {
			rel, _ := common.RelToOrgDir(paths, k)
			switch {
			case k == w || (len(dirs) > 0 && (FileLabel(dirs, k) == w || rel == w)):
				exact = append(exact, k)
			case filepath.Base(k) == w || strings.HasSuffix(k, "/"+w):
				loose = append(loose, k)
			}
		}
		hits := exact
		if len(hits) == 0 {
			hits = loose
		}
		if len(hits) == 0 {
			Fail("no org file called %s", w)
		}
		out = append(out, hits...)
	}
	return out
}

// ResolveOrgFile is ResolveOrgFiles for one word that must name one file.
func ResolveOrgFile(core *Core, word string) string {
	files := ResolveOrgFiles(core, []string{word})
	if len(files) > 1 {
		dirs := OrgDirs(core)
		names := make([]string, len(files))
		for i, f := range files {
			names[i] = FileLabel(dirs, f)
		}
		Fail("%s names %d files: %s", word, len(files), strings.Join(names, ", "))
	}
	return files[0]
}

// OrgDirs is the server's org directories (GET /orgdirs), nil from a server
// too old to say. With several, a file is shown by its directory's name and
// the path under it (FileLabel), as worg's file tree shows it.
func OrgDirs(core *Core) []common.OrgDir {
	return SendReceiveGetOr[[]common.OrgDir](core, "orgdirs", nil)
}

// OrgDirPaths is the directories' absolute paths, in the server's order.
func OrgDirPaths(dirs []common.OrgDir) []string {
	out := make([]string, len(dirs))
	for i, d := range dirs {
		out[i] = d.Path
	}
	return out
}

// FileLabel is how a server file is shown: `work/projects/plan.org` with
// several org directories, `projects/plan.org` with one, the path itself
// outside them (or with no list to go by).
func FileLabel(dirs []common.OrgDir, file string) string {
	if len(dirs) == 0 {
		return file
	}
	return common.OrgDirLabel(OrgDirPaths(dirs), file)
}
