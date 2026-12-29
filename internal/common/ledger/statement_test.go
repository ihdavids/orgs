package ledger

import (
	"strings"
	"testing"
	"time"
)

const ofxSgml = "OFXHEADER:100\nDATA:OFXSGML\nVERSION:102\nCHARSET:1252\n\n<OFX><BANKMSGSRSV1><STMTTRNRS><STMTRS><CURDEF>CAD\n" +
	"<BANKACCTFROM><BANKID>004<ACCTID>12345678<ACCTTYPE>CHECKING</BANKACCTFROM>\n" +
	"<BANKTRANLIST><DTSTART>20261201<DTEND>20261215\n" +
	"<STMTTRN><TRNTYPE>POS<DTPOSTED>20261203120000[-5:EST]<TRNAMT>-45.10<FITID>A1<NAME>SAFEWAY #4533<MEMO>VANCOUVER</STMTTRN>\n" +
	"<STMTTRN><TRNTYPE>DIRECTDEP<DTPOSTED>20261205<TRNAMT>3100.00<FITID>A2<NAME>ACME PAYROLL</STMTTRN>\n" +
	"<STMTTRN><TRNTYPE>POS<DTPOSTED>20261206<TRNAMT>-4,50<FITID>A3<NAME>CAF\xc9 OLE</STMTTRN>\n" +
	"<STMTTRN><TRNTYPE>POS<DTPOSTED>20261206<TRNAMT>-4.50<FITID>A3<NAME>CAF\xc9 OLE</STMTTRN>\n" +
	"</BANKTRANLIST><LEDGERBAL><BALAMT>1250.40<DTASOF>20261215</LEDGERBAL></STMTRS></STMTTRNRS></BANKMSGSRSV1></OFX>\n"

const ofxXml = `<?xml version="1.0" encoding="UTF-8"?>
<?OFX OFXHEADER="200" VERSION="220"?>
<OFX><CREDITCARDMSGSRSV1><CCSTMTTRNRS><CCSTMTRS><CURDEF>USD</CURDEF>
<CCACCTFROM><ACCTID>4111</ACCTID></CCACCTFROM>
<BANKTRANLIST><STMTTRN><TRNTYPE>DEBIT</TRNTYPE><DTPOSTED>20261210</DTPOSTED><TRNAMT>-12.99</TRNAMT><FITID>X9</FITID><NAME>NETFLIX.COM</NAME></STMTTRN></BANKTRANLIST>
</CCSTMTRS></CCSTMTTRNRS></CREDITCARDMSGSRSV1></OFX>`

const camt053 = `<?xml version="1.0" encoding="UTF-8"?>
<Document xmlns="urn:iso:std:iso:20022:tech:xsd:camt.053.001.08"><BkToCstmrStmt><Stmt><Id>S1</Id>
<Acct><Id><IBAN>DE89370400440532013000</IBAN></Id><Ccy>EUR</Ccy></Acct>
<Bal><Tp><CdOrPrtry><Cd>CLBD</Cd></CdOrPrtry></Tp><Amt Ccy="EUR">930.00</Amt><CdtDbtInd>CRDT</CdtDbtInd><Dt><Dt>2026-12-15</Dt></Dt></Bal>
<Ntry><Amt Ccy="EUR">70.00</Amt><CdtDbtInd>DBIT</CdtDbtInd><Sts><Cd>BOOK</Cd></Sts><BookgDt><Dt>2026-12-02</Dt></BookgDt><AcctSvcrRef>R-1</AcctSvcrRef>
<NtryDtls><TxDtls><RltdPties><Cdtr><Pty><Nm>Stadtwerke</Nm></Pty></Cdtr></RltdPties><RmtInf><Ustrd>Strom Dezember</Ustrd></RmtInf></TxDtls></NtryDtls></Ntry>
<Ntry><Amt Ccy="EUR">1000.00</Amt><CdtDbtInd>CRDT</CdtDbtInd><Sts>BOOK</Sts><BookgDt><Dt>2026-12-01</Dt></BookgDt><AcctSvcrRef>R-2</AcctSvcrRef>
<NtryDtls><TxDtls><RltdPties><Dbtr><Nm>Arbeitgeber GmbH</Nm></Dbtr></RltdPties></TxDtls></NtryDtls></Ntry>
<Ntry><Amt Ccy="EUR">5.00</Amt><CdtDbtInd>DBIT</CdtDbtInd><Sts><Cd>PDNG</Cd></Sts><BookgDt><Dt>2026-12-14</Dt></BookgDt><AddtlNtryInf>Kontofuehrung</AddtlNtryInf></Ntry>
</Stmt></BkToCstmrStmt></Document>`

