package orgs

// One file exported to any format, answered as the file itself: what worg's
// Export menu downloads (and prints). The formats with endpoints of their own
// (/pdf, /book, /beamer/pdf, /typst/pdf) are handed the request; the rest are
// exporter strings, given a name and a content type here so the client does
// not need its own table of extensions.

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/gorilla/mux"
	"github.com/ihdavids/orgs/internal/common"
	"github.com/ihdavids/go-org/org"
)

// registerExportFileRoutes adds /export/formats and /export/file. Called from RestApi.
func registerExportFileRoutes(api *mux.Router) {
	api.HandleFunc("/export/formats", RequestExportFormats).Methods("GET")
	api.HandleFunc("/export/file", RequestExportFile).Methods("GET")
}

// How a format is made.
const (
	viaString = iota // the exporter's ExportToString
	viaFile          // the exporter's Export, into a temporary file (dndpdf)
	viaPdf           // /pdf
	viaBook          // /book (to=Book)
	viaBeamer        // /beamer/pdf
	viaTypst         // /typst/pdf
)

// ExportFormat is one entry of /export/formats.
type ExportFormat struct {
	Name  string // what /export/file?format= takes
	Label string
	Ext   string
	Mime  string
	Print bool // a browser can show it to print: a page, a pdf or text
	// Options are what /export/file takes for this format beyond the file
	// itself (exportFormatOptions), with the file's own values as defaults
	// when /export/formats was asked about one.
	Options []ExportOption `json:",omitempty"`
	how     int
	book  string
	query bool // the exporter takes a heading query, not a file name
}

var exportFormats = []ExportFormat{
	{Name: "html", Label: "Web page", Ext: "html", Mime: "text/html", Print: true},
	{Name: "pdf", Label: "PDF (LaTeX)", Ext: "pdf", Mime: "application/pdf", Print: true, how: viaPdf},
	{Name: "typst-pdf", Label: "PDF (Typst)", Ext: "pdf", Mime: "application/pdf", Print: true, how: viaTypst},
	{Name: "beamer-pdf", Label: "Beamer slides (PDF)", Ext: "pdf", Mime: "application/pdf", Print: true, how: viaBeamer},
	{Name: "latex", Label: "LaTeX", Ext: "tex", Mime: "text/x-tex", Print: true},
	{Name: "typst", Label: "Typst", Ext: "typ", Mime: "text/plain", Print: true},
	{Name: "beamer", Label: "Beamer slides (LaTeX)", Ext: "tex", Mime: "text/x-tex", Print: true},
	{Name: "markdown", Label: "Markdown", Ext: "md", Mime: "text/markdown", Print: true},
	{Name: "txt", Label: "Plain text", Ext: "txt", Mime: "text/plain", Print: true},
	{Name: "ascii", Label: "ASCII text", Ext: "txt", Mime: "text/plain", Print: true},
	{Name: "epub", Label: "Ebook (EPUB)", Ext: "epub", Mime: "application/epub+zip", how: viaBook, book: "epub"},
	{Name: "manuscript", Label: "Manuscript (Word)", Ext: "docx", Mime: "application/vnd.openxmlformats-officedocument.wordprocessingml.document", how: viaBook, book: "docx"},
	{Name: "revealjs", Label: "reveal.js slides", Ext: "html", Mime: "text/html", Print: true},
	{Name: "impressjs", Label: "impress.js slides", Ext: "html", Mime: "text/html", Print: true},
	{Name: "deckjs", Label: "deck.js slides", Ext: "html", Mime: "text/html", Print: true},
	{Name: "webslides", Label: "WebSlides", Ext: "html", Mime: "text/html", Print: true},
	{Name: "confluence", Label: "Confluence page", Ext: "html", Mime: "text/html", Print: true},
	{Name: "gantt", Label: "Gantt chart", Ext: "html", Mime: "text/html", Print: true, query: true},
	{Name: "mermaid", Label: "Mermaid gantt", Ext: "mmd", Mime: "text/plain", Print: true, query: true},
	{Name: "mindmap", Label: "Mermaid mind map", Ext: "mmd", Mime: "text/plain", Print: true, query: true},
	{Name: "ics", Label: "Calendar (iCalendar)", Ext: "ics", Mime: "text/calendar"},
	{Name: "todotxt", Label: "todo.txt", Ext: "txt", Mime: "text/plain", Print: true},
	{Name: "dndsheet", Label: "D&D character sheet", Ext: "html", Mime: "text/html", Print: true},
	{Name: "dndlatex", Label: "D&D character sheet (LaTeX)", Ext: "tex", Mime: "text/x-tex", Print: true},
	{Name: "dndpdf", Label: "D&D character sheet (PDF)", Ext: "pdf", Mime: "application/pdf", Print: true, how: viaFile},
}

