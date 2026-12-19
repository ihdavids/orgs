package orgs

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/ihdavids/orgs/internal/common"
)

// The server's org directories and which one a file is in. See
// internal/common/orgdirs.go: these read the live config, so a reload that
// changes server.orgDirs is seen by the next request.

func orgDirList() []string {
	if Conf().Server == nil {
		return nil
	}
	return Conf().Server.OrgDirs
}

// homeOrgDir is the org directory a file is about, the first one for a file
// in none or for "".
func homeOrgDir(file string) string { return common.HomeOrgDir(orgDirList(), file) }

// orgDirsInfo is GET /orgdirs: every directory with its name, the url its
// files are served under and how many org files came from it.
func orgDirsInfo() []common.OrgDir {
	dirs := orgDirList()
	abs := common.AbsOrgDirs(dirs)
	names := common.OrgDirNames(dirs)
	out := make([]common.OrgDir, len(abs))
	for i := range abs {
		out[i] = common.OrgDir{Index: i, Path: abs[i], Name: names[i], Media: common.MediaPrefix(i)}
	}
	for _, f := range GetDb().GetFiles() {
		if i := common.OrgDirIndex(dirs, f); i >= 0 {
			out[i].Files++
		}
	}
	return out
}

/*
		SDOC: API

	  - GET /orgdirs — The Org Directories
	    Every directory in =server.orgDirs=, in order. The first is where new
	    things go when nothing says otherwise; a file in any of them resolves its
	    links against its own folder and its own org directory.

	    *Method:* =GET=

	    *Response:* a JSON array of
	    ={"Index": 1, "Path": "/home/me/work", "Name": "work", "Files": 42, "Media": "/images/~1/"}=.
	    =Name= is the directory's last folder, with parents added until no two
	    directories share one. =Media= is the url path its files are served
	    under: =/images/= for the first, =/images/~N/= for the others.
	    EDOC
*/
func RequestOrgDirs(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(orgDirsInfo())
}

// orgMediaHandler serves /images/ from every org directory: `/images/~N/x`
// from directory N, and a plain `/images/x` from the first directory that has
// it (the first one when none does, so a miss is the 404 it always was).
func orgMediaHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		dirs := common.AbsOrgDirs(orgDirList())
		if len(dirs) == 0 {
			http.NotFound(w, r)
			return
		}
		i, rel := common.SplitMediaPath(strings.TrimPrefix(r.URL.Path, "/images"))
		root := ""
		switch {
		case i >= len(dirs):
			http.NotFound(w, r)
			return
		case i >= 0:
			root = dirs[i]
		default:
			root = dirs[0]
			if f := common.MediaFile(dirs, rel); f != "" {
				if d := common.OrgDirOf(dirs, f); d != "" {
					if _, err := os.Stat(f); err == nil {
						root = d
					}
				}
			}
		}
		r2 := r.Clone(r.Context())
		r2.URL.Path = "/" + rel
		r2.URL.RawPath = ""
		http.FileServer(http.Dir(filepath.Clean(root))).ServeHTTP(w, r2)
	})
}
