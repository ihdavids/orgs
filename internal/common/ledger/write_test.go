package ledger

import (
	"strings"
	"testing"
	"time"
)

const ledgerFile = `2026/01/02 * Grocer
    Expenses:Food                            $45.50
    Assets:Bank

2026/01/09 * Landlord  ; :home:
    Expenses:Rent                         $1,200.00
    Assets:Bank
`

func TestLayoutLearned(t *testing.T) {
	j := ParseText("b.ledger", ledgerFile, Options{Now: now})
	l := LayoutOf(ledgerFile, "ledger", j)
	if l.DateSep != "/" || l.Indent != "    " || l.AmountEnd != 51 || l.Commodity != "$" {
		t.Errorf("%+v", l)
	}
}

func TestFormatTxn(t *testing.T) {
	j := ParseText("b.ledger", ledgerFile, Options{Now: now})
	l := LayoutOf(ledgerFile, "ledger", j)
	lines, err := FormatTxn(NewTxn{Date: "2026-01-05", Status: "*", Payee: "Cafe", Tags: []string{"treat"},
		Postings: []NewPosting{{Account: "Expenses:Food", Amount: "4.25+1.5"}, {Account: "Assets:Bank"}}}, l, j.Styles)
	if err != nil {
		t.Fatal(err)
	}
	want := "2026/01/05 * Cafe  ; :treat:\n    Expenses:Food                             $5.75\n    Assets:Bank"
	if got := strings.Join(lines, "\n"); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	// It reads back and balances.
	if jj := ParseText("x.ledger", strings.Join(lines, "\n"), Options{Now: now}); len(jj.Problems) > 0 {
		t.Error(problemsOf(jj))
	}

	bl, err := FormatTxn(NewTxn{Date: "2026-01-05", Payee: "Cafe", Narration: "latte", Links: []string{"r1"}, Meta: map[string]string{"desc": `CAFE "X"`},
		Postings: []NewPosting{{Account: "Expenses:Food", Amount: "4.25"}, {Account: "Assets:Bank", Amount: "-4.25"}}},
		Layout{Dialect: "beancount", DateSep: "-", Indent: "  ", AmountEnd: 40, Commodity: "CAD"}, Styles{})
	if err != nil {
		t.Fatal(err)
	}
	want = "2026-01-05 * \"Cafe\" \"latte\" ^r1\n  desc: \"CAFE \\\"X\\\"\"\n  Expenses:Food                 4.25 CAD\n  Assets:Bank                  -4.25 CAD"
	if got := strings.Join(bl, "\n"); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	hl, _ := FormatTxn(NewTxn{Date: "2026-01-05", Payee: "Cafe", Narration: "latte", Postings: []NewPosting{{Account: "A", Amount: "1 EUR"}, {Account: "B"}}},
		Layout{Dialect: "hledger", DateSep: "-", Indent: "  ", AmountEnd: 20}, Styles{})
	if hl[0] != "2026-01-05 Cafe | latte" {
		t.Errorf("hledger head %q", hl[0])
	}
	if _, err := FormatTxn(NewTxn{Date: "2026-01-05", Payee: "x", Postings: []NewPosting{{Account: "A"}, {Account: "B"}}}, l, nil); err == nil {
		t.Error("two elided postings should be refused")
	}
}

func TestParseInput(t *testing.T) {
	ss := Styles{"$": {Prefix: true, Precision: 2}}
	for in, want := range map[string]string{
		"12.5": "$12.50", "$12.50": "$12.50", "-$5": "$-5.00", "40+5.50": "$45.50", "$40+5.50": "$45.50",
		"(3*4.25)": "$12.75", "10 CAD": "10 CAD", "-12/4": "$-3.00",
	} {
		a, err := ParseInput(in, "$", ss)
		if err != nil {
			t.Errorf("%s: %v", in, err)
			continue
		}
		if got := ss.Format(a.Commodity, a.Q); got != want {
			t.Errorf("%s: got %s want %s", in, got, want)
		}
	}
}

