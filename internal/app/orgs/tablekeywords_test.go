package orgs

import (
	"reflect"
	"strings"
	"testing"

	"github.com/ihdavids/go-org/org"
	"github.com/ihdavids/orgs/internal/common"
)

func TestTableKeywords(t *testing.T) {
	lines := strings.Split(`* H
Some text.
  #+NAME: sales
  #+PLOT: ind:1 deps:(2)
  | a | b |
  | 1 | 2 |`, "\n")
	got := tableKeywordsAbove(lines, 4)
	if !reflect.DeepEqual(got, map[string]string{"NAME": "sales", "PLOT": "ind:1 deps:(2)"}) {
		t.Fatalf("read: %v", got)
	}
	// Add two, replace one, remove one: only keyword lines change.
	out, start := setTableKeywords(append([]string{}, lines...), 4, "  ", map[string]string{
		"colfmt": "$2=money($)", "TBLVALID": "$1=a,b", "PLOT": "", "NAME": "ignored",
	})
	want := []string{"* H", "Some text.", "  #+COLFMT: $2=money($)", "  #+TBLVALID: $1=a,b", "  #+NAME: sales", "  | a | b |", "  | 1 | 2 |"}
	if !reflect.DeepEqual(out, want) || start != 5 {
		t.Fatalf("write: start %d\n%s", start, strings.Join(out, "\n"))
	}
	if kw := tableKeywordsAbove(out, start); kw["COLFMT"] != "$2=money($)" || kw["TBLVALID"] != "$1=a,b" || kw["NAME"] != "sales" {
		t.Fatalf("read back: %v", kw)
	}
	// Replacing keeps the place; a table at the top of a file has no run.
	out2, start2 := setTableKeywords(out, start, "  ", map[string]string{"COLFMT": "$2=percent(1)"})
	if out2[2] != "  #+COLFMT: $2=percent(1)" || start2 != 5 {
		t.Fatalf("replace: %v", out2)
	}
	if kw := tableKeywordsAbove([]string{"| a |"}, 0); len(kw) != 0 {
		t.Fatalf("top of file: %v", kw)
	}
	// A block end above is not a keyword of the table.
	if kw := tableKeywordsAbove([]string{"#+END_SRC", "| a |"}, 1); len(kw) != 0 {
		t.Fatalf("block end: %v", kw)
	}

	// The table keeps its name through go-org's parse.
	text := strings.Join(out, "\n") + "\n"
	f := parseOrgText(t, text)
	if refs := collectFileTables(f); len(refs) != 1 || refs[0].Name != "sales" {
		t.Fatalf("name lost after writing keywords: %+v", refs)
	}
}

func parseOrgText(t *testing.T, text string) *common.OrgFile {
	t.Helper()
	doc := org.New().Silent().Parse(strings.NewReader(text), "kw.org")
	return &common.OrgFile{Filename: "kw.org", Doc: doc}
}

func TestNameAbovePlotLine(t *testing.T) {
	f := parseOrgText(t, "* H\n#+NAME: dose\n#+PLOT: ind:1 deps:(2)\n#+CAPTION: x\n| a | b |\n| 1 | 2 |\n")
	repairTableNames(f.Doc)
	if refs := collectFileTables(f); len(refs) != 1 || refs[0].Name != "dose" {
		t.Fatalf("the table lost its name to the #+PLOT: line: %+v", refs)
	}
}
