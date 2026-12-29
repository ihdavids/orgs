package orgs

// Writing to journals (features.ledger): quick entry, payee templates, CSV
// import, reconciling and editing transactions, for ledger, hledger and
// beancount alike. Every write is a line edit (Traps: line edits): the new
// transaction's lines are spliced in date order, laid out the way the file
// already lays them out (internal/common/ledger/write.go), and checked in
// place - an entry that would not balance is refused with the reason, not
// written. A batch (an import) is all or nothing.
//
// A source is a .ledger/.journal/.hledger/.beancount/.bean file or an org
// file's ledger, hledger or beancount source block (the last one, or the
// one named with block=). A new journal file is made when asked
// (Create), in the syntax asked for (ledger when none is).

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/mux"
	"github.com/ihdavids/orgs/internal/common/ledger"
)

func registerLedgerEntryRoutes(api *mux.Router) {
	api.HandleFunc("/ledger/index", RequestLedgerIndex).Methods("GET")
	api.HandleFunc("/ledger/template", RequestLedgerTemplate).Methods("GET")
	api.HandleFunc("/ledger/transactions", RequestLedgerTransactions).Methods("GET")
	api.HandleFunc("/ledger/rules", RequestLedgerRules).Methods("GET")
	api.HandleFunc("/ledger/add", PostLedgerAdd).Methods("POST")
	api.HandleFunc("/ledger/status", PostLedgerStatus).Methods("POST")
	api.HandleFunc("/ledger/replace", PostLedgerReplace).Methods("POST")
	api.HandleFunc("/ledger/import", PostLedgerImport).Methods("POST")
}

var ledgerWriteMu sync.Mutex

func ledgerFail(w http.ResponseWriter, format string, args ...interface{}) {
	dynJson(w, map[string]interface{}{"Ok": false, "Msg": fmt.Sprintf(format, args...)})
}

// ---------------------------------------------------------------------------
// Where a transaction is written
// ---------------------------------------------------------------------------

// ledgerTarget is a file (and, in an org file, a block of it) open for
// writing: its lines, the range a transaction may go in, and how to lay
// one out.
type ledgerTarget struct {
	File    string
	Name    string
	Dialect string
	org     bool
	block   string // how the block was asked for, to find it again
	lines   []string
	from    int    // first line a transaction may be on (from 1)
	to      int    // last (0: the end of the file)
	indent  string // an org block's indent
	j       *ledger.Journal
}

// parse reads the target's lines (as they now stand) as a journal.
func (t *ledgerTarget) parse() {
	text := strings.Join(t.lines, "\n")
	if t.org {
		blocks := ledger.OrgBlocks(text)
		t.j = ledger.Parse(ledger.Chunks(t.File, blocks), ledgerOptions())
		if b, err := pickTargetBlock(blocks, t.block); err == nil {
			t.from, t.to = b.Begin+1, b.End-1
			t.Dialect = ledger.LangDialect(b.Lang)
		}
		return
	}
	t.j = ledger.ParseText(t.File, text, ledgerOptions())
}

func pickTargetBlock(blocks []ledger.OrgBlock, which string) (ledger.OrgBlock, error) {
	if len(blocks) == 0 {
		return ledger.OrgBlock{}, fmt.Errorf("no ledger, hledger or beancount source block")
	}
	if which == "" {
		return blocks[len(blocks)-1], nil
	}
	return pickBlock(blocks, which)
}

// text is the range's lines, dedented: what LayoutOf learns from.
func (t *ledgerTarget) text() string {
	from, to := t.from, t.to
	if to == 0 || to > len(t.lines) {
		to = len(t.lines)
	}
	if from < 1 {
		from = 1
	}
	out := []string{}
	for i := from; i <= to && i <= len(t.lines); i++ {
		out = append(out, strings.TrimPrefix(t.lines[i-1], t.indent))
	}
	return strings.Join(out, "\n")
}