// AvailableExportFormats is what this server can export one file to: the
// table's formats whose exporter is there (ExporterNames), the ones with
// endpoints of their own that need none configured, and any exporter the table
// does not know as text. tangle and pandoc are left out: one writes files of
// its own, the other needs a format of pandoc's to be named.
func AvailableExportFormats() []ExportFormat {
	have := map[string]bool{}
	for _, n := range ExporterNames() {
		have[n] = true
	}
	known := map[string]bool{"tangle": true, "pandoc": true, "md": true}
	out := []ExportFormat{}
	for _, f := range exportFormats {
		known[f.Name] = true
		switch {
		case f.how == viaBook, f.how == viaBeamer && have["beamer"], f.how == viaTypst && have["typst"], have[f.Name]:
			out = append(out, f)
		}
	}
	for _, n := range ExporterNames() {
		if !known[n] {
			out = append(out, ExportFormat{Name: n, Label: n, Ext: "txt", Mime: "text/plain", Print: true})
		}
	}
	return out
}

func exportFormatNamed(name string) (ExportFormat, bool) {
	for _, f := range AvailableExportFormats() {
		if strings.EqualFold(f.Name, name) {
			return f, true
		}
	}
	return ExportFormat{}, false
}

// inFileQuery selects every heading of one file for the exporters that take a
// query. InFile takes a regexp; anything that is not a letter, digit or path
// separator is matched by any character, which leaves nothing to quote.
func inFileQuery(path string) string {
	var b strings.Builder
	for _, r := range path {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '/', r == '_', r == '-', r == ' ':
			b.WriteRune(r)
		default:
			b.WriteByte('.')
		}
	}
	return "InFile('^" + b.String() + "$')"
}

/* SDOC: API
* GET /export/formats — What One File Can Be Exported To

	={"Ok": true, "Formats": [{"Name": "html", "Label": "Web page", "Ext": "html", "Mime": "text/html", "Print": true}, ...]}=:
	the formats =/export/file= takes, each with the extension and content type
	of the file it answers with. =Print= says a browser can show the file to be
	printed (a page, a pdf or text). Only the exporters this server has are
	listed, as with =/exporters=; the pdf, ebook and manuscript formats are
	there too.

	=Options= are the settings =/export/file= takes for that format (worg's
	export dialog draws them): ={"Name": "toc", "Label": "Table of contents",
	"Default": "t"}= is a switch, =t= or =nil=; one with =Choices= (each
	={"Value", "Label"}=, =""= being the file's own) is a choice. With
	=?filename== the defaults are what that file does (its =#+OPTIONS:=), so
	a client sends only what was changed.
EDOC */
func RequestExportFormats(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	var doc *org.Document
	if fname := r.URL.Query().Get("filename"); fname != "" {
		if path, err := FindFileInDb(fname); err == nil {
			doc = db.FindByFile(path)
		}
	}
	formats := AvailableExportFormats()
	for i := range formats {
		formats[i].Options = exportFormatOptions(formats[i].Name, doc)
	}
	json.NewEncoder(w).Encode(struct {
		Ok      bool
		Formats []ExportFormat
	}{Ok: true, Formats: formats})
}