func TestInsertInDateOrder(t *testing.T) {
	j := ParseText("b.ledger", ledgerFile, Options{Now: now})
	lines := strings.Split(strings.TrimRight(ledgerFile, "\n"), "\n")
	d := func(s string) time.Time { x, _ := time.Parse("2006-01-02", s); return x }
	if at := InsertAfter(j, "b.ledger", lines, d("2026-01-05"), 0, 0); at != 3 {
		t.Errorf("between: after %d", at)
	}
	if at := InsertAfter(j, "b.ledger", lines, d("2026-02-01"), 0, 0); at != 7 {
		t.Errorf("last: after %d", at)
	}
	if at := InsertAfter(j, "b.ledger", lines, d("2025-12-01"), 0, 0); at != 0 {
		t.Errorf("first: after %d", at)
	}
	out, first := Splice(lines, 3, []string{"2026/01/05 x", "    A  $1", "    B"})
	if first != 5 || out[3] != "" || out[4] != "2026/01/05 x" || out[7] != "" || out[8] != "2026/01/09 * Landlord  ; :home:" {
		t.Errorf("splice %d:\n%s", first, strings.Join(out, "\n"))
	}
	out, _ = Splice(lines, 0, []string{"2025/12/01 x", "    A  $1", "    B"})
	if out[0] != "2025/12/01 x" || out[3] != "" {
		t.Errorf("splice at top:\n%s", strings.Join(out, "\n"))
	}
}

func TestSetStatus(t *testing.T) {
	cases := []struct{ in, status, dialect string; header bool; want string }{
		{"2026/01/02 Grocer", "*", "ledger", true, "2026/01/02 * Grocer"},
		{"2026/01/02 * Grocer", "", "ledger", true, "2026/01/02 Grocer"},
		{"2026/01/02 ! Grocer", "*", "ledger", true, "2026/01/02 * Grocer"},
		{`2026-01-02 * "Grocer" "x"`, "!", "beancount", true, `2026-01-02 ! "Grocer" "x"`},
		{`2026-01-02 ! "Grocer"`, "", "beancount", true, `2026-01-02 txn "Grocer"`},
		{"    Assets:Bank      $5", "*", "ledger", false, "    * Assets:Bank    $5"},
		{"    * Assets:Bank    $5", "", "ledger", false, "    Assets:Bank      $5"},
	}
	for _, c := range cases {
		got, err := SetStatus(c.in, c.status, c.dialect, c.header)
		if err != nil || got != c.want {
			t.Errorf("%q %q: got %q (%v) want %q", c.in, c.status, got, err, c.want)
		}
	}
}

func TestIndexAndTemplate(t *testing.T) {
	j := ParseText("b.ledger", ledgerFile+"\n2026/01/20 Grocer\n    Expenses:Food   $50.00\n    Assets:Bank\n", Options{Now: now})
	idx := BuildIndex(j)
	if idx.Commodity != "$" || idx.Accounts[0].Name != "Assets:Bank" || idx.Accounts[0].Count != 3 {
		t.Errorf("accounts %+v", idx.Accounts)
	}
	if idx.Payees[0].Name != "Grocer" || idx.Payees[0].Count != 2 || idx.Payees[0].Account != "Expenses:Food" || idx.Payees[0].Amount != "$50.00" {
		t.Errorf("payees %+v", idx.Payees)
	}
	if len(idx.Tags) != 1 || idx.Tags[0] != "home" {
		t.Errorf("tags %v", idx.Tags)
	}
	tpl, ok := Template(j, "grocer", time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC))
	if !ok || tpl.Date != "2026-02-01" || tpl.Postings[0].Amount != "$50.00" || tpl.Postings[1].Amount != "" {
		t.Errorf("template %+v", tpl)
	}
}

