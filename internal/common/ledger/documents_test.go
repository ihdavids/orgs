package ledger

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAddMeta(t *testing.T) {
	led := []string{"2026/12/03 * Safeway", "    ; desc: SAFEWAY #4533", "    Expenses:Food    $45.10", "    Assets:Bank", ""}
	got := AddMeta(led, 1, "receipt", "receipts/a b.jpg", Layout{Dialect: "ledger", Indent: "    "})
	if got[2] != "    ; receipt: receipts/a b.jpg" || got[3] != "    Expenses:Food    $45.10" {
		t.Errorf("%q", got)
	}
	again := AddMeta(got, 1, "receipt", "r2.jpg", Layout{Dialect: "ledger", Indent: "    "})
	if len(again) != len(got) || again[2] != "    ; receipt: r2.jpg" {
		t.Errorf("replace: %q", again)
	}
	bean := []string{`2026-12-03 * "Safeway" ""`, `  ref: "A1"`, "  Expenses:Food  45.10 CAD", "  Assets:Bank"}
	got = AddMeta(bean, 1, "document", "x.pdf", Layout{Dialect: "beancount", Indent: "  "})
	if got[2] != `  document: "x.pdf"` || got[3] != "  Expenses:Food  45.10 CAD" {
		t.Errorf("%q", got)
	}
}

func TestDocuments(t *testing.T) {
	dir := t.TempDir()
	main := filepath.Join(dir, "main.beancount")
	src := `option "documents" "docs"
2026-01-01 open Assets:Bank:Chequing
2026-01-01 open Expenses:Food
2026-12-01 document Assets:Bank:Chequing "statements/nov.pdf"
2026-12-03 * "Safeway" ""
  receipt: "receipts/safeway.jpg"
  Expenses:Food  45.10 CAD
  Assets:Bank:Chequing
`
	j := ParseText(main, src, Options{})
	root := DocumentsRoot(j, main, "")
	p := DocumentPath(root, "Assets:Bank:Chequing", time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC), "../2026-12-15 dec/statement.pdf")
	if want := filepath.Join(dir, "docs", "Assets", "Bank", "Chequing", "2026-12-15.statement.pdf"); p != want {
		t.Fatalf("%s != %s", p, want)
	}
	os.MkdirAll(filepath.Dir(p), 0o755)
	os.WriteFile(p, []byte("pdf"), 0o644)
	os.WriteFile(filepath.Join(root, "stray.txt"), []byte("x"), 0o644)
	docs := j.Documents(root, "")
	names := []string{}
	for _, d := range docs {
		names = append(names, d.Date+" "+d.From+" "+d.Name)
	}
	if strings.Join(names, "|") != "2026-12-15 folder 2026-12-15.statement.pdf|2026-12-03 meta safeway.jpg|2026-12-01 directive nov.pdf" {
		t.Errorf("%q", names)
	}
}
