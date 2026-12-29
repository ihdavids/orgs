package ledger

import (
	"fmt"
	"math/big"
	"sort"
	"strings"
	"time"
)

// ---------------------------------------------------------------------------
// Columns: the periods a report is split into
// ---------------------------------------------------------------------------

// Column is one period of a report: [Begin, End).
type Column struct {
	Key   string // 2026-01, 2026-Q1, 2026, 2026-W03, 2026-01-05
	Label string // Jan 2026, Q1 2026, 2026, 5 Jan, Mon 5 Jan
	Begin time.Time
	End   time.Time
}

// Intervals a report can be split by.
var Intervals = []string{"daily", "weekly", "monthly", "quarterly", "yearly"}

// NormInterval reads an interval the way people say it: month, monthly, M,
// -M; "" (none) for anything else.
func NormInterval(s string) string {
	switch strings.ToLower(strings.TrimLeft(strings.TrimSpace(s), "-")) {
	case "d", "day", "daily", "days":
		return "daily"
	case "w", "week", "weekly", "weeks":
		return "weekly"
	case "m", "month", "monthly", "months":
		return "monthly"
	case "q", "quarter", "quarterly", "quarters":
		return "quarterly"
	case "y", "year", "yearly", "years", "annual", "annually":
		return "yearly"
	case "none", "total", "whole", "once":
		// One column for the whole period, where a report would choose
		// columns itself (the budget's is monthly).
		return "none"
	}
	return ""
}

func startOf(d time.Time, interval string) time.Time {
	d = day(d.Year(), d.Month(), d.Day())
	switch interval {
	case "weekly":
		wd := (int(d.Weekday()) + 6) % 7 // weeks start on Monday
		return d.AddDate(0, 0, -wd)
	case "monthly":
		return day(d.Year(), d.Month(), 1)
	case "quarterly":
		return day(d.Year(), time.Month((int(d.Month())-1)/3*3+1), 1)
	case "yearly":
		return day(d.Year(), 1, 1)
	}
	return d
}

func nextOf(d time.Time, interval string) time.Time {
	switch interval {
	case "weekly":
		return d.AddDate(0, 0, 7)
	case "monthly":
		return d.AddDate(0, 1, 0)
	case "quarterly":
		return d.AddDate(0, 3, 0)
	case "yearly":
		return d.AddDate(1, 0, 0)
	}
	return d.AddDate(0, 0, 1)
}

func columnOf(b time.Time, interval string) Column {
	e := nextOf(b, interval)
	c := Column{Begin: b, End: e}
	switch interval {
	case "weekly":
		_, w := b.ISOWeek()
		y, _ := b.ISOWeek()
		c.Key, c.Label = fmt.Sprintf("%d-W%02d", y, w), b.Format("2 Jan")
	case "monthly":
		c.Key, c.Label = b.Format("2006-01"), b.Format("Jan 2006")
	case "quarterly":
		q := (int(b.Month())-1)/3 + 1
		c.Key, c.Label = fmt.Sprintf("%d-Q%d", b.Year(), q), fmt.Sprintf("Q%d %d", q, b.Year())
	case "yearly":
		c.Key, c.Label = b.Format("2006"), b.Format("2006")
	default:
		c.Key, c.Label = b.Format("2006-01-02"), b.Format("Mon 2 Jan")
	}
	return c
}

