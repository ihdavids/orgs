package orgs

import (
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestExportOverrideApply(t *testing.T) {
	in := []string{
		"#+TITLE: Notes",
		"#+OPTIONS: toc:2 d:(not \"LOGBOOK\") num:nil",
		"#+LATEX_CLASS: book",
		"#+LATEX_CLASS_OPTIONS: [twoside,a4paper,12pt]",
		"#+begin_example",
		"#+OPTIONS: toc:t",
		"#+end_example",
		"* One",
	}
	q := url.Values{"toc": {"nil"}, "title": {"nil"}, "class": {"article"}, "paper": {"letter"}, "bogus": {"x"}, "num": {"maybe"}}
	ov := exportOverrideFrom(q, true)
	got := strings.Join(ov.apply(in), "\n")
	want := strings.Join([]string{
		"#+TITLE: Notes",
		"#+OPTIONS: d:(not \"LOGBOOK\") num:nil",
		"",
		"",
		"#+begin_example",
		"#+OPTIONS: toc:t", // inside a block: left alone
		"#+end_example",
		"* One",
		"",
		"#+OPTIONS: title:nil toc:nil",
		"#+LATEX_CLASS_OPTIONS: [twoside,12pt,letterpaper]",
		"#+LATEX_CLASS: article",
		"#+LATEX_HEADING_SHIFT: 1",
	}, "\n")
	if got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
	if exportOverrideFrom(url.Values{"paper": {"a4"}}, false) != nil {
		t.Errorf("paper is not a document option outside LaTeX")
	}
	if exportOverrideFrom(url.Values{}, true) != nil {
		t.Errorf("nothing asked is no override")
	}
}

func TestExportFileOptions(t *testing.T) {
	paths := loadOrg(t, map[string]string{"opts.org": "#+TITLE: Opts\n#+OPTIONS: toc:nil\n* TODO First :work:\nSome text.\n** Inner\n"})
	p := paths["opts.org"]
	get := func(vs url.Values) string {
		vs.Set("filename", p)
		rec := httptest.NewRecorder()
		RequestExportFile(rec, httptest.NewRequest("GET", "/export/file?"+vs.Encode(), nil))
		if rec.Code != 200 {
			t.Fatalf("%v: %d %s", vs, rec.Code, rec.Body.String())
		}
		return rec.Body.String()
	}

	plain := get(url.Values{"format": {"txt"}})
	if !strings.Contains(plain, "Opts\n") || !strings.Contains(plain, "1 TODO First") {
		t.Fatalf("txt as the file says:\n%s", plain)
	}
	bare := get(url.Values{"format": {"txt"}, "title": {"nil"}, "num": {"nil"}, "todo": {"nil"}})
	if strings.Contains(bare, "Opts") || strings.Contains(bare, "1 ") || strings.Contains(bare, "TODO") {
		t.Fatalf("txt with title, numbers and keywords off:\n%s", bare)
	}

	typ := get(url.Values{"format": {"typst"}})
	if !strings.Contains(typ, "toc: false") || !strings.Contains(typ, "title: [Opts]") {
		t.Fatalf("typst as the file says:\n%s", typ)
	}
	typ = get(url.Values{"format": {"typst"}, "toc": {"t"}, "title": {"nil"}, "num": {"nil"}, "theme": {"report"}})
	for _, want := range []string{"toc: true", "title: none", "numbered: false"} {
		if !strings.Contains(typ, want) {
			t.Errorf("typst with options: no %q", want)
		}
	}

	// The defaults are the file's: its toc:nil shows as off.
	rec := httptest.NewRecorder()
	RequestExportFormats(rec, httptest.NewRequest("GET", "/export/formats?filename="+url.QueryEscape(p), nil))
	var ans struct{ Formats []ExportFormat }
	if err := json.Unmarshal(rec.Body.Bytes(), &ans); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, f := range ans.Formats {
		if f.Name != "typst" {
			continue
		}
		for _, o := range f.Options {
			switch o.Name {
			case "toc":
				found = true
				if o.Default != "nil" {
					t.Errorf("toc default %q, the file says nil", o.Default)
				}
			case "title":
				if o.Default != "t" {
					t.Errorf("title default %q", o.Default)
				}
			}
		}
	}
	if !found {
		t.Errorf("typst offers no toc option: %+v", ans.Formats)
	}
}