// ledgerTargetOf opens a source for writing. dialect and create are for a
// file that is not there yet.
func ledgerTargetOf(source, block, dialect string, create bool) (*ledgerTarget, error) {
	source = strings.TrimSpace(source)
	if source == "" || source == "all" {
		// The one journal there is, or the one most written to.
		srcs := ledgerSources()
		best := ""
		n := -1
		for _, s := range srcs {
			if s.IncludedBy == "" && s.Transactions > n {
				best, n = s.File, s.Transactions
			}
		}
		if best == "" {
			return nil, fmt.Errorf("there is no journal yet: name a new one (a .ledger, .journal or .beancount file) to make it")
		}
		source = best
	}
	path := ""
	for _, s := range ledgerSources() {
		if s.Name == source || s.File == source || filepath.Base(s.File) == source {
			path = s.File
			break
		}
	}
	if path == "" {
		p, ok := insideOrgDirs(source)
		if !ok {
			return nil, fmt.Errorf("%s is not inside the org directories", source)
		}
		path = p
	}
	t := &ledgerTarget{File: path, Name: relToOrgDir(path), block: block}
	t.org = strings.EqualFold(filepath.Ext(path), ".org")
	b, err := os.ReadFile(path)
	switch {
	case err == nil:
	case os.IsNotExist(err) && create:
		if t.org {
			return nil, fmt.Errorf("%s does not exist: make the org file first, or name a journal file", t.Name)
		}
		if filepath.Ext(path) == "" {
			path += map[string]string{"beancount": ".beancount", "hledger": ".journal"}[dialect]
			if filepath.Ext(path) == "" {
				path += ".ledger"
			}
			t.File, t.Name = path, relToOrgDir(path)
		}
		if _, err := os.Stat(path); err == nil {
			return ledgerTargetOf(path, block, dialect, false)
		}
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			return nil, err
		}
		if err := os.WriteFile(path, []byte(newJournalHead(path, dialect)), 0644); err != nil {
			return nil, err
		}
		b, _ = os.ReadFile(path)
	case os.IsNotExist(err):
		return nil, fmt.Errorf("%s does not exist (ask to create it)", t.Name)
	default:
		return nil, err
	}
	text := strings.TrimRight(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n")
	t.lines = strings.Split(text, "\n")
	if text == "" {
		t.lines = []string{}
	}
	t.Dialect = ledger.DialectOf(path)
	if t.org {
		blocks := ledger.OrgBlocks(text)
		if len(blocks) == 0 {
			if !create {
				return nil, fmt.Errorf("%s has no ledger, hledger or beancount source block (ask to create one)", t.Name)
			}
			lang := dialect
			if lang == "" {
				lang = "ledger"
			}
			t.lines = append(t.lines, "", "#+NAME: transactions", "#+BEGIN_SRC "+lang, "#+END_SRC")
			blocks = ledger.OrgBlocks(strings.Join(t.lines, "\n"))
		}
		bk, err := pickTargetBlock(blocks, block)
		if err != nil {
			return nil, fmt.Errorf("%s: %v", t.Name, err)
		}
		begin := t.lines[bk.Begin-1]
		t.indent = begin[:len(begin)-len(strings.TrimLeft(begin, " \t"))]
	}
	t.parse()
	return t, nil
}

// The first lines of a new journal file.
func newJournalHead(path, dialect string) string {
	title := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	switch dialect {
	case "beancount":
		return fmt.Sprintf(";; -*- mode: beancount -*-\noption \"title\" \"%s\"\n\n", title)
	case "hledger":
		return fmt.Sprintf("; %s - an hledger journal\n\n", title)
	}
	return fmt.Sprintf("; %s - a ledger journal\n\n", title)
}

// add splices one transaction in, opening (beancount) the accounts it
// uses that are not open yet. It answers the first line of the
// transaction and any problem the journal has on its lines.
func (t *ledgerTarget) add(nt ledger.NewTxn) (int, []string, []ledger.Problem, error) {
	layout := ledger.LayoutOf(t.text(), t.Dialect, t.j)
	if layout.Commodity == "" {
		layout.Commodity = defaultCommodity()
	}
	styles := t.j.Styles
	txn, err := ledger.FormatTxn(nt, layout, styles)
	if err != nil {
		return 0, nil, nil, err
	}
	d, _ := time.Parse("2006-01-02", strings.ReplaceAll(nt.Date, "/", "-"))
	if t.Dialect == "beancount" && !strings.Contains(t.j.Options["plugin"], "auto_accounts") {
		t.openAccounts(nt, d)
	}
	after := ledger.InsertAfter(t.j, t.File, t.lines, d, t.from, t.to)
	if t.org {
		for i := range txn {
			txn[i] = t.indent + txn[i]
		}
	}
	lines, first := ledger.Splice(t.lines, after, txn)
	t.lines = lines
	t.parse()
	probs := []ledger.Problem{}
	for _, p := range t.j.Problems {
		if p.File == t.File && p.Line >= first && p.Line < first+len(txn) {
			probs = append(probs, p)
		}
	}
	return first, txn, probs, nil
}

// openAccounts writes `DATE open ACCOUNT` for each account a beancount
// transaction uses that the journal does not open, after the last open
// directive (or at the top of the range).
func (t *ledgerTarget) openAccounts(nt ledger.NewTxn, d time.Time) {
	missing := []string{}
	for _, p := range nt.Postings {
		a := strings.TrimSpace(p.Account)
		if a == "" {
			continue
		}
		if _, ok := t.j.Opens[a]; !ok && !contains(missing, a) {
			missing = append(missing, a)
		}
	}
	if len(missing) == 0 {
		return
	}
	sort.Strings(missing)
	from, to := t.from, t.to
	if from < 1 {
		from = 1
	}
	if to == 0 || to > len(t.lines) {
		to = len(t.lines)
	}
	at := from - 1
	openRe := regexp.MustCompile(`^\s*\d{4}-\d{2}-\d{2}\s+open\s`)
	headRe := regexp.MustCompile(`^\s*(option|plugin|include|;)`)
	lastOpen := -1
	for i := from; i <= to; i++ {
		if openRe.MatchString(t.lines[i-1]) {
			lastOpen = i
		}
	}
	if lastOpen > 0 {
		at = lastOpen
	} else {
		for i := from; i <= to && headRe.MatchString(t.lines[i-1]); i++ {
			at = i
		}
	}
	add := []string{}
	if lastOpen < 0 && at >= 1 && strings.TrimSpace(t.lines[at-1]) != "" {
		add = append(add, "")
	}
	for _, a := range missing {
		add = append(add, t.indent+d.Format("2006-01-02")+" open "+a)
	}
	if lastOpen < 0 {
		add = append(add, "")
	}
	out := append([]string{}, t.lines[:at]...)
	out = append(out, add...)
	out = append(out, t.lines[at:]...)
	t.lines = out
	t.parse()
}

