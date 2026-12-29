package orgs

// Bank files besides CSV (OFX, QFX, CAMT), the rules editor's endpoints and
// the documents kept beside the books. The reading, learning and duplicate
// checks are in internal/common/ledger; this is the part that touches
// files.

import (
	"math/big"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/gorilla/mux"
	"github.com/ihdavids/orgs/internal/common/ledger"
)

func registerLedgerImportRoutes(api *mux.Router) {
	api.HandleFunc("/ledger/rules/file", RequestLedgerRulesFile).Methods("GET")
	api.HandleFunc("/ledger/rules/save", PostLedgerRulesSave).Methods("POST")
	api.HandleFunc("/ledger/rules/learn", PostLedgerRulesLearn).Methods("POST")
	api.HandleFunc("/ledger/documents", RequestLedgerDocuments).Methods("GET")
	api.HandleFunc("/ledger/document", PostLedgerDocument).Methods("POST")
	api.HandleFunc("/ledger/document/file", RequestLedgerDocumentFile).Methods("GET")
}

// LedgerStatementInfo is one account's part of a bank file, as a client
// shows it before the rows.
type LedgerStatementInfo struct {
	Index       int
	AccountId   string `json:",omitempty"`
	Kind        string `json:",omitempty"`
	Bank        string `json:",omitempty"`
	Currency    string `json:",omitempty"`
	From        string `json:",omitempty"`
	To          string `json:",omitempty"`
	Balance     string `json:",omitempty"`
	// The same, written as the journal writes money ($14,400.00).
	BalanceText string `json:",omitempty"`
	BalanceDate string `json:",omitempty"`
	// The journal account declared with this number, if any.
	Account string `json:",omitempty"`
	Count   int
}

func importStatement(w http.ResponseWriter, name, text string, which int, rules ledger.CsvRules, j *ledger.Journal, opt ledger.ImportOptions) {
	sts, err := ledger.ParseStatements(name, text)
	if err != nil {
		ledgerFail(w, "%v", err)
		return
	}
	infos := []LedgerStatementInfo{}
	for i, st := range sts {
		infos = append(infos, LedgerStatementInfo{Index: i, AccountId: st.AccountId, Kind: st.Kind, Bank: st.Bank, Currency: st.Currency,
			From: st.From, To: st.To, Balance: st.Balance, BalanceDate: st.BalanceDate, Account: ledger.StatementAccount(j, st), Count: len(st.Txns)})
		if q, ok := new(big.Rat).SetString(st.Balance); ok && st.Balance != "" {
			infos[i].BalanceText = j.Pretty().Format(ledger.CommodityFor(j, st.Currency), q)
		}
	}
	if which < 0 || which >= len(sts) {
		ledgerFail(w, "the file has %d statement(s); Statement %d is not one", len(sts), which)
		return
	}
	st := sts[which]
	// The account: the request's, else the rules', else the one declared
	// with the statement's number.
	acct := firstOf(opt.Account, rules.Account1, infos[which].Account)
	opt.Account = acct
	if rules.Account1 != "" && opt.Account != rules.Account1 {
		rules.Account1 = opt.Account
	}
	rows := ledger.ImportStatement(st, rules, j, opt)
	out := map[string]interface{}{"Ok": true, "Format": sts[0].Format, "Statements": infos, "Statement": which, "Rows": rows,
		"Dialect": opt.Dialect, "Account": firstOf(acct, "Assets:Unknown")}
	if acct != "" {
		if chk := ledger.CheckStatement(st, rows, j, acct); chk != nil {
			out["Check"] = chk
		}
	}
	dynJson(w, out)
}

// ---------------------------------------------------------------------------
// The rules editor
// ---------------------------------------------------------------------------

// rulesPath is a rules file the request may read or write: inside the org
// directories, named .rules.
func rulesPath(file string) (string, error) {
	if strings.TrimSpace(file) == "" {
		return "", fmt.Errorf("no File")
	}
	if !strings.HasSuffix(strings.ToLower(file), ".rules") {
		return "", fmt.Errorf("%s is not a .rules file", file)
	}
	p, ok := insideOrgDirs(file)
	if !ok {
		return "", fmt.Errorf("%s is not inside the org directories", file)
	}
	return p, nil
}

