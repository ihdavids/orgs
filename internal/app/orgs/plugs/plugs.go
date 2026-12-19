package plugs

import (
	"bytes"
	"fmt"
	"html"
	"html/template"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/ihdavids/go-org/org"
	"github.com/ihdavids/orgs/internal/assets"
	"github.com/ihdavids/orgs/internal/common"
)

// PlugExpandTemplatePath is name as given if that is a file, else the first
// copy on the template search path (the configured templatePath, ./templates,
// then the one built into the binary), else name unchanged.
func PlugExpandTemplatePath(name string) string {
	if tempName, err := filepath.Abs(name); err == nil {
		if st, err := os.Stat(tempName); err == nil && !st.IsDir() {
			return tempName
		}
	}
	if found := assets.FindTemplate(name); found != "" {
		return found
	}
	return name
}

func UserBodyScriptBlock() string {
	return "<!--USERBODYSCRIPT-->"
}
func UserHeaderScriptBlock() string {
	return "<!--USERHEADERSCRIPT-->"
}

func FileNameWithoutExt(fileName string) string {
	return fileName[:len(fileName)-len(filepath.Ext(fileName))]
}

func EscapeQuotes(str string) string {
	return html.EscapeString(strings.ReplaceAll(str, ",", ""))
}

func ReplaceQuotes(str string) string {
	return strings.ReplaceAll(str, "\"", "")
}

func HasP(td *common.Todo, name string) bool {
	if _, ok := td.Props[name]; ok {
		return true
	}
	return false
}

func ExpandTemplateIntoBuf(o *bytes.Buffer, temp string, m map[string]interface{}) {
	t := template.Must(template.New("").Parse(temp))
	t.Execute(o, m)
}

// RelTo is the directory an exporter was asked to write links relative to
// (`relto=<dir>;` in its opts), or "".
func RelTo(opts string) string {
	for _, o := range strings.Split(opts, ";") {
		if v, ok := strings.CutPrefix(o, "relto="); ok {
			if d, err := url.QueryUnescape(v); err == nil {
				return d
			}
		}
	}
	return ""
}

// MediaURL turns the target of an org `file:` link into something a browser can
// fetch, and is the one copy of that sum.
//
// There were four of them before this: the html exporter had the careful one
// (resolve against the file that names it, fall back to the org root, work out
// the path under the file server, hand back a file:// url for anything outside
// it), and the reveal.js and impress.js exporters each had a version that
// assumed the link was relative to the *first org directory* and that the
// reader was on the same machine as the server. That is wrong for a file in a
// subdirectory - every picture in a deck under notes/talks/ pointed at the
// wrong place - and wrong for a phone looking at the server over the network.
//
// Three answers, picked by the opts string the exporter was called with, which
// is how the vscode plugin and an exported-to-disk page ask for what they need:
//
//   - `filelinks;` - an absolute `file://` url, for a page opened off disk;
//   - `httpslinks;`/`httplinks;` - this server by name, for a webview that
//     cannot do relative urls;
//   - `relto=<dir>;` - a path relative to that directory, for a page that is
//     published beside its pictures rather than served by orgs (`orgs export
//     -rel`). The directory is query-escaped, and a relative one is taken from
//     the server's working directory, which is where `-local` writes;
//   - anything else - a **path** under /images, which is the one that works
//     wherever the browser reached this server from.
func MediaURL(doc *org.Document, pm *common.PluginManager, opts, target string) string {
	if target == "" {
		return ""
	}
	target = strings.TrimPrefix(target, "file://")
	target = strings.TrimPrefix(target, "file:")
	// Anything with a protocol of its own is already fetchable.
	if strings.Contains(target, "://") || strings.HasPrefix(target, "//") || strings.HasPrefix(target, "data:") {
		return target
	}

	var dirs []string
	if pm != nil {
		dirs = pm.OrgDirs
	}

	// Resolve against the file that names it, then its own org directory,
	// then the others (common.ResolveFromFile).
	abs := ""
	from := ""
	if doc != nil {
		from = doc.Path
	}
	if filepath.IsAbs(filepath.FromSlash(target)) || from != "" || len(dirs) > 0 {
		abs = common.ResolveFromFile(dirs, from, target)
	}
	if abs == "" {
		return target
	}

	if dir := RelTo(opts); dir != "" {
		if d, err := filepath.Abs(dir); err == nil {
			if r, err := filepath.Rel(d, abs); err == nil {
				return filepath.ToSlash(r)
			}
		}
	}

	if strings.Contains(opts, "filelinks;") {
		return "file://" + filepath.ToSlash(abs)
	}

	// Under the file server, which serves every org directory
	// (common.MediaPath: /images/x for the first, /images/~N/x for the
	// others). A file outside them cannot be served, and is offered as a
	// file:// link rather than as a url that would answer 404.
	served := common.MediaPath(dirs, abs)
	if served == "" {
		return "file://" + filepath.ToSlash(abs)
	}
	rel := strings.TrimPrefix(served, "/images/")
	if strings.Contains(opts, "httpslinks;") && pm != nil {
		return fmt.Sprintf("https://localhost:%d/images/%s", pm.TLSPort, rel)
	}
	if strings.Contains(opts, "httplinks;") && pm != nil {
		return fmt.Sprintf("http://localhost:%d/images/%s", pm.Port, rel)
	}
	return "/images/" + rel
}
