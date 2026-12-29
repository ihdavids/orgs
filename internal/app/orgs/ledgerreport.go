package orgs

// Finances, the reports half: the statements, net worth, holdings, budgets
// and the rest (internal/common/ledger does the arithmetic), the dashboard,
// org files made of them, and the real ledger/hledger/bean-query when they
// are installed.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"math/big"

	"github.com/gorilla/mux"
	"github.com/ihdavids/orgs/internal/common/ledger"
)

func registerLedgerReportRoutes(api *mux.Router) {
	api.HandleFunc("/ledger/reports", RequestLedgerReports).Methods("GET")
	api.HandleFunc("/ledger/report/{kind}", RequestLedgerReport).Methods("GET")
	api.HandleFunc("/ledger/dashboard", RequestLedgerDashboard).Methods("GET")
	api.HandleFunc("/ledger/report/save", PostLedgerReportSave).Methods("POST")
	api.HandleFunc("/ledger/budget/new", PostLedgerBudgetNew).Methods("POST")
	api.HandleFunc("/ledger/tools", RequestLedgerTools).Methods("GET")
	api.HandleFunc("/ledger/cli", PostLedgerCli).Methods("POST")
}

// reportOptions is a request's report options: the filter, and interval,
// value (units, cost, market) and commodity.
func reportOptions(f ledger.Filter, get func(string) string) (ledger.ReportOptions, error) {
	o := ledger.ReportOptions{Filter: f, Now: ledgerNow()}
	if iv := get("interval"); iv != "" {
		o.Interval = ledger.NormInterval(iv)
		if o.Interval == "" {
			return o, fmt.Errorf("interval=%s: it is daily, weekly, monthly, quarterly, yearly or none", iv)
		}
	}
	o.Value = get("value")
	o.Commodity = get("commodity")
	return o, nil
}

// reportInputs gathers what reports read from org files besides the
// journal: every table named budget (or budget-anything) and goals.
func reportInputs(j *ledger.Journal, get func(string) string) (ledger.ReportInputs, []string) {
	if get == nil {
		get = func(string) string { return "" }
	}
	budgetName := get("budget")
	limit, _ := strconv.Atoi(get("limit"))
	in := ledger.ReportInputs{Limit: limit}
	notes := []string{}
	now := ledgerNow()
	// The forecast's words: whatif (lines, ; or newline apart), low
	// ($500 or Assets:Bank:Chequing $500, comma apart), until, cash.
	for _, w := range splitWhatIf(get("whatif")) {
		a, err := j.ParseForecastAdjust(w, now)
		if err != nil {
			notes = append(notes, fmt.Sprintf("what if %q: %v", w, err))
			continue
		}
		in.Scenario = append(in.Scenario, a)
	}
	in.ScenarioName = get("scenario")
	for _, l := range splitLows(get("low")) {
		if l = strings.TrimSpace(l); l == "" {
			continue
		}
		acct, amt := "", l
		if i := strings.LastIndexAny(l, " \t"); i > 0 && strings.Contains(l[:i], ":") {
			acct, amt = strings.TrimSpace(l[:i]), strings.TrimSpace(l[i+1:])
		}
		a, err := ledger.ParseInput(amt, ledger.MainCommodity(j), j.Styles)
		if err != nil {
			notes = append(notes, fmt.Sprintf("low %q: %v", l, err))
			continue
		}
		x, _ := a.Q.Float64()
		in.Low = append(in.Low, ledger.ForecastLow{Account: acct, Amount: x})
	}
	if u := strings.TrimSpace(get("until")); u != "" {
		if p, err := ledger.ParsePeriod(u, now); err == nil && !p.End.IsZero() {
			in.Until = p.End.AddDate(0, 0, -1)
		} else if d, err := time.Parse("2006-01-02", u); err == nil {
			in.Until = d
		} else {
			notes = append(notes, fmt.Sprintf("until %q is not a day or a period", u))
		}
	}
	for _, c := range strings.Split(get("cash"), ",") {
		if c = strings.TrimSpace(c); c != "" {
			in.Cash = append(in.Cash, c)
		}
	}
	in.EnvelopeReset = isTrue(get("reset")) || get("reset") == "yes"
	if v := strings.ToLower(strings.TrimSpace(get("payoffs"))); v == "no" || v == "nil" || v == "f" || v == "false" || v == "0" {
		in.NoPayoffs = true
	}
	in.Lots, notes = lotOptionsFrom(get, notes)
	for _, c := range strings.Split(get("currencies"), ",") {
		if c = strings.TrimSpace(c); c != "" {
			in.Currencies = append(in.Currencies, c)
		}
	}
	if len(in.Currencies) == 0 {
		in.Currencies = append(in.Currencies, Conf().Server.Ledger.Currencies...)
	}
	db := GetDb()
	if db == nil {
		return in, notes
	}
	def := ledger.MainCommodity(j)
	if def == "" {
		def = defaultCommodity()
	}
	names := []string{}
	for name := range db.GetTableNames() {
		names = append(names, name)
	}
	sort.Strings(names)
	envName := get("envelopes")
	for _, name := range names {
		l := strings.ToLower(name)
		isBudget := (budgetName == "" && (l == "budget" || strings.HasPrefix(l, "budget-") || strings.HasPrefix(l, "budget_"))) ||
			(budgetName != "" && strings.EqualFold(name, budgetName))
		isGoals := l == "goals" || strings.HasPrefix(l, "goals-")
		isEnv := (envName == "" && (l == "envelopes" || strings.HasPrefix(l, "envelopes-") || strings.HasPrefix(l, "envelopes_"))) ||
			(envName != "" && strings.EqualFold(name, envName))
		isWhatIf := get("whatif") == "" && in.ScenarioName != "" && strings.EqualFold(name, in.ScenarioName)
		if !isBudget && !isGoals && !isEnv && !isWhatIf {
			continue
		}
		for _, tf := range db.GetNamedTables(name) {
			// Rules stay as nil rows, so a row's index is its line under
			// the table's first (both readers skip them).
			clean := pivotSourceRows(tf.Table)
			line := 0
			if tf.Table != nil {
				line = tf.Table.Pos.Row + 1
			}
			for len(clean) > 0 && clean[0] == nil { // a rule above the header
				clean, line = clean[1:], line+1
			}
			file := ""
			if tf.File != nil {
				file = tf.File.Filename
			}
			where := fmt.Sprintf("%s (table %s)", relToOrgDir(file), name)
			switch {
			case isEnv:
				as, probs := ledger.ParseEnvelopeTable(clean, file, line)
				for _, p := range probs {
					notes = append(notes, fmt.Sprintf("%s line %d: %s", where, p.Line, p.Msg))
				}
				in.Envelopes = append(in.Envelopes, as...)
			case isWhatIf:
				// A what-if table: its first column holds the changes.
				for i, row := range clean {
					if i == 0 || len(row) == 0 || strings.TrimSpace(row[0]) == "" {
						continue
					}
					a, err := j.ParseForecastAdjust(row[0], now)
					if err != nil {
						notes = append(notes, fmt.Sprintf("%s: %q: %v", where, row[0], err))
						continue
					}
					in.Scenario = append(in.Scenario, a)
				}
			case isBudget:
				items, err := ledger.BudgetTable(clean, def, now, file, line)
				if err != nil {
					notes = append(notes, fmt.Sprintf("%s: %v", where, err))
					continue
				}
				in.Budget = append(in.Budget, items...)
			default:
				gs, err := ledger.GoalsTable(clean, def, file, line)
				if err != nil {
					notes = append(notes, fmt.Sprintf("%s: %v", where, err))
					continue
				}
				in.Goals = append(in.Goals, gs...)
			}
		}
	}
	return in, notes
}