// Columns splits a period into intervals. An open end is closed by the
// journal's first or last transaction (or now, for an end); no interval is
// one column over the whole period.
func (j *Journal) Columns(p Period, interval string, now time.Time) []Column {
	b, e := p.Begin, p.End
	if b.IsZero() || e.IsZero() {
		first, last := j.span()
		if b.IsZero() {
			b = first
		}
		if e.IsZero() {
			e = last.AddDate(0, 0, 1)
			if now.After(last) && !now.IsZero() && interval != "" {
				e = day(now.Year(), now.Month(), now.Day()).AddDate(0, 0, 1)
			}
		}
	}
	if b.IsZero() {
		b = day(now.Year(), now.Month(), now.Day())
	}
	if !e.After(b) {
		e = b.AddDate(0, 0, 1)
	}
	if interval == "none" {
		interval = ""
	}
	if interval == "" {
		c := Column{Key: "total", Label: "Total", Begin: b, End: e}
		if !p.Begin.IsZero() || !p.End.IsZero() {
			c.Label = Period{b, e}.String()
		}
		return []Column{c}
	}
	out := []Column{}
	for s := startOf(b, interval); s.Before(e) && len(out) < 2000; s = nextOf(s, interval) {
		out = append(out, columnOf(s, interval))
	}
	// The first and last columns end where the period does, not where the
	// interval would (a report from the 15th says so).
	if len(out) > 0 {
		if out[0].Begin.Before(b) && !p.Begin.IsZero() {
			out[0].Begin = b
		}
		if out[len(out)-1].End.After(e) && !p.End.IsZero() {
			out[len(out)-1].End = e
		}
	}
	return out
}

// span is the first and last day with a transaction.
// Span is the first and last day with a transaction.
func (j *Journal) Span() (time.Time, time.Time) { return j.span() }

func (j *Journal) span() (time.Time, time.Time) {
	var first, last time.Time
	for _, t := range j.Transactions {
		if first.IsZero() || t.Date.Before(first) {
			first = t.Date
		}
		if t.Date.After(last) {
			last = t.Date
		}
	}
	return first, last
}

func colIndex(cols []Column, d time.Time) int {
	i := sort.Search(len(cols), func(i int) bool { return d.Before(cols[i].End) })
	if i < len(cols) && !d.Before(cols[i].Begin) {
		return i
	}
	return -1
}

// ---------------------------------------------------------------------------
// Statements: income statement, balance sheet, cash flow, trial balance
// ---------------------------------------------------------------------------

// ReportOptions is what every report takes besides the journal.
type ReportOptions struct {
	Filter
	Interval  string // "", daily, weekly, monthly, quarterly, yearly
	Value     string // units, cost, market ("" = market when there are prices)
	Commodity string // what to value in ("" = the journal's main one)
	Now       time.Time
	// Leave out rows that are zero in every column (always true for the
	// statements; budget rows show regardless).
	Empty bool
}

// Cell is one amount of a report: every commodity it holds, and the part in
// the report's commodity as a number.
type Cell struct {
	Amts  []Amt   `json:",omitempty"`
	Value float64 // in the report's commodity, after valuing
	Text  string  // all of it written out, commodities joined by ", "
}

// StmtRow is one account of a statement.
type StmtRow struct {
	Account  string
	Name     string // its last part
	Parent   string
	Depth    int // 0 for the section's top account
	Children bool
	Cells    []Cell // a column each
	Total    Cell   // the sum of the columns (flows) or the last (balances)
	Average  *Cell  `json:",omitempty"` // flows over several columns: the total over the number of columns
}

// StmtSection is one part of a statement: Income, Expenses, Assets...
type StmtSection struct {
	Title string
	Type  string
	// -1 when amounts are shown negated, so income and debts read as
	// positive (hledger's is and bs, Fava's statements).
	Sign   int
	Rows   []StmtRow
	Totals []Cell
	Total  Cell
}

// Statement is a report of sections with a column per period.
type Statement struct {
	Kind       string // income, balance, cashflow, trial
	Title      string
	Period     string
	Commodity  string
	Value      string // units, cost or market, as used
	Cumulative bool   // balances as of each column's end, not changes in it
	Columns    []Column
	Sections   []StmtSection
	// The bottom line: net income, net worth, the change in cash, or the
	// trial balance's total (zero when the books balance).
	Net      *StmtRow `json:",omitempty"`
	NetTitle string   `json:",omitempty"`
}

type sectionSpec struct {
	title, typ string
	sign       int
	take       func(acct string) bool
}