func TestParseOFX(t *testing.T) {
	sts, err := ParseStatements("bank.ofx", ofxSgml)
	if err != nil || len(sts) != 1 {
		t.Fatal(err, len(sts))
	}
	st := sts[0]
	if st.AccountId != "12345678" || st.Kind != "checking" || st.Currency != "CAD" || st.Balance != "1250.40" || st.From != "2026-12-01" {
		t.Errorf("%s", dump(t, st))
	}
	if len(st.Txns) != 4 || st.Txns[0].Date != "2026-12-03" || st.Txns[0].AmountText != "-45.10" || st.Txns[0].Description != "SAFEWAY #4533 VANCOUVER" {
		t.Errorf("%s", dump(t, st.Txns))
	}
	if st.Txns[2].Payee != "CAFÉ OLE" || st.Txns[2].AmountText != "-4.50" {
		t.Errorf("cp1252 or comma decimals: %s", dump(t, st.Txns[2]))
	}
	cc, err := ParseOFX(ofxXml)
	if err != nil || cc[0].Kind != "creditcard" || cc[0].Txns[0].Ref != "X9" || cc[0].Currency != "USD" {
		t.Errorf("%v %s", err, dump(t, cc))
	}
}

func TestParseCamt(t *testing.T) {
	if StatementFormat("x.xml", camt053) != "camt" {
		t.Fatal("not seen as camt")
	}
	sts, err := ParseStatements("x.xml", camt053)
	if err != nil {
		t.Fatal(err)
	}
	st := sts[0]
	if st.AccountId != "DE89370400440532013000" || st.Balance != "930.00" || len(st.Txns) != 3 {
		t.Fatalf("%s", dump(t, st))
	}
	if x := st.Txns[0]; x.AmountText != "-70.00" || x.Payee != "Stadtwerke" || x.Memo != "Strom Dezember" || x.Ref != "R-1" {
		t.Errorf("%s", dump(t, x))
	}
	if x := st.Txns[1]; x.AmountText != "1000.00" || x.Payee != "Arbeitgeber GmbH" {
		t.Errorf("%s", dump(t, x))
	}
	if !st.Txns[2].Pending || st.Txns[2].Description != "Kontofuehrung" {
		t.Errorf("%s", dump(t, st.Txns[2]))
	}
}

const learnJournal = `2026/11/03 * Safeway
    ; desc: SAFEWAY #4533 VANCOUVER
    Expenses:Food:Groceries    $52.10
    Assets:Bank:Chequing

2026/11/05 * Acme Payroll
    ; ref: A0
    Assets:Bank:Chequing    $3,100.00
    Income:Salary

2026/11/10 * Cafe Ole
    Expenses:Food:Coffee    $4.25
    Assets:Bank:Chequing

2026/11/12 * Cafe Ole
    Expenses:Food:Coffee    $3.95
    Assets:Bank:Chequing

2026/12/05 * Acme Payroll
    ; ref: A2
    Assets:Bank:Chequing    $3,100.00
    Income:Salary
`