func TestCsvImport(t *testing.T) {
	j := ParseText("b.ledger", ledgerFile+"\n2026/01/20 Safeway\n    ; desc: POS PURCHASE SAFEWAY #4521\n    Expenses:Groceries   $50.00\n    Assets:Bank\n", Options{Now: now})
	csvText := "Date,Description,Debit,Credit,Balance\n" +
		"01/20/2026,POS PURCHASE SAFEWAY #4521,50.00,,100.00\n" +
		"01/22/2026,POS PURCHASE SAFEWAY #4533 VANCOUVER,12.30,,87.70\n" +
		"01/23/2026,PAYROLL ACME CORP,,2000.00,2087.70\n" +
		"01/24/2026,NETFLIX.COM 866-579,16.99,,2070.71\n" +
		"01/25/2026,MONTHLY FEE,4.00,,2066.71\n"
	rules, err := ParseCsvRules("account1 Assets:Bank\nif PAYROLL\n  account2 Income:Salary\n  description Acme payroll\n\nif MONTHLY FEE\n  skip\n")
	if err != nil {
		t.Fatal(err)
	}
	rows, err := ImportCsv(csvText, rules, j, ImportOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 4 {
		t.Fatalf("%d rows: %+v", len(rows), rows)
	}
	if !rows[0].Duplicate || rows[0].DupLine != 9 {
		t.Errorf("duplicate: %+v", rows[0])
	}
	if rows[1].Txn.Payee != "Safeway" || rows[1].Txn.Postings[1].Account != "Expenses:Groceries" || rows[1].From != "learned" || rows[1].Txn.Postings[0].Amount != "$-12.30" {
		t.Errorf("learned: %+v", rows[1])
	}
	if rows[2].Txn.Payee != "Acme payroll" || rows[2].Txn.Postings[1].Account != "Income:Salary" || rows[2].From != "rule" || rows[2].Amount != "$2,000.00" {
		t.Errorf("rule: %+v", rows[2])
	}
	if rows[3].Txn.Postings[1].Account != "Expenses:Unknown" || rows[3].Txn.Payee != "Netflix.com 866-579" {
		t.Errorf("unknown: %+v", rows[3].Txn)
	}
	lines, err := FormatTxn(rows[1].Txn, LayoutOf(ledgerFile, "ledger", j), j.Styles)
	if err != nil {
		t.Fatal(err)
	}
	if lines[1] != "    ; desc: POS PURCHASE SAFEWAY #4533 VANCOUVER" {
		t.Errorf("desc kept: %q", lines)
	}
}

func TestMatchAccounts(t *testing.T) {
	names := []string{"Assets:Bank:Chequing", "Expenses:Food:Groceries", "Expenses:Gifts", "Expenses:Food:Restaurants", "Liabilities:Visa"}
	for q, want := range map[string]string{"ex:gro": "Expenses:Food:Groceries", "ex gro": "Expenses:Food:Groceries", "groc": "Expenses:Food:Groceries",
		"rest": "Expenses:Food:Restaurants", "visa": "Liabilities:Visa", "ex:gi": "Expenses:Gifts", "chq": "", "bank": "Assets:Bank:Chequing"} {
		got := MatchAccounts(q, names)
		first := ""
		if len(got) > 0 {
			first = got[0]
		}
		if first != want {
			t.Errorf("%q: %v", q, got)
		}
	}
}

// A transaction read and written back unchanged is what it was: an edit
// that changes nothing must change nothing.
func TestRoundTrip(t *testing.T) {
	cases := []struct{ file, text string }{
		{"r.ledger", "2026/01/05 * (12) Cafe  ; :treat:\n    ; desc: CAFE 123\n    Expenses:Food                             $5.75  ; latte\n    Assets:Bank"},
		{"r.beancount", "2026-01-01 open Expenses:Food\n2026-01-01 open Assets:Bank\n\n2026-01-05 * \"Cafe\" \"latte\" #treat ^r1\n  desc: \"CAFE 123\"\n  Expenses:Food                 5.75 CAD\n    item: \"latte\"\n  Assets:Bank"},
	}
	for _, c := range cases {
		j := ParseText(c.file, c.text, Options{Now: now})
		if len(j.Problems) > 0 {
			t.Fatal(problemsOf(j))
		}
		tx := j.Transactions[len(j.Transactions)-1]
		lines := strings.Split(c.text, "\n")
		l := LayoutOf(c.text, DialectOf(c.file), j)
		out, err := FormatTxn(TxnOf(j, tx, time.Time{}), l, j.Styles)
		if err != nil {
			t.Fatal(err)
		}
		want := strings.Join(lines[tx.Line-1:tx.EndLine], "\n")
		if got := strings.Join(out, "\n"); got != want {
			t.Errorf("%s:\n got\n%s\nwant\n%s", c.file, got, want)
		}
	}
}

func TestUnknownCommodityKeepsDecimals(t *testing.T) {
	j := ParseText("b.ledger", ledgerFile, Options{Now: now})
	l := LayoutOf(ledgerFile, "ledger", j)
	lines, err := FormatTxn(NewTxn{Date: "2026-01-05", Payee: "x", Postings: []NewPosting{{Account: "Expenses:A", Amount: "18.40 EUR"}, {Account: "Assets:Bank"}}}, l, j.Styles)
	if err != nil || !strings.HasSuffix(lines[1], "18.40 EUR") {
		t.Errorf("%q %v", lines, err)
	}
}

func TestTemplateOfAnImport(t *testing.T) {
	j := ParseText("b.ledger", "2026/01/05 * Starbucks\n    ; desc: STARBUCKS 123\n    Assets:Bank   $-5.75\n    Expenses:Coffee\n", Options{Now: now})
	tpl, _ := Template(j, "Starbucks", now)
	if tpl.Postings[0].Account != "Expenses:Coffee" || tpl.Postings[0].Amount != "$5.75" || tpl.Postings[1].Amount != "" || tpl.Meta != nil {
		t.Errorf("%+v", tpl)
	}
}