// cellOf writes a sum for a report.
func (j *Journal) cellOf(m Mixed, v *Valuer, at time.Time, sign int) Cell {
	m = v.Mixed(m, at)
	if sign < 0 {
		n := Mixed{}
		for c, q := range m {
			n[c] = new(big.Rat).Neg(q)
		}
		m = n
	}
	// Drop what rounds to nothing at the commodity's precision (valuing
	// leaves fractions of a cent).
	clean := Mixed{}
	for c, q := range m {
		if !j.Styles.nearZero(c, q) {
			clean[c] = q
		}
	}
	amts := j.Pretty().Amts(clean)
	texts := []string{}
	for _, a := range amts {
		texts = append(texts, a.Text)
	}
	f, _ := clean.Get(v.Commodity).Float64()
	text := strings.Join(texts, ", ")
	if text == "" {
		// Nothing, written in the report's commodity: $0.00, not a bare 0.
		text = j.Pretty().Money(v.Commodity, 0)
	}
	return Cell{Amts: amts, Value: f, Text: text}
}

func (j *Journal) roundsToZero(m Mixed) bool {
	for c, q := range m {
		if !j.Styles.nearZero(c, q) {
			return false
		}
	}
	return true
}

// statement builds the sections over the columns. Cumulative statements
// count everything before each column's end (the period's begin only picks
// the first column); flows count each column's own postings.
func (j *Journal) statement(o ReportOptions, specs []sectionSpec, cumulative bool) (*Statement, []map[string][]Mixed, error) {
	v := NewValuer(j, o.Value, o.Commodity)
	period := o.Period
	cols := j.Columns(period, o.Interval, o.Now)
	st := &Statement{Period: period.String(), Commodity: v.Commodity, Value: v.Mode, Cumulative: cumulative, Columns: cols}
	f := o.Filter
	if cumulative {
		f.Period = Period{End: cols[len(cols)-1].End}
	} else {
		f.Period = Period{Begin: cols[0].Begin, End: cols[len(cols)-1].End}
	}
	// own[section][account][column]; for a cumulative statement postings
	// before the first column count in it too.
	own := make([]map[string][]Mixed, len(specs))
	for i := range own {
		own[i] = map[string][]Mixed{}
	}
	err := j.each(f, func(t *Transaction, p *Posting) {
		d := dateOf(t, f.Aux)
		ci := colIndex(cols, d)
		if ci < 0 {
			if cumulative && d.Before(cols[0].Begin) {
				ci = 0
			} else {
				return
			}
		}
		for si, s := range specs {
			if !s.take(p.Account) {
				continue
			}
			a := Truncate(p.Account, f.Depth)
			if own[si][a] == nil {
				own[si][a] = make([]Mixed, len(cols))
			}
			if own[si][a][ci] == nil {
				own[si][a][ci] = Mixed{}
			}
			own[si][a][ci].AddAmount(v.Posting(p))
			break
		}
	})
	if err != nil {
		return nil, nil, err
	}
	net := make([]Mixed, len(cols))
	for i := range net {
		net[i] = Mixed{}
	}
	for si, s := range specs {
		sec := StmtSection{Title: s.title, Type: s.typ, Sign: s.sign}
		tree := map[string][]Mixed{}
		for a, byCol := range own[si] {
			for x := a; x != ""; x = parentOf(x) {
				if tree[x] == nil {
					tree[x] = make([]Mixed, len(cols))
					for i := range tree[x] {
						tree[x][i] = Mixed{}
					}
				}
				for ci, m := range byCol {
					if m != nil {
						tree[x][ci].AddMixed(m)
					}
				}
			}
		}
		if cumulative {
			for _, byCol := range tree {
				for ci := 1; ci < len(cols); ci++ {
					byCol[ci].AddMixed(byCol[ci-1])
				}
			}
		}
		keep := []string{}
		for a, byCol := range tree {
			zero := true
			for ci, m := range byCol {
				if !j.roundsToZero(v.Mixed(m, cols[ci].End.AddDate(0, 0, -1))) {
					zero = false
					break
				}
			}
			if !zero || o.Empty {
				keep = append(keep, a)
			}
		}
		// A kept account keeps the accounts above it, even when they come
		// to nothing (a bank and a card that cancel out).
		kept := map[string]bool{}
		for _, a := range keep {
			for x := a; x != ""; x = parentOf(x) {
				kept[x] = true
			}
		}
		keep = keep[:0]
		for a := range kept {
			keep = append(keep, a)
		}
		sort.Strings(keep)
		kids := map[string]bool{}
		for _, a := range keep {
			kids[parentOf(a)] = true
		}
		secTotals := make([]Mixed, len(cols))
		for i := range secTotals {
			secTotals[i] = Mixed{}
		}
		for _, a := range keep {
			row := j.rowOf(a, tree[a], cols, v, s.sign, cumulative)
			row.Children = kids[a]
			sec.Rows = append(sec.Rows, row)
			if parentOf(a) == "" {
				for ci := range cols {
					secTotals[ci].AddMixed(tree[a][ci])
				}
			}
		}
		for ci := range cols {
			sec.Totals = append(sec.Totals, j.cellOf(secTotals[ci], v, cols[ci].End.AddDate(0, 0, -1), s.sign))
			net[ci].AddMixed(secTotals[ci])
		}
		sec.Total = j.totalOf(secTotals, cols, v, s.sign, cumulative)
		st.Sections = append(st.Sections, sec)
	}
	_ = net
	return st, own, nil
}

