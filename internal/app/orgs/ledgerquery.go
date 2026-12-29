package orgs

// The query language over the books (internal/common/ledger/bql*.go),
// saved queries, and fetching prices.

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gorilla/mux"
	"github.com/ihdavids/orgs/internal/common/ledger"
)

func registerLedgerQueryRoutes(api *mux.Router) {
	api.HandleFunc("/ledger/query", RequestLedgerQuery).Methods("GET", "POST")
	api.HandleFunc("/ledger/query/complete", RequestLedgerQueryComplete).Methods("GET")
	api.HandleFunc("/ledger/queries", RequestLedgerQueries).Methods("GET")
	api.HandleFunc("/ledger/queries/save", PostLedgerQuerySave).Methods("POST")
	api.HandleFunc("/ledger/prices/fetch", PostLedgerPricesFetch).Methods("POST")
}

/* SDOC: API
* GET|POST /ledger/query — Ask The Books A Question

	#+BEGIN_EXAMPLE
	POST /ledger/query
	{"Query": "SELECT account, sum(position) WHERE account ~ 'Expenses' AND year = 2026 GROUP BY account ORDER BY 2 DESC", "Source": ""}
	-> {"Ok": true, "Result": {"Kind": "select", "Columns": [{"Name": "account", "Type": "str"}, ...],
	    "Rows": [[{"Type": "str", "Text": "Expenses:Housing:Rent"}, {"Type": "inventory", "Text": "$22,200.00", "Amts": [...]}]]},
	    "Org": "| account | sum_position |\n...", "Text": "...", "Csv": "...", "Ms": 3}
	#+END_EXAMPLE

	Runs a query in orgs' own language, modelled on beancount's BQL, over
	any of the books - ledger, hledger and beancount alike, no beancount
	needed: =SELECT … FROM … WHERE … GROUP BY … ORDER BY … PIVOT BY …
	LIMIT=, and the shorthands =BALANCES=, =JOURNAL 'pattern'=, =PRINT=
	and =RUN name= (a saved query). The =Result= keeps each value's type and
	numbers for a client that charts it; =Org=, =Text= and =Csv= are the
	same table written out. A mistake answers =Ok= false with =Line=,
	=Col= and a hint (=unknown column 'acount' at 1:8 (did you mean
	account?)=). GET takes =q=, =source=.
EDOC */
func RequestLedgerQuery(w http.ResponseWriter, r *http.Request) {
	if featureOff(w, "ledger") {
		return
	}
	var req struct{ Query, Source, Block string }
	if r.Method == "POST" {
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			ledgerFail(w, "bad request: %v", err)
			return
		}
	} else {
		q := r.URL.Query()
		req.Query, req.Source, req.Block = q.Get("q"), q.Get("source"), q.Get("block")
	}
	if strings.TrimSpace(req.Query) == "" {
		ledgerFail(w, "no Query")
		return
	}
	j, _, err := loadLedger(req.Source, req.Block)
	if err != nil {
		ledgerFail(w, "%v", err)
		return
	}
	start := time.Now()
	res, err := runQuery(j, req.Query)
	if err != nil {
		out := map[string]interface{}{"Ok": false, "Msg": err.Error()}
		if qe, ok := err.(*ledger.QueryError); ok {
			out["Line"], out["Col"], out["Hint"] = qe.Line, qe.Col, qe.Hint
		}
		dynJson(w, out)
		return
	}
	dynJson(w, map[string]interface{}{"Ok": true, "Result": res, "Org": strings.Join(res.OrgLines(j), "\n"), "Text": res.Text(),
		"Csv": res.CSV(), "Ms": time.Since(start).Milliseconds()})
}

