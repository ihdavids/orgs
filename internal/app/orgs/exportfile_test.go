package orgs

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestExportFile(t *testing.T) {
	paths := loadOrg(t, map[string]string{"notes.org": "#+TITLE: Notes\n* TODO First\nSome text.\n* Second\n"})
	p := paths["notes.org"]

	names := map[string]ExportFormat{}
	for _, f := range AvailableExportFormats() {
		names[f.Name] = f
	}
	// Standalone exporters and the endpoints that need nothing configured.
	for _, want := range []string{"txt", "todotxt", "ics", "typst", "typst-pdf", "beamer-pdf", "epub", "manuscript"} {
		if _, ok := names[want]; !ok {
			t.Errorf("%s missing from %v", want, names)
		}
	}
	for _, not := range []string{"tangle", "pandoc"} {
		if _, ok := names[not]; ok {
			t.Errorf("%s should not be offered", not)
		}
	}

	get := func(vs url.Values) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		RequestExportFile(rec, httptest.NewRequest("GET", "/export/file?"+vs.Encode(), nil))
		return rec
	}
	rec := get(url.Values{"filename": {p}, "format": {"txt"}})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "First") {
		t.Fatalf("txt: %d %q", rec.Code, rec.Body.String())
	}
	if cd := rec.Header().Get("Content-Disposition"); cd != `attachment; filename="notes.txt"` {
		t.Errorf("Content-Disposition %q", cd)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/plain") {
		t.Errorf("Content-Type %q", ct)
	}

	// /book's answer, renamed as an attachment.
	rec = get(url.Values{"filename": {p}, "format": {"epub"}})
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "application/epub+zip" {
		t.Fatalf("epub: %d %s %q", rec.Code, rec.Header().Get("Content-Type"), rec.Body.String())
	}
	if cd := rec.Header().Get("Content-Disposition"); cd != `attachment; filename="notes.epub"` {
		t.Errorf("epub Content-Disposition %q", cd)
	}

	if rec := get(url.Values{"filename": {p}, "format": {"nope"}}); rec.Code != http.StatusBadRequest {
		t.Errorf("unknown format: %d", rec.Code)
	}
	if rec := get(url.Values{"filename": {"missing.org"}, "format": {"txt"}}); rec.Code != http.StatusNotFound {
		t.Errorf("unknown file: %d", rec.Code)
	}
}

func TestInFileQuery(t *testing.T) {
	if got := inFileQuery(`/a b/x's.org`); got != `InFile('^/a b/x.s.org$')` {
		t.Fatalf("%s", got)
	}
}