func defaultCommodity() string {
	return "$"
}

func (t *ledgerTarget) write() error {
	return writeLines(t.File, t.lines)
}

// ---------------------------------------------------------------------------
// GET /ledger/index, /ledger/template, /ledger/transactions, /ledger/rules
// ---------------------------------------------------------------------------

/* SDOC: API
* GET /ledger/index — What Entry Completes From

	#+BEGIN_EXAMPLE
	GET /ledger/index?source=home.beancount
	-> {"Ok": true, "Dialect": "beancount", "Commodity": "CAD",
	    "Accounts": [{"Name": "Assets:Bank", "Count": 120, "Last": "2026-12-20", "Balance": [...]}],
	    "Payees": [{"Name": "Safeway", "Count": 31, "Last": "2026-12-19", "Account": "Expenses:Groceries", "Amount": "84.10 CAD"}],
	    "Commodities": ["CAD", "HOOL"], "Tags": ["trip"],
	    "Targets": [{"Name": "home.beancount", "File": "...", "Dialect": "beancount", "Blocks": [...]}]}
	#+END_EXAMPLE

	Every account (most used first, with its balance), payee (most recent
	first, with the account it usually goes to and what it last came to),
	commodity, tag and link of a source, or of every source together when
	none is named; and the sources a transaction can be written to. What
	quick entry in worg, =orgs ledger add= and the vscode mode complete from.
EDOC */
func RequestLedgerIndex(w http.ResponseWriter, r *http.Request) {
	if featureOff(w, "ledger") {
		return
	}
	q := r.URL.Query()
	srcs := ledgerSources()
	var idx ledger.Index
	if len(srcs) > 0 {
		j, _, err := loadLedger(q.Get("source"), q.Get("block"))
		if err != nil {
			ledgerFail(w, "%v", err)
			return
		}
		idx = ledger.BuildIndex(j)
	}
	if idx.Commodity == "" {
		idx.Commodity = defaultCommodity()
	}
	dynJson(w, struct {
		Ok bool
		ledger.Index
		Targets []LedgerSource
		Today   string
	}{true, idx, srcs, ledgerNow().Format("2006-01-02")})
}

/* SDOC: API
* GET /ledger/template — A Payee's Last Transaction

	#+BEGIN_EXAMPLE
	GET /ledger/template?payee=Safeway&date=2026-12-22
	-> {"Ok": true, "Found": true, "Txn": {"Date": "2026-12-22", "Payee": "Safeway",
	    "Postings": [{"Account": "Expenses:Groceries", "Amount": "$84.10"}, {"Account": "Assets:Bank"}]}}
	#+END_EXAMPLE

	The last transaction to a payee (case ignored), dated =date= (today when
	not given): what ledger's =xact= and hledger's =add= offer, and what
	quick entry fills in when a payee is picked.
EDOC */
func RequestLedgerTemplate(w http.ResponseWriter, r *http.Request) {
	if featureOff(w, "ledger") {
		return
	}
	q := r.URL.Query()
	j, _, err := loadLedger(q.Get("source"), q.Get("block"))
	if err != nil {
		ledgerFail(w, "%v", err)
		return
	}
	d := ledgerNow()
	if s := q.Get("date"); s != "" {
		if x, err := time.Parse("2006-01-02", s); err == nil {
			d = x
		}
	}
	nt, found := ledger.Template(j, q.Get("payee"), d)
	dynJson(w, map[string]interface{}{"Ok": true, "Found": found, "Txn": nt})
}

// LedgerTxnView is a transaction for a list: what it is, and where.
type LedgerTxnView struct {
	File      string
	Name      string
	Line      int
	EndLine   int
	Date      string
	Status    string `json:",omitempty"`
	Code      string `json:",omitempty"`
	Payee     string
	Narration string   `json:",omitempty"`
	Note      string   `json:",omitempty"`
	Tags      []string `json:",omitempty"`
	Links     []string `json:",omitempty"`
	Dialect   string
	Synthetic bool `json:",omitempty"`
	Postings  []LedgerPostingView
	// The amount that says what it was: the largest posting to an account
	// that is not a bank, card or equity (or the largest of all).
	Amount ledger.Amt
	Txn    ledger.NewTxn
}

type LedgerPostingView struct {
	Line    int
	Account string
	Status  string `json:",omitempty"`
	Amount  ledger.Amt
	Elided  bool   `json:",omitempty"`
	Cost    string `json:",omitempty"`
	Note    string `json:",omitempty"`
}