/* SDOC: API
* GET /ledger/rules/file — One Rules File

	#+BEGIN_EXAMPLE
	GET /ledger/rules/file?file=bank/chequing.csv.rules
	-> {"Ok": true, "File": "/home/me/org/bank/chequing.csv.rules", "Name": "bank/chequing.csv.rules",
	    "Text": "skip 1\nfields date, description, amount\n...", "Account": "Assets:Bank:Chequing", "Rules": 14}
	#+END_EXAMPLE

	A rules file's text, the =account1= it names and how many =if= blocks
	it has, for the rules editor. A file that is not there answers empty
	text and =New= rather than an error.
EDOC */
func RequestLedgerRulesFile(w http.ResponseWriter, r *http.Request) {
	if featureOff(w, "ledger") {
		return
	}
	p, err := rulesPath(r.URL.Query().Get("file"))
	if err != nil {
		ledgerFail(w, "%v", err)
		return
	}
	b, err := os.ReadFile(p)
	if os.IsNotExist(err) {
		dynJson(w, map[string]interface{}{"Ok": true, "File": p, "Name": relToOrgDir(p), "Text": "", "New": true})
		return
	}
	if err != nil {
		ledgerFail(w, "%v", err)
		return
	}
	out := map[string]interface{}{"Ok": true, "File": p, "Name": relToOrgDir(p), "Text": string(b)}
	if rules, err := ledger.ParseCsvRules(string(b)); err == nil {
		out["Account"], out["Rules"] = rules.Account1, len(rules.Ifs)
	} else {
		out["Problem"] = err.Error()
	}
	dynJson(w, out)
}

/* SDOC: API
* POST /ledger/rules/save — Write A Rules File

	#+BEGIN_EXAMPLE
	POST /ledger/rules/save
	{"File": "bank/chequing.csv.rules", "Text": "skip 1\n...", "Check": false}
	-> {"Ok": true, "File": "/home/me/org/bank/chequing.csv.rules", "Name": "bank/chequing.csv.rules", "Rules": 14}
	#+END_EXAMPLE

	Writes a rules file (a =.rules= name inside the org directories),
	making its folder. Rules that do not read (a pattern that is not a
	regular expression) are refused with the line, and nothing is written;
	=Check= reads them and writes nothing, for an editor checking as you
	type.
EDOC */
func PostLedgerRulesSave(w http.ResponseWriter, r *http.Request) {
	if featureOff(w, "ledger") {
		return
	}
	var req struct {
		File  string
		Text  string
		Check bool
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		ledgerFail(w, "bad request: %v", err)
		return
	}
	rules, err := ledger.ParseCsvRules(req.Text)
	if err != nil {
		ledgerFail(w, "the rules: %v", err)
		return
	}
	if req.Check {
		dynJson(w, map[string]interface{}{"Ok": true, "Account": rules.Account1, "Rules": len(rules.Ifs)})
		return
	}
	p, err := rulesPath(req.File)
	if err != nil {
		ledgerFail(w, "%v", err)
		return
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		ledgerFail(w, "%v", err)
		return
	}
	text := req.Text
	if text != "" && !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		ledgerFail(w, "%v", err)
		return
	}
	dynJson(w, map[string]interface{}{"Ok": true, "File": p, "Name": relToOrgDir(p), "Account": rules.Account1, "Rules": len(rules.Ifs)})
}