// lotOptionsFrom is how lots are matched and taxed: the request's words
// (method, methodfor "Assets:TFSA=average, ...", pool, longterm, yearstart,
// wash), else the ledger.lots settings, else NewLotOptions's.
func lotOptionsFrom(get func(string) string, notes []string) (*ledger.LotOptions, []string) {
	set := Conf().Server.Ledger.Lots
	lo := ledger.NewLotOptions(ledger.ReportOptions{})
	method := firstOf(get("method"), set.Method)
	if method != "" {
		m := ledger.NormLotMethod(method)
		if m == "" {
			notes = append(notes, fmt.Sprintf("method %q is fifo, lifo, hifo, average or specific; fifo used", method))
		} else {
			lo.Method = m
		}
	}
	lo.MethodFor = map[string]string{}
	for k, v := range set.MethodFor {
		if m := ledger.NormLotMethod(v); m != "" {
			lo.MethodFor[k] = m
		}
	}
	for _, kv := range strings.Split(get("methodfor"), ",") {
		k, v, ok := strings.Cut(kv, "=")
		if !ok {
			continue
		}
		if m := ledger.NormLotMethod(strings.TrimSpace(v)); m != "" {
			lo.MethodFor[strings.TrimSpace(k)] = m
		}
	}
	lo.PoolAcrossAccounts = set.Pool || isTrue(get("pool"))
	if set.LongTermDays != nil {
		lo.LongTermDays = *set.LongTermDays
	}
	if n, err := strconv.Atoi(get("longterm")); err == nil {
		lo.LongTermDays = n
	}
	lo.YearStart = firstOf(get("yearstart"), set.YearStart)
	if lo.YearStart != "" {
		if _, err := time.Parse("01-02", lo.YearStart); err != nil {
			notes = append(notes, fmt.Sprintf("yearstart %q is MM-DD (04-06); January 1st used", lo.YearStart))
			lo.YearStart = ""
		}
	}
	if set.WashDays != 0 {
		lo.WashDays = set.WashDays
	}
	if n, err := strconv.Atoi(get("wash")); err == nil {
		lo.WashDays = n
	}
	return &lo, notes
}

// splitWhatIf is what-if lines: one a line, or apart by semicolons.
func splitWhatIf(s string) []string {
	out := []string{}
	for _, l := range strings.FieldsFunc(s, func(r rune) bool { return r == '\n' || r == ';' }) {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, l)
		}
	}
	return out
}

// commoditiesOf is what a report can be valued in: those written, the main
// one first.
func commoditiesOf(j *ledger.Journal) []string {
	main := ledger.MainCommodity(j)
	out := []string{}
	if main != "" {
		out = append(out, main)
	}
	seen := map[string]bool{main: true}
	coms := []string{}
	for c := range j.Styles {
		if !seen[c] && c != "" {
			coms = append(coms, c)
			seen[c] = true
		}
	}
	sort.Strings(coms)
	return append(out, coms...)
}

/* SDOC: API
* GET /ledger/reports — The Reports There Are

	#+BEGIN_EXAMPLE
	GET /ledger/reports
	-> {"Ok": true, "Reports": [{"Kind": "income", "Title": "Income Statement",
	    "About": "...", "Aliases": ["is", "pnl"]}, ...]}
	#+END_EXAMPLE
EDOC */
func RequestLedgerReports(w http.ResponseWriter, r *http.Request) {
	if featureOff(w, "ledger") {
		return
	}
	dynJson(w, map[string]interface{}{"Ok": true, "Reports": ledger.Reports, "Intervals": ledger.Intervals})
}

