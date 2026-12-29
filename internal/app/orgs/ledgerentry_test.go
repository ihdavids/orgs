package orgs

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func ledgerPost(t *testing.T, h http.HandlerFunc, body interface{}) map[string]interface{} {
	t.Helper()
	b, _ := json.Marshal(body)
	w := httptest.NewRecorder()
	h(w, httptest.NewRequest("POST", "/", strings.NewReader(string(b))))
	out := map[string]interface{}{}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatalf("%v\n%s", err, w.Body.String())
	}
	return out
}

func readText(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestLedgerAddInDateOrder(t *testing.T) {
	paths := ledgerOn(t, map[string]string{"money.org": ledgerOrg})
	dir := filepath.Dir(paths["money.org"])
	book := filepath.Join(dir, "book.ledger")
	os.WriteFile(book, []byte("2026/01/02 * Grocer\n    Expenses:Food                            $45.50\n    Assets:Bank\n\n2026/01/09 * Landlord\n    Expenses:Rent                         $1,200.00\n    Assets:Bank\n"), 0644)

	ans := ledgerPost(t, PostLedgerAdd, map[string]interface{}{"Source": "book.ledger", "Txn": map[string]interface{}{
		"Date": "2026-01-05", "Status": "*", "Payee": "Cafe", "Postings": []map[string]string{{"Account": "Expenses:Food", "Amount": "4+1.75"}, {"Account": "Assets:Bank"}}}})
	if ans["Ok"] != true {
		t.Fatalf("%v", ans)
	}
	want := "2026/01/02 * Grocer\n    Expenses:Food                            $45.50\n    Assets:Bank\n\n2026/01/05 * Cafe\n    Expenses:Food                             $5.75\n    Assets:Bank\n\n2026/01/09 * Landlord\n"
	if got := readText(t, book); !strings.HasPrefix(got, want) {
		t.Errorf("got\n%s", got)
	}
	// Unbalanced: refused, nothing written.
	before := readText(t, book)
	ans = ledgerPost(t, PostLedgerAdd, map[string]interface{}{"Source": "book.ledger", "Txn": map[string]interface{}{
		"Date": "2026-01-06", "Payee": "Bad", "Postings": []map[string]string{{"Account": "A", "Amount": "$1"}, {"Account": "B", "Amount": "$-2"}}}})
	if ans["Ok"] != false || !strings.Contains(ans["Msg"].(string), "does not balance") || readText(t, book) != before {
		t.Errorf("unbalanced: %v", ans)
	}

	// Reconcile: toggle the Cafe line's posting, then the header.
	ans = ledgerPost(t, PostLedgerStatus, map[string]interface{}{"File": book, "Line": 6, "Status": "toggle"})
	if ans["Ok"] != true || !strings.Contains(readText(t, book), "    * Expenses:Food                           $5.75\n") {
		t.Errorf("posting status %v\n%s", ans, readText(t, book))
	}
	ans = ledgerPost(t, PostLedgerStatus, map[string]interface{}{"File": book, "Line": 5, "Status": "toggle"})
	if ans["Ok"] != true || !strings.Contains(readText(t, book), "\n2026/01/05 Cafe\n") {
		t.Errorf("header status %v\n%s", ans, readText(t, book))
	}

	// Replace moves it when the date changes; delete leaves no double gap.
	ans = ledgerPost(t, PostLedgerReplace, map[string]interface{}{"File": book, "Line": 5, "Payee": "Cafe", "Txn": map[string]interface{}{
		"Date": "2026-01-20", "Payee": "Cafe", "Postings": []map[string]string{{"Account": "Expenses:Food", "Amount": "$6"}, {"Account": "Assets:Bank"}}}})
	got := readText(t, book)
	if ans["Ok"] != true || !strings.HasSuffix(got, "    Assets:Bank\n\n2026/01/20 Cafe\n    Expenses:Food                             $6.00\n    Assets:Bank\n") || strings.Contains(got, "\n\n\n") {
		t.Errorf("replace %v\n%s", ans, got)
	}
	ans = ledgerPost(t, PostLedgerReplace, map[string]interface{}{"File": book, "Line": 1, "Payee": "Nope"})
	if ans["Ok"] != false {
		t.Errorf("stale payee accepted: %v", ans)
	}
	ans = ledgerPost(t, PostLedgerReplace, map[string]interface{}{"File": book, "Line": 1, "Payee": "Grocer"})
	if got := readText(t, book); ans["Ok"] != true || !strings.HasPrefix(got, "2026/01/09 * Landlord") {
		t.Errorf("delete %v\n%s", ans, got)
	}
}

func TestLedgerAddToOrgBlockAndNewBeancount(t *testing.T) {
	paths := ledgerOn(t, map[string]string{"money.org": ledgerOrg})
	dir := filepath.Dir(paths["money.org"])
	ans := ledgerPost(t, PostLedgerAdd, map[string]interface{}{"Source": "money.org", "Txn": map[string]interface{}{
		"Date": "2026-02-10", "Payee": "Cafe", "Postings": []map[string]string{{"Account": "Expenses:Food", "Amount": "5"}, {"Account": "Assets:Bank"}}}})
	if ans["Ok"] != true {
		t.Fatalf("%v", ans)
	}
	if got := readText(t, paths["money.org"]); !strings.Contains(got, "    Assets:Bank     $-50.00 = $950.00\n\n2026/02/10 Cafe\n    Expenses:Food   $5.00\n    Assets:Bank\n\n2026/03/01 Landlord") {
		t.Errorf("org block:\n%s", got)
	}

	// A new beancount file: made, the accounts opened, then the payee's
	// template comes back.
	ans = ledgerPost(t, PostLedgerAdd, map[string]interface{}{"Source": "home", "Create": true, "Dialect": "beancount", "Txn": map[string]interface{}{
		"Date": "2026-03-01", "Payee": "Grocer", "Narration": "weekly", "Postings": []map[string]string{{"Account": "Expenses:Food", "Amount": "45.10 CAD"}, {"Account": "Assets:Bank"}}}})
	if ans["Ok"] != true {
		t.Fatalf("%v", ans)
	}
	got := readText(t, filepath.Join(dir, "home.beancount"))
	want := ";; -*- mode: beancount -*-\noption \"title\" \"home\"\n\n2026-03-01 open Assets:Bank\n2026-03-01 open Expenses:Food\n\n2026-03-01 * \"Grocer\" \"weekly\"\n  Expenses:Food"
	if !strings.HasPrefix(got, want) {
		t.Errorf("new beancount:\n%s", got)
	}
	var tpl struct {
		Ok, Found bool
		Txn       struct {
			Date     string
			Payee    string
			Postings []struct{ Account, Amount string }
		}
	}
	ledgerGet(t, RequestLedgerTemplate, "/ledger/template?source=home.beancount&payee=grocer&date=2026-04-01", &tpl)
	if !tpl.Found || tpl.Txn.Date != "2026-04-01" || tpl.Txn.Postings[0].Amount != "45.10 CAD" {
		t.Errorf("template %+v", tpl)
	}
	var idx struct {
		Ok       bool
		Dialect  string
		Payees   []struct{ Name, Account string }
		Accounts []struct{ Name string }
		Targets  []struct{ Name, Dialect string }
	}
	ledgerGet(t, RequestLedgerIndex, "/ledger/index?source=home.beancount", &idx)
	if !idx.Ok || idx.Dialect != "beancount" || idx.Payees[0].Account != "Expenses:Food" || len(idx.Targets) != 2 {
		t.Errorf("index %+v", idx)
	}
	var txs struct {
		Ok           bool
		Total        int
		Transactions []struct {
			Payee  string
			Amount struct{ Text string }
		}
	}
	ledgerGet(t, RequestLedgerTransactions, "/ledger/transactions?q=cafe", &txs)
	if !txs.Ok || txs.Total != 1 || txs.Transactions[0].Amount.Text != "$5.00" {
		t.Errorf("transactions %+v", txs)
	}
}

func TestLedgerImportThenAdd(t *testing.T) {
	paths := ledgerOn(t, map[string]string{"money.org": ledgerOrg})
	dir := filepath.Dir(paths["money.org"])
	os.WriteFile(filepath.Join(dir, "chq.csv.rules"), []byte("account1 Assets:Bank\nif LANDLORD\n  account2 Expenses:Rent\n  description Landlord\n"), 0644)
	ans := ledgerPost(t, PostLedgerImport, map[string]interface{}{"Source": "money.org", "RulesFile": "chq.csv.rules",
		"Csv": "Date,Description,Amount\n2026-03-01,LANDLORD PMT,-800.00\n2026-04-01,LANDLORD PMT,-800.00\n"})
	if ans["Ok"] != true {
		t.Fatalf("%v", ans)
	}
	rows := ans["Rows"].([]interface{})
	if len(rows) != 2 || rows[0].(map[string]interface{})["Duplicate"] != true || rows[1].(map[string]interface{})["Duplicate"] != false {
		t.Fatalf("rows %v", rows)
	}
	txn := rows[1].(map[string]interface{})["Txn"]
	ans = ledgerPost(t, PostLedgerAdd, map[string]interface{}{"Source": "money.org", "Txns": []interface{}{txn}})
	if ans["Ok"] != true || !strings.Contains(readText(t, paths["money.org"]), "2026-04-01 * Landlord  ; desc: LANDLORD PMT") && !strings.Contains(readText(t, paths["money.org"]), "2026/04/01 * Landlord") {
		t.Errorf("%v\n%s", ans, readText(t, paths["money.org"]))
	}
}

// A retry with the same Id writes nothing twice; another Id does.
func TestLedgerAddIdIsWrittenOnce(t *testing.T) {
	old := ledgerAddIdsFile
	ledgerAddIdsFile = func() string { return "" }
	ledgerAddIds = &ledgerAddIdStore{}
	t.Cleanup(func() { ledgerAddIdsFile = old; ledgerAddIds = &ledgerAddIdStore{} })
	paths := ledgerOn(t, map[string]string{"notes.org": "* x\n"})
	book := filepath.Join(filepath.Dir(paths["notes.org"]), "book.ledger")
	os.WriteFile(book, []byte("2026/12/01 * Open\n    Assets:Bank   $100.00\n    Equity:Opening\n"), 0644)
	txn := map[string]interface{}{"Date": "2026-12-22", "Payee": "Safeway", "Postings": []map[string]string{{"Account": "Expenses:Food", "Amount": "12.00"}, {"Account": "Assets:Bank"}}}
	first := ledgerPost(t, PostLedgerAdd, map[string]interface{}{"Source": book, "Txn": txn, "Id": "phone-1"})
	again := ledgerPost(t, PostLedgerAdd, map[string]interface{}{"Source": book, "Txn": txn, "Id": "phone-1"})
	if first["Ok"] != true || again["Ok"] != true || again["Repeat"] != true || first["Repeat"] != nil {
		t.Fatalf("first %v\nagain %v", first, again)
	}
	ledgerPost(t, PostLedgerAdd, map[string]interface{}{"Source": book, "Txn": txn, "Id": "phone-2"})
	if n := strings.Count(readText(t, book), "Safeway"); n != 2 {
		t.Errorf("%d Safeways:\n%s", n, readText(t, book))
	}
	w := httptest.NewRecorder()
	RequestLedgerIndex(w, httptest.NewRequest("GET", "/?source="+book, nil))
	if !strings.Contains(w.Body.String(), `"DecimalMark":"."`) {
		t.Errorf("index: %s", w.Body.String())
	}
}