/* SDOC: API
* POST /ledger/rules/learn — Always Do This

	#+BEGIN_EXAMPLE
	POST /ledger/rules/learn
	{"File": "bank/chequing.csv.rules", "Description": "POS PURCHASE SAFEWAY #4533 VANCOUVER",
	 "Account": "Expenses:Food:Groceries", "Payee": "Safeway"}
	-> {"Ok": true, "Rule": "if safeway.*vancouver\n  account2 Expenses:Food:Groceries\n  description Safeway\n", "File": "..."}
	#+END_EXAMPLE

	Adds a rule to a rules file (made when it is not there) that sends
	lines like =Description= to =Account=, naming =Payee=: the import's
	"always do this". The pattern is the description's first two words of
	three letters or more with no digits; =Pattern= gives one instead.
	=DryRun= answers the rule and writes nothing. A rule the file already
	has, word for word, is not added twice.
EDOC */
func PostLedgerRulesLearn(w http.ResponseWriter, r *http.Request) {
	if featureOff(w, "ledger") {
		return
	}
	var req struct {
		File, Description, Account, Payee, Pattern string
		DryRun                                     bool
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		ledgerFail(w, "bad request: %v", err)
		return
	}
	if strings.TrimSpace(req.Account) == "" || (strings.TrimSpace(req.Description) == "" && strings.TrimSpace(req.Pattern) == "") {
		ledgerFail(w, "a rule needs an Account and a Description (or Pattern)")
		return
	}
	rule := ledger.RuleFor(req.Description, strings.TrimSpace(req.Account), strings.TrimSpace(req.Payee))
	if req.Pattern != "" {
		rule = "if " + strings.TrimSpace(req.Pattern) + rule[strings.Index(rule, "\n"):]
	}
	if _, err := ledger.ParseCsvRules(rule); err != nil {
		ledgerFail(w, "the rule: %v", err)
		return
	}
	p, err := rulesPath(req.File)
	if err != nil {
		ledgerFail(w, "%v", err)
		return
	}
	if req.DryRun {
		dynJson(w, map[string]interface{}{"Ok": true, "Rule": rule, "File": p})
		return
	}
	old, err := os.ReadFile(p)
	if err != nil && !os.IsNotExist(err) {
		ledgerFail(w, "%v", err)
		return
	}
	text := string(old)
	if strings.Contains(text, rule) {
		dynJson(w, map[string]interface{}{"Ok": true, "Rule": rule, "File": p, "Already": true})
		return
	}
	if text == "" {
		text = "# Rules for importing bank files (hledger's CSV rules). Learned rules go at the end.\n"
	}
	if !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	text += "\n" + rule
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		ledgerFail(w, "%v", err)
		return
	}
	dynJson(w, map[string]interface{}{"Ok": true, "Rule": rule, "File": p, "Name": relToOrgDir(p)})
}

// ---------------------------------------------------------------------------
// Documents
// ---------------------------------------------------------------------------

// documentsRoot is the documents folder of a source (or the main one).
func documentsRoot(source string) (string, *ledger.Journal, error) {
	t, err := ledgerTargetOf(source, "", "", false)
	if err != nil {
		return "", nil, err
	}
	j, _, err := loadLedger(source, "")
	if err != nil {
		return "", nil, err
	}
	root := ledger.DocumentsRoot(t.j, t.File, "documents")
	if _, ok := insideOrgDirs(root); !ok {
		return "", nil, fmt.Errorf("the documents folder %s is not inside the org directories", root)
	}
	return root, j, nil
}

/* SDOC: API
* GET /ledger/documents — Receipts And Statements

	#+BEGIN_EXAMPLE
	GET /ledger/documents?account=Assets:Bank
	-> {"Ok": true, "Root": "/home/me/org/documents",
	    "Documents": [{"Date": "2026-12-15", "Account": "Assets:Bank:Chequing", "Path": "...",
	                   "Name": "2026-12-15.statement.pdf", "From": "folder", "Exists": true}]}
	#+END_EXAMPLE

	Every document the books name, newest first: beancount =document=
	directives, a =document:=, =receipt:= or =statement:= line on a
	transaction, and files in the documents folder named the way Fava files
	them (=Assets/Bank/Chequing/2026-12-15.statement.pdf=). The folder is
	beancount's =option "documents"=, else =documents/= beside the main
	journal. =account= keeps one account and its subaccounts. A named file
	that is missing is listed with =Exists= false.
EDOC */
func RequestLedgerDocuments(w http.ResponseWriter, r *http.Request) {
	if featureOff(w, "ledger") {
		return
	}
	q := r.URL.Query()
	root, j, err := documentsRoot(q.Get("source"))
	if err != nil {
		ledgerFail(w, "%v", err)
		return
	}
	docs := j.Documents(root, strings.TrimSpace(q.Get("account")))
	for i := range docs {
		if docs[i].File != "" {
			docs[i].File = relToOrgDirOrAbs(docs[i].File)
		}
	}
	dynJson(w, map[string]interface{}{"Ok": true, "Root": root, "Documents": docs})
}