/* SDOC: API
* GET /ledger/report/{kind} — A Financial Report

	#+BEGIN_EXAMPLE
	GET /ledger/report/income?period=2026&interval=monthly&value=market
	-> {"Ok": true, "Kind": "income", "Title": "Income Statement", "Source": "",
	    "Commodity": "$", "Commodities": ["$", "AAPL"], "Report": {...},
	    "Org": "| Account | Jan 2026 | ... |", "Notes": []}
	#+END_EXAMPLE

	Kinds: =income= (is), =balancesheet= (bs), =balancesheet-equity= (bse),
	=cashflow= (cf), =trial=, =networth=, =holdings=, =allocation=,
	=budget=, =flow= (a Sankey diagram), =calendar= (a day's spending),
	=payees=, =recurring=, =goals=, =commodities=, =events=, =stats=.

	Parameters as the other ledger reports take them (=source=, =block=,
	=period=, =begin=, =end=, =account=, =depth=, =real=, =aux=), and
	=interval= (daily, weekly, monthly, quarterly, yearly; none for one column), =value= (units,
	cost, market - market by default when there are prices), =commodity=
	(what to value in; the journal's main one by default), =limit= (payees)
	and =budget= (a budget table's name; every table named budget or
	budget-... by default). =Org= is the same report as an org table.

	Budgets come from ledger and hledger periodic transactions (=~ monthly=),
	beancount's =custom "budget" Expenses:Food "monthly" 400 USD= and org
	tables named =budget= (Account and Monthly columns, or Amount and
	Period). Goals come from an org table named =goals= (Goal, Target,
	Accounts, By).
EDOC */
func RequestLedgerReport(w http.ResponseWriter, r *http.Request) {
	kind := ledger.NormReport(mux.Vars(r)["kind"])
	if kind == "" {
		if featureOff(w, "ledger") {
			return
		}
		dynJson(w, map[string]interface{}{"Ok": false, "Msg": fmt.Sprintf("no report %q", mux.Vars(r)["kind"])})
		return
	}
	lr, ok := ledgerRequest(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	o, err := reportOptions(lr.f, q.Get)
	if err != nil {
		dynJson(w, map[string]interface{}{"Ok": false, "Msg": err.Error()})
		return
	}
	in, notes := reportInputs(lr.j, q.Get)
	rep, lines, err := lr.j.Report(kind, o, in)
	if err != nil {
		dynJson(w, map[string]interface{}{"Ok": false, "Msg": err.Error()})
		return
	}
	v := ledger.NewValuer(lr.j, o.Value, o.Commodity)
	dynJson(w, map[string]interface{}{"Ok": true, "Kind": kind, "Title": ledger.ReportTitle(kind), "Source": lr.source,
		"Period": lr.f.Period.String(), "Commodity": v.Commodity, "Value": v.Mode, "Commodities": commoditiesOf(lr.j),
		"Report": rep, "Org": strings.Join(lines, "\n"), "Notes": notes, "Problems": len(lr.j.Problems)})
}

// ---------------------------------------------------------------------------
// The dashboard
// ---------------------------------------------------------------------------

// LedgerDashboard is the first page: where things stand, this month, and
// what needs doing.
type LedgerDashboard struct {
	Ok          bool
	Msg         string `json:",omitempty"`
	Source      string
	Commodity   string
	Commodities []string
	Today       string
	NetWorth    float64
	Assets      float64
	Liabilities float64
	// Net worth's change since a month ago and since the year began.
	Change30   float64
	ChangeYear float64
	// The day ChangeYear is counted from: the last of last year, or the
	// books' first day when they began this year.
	ChangeFrom string
	Month      LedgerPeriodSum
	LastMonth  LedgerPeriodSum
	Year       LedgerPeriodSum
	// The last twelve month ends.
	Series []ledger.WorthPoint
	// This month's biggest spending, at depth 2.
	TopExpenses []LedgerShare
	// This month's budget, when there is one.
	Budget *LedgerBudgetSum `json:",omitempty"`
	// Due in the next fortnight, or overdue.
	Upcoming []ledger.Recurring
	Holdings *ledger.Holding `json:",omitempty"`
	Goals    []ledger.Goal   `json:",omitempty"`
	// Postings not cleared, the journal's problems, its last transaction.
	Uncleared int
	Errors    int
	Warnings  int
	Last      string
	Recent    []LedgerTxnView
}

type LedgerPeriodSum struct {
	Label       string
	Income      float64
	Expenses    float64
	Savings     float64
	SavingsRate float64
}

type LedgerShare struct {
	Account string
	Value   float64
	Share   float64 // percent of the month's spending
	Prev    float64 // last month
}

type LedgerBudgetSum struct {
	Budget  float64
	Actual  float64
	Pct     float64
	Elapsed float64 // percent of the month gone
	Over    []ledger.BudgetRow
	Rows    []ledger.BudgetRow // the top budget lines, most used first
}

/* SDOC: API
* GET /ledger/dashboard — Where Things Stand

	#+BEGIN_EXAMPLE
	GET /ledger/dashboard?source=money.org&commodity=$
	-> {"Ok": true, "NetWorth": 48210.5, "Change30": 1210.2, "Month": {"Income": 6100,
	    "Expenses": 3900.4, "SavingsRate": 36.06}, "Series": [...], "TopExpenses": [...],
	    "Budget": {...}, "Upcoming": [...], "Holdings": {...}, "Goals": [...],
	    "Uncleared": 4, "Recent": [...]}
	#+END_EXAMPLE

	One request for the first page: net worth now and its change, this
	month, last month and this year's income, spending and savings rate,
	twelve months of net worth, this month's biggest spending, the budget,
	what is due soon, the holdings' gains, goals, and what needs attention.
EDOC */
func RequestLedgerDashboard(w http.ResponseWriter, r *http.Request) {
	lr, ok := ledgerRequest(w, r)
	if !ok {
		return
	}
	j := lr.j
	q := r.URL.Query()
	now := ledgerNow()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	base := ledger.ReportOptions{Filter: ledger.Filter{Real: lr.f.Real}, Value: q.Get("value"), Commodity: q.Get("commodity"), Now: now}
	v := ledger.NewValuer(j, base.Value, base.Commodity)
	d := LedgerDashboard{Ok: true, Source: lr.source, Commodity: v.Commodity, Commodities: commoditiesOf(j), Today: today.Format("2006-01-02")}

	yearStart := time.Date(today.Year(), 1, 1, 0, 0, 0, 0, time.UTC)
	monthStart := time.Date(today.Year(), today.Month(), 1, 0, 0, 0, 0, time.UTC)
	o := base
	o.Interval = "monthly"
	o.Period = ledger.Period{Begin: monthStart.AddDate(0, -11, 0), End: today.AddDate(0, 0, 1)}
	if nw, err := j.NetWorth(o); err == nil && len(nw.Points) > 0 {
		d.Series = nw.Points
		last := nw.Points[len(nw.Points)-1]
		d.NetWorth, d.Assets, d.Liabilities = last.NetWorth, last.Assets, last.Liabilities
		d.Month = LedgerPeriodSum{Label: monthStart.Format("January"), Income: last.Income, Expenses: last.Expenses, Savings: last.Savings, SavingsRate: last.SavingsRate}
		if n := len(nw.Points); n > 1 {
			p := nw.Points[n-2]
			d.Change30 = last.NetWorth - p.NetWorth
			d.LastMonth = LedgerPeriodSum{Label: monthStart.AddDate(0, -1, 0).Format("January"), Income: p.Income, Expenses: p.Expenses, Savings: p.Savings, SavingsRate: p.SavingsRate}
		}
		// Since the year began - or, for books that began this year, since
		// their first day: the opening balances are not a year's growth.
		from := yearStart
		if first, _ := j.Span(); !first.Before(yearStart) && !first.IsZero() {
			from = first.AddDate(0, 0, 1)
		}
		o2 := base
		o2.Interval = "none"
		o2.Period = ledger.Period{Begin: from.AddDate(0, 0, -1), End: from}
		if prev, err := j.NetWorth(o2); err == nil && len(prev.Points) > 0 {
			d.ChangeYear = last.NetWorth - prev.Points[len(prev.Points)-1].NetWorth
			d.ChangeFrom = from.AddDate(0, 0, -1).Format("2006-01-02")
		}
	}
	// This year's sums.
	for _, p := range d.Series {
		if p.Date >= yearStart.Format("2006-01-02") {
			d.Year.Income += p.Income
			d.Year.Expenses += p.Expenses
		}
	}
	d.Year.Label = strconv.Itoa(today.Year())
	d.Year.Savings = d.Year.Income - d.Year.Expenses
	if d.Year.Income > 0 {
		d.Year.SavingsRate = float64(int(d.Year.Savings/d.Year.Income*10000)) / 100
	}
	// The month's biggest spending, against last month.
	month := base
	month.Period = ledger.Period{Begin: monthStart, End: monthStart.AddDate(0, 1, 0)}
	month.Depth = 2
	month.Accounts = []string{"^" + firstTop(j, ledger.TypeExpenses)}
	prev := month
	prev.Period = ledger.Period{Begin: monthStart.AddDate(0, -1, 0), End: monthStart}
	if st, err := j.IncomeStatement(month); err == nil && len(st.Sections) > 1 {
		lastBy := map[string]float64{}
		if pst, err := j.IncomeStatement(prev); err == nil && len(pst.Sections) > 1 {
			for _, row := range pst.Sections[1].Rows {
				lastBy[row.Account] = row.Total.Value
			}
		}
		total := st.Sections[1].Total.Value
		for _, row := range st.Sections[1].Rows {
			if row.Depth != 1 || row.Total.Value <= 0 {
				continue
			}
			sh := LedgerShare{Account: row.Account, Value: row.Total.Value, Prev: lastBy[row.Account]}
			if total > 0 {
				sh.Share = float64(int(row.Total.Value/total*1000)) / 10
			}
			d.TopExpenses = append(d.TopExpenses, sh)
		}
		sort.Slice(d.TopExpenses, func(a, b int) bool { return d.TopExpenses[a].Value > d.TopExpenses[b].Value })
		if len(d.TopExpenses) > 8 {
			d.TopExpenses = d.TopExpenses[:8]
		}
	}
	in, _ := reportInputs(j, nil)
	items := append(j.BudgetItems(now), in.Budget...)
	if len(items) > 0 {
		bo := base
		bo.Period = ledger.Period{Begin: monthStart, End: monthStart.AddDate(0, 1, 0)}
		bo.Interval = "monthly"
		if b, err := j.Budget(bo, items); err == nil {
			s := &LedgerBudgetSum{Budget: b.Expenses.Total.Budget, Actual: b.Expenses.Total.Actual, Pct: b.Expenses.Total.Pct, Elapsed: b.Elapsed}
			for _, row := range b.Rows {
				if row.Income || row.Depth == 0 || row.Total.Budget == 0 {
					continue
				}
				if row.Total.Pct > 100 {
					s.Over = append(s.Over, row)
				}
				if !row.Children || row.Depth == 1 {
					s.Rows = append(s.Rows, row)
				}
			}
			sort.Slice(s.Rows, func(a, b int) bool { return s.Rows[a].Total.Pct > s.Rows[b].Total.Pct })
			if len(s.Rows) > 8 {
				s.Rows = s.Rows[:8]
			}
			d.Budget = s
		}
	}
	if rs, err := j.FindRecurring(base); err == nil {
		soon := today.AddDate(0, 0, 14).Format("2006-01-02")
		for _, x := range rs {
			if x.Status == "overdue" || (x.Status != "stopped" && x.Next <= soon) {
				d.Upcoming = append(d.Upcoming, x)
			}
		}
	}
	if h, err := j.Holdings(base); err == nil {
		inv := ledger.Holding{Account: "Investments"}
		any := false
		for _, x := range h.ByCommodity {
			if x.Cash {
				continue
			}
			any = true
			inv.Cost += x.Cost
			inv.Value += x.Value
			inv.Realized += x.Realized
		}
		if any {
			inv.Gain = inv.Value - inv.Cost
			if inv.Cost != 0 {
				inv.GainPct = float64(int(inv.Gain/inv.Cost*10000)) / 100
			}
			inv.XIRR = h.Total.XIRR
			d.Holdings = &inv
		}
	}
	if len(in.Goals) > 0 {
		d.Goals = j.GoalProgress(in.Goals, now, v.Commodity)
	}
	st := j.Statistics(now)
	d.Uncleared, d.Errors, d.Warnings, d.Last = st.Uncleared, st.Errors, st.Warnings, st.Last
	ts := append([]*ledger.Transaction{}, j.Transactions...)
	sort.SliceStable(ts, func(a, b int) bool { return ts[a].Date.After(ts[b].Date) })
	for _, t := range ts {
		if len(d.Recent) >= 6 {
			break
		}
		if t.Synthetic {
			continue
		}
		d.Recent = append(d.Recent, txnView(j, t))
	}
	dynJson(w, d)
}

// firstTop is the name a journal uses for a kind of account: Expenses, or
// what beancount's name_expenses says.
func firstTop(j *ledger.Journal, typ string) string {
	if j.Options != nil {
		if n := j.Options["name_"+strings.ToLower(typ)]; n != "" {
			return n
		}
	}
	seen := map[string]int{}
	for _, t := range j.Transactions {
		for _, p := range t.Postings {
			if j.TypeOf(p.Account) == typ {
				top := p.Account
				if at := strings.Index(top, ":"); at >= 0 {
					top = top[:at]
				}
				seen[top]++
			}
		}
	}
	best, n := typ, 0
	for k, c := range seen {
		if c > n {
			best, n = k, c
		}
	}
	return best
}

// ---------------------------------------------------------------------------
// Org files made of reports
// ---------------------------------------------------------------------------

// LedgerSaveRequest makes an org file of reports, each a live dynamic block
// filled in now (refresh them later as any dynamic block).
type LedgerSaveRequest struct {
	File     string   // relative to the first org directory; .org added
	Title    string   `json:",omitempty"`
	Kinds    []string // reports, in order; a summary and the usual set when empty
	Period   string   `json:",omitempty"`
	Interval string   `json:",omitempty"`
	Source   string   `json:",omitempty"`
	Value    string   `json:",omitempty"`
	Commodity string  `json:",omitempty"`
	Force    bool     `json:",omitempty"` // replace a file that is there
	DryRun   bool     `json:",omitempty"`
}

var defaultReportKinds = []string{"income", "balancesheet", "networth", "budget", "holdings", "flow", "recurring", "payees"}

/* SDOC: API
* POST /ledger/report/save — Keep Reports as an Org File

	#+BEGIN_EXAMPLE
	POST /ledger/report/save
	{"File": "finance/2026.org", "Period": "2026", "Interval": "monthly",
	 "Kinds": ["income", "balancesheet", "budget"]}
	-> {"Ok": true, "File": "/home/me/org/finance/2026.org", "Text": "#+TITLE: ..."}
	#+END_EXAMPLE

	Writes an org file with a heading a report, each a =#+BEGIN: ledger=
	dynamic block already filled in: text you keep in git, export with any
	exporter (html, pdf, latex...), and refresh when the journal changes.
	A summary of the period comes first. Refuses a file that is there unless
	=Force=; =DryRun= answers the text and writes nothing.
EDOC */
func PostLedgerReportSave(w http.ResponseWriter, r *http.Request) {
	if featureOff(w, "ledger") {
		return
	}
	var req LedgerSaveRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		dynJson(w, map[string]interface{}{"Ok": false, "Msg": err.Error()})
		return
	}
	j, _, err := loadLedger(req.Source, "")
	if err != nil {
		dynJson(w, map[string]interface{}{"Ok": false, "Msg": err.Error()})
		return
	}
	kinds := req.Kinds
	if len(kinds) == 0 {
		kinds = defaultReportKinds
	}
	period := req.Period
	if period == "" {
		period = "this year"
	}
	text, err := reportDocument(j, req.Title, period, req.Interval, req.Source, req.Value, req.Commodity, kinds)
	if err != nil {
		dynJson(w, map[string]interface{}{"Ok": false, "Msg": err.Error()})
		return
	}
	if req.DryRun {
		dynJson(w, map[string]interface{}{"Ok": true, "Text": text})
		return
	}
	path, err := newOrgFile(req.File, text, req.Force)
	if err != nil {
		dynJson(w, map[string]interface{}{"Ok": false, "Msg": err.Error()})
		return
	}
	dynJson(w, map[string]interface{}{"Ok": true, "File": path, "Name": relToOrgDir(path), "Text": text})
}