func (j *Journal) rowOf(a string, byCol []Mixed, cols []Column, v *Valuer, sign int, cumulative bool) StmtRow {
	name := a
	if at := strings.LastIndex(a, ":"); at >= 0 {
		name = a[at+1:]
	}
	row := StmtRow{Account: a, Name: name, Parent: parentOf(a), Depth: strings.Count(a, ":")}
	for ci, m := range byCol {
		row.Cells = append(row.Cells, j.cellOf(m, v, cols[ci].End.AddDate(0, 0, -1), sign))
	}
	row.Total = j.totalOf(byCol, cols, v, sign, cumulative)
	if !cumulative && len(cols) > 1 {
		avg := j.averageOf(byCol, cols, v, sign)
		row.Average = &avg
	}
	return row
}

// totalOf is a row's total: the last balance, or the flows summed, each
// valued at its own column's end.
func (j *Journal) totalOf(byCol []Mixed, cols []Column, v *Valuer, sign int, cumulative bool) Cell {
	last := cols[len(cols)-1].End.AddDate(0, 0, -1)
	if cumulative {
		return j.cellOf(byCol[len(byCol)-1], v, last, sign)
	}
	sum := Mixed{}
	for ci, m := range byCol {
		sum.AddMixed(v.Mixed(m, cols[ci].End.AddDate(0, 0, -1)))
	}
	return j.cellOf(sum, &Valuer{J: v.J, DB: v.DB, Mode: "units", Commodity: v.Commodity}, last, sign)
}

func (j *Journal) averageOf(byCol []Mixed, cols []Column, v *Valuer, sign int) Cell {
	sum := Mixed{}
	for ci, m := range byCol {
		sum.AddMixed(v.Mixed(m, cols[ci].End.AddDate(0, 0, -1)))
	}
	n := big.NewRat(int64(len(cols)), 1)
	avg := Mixed{}
	for c, q := range sum {
		avg[c] = new(big.Rat).Quo(q, n)
	}
	return j.cellOf(avg, &Valuer{J: v.J, DB: v.DB, Mode: "units", Commodity: v.Commodity}, cols[len(cols)-1].End, sign)
}

func (j *Journal) typed(t string) func(string) bool {
	return func(a string) bool { return j.TypeOf(a) == t }
}

