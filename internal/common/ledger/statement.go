package ledger

// Bank statements in the formats banks hand out besides CSV: OFX (1.x,
// the SGML one, and 2.x, XML; QFX and QBO are OFX with Intuit's
// additions) and ISO 20022 CAMT (.052 intraday reports, .053 statements,
// .054 notifications). Each is read into one BankStatement, which goes through
// the same rules, learned categories and duplicate checks as a CSV row.

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"math/big"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

// BankStatement is one account's part of a bank file.
type BankStatement struct {
	Format    string // ofx, camt
	Bank      string `json:",omitempty"` // the bank's id for itself, when it says
	AccountId string `json:",omitempty"` // the account number or IBAN as the bank writes it
	Kind      string `json:",omitempty"` // checking, savings, creditcard...
	Currency  string
	From, To  string `json:",omitempty"` // the period it covers, YYYY-MM-DD
	// The closing balance the bank states, and its day.
	Balance     string `json:",omitempty"`
	BalanceDate string `json:",omitempty"`
	balance     *big.Rat
	Txns        []BankTxn
}

// BankTxn is one line of a statement.
type BankTxn struct {
	Date        string
	Amount      *big.Rat `json:"-"`
	AmountText  string   `json:"Amount"`
	Currency    string
	Description string // what the bank calls it
	Payee       string `json:",omitempty"` // the other party, when the bank names one
	Memo        string `json:",omitempty"`
	// The bank's own id for the line (OFX FITID, CAMT AcctSvcrRef or the
	// end-to-end id): an import keeps it, so the line is never added twice.
	Ref     string `json:",omitempty"`
	Type    string `json:",omitempty"` // DEBIT, CHECK, POS, DIRECTDEP...
	Check   string `json:",omitempty"`
	Pending bool   `json:",omitempty"`
}

// StatementFormat says what a file is by its contents and name: ofx, camt
// or csv.
func StatementFormat(name, text string) string {
	head := strings.ToUpper(strings.TrimSpace(firstBytes(text, 2000)))
	low := strings.ToLower(name)
	switch {
	case strings.HasSuffix(low, ".ofx") || strings.HasSuffix(low, ".qfx") || strings.HasSuffix(low, ".qbo"),
		strings.Contains(head, "OFXHEADER") || strings.Contains(head, "<OFX>"):
		return "ofx"
	case strings.Contains(head, "CAMT.05") || strings.Contains(head, "BKTOCSTMR"):
		return "camt"
	case strings.HasSuffix(low, ".xml") && strings.Contains(head, "<DOCUMENT"):
		return "camt"
	}
	return "csv"
}

func firstBytes(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

// ParseStatements reads an OFX or CAMT file.
func ParseStatements(name, text string) ([]BankStatement, error) {
	switch StatementFormat(name, text) {
	case "ofx":
		return ParseOFX(text)
	case "camt":
		return ParseCamt(text)
	}
	return nil, fmt.Errorf("%s is not OFX or CAMT", name)
}

// ---------------------------------------------------------------------------
// OFX
// ---------------------------------------------------------------------------

var (
	ofxStmtRe = regexp.MustCompile(`(?is)<(STMTRS|CCSTMTRS)>(.*?)</(?:STMTRS|CCSTMTRS)>`)
	ofxTrnRe  = regexp.MustCompile(`(?is)<STMTTRN>(.*?)</STMTTRN>`)
	ofxBlock  = func(name string) *regexp.Regexp {
		return regexp.MustCompile(`(?is)<` + name + `>(.*?)</` + name + `>`)
	}
	ofxBankAcct = ofxBlock("BANKACCTFROM")
	ofxCardAcct = ofxBlock("CCACCTFROM")
	ofxLedger   = ofxBlock("LEDGERBAL")
	ofxTranList = ofxBlock("BANKTRANLIST")
	ofxPayeeAgg = ofxBlock("PAYEE")
)

// ofxField is a leaf element's value: SGML leaves have no closing tag, so
// the value runs to the next tag either way.
func ofxField(block, name string) string {
	re := regexp.MustCompile(`(?is)<` + name + `>([^<]*)`)
	m := re.FindStringSubmatch(block)
	if m == nil {
		return ""
	}
	return ofxText(m[1])
}

func ofxText(s string) string {
	s = strings.TrimSpace(s)
	r := strings.NewReplacer("&amp;", "&", "&lt;", "<", "&gt;", ">", "&quot;", `"`, "&apos;", "'", "&nbsp;", " ")
	return strings.Join(strings.Fields(r.Replace(s)), " ")
}

// latin1 turns bytes that are not UTF-8 (OFX 1.x files often say
// CHARSET:1252) into the characters they stand for.
func latin1(s string) string {
	if utf8.ValidString(s) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if r, ok := cp1252[c]; ok {
			b.WriteRune(r)
		} else {
			b.WriteRune(rune(c))
		}
	}
	return b.String()
}