/* SDOC: API
* GET /ledger/transactions — Transactions, Newest First

	#+BEGIN_EXAMPLE
	GET /ledger/transactions?source=home.ledger&period=this+month&q=safeway&limit=50
	-> {"Ok": true, "Total": 3, "Transactions": [{"File": "...", "Line": 40, "EndLine": 42,
	    "Date": "2026-12-19", "Status": "*", "Payee": "Safeway", "Amount": {"Text": "$84.10", ...},
	    "Postings": [{"Line": 41, "Account": "Expenses:Groceries", "Amount": {...}}, ...],
	    "Txn": {...}}]}
	#+END_EXAMPLE

	The transactions the filter takes (the parameters of =/ledger/balance=:
	a transaction is in when one of its postings is), newest first. =q=
	keeps those whose payee, narration, note, tag or account contains it;
	=status= =cleared=, =pending= or =uncleared= keeps those so marked (a
	posting's own mark counts for =account=). =offset= and =limit= page.
	Each carries itself as a =Txn= ready to send back to =/ledger/replace=.
EDOC */
func RequestLedgerTransactions(w http.ResponseWriter, r *http.Request) {
	lr, ok := ledgerRequest(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	words := strings.Fields(strings.ToLower(q.Get("q")))
	status := q.Get("status")
	limit, _ := strconv.Atoi(q.Get("limit"))
	offset, _ := strconv.Atoi(q.Get("offset"))
	if limit <= 0 {
		limit = 200
	}
	// Which transactions the filter's postings touch, and which postings.
	hit := map[*ledger.Transaction]bool{}
	postingStatus := map[*ledger.Transaction]string{}
	lr.j.Each(lr.f, func(t *ledger.Transaction, p *ledger.Posting) {
		hit[t] = true
		if p.Status != "" {
			postingStatus[t] = p.Status
		}
	})
	list := []*ledger.Transaction{}
	for t := range hit {
		st := t.Status
		if s, ok := postingStatus[t]; ok && len(lr.f.Accounts) > 0 {
			st = s
		}
		switch status {
		case "cleared":
			if st != "*" {
				continue
			}
		case "pending":
			if st != "!" {
				continue
			}
		case "uncleared":
			if st == "*" {
				continue
			}
		}
		if len(words) > 0 {
			hay := strings.ToLower(t.Payee + " " + t.Narration + " " + t.Note + " " + t.Code)
			for k, v := range t.Tags {
				hay += " " + strings.ToLower(k+" "+v)
			}
			for _, p := range t.Postings {
				hay += " " + strings.ToLower(p.Account+" "+p.Note)
			}
			all := true
			for _, w := range words {
				if !strings.Contains(hay, w) {
					all = false
					break
				}
			}
			if !all {
				continue
			}
		}
		list = append(list, t)
	}
	sort.Slice(list, func(a, b int) bool {
		x, y := list[a], list[b]
		if !x.Date.Equal(y.Date) {
			return x.Date.After(y.Date)
		}
		if x.File != y.File {
			return x.File < y.File
		}
		return x.Line > y.Line
	})
	total := len(list)
	if offset > len(list) {
		offset = len(list)
	}
	list = list[offset:]
	if len(list) > limit {
		list = list[:limit]
	}
	out := []LedgerTxnView{}
	for _, t := range list {
		out = append(out, txnView(lr.j, t))
	}
	a := answerOf(lr)
	dynJson(w, struct {
		LedgerAnswer
		Total        int
		Transactions []LedgerTxnView
	}{a, total, out})
}

func txnView(j *ledger.Journal, t *ledger.Transaction) LedgerTxnView {
	v := LedgerTxnView{File: t.File, Name: relToOrgDir(t.File), Line: t.Line, EndLine: t.EndLine, Date: t.Date.Format("2006-01-02"),
		Status: t.Status, Code: t.Code, Payee: t.Payee, Narration: t.Narration, Note: t.Note, Links: t.Links, Dialect: t.Dialect, Synthetic: t.Synthetic}
	for k, val := range t.Tags {
		if val == "" {
			v.Tags = append(v.Tags, k)
		}
	}
	sort.Strings(v.Tags)
	var best, any *ledger.Posting
	for _, p := range t.Postings {
		pv := LedgerPostingView{Line: p.Line, Account: p.Account, Status: p.Status, Elided: p.Elided, Note: p.Note}
		amts := j.Styles.Amts(ledger.Mixed{p.Amount.Commodity: p.Amount.Q})
		if len(amts) > 0 {
			pv.Amount = amts[0]
		} else {
			pv.Amount = ledger.Amt{Commodity: p.Amount.Commodity, Quantity: "0", Text: j.Styles.Format(p.Amount.Commodity, p.Amount.Q)}
		}
		if p.Cost != nil {
			pv.Cost = j.Styles.Format(p.Cost.Commodity, p.Cost.Q)
		}
		v.Postings = append(v.Postings, pv)
		abs := func(x *ledger.Posting) float64 { f, _ := x.Amount.Q.Float64(); if f < 0 { return -f }; return f }
		if !moneyAccount(p.Account) && (best == nil || abs(p) > abs(best)) {
			best = p
		}
		if any == nil || abs(p) > abs(any) {
			any = p
		}
	}
	if best == nil {
		best = any
	}
	if best != nil {
		if amts := j.Styles.Amts(ledger.Mixed{best.Amount.Commodity: best.Amount.Q}); len(amts) > 0 {
			v.Amount = amts[0]
		}
	}
	v.Txn = ledger.TxnOf(j, t, time.Time{})
	return v
}

func moneyAccount(a string) bool {
	l := strings.ToLower(a)
	return strings.HasPrefix(l, "assets") || strings.HasPrefix(l, "liabilities") || strings.HasPrefix(l, "equity")
}

/* SDOC: API
* GET /ledger/rules — CSV Import Rules Files

	#+BEGIN_EXAMPLE
	GET /ledger/rules
	-> {"Ok": true, "Rules": [{"Name": "bank/chequing.csv.rules", "File": "/home/me/org/bank/chequing.csv.rules", "Account": "Assets:Bank:Chequing"}]}
	#+END_EXAMPLE

	Every =.rules= file under the org directories (hledger's CSV rules,
	which =/ledger/import= reads), with the =account1= each one names.
EDOC */
func RequestLedgerRules(w http.ResponseWriter, r *http.Request) {
	if featureOff(w, "ledger") {
		return
	}
	type rf struct{ Name, File, Account string }
	out := []rf{}
	for _, d := range Conf().Server.OrgDirs {
		root, err := filepath.Abs(d)
		if err != nil {
			continue
		}
		filepath.Walk(root, func(p string, info os.FileInfo, err error) error {
			if err != nil {
				return nil
			}
			if info.IsDir() {
				if p != root && (strings.HasPrefix(info.Name(), ".") || info.Name() == "node_modules") {
					return filepath.SkipDir
				}
				return nil
			}
			if strings.HasSuffix(strings.ToLower(p), ".rules") {
				acct := ""
				if b, err := os.ReadFile(p); err == nil {
					if rules, err := ledger.ParseCsvRules(string(b)); err == nil {
						acct = rules.Account1
					}
				}
				out = append(out, rf{relToOrgDir(p), p, acct})
			}
			return nil
		})
	}
	dynJson(w, map[string]interface{}{"Ok": true, "Rules": out})
}

// ---------------------------------------------------------------------------
// POST /ledger/add
// ---------------------------------------------------------------------------

// LedgerAddRequest writes one transaction (Txn) or many (Txns).
type LedgerAddRequest struct {
	Source  string
	Block   string
	Dialect string // for a file (or block) made by this request
	Create  bool
	Txn     *ledger.NewTxn
	Txns    []ledger.NewTxn
	// Write even when the journal has errors on the new lines.
	Force bool
	// Answer what would be written, write nothing.
	DryRun bool
	// Makes a retry safe: a request with an Id already written answers
	// what that write answered (Repeat true) and writes nothing.
	Id string
}

type LedgerAdded struct {
	Line     int
	Lines    []string
	Problems []ledger.Problem
}

/* SDOC: API
* POST /ledger/add — Write Transactions

	#+BEGIN_EXAMPLE
	POST /ledger/add
	{"Source": "home.ledger", "Txn": {"Date": "2026-12-22", "Status": "*", "Payee": "Safeway",
	  "Postings": [{"Account": "Expenses:Groceries", "Amount": "40+4.10"}, {"Account": "Assets:Bank"}]}}
	-> {"Ok": true, "File": "/home/me/org/home.ledger", "Name": "home.ledger", "Dialect": "ledger",
	    "Added": [{"Line": 212, "Lines": ["2026/12/22 * Safeway", "    Expenses:Groceries      $44.10", "    Assets:Bank"]}]}
	#+END_EXAMPLE

	Writes a transaction (=Txn=) or several (=Txns=, all or none) into a
	source, in the syntax the source is written in and laid out the way it
	lays transactions out, after the last transaction of its day. An amount
	is as typed: =12.50=, =$12.50=, =40+4.10=, =12.50 CAD=; one posting
	may leave it out. In beancount, an account the journal never opens is
	opened (dated the transaction's day) unless the =auto_accounts= plugin
	is on.

	With no =Source= it goes to the journal with the most transactions.
	=Block= picks an org file's source block (its =#+NAME:=, index or
	=line:N=; the last one otherwise). =Create= makes a file that is not
	there (a name inside the org directories; =Dialect= =ledger=,
	=hledger= or =beancount= picks the syntax and the extension when there
	is none), or a block in an org file that has none.

	A transaction the journal reads with an error on its lines (it does not
	balance, a balance assertion fails) is refused and nothing is written,
	unless =Force=. =DryRun= answers the lines and problems without writing.

	=Id= (any string a client makes, such as a uuid) makes a retry safe: a
	phone whose request was cut off sends it again with the same =Id=, and
	if the first one was written it gets that answer back with
	="Repeat": true= and nothing is written twice. Ids are kept 30 days.
EDOC */
func PostLedgerAdd(w http.ResponseWriter, r *http.Request) {
	if featureOff(w, "ledger") {
		return
	}
	var req LedgerAddRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		ledgerFail(w, "bad request: %v", err)
		return
	}
	txns := req.Txns
	if req.Txn != nil {
		txns = append([]ledger.NewTxn{*req.Txn}, txns...)
	}
	if len(txns) == 0 {
		ledgerFail(w, "no transaction to write")
		return
	}
	ledgerWriteMu.Lock()
	defer ledgerWriteMu.Unlock()
	if req.Id != "" && !req.DryRun {
		if prev, ok := ledgerAddIds.get(req.Id); ok {
			prev["Repeat"] = true
			dynJson(w, prev)
			return
		}
	}
	create := req.Create && !req.DryRun
	t, err := ledgerTargetOf(req.Source, req.Block, req.Dialect, create)
	if err != nil {
		if req.DryRun && req.Create {
			// A preview for a file not made yet: lay it out on an empty one.
			t = &ledgerTarget{File: req.Source, Name: req.Source, Dialect: req.Dialect, lines: []string{}}
			if t.Dialect == "" {
				t.Dialect = ledger.DialectOf(req.Source)
			}
			t.j = ledger.NewJournal()
		} else {
			ledgerFail(w, "%v", err)
			return
		}
	}
	added := []LedgerAdded{}
	bad := []string{}
	for i, nt := range txns {
		line, lines, probs, err := t.add(nt)
		if err != nil {
			ledgerFail(w, "transaction %d (%s %s): %v", i+1, nt.Date, nt.Payee, err)
			return
		}
		for _, p := range probs {
			if p.Severity == "error" {
				bad = append(bad, fmt.Sprintf("%s %s: %s", nt.Date, nt.Payee, p.Msg))
			}
		}
		added = append(added, LedgerAdded{Line: line, Lines: lines, Problems: probs})
	}
	// Later transactions move earlier ones down: say where each ended up.
	relocate(t, added)
	answer := map[string]interface{}{"Ok": true, "File": t.File, "Name": t.Name, "Dialect": t.Dialect, "Added": added}
	if len(bad) > 0 && !req.Force {
		answer["Ok"] = false
		answer["Msg"] = "not written: " + strings.Join(bad, "; ")
		dynJson(w, answer)
		return
	}
	if req.DryRun {
		dynJson(w, answer)
		return
	}
	if err := t.write(); err != nil {
		ledgerFail(w, "%v", err)
		return
	}
	if req.Id != "" {
		ledgerAddIds.put(req.Id, answer)
	}
	dynJson(w, answer)
}

