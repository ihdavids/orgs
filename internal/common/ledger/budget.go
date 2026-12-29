package ledger

import (
	"fmt"
	"math/big"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// BudgetItem is one amount planned for an account, every period, from a
// day on. Later items for an account replace earlier ones from their day
// (Fava's budgets).
type BudgetItem struct {
	Account string
	Amount  Amount
	Period  string // daily, weekly, biweekly, monthly, quarterly, yearly
	Every   int    // every 2 weeks: 2 (weekly); 0 or 1 is every one
	From    time.Time
	Until   time.Time // exclusive; zero is open
	Source  string    // periodic, custom, table
	File    string
	Line    int
}

var periodicFromRe = regexp.MustCompile(`(?i)\b(?:from|since|starting)\s+(\S+)`)
var periodicToRe = regexp.MustCompile(`(?i)\b(?:to|until)\s+(\S+)`)
var periodicInRe = regexp.MustCompile(`(?i)\bin\s+(\d{4})\b`)
var periodicEveryRe = regexp.MustCompile(`(?i)\bevery\s+(\d+)\s+(day|week|month|quarter|year)s?\b`)

// ParseBudgetPeriod reads the period of a ~ transaction or a budget's
// period column: "monthly", "Monthly from 2026/01", "every 2 weeks",
// "yearly in 2026", "biweekly", "every month". ok false when it names no
// interval.
func ParseBudgetPeriod(s string, now time.Time) (period string, every int, from, until time.Time, ok bool) {
	l := strings.ToLower(strings.TrimSpace(s))
	every = 1
	if m := periodicEveryRe.FindStringSubmatch(l); m != nil {
		every, _ = strconv.Atoi(m[1])
		period = NormInterval(m[2])
	}
	if period == "" {
		for _, w := range strings.FieldsFunc(l, func(r rune) bool { return r == ' ' || r == ',' }) {
			switch w {
			case "biweekly", "fortnightly":
				period, every = "weekly", 2
			case "bimonthly":
				period, every = "monthly", 2
			case "semiannually", "semiannual", "half-yearly":
				period, every = "monthly", 6
			default:
				if p := NormInterval(w); p != "" {
					period = p
				} else if strings.HasPrefix(w, "every") {
					continue
				}
			}
			if period != "" {
				break
			}
		}
	}
	if period == "" {
		return "", 0, from, until, false
	}
	readDay := func(x string) time.Time {
		x = strings.NewReplacer("/", "-", ".", "-").Replace(x)
		for _, layout := range []string{"2006-01-02", "2006-1-2", "2006-01", "2006-1", "2006"} {
			if d, err := time.Parse(layout, x); err == nil {
				return d
			}
		}
		if p, err := ParsePeriod(x, now); err == nil {
			return p.Begin
		}
		return time.Time{}
	}
	if m := periodicFromRe.FindStringSubmatch(l); m != nil {
		from = readDay(m[1])
	}
	if m := periodicToRe.FindStringSubmatch(l); m != nil {
		until = readDay(m[1])
	}
	if m := periodicInRe.FindStringSubmatch(l); m != nil {
		y, _ := strconv.Atoi(m[1])
		from, until = day(y, 1, 1), day(y+1, 1, 1)
	}
	return period, every, from, until, true
}

// BudgetItems is every budget the journal itself declares: ledger and
// hledger periodic transactions (~ monthly), whose postings to income and
// expense accounts are the budget, and beancount's
//
//	2026-01-01 custom "budget" Expenses:Food "monthly" 400.00 USD
//
// (fava-budgets' form).
func (j *Journal) BudgetItems(now time.Time) []BudgetItem {
	out := []BudgetItem{}
	for _, d := range j.Directives {
		switch d.Kind {
		case "periodic":
			if len(d.Args) == 0 {
				continue
			}
			period, every, from, until, ok := ParseBudgetPeriod(d.Args[0], now)
			if !ok {
				continue
			}
			for _, p := range d.Postings {
				t := j.TypeOf(p.Account)
				if p.Amount.Q == nil || p.Elided || t == TypeAssets || t == TypeLiabilities || t == TypeEquity {
					continue
				}
				out = append(out, BudgetItem{Account: p.Account, Amount: p.Amount, Period: period, Every: every,
					From: from, Until: until, Source: "periodic", File: d.File, Line: p.Line})
			}
		case "custom":
			if len(d.Args) < 4 || !strings.EqualFold(d.Args[0], "budget") {
				continue
			}
			period, every, _, _, ok := ParseBudgetPeriod(d.Args[2], now)
			if !ok {
				continue
			}
			a, _, _, err := parseAmount(strings.Join(d.Args[3:], " "), "", false)
			if err != nil {
				continue
			}
			out = append(out, BudgetItem{Account: d.Args[1], Amount: a, Period: period, Every: every,
				From: d.Date, Source: "custom", File: d.File, Line: d.Line})
		}
	}
	return out
}

// monthsIn is how many months [b, e) is, counting part months by their
// days: exact for whole months whatever their length.
func monthsIn(b, e time.Time) float64 {
	if !e.After(b) {
		return 0
	}
	n := 0.0
	for m := day(b.Year(), b.Month(), 1); m.Before(e); m = m.AddDate(0, 1, 0) {
		next := m.AddDate(0, 1, 0)
		s, t := m, next
		if b.After(s) {
			s = b
		}
		if e.Before(t) {
			t = e
		}
		n += t.Sub(s).Hours() / next.Sub(m).Hours()
	}
	return n
}

// share is how many of the item's periods fit in [b, e).
func (it BudgetItem) share(b, e time.Time) float64 {
	if !it.From.IsZero() && it.From.After(b) {
		b = it.From
	}
	if !it.Until.IsZero() && it.Until.Before(e) {
		e = it.Until
	}
	if !e.After(b) {
		return 0
	}
	every := float64(it.Every)
	if every < 1 {
		every = 1
	}
	days := e.Sub(b).Hours() / 24
	switch it.Period {
	case "daily":
		return days / every
	case "weekly":
		return days / 7 / every
	case "monthly":
		return monthsIn(b, e) / every
	case "quarterly":
		return monthsIn(b, e) / 3 / every
	case "yearly":
		return monthsIn(b, e) / 12 / every
	}
	return 0
}

// BudgetCell is one account in one period.
type BudgetCell struct {
	Budget    float64
	Actual    float64
	Remaining float64 // Budget − Actual
	Pct       float64 // Actual / Budget × 100 (0 with no budget)
	BudgetText string
	ActualText string
	RemainingText string
}

// BudgetRow is one account of the budget report.
type BudgetRow struct {
	Account  string
	Name     string
	Parent   string
	Depth    int
	Children bool
	Income   bool // shown positive: money in
	Budgeted bool // it or an account under it has a budget
	Cells    []BudgetCell
	Total    BudgetCell
}

// BudgetReport is budget against actual: ledger --budget, hledger bal
// --budget, Fava's budgets, Paisa's Budget.
type BudgetReport struct {
	Commodity string
	Period    string
	Columns   []Column
	Rows      []BudgetRow
	// Spending in accounts with no budget anywhere above them.
	Unbudgeted BudgetRow
	// Expenses (and income) budgeted, and what happened.
	Expenses BudgetRow
	Income   BudgetRow
	Items    []BudgetItem
	// Where the period is up to today: how much of the last column has
	// gone, for a "should have spent" marker.
	Elapsed float64
}

// Budget compares the items with what was spent, by interval (monthly when
// none is given), for the accounts that have a budget and those above them.
func (j *Journal) Budget(o ReportOptions, items []BudgetItem) (*BudgetReport, error) {
	if o.Interval == "" {
		o.Interval = "monthly"
	}
	v := NewValuer(j, o.Value, o.Commodity)
	if o.Period.Begin.IsZero() && o.Period.End.IsZero() {
		y := o.Now.Year()
		o.Period = Period{day(y, 1, 1), day(y+1, 1, 1)}
	}
	cols := j.Columns(o.Period, o.Interval, o.Now)
	rep := &BudgetReport{Commodity: v.Commodity, Period: o.Period.String(), Columns: cols, Items: items}
	// The budget of each budgeted account in each column. Items for one
	// account: each holds from its From until the next one's.
	byAcct := map[string][]BudgetItem{}
	for _, it := range Effective(items) {
		byAcct[it.Account] = append(byAcct[it.Account], it)
	}
	budget := map[string][]*big.Rat{}
	for a, its := range byAcct {
		sort.SliceStable(its, func(x, y int) bool { return its[x].From.Before(its[y].From) })
		budget[a] = make([]*big.Rat, len(cols))
		for ci, c := range cols {
			sum := 0.0
			for k, it := range its {
				lim := it
				if k+1 < len(its) && !its[k+1].From.IsZero() && its[k+1].Source != "periodic" {
					if lim.Until.IsZero() || its[k+1].From.Before(lim.Until) {
						lim.Until = its[k+1].From
					}
				}
				x, _ := v.AmountValue(it.Amount, endDay(c))
				share := lim.share(c.Begin, c.End)
				sum += f64(x) * share
			}
			budget[a][ci] = new(big.Rat).SetFloat64(sum)
		}
	}
	// What was spent, by account, by column.
	actual := map[string][]Mixed{}
	f := o.Filter
	f.Period = Period{Begin: cols[0].Begin, End: cols[len(cols)-1].End}
	f.Depth = 0
	err := j.each(f, func(t *Transaction, p *Posting) {
		typ := j.TypeOf(p.Account)
		if typ != TypeExpenses && typ != TypeIncome {
			if _, ok := byAcct[p.Account]; !ok {
				return
			}
		}
		ci := colIndex(cols, dateOf(t, f.Aux))
		if ci < 0 {
			return
		}
		if actual[p.Account] == nil {
			actual[p.Account] = make([]Mixed, len(cols))
		}
		if actual[p.Account][ci] == nil {
			actual[p.Account][ci] = Mixed{}
		}
		actual[p.Account][ci].AddAmount(v.Posting(p))
	})
	if err != nil {
		return nil, err
	}
	// The tree: every budgeted account, everything above it, and the
	// accounts under a budgeted one that spent (shown under their parent).
	budgeted := func(a string) bool {
		for x := a; x != ""; x = parentOf(x) {
			if _, ok := byAcct[x]; ok {
				return true
			}
		}
		return false
	}
	names := map[string]bool{}
	for a := range byAcct {
		for x := a; x != ""; x = parentOf(x) {
			names[x] = true
		}
	}
	unb := make([]float64, len(cols))
	for a, byCol := range actual {
		if budgeted(a) {
			for x := a; x != ""; x = parentOf(x) {
				names[x] = true
			}
			continue
		}
		if j.TypeOf(a) != TypeExpenses {
			continue
		}
		for ci, m := range byCol {
			if m != nil {
				unb[ci] += v.Value(m, endDay(cols[ci]))
			}
		}
	}
	list := []string{}
	for a := range names {
		if o.Depth > 0 && strings.Count(a, ":") >= o.Depth {
			continue
		}
		list = append(list, a)
	}
	sort.Strings(list)
	kids := map[string]bool{}
	for _, a := range list {
		kids[parentOf(a)] = true
	}
	under := func(x, a string) bool { return x == a || strings.HasPrefix(x, a+":") }
	expB, expA := make([]float64, len(cols)), make([]float64, len(cols))
	incB, incA := make([]float64, len(cols)), make([]float64, len(cols))
	for _, a := range list {
		income := j.TypeOf(a) == TypeIncome
		sign := 1.0
		if income {
			sign = -1
		}
		row := BudgetRow{Account: a, Name: a[strings.LastIndex(a, ":")+1:], Parent: parentOf(a), Depth: strings.Count(a, ":"),
			Children: kids[a], Income: income, Budgeted: true}
		var tb, ta float64
		for ci := range cols {
			b, act := 0.0, 0.0
			for x, bs := range budget {
				if under(x, a) {
					b += f64(bs[ci]) * sign
				}
			}
			for x, byCol := range actual {
				if under(x, a) && byCol[ci] != nil {
					act += v.Value(byCol[ci], endDay(cols[ci])) * sign
				}
			}
			row.Cells = append(row.Cells, j.budgetCell(b, act, v.Commodity))
			tb += b
			ta += act
			if parentOf(a) == "" {
				if income {
					incB[ci] += b
					incA[ci] += act
				} else {
					expB[ci] += b
					expA[ci] += act
				}
			}
		}
		row.Total = j.budgetCell(tb, ta, v.Commodity)
		rep.Rows = append(rep.Rows, row)
	}
	sumRow := func(name string, bs, as []float64, income bool) BudgetRow {
		r := BudgetRow{Account: name, Name: name, Income: income, Budgeted: true}
		var tb, ta float64
		for ci := range cols {
			r.Cells = append(r.Cells, j.budgetCell(bs[ci], as[ci], v.Commodity))
			tb += bs[ci]
			ta += as[ci]
		}
		r.Total = j.budgetCell(tb, ta, v.Commodity)
		return r
	}
	rep.Expenses = sumRow("Expenses", expB, expA, false)
	rep.Income = sumRow("Income", incB, incA, true)
	rep.Unbudgeted = sumRow("Unbudgeted", make([]float64, len(cols)), unb, false)
	rep.Unbudgeted.Budgeted = false
	today := day(o.Now.Year(), o.Now.Month(), o.Now.Day())
	last := cols[len(cols)-1]
	for _, c := range cols {
		if !today.Before(c.Begin) && today.Before(c.End) {
			last = c
		}
	}
	if !today.Before(last.Begin) && today.Before(last.End) {
		rep.Elapsed = round2((today.Sub(last.Begin).Hours()/24 + 1) / (last.End.Sub(last.Begin).Hours() / 24) * 100)
	}
	return rep, nil
}

func (j *Journal) budgetCell(b, a float64, com string) BudgetCell {
	b, a = round2(b), round2(a)
	c := BudgetCell{Budget: b, Actual: a, Remaining: round2(b - a)}
	if b != 0 {
		c.Pct = round2(a / b * 100)
	}
	w := func(x float64) string {
		return j.Pretty().Money(com, x)
	}
	c.BudgetText, c.ActualText, c.RemainingText = w(c.Budget), w(c.Actual), w(c.Remaining)
	return c
}

// BudgetTable reads an org table of budgets:
//
//	| Account                 | Monthly | Notes |
//	| Expenses:Food:Groceries | $600    |       |
//
// The header names the account column (Account or Category) and the
// amount column: Monthly, Weekly, Yearly... (its interval), or Amount /
// Budget beside a Period column. A From column dates a row. Rows whose
// first cell is no account (a Total under a rule) are passed over. def is
// the commodity of a bare number.
func BudgetTable(rows [][]string, def string, now time.Time, file string, line int) ([]BudgetItem, error) {
	if len(rows) < 2 {
		return nil, fmt.Errorf("a budget table needs a header row and a row")
	}
	head := rows[0]
	acctCol, amtCol, perCol, fromCol := -1, -1, -1, -1
	colPeriod := ""
	for i, h := range head {
		h = strings.ToLower(strings.TrimSpace(h))
		switch {
		case h == "account" || h == "category" || h == "accounts":
			acctCol = i
		case h == "period" || h == "every" || h == "interval" || h == "frequency":
			perCol = i
		case h == "from" || h == "since" || h == "start" || h == "starting":
			fromCol = i
		case h == "amount" || h == "budget" || h == "planned":
			if amtCol < 0 {
				amtCol = i
			}
		default:
			if p := NormInterval(h); p != "" && amtCol < 0 {
				amtCol, colPeriod = i, p
			} else if h == "biweekly" && amtCol < 0 {
				amtCol, colPeriod = i, "biweekly"
			}
		}
	}
	if acctCol < 0 || amtCol < 0 {
		return nil, fmt.Errorf("a budget table's header names an Account column and an amount column (Monthly, Yearly, Amount...)")
	}
	out := []BudgetItem{}
	for ri, r := range rows[1:] {
		if r == nil || acctCol >= len(r) || amtCol >= len(r) {
			continue
		}
		acct := strings.TrimSpace(r[acctCol])
		if !strings.Contains(acct, ":") && !isTopName(acct) {
			continue
		}
		cell := strings.TrimSpace(r[amtCol])
		if cell == "" {
			continue
		}
		a, err := ParseInput(cell, def, nil)
		if err != nil {
			return nil, fmt.Errorf("row %d: %s: %v", ri+2, cell, err)
		}
		period, every := colPeriod, 1
		var from, until time.Time
		if period == "biweekly" {
			period, every = "weekly", 2
		}
		if perCol >= 0 && perCol < len(r) && strings.TrimSpace(r[perCol]) != "" {
			p, e, f, u, ok := ParseBudgetPeriod(r[perCol], now)
			if !ok {
				return nil, fmt.Errorf("row %d: %q is no period (monthly, yearly...)", ri+2, r[perCol])
			}
			period, every, from, until = p, e, f, u
		}
		if period == "" {
			period = "monthly"
		}
		if fromCol >= 0 && fromCol < len(r) && strings.TrimSpace(r[fromCol]) != "" {
			if p, err := ParsePeriod(r[fromCol], now); err == nil {
				from = p.Begin
			}
		}
		out = append(out, BudgetItem{Account: acct, Amount: a, Period: period, Every: every, From: from, Until: until,
			Source: "table", File: file, Line: line + ri + 1})
	}
	return out, nil
}

func isTopName(a string) bool {
	switch strings.ToLower(a) {
	case "expenses", "income", "revenue", "revenues", "expense":
		return true
	}
	return false
}

// SuggestBudget is a starting budget: each expense account's (at depth)
// average monthly spending over the months before now, rounded up to a
// tidy number. For a new budget file.
// sourceRank orders budget sources: an org table over the journal's own
// custom "budget" lines over its ~ periodic entries.
func sourceRank(src string) int {
	switch src {
	case "table", "suggested":
		return 2
	case "custom":
		return 1
	}
	return 0
}

// Effective is the items a report goes by. An account budgeted in several
// places keeps only the strongest source's items (an org table over custom
// lines over ~ entries), and of two items for one account from the same
// day, the later replaces the earlier - so a budget copied into a second
// table, or a table beside the ~ entries it started from, is not counted
// twice.
func Effective(items []BudgetItem) []BudgetItem {
	best := map[string]int{}
	for _, it := range items {
		if r, ok := best[it.Account]; !ok || sourceRank(it.Source) > r {
			best[it.Account] = sourceRank(it.Source)
		}
	}
	type key struct {
		acct string
		from time.Time
	}
	last := map[key]int{}
	for i, it := range items {
		if sourceRank(it.Source) == best[it.Account] {
			last[key{it.Account, it.From}] = i
		}
	}
	out := []BudgetItem{}
	for i, it := range items {
		if sourceRank(it.Source) == best[it.Account] && last[key{it.Account, it.From}] == i {
			out = append(out, it)
		}
	}
	return out
}

// Monthly is what an item comes to in a month.
func (it BudgetItem) Monthly() float64 {
	x, _ := it.Amount.Q.Float64()
	every := float64(it.Every)
	if every < 1 {
		every = 1
	}
	switch it.Period {
	case "daily":
		return x * 365 / 12 / every
	case "weekly":
		return x * 52 / 12 / every
	case "quarterly":
		return x / 3 / every
	case "yearly":
		return x / 12 / every
	}
	return x / every
}

// SuggestBudget is a budget to start from: what already budgets an account
// (existing: the journal's entries and org tables, still in force), then,
// for spending nothing covers, the average month of the last months,
// rounded up. An account is covered when it, an account above it or one
// under it has a budget.
func (j *Journal) SuggestBudget(months, depth int, now time.Time, commodity string, existing ...BudgetItem) []BudgetItem {
	if months <= 0 {
		months = 6
	}
	if depth <= 0 {
		depth = 2
	}
	v := NewValuer(j, "market", commodity)
	end := day(now.Year(), now.Month(), 1)
	begin := end.AddDate(0, -months, 0)
	sums := map[string]float64{}
	j.each(Filter{Period: Period{begin, end}}, func(t *Transaction, p *Posting) {
		if j.TypeOf(p.Account) != TypeExpenses {
			return
		}
		x, _ := v.AmountValue(p.Amount, t.Date)
		sums[Truncate(p.Account, depth)] += f64(x)
	})
	out := []BudgetItem{}
	for _, it := range Effective(existing) {
		if !it.Until.IsZero() && !it.Until.After(now) {
			continue
		}
		out = append(out, it)
	}
	covered := func(a string) bool {
		for _, it := range out {
			if it.Account == a || strings.HasPrefix(a, it.Account+":") || strings.HasPrefix(it.Account, a+":") {
				return true
			}
		}
		return false
	}
	names := []string{}
	for a := range sums {
		if !covered(a) {
			names = append(names, a)
		}
	}
	sort.Strings(names)
	for _, a := range names {
		avg := sums[a] / float64(months)
		if avg <= 0 {
			continue
		}
		out = append(out, BudgetItem{Account: a, Amount: Amount{v.Commodity, new(big.Rat).SetFloat64(tidyUp(avg))}, Period: "monthly", Source: "suggested"})
	}
	return out
}

// tidyUp rounds up to 2 significant figures-ish: 47 → 50, 612 → 650, 1840 → 1900.
func tidyUp(x float64) float64 {
	step := 5.0
	switch {
	case x >= 5000:
		step = 250
	case x >= 1000:
		step = 100
	case x >= 200:
		step = 50
	case x >= 50:
		step = 10
	}
	n := float64(int(x/step)) * step
	if n < x {
		n += step
	}
	return n
}