const maxDocumentBytes = 40 << 20

/* SDOC: API
* POST /ledger/document — Attach A Receipt Or Statement

	#+BEGIN_EXAMPLE
	POST /ledger/document
	{"File": "home.ledger", "Line": 212, "Payee": "Safeway", "Key": "receipt",
	 "Name": "IMG_2041.jpg", "Data": "<base64>"}
	-> {"Ok": true, "Path": "/home/me/org/documents/Expenses/Food/Groceries/2026-12-03.IMG_2041.jpg",
	    "Link": "documents/Expenses/Food/Groceries/2026-12-03.IMG_2041.jpg", "Line": 214}
	#+END_EXAMPLE

	Files a document in the documents folder under its account and day, and
	with =File= and =Line= (a transaction's first line; =Payee= checks it is
	still that one) writes =receipt: PATH= (=Key=: =document=, =receipt=,
	=statement=; =document= by default) on the transaction, relative to its
	file, as one added line. Without a transaction it is only filed:
	=Account= and =Date= say where. =Data= is the file's bytes in base64,
	or =From= names a file already inside the org directories to copy. The
	account a transaction's document is filed under is its expense (or
	income) account, its first one otherwise. A name already taken gets
	=-2=, =-3= added.
EDOC */
func PostLedgerDocument(w http.ResponseWriter, r *http.Request) {
	if featureOff(w, "ledger") {
		return
	}
	var req struct {
		Source, File, Payee, Key, Name, Data, From, Account, Date string
		Line                                                      int
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, maxDocumentBytes*4/3+4096)).Decode(&req); err != nil {
		ledgerFail(w, "bad request: %v", err)
		return
	}
	key := strings.ToLower(firstOf(req.Key, "document"))
	okKey := false
	for _, k := range ledger.DocumentKeys {
		if k == key {
			okKey = true
		}
	}
	if !okKey {
		ledgerFail(w, "Key %q is not one of %s", key, strings.Join(ledger.DocumentKeys, ", "))
		return
	}
	var data []byte
	switch {
	case req.Data != "":
		b, err := base64.StdEncoding.DecodeString(req.Data)
		if err != nil {
			ledgerFail(w, "Data is not base64: %v", err)
			return
		}
		data = b
	case req.From != "":
		p, ok := insideOrgDirs(req.From)
		if !ok {
			ledgerFail(w, "%s is not inside the org directories", req.From)
			return
		}
		b, err := os.ReadFile(p)
		if err != nil {
			ledgerFail(w, "%v", err)
			return
		}
		data = b
		if req.Name == "" {
			req.Name = filepath.Base(p)
		}
	default:
		ledgerFail(w, "no document: send Data or From")
		return
	}
	if len(data) > maxDocumentBytes {
		ledgerFail(w, "the document is over %d MB", maxDocumentBytes>>20)
		return
	}
	if strings.TrimSpace(req.Name) == "" {
		req.Name = key
	}
	var t *ledgerTarget
	var txn *ledger.Transaction
	if req.File != "" {
		var err error
		t, err = ledgerTargetAt(req.File)
		if err != nil {
			ledgerFail(w, "%v", err)
			return
		}
		txn, _ = findLedgerLine(t.j, t.File, req.Line)
		if txn == nil || txn.Line != req.Line {
			ledgerFail(w, "no transaction starts on line %d of %s", req.Line, t.Name)
			return
		}
		if req.Payee != "" && txn.Payee != req.Payee {
			ledgerFail(w, "line %d of %s is %q now, not %q: the file changed since it was read", req.Line, t.Name, txn.Payee, req.Payee)
			return
		}
	}
	day := time.Now()
	acct := strings.TrimSpace(req.Account)
	if txn != nil {
		day = txn.Date
		if acct == "" {
			acct = ledger.DocumentAccount(txn)
		}
	} else if req.Date != "" {
		d, err := time.Parse("2006-01-02", req.Date)
		if err != nil {
			ledgerFail(w, "Date %q is not YYYY-MM-DD", req.Date)
			return
		}
		day = d
	}
	if acct == "" {
		ledgerFail(w, "no Account to file it under")
		return
	}
	root, _, err := documentsRoot(req.Source)
	if err != nil {
		ledgerFail(w, "%v", err)
		return
	}
	dest := freeName(ledger.DocumentPath(root, acct, day, req.Name))
	if _, ok := insideOrgDirs(dest); !ok {
		ledgerFail(w, "%s is not inside the org directories", dest)
		return
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		ledgerFail(w, "%v", err)
		return
	}
	if err := os.WriteFile(dest, data, 0o644); err != nil {
		ledgerFail(w, "%v", err)
		return
	}
	out := map[string]interface{}{"Ok": true, "Path": dest, "Name": filepath.Base(dest)}
	if txn == nil {
		dynJson(w, out)
		return
	}
	link, err := filepath.Rel(filepath.Dir(t.File), dest)
	if err != nil {
		link = dest
	}
	link = filepath.ToSlash(link)
	// A second receipt is added beside the first (receipt-2), never over it.
	key = ledger.FreeDocumentKey(txn, key, link)
	t.lines = ledger.AddMeta(t.lines, req.Line, key, link, documentLayout(t, req.Line))
	if err := t.write(); err != nil {
		os.Remove(dest)
		ledgerFail(w, "%v", err)
		return
	}
	out["Link"], out["Line"] = link, req.Line
	dynJson(w, out)
}

