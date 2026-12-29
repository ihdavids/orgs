package orgs

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gorilla/mux"
)

const reportBook = `P 2026/01/01 AAPL $100
P 2026/03/31 AAPL $130

2026/01/01 * Opening
    Assets:Bank:Chequing      $5000
    Equity:Opening

2026/01/02 * Employer
    Assets:Bank:Chequing      $4000
    Income:Salary

2026/01/03 * Landlord
    Expenses:Rent      $1500
    Assets:Bank:Chequing

2026/01/10 * Broker
    Assets:Invest      10 AAPL @ $100
    Assets:Bank:Chequing

2026/02/02 * Employer
    Assets:Bank:Chequing      $4000
    Income:Salary

2026/02/03 * Landlord
    Expenses:Rent      $1500
    Assets:Bank:Chequing

2026/02/09 * Safeway
    Expenses:Food:Groceries     $250
    Assets:Bank:Chequing
`

func reportGet(t *testing.T, kind, query string) map[string]interface{} {
	t.Helper()
	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "/ledger/report/"+kind+"?"+query, nil)
	r = mux.SetURLVars(r, map[string]string{"kind": kind})
	RequestLedgerReport(w, r)
	out := map[string]interface{}{}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatalf("%v\n%s", err, w.Body.String())
	}
	return out
}

func TestLedgerReportsOverHttp(t *testing.T) {
	paths := ledgerOn(t, map[string]string{"budget.org": "#+TITLE: B\n\n#+NAME: budget\n| Account | Monthly |\n|---|---|\n| Expenses:Food | 400 |\n| Expenses:Rent | 1500 |\n"})
	dir := filepath.Dir(paths["budget.org"])
	os.WriteFile(filepath.Join(dir, "book.ledger"), []byte(reportBook), 0644)
	for _, k := range []string{"is", "bs", "cf", "trial", "networth", "holdings", "allocation", "budget", "flow", "calendar", "payees", "recurring", "goals", "commodities", "events", "stats"} {
		ans := reportGet(t, k, "source=book.ledger&period=2026&interval=monthly")
		if ans["Ok"] != true {
			t.Errorf("%s: %v", k, ans)
			continue
		}
		if ans["Org"] == "" {
			t.Errorf("%s: no org", k)
		}
	}
	ans := reportGet(t, "budget", "source=book.ledger&period=feb+2026")
	org := ans["Org"].(string)
	if !strings.Contains(org, "Food") || !strings.Contains(org, "$400 ") || !strings.Contains(org, "62.5%") {
		t.Errorf("budget from the org table:\n%s", org)
	}
	ans = reportGet(t, "nope", "")
	if ans["Ok"] != false {
		t.Errorf("unknown kind")
	}
	// The dashboard answers.
	var d LedgerDashboard
	ledgerGet(t, RequestLedgerDashboard, "/ledger/dashboard?source=book.ledger", &d)
	if !d.Ok || len(d.Series) == 0 {
		t.Errorf("dashboard %+v", d)
	}
}

func TestLedgerBudgetFileAndDynBlock(t *testing.T) {
	paths := ledgerOn(t, map[string]string{"notes.org": "* x\n"})
	dir := filepath.Dir(paths["notes.org"])
	os.WriteFile(filepath.Join(dir, "book.ledger"), []byte(reportBook), 0644)
	ans := ledgerPost(t, PostLedgerBudgetNew, map[string]interface{}{"File": "plan/budget", "Source": "book.ledger", "Months": 3})
	if ans["Ok"] != true {
		t.Fatalf("%v", ans)
	}
	text := readText(t, filepath.Join(dir, "plan", "budget.org"))
	for _, want := range []string{"#+NAME: budget", "| Expenses:Rent", "#+TBLFM: @>$2=vsum(@I..@II);%.2f", "#+BEGIN: ledger :report budget :source book.ledger :period \"this month\"", "#+NAME: goals"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in\n%s", want, text)
		}
	}
	// Again: refused without Force.
	if ans = ledgerPost(t, PostLedgerBudgetNew, map[string]interface{}{"File": "plan/budget"}); ans["Ok"] != false {
		t.Errorf("overwrote")
	}
	// A report file of live blocks.
	ans = ledgerPost(t, PostLedgerReportSave, map[string]interface{}{"File": "fin/2026", "Source": "book.ledger", "Period": "2026", "Kinds": []string{"is", "bs", "holdings"}})
	if ans["Ok"] != true {
		t.Fatalf("%v", ans)
	}
	text = readText(t, filepath.Join(dir, "fin", "2026.org"))
	if !strings.Contains(text, "* Income Statement\n#+BEGIN: ledger :report income :source book.ledger :period 2026 :interval monthly\n| Account") || !strings.Contains(text, "- Saved ::") {
		t.Errorf("report file:\n%s", text)
	}
}

