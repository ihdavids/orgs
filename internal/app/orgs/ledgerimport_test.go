package orgs

import (
	"encoding/base64"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const ledgerImportBook = `account Assets:Bank:Chequing
    ; number: 12345678

2026/11/03 * Safeway
    ; desc: SAFEWAY #4533 VANCOUVER
    Expenses:Food:Groceries    $52.10
    Assets:Bank:Chequing

2026/11/05 * Acme Payroll
    ; ref: A2
    Assets:Bank:Chequing    $3,100.00
    Income:Salary
`

const ledgerImportOfx = "OFXHEADER:100\nDATA:OFXSGML\n\n<OFX><BANKMSGSRSV1><STMTTRNRS><STMTRS><CURDEF>CAD\n" +
	"<BANKACCTFROM><BANKID>004<ACCTID>12345678<ACCTTYPE>CHECKING</BANKACCTFROM><BANKTRANLIST>\n" +
	"<STMTTRN><TRNTYPE>POS<DTPOSTED>20261203<TRNAMT>-45.10<FITID>A1<NAME>SAFEWAY #4533<MEMO>VANCOUVER</STMTTRN>\n" +
	"<STMTTRN><TRNTYPE>DIRECTDEP<DTPOSTED>20261105<TRNAMT>3100.00<FITID>A2<NAME>ACME PAYROLL</STMTTRN>\n" +
	"</BANKTRANLIST><LEDGERBAL><BALAMT>3002.80<DTASOF>20261215</LEDGERBAL></STMTRS></STMTTRNRS></BANKMSGSRSV1></OFX>\n"

func TestLedgerImportOfxRulesDocuments(t *testing.T) {
	paths := ledgerOn(t, map[string]string{"money.org": ledgerOrg})
	dir := filepath.Dir(paths["money.org"])
	book := filepath.Join(dir, "book.ledger")
	os.WriteFile(book, []byte(ledgerImportBook), 0644)

	ans := ledgerPost(t, PostLedgerImport, map[string]interface{}{"Source": "book.ledger", "Name": "dec.ofx", "Text": ledgerImportOfx})
	if ans["Ok"] != true || ans["Format"] != "ofx" || ans["Account"] != "Assets:Bank:Chequing" {
		t.Fatalf("%v", ans)
	}
	rows := ans["Rows"].([]interface{})
	pay, safe := rows[0].(map[string]interface{}), rows[1].(map[string]interface{})
	if pay["Duplicate"] != true || pay["DupWhy"] != "same bank id" {
		t.Errorf("payroll: %v", pay)
	}
	post := safe["Txn"].(map[string]interface{})["Postings"].([]interface{})
	if post[1].(map[string]interface{})["Account"] != "Expenses:Food:Groceries" || safe["From"] != "learned" {
		t.Errorf("safeway: %v", safe)
	}
	chk := ans["Check"].(map[string]interface{})
	if chk["Ok"] != true {
		t.Errorf("the closing balance should agree once Safeway is written: %v", chk)
	}

	// Always do this: a rule, then the rule wins.
	ans = ledgerPost(t, PostLedgerRulesLearn, map[string]interface{}{"File": "bank/chequing.rules", "Description": "SAFEWAY #4533 VANCOUVER", "Account": "Expenses:Food:Market", "Payee": "Safeway"})
	if ans["Ok"] != true || !strings.Contains(readText(t, filepath.Join(dir, "bank", "chequing.rules")), "if safeway.*vancouver\n  account2 Expenses:Food:Market\n") {
		t.Fatalf("%v", ans)
	}
	again := ledgerPost(t, PostLedgerRulesLearn, map[string]interface{}{"File": "bank/chequing.rules", "Description": "SAFEWAY #4533 VANCOUVER", "Account": "Expenses:Food:Market", "Payee": "Safeway"})
	if again["Already"] != true {
		t.Errorf("twice: %v", again)
	}
	ans = ledgerPost(t, PostLedgerImport, map[string]interface{}{"Source": "book.ledger", "Name": "dec.ofx", "Text": ledgerImportOfx, "RulesFile": "bank/chequing.rules"})
	safe = ans["Rows"].([]interface{})[1].(map[string]interface{})
	if safe["From"] != "rule" {
		t.Errorf("rule: %v", safe)
	}
	if ans := ledgerPost(t, PostLedgerRulesSave, map[string]interface{}{"File": "bank/x.rules", "Text": "if (unclosed\n  account2 X\n"}); ans["Ok"] != false {
		t.Errorf("bad rules saved: %v", ans)
	}
	if ans := ledgerPost(t, PostLedgerRulesSave, map[string]interface{}{"File": "../x.rules", "Text": "skip 1\n"}); ans["Ok"] != false {
		t.Errorf("outside the org dirs: %v", ans)
	}

	// A receipt on the Safeway transaction (line 4).
	ans = ledgerPost(t, PostLedgerDocument, map[string]interface{}{"File": book, "Line": 4, "Payee": "Safeway", "Key": "receipt",
		"Name": "IMG 1.jpg", "Data": base64.StdEncoding.EncodeToString([]byte("jpeg"))})
	if ans["Ok"] != true || ans["Link"] != "documents/Expenses/Food/Groceries/2026-11-03.IMG 1.jpg" {
		t.Fatalf("%v", ans)
	}
	if got := readText(t, book); !strings.Contains(got, "2026/11/03 * Safeway\n    ; desc: SAFEWAY #4533 VANCOUVER\n    ; receipt: documents/Expenses/Food/Groceries/2026-11-03.IMG 1.jpg\n    Expenses:Food:Groceries") {
		t.Errorf("%s", got)
	}
	w := httptest.NewRecorder()
	RequestLedgerDocuments(w, httptest.NewRequest("GET", "/?account=Expenses", nil))
	if b := w.Body.String(); !strings.Contains(b, `"From":"meta"`) || !strings.Contains(b, `"Exists":true`) {
		t.Errorf("%s", b)
	}
	if ans := ledgerPost(t, PostLedgerDocument, map[string]interface{}{"File": book, "Line": 4, "Payee": "Nope", "Data": "eA=="}); ans["Ok"] != false {
		t.Errorf("stale payee: %v", ans)
	}
	// A second receipt goes beside the first, and both are listed.
	ans = ledgerPost(t, PostLedgerDocument, map[string]interface{}{"File": book, "Line": 4, "Payee": "Safeway", "Key": "receipt",
		"Name": "IMG 1.jpg", "Data": base64.StdEncoding.EncodeToString([]byte("jpeg 2"))})
	if got := readText(t, book); ans["Ok"] != true || !strings.Contains(got, "    ; receipt: documents/Expenses/Food/Groceries/2026-11-03.IMG 1.jpg\n    ; receipt-2: documents/Expenses/Food/Groceries/2026-11-03.IMG 1-2.jpg\n") {
		t.Errorf("%v\n%s", ans, got)
	}
	w = httptest.NewRecorder()
	RequestLedgerDocuments(w, httptest.NewRequest("GET", "/?account=Expenses", nil))
	if b := w.Body.String(); !strings.Contains(b, "IMG 1-2.jpg") || strings.Count(b, `"From":"meta"`) != 2 {
		t.Errorf("both receipts: %s", b)
	}
}