// relocate finds each added transaction's final line, by its text.
func relocate(t *ledgerTarget, added []LedgerAdded) {
	used := map[int]bool{}
	for i := range added {
		if len(added[i].Lines) == 0 {
			continue
		}
		for k := 0; k+len(added[i].Lines) <= len(t.lines); k++ {
			if used[k] || t.lines[k] != added[i].Lines[0] {
				continue
			}
			same := true
			for m, l := range added[i].Lines {
				if t.lines[k+m] != l {
					same = false
					break
				}
			}
			if same {
				used[k] = true
				shift := k + 1 - added[i].Line
				added[i].Line = k + 1
				for p := range added[i].Problems {
					added[i].Problems[p].Line += shift
				}
				break
			}
		}
	}
}

// ---------------------------------------------------------------------------
// POST /ledger/status
// ---------------------------------------------------------------------------

/* SDOC: API
* POST /ledger/status — Clear, Mark Pending, Reconcile

	#+BEGIN_EXAMPLE
	POST /ledger/status
	{"File": "/home/me/org/home.ledger", "Line": 212, "Status": "toggle"}
	-> {"Ok": true, "Status": "*", "Text": "2026/12/22 * Safeway"}
	#+END_EXAMPLE

	Sets the mark on a transaction's first line, or on one posting's
	line: =*= cleared, =!= pending, == (nothing) uncleared, =toggle=
	(cleared, or uncleared when it was cleared). =Lines= sets several at
	once (a reconcile session's ticks), each =Line= of the same file.
	Beancount's =txn= is its unmarked transaction.
EDOC */
func PostLedgerStatus(w http.ResponseWriter, r *http.Request) {
	if featureOff(w, "ledger") {
		return
	}
	var req struct {
		File   string
		Line   int
		Lines  []int
		Status string
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		ledgerFail(w, "bad request: %v", err)
		return
	}
	lines := req.Lines
	if req.Line > 0 {
		lines = append(lines, req.Line)
	}
	if len(lines) == 0 {
		ledgerFail(w, "no line")
		return
	}
	ledgerWriteMu.Lock()
	defer ledgerWriteMu.Unlock()
	t, err := ledgerTargetAt(req.File)
	if err != nil {
		ledgerFail(w, "%v", err)
		return
	}
	texts := []string{}
	status := ""
	for _, ln := range lines {
		txn, po := findLedgerLine(t.j, t.File, ln)
		if txn == nil {
			ledgerFail(w, "line %d of %s is not a transaction or a posting", ln, t.Name)
			return
		}
		cur := txn.Status
		if po != nil {
			cur = po.Status
		}
		if txn.Dialect == "beancount" && cur == "*" && po == nil {
			cur = "*"
		}
		status = req.Status
		if status == "toggle" {
			status = "*"
			if cur == "*" {
				status = ""
			}
		}
		if status != "" && status != "*" && status != "!" {
			ledgerFail(w, "a status is *, ! or nothing, not %q", status)
			return
		}
		raw := t.lines[ln-1]
		ind := ""
		if t.org {
			ind = raw[:len(raw)-len(strings.TrimLeft(raw, " \t"))]
			if po != nil {
				ind = t.indent
			}
			raw = strings.TrimPrefix(raw, ind)
		}
		nl, err := ledger.SetStatus(raw, status, txn.Dialect, po == nil)
		if err != nil {
			ledgerFail(w, "line %d: %v", ln, err)
			return
		}
		t.lines[ln-1] = ind + nl
		texts = append(texts, ind+nl)
	}
	if err := t.write(); err != nil {
		ledgerFail(w, "%v", err)
		return
	}
	dynJson(w, map[string]interface{}{"Ok": true, "Status": status, "Text": strings.Join(texts, "\n")})
}