// documentLayout is how a metadata line under the transaction on line ln
// is written: the file's dialect (an org block's language) and the indent
// of the line under the header.
func documentLayout(t *ledgerTarget, ln int) ledger.Layout {
	dialect := t.Dialect
	if t.org {
		for _, b := range ledger.OrgBlocks(strings.Join(t.lines, "\n")) {
			if ln > b.Begin && ln < b.End {
				dialect = ledger.LangDialect(b.Lang)
			}
		}
	}
	head := t.lines[ln-1]
	hind := head[:len(head)-len(strings.TrimLeft(head, " \t"))]
	ind := hind + "    "
	if dialect == "beancount" {
		ind = hind + "  "
	}
	if ln < len(t.lines) {
		nx := t.lines[ln]
		if s := strings.TrimLeft(nx, " \t"); s != "" && len(nx)-len(s) > len(hind) {
			ind = nx[:len(nx)-len(s)]
		}
	}
	return ledger.Layout{Dialect: dialect, Indent: ind}
}

// freeName is p, or p with -2, -3… before its extension when p is taken.
func freeName(p string) string {
	if _, err := os.Stat(p); os.IsNotExist(err) {
		return p
	}
	ext := filepath.Ext(p)
	base := strings.TrimSuffix(p, ext)
	for i := 2; ; i++ {
		q := fmt.Sprintf("%s-%d%s", base, i, ext)
		if _, err := os.Stat(q); os.IsNotExist(err) {
			return q
		}
	}
}

/* SDOC: API
* GET /ledger/document/file — A Document's Bytes

	#+BEGIN_EXAMPLE
	GET /ledger/document/file?path=/home/me/org/documents/Assets/Bank/Chequing/2026-12-15.statement.pdf
	#+END_EXAMPLE

	The file, for showing a receipt or statement beside its transaction.
	Only files inside the org directories.
EDOC */
func RequestLedgerDocumentFile(w http.ResponseWriter, r *http.Request) {
	if featureOff(w, "ledger") {
		return
	}
	p, ok := insideOrgDirs(r.URL.Query().Get("path"))
	if !ok {
		http.Error(w, "not inside the org directories", http.StatusForbidden)
		return
	}
	st, err := os.Stat(p)
	if err != nil || st.IsDir() {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "sandbox")
	http.ServeFile(w, r, p)
}