func TestLedgerInvoices(t *testing.T) {
	paths := ledgerOn(t, map[string]string{"work.org": "* Acme project :acme:\n** Design\n:LOGBOOK:\nCLOCK: [2026-03-02 Mon 09:00]--[2026-03-02 Mon 11:20] =>  2:20\n:END:\n** Build\n:LOGBOOK:\nCLOCK: [2026-03-03 Tue 09:00]--[2026-03-03 Tue 13:00] =>  4:00\nCLOCK: [2026-04-03 Fri 09:00]--[2026-04-03 Fri 10:00] =>  1:00\n:END:\n"})
	dir := filepath.Dir(paths["work.org"])
	book := filepath.Join(dir, "book.ledger")
	os.WriteFile(book, []byte(reportBook), 0644)
	ans := ledgerPost(t, PostLedgerInvoiceNew, map[string]interface{}{"Client": "Acme Corp", "Date": "2026-04-01", "Tax": "GST 5%",
		"FromClock": map[string]interface{}{"File": "work.org", "Line": 1, "Period": "mar 2026", "Rate": 100}})
	if ans["Ok"] != true {
		t.Fatalf("%v", ans)
	}
	text := readText(t, filepath.Join(dir, "invoices.org"))
	if !strings.Contains(text, "| Design      | 2.5 |  100 | 250.00 |") || !strings.Contains(text, ":INVOICE:  INV-2026-001") {
		t.Fatalf("invoice:\n%s", text)
	}
	var list struct {
		Ok       bool
		Invoices []struct {
			Id     string
			Total  float64
			Status string
		}
		Next string
	}
	ledgerGet(t, RequestLedgerInvoices, "/ledger/invoices", &list)
	if len(list.Invoices) != 1 || list.Invoices[0].Total != 682.5 || list.Invoices[0].Status != "draft" || list.Next != "INV-2026-002" {
		t.Fatalf("%+v", list)
	}
	ans = ledgerPost(t, PostLedgerInvoicePost, map[string]interface{}{"Id": "INV-2026-001", "Source": "book.ledger"})
	if ans["Ok"] != true || !strings.Contains(readText(t, book), "Assets:Receivable:AcmeCorp") || !strings.Contains(readText(t, book), "Liabilities:Tax:GST") {
		t.Fatalf("%v\n%s", ans, readText(t, book))
	}
	ans = ledgerPost(t, PostLedgerInvoicePaid, map[string]interface{}{"Id": "INV-2026-001", "Source": "book.ledger", "Date": "2026-04-20", "Account": "Assets:Bank:Chequing"})
	if ans["Ok"] != true {
		t.Fatalf("%v", ans)
	}
	ledgerGet(t, RequestLedgerInvoices, "/ledger/invoices", &list)
	if list.Invoices[0].Status != "paid" || !strings.Contains(readText(t, filepath.Join(dir, "invoices.org")), ":PAID:") {
		t.Errorf("%+v\n%s", list, readText(t, filepath.Join(dir, "invoices.org")))
	}
	w := httptest.NewRecorder()
	RequestLedgerInvoice(w, httptest.NewRequest("GET", "/ledger/invoice?id=INV-2026-001&format=html", nil))
	if !strings.Contains(w.Body.String(), "$682.50") || !strings.Contains(w.Body.String(), "GST 5%") {
		t.Errorf("html:\n%s", w.Body.String())
	}
	os.WriteFile("/private/tmp/claude-501/s/334334258739/scratchpad/fin2/invoice.html", w.Body.Bytes(), 0644)
}