// ledgerTargetAt opens a file that holds a transaction for editing.
func ledgerTargetAt(file string) (*ledgerTarget, error) {
	p, ok := insideOrgDirs(file)
	if !ok {
		return nil, fmt.Errorf("%s is not inside the org directories", file)
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return nil, err
	}
	t := &ledgerTarget{File: p, Name: relToOrgDir(p), Dialect: ledger.DialectOf(p)}
	t.org = strings.EqualFold(filepath.Ext(p), ".org")
	t.lines = strings.Split(strings.TrimRight(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n"), "\n")
	text := strings.Join(t.lines, "\n")
	if t.org {
		blocks := ledger.OrgBlocks(text)
		t.j = ledger.Parse(ledger.Chunks(p, blocks), ledgerOptions())
	} else {
		t.j = ledger.ParseText(p, text, ledgerOptions())
	}
	return t, nil
}

func findLedgerLine(j *ledger.Journal, file string, ln int) (*ledger.Transaction, *ledger.Posting) {
	for _, t := range j.Transactions {
		if t.File != file || t.Synthetic {
			continue
		}
		if t.Line == ln {
			return t, nil
		}
		if ln > t.Line && ln <= t.EndLine {
			for _, p := range t.Postings {
				if p.Line == ln {
					return t, p
				}
			}
		}
	}
	return nil, nil
}

// ---------------------------------------------------------------------------
// POST /ledger/replace
// ---------------------------------------------------------------------------

/* SDOC: API
* POST /ledger/replace — Edit Or Delete A Transaction

	#+BEGIN_EXAMPLE
	POST /ledger/replace
	{"File": "/home/me/org/home.ledger", "Line": 212, "Payee": "Safeway",
	 "Txn": {"Date": "2026-12-21", "Payee": "Safeway", "Postings": [...]}}
	-> {"Ok": true, "Line": 205, "Lines": [...]}
	#+END_EXAMPLE

	Replaces the transaction whose first line is =Line= with =Txn= (moved
	to keep date order when its date changed), or deletes it when there is
	no =Txn=. =Payee=, when given, must be the payee on that line still: a
	file edited since the client read it answers an error instead of
	changing the wrong transaction. Refused, as =/ledger/add= refuses, when
	the new one has errors (=Force= writes anyway).
EDOC */
func PostLedgerReplace(w http.ResponseWriter, r *http.Request) {
	if featureOff(w, "ledger") {
		return
	}
	var req struct {
		File  string
		Line  int
		Payee string
		Txn   *ledger.NewTxn
		Force bool
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		ledgerFail(w, "bad request: %v", err)
		return
	}
	ledgerWriteMu.Lock()
	defer ledgerWriteMu.Unlock()
	t, err := ledgerTargetAt(req.File)
	if err != nil {
		ledgerFail(w, "%v", err)
		return
	}
	old, po := findLedgerLine(t.j, t.File, req.Line)
	if old == nil || po != nil {
		ledgerFail(w, "line %d of %s is not the first line of a transaction (was the file changed?)", req.Line, t.Name)
		return
	}
	if req.Payee != "" && !strings.EqualFold(req.Payee, old.Payee) && !strings.EqualFold(req.Payee, old.RawPayee) {
		ledgerFail(w, "line %d is %q now, not %q: the file changed, read it again", req.Line, old.Payee, req.Payee)
		return
	}
	// Remove its lines, and one blank line so no gap is left doubled.
	from, to := old.Line, old.EndLine
	if to < len(t.lines) && strings.TrimSpace(t.lines[to]) == "" && (from < 2 || strings.TrimSpace(t.lines[from-2]) == "") {
		to++
	}
	t.lines = append(t.lines[:from-1], t.lines[to:]...)
	if t.org {
		blocks := ledger.OrgBlocks(strings.Join(t.lines, "\n"))
		// The block the transaction was in.
		for _, b := range blocks {
			if from > b.Begin && from <= b.End {
				t.block = strconv.Itoa(b.Index)
				begin := t.lines[b.Begin-1]
				t.indent = begin[:len(begin)-len(strings.TrimLeft(begin, " \t"))]
			}
		}
		t.Dialect = old.Dialect
	}
	t.parse()
	answer := map[string]interface{}{"Ok": true}
	if req.Txn != nil {
		line, lines, probs, err := t.add(*req.Txn)
		if err != nil {
			ledgerFail(w, "%v", err)
			return
		}
		for _, p := range probs {
			if p.Severity == "error" && !req.Force {
				ledgerFail(w, "not written: %s", p.Msg)
				return
			}
		}
		answer["Line"], answer["Lines"], answer["Problems"] = line, lines, probs
	}
	if err := t.write(); err != nil {
		ledgerFail(w, "%v", err)
		return
	}
	dynJson(w, answer)
}

// ---------------------------------------------------------------------------
// POST /ledger/import
// ---------------------------------------------------------------------------

/* SDOC: API
* POST /ledger/import — A Bank File As Draft Transactions

	#+BEGIN_EXAMPLE
	POST /ledger/import
	{"Source": "home.ledger", "Csv": "Date,Description,Debit,Credit\n12/20/2026,SAFEWAY #4521,84.10,\n...",
	 "RulesFile": "bank/chequing.csv.rules", "Account": "Assets:Bank:Chequing"}
	-> {"Ok": true, "Rows": [{"Row": 2, "Date": "2026-12-20", "Description": "SAFEWAY #4521",
	    "Amount": "$-84.10", "From": "learned", "Score": 1, "Duplicate": false,
	    "Txn": {"Date": "2026-12-20", "Status": "*", "Payee": "Safeway",
	            "Postings": [{"Account": "Assets:Bank:Chequing", "Amount": "$-84.10"}, {"Account": "Expenses:Groceries"}]}}]}
	#+END_EXAMPLE

	Reads a CSV export (=Csv=, its text) into draft transactions and writes
	nothing: send the ones to keep to =/ledger/add= as =Txns=. =Rules= (the
	text) or =RulesFile= (under the org directories) is an hledger CSV rules
	file; with neither, a =NAME.rules= beside a =CsvFile= is used, and with
	none at all the header row says which column is which. =Account= is the
	account the CSV is a statement of, when the rules do not say.

	Where no rule names the other account, it is learned from what was
	written before (=From= =learned=, =Score= how sure, =Suggestions= the
	next best): a naive Bayes model over the words of every earlier
	transaction's payee and bank description (an import keeps the bank's
	wording as =desc=), the direction and size of the money, and where the
	payee's lines went before. A correction is learned by writing it: the
	next import reads it from the journal. A row the journal already has
	is marked =Duplicate= with =DupWhy=: the bank's own id (=ref=, written
	on every imported transaction) first, then the same amount on the
	account within three days.

	=Text= (or =File=) takes any bank file in place of =Csv=: OFX 1.x and
	2.x, QFX and QBO, and CAMT .052, .053 and .054, told apart by their
	contents. The same rules file applies to them (a rule's =%field= can be
	=description=, =payee=, =memo=, =amount=, =ref=, =type=). A file with
	several accounts answers each in =Statements= (number, kind, currency,
	period, closing balance, and the journal account declared with that
	number: =account Assets:Bank:Chequing= with =; number: 12345678= under
	it, or beancount's =open= with =number:= metadata); =Statement= picks
	one. =Check= compares the bank's closing balance with what the account
	will hold once the new rows are written.
EDOC */
func PostLedgerImport(w http.ResponseWriter, r *http.Request) {
	if featureOff(w, "ledger") {
		return
	}
	var req struct {
		Source    string
		Block     string
		Csv       string
		CsvFile   string
		// Any bank file: CSV, OFX/QFX/QBO or CAMT, told apart by its
		// contents (and Name's extension).
		Text      string
		File      string
		Name      string
		Statement int // which statement of a file with several
		Rules     string
		RulesFile string
		Account   string
		Unknown   string
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		ledgerFail(w, "bad request: %v", err)
		return
	}
	if req.Csv == "" {
		req.Csv = req.Text
	}
	if req.CsvFile == "" {
		req.CsvFile = req.File
	}
	if req.Name == "" {
		req.Name = req.CsvFile
	}
	if req.Csv == "" && req.CsvFile != "" {
		p, ok := insideOrgDirs(req.CsvFile)
		if !ok {
			ledgerFail(w, "%s is not inside the org directories", req.CsvFile)
			return
		}
		b, err := os.ReadFile(p)
		if err != nil {
			ledgerFail(w, "%v", err)
			return
		}
		req.Csv = string(b)
		if req.Rules == "" && req.RulesFile == "" {
			if _, err := os.Stat(p + ".rules"); err == nil {
				req.RulesFile = p + ".rules"
			}
		}
	}
	if strings.TrimSpace(req.Csv) == "" {
		ledgerFail(w, "nothing to import: send the file's Text or name its File")
		return
	}
	if req.Rules == "" && req.RulesFile != "" {
		p, ok := insideOrgDirs(req.RulesFile)
		if !ok {
			ledgerFail(w, "%s is not inside the org directories", req.RulesFile)
			return
		}
		b, err := os.ReadFile(p)
		if err != nil {
			ledgerFail(w, "%v", err)
			return
		}
		req.Rules = string(b)
	}
	rules, err := ledger.ParseCsvRules(req.Rules)
	if err != nil {
		ledgerFail(w, "the rules: %v", err)
		return
	}
	var j *ledger.Journal
	dialect := "ledger"
	if len(ledgerSources()) > 0 {
		j, _, err = loadLedger("", "")
		if err != nil {
			ledgerFail(w, "%v", err)
			return
		}
	}
	com := ""
	if t, err := ledgerTargetOf(req.Source, req.Block, "", false); err == nil {
		dialect = t.Dialect
		// The target's own commodity, not the one every journal together
		// uses most: a CAD beancount file beside a dollar ledger.
		com = ledger.MainCommodity(t.j)
	}
	if com == "" {
		com = commodityOf(j)
	}
	if format := ledger.StatementFormat(req.Name, req.Csv); format != "csv" {
		importStatement(w, req.Name, req.Csv, req.Statement, rules, j, ledger.ImportOptions{Account: req.Account, Unknown: req.Unknown, Dialect: dialect, Commodity: com})
		return
	}
	rows, err := ledger.ImportCsv(req.Csv, rules, j, ledger.ImportOptions{Account: req.Account, Unknown: req.Unknown, Dialect: dialect, Commodity: com})
	if err != nil {
		ledgerFail(w, "%v", err)
		return
	}
	dynJson(w, map[string]interface{}{"Ok": true, "Format": "csv", "Rows": rows, "Dialect": dialect, "Account": firstOf(rules.Account1, req.Account)})
}

func commodityOf(j *ledger.Journal) string {
	if j != nil {
		if c := ledger.MainCommodity(j); c != "" {
			return c
		}
	}
	return defaultCommodity()
}