// newOrgFile writes a new org file inside the org directories (relative to
// the first) and reads it into the database.
func newOrgFile(name, text string, force bool) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", fmt.Errorf("name the file to write")
	}
	if !strings.EqualFold(filepath.Ext(name), ".org") {
		name += ".org"
	}
	path, ok := insideOrgDirs(name)
	if !ok {
		return "", fmt.Errorf("%s is not inside the org directories", name)
	}
	if _, err := os.Stat(path); err == nil && !force {
		return "", fmt.Errorf("%s is there already (ask to replace it)", relToOrgDir(path))
	}
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return "", err
	}
	if err := os.WriteFile(path, []byte(text), 0644); err != nil {
		return "", err
	}
	if db := GetDb(); db != nil {
		db.LoadFile(path)
	}
	return path, nil
}

// dynParams writes a ledger dynamic block's parameters.
func dynParams(kv ...string) string {
	out := []string{}
	for i := 0; i+1 < len(kv); i += 2 {
		v := kv[i+1]
		if v == "" {
			continue
		}
		if strings.ContainsAny(v, " \t\"") {
			v = strconv.Quote(v)
		}
		out = append(out, ":"+kv[i]+" "+v)
	}
	return strings.Join(out, " ")
}

// reportDocument is the org text of a file of reports.
func reportDocument(j *ledger.Journal, title, period, interval, source, value, commodity string, kinds []string) (string, error) {
	now := ledgerNow()
	p, err := ledger.ParsePeriod(period, now)
	if err != nil {
		return "", err
	}
	if title == "" {
		title = "Finances, " + period
		if !p.Begin.IsZero() && !p.End.IsZero() {
			title = "Finances: " + p.String()
		}
	}
	in, _ := reportInputs(j, nil)
	o := ledger.ReportOptions{Filter: ledger.Filter{Period: p}, Value: value, Commodity: commodity, Now: now}
	v := ledger.NewValuer(j, value, commodity)
	var b strings.Builder
	fmt.Fprintf(&b, "#+TITLE: %s\n#+DATE: %s\n#+STARTUP: showall\n#+OPTIONS: toc:nil num:nil\n#+FILETAGS: :finance:\n\n", title, now.Format("2006-01-02"))
	// The summary: a paragraph a person reads first.
	if st, err := j.IncomeStatement(o); err == nil && st.Net != nil {
		inc := st.Sections[0].Total.Value
		exp := st.Sections[1].Total.Value
		net := st.Net.Total.Value
		b.WriteString("* Summary\n")
		fmt.Fprintf(&b, "- Income :: %s\n- Spending :: %s\n- Saved :: %s", j.Pretty().Money(v.Commodity, inc), j.Pretty().Money(v.Commodity, exp), j.Pretty().Money(v.Commodity, net))
		if inc > 0 {
			fmt.Fprintf(&b, " (%.1f%% of income)", net/inc*100)
		}
		b.WriteString("\n")
		bo := o
		if bs, err := j.BalanceSheet(bo, false); err == nil && bs.Net != nil {
			fmt.Fprintf(&b, "- Net worth at the end :: %s\n", bs.Net.Total.Text)
		}
		b.WriteString("\n")
	}
	for _, k := range kinds {
		kind := ledger.NormReport(k)
		if kind == "" {
			return "", fmt.Errorf("no report %q", k)
		}
		iv := interval
		switch kind {
		case "income", "balancesheet", "balancesheet-equity", "cashflow":
			if iv == "" {
				iv = "monthly"
			}
		case "networth":
			if iv == "" {
				iv = "monthly"
			}
		case "budget":
			if iv == "" {
				iv = "monthly"
			}
		default:
			iv = ""
		}
		ko := o
		ko.Interval = iv
		_, lines, err := j.Report(kind, ko, in)
		if err != nil {
			return "", err
		}
		per := period
		if kind == "holdings" || kind == "allocation" || kind == "recurring" || kind == "goals" || kind == "commodities" || kind == "stats" || kind == "events" {
			per = ""
		}
		fmt.Fprintf(&b, "* %s\n", ledger.ReportTitle(kind))
		if kind == "networth" {
			b.WriteString("#+PLOT: title:\"Net worth\" ind:1 deps:(4 2 3) type:2d with:lines\n")
		}
		fmt.Fprintf(&b, "#+BEGIN: ledger %s\n", dynParams("report", kind, "source", source, "period", per, "interval", iv, "value", value, "commodity", commodity))
		for _, l := range lines {
			b.WriteString(l + "\n")
		}
		b.WriteString("#+END:\n\n")
	}
	return b.String(), nil
}

