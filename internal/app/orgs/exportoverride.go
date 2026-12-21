package orgs

// What an export request asks for over what the file says: worg's export
// dialog turning the title, the contents or numbering off, or setting a LaTeX
// file in the article class, for one export, without editing the file.
//
// It is done in the export copy's text (exportLinesWith), before any other
// pass, so every reader agrees: the keys are taken out of the file's own
// #+OPTIONS: lines and one #+OPTIONS: line with the asked-for values is put
// at the end (the writers read go-org's GetOption, which answers the first
// value it finds, and exportOptionLines, which answers the last - with the
// keys gone from the file's lines, both read the request's). Keywords
// (#+LATEX_CLASS: ...) are replaced the same way. The end of the file, not
// the top, so nothing a later pass counts by row moves.

import (
	"net/url"
	"regexp"
	"sort"
	"strings"

	"github.com/ihdavids/go-org/org"
	"github.com/ihdavids/orgs/internal/app/orgs/plugs/beamer"
	htmlexp "github.com/ihdavids/orgs/internal/app/orgs/plugs/html"
	"github.com/ihdavids/orgs/internal/app/orgs/plugs/manuscript"
	"github.com/ihdavids/orgs/internal/app/orgs/plugs/slides"
	"github.com/ihdavids/orgs/internal/app/orgs/plugs/typst"
)

// exportOverride is one request's options. Nil or empty is the file as it is.
type exportOverride struct {
	// Options are #+OPTIONS: keys: toc, title, num, p, d, prop, tags, todo...
	Options map[string]string
	// Keywords replace every #+KEY: line of the file; "" only removes them.
	Keywords map[string]string
	// ClassOptions are LaTeX class options that replace the file's own of
	// the same kind (a paper size replaces a paper size, a font size a font
	// size); the rest of #+LATEX_CLASS_OPTIONS: stays.
	ClassOptions []string
}

func (o *exportOverride) empty() bool {
	return o == nil || (len(o.Options) == 0 && len(o.Keywords) == 0 && len(o.ClassOptions) == 0)
}

var (
	exportOvKeywordRe = regexp.MustCompile(`^\s*#\+([A-Za-z_]+):\s?(.*)$`)
	exportOvPaperRe   = regexp.MustCompile(`(?i)^[a-z0-9]+paper$`)
	exportOvSizeRe    = regexp.MustCompile(`(?i)^\d+(\.\d+)?pt$`)
	exportOvValueRe   = regexp.MustCompile(`^(t|nil|\d{1,2})$`)
)