var cp1252 = map[byte]rune{0x80: '€', 0x82: '‚', 0x84: '„', 0x85: '…', 0x91: '‘', 0x92: '’', 0x93: '“', 0x94: '”', 0x96: '–', 0x97: '—', 0x99: '™'}

// ofxDate reads 20261203120000.000[-5:EST] as a day.
func ofxDate(s string) string {
	s = strings.TrimSpace(s)
	if len(s) < 8 {
		return ""
	}
	t, err := time.Parse("20060102", s[:8])
	if err != nil {
		return ""
	}
	return t.Format("2006-01-02")
}

// ofxAmount reads an OFX amount: a dot or (some banks) a comma for
// decimals, a plus or minus sign.
func ofxAmount(s string) (*big.Rat, error) {
	s = strings.TrimSpace(strings.ReplaceAll(s, " ", ""))
	if strings.Count(s, ",") == 1 && !strings.Contains(s, ".") {
		s = strings.Replace(s, ",", ".", 1)
	}
	s = strings.TrimPrefix(s, "+")
	q, ok := new(big.Rat).SetString(s)
	if !ok {
		return nil, fmt.Errorf("amount %q is not a number", s)
	}
	return q, nil
}

// ParseOFX reads every statement of an OFX/QFX file.
func ParseOFX(text string) ([]BankStatement, error) {
	text = latin1(text)
	out := []BankStatement{}
	cur := ofxField(text, "CURDEF")
	for _, sm := range ofxStmtRe.FindAllStringSubmatch(text, -1) {
		body := sm[2]
		st := BankStatement{Format: "ofx", Currency: firstNonEmpty(ofxField(body, "CURDEF"), cur)}
		if m := ofxBankAcct.FindStringSubmatch(body); m != nil {
			st.Bank = ofxField(m[1], "BANKID")
			st.AccountId = ofxField(m[1], "ACCTID")
			st.Kind = strings.ToLower(ofxField(m[1], "ACCTTYPE"))
		} else if m := ofxCardAcct.FindStringSubmatch(body); m != nil {
			st.AccountId = ofxField(m[1], "ACCTID")
			st.Kind = "creditcard"
		}
		if m := ofxTranList.FindStringSubmatch(body); m != nil {
			st.From, st.To = ofxDate(ofxField(m[1], "DTSTART")), ofxDate(ofxField(m[1], "DTEND"))
		}
		if m := ofxLedger.FindStringSubmatch(body); m != nil {
			if q, err := ofxAmount(ofxField(m[1], "BALAMT")); err == nil {
				st.balance = q
				st.Balance = q.FloatString(2)
				st.BalanceDate = ofxDate(ofxField(m[1], "DTASOF"))
			}
		}
		for _, tm := range ofxTrnRe.FindAllStringSubmatch(body, -1) {
			b := tm[1]
			q, err := ofxAmount(ofxField(b, "TRNAMT"))
			if err != nil {
				return nil, err
			}
			payee := ofxField(b, "NAME")
			if pm := ofxPayeeAgg.FindStringSubmatch(b); pm != nil && payee == "" {
				payee = ofxField(pm[1], "NAME")
			}
			memo := ofxField(b, "MEMO")
			desc := payee
			if desc == "" {
				desc = memo
			} else if memo != "" && !strings.Contains(strings.ToLower(payee), strings.ToLower(memo)) {
				desc = payee + " " + memo
			}
			t := BankTxn{
				Date:   firstNonEmpty(ofxDate(ofxField(b, "DTPOSTED")), ofxDate(ofxField(b, "DTUSER"))),
				Amount: q, AmountText: q.FloatString(2), Currency: firstNonEmpty(ofxField(b, "CURRENCY"), st.Currency),
				Description: desc, Payee: payee, Memo: memo,
				Ref: ofxField(b, "FITID"), Type: strings.ToUpper(ofxField(b, "TRNTYPE")), Check: ofxField(b, "CHECKNUM"),
			}
			if t.Date == "" {
				return nil, fmt.Errorf("a transaction with no date (FITID %s)", t.Ref)
			}
			st.Txns = append(st.Txns, t)
		}
		out = append(out, st)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no statement in the OFX file (no STMTRS or CCSTMTRS)")
	}
	return out, nil
}