// LedgerBudgetRequest makes a budget org file.
type LedgerBudgetRequest struct {
	File   string // relative to the first org directory; budget.org by default
	Source string `json:",omitempty"`
	// Months of spending the starting amounts average (6), and the account
	// depth they are kept at (2: Expenses:Food).
	Months int    `json:",omitempty"`
	Depth  int    `json:",omitempty"`
	Commodity string `json:",omitempty"`
	Force  bool   `json:",omitempty"`
	DryRun bool   `json:",omitempty"`
	// budget (the default), envelopes or forecast: which file to start.
	Kind string `json:",omitempty"`
}

/* SDOC: API
* POST /ledger/budget/new — Start a Budget File

	#+BEGIN_EXAMPLE
	POST /ledger/budget/new
	{"File": "budget.org", "Months": 6, "Depth": 2}
	-> {"Ok": true, "File": "/home/me/org/budget.org", "Text": "...", "Items": 9}
	#+END_EXAMPLE

	An org file with a =#+NAME: budget= table, one row an expense account,
	started from what each spent a month on average over the last =Months=
	(rounded up), a total kept by a =#+TBLFM=, a goals table, and dynamic
	blocks showing this month and the year against it. Every report reads
	any table named =budget=, so change the amounts and refresh.
EDOC */
func PostLedgerBudgetNew(w http.ResponseWriter, r *http.Request) {
	if featureOff(w, "ledger") {
		return
	}
	var req LedgerBudgetRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		dynJson(w, map[string]interface{}{"Ok": false, "Msg": err.Error()})
		return
	}
	j, _, err := loadLedger(req.Source, "")
	if err != nil {
		dynJson(w, map[string]interface{}{"Ok": false, "Msg": err.Error()})
		return
	}
	kind := strings.ToLower(firstOf(req.Kind, "budget"))
	if kind != "budget" && kind != "envelopes" && kind != "forecast" {
		dynJson(w, map[string]interface{}{"Ok": false, "Msg": fmt.Sprintf("Kind %q is budget, envelopes or forecast", req.Kind)})
		return
	}
	if req.File == "" {
		req.File = kind + ".org"
	}
	var text string
	var n int
	switch kind {
	case "envelopes":
		text, n = envelopesDocument(j, req)
	case "forecast":
		text, n = forecastDocument(j, req)
	default:
		text, n = budgetDocument(j, req)
	}
	if req.DryRun {
		dynJson(w, map[string]interface{}{"Ok": true, "Text": text, "Items": n})
		return
	}
	path, err := newOrgFile(req.File, text, req.Force)
	if err != nil {
		dynJson(w, map[string]interface{}{"Ok": false, "Msg": err.Error()})
		return
	}
	dynJson(w, map[string]interface{}{"Ok": true, "File": path, "Name": relToOrgDir(path), "Text": text, "Items": n})
}