func TestImportStatement(t *testing.T) {
	j := ParseText("home.ledger", learnJournal, Options{Now: time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)})
	sts, _ := ParseOFX(ofxSgml)
	rules, _ := ParseCsvRules("if NETFLIX\n  account2 Expenses:Streaming\n")
	rows := ImportStatement(sts[0], rules, j, ImportOptions{Account: "Assets:Bank:Chequing"})
	if len(rows) != 4 {
		t.Fatalf("%s", dump(t, rows))
	}
	by := map[string]ImportRow{}
	for _, r := range rows {
		by[r.Ref] = r
	}
	safe := by["A1"]
	if safe.Txn.Postings[1].Account != "Expenses:Food:Groceries" || safe.Txn.Payee != "Safeway" || safe.From != "learned" || safe.Txn.Meta[RefTag] != "A1" {
		t.Errorf("safeway: %s", dump(t, safe))
	}
	if pay := by["A2"]; !pay.Duplicate || pay.DupWhy != "same bank id" {
		t.Errorf("payroll should be known by its id: %s", dump(t, pay))
	}
	coffee := 0
	for _, r := range rows {
		if r.Ref == "A3" {
			coffee++
			if r.Txn.Postings[1].Account != "Expenses:Food:Coffee" {
				t.Errorf("coffee: %s", dump(t, r))
			}
		}
	}
	if coffee != 2 || !rows[len(rows)-1].Duplicate && !rows[len(rows)-2].Duplicate {
		t.Errorf("a line twice in one file is a duplicate the second time: %s", dump(t, rows))
	}
	chk := CheckStatement(sts[0], rows, j, "Assets:Bank:Chequing")
	if chk == nil || chk.Ok {
		t.Errorf("the journal has no opening balance, so it cannot agree: %s", dump(t, chk))
	}
}

func TestRuleFor(t *testing.T) {
	r := RuleFor("POS PURCHASE SAFEWAY #4533 VANCOUVER", "Expenses:Food:Groceries", "Safeway")
	if !strings.HasPrefix(r, "if safeway.*vancouver\n") || !strings.Contains(r, "  account2 Expenses:Food:Groceries\n") {
		t.Errorf("%q", r)
	}
	rules, err := ParseCsvRules(r)
	if err != nil || len(rules.Ifs) != 1 || rules.Ifs[0].set["description"] != "Safeway" {
		t.Errorf("%v %s", err, dump(t, rules))
	}
}

func TestStatementAccount(t *testing.T) {
	j := ParseText("a.ledger", "account Assets:Bank:Chequing  ; number: 1234-5678\naccount Liabilities:Visa\n    ; card: ****4111\n", Options{})
	if a := StatementAccount(j, BankStatement{AccountId: "12345678"}); a != "Assets:Bank:Chequing" {
		t.Errorf("chequing: %q", a)
	}
	if a := StatementAccount(j, BankStatement{AccountId: "4500000000004111"}); a != "Liabilities:Visa" {
		t.Errorf("visa: %q", a)
	}
	b := ParseText("a.beancount", "2020-01-01 open Assets:DE:Giro EUR\n  iban: \"DE89 3704 0044 0532 0130 00\"\n", Options{})
	if a := StatementAccount(b, BankStatement{AccountId: "DE89370400440532013000"}); a != "Assets:DE:Giro" {
		t.Errorf("giro: %q %v", a, b.AccountMeta)
	}
}

// A bad pattern is reported on its own line, not where its block ends.
func TestRulesErrorLine(t *testing.T) {
	_, err := ParseCsvRules("skip 1\nif (\n  account2 X\n\nif ok\n  account2 Y\n")
	if err == nil || !strings.HasPrefix(err.Error(), "line 2:") {
		t.Errorf("%v", err)
	}
	_, err = ParseCsvRules("if fine\n[bad\n  account2 X\n")
	if err == nil || !strings.HasPrefix(err.Error(), "line 2:") {
		t.Errorf("%v", err)
	}
}