// ---------------------------------------------------------------------------
// CAMT (ISO 20022)
// ---------------------------------------------------------------------------

// The parts of camt.052/053/054 an import needs, matched by local name so
// every version's namespace reads the same.
type camtDoc struct {
	Stmts []camtStmt `xml:"BkToCstmrStmt>Stmt"`
	Rpts  []camtStmt `xml:"BkToCstmrAcctRpt>Rpt"`
	Ntfs  []camtStmt `xml:"BkToCstmrDbtCdtNtfctn>Ntfctn"`
}

type camtStmt struct {
	Id   string `xml:"Id"`
	Acct struct {
		IBAN  string `xml:"Id>IBAN"`
		Other string `xml:"Id>Othr>Id"`
		Ccy   string `xml:"Ccy"`
		Svcr  string `xml:"Svcr>FinInstnId>BICFI"`
		BIC   string `xml:"Svcr>FinInstnId>BIC"`
	} `xml:"Acct"`
	FrToDt struct {
		From string `xml:"FrDtTm"`
		To   string `xml:"ToDtTm"`
	} `xml:"FrToDt"`
	Bals []struct {
		Code string  `xml:"Tp>CdOrPrtry>Cd"`
		Amt  camtAmt `xml:"Amt"`
		Sign string  `xml:"CdtDbtInd"`
		Dt   string  `xml:"Dt>Dt"`
		DtTm string  `xml:"Dt>DtTm"`
	} `xml:"Bal"`
	Ntries []camtEntry `xml:"Ntry"`
}

type camtAmt struct {
	Ccy   string `xml:"Ccy,attr"`
	Value string `xml:",chardata"`
}

type camtEntry struct {
	Ref      string  `xml:"NtryRef"`
	Amt      camtAmt `xml:"Amt"`
	Sign     string  `xml:"CdtDbtInd"`
	Reversal string  `xml:"RvslInd"`
	Sts      struct {
		Text string `xml:",chardata"`
		Cd   string `xml:"Cd"`
	} `xml:"Sts"`
	BookDt   string  `xml:"BookgDt>Dt"`
	BookDtTm string  `xml:"BookgDt>DtTm"`
	ValDt    string  `xml:"ValDt>Dt"`
	SvcrRef  string  `xml:"AcctSvcrRef"`
	Info     string  `xml:"AddtlNtryInf"`
	Code     string  `xml:"BkTxCd>Prtry>Cd"`
	Details  []struct {
		EndToEnd string   `xml:"Refs>EndToEndId"`
		TxId     string   `xml:"Refs>TxId"`
		SvcrRef  string   `xml:"Refs>AcctSvcrRef"`
		Dbtr     string   `xml:"RltdPties>Dbtr>Nm"`
		DbtrPty  string   `xml:"RltdPties>Dbtr>Pty>Nm"`
		Cdtr     string   `xml:"RltdPties>Cdtr>Nm"`
		CdtrPty  string   `xml:"RltdPties>Cdtr>Pty>Nm"`
		Ustrd    []string `xml:"RmtInf>Ustrd"`
		Info     string   `xml:"AddtlTxInf"`
	} `xml:"NtryDtls>TxDtls"`
}