// apply is lines with the override written in. lines is not changed.
func (o *exportOverride) apply(lines []string) []string {
	if o.empty() {
		return lines
	}
	out := make([]string, 0, len(lines)+4)
	classOpts := []string{}
	keep := map[int]bool{}
	for _, r := range citeLines(lines) {
		keep[r] = true
	}
	for i, l := range lines {
		if !keep[i] {
			out = append(out, l)
			continue
		}
		m := exportOvKeywordRe.FindStringSubmatch(l)
		if m == nil {
			out = append(out, l)
			continue
		}
		key := strings.ToUpper(m[1])
		switch {
		case key == "OPTIONS" && len(o.Options) > 0:
			kept := []string{}
			for _, tok := range exportOptionTokens(m[2]) {
				k := tok
				if strings.HasPrefix(tok, "::") {
					k = ":"
				} else if c := strings.Index(tok, ":"); c > 0 {
					k = tok[:c]
				}
				if _, over := o.Options[k]; !over {
					kept = append(kept, tok)
				}
			}
			if len(kept) > 0 {
				out = append(out, "#+OPTIONS: "+strings.Join(kept, " "))
			} else {
				out = append(out, "")
			}
		case key == "LATEX_CLASS_OPTIONS" && len(o.ClassOptions) > 0:
			if _, over := o.Keywords[key]; over {
				out = append(out, "")
				continue
			}
			classOpts = append(classOpts, strings.Split(strings.Trim(strings.TrimSpace(m[2]), "[]"), ",")...)
			out = append(out, "")
		default:
			if _, over := o.Keywords[key]; over {
				// A blank line rather than none, so rows below stay put.
				out = append(out, "")
			} else {
				out = append(out, l)
			}
		}
	}

	// A blank line first: the file may end inside something a keyword line
	// should not join.
	out = append(out, "")
	if len(o.Options) > 0 {
		keys := make([]string, 0, len(o.Options))
		for k := range o.Options {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		toks := []string{}
		for _, k := range keys {
			if k == ":" {
				toks = append(toks, "::"+o.Options[k])
			} else {
				toks = append(toks, k+":"+o.Options[k])
			}
		}
		out = append(out, "#+OPTIONS: "+strings.Join(toks, " "))
	}
	if len(o.ClassOptions) > 0 {
		merged := []string{}
		replaces := func(tok string) bool {
			for _, c := range o.ClassOptions {
				if exportOvPaperRe.MatchString(c) && exportOvPaperRe.MatchString(tok) ||
					exportOvSizeRe.MatchString(c) && exportOvSizeRe.MatchString(tok) {
					return true
				}
			}
			return false
		}
		for _, tok := range classOpts {
			if tok = strings.TrimSpace(tok); tok != "" && !replaces(tok) {
				merged = append(merged, tok)
			}
		}
		merged = append(merged, o.ClassOptions...)
		out = append(out, "#+LATEX_CLASS_OPTIONS: ["+strings.Join(merged, ",")+"]")
	}
	keys := make([]string, 0, len(o.Keywords))
	for k := range o.Keywords {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if v := o.Keywords[k]; v != "" {
			out = append(out, "#+"+k+": "+v)
		}
	}
	return out
}

// exportOptionTokens splits an #+OPTIONS: value into its words, keeping a
// parenthesised list - d:(not "LOGBOOK") - one word.
func exportOptionTokens(v string) []string {
	toks, cur, depth := []string{}, strings.Builder{}, 0
	for _, c := range v {
		switch {
		case c == '(':
			depth++
		case c == ')':
			depth--
		case (c == ' ' || c == '\t') && depth <= 0:
			if cur.Len() > 0 {
				toks = append(toks, cur.String())
				cur.Reset()
			}
			continue
		}
		cur.WriteRune(c)
	}
	if cur.Len() > 0 {
		toks = append(toks, cur.String())
	}
	return toks
}

// exportOverrideFrom reads a request's options (see /export/file). latex says
// the request is for the LaTeX exporters, where class, paper and size are
// the document class's; for Typst and the books paper is their own setting
// and is not read here.
func exportOverrideFrom(q url.Values, latex bool) *exportOverride {
	o := &exportOverride{Options: map[string]string{}, Keywords: map[string]string{}}
	opt := func(param string, keys ...string) {
		v := strings.ToLower(strings.TrimSpace(q.Get(param)))
		if v == "" || !exportOvValueRe.MatchString(v) {
			return
		}
		for _, k := range keys {
			o.Options[k] = v
		}
	}
	opt("title", "title")
	opt("toc", "toc")
	opt("num", "num")
	opt("todo", "todo", "pri")
	opt("tags", "tags")
	opt("planning", "p")
	opt("drawers", "d", "prop")
	opt("clocks", "c")
	opt("author", "author", "email")
	opt("date", "date")
	opt("footnotes", "f")
	opt("timestamp", "timestamp")
	switch fm := strings.ToLower(q.Get("frontmatter")); fm {
	case "yaml", "toml", "none":
		o.Keywords["MD_FRONTMATTER"] = fm
	}
	if latex {
		switch c := strings.ToLower(q.Get("class")); c {
		case "article":
			// Top headings as \section, not \chapter: book_templates.yaml's
			// level 1 is a chapter, which an article has none of.
			o.Keywords["LATEX_THEME"] = ""
			o.Keywords["LATEX_CLASS"] = "article"
			o.Keywords["LATEX_HEADING_SHIFT"] = "1"
		case "report", "book":
			o.Keywords["LATEX_THEME"] = ""
			o.Keywords["LATEX_CLASS"] = c
			o.Keywords["LATEX_HEADING_SHIFT"] = ""
		}
		switch strings.ToLower(q.Get("paper")) {
		case "a4", "a4paper":
			o.ClassOptions = append(o.ClassOptions, "a4paper")
		case "letter", "us-letter", "letterpaper":
			o.ClassOptions = append(o.ClassOptions, "letterpaper")
		case "a5", "a5paper":
			o.ClassOptions = append(o.ClassOptions, "a5paper")
		}
		switch s := strings.ToLower(strings.TrimSuffix(q.Get("size"), "pt")); s {
		case "10", "11", "12":
			o.ClassOptions = append(o.ClassOptions, s+"pt")
		}
	}
	if o.empty() {
		return nil
	}
	return o
}

// ExportOption is one setting worg's export dialog offers for a format: a
// switch (no Choices; "t" or "nil") or a choice. Name is the /export/file
// parameter. Default is what the export does with nothing asked, read from
// the file when /export/formats was given one, so a client sends only what
// was changed.
type ExportOption struct {
	Name    string
	Label   string
	Hint    string         `json:",omitempty"`
	Choices []ExportChoice `json:",omitempty"`
	Default string
}

// ExportChoice is one value of a choice. Value "" is the file's own setting.
type ExportChoice struct {
	Value string
	Label string
}

// exportOptionOf is an #+OPTIONS: key's value as the writers see it: the
// file's first, then the server's defaults, then def.
func exportOptionOf(doc *org.Document, key, def string) string {
	if doc == nil {
		return def
	}
	for _, settings := range []map[string]string{doc.BufferSettings, doc.DefaultSettings} {
		for _, tok := range exportOptionTokens(strings.ReplaceAll(settings["OPTIONS"], "\n", " ")) {
			if strings.HasPrefix(tok, key+":") {
				return tok[len(key)+1:]
			}
		}
	}
	return def
}

func exportKeywordOf(doc *org.Document, key string) string {
	if doc == nil {
		return ""
	}
	return strings.TrimSpace(doc.Get(key))
}

// exportFormatOptions is what the dialog offers for a format; nil for one
// with nothing to set.
func exportFormatOptions(format string, doc *org.Document) []ExportOption {
	on := func(name, label, hint, key, def string) ExportOption {
		v := "t"
		if exportOptionOf(doc, key, def) == "nil" {
			v = "nil"
		}
		return ExportOption{Name: name, Label: label, Hint: hint, Default: v}
	}
	named := func(fileSays string, names []string) []ExportChoice {
		out := []ExportChoice{{Value: "", Label: fileSays}}
		for _, n := range names {
			out = append(out, ExportChoice{Value: n, Label: n})
		}
		return out
	}
	title := func(hint string) ExportOption { return on("title", "Title", hint, "title", "t") }
	toc := on("toc", "Table of contents", "", "toc", "t")
	num := on("num", "Numbered headings", "", "num", "t")
	todo := on("todo", "TODO keywords and priorities", "", "todo", "t")
	tags := on("tags", "Tags", "", "tags", "t")
	planning := on("planning", "Scheduled and deadline lines", "", "p", "t")
	drawers := on("drawers", "Drawers and properties", "LOGBOOK and the rest", "d", "t")
	fileOr := func(key, what string) string {
		if v := exportKeywordOf(doc, key); v != "" {
			return "As the file says (" + v + ")"
		}
		return what
	}

	switch format {
	case "html":
		return []ExportOption{
			// The html exporter draws its own page: no title block, contents,
			// keywords or tags whatever #+OPTIONS: says, so no switches for them.
			{Name: "theme", Label: "Style", Choices: named(fileOr("HTML_THEME", "As the file says"), htmlexp.HtmlThemes())},
			planning, drawers,
		}
	case "pdf", "latex":
		class := exportKeywordOf(doc, "LATEX_THEME")
		if class == "" {
			class = exportKeywordOf(doc, "LATEX_CLASS")
		}
		if class == "" {
			class = "book"
		}
		return []ExportOption{
			{Name: "class", Label: "Style", Hint: "article keeps it compact; book and report start each top heading on a new page",
				Choices: []ExportChoice{{"", "As the file says (" + class + ")"}, {"article", "Article"}, {"report", "Report"}, {"book", "Book"}}},
			{Name: "paper", Label: "Paper", Choices: []ExportChoice{{"", "As the file says"}, {"a4", "A4"}, {"letter", "US letter"}, {"a5", "A5"}}},
			{Name: "size", Label: "Font size", Choices: []ExportChoice{{"", "As the file says"}, {"10", "10pt"}, {"11", "11pt"}, {"12", "12pt"}}},
			title("a title page with book and report"), toc, num, todo, tags, planning, drawers,
		}
	case "typst", "typst-pdf":
		return []ExportOption{
			{Name: "theme", Label: "Style", Hint: "report has a title page and starts each top heading on a new page",
				Choices: named(fileOr("TYPST_TEMPLATE", "As the file says"), typst.Templates())},
			{Name: "paper", Label: "Paper", Choices: []ExportChoice{{"", fileOr("TYPST_PAPER", "As the file says")}, {"a4", "A4"}, {"us-letter", "US letter"}, {"a5", "A5"}}},
			{Name: "columns", Label: "Columns", Choices: []ExportChoice{{"", fileOr("TYPST_COLUMNS", "As the file says")}, {"1", "One"}, {"2", "Two"}}},
			title(""), toc, num, todo, tags, planning, drawers,
		}
	case "beamer", "beamer-pdf":
		return []ExportOption{
			{Name: "theme", Label: "Style", Choices: named(fileOr("BEAMER_THEME", "As the file says"), beamer.PresetNames())},
			title("the title slide"), toc, num,
		}
	case "markdown":
		return []ExportOption{
			{Name: "flavor", Label: "Flavor", Choices: []ExportChoice{{"", fileOr("MD_FLAVOR", "As the file says")}, {"gfm", "GitHub"}, {"wikilinks", "Wiki links (Obsidian)"}, {"commonmark", "CommonMark"}}},
			{Name: "frontmatter", Label: "Front matter", Choices: []ExportChoice{{"", fileOr("MD_FRONTMATTER", "As the file says")}, {"yaml", "YAML"}, {"toml", "TOML"}, {"none", "None"}}},
			planning, drawers,
		}
	case "txt", "ascii":
		return []ExportOption{title(""), num, todo, tags, planning, drawers}
	case "revealjs", "impressjs", "deckjs", "webslides":
		return []ExportOption{{Name: "theme", Label: "Style", Choices: named("As the file says", slides.ThemeNames())}}
	case "epub":
		return []ExportOption{{Name: "theme", Label: "Style", Choices: named(fileOr("EPUB_THEME", "Default"), manuscript.EpubThemes())}}
	case "manuscript":
		return []ExportOption{
			{Name: "style", Label: "Style", Choices: named("Default", manuscript.StyleNames())},
			{Name: "paper", Label: "Paper", Choices: []ExportChoice{{"", "Default"}, {"letter", "US letter"}, {"a4", "A4"}}},
		}
	}
	return nil
}