func budgetDocument(j *ledger.Journal, req LedgerBudgetRequest) (string, int) {
	now := ledgerNow()
	months := req.Months
	if months <= 0 {
		months = 6
	}
	in, _ := reportInputs(j, nil)
	items := j.SuggestBudget(months, req.Depth, now, req.Commodity, append(j.BudgetItems(now), in.Budget...)...)
	sort.SliceStable(items, func(a, b int) bool { return items[a].Account < items[b].Account })
	v := ledger.NewValuer(j, "market", req.Commodity)
	dated := false
	for _, it := range items {
		dated = dated || !it.From.IsZero()
	}
	head := []string{"Account", "Monthly", "Notes"}
	if dated {
		head = []string{"Account", "Monthly", "From", "Notes"}
	}
	rows := [][]string{head, nil}
	for _, it := range items {
		amt := it.Monthly()
		if raw, _ := it.Amount.Q.Float64(); it.Amount.Commodity != v.Commodity && raw != 0 {
			if x, ok := v.AmountValue(it.Amount, now); ok {
				xv, _ := x.Float64()
				amt = amt * xv / raw
			}
		}
		note := "average month, rounded up"
		switch it.Source {
		case "periodic":
			note = fmt.Sprintf("was ~ %s in %s", it.Period, filepath.Base(it.File))
		case "custom":
			note = fmt.Sprintf("was custom \"budget\" in %s", filepath.Base(it.File))
		case "table":
			note = "from " + filepath.Base(it.File)
		}
		row := []string{it.Account, strconv.FormatFloat(amt, 'f', 2, 64)}
		if dated {
			from := ""
			if !it.From.IsZero() {
				from = it.From.Format("2006-01-02")
			}
			row = append(row, from)
		}
		rows = append(rows, append(row, note))
	}
	if len(items) == 0 {
		rows = append(rows, []string{"Expenses:Food", "600.00", "groceries and eating out"}, []string{"Expenses:Housing", "1500.00", ""})
	}
	rows = append(rows, nil, []string{"Total", "", ""})
	var b strings.Builder
	fmt.Fprintf(&b, "#+TITLE: Budget\n#+DATE: %s\n#+STARTUP: showall\n#+FILETAGS: :finance:budget:\n\n", now.Format("2006-01-02"))
	fmt.Fprintf(&b, "Amounts a month in %s: what your journal already budgets, then the average month of the last %d months, rounded up, for spending nothing covered. Change them as you like. Every finance report reads any table named =budget=; a row here replaces the journal's own =~ monthly= entries and =custom \"budget\"= lines for that account. Rows can say another period with a Period column (weekly, yearly...), and a From column dates a change.\n\n", v.Commodity, months)
	b.WriteString("* Plan\n#+NAME: budget\n")
	for _, l := range ledger.OrgTable(rows) {
		b.WriteString(l + "\n")
	}
	b.WriteString("#+TBLFM: @>$2=vsum(@I..@II);%.2f\n\n")
	b.WriteString("* This month\n#+BEGIN: ledger " + dynParams("report", "budget", "source", req.Source, "period", "this month") + "\n#+END:\n\n")
	b.WriteString("* This year, month by month\n#+BEGIN: ledger " + dynParams("report", "budget", "source", req.Source, "period", "this year", "interval", "monthly") + "\n#+END:\n\n")
	b.WriteString("* Where it went this year\n#+BEGIN: ledger " + dynParams("report", "flow", "source", req.Source, "period", "this year") + "\n#+END:\n\n")
	if len(in.Goals) == 0 {
		b.WriteString("* Goals\nWhat you are saving toward: Accounts are patterns, as reports take them.\n#+NAME: goals\n")
		for _, l := range ledger.OrgTable([][]string{{"Goal", "Target", "Accounts", "By"}, nil, {"Emergency fund", "10000", "Assets:Bank:Savings", now.AddDate(1, 0, 0).Format("2006-01-02")}}) {
			b.WriteString(l + "\n")
		}
		b.WriteString("\n")
	} else {
		b.WriteString("* Goals\nThe goals tables you already have, and how they are going.\n")
	}
	b.WriteString("#+BEGIN: ledger " + dynParams("report", "goals", "source", req.Source) + "\n#+END:\n")
	text := b.String()
	// Fill the blocks in now, so the file reads at once.
	text = fillLedgerBlocks(j, text, items)
	return text, len(items)
}

// fillLedgerBlocks fills each empty #+BEGIN: ledger block of a new file
// with its report; extra are budget items the file itself declares (the
// database has not read it yet).
func fillLedgerBlocks(j *ledger.Journal, text string, extra []ledger.BudgetItem) string {
	return fillLedgerBlocksWith(j, text, ledger.ReportInputs{Budget: extra}, nil)
}

// fillLedgerBlocksWith is fillLedgerBlocks with envelopes and what-if
// changes of the new file as well (scenario: for blocks naming one).
func fillLedgerBlocksWith(j *ledger.Journal, text string, extra ledger.ReportInputs, scenario []ledger.ForecastAdjust) string {
	lines := strings.Split(text, "\n")
	out := []string{}
	base, _ := reportInputs(j, nil)
	base.Budget = append(base.Budget, extra.Budget...)
	base.Envelopes = append(base.Envelopes, extra.Envelopes...)
	for i := 0; i < len(lines); i++ {
		out = append(out, lines[i])
		l := strings.TrimSpace(lines[i])
		if !strings.HasPrefix(strings.ToLower(l), "#+begin: ledger") || i+1 >= len(lines) || !strings.EqualFold(strings.TrimSpace(lines[i+1]), "#+end:") {
			continue
		}
		params := parseDynParamLine(strings.TrimSpace(l[len("#+begin: ledger"):]))
		f, err := ledgerFilter(func(k string) string { return params[k] }, func(k string) []string { return dynList(params[k]) })
		if err != nil {
			continue
		}
		o, err := reportOptions(f, func(k string) string { return params[k] })
		if err != nil {
			continue
		}
		in := base
		in2, _ := reportInputs(j, func(k string) string { return params[k] })
		in.Scenario, in.ScenarioName, in.Low, in.Until = in2.Scenario, in2.ScenarioName, in2.Low, in2.Until
		if params["scenario"] != "" && len(in.Scenario) == 0 {
			in.Scenario = scenario
		}
		if ledger.NormReport(params["report"]) == "goals" || ledger.NormReport(params["report"]) == "forecast" {
			// The goals table is in the file being made.
			if gs := goalsInText(text, j); len(gs) > 0 {
				in.Goals = gs
			}
		}
		_, rl, err := j.Report(params["report"], o, in)
		if err == nil {
			out = append(out, rl...)
		}
	}
	return strings.Join(out, "\n")
}

// envelopesDocument starts an envelope budget: what the budget (or the
// average month) gives each envelope, for this month and the next two.
func envelopesDocument(j *ledger.Journal, req LedgerBudgetRequest) (string, int) {
	now := ledgerNow()
	months := req.Months
	if months <= 0 {
		months = 6
	}
	in, _ := reportInputs(j, nil)
	items := j.SuggestBudget(months, req.Depth, now, req.Commodity, append(j.BudgetItems(now), in.Budget...)...)
	sort.SliceStable(items, func(a, b int) bool { return items[a].Account < items[b].Account })
	cols := []string{}
	for i := 0; i < 3; i++ {
		cols = append(cols, time.Date(now.Year(), now.Month()+time.Month(i), 1, 0, 0, 0, 0, time.UTC).Format("2006-01"))
	}
	rows := [][]string{append([]string{"Envelope"}, cols...), nil}
	envs := []ledger.EnvelopeAssign{}
	for _, it := range items {
		amt := strconv.FormatFloat(it.Monthly(), 'f', 2, 64)
		row := []string{it.Account}
		for _, c := range cols {
			row = append(row, amt)
			q, _ := new(big.Rat).SetString(amt)
			envs = append(envs, ledger.EnvelopeAssign{Envelope: it.Account, Month: c, Amount: ledger.Amount{Commodity: "", Q: q}})
		}
		rows = append(rows, row)
	}
	if len(items) == 0 {
		rows = append(rows, []string{"Expenses:Food", "600.00", "600.00", "600.00"}, []string{"Expenses:Housing", "1500.00", "1500.00", "1500.00"})
	}
	rows = append(rows, nil, []string{"Total", "", "", ""})
	var b strings.Builder
	fmt.Fprintf(&b, "#+TITLE: Envelopes\n#+DATE: %s\n#+STARTUP: showall\n#+FILETAGS: :finance:budget:\n\n", now.Format("2006-01-02"))
	b.WriteString("Give every dollar a job. Each row is an envelope (an account, and everything under it); each column a month, holding what you gave the envelope that month. What an envelope does not spend stays in it for next month, and overspending comes out of next month (=:reset t= on the block starts each month at zero instead). /To be assigned/ is the income that has come in, less everything given out so far: bring it to zero. Add a column for each new month.\n\n")
	b.WriteString("* Envelopes\n#+NAME: envelopes\n")
	for _, l := range ledger.OrgTable(rows) {
		b.WriteString(l + "\n")
	}
	b.WriteString("#+TBLFM: @>$2..@>$>=vsum(@I..@II);%.2f\n\n")
	b.WriteString("* This month\n#+BEGIN: ledger " + dynParams("report", "envelopes", "source", req.Source) + "\n#+END:\n")
	return fillLedgerBlocksWith(j, b.String(), ledger.ReportInputs{Envelopes: envs}, nil), len(items)
}