/* SDOC: API
* GET /export/file — One File, Exported, as a File

	=GET /export/file?filename=notes.org&format=html= answers with the file
	exported to the format (one of =/export/formats=), with its content type
	and a =Content-Disposition= naming it =notes.html=. The pdf, ebook and
	manuscript formats are what =/pdf=, =/book=, =/beamer/pdf= and =/typst/pdf=
	answer; the others are the exporter's text.

	*Query Parameters:*
	| Parameter   | Description                                                   |
	|-------------+---------------------------------------------------------------|
	| =filename=  | the org file                                                  |
	| =format=    | a name from =/export/formats=                                 |
	| =theme=     | a theme for the formats that take one                         |
	| =printable= | =t= for the exporter's printer friendly variant, where it has one |
	| =inline=    | =f= leaves a page's =/images/...= links as links rather than putting the pictures in it |
	| =title=, =toc=, =num= | =t= or =nil= (=toc=/=num= also a depth), over the file's =#+OPTIONS:= |
	| =todo=, =tags=, =planning=, =drawers=, =clocks= | =t= or =nil=: keywords and priorities, tags, SCHEDULED/DEADLINE lines, drawers and properties, CLOCK lines |
	| =class=     | LaTeX only: =article= (top headings as sections), =report= or =book= |
	| =paper=, =size= | LaTeX: =a4=, =letter=, =a5= and =10=, =11=, =12= (pt); Typst and the manuscript read =paper= themselves |
	| =columns=, =flavor=, =frontmatter=, =style= | Typst's columns, markdown's flavor and front matter (=yaml=, =toml=, =none=), the manuscript's style |

	These are for the one export: they are written into the export's copy of
	the file (an =#+OPTIONS:= line and the keywords), never into the file.

	A file the exporter cannot make answers 422 with its reason; an unknown
	format 400.
EDOC */
func RequestExportFile(w http.ResponseWriter, r *http.Request) {
	AccessControl(&w)
	q := r.URL.Query()
	fname := q.Get("filename")
	if fname == "" {
		fname = q.Get("query")
	}
	if fname == "" {
		http.Error(w, "say which file (filename=)", http.StatusBadRequest)
		return
	}
	f, ok := exportFormatNamed(q.Get("format"))
	if !ok {
		http.Error(w, fmt.Sprintf("%q is not a format this server exports to (see /export/formats)", q.Get("format")), http.StatusBadRequest)
		return
	}
	path, err := FindFileInDb(fname)
	if err != nil {
		http.Error(w, fmt.Sprintf("%s: %v", fname, err), http.StatusNotFound)
		return
	}
	name := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path)) + "." + f.Ext

	// The formats with endpoints of their own get the request as they would
	// take it, and answer with their own headers; only the name is made an
	// attachment's.
	pass := func(h http.HandlerFunc, extra url.Values) {
		// Everything asked for goes along (the dialog's options); only the
		// file and the format are this endpoint's.
		vs := url.Values{}
		for k, v := range q {
			vs[k] = v
		}
		vs.Del("format")
		vs.Del("query")
		vs.Set("filename", path)
		for k, v := range extra {
			vs[k] = v
		}
		r2 := r.Clone(r.Context())
		r2.URL.RawQuery = vs.Encode()
		h(&attachmentWriter{ResponseWriter: w, name: name}, r2)
	}
	switch f.how {
	case viaPdf:
		pass(RequestPdfView, nil)
		return
	case viaBook:
		pass(RequestBook, url.Values{"to": {f.book}})
		return
	case viaBeamer:
		pass(RequestBeamerPdf, nil)
		return
	case viaTypst:
		// typst calls its themes templates.
		vs := url.Values{}
		if t := q.Get("theme"); t != "" {
			vs.Set("template", t)
		}
		pass(RequestTypstPdf, vs)
		return
	}

	props := map[string]string{"theme": q.Get("theme"), "printable": q.Get("printable")}
	// The exporters' own settings the dialog offers (typst's paper and
	// columns, markdown's flavor); the document options go in the copy.
	for _, k := range []string{"paper", "columns", "flavor", "template"} {
		if v := q.Get(k); v != "" && !(k == "paper" && f.Name == "latex") {
			props[k] = v
		}
	}
	query := path
	if f.query {
		query = inFileQuery(path)
	}
	opts := common.ExportToFile{Name: f.Name, Query: query, Props: props}
	var from common.ODb = db
	if !f.query {
		from = exportViewWithOverride(db, path, Conf().Server.Refresh.ExportRefresh(), f.Name, exportOverrideFrom(q, f.Name == "latex"))
	}
	var body []byte
	if f.how == viaFile {
		dir, derr := os.MkdirTemp("", "orgs-export-")
		if derr != nil {
			http.Error(w, derr.Error(), http.StatusInternalServerError)
			return
		}
		defer os.RemoveAll(dir)
		opts.Filename = filepath.Join(dir, name)
		res, _ := ExportToFile(from, &opts)
		if !res.Ok {
			http.Error(w, res.Msg, http.StatusUnprocessableEntity)
			return
		}
		if body, err = os.ReadFile(opts.Filename); err != nil || len(body) == 0 {
			http.Error(w, fmt.Sprintf("the %s export produced no file", f.Name), http.StatusUnprocessableEntity)
			return
		}
	} else {
		res, _ := ExportToString(from, &opts)
		if !res.Ok {
			// The exporter's refusal is in the field its answer goes in.
			http.Error(w, strings.TrimSpace(res.Msg), http.StatusUnprocessableEntity)
			return
		}
		body = []byte(res.Msg)
		// A page saved to disk has no server to ask for /images/..., so its
		// pictures go in it, as a published page's do. inline=f leaves them
		// as links: worg prints the page from a frame on the server's origin.
		if f.Ext == "html" && q.Get("inline") != "f" {
			page, warns := inlineServerMedia(res.Msg, mediaRoots())
			for _, warn := range warns {
				w.Header().Add("X-Orgs-Warning", warn)
			}
			body = []byte(page)
		}
	}
	ctype := f.Mime
	if strings.HasPrefix(ctype, "text/") {
		ctype += "; charset=utf-8"
	}
	w.Header().Set("Content-Type", ctype)
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", name))
	w.Write(body)
}

// attachmentWriter names a passed-on endpoint's answer as the format's file,
// whatever Content-Disposition that endpoint set, and leaves its errors alone.
type attachmentWriter struct {
	http.ResponseWriter
	name  string
	wrote bool
}

func (a *attachmentWriter) WriteHeader(status int) {
	if !a.wrote && status < 300 {
		a.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", a.name))
	}
	a.wrote = true
	a.ResponseWriter.WriteHeader(status)
}

func (a *attachmentWriter) Write(b []byte) (int, error) {
	if !a.wrote {
		a.WriteHeader(http.StatusOK)
	}
	return a.ResponseWriter.Write(b)
}