/* SDOC: API
* GET /ledger/query/complete — What A Query Can Say Next

	#+BEGIN_EXAMPLE
	GET /ledger/query/complete?q=SELECT%20acc&cursor=10
	-> {"Ok": true, "Items": ["account", "account_sortkey", "account_type"]}
	#+END_EXAMPLE

	Keywords, columns, functions and aggregates at the cursor (a count of
	characters), and the books' account names inside a string after
	=account ~=, =JOURNAL= or =has_account(=.
EDOC */
func RequestLedgerQueryComplete(w http.ResponseWriter, r *http.Request) {
	if featureOff(w, "ledger") {
		return
	}
	q := r.URL.Query()
	text := q.Get("q")
	cur, err := strconv.Atoi(q.Get("cursor"))
	if err != nil || cur > len([]rune(text)) || cur < 0 {
		cur = len([]rune(text))
	}
	// The language counts bytes; the cursor came as characters.
	cur = len(string([]rune(text)[:cur]))
	j, _, _ := loadLedger(q.Get("source"), "")
	if j == nil {
		j = ledger.NewJournal()
	}
	dynJson(w, map[string]interface{}{"Ok": true, "Items": ledger.QueryCompletions(text, cur, j)})
}

// LedgerSavedQuery is a query kept in the books or in org.
type LedgerSavedQuery struct {
	Name  string
	Query string
	File  string
	Line  int
	// beancount (a query directive) or org (a named bql block).
	From string
}

var bqlBlockRe = regexp.MustCompile(`(?i)^\s*#\+begin_src\s+(bql|beancount-query|bean-query)\b`)
var nameKwRe = regexp.MustCompile(`(?i)^\s*#\+name:\s*(.+?)\s*$`)

// savedQueries is every saved query: beancount query directives, and every
// #+NAME:d bql source block in the org files.
func savedQueries(j *ledger.Journal) []LedgerSavedQuery {
	out := []LedgerSavedQuery{}
	if j != nil {
		for _, s := range j.SavedQueries() {
			out = append(out, LedgerSavedQuery{Name: s.Name, Query: s.Query, File: s.File, Line: s.Line, From: "beancount"})
		}
	}
	for _, f := range queryFiles() {
		b, err := os.ReadFile(f)
		if err != nil || !strings.Contains(strings.ToLower(string(b)), "query") && !strings.Contains(strings.ToLower(string(b)), "bql") {
			continue
		}
		for _, q := range bqlBlocks(strings.Split(string(b), "\n")) {
			q.File = f
			out = append(out, q)
		}
	}
	sort.SliceStable(out, func(a, b int) bool { return strings.ToLower(out[a].Name) < strings.ToLower(out[b].Name) })
	return out
}

// bqlBlocks are the named bql blocks of an org file's lines (Line is the
// #+NAME: line, from 1).
func bqlBlocks(lines []string) []LedgerSavedQuery {
	out := []LedgerSavedQuery{}
	for i := 0; i < len(lines); i++ {
		if !bqlBlockRe.MatchString(lines[i]) {
			continue
		}
		name, nameLine := "", 0
		for k := i - 1; k >= 0 && k >= i-4; k-- {
			if m := nameKwRe.FindStringSubmatch(lines[k]); m != nil {
				name, nameLine = m[1], k+1
				break
			}
			if !strings.HasPrefix(strings.TrimSpace(lines[k]), "#+") {
				break
			}
		}
		body := []string{}
		k := i + 1
		for ; k < len(lines) && !strings.HasPrefix(strings.ToLower(strings.TrimSpace(lines[k])), "#+end_src"); k++ {
			body = append(body, strings.TrimPrefix(lines[k], ","))
		}
		if name != "" {
			out = append(out, LedgerSavedQuery{Name: name, Query: strings.TrimSpace(strings.Join(body, "\n")), Line: nameLine, From: "org"})
		}
		i = k
	}
	return out
}