// netRow is the bottom line: the sections' totals combined as signs say
// (each section's own sign is undone, then the net's applied).
func (j *Journal) netRow(st *Statement, raw []map[string][]Mixed, title string, sign int, v *Valuer) {
	cols := st.Columns
	sum := make([]Mixed, len(cols))
	for i := range sum {
		sum[i] = Mixed{}
	}
	for si := range st.Sections {
		for a, byCol := range raw[si] {
			_ = a
			for ci, m := range byCol {
				if m != nil {
					sum[ci].AddMixed(m)
				}
			}
		}
	}
	if st.Cumulative {
		for ci := 1; ci < len(cols); ci++ {
			sum[ci].AddMixed(sum[ci-1])
		}
	}
	row := j.rowOf(title, sum, cols, v, sign, st.Cumulative)
	row.Account, row.Name, row.Parent = "", title, ""
	st.Net, st.NetTitle = &row, title
}

// IncomeStatement is income and expenses over a period, by interval, with
// net income at the bottom: hledger's is, Fava's Income Statement.
func (j *Journal) IncomeStatement(o ReportOptions) (*Statement, error) {
	specs := []sectionSpec{
		{"Income", TypeIncome, -1, j.typed(TypeIncome)},
		{"Expenses", TypeExpenses, 1, j.typed(TypeExpenses)},
	}
	st, raw, err := j.statement(o, specs, false)
	if err != nil {
		return nil, err
	}
	st.Kind, st.Title = "income", "Income Statement"
	j.netRow(st, raw, "Net income", -1, NewValuer(j, o.Value, o.Commodity))
	return st, nil
}

// BalanceSheet is assets and liabilities (and equity, with equity true) as
// of each column's end, with net worth at the bottom: hledger's bs/bse,
// Fava's Balance Sheet.
func (j *Journal) BalanceSheet(o ReportOptions, equity bool) (*Statement, error) {
	specs := []sectionSpec{
		{"Assets", TypeAssets, 1, j.typed(TypeAssets)},
		{"Liabilities", TypeLiabilities, -1, j.typed(TypeLiabilities)},
	}
	if equity {
		specs = append(specs, sectionSpec{"Equity", TypeEquity, -1, j.typed(TypeEquity)})
	}
	st, raw, err := j.statement(o, specs, true)
	if err != nil {
		return nil, err
	}
	st.Kind, st.Title = "balancesheet", "Balance Sheet"
	if equity {
		st.Kind = "balancesheet-equity"
	}
	v := NewValuer(j, o.Value, o.Commodity)
	// Net worth is assets and liabilities only, even beside equity.
	st2 := *st
	st2.Sections = st.Sections[:2]
	j.netRow(&st2, raw[:2], "Net worth", 1, v)
	st.Net, st.NetTitle = st2.Net, st2.NetTitle
	return st, nil
}

// CashFlow is how the cash accounts (banks, wallets, savings: IsCash)
// changed in each period: hledger's cf.
func (j *Journal) CashFlow(o ReportOptions) (*Statement, error) {
	specs := []sectionSpec{{"Cash", TypeAssets, 1, j.IsCash}}
	st, raw, err := j.statement(o, specs, false)
	if err != nil {
		return nil, err
	}
	st.Kind, st.Title = "cashflow", "Cash Flow"
	j.netRow(st, raw, "Change in cash", 1, NewValuer(j, o.Value, o.Commodity))
	return st, nil
}

// TrialBalance is every account's balance at the end of the period, as
// written, in one section: the total is zero when the books balance.
func (j *Journal) TrialBalance(o ReportOptions) (*Statement, error) {
	o.Interval = ""
	if o.Value == "" {
		// At cost, so a purchase (10 AAPL @ $100) balances as it did.
		o.Value = "cost"
	}
	specs := []sectionSpec{{"Accounts", "", 1, func(string) bool { return true }}}
	st, raw, err := j.statement(o, specs, true)
	if err != nil {
		return nil, err
	}
	st.Kind, st.Title = "trial", "Trial Balance"
	j.netRow(st, raw, "Total", 1, NewValuer(j, o.Value, o.Commodity))
	return st, nil
}