func camtDay(d, dt string) string {
	if d = strings.TrimSpace(d); len(d) >= 10 {
		return d[:10]
	}
	if dt = strings.TrimSpace(dt); len(dt) >= 10 {
		return dt[:10]
	}
	return ""
}

// ParseCamt reads every statement (or report, or notification) of a CAMT
// file. Entries the bank marks pending are kept and marked; reversals are
// read with their sign turned.
func ParseCamt(text string) ([]BankStatement, error) {
	var doc camtDoc
	dec := xml.NewDecoder(bytes.NewReader([]byte(text)))
	dec.Strict = false
	if err := dec.Decode(&doc); err != nil {
		return nil, fmt.Errorf("not readable as CAMT: %v", err)
	}
	all := append(append(doc.Stmts, doc.Rpts...), doc.Ntfs...)
	if len(all) == 0 {
		return nil, fmt.Errorf("no statement in the CAMT file (no Stmt, Rpt or Ntfctn)")
	}
	out := []BankStatement{}
	for _, s := range all {
		st := BankStatement{Format: "camt", AccountId: firstNonEmpty(s.Acct.IBAN, s.Acct.Other), Currency: s.Acct.Ccy,
			Bank: firstNonEmpty(s.Acct.Svcr, s.Acct.BIC), From: camtDay("", s.FrToDt.From), To: camtDay("", s.FrToDt.To)}
		for _, b := range s.Bals {
			if b.Code != "CLBD" && !(b.Code == "CLAV" && st.Balance == "") {
				continue
			}
			q, err := ofxAmount(b.Amt.Value)
			if err != nil {
				continue
			}
			if b.Sign == "DBIT" {
				q.Neg(q)
			}
			st.balance, st.Balance, st.BalanceDate = q, q.FloatString(2), camtDay(b.Dt, b.DtTm)
			if st.Currency == "" {
				st.Currency = b.Amt.Ccy
			}
		}
		for _, e := range s.Ntries {
			q, err := ofxAmount(e.Amt.Value)
			if err != nil {
				return nil, err
			}
			debit := e.Sign == "DBIT"
			if strings.EqualFold(e.Reversal, "true") {
				debit = !debit
			}
			if debit {
				q.Neg(q)
			}
			t := BankTxn{Date: firstNonEmpty(camtDay(e.BookDt, e.BookDtTm), camtDay(e.ValDt, "")), Amount: q, AmountText: q.FloatString(2),
				Currency: firstNonEmpty(e.Amt.Ccy, st.Currency), Ref: firstNonEmpty(e.SvcrRef, e.Ref), Type: e.Code,
				Pending: strings.EqualFold(firstNonEmpty(e.Sts.Cd, e.Sts.Text), "PDNG")}
			memo := []string{}
			for _, d := range e.Details {
				// The other party: who paid us, or whom we paid.
				other := firstNonEmpty(d.CdtrPty, d.Cdtr)
				if !debit {
					other = firstNonEmpty(d.DbtrPty, d.Dbtr)
				}
				if t.Payee == "" {
					t.Payee = strings.TrimSpace(other)
				}
				memo = append(memo, d.Ustrd...)
				if d.Info != "" {
					memo = append(memo, d.Info)
				}
				if t.Ref == "" || t.Ref == "NOTPROVIDED" {
					t.Ref = firstNonEmpty(d.SvcrRef, d.TxId, d.EndToEnd)
				}
			}
			if t.Ref == "NOTPROVIDED" {
				t.Ref = ""
			}
			t.Memo = ofxText(strings.Join(memo, " "))
			t.Description = ofxText(firstNonEmpty(strings.TrimSpace(t.Payee+" "+t.Memo), e.Info))
			if t.Date == "" {
				return nil, fmt.Errorf("an entry with no booking or value date")
			}
			st.Txns = append(st.Txns, t)
		}
		out = append(out, st)
	}
	return out, nil
}