/* SDOC: API
* GET /ledger/queries — Saved Queries

	#+BEGIN_EXAMPLE
	GET /ledger/queries
	-> {"Ok": true, "Queries": [{"Name": "food-by-month", "Query": "SELECT ...", "File": "...", "Line": 12, "From": "org"}]}
	#+END_EXAMPLE

	Every saved query: beancount =query "name" "SELECT …"= directives, and
	every =#+NAME:=d =bql= source block in the org files - which also run
	in place with C-c C-c, as babel blocks. =RUN name= runs one by name.
EDOC */
func RequestLedgerQueries(w http.ResponseWriter, r *http.Request) {
	if featureOff(w, "ledger") {
		return
	}
	j, _, _ := loadLedger(r.URL.Query().Get("source"), "")
	qs := savedQueries(j)
	for i := range qs {
		qs[i].File = relToOrgDirOrAbs(qs[i].File)
	}
	dynJson(w, map[string]interface{}{"Ok": true, "Queries": qs})
}

/* SDOC: API
* POST /ledger/queries/save — Keep A Query

	#+BEGIN_EXAMPLE
	POST /ledger/queries/save
	{"Name": "food-by-month", "Query": "SELECT month, sum(position) WHERE account ~ 'Food' GROUP BY month", "About": "what food costs"}
	-> {"Ok": true, "File": "/home/me/org/queries.org", "Line": 7}
	#+END_EXAMPLE

	Keeps a query as a named =bql= block under a heading in an org file
	(=File=, under the org directories; =queries.org= in the first one by
	default), replacing the block of that name when the file has one.
	=Delete= takes it out (heading and all). The query is checked first: one
	that does not read is refused. Saved queries in beancount files are
	read, not written.
EDOC */
func PostLedgerQuerySave(w http.ResponseWriter, r *http.Request) {
	if featureOff(w, "ledger") {
		return
	}
	var req struct {
		Name, Query, About, File string
		Delete                   bool
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		ledgerFail(w, "bad request: %v", err)
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" || strings.ContainsAny(req.Name, "\n\r") {
		ledgerFail(w, "a query needs a Name on one line")
		return
	}
	if !req.Delete {
		if _, err := ledger.NewJournal().Query(req.Query, ledgerNow()); err != nil {
			if _, ok := err.(*ledger.QueryError); ok {
				ledgerFail(w, "the query: %v", err)
				return
			}
		}
	}
	p, ok := insideOrgDirs(firstOf(req.File, "queries.org"))
	if !ok || !strings.EqualFold(filepath.Ext(p), ".org") {
		ledgerFail(w, "%s is not an org file inside the org directories", req.File)
		return
	}
	lines := []string{}
	if b, err := os.ReadFile(p); err == nil {
		lines = strings.Split(strings.TrimRight(string(b), "\n"), "\n")
	} else if !os.IsNotExist(err) {
		ledgerFail(w, "%v", err)
		return
	} else if req.Delete {
		ledgerFail(w, "no query %q in %s", req.Name, relToOrgDir(p))
		return
	} else {
		lines = []string{"#+TITLE: Queries", "", "Questions to ask the books: each block runs where it is (C-c C-c), and from worg, VS Code and =orgs ledger query -saved NAME=."}
	}
	body := []string{}
	for _, l := range strings.Split(strings.TrimSpace(req.Query), "\n") {
		if strings.HasPrefix(strings.TrimSpace(l), "*") || strings.HasPrefix(strings.TrimSpace(l), "#+") {
			l = "," + l
		}
		body = append(body, l)
	}
	block := []string{"#+NAME: " + req.Name, "#+BEGIN_SRC bql"}
	block = append(append(block, body...), "#+END_SRC")
	at := -1
	for _, q := range bqlBlocks(lines) {
		if q.Name == req.Name {
			at = q.Line - 1
		}
	}
	if at < 0 && req.Delete {
		ledgerFail(w, "no query %q in %s", req.Name, relToOrgDir(p))
		return
	}
	line := 0
	if at >= 0 {
		// The block's own lines, from its #+NAME: to its #+END_SRC.
		end := at
		for end < len(lines) && !strings.HasPrefix(strings.ToLower(strings.TrimSpace(lines[end])), "#+end_src") {
			end++
		}
		if req.Delete {
			from := at
			// Its heading too, when the heading holds nothing else.
			// Its heading too, when the heading holds nothing else (a line
			// about it aside).
			h := at - 1
			for h >= 0 && !strings.HasPrefix(lines[h], "*") && !strings.HasPrefix(strings.ToLower(strings.TrimSpace(lines[h])), "#+") {
				h--
			}
			if h >= 0 && strings.HasPrefix(lines[h], "* ") {
				rest := end + 1
				for rest < len(lines) && strings.TrimSpace(lines[rest]) == "" {
					rest++
				}
				if rest >= len(lines) || strings.HasPrefix(lines[rest], "*") {
					from, end = h, rest-1
					for from > 0 && strings.TrimSpace(lines[from-1]) == "" {
						from--
					}
				}
			}
			lines = append(lines[:from], lines[end+1:]...)
		} else {
			lines = append(append(append([]string{}, lines[:at]...), block...), lines[end+1:]...)
			line = at + 1
		}
	} else {
		lines = append(lines, "", "* "+req.Name)
		if req.About != "" {
			lines = append(lines, strings.TrimSpace(req.About))
		}
		line = len(lines) + 1
		lines = append(lines, block...)
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		ledgerFail(w, "%v", err)
		return
	}
	if err := writeLines(p, append(lines, "")); err != nil {
		ledgerFail(w, "%v", err)
		return
	}
	dynJson(w, map[string]interface{}{"Ok": true, "File": p, "Name": relToOrgDir(p), "Line": line})
}