// forecastDocument starts a forecast file: what-if changes to try, and the
// forecast with and without them.
func forecastDocument(j *ledger.Journal, req LedgerBudgetRequest) (string, int) {
	now := ledgerNow()
	next := time.Date(now.Year(), now.Month()+1, 1, 0, 0, 0, 0, time.UTC)
	changes := [][]string{{"Change", "Why"}, nil,
		{"scale Expenses:Food -10% from " + next.Format("2006-01"), "eat out less"},
		{"once Expenses:Travel $2000 on " + next.AddDate(0, 5, 0).Format("2006-01-02"), "a summer trip"},
	}
	scenario := []ledger.ForecastAdjust{}
	for _, c := range changes[2:] {
		if a, err := j.ParseForecastAdjust(c[0], now); err == nil {
			scenario = append(scenario, a)
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "#+TITLE: Forecast\n#+DATE: %s\n#+STARTUP: showall\n#+FILETAGS: :finance:forecast:\n\n", now.Format("2006-01-02"))
	b.WriteString("The year ahead from what comes round: =~= entries in the journal, payments that recur (rent, pay, bills) and the typical month of everything else. Change the what-if table and refresh the blocks to see what a change does. Changes, one a row: =scale ACCOUNT -10% from 2027-01=, =monthly ACCOUNT $800 from 2027-09 until 2028-06=, =once ACCOUNT $5000 on 2027-03-01=, =stop PAYEE from 2027-01=. Amounts are as the journal writes them: money to an expense is spending.\n\n")
	b.WriteString("* What if\n#+NAME: whatif\n")
	for _, l := range ledger.OrgTable(changes) {
		b.WriteString(l + "\n")
	}
	b.WriteString("\n* As things stand\n#+BEGIN: ledger " + dynParams("report", "forecast", "source", req.Source, "low", "500") + "\n#+END:\n\n")
	b.WriteString("* With the changes\n#+BEGIN: ledger " + dynParams("report", "forecast", "source", req.Source, "low", "500", "scenario", "whatif") + "\n#+END:\n")
	return fillLedgerBlocksWith(j, b.String(), ledger.ReportInputs{}, scenario), len(scenario)
}

// goalsInText reads a #+NAME: goals table out of org text.
func goalsInText(text string, j *ledger.Journal) []ledger.Goal {
	lines := strings.Split(text, "\n")
	for i, l := range lines {
		if !strings.EqualFold(strings.TrimSpace(l), "#+NAME: goals") {
			continue
		}
		rows := [][]string{}
		for k := i + 1; k < len(lines) && strings.HasPrefix(strings.TrimSpace(lines[k]), "|"); k++ {
			t := strings.TrimSpace(lines[k])
			if strings.HasPrefix(t, "|-") {
				continue
			}
			cells := strings.Split(strings.Trim(t, "|"), "|")
			for c := range cells {
				cells[c] = strings.TrimSpace(cells[c])
			}
			rows = append(rows, cells)
		}
		gs, _ := ledger.GoalsTable(rows, ledger.MainCommodity(j), "", 0)
		return gs
	}
	return nil
}

// parseDynParamLine reads `:report budget :period "this month"`.
func parseDynParamLine(s string) map[string]string {
	out := map[string]string{}
	toks := []string{}
	for s != "" {
		s = strings.TrimSpace(s)
		if s == "" {
			break
		}
		if s[0] == '"' {
			if v, err := strconv.QuotedPrefix(s); err == nil {
				u, _ := strconv.Unquote(v)
				toks = append(toks, u)
				s = s[len(v):]
				continue
			}
		}
		end := strings.IndexAny(s, " \t")
		if end < 0 {
			end = len(s)
		}
		toks = append(toks, s[:end])
		s = s[end:]
	}
	for i := 0; i < len(toks); i++ {
		if strings.HasPrefix(toks[i], ":") {
			k := strings.ToLower(toks[i][1:])
			if i+1 < len(toks) && !strings.HasPrefix(toks[i+1], ":") {
				out[k] = toks[i+1]
				i++
			} else {
				out[k] = "t"
			}
		}
	}
	return out
}

// ---------------------------------------------------------------------------
// The real tools, when they are installed
// ---------------------------------------------------------------------------

// LedgerTool is one of ledger, hledger and bean-query, and whether it is
// here.
type LedgerTool struct {
	Name      string
	Installed bool
	Version   string `json:",omitempty"`
	Path      string `json:",omitempty"`
	// The reports it is allowed to run through /ledger/cli.
	Commands []string
}

var ledgerToolCommands = map[string][]string{
	"ledger": {"balance", "bal", "b", "register", "reg", "r", "print", "p", "accounts", "payees", "commodities", "prices",
		"pricedb", "stats", "xact", "equity", "cleared", "budget", "csv", "select", "tags"},
	"hledger": {"balance", "bal", "b", "balancesheet", "bs", "balancesheetequity", "bse", "cashflow", "cf", "incomestatement", "is",
		"register", "reg", "r", "aregister", "areg", "print", "p", "accounts", "a", "payees", "descriptions", "notes", "tags",
		"commodities", "prices", "stats", "roi", "activity", "check", "close", "codes", "files", "rewrite"},
	"bean-query": {},
}

var (
	ledgerToolsMu    sync.Mutex
	ledgerToolsCache []LedgerTool
	ledgerToolsAt    time.Time
)

/* SDOC: API
* GET /ledger/tools — ledger, hledger and bean-query

	#+BEGIN_EXAMPLE
	GET /ledger/tools
	-> {"Ok": true, "Tools": [{"Name": "hledger", "Installed": true, "Version": "hledger 1.40",
	    "Commands": ["balance", "bs", ...]}, ...]}
	#+END_EXAMPLE

	Which of the real programs this server can run, for =POST /ledger/cli=.
	Looked for again every few minutes.
EDOC */
func RequestLedgerTools(w http.ResponseWriter, r *http.Request) {
	if featureOff(w, "ledger") {
		return
	}
	dynJson(w, map[string]interface{}{"Ok": true, "Tools": ledgerTools()})
}

func ledgerTools() []LedgerTool {
	ledgerToolsMu.Lock()
	defer ledgerToolsMu.Unlock()
	if ledgerToolsCache != nil && time.Since(ledgerToolsAt) < 5*time.Minute {
		return ledgerToolsCache
	}
	out := []LedgerTool{}
	for _, name := range []string{"ledger", "hledger", "bean-query"} {
		t := LedgerTool{Name: name, Commands: ledgerToolCommands[name]}
		if p, err := exec.LookPath(name); err == nil {
			t.Installed, t.Path = true, p
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			if b, err := exec.CommandContext(ctx, p, "--version").Output(); err == nil {
				t.Version = strings.TrimSpace(strings.SplitN(string(b), "\n", 2)[0])
			}
			cancel()
		}
		out = append(out, t)
	}
	ledgerToolsCache, ledgerToolsAt = out, time.Now()
	return out
}

// LedgerCliRequest runs a report of the real program over a source.
type LedgerCliRequest struct {
	Program string   // ledger, hledger or bean-query
	Args    []string // the report and its options: ["bs", "-M"], or a BQL query
	Source  string   `json:",omitempty"`
	Block   string   `json:",omitempty"`
}

// Options that read or write another file, or run something, are refused.
var ledgerCliRefused = []string{"-f", "--file", "-o", "--output", "--output-file", "--init-file", "--pager", "--script",
	"--rules-file", "--rules", "--import", "--debug-to", "--price-db", "--import-db", "--args-file"}

/* SDOC: API
* POST /ledger/cli — Run ledger, hledger or bean-query

	#+BEGIN_EXAMPLE
	POST /ledger/cli
	{"Program": "hledger", "Args": ["bs", "-M", "--depth", "2"], "Source": "home.journal"}
	-> {"Ok": true, "Output": "Balance Sheet 2026-01-31..2026-04-30 ...", "Took": "41ms"}
	#+END_EXAMPLE

	Every report those programs have, over a source (an org file's ledger
	blocks are read from the blocks, a journal file as itself). Only the
	reports in =GET /ledger/tools= may run, and options that name another
	file or a program are refused; bean-query takes a BQL query
	(=SELECT account, sum(position) GROUP BY account=). Thirty seconds at
	most.
EDOC */
func PostLedgerCli(w http.ResponseWriter, r *http.Request) {
	if featureOff(w, "ledger") {
		return
	}
	var req LedgerCliRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		dynJson(w, map[string]interface{}{"Ok": false, "Msg": err.Error()})
		return
	}
	out, took, err := runLedgerTool(req)
	if err != nil {
		dynJson(w, map[string]interface{}{"Ok": false, "Msg": err.Error(), "Output": out})
		return
	}
	dynJson(w, map[string]interface{}{"Ok": true, "Output": out, "Took": took.Round(time.Millisecond).String()})
}