// accountIdKeys are the metadata keys an account declaration may name its
// number with, for knowing which account a statement is of.
var accountIdKeys = []string{"number", "account-number", "acctid", "iban", "ofx", "camt", "bank-account", "card"}

func normId(s string) string {
	return strings.ToUpper(strings.Map(func(r rune) rune {
		if r == ' ' || r == '-' || r == '*' || r == '.' {
			return -1
		}
		return r
	}, s))
}

// StatementAccount is the journal account declared with this statement's
// number (`account Assets:Bank:Chequing` with `; number: 12345678` under
// it, or beancount's open with `number: "12345678"`). A declared value of
// four or more characters that ends the statement's number also matches,
// so `; number: ****5678` does.
func StatementAccount(j *Journal, st BankStatement) string {
	if j == nil || st.AccountId == "" {
		return ""
	}
	id := normId(st.AccountId)
	best := ""
	for acct, meta := range j.AccountMeta {
		for _, k := range accountIdKeys {
			v := normId(meta[k])
			if v == "" {
				continue
			}
			if v == id {
				return acct
			}
			if len(v) >= 4 && strings.HasSuffix(id, v) && best == "" {
				best = acct
			}
		}
	}
	return best
}

// currencySymbols are the codes each symbol a journal may write stands for.
var currencySymbols = map[string][]string{
	"$": {"USD", "CAD", "AUD", "NZD", "HKD", "SGD", "MXN"}, "€": {"EUR"}, "£": {"GBP"}, "¥": {"JPY", "CNY"},
	"₹": {"INR"}, "₩": {"KRW"}, "₪": {"ILS"}, "R$": {"BRL"}, "CHF": {"CHF"}, "kr": {"SEK", "NOK", "DKK"}, "zł": {"PLN"},
}

var moreCurrencies = map[string]bool{"ZAR": true, "TRY": true, "THB": true, "IDR": true, "MYR": true, "PHP": true, "TWD": true,
	"CZK": true, "HUF": true, "RON": true, "ISK": true, "AED": true, "SAR": true, "EGP": true, "NGN": true, "KES": true,
	"ARS": true, "CLP": true, "COP": true, "PEN": true, "VND": true, "PKR": true, "BDT": true, "UAH": true, "RUB": true}

// IsCurrency says whether a commodity is a currency: a symbol ($, €) or an
// ISO code the books are likely to hold.
func IsCurrency(c string) bool {
	if _, ok := currencySymbols[c]; ok {
		return true
	}
	for _, codes := range currencySymbols {
		for _, k := range codes {
			if k == c {
				return true
			}
		}
	}
	return moreCurrencies[c]
}

// CommodityFor is how the journal writes a bank's currency code: the code
// itself when the journal uses it (or has no main commodity), else the
// journal's main commodity when that is a symbol standing for the code
// ($ for CAD in a Canadian's books).
func CommodityFor(j *Journal, code string) string {
	code = strings.TrimSpace(code)
	if j == nil || code == "" {
		return code
	}
	if _, ok := j.Styles[code]; ok {
		return code
	}
	main := MainCommodity(j)
	for _, c := range currencySymbols[main] {
		if strings.EqualFold(c, code) {
			return main
		}
	}
	return code
}