/* SDOC: API
* POST /ledger/prices/fetch — Fetch Prices

	#+BEGIN_EXAMPLE
	POST /ledger/prices/fetch
	{"From": "2026-12-01", "To": "2026-12-22", "DryRun": true}
	-> {"Ok": true, "Lines": ["P 2026-12-01 VTI $289.10", ...], "Unmapped": ["XEQT"], "Skipped": 12,
	    "Errors": [], "File": "/home/me/org/prices.ledger"}
	#+END_EXAMPLE

	Fetches prices for what the books hold between =From= and =To= (the
	last 30 days when not given) from the sources =ledger.prices= names
	(nothing is fetched when it names none), skipping days the books
	already price, and writes them as =P= lines (beancount: =price=) at the
	end of =ledger.prices.file= (=prices.ledger= or =prices.beancount=
	beside the main journal; make sure the journal =include=s it), or
	=File=. =DryRun= answers the lines and writes nothing. A source is sent
	only the symbol and the days: no account, amount or holding. =Unmapped=
	are held commodities nothing says where to price.
EDOC */
func PostLedgerPricesFetch(w http.ResponseWriter, r *http.Request) {
	if featureOff(w, "ledger") {
		return
	}
	var req struct {
		Source, From, To, File string
		DryRun                 bool
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		ledgerFail(w, "bad request: %v", err)
		return
	}
	set := Conf().Server.Ledger.Prices
	if len(set.Sources) == 0 {
		ledgerFail(w, "no price sources: name some under ledger.prices.sources in the settings (ecb, yahoo, alphavantage, coingecko); nothing is fetched until you do")
		return
	}
	now := ledgerNow()
	from, to := now.AddDate(0, 0, -30), now
	for _, d := range []struct {
		s string
		t *time.Time
	}{{req.From, &from}, {req.To, &to}} {
		if d.s == "" {
			continue
		}
		x, err := time.Parse("2006-01-02", d.s)
		if err != nil {
			ledgerFail(w, "%q is not YYYY-MM-DD", d.s)
			return
		}
		*d.t = x
	}
	j, _, err := loadLedger(req.Source, "")
	if err != nil {
		ledgerFail(w, "%v", err)
		return
	}
	t, err := ledgerTargetOf(req.Source, "", "", false)
	if err != nil {
		ledgerFail(w, "%v", err)
		return
	}
	cfg := ledger.PriceFetchConfig{Symbols: set.Symbols, Quote: set.Quote, Sources: map[string]ledger.PriceSource{}}
	for _, s := range set.Sources {
		src, err := ledger.NewPriceSource(ledger.PriceSourceConfig{Name: s.Name, BaseURL: s.BaseUrl, APIKey: hookSecret(s.ApiKey)}, nil)
		if err != nil {
			ledgerFail(w, "ledger.prices.sources: %v", err)
			return
		}
		cfg.Sources[strings.ToLower(s.Name)] = src
	}
	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()
	res := j.FetchPrices(ctx, cfg, from, to)
	dialect := t.Dialect
	if dialect == "" {
		dialect = j.Dialect
	}
	lines := j.PriceLines(res.Prices, dialect)
	name := req.File
	if name == "" {
		name = set.File
	}
	if name == "" {
		name = "prices.ledger"
		if dialect == "beancount" {
			name = "prices.beancount"
		}
	}
	if !filepath.IsAbs(name) {
		name = filepath.Join(filepath.Dir(t.File), name)
	}
	p, ok := insideOrgDirs(name)
	if !ok {
		ledgerFail(w, "%s is not inside the org directories", name)
		return
	}
	errs := []string{}
	errs = append(errs, res.Errors...)
	out := map[string]interface{}{"Ok": true, "Lines": lines, "Unmapped": res.Unmapped, "Skipped": res.Skipped, "Errors": errs, "File": p,
		"Name": relToOrgDir(p), "Included": ledgerIncludes(j, p)}
	if req.DryRun || len(lines) == 0 {
		dynJson(w, out)
		return
	}
	old, err := os.ReadFile(p)
	if err != nil && !os.IsNotExist(err) {
		ledgerFail(w, "%v", err)
		return
	}
	text := string(old)
	if text != "" && !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	if text == "" {
		text = "; Prices fetched by orgs ledger prices.\n"
		if dialect == "beancount" {
			text = strings.Replace(text, ";", ";;", 1)
		}
	}
	text += strings.Join(lines, "\n") + "\n"
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		ledgerFail(w, "%v", err)
		return
	}
	out["Wrote"] = len(lines)
	dynJson(w, out)
}