func runLedgerTool(req LedgerCliRequest) (string, time.Duration, error) {
	var tool *LedgerTool
	for _, t := range ledgerTools() {
		if t.Name == req.Program {
			t := t
			tool = &t
		}
	}
	if tool == nil {
		return "", 0, fmt.Errorf("%q is not one of ledger, hledger and bean-query", req.Program)
	}
	if !tool.Installed {
		return "", 0, fmt.Errorf("%s is not installed on the server: the built in reports answer the same questions", tool.Name)
	}
	if len(req.Args) == 0 {
		return "", 0, fmt.Errorf("name a report: %s", strings.Join(tool.Commands, ", "))
	}
	if tool.Name != "bean-query" {
		ok := false
		for _, c := range tool.Commands {
			if strings.EqualFold(req.Args[0], c) {
				ok = true
			}
		}
		if !ok {
			return "", 0, fmt.Errorf("%s %s is not one of the reports that may run here: %s", tool.Name, req.Args[0], strings.Join(tool.Commands, ", "))
		}
		for _, a := range req.Args {
			name := a
			if at := strings.Index(a, "="); at >= 0 {
				name = a[:at]
			}
			for _, bad := range ledgerCliRefused {
				if name == bad || (len(bad) == 2 && strings.HasPrefix(a, bad) && !strings.HasPrefix(a, "--")) {
					return "", 0, fmt.Errorf("%s is not allowed here: it names another file or program", a)
				}
			}
		}
	}
	// The journal as one text: a journal file as itself, an org file's
	// blocks joined (each block's dialect is the file's: mixing dialects in
	// one org file only works with the built in reader).
	path, text, dialect, err := ledgerToolInput(req.Source, req.Block)
	if err != nil {
		return "", 0, err
	}
	if tool.Name == "bean-query" && dialect != "beancount" {
		return "", 0, fmt.Errorf("bean-query reads beancount; %s is %s", relToOrgDir(path), dialect)
	}
	if tool.Name != "bean-query" && dialect == "beancount" {
		return "", 0, fmt.Errorf("%s does not read beancount: use bean-query", tool.Name)
	}
	args := []string{}
	var stdin *strings.Reader
	tmp := ""
	switch {
	case tool.Name == "bean-query":
		if path != "" && !strings.EqualFold(filepath.Ext(path), ".org") {
			args = append(args, path)
		} else {
			f, err := os.CreateTemp("", "orgs-*.beancount")
			if err != nil {
				return "", 0, err
			}
			f.WriteString(text)
			f.Close()
			tmp = f.Name()
			args = append(args, tmp)
		}
		args = append(args, strings.Join(req.Args, " "))
	case path != "" && !strings.EqualFold(filepath.Ext(path), ".org"):
		args = append([]string{"-f", path}, req.Args...)
	default:
		args = append([]string{"-f", "-"}, req.Args...)
		stdin = strings.NewReader(text)
	}
	if tmp != "" {
		defer os.Remove(tmp)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, tool.Path, args...)
	if path != "" {
		cmd.Dir = filepath.Dir(path)
	}
	if stdin != nil {
		cmd.Stdin = stdin
	}
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	start := time.Now()
	err = cmd.Run()
	took := time.Since(start)
	if err != nil {
		msg := strings.TrimSpace(errb.String())
		if msg == "" {
			msg = err.Error()
		}
		return out.String(), took, fmt.Errorf("%s: %s", tool.Name, msg)
	}
	return out.String(), took, nil
}

// ledgerToolInput is the file a source is (for a journal file), or the text
// of an org file's ledger blocks.
func ledgerToolInput(source, block string) (path, text, dialect string, err error) {
	if source == "" || source == "all" {
		t, err := ledgerTargetOf("", "", "", false)
		if err != nil {
			return "", "", "", err
		}
		source = t.File
	}
	var file string
	for _, s := range ledgerSources() {
		if s.Name == source || s.File == source || filepath.Base(s.File) == source {
			file = s.File
		}
	}
	if file == "" {
		return "", "", "", fmt.Errorf("no journal %q", source)
	}
	if !strings.EqualFold(filepath.Ext(file), ".org") {
		return file, "", ledger.DialectOf(file), nil
	}
	b, err := os.ReadFile(file)
	if err != nil {
		return "", "", "", err
	}
	blocks := ledger.OrgBlocks(string(b))
	parts := []string{}
	dialect = ""
	for _, bk := range blocks {
		if block != "" && bk.Name != block && strconv.Itoa(bk.Index) != block {
			continue
		}
		parts = append(parts, bk.Text)
		if dialect == "" {
			dialect = ledger.LangDialect(bk.Lang)
		}
	}
	if len(parts) == 0 {
		return "", "", "", fmt.Errorf("%s has no ledger blocks", relToOrgDir(file))
	}
	return file, strings.Join(parts, "\n\n"), dialect, nil
}

// splitLows splits `Assets:Bank $2,000, Assets:Savings 500` at the commas
// between items, not inside an amount: a piece that starts with a digit
// is the rest of the one before.
func splitLows(s string) []string {
	out := []string{}
	for _, p := range strings.Split(s, ",") {
		t := strings.TrimLeft(p, " ")
		if len(out) > 0 && t != "" && t[0] >= '0' && t[0] <= '9' && p == t {
			out[len(out)-1] += "," + p
			continue
		}
		out = append(out, p)
	}
	return out
}