// ledgerIncludes says whether the books read file (it is a source, or
// included by one): a prices file nobody includes changes nothing.
func ledgerIncludes(j *ledger.Journal, file string) bool {
	for _, f := range j.Included {
		if f == file {
			return true
		}
	}
	for _, s := range ledgerSources() {
		if s.File == file {
			return true
		}
	}
	return false
}

// runQuery runs a query; RUN NAME also finds the queries saved in org
// (named bql blocks), which the journal alone does not know.
func runQuery(j *ledger.Journal, text string) (*ledger.QueryResult, error) {
	t := strings.TrimSpace(text)
	if len(t) > 4 && strings.EqualFold(t[:4], "RUN ") {
		name := strings.Trim(strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(t[4:]), ";")), "'\"")
		for _, s := range j.SavedQueries() {
			if strings.EqualFold(s.Name, name) {
				return j.Query(text, ledgerNow())
			}
		}
		for _, q := range savedQueries(nil) {
			if strings.EqualFold(q.Name, name) {
				return j.Query(q.Query, ledgerNow())
			}
		}
	}
	return j.Query(text, ledgerNow())
}

// queryFiles is where saved queries may be: every org file the database
// holds or the books read, and queries.org (written here, perhaps not yet
// loaded).
func queryFiles() []string {
	seen := map[string]bool{}
	out := []string{}
	add := func(f string) {
		a, err := filepath.Abs(f)
		if err != nil || seen[a] || !strings.EqualFold(filepath.Ext(a), ".org") {
			return
		}
		seen[a] = true
		out = append(out, a)
	}
	for _, f := range GetDb().GetFiles() {
		add(f)
	}
	for _, f := range ledgerFiles() {
		add(f)
	}
	if p, ok := insideOrgDirs("queries.org"); ok {
		if _, err := os.Stat(p); err == nil {
			add(p)
		}
	}
	return out
}
