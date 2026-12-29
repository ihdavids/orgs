package ledger

// A query language for journals, modelled on beancount's BQL (bean-query),
// that answers for ledger, hledger and beancount journals alike with no
// beancount installed.
//
//	SELECT [DISTINCT] target [AS name], …
//	  [FROM [expr] [OPEN ON date] [CLOSE [ON date]] [CLEAR]]
//	  [WHERE expr]
//	  [GROUP BY expr|position|alias, … [HAVING expr]]
//	  [ORDER BY expr [ASC|DESC], …]
//	  [PIVOT BY a, b]
//	  [LIMIT n]
//	BALANCES [AT cost|units|value] [FROM …] [WHERE …]
//	JOURNAL ['account regex'] [AT cost|units|value] [FROM …]
//	PRINT [FROM …]
//	RUN name                  (a saved beancount `query` directive)
//
// A row is a posting. FROM's expression picks transactions (entries) and
// WHERE picks postings, as in beancount. A target is an expression or *
// (date, flag, payee, narration, account, position). With an aggregate
// and no GROUP BY, the other targets are the groups, as bean-query does.
// GROUP BY and ORDER BY may name a column by its position (from 1) or
// alias, or repeat its expression.
//
// Columns, functions and aggregates are the tables bqlColumns, bqlFuncs
// and bqlAggregates (QueryCompletions lists them). Operators: = != (<>)
// < <= > >= ~ !~ (a regular expression found anywhere, case insensitive),
// [NOT] IN (a list (a, b) or a set: 'food' IN tags), IS [NOT] NULL, AND OR
// NOT, + - * / %, parentheses. Literals: 'strings' or "strings", numbers,
// dates 2026-01-01, TRUE, FALSE, NULL. `--` starts a comment.
//
// Where it differs from bean-query:
//   - An inventory adds lots of one commodity at one cost currency
//     together (it keeps the units and the total cost, not each lot), and
//     is written as its units, one commodity per line (", " in org).
//     units(), cost() and value() of it still answer exactly.
//   - Ledger's @ is a held cost (ledger keeps it as the lot's price), so a
//     ledger `10 AAPL @ $10` has a cost; beancount's @ is a conversion and
//     has none, as in beancount. A ledger journal with {lot prices} and a
//     beancount one give the same answers.
//   - value(x) values at the row's date; value of an aggregate (which has
//     no one row) at the CLOSE ON date's eve, else the `now` the query is
//     run with. With no price it is the units, as beancount's is.
//   - OPEN ON summarizes what came before into one transaction per account
//     dated the day before (income and expenses into
//     Equity:Earnings:Previous, the rest against Equity:Opening-Balances),
//     CLOSE ON drops what comes on or after its date, CLEAR moves income and
//     expenses into Equity:Earnings:Current. No conversions entry is made:
//     a sum across currencies does not come to zero.
//   - tags includes a posting's own tags (ledger's `; :tag:` on a posting).
//     meta(key) is a posting's metadata, entry_meta(key) the transaction's,
//     any_meta(key) either; a ledger `; key: value` comment is metadata.
//   - open_date(account) of a ledger account (no open directive) is the day
//     it was first used. lineno is the transaction's line; location the
//     posting's file:line. id is a hash of the file, line, date and
//     description, not beancount's.
//   - flag is the transaction's (ledger's * and !, "" for neither).
//   - Only transactions are rows: no balance, note, pad or price entries.
//   - A division by zero, or arithmetic on what has no answer, is NULL
//     rather than an error; safediv is 0.
//   - Extras: HAVING, IS NULL, NOT IN, %, ymonth(), coalesce(),
//     account_type(), joinstr(), subst(), maxwidth(), string + string,
//     date ± days and date - date, RUN 'name'.
//   - PIVOT BY a, b makes a's values the rows and b's the columns; with
//     one other column the cells are its values and the columns are named
//     by b, with more each is named "b/column".

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"math/big"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

// QueryColumn is a result's column: its name and the type of its values
// (string, number, date, boolean, amount, position, inventory, set).
type QueryColumn struct {
	Name string
	Type string
}

// QueryValue is one cell, for a client: written as text, and as the
// number, date or amounts it holds for one that charts it.
type QueryValue struct {
	Type string
	Text string
	Null bool `json:",omitempty"`
	// A number, or an amount's or position's quantity.
	Number   float64 `json:",omitempty"`
	Quantity string  `json:",omitempty"` // exact, as a decimal
	Date     string  `json:",omitempty"` // YYYY-MM-DD
	Bool     bool    `json:",omitempty"`
	// An amount, a position's units or an inventory's, by commodity.
	Amts []Amt `json:",omitempty"`
	// What a position or inventory cost.
	Cost  []Amt    `json:",omitempty"`
	Items []string `json:",omitempty"` // a set
	raw   any
}

// QueryResult is what a query answers. Kind "print" is PRINT's: one
// column, each row a transaction written as journal text.
type QueryResult struct {
	Kind    string
	Columns []QueryColumn
	Rows    [][]QueryValue
	Dialect string `json:",omitempty"` // PRINT's
}

// SavedQuery is a beancount `query "name" "SELECT …"` directive.
type SavedQuery struct {
	Name  string
	Query string
	File  string
	Line  int
	Date  string
}

// SavedQueries is every query directive, in the order written.
func (j *Journal) SavedQueries() []SavedQuery {
	out := []SavedQuery{}
	for _, d := range j.Directives {
		if d.Kind != "query" || len(d.Args) < 2 {
			continue
		}
		out = append(out, SavedQuery{Name: d.Args[0], Query: d.Args[1], File: d.File, Line: d.Line, Date: d.Date.Format("2006-01-02")})
	}
	return out
}

// Query runs a query. now is today, for today() and for valuing what has
// no one date. An error that is the query's is a *QueryError.
func (j *Journal) Query(q string, now time.Time) (*QueryResult, error) {
	st, err := bqlParse(q)
	if err != nil {
		return nil, err
	}
	if st.kind == "run" {
		var found *SavedQuery
		for _, s := range j.SavedQueries() {
			s := s
			if s.Name == st.run || (found == nil && strings.EqualFold(s.Name, st.run)) {
				found = &s
			}
		}
		if found == nil {
			names := []string{}
			for _, s := range j.SavedQueries() {
				names = append(names, s.Name)
			}
			return nil, bqlErrAt(q, st.pos, bqlNearest(st.run, names), "no saved query named %q", st.run)
		}
		r, err := j.Query(found.Query, now)
		if qe, ok := err.(*QueryError); ok {
			qe.Msg = fmt.Sprintf("in the saved query %q (%s:%d): %s", found.Name, found.File, found.Line, qe.Msg)
		}
		return r, err
	}
	r, err := j.bqlRun(st, q, now)
	if r != nil {
		r.alignNumbers()
	}
	return r, err
}

// alignNumbers writes every number of a column with the same decimals, the
// most any of them needs (to 8): 507.00 above 466.17, not 507.
func (r *QueryResult) alignNumbers() {
	for c := range r.Columns {
		d := 0
		for _, row := range r.Rows {
			if c < len(row) {
				if x, ok := row[c].raw.(*big.Rat); ok && !x.IsInt() {
					d = max(d, min(decimalsOf(x), 8))
				}
			}
		}
		if d == 0 {
			continue
		}
		for _, row := range r.Rows {
			if c < len(row) {
				if x, ok := row[c].raw.(*big.Rat); ok {
					row[c].Text = x.FloatString(d)
				}
			}
		}
	}
}

// bqlEntries is the transactions in date order (the order written within
// a day).
func (j *Journal) bqlEntries() []*Transaction {
	ts := append([]*Transaction{}, j.Transactions...)
	sort.SliceStable(ts, func(a, b int) bool { return ts[a].Date.Before(ts[b].Date) })
	return ts
}

func (j *Journal) bqlEquity(opt, def string) string {
	root := TypeEquity
	if j.Options != nil {
		if r := j.Options["name_equity"]; r != "" {
			root = r
		}
		if v := j.Options[opt]; v != "" {
			def = v
		}
	}
	if strings.Contains(def, ":") && strings.HasPrefix(def, root+":") {
		return def
	}
	return root + ":" + def
}

// bqlSummary is a made transaction: one per account, each against other.
func (j *Journal) bqlSummary(bal map[string]*bqlInv, d time.Time, other, words string, flip bool) []*Transaction {
	accts := []string{}
	for a := range bal {
		accts = append(accts, a)
	}
	sort.Strings(accts)
	out := []*Transaction{}
	for _, a := range accts {
		inv := bal[a]
		ks := inv.lots()
		if len(ks) == 0 {
			continue
		}
		narr := fmt.Sprintf(words, a)
		t := &Transaction{Date: d, Status: "S", Payee: narr, Narration: narr, Tags: map[string]string{}, Synthetic: true, Dialect: j.Dialect}
		for _, k := range ks {
			l := inv.m[k]
			units := Amount{k.com, new(big.Rat).Set(l.units)}
			var cost *Amount
			weight := Amount{k.com, new(big.Rat).Set(l.units)}
			if k.cur != "" {
				c := Amount{k.cur, new(big.Rat).Set(l.cost)}
				cost, weight = &c, Amount{k.cur, new(big.Rat).Set(l.cost)}
			}
			if flip {
				units, weight = units.Neg(), weight.Neg()
				if cost != nil {
					c := cost.Neg()
					cost = &c
				}
			}
			t.Postings = append(t.Postings,
				&Posting{Account: a, Amount: units, Cost: cost, Tags: map[string]string{}},
				&Posting{Account: other, Amount: weight.Neg(), Tags: map[string]string{}})
		}
		out = append(out, t)
	}
	return out
}

func (j *Journal) bqlIncomeOrExpense(a string) bool {
	t := j.TypeOf(a)
	return t == TypeIncome || t == TypeExpenses
}

// bqlOpen summarizes what comes before d.
func (j *Journal) bqlOpen(entries []*Transaction, d time.Time) []*Transaction {
	prev := j.bqlEquity("account_previous_earnings", "Earnings:Previous")
	opening := j.bqlEquity("account_previous_balances", "Opening-Balances")
	bal := map[string]*bqlInv{}
	rest := []*Transaction{}
	for _, t := range entries {
		if !t.Date.Before(d) {
			rest = append(rest, t)
			continue
		}
		for _, p := range t.Postings {
			a := p.Account
			if j.bqlIncomeOrExpense(a) {
				a = prev
			}
			if bal[a] == nil {
				bal[a] = bqlNewInv()
			}
			bal[a].add(p.Amount, bqlHeldCost(t, p))
		}
	}
	sum := j.bqlSummary(bal, d.AddDate(0, 0, -1), opening, "Opening balance for '%s' (Summarization)", false)
	return append(sum, rest...)
}

// bqlClear moves income and expenses into current earnings on d.
func (j *Journal) bqlClear(entries []*Transaction, d time.Time) []*Transaction {
	cur := j.bqlEquity("account_current_earnings", "Earnings:Current")
	bal := map[string]*bqlInv{}
	for _, t := range entries {
		for _, p := range t.Postings {
			if j.bqlIncomeOrExpense(p.Account) {
				if bal[p.Account] == nil {
					bal[p.Account] = bqlNewInv()
				}
				bal[p.Account].add(p.Amount, bqlHeldCost(t, p))
			}
		}
	}
	return append(entries, j.bqlSummary(bal, d, cur, "Transfer balance for '%s' (Transfer balance)", true)...)
}

type bqlGroup struct {
	rep  bqlCtx
	accs []bqlAcc
}

func (j *Journal) bqlRun(st *bqlStmt, q string, now time.Time) (*QueryResult, error) {
	e := &bqlEnv{j: j, q: q, now: now, at: now}
	entries := j.bqlEntries()
	if f := st.from; f != nil {
		if f.expr != nil {
			e.entry = true
			x, err := e.compile(f.expr)
			e.entry = false
			if err != nil {
				return nil, err
			}
			kept := entries[:0:0]
			c := &bqlCtx{}
			for _, t := range entries {
				c.t = t
				if bqlTruthy(x.fn(c)) {
					kept = append(kept, t)
				}
			}
			entries = kept
		}
		if f.open != nil {
			entries = j.bqlOpen(entries, *f.open)
		}
		if f.close != nil {
			kept := entries[:0:0]
			for _, t := range entries {
				if t.Date.Before(*f.close) {
					kept = append(kept, t)
				}
			}
			entries = kept
			e.at = f.close.AddDate(0, 0, -1)
		}
		if f.clear {
			d := e.at
			if f.close == nil && len(entries) > 0 {
				d = entries[len(entries)-1].Date
			}
			entries = j.bqlClear(entries, d)
		}
	}
	if st.kind == "print" {
		return j.bqlPrint(entries), nil
	}

	// Targets.
	type col struct {
		name string
		x    bqlExpr
		node *bqlNode
		text string
	}
	cols := []col{}
	e.allowAgg = true
	for _, tg := range st.targets {
		if tg.star {
			for _, n := range []string{"date", "flag", "payee", "narration", "account", "position"} {
				c := bqlColumns[n]
				cols = append(cols, col{name: n, x: bqlExpr{fn: c.fn, typ: c.typ}, node: bqlCol(n, tg.pos), text: n})
			}
			continue
		}
		x, err := e.compile(tg.expr)
		if err != nil {
			return nil, err
		}
		name := tg.alias
		if name == "" {
			name = tg.expr.String()
		}
		cols = append(cols, col{name: name, x: x, node: tg.expr, text: tg.expr.String()})
	}
	visible := len(cols)
	aggregated := len(st.groupBy) > 0 || st.having != nil
	for _, c := range cols {
		aggregated = aggregated || c.x.agg
	}

	// WHERE.
	e.allowAgg = false
	var where bqlFn
	if st.where != nil {
		x, err := e.compile(st.where)
		if err != nil {
			return nil, err
		}
		where = x.fn
	}

	// Resolves a GROUP BY, ORDER BY or PIVOT BY item to a column: by
	// position, alias, or its expression; -1 when it is none of them.
	resolve := func(n *bqlNode) (int, error) {
		if n.kind == "lit" {
			if r, ok := n.val.(*big.Rat); ok && r.IsInt() {
				k := int(r.Num().Int64())
				if k < 1 || k > visible {
					return 0, e.errAt(n, "", "there is no column %d (there are %d)", k, visible)
				}
				return k - 1, nil
			}
		}
		if n.kind == "col" {
			for i := 0; i < visible; i++ {
				if strings.EqualFold(cols[i].name, n.op) {
					return i, nil
				}
			}
		}
		s := n.String()
		for i := 0; i < visible; i++ {
			if cols[i].text == s {
				return i, nil
			}
		}
		return -1, nil
	}

	// Groups.
	var keys []bqlFn
	if aggregated {
		texts := map[string]bool{}
		if len(st.groupBy) > 0 {
			for _, g := range st.groupBy {
				i, err := resolve(g)
				if err != nil {
					return nil, err
				}
				if i >= 0 {
					if cols[i].x.agg {
						return nil, e.errAt(g, "", "cannot group by an aggregate (%s)", cols[i].name)
					}
					keys = append(keys, cols[i].x.fn)
					texts[cols[i].text] = true
					continue
				}
				x, err := e.compile(g)
				if err != nil {
					return nil, err
				}
				keys = append(keys, x.fn)
				texts[g.String()] = true
			}
			for _, c := range cols[:visible] {
				if !c.x.agg && !c.x.konst && !texts[c.text] {
					return nil, e.errAt(c.node, "", "%s is neither in GROUP BY nor inside an aggregate", c.name)
				}
			}
		} else {
			for _, c := range cols[:visible] {
				if !c.x.agg {
					keys = append(keys, c.x.fn)
				}
			}
		}
	}
	var having bqlFn
	if st.having != nil {
		e.allowAgg = true
		x, err := e.compile(st.having)
		if err != nil {
			return nil, err
		}
		having = x.fn
	}

	// ORDER BY: a column, or one added out of sight.
	type order struct {
		col  int
		desc bool
	}
	orders := []order{}
	e.allowAgg = aggregated
	for _, o := range st.orderBy {
		i, err := resolve(o.expr)
		if err != nil {
			return nil, err
		}
		if i < 0 {
			x, err := e.compile(o.expr)
			if err != nil {
				return nil, err
			}
			cols = append(cols, col{name: o.expr.String(), x: x, node: o.expr, text: o.expr.String()})
			i = len(cols) - 1
		}
		orders = append(orders, order{i, o.desc})
	}
	pivot := []int{}
	for _, n := range st.pivot {
		i, err := resolve(n)
		if err != nil {
			return nil, err
		}
		if i < 0 {
			return nil, e.errAt(n, "", "PIVOT BY names selected columns, and %s is not one", n.String())
		}
		pivot = append(pivot, i)
	}
	if len(st.pivot) > 0 && (len(pivot) != 2 || pivot[0] == pivot[1]) {
		return nil, e.errAt(st.pivot[0], "", "PIVOT BY takes two different columns: the rows' and the columns'")
	}
	if len(pivot) == 2 && visible < 3 {
		return nil, e.errAt(st.pivot[0], "", "PIVOT BY needs a third column to fill the cells with")
	}

	// The rows.
	rows := [][]any{}
	evalRow := func(c *bqlCtx) []any {
		r := make([]any, len(cols))
		for i, cl := range cols {
			r[i] = cl.x.fn(c)
		}
		return r
	}
	var run *bqlInv
	if e.needBal {
		run = bqlNewInv()
	}
	groups := map[string]*bqlGroup{}
	order0 := []*bqlGroup{}
	c := &bqlCtx{}
	var kb strings.Builder
	for _, t := range entries {
		c.t = t
		for _, p := range t.Postings {
			c.p = p
			c.bal = nil
			if where != nil && !bqlTruthy(where(c)) {
				continue
			}
			if run != nil {
				run.add(p.Amount, bqlHeldCost(t, p))
				c.bal = run.clone()
			}
			if !aggregated {
				rows = append(rows, evalRow(c))
				continue
			}
			kb.Reset()
			for _, k := range keys {
				kb.WriteString(bqlKey(k(c)))
				kb.WriteByte(0)
			}
			g := groups[kb.String()]
			if g == nil {
				g = &bqlGroup{rep: *c}
				for _, a := range e.aggs {
					g.accs = append(g.accs, a.newAcc())
				}
				groups[kb.String()] = g
				order0 = append(order0, g)
			}
			for i, a := range e.aggs {
				if a.arg == nil {
					g.accs[i].add(true)
				} else {
					g.accs[i].add(a.arg(c))
				}
			}
		}
	}
	if aggregated {
		if len(order0) == 0 && len(keys) == 0 {
			g := &bqlGroup{rep: bqlCtx{t: &Transaction{Tags: map[string]string{}}, p: &Posting{Tags: map[string]string{}}, bal: bqlNewInv()}}
			for _, a := range e.aggs {
				g.accs = append(g.accs, a.newAcc())
			}
			order0 = append(order0, g)
		}
		for _, g := range order0 {
			gc := g.rep
			gc.accs = g.accs
			if having != nil && !bqlTruthy(having(&gc)) {
				continue
			}
			rows = append(rows, evalRow(&gc))
		}
	}

	if st.distinct {
		seen := map[string]bool{}
		kept := rows[:0]
		for _, r := range rows {
			kb.Reset()
			for _, v := range r[:visible] {
				kb.WriteString(bqlKey(v))
				kb.WriteByte(0)
			}
			if !seen[kb.String()] {
				seen[kb.String()] = true
				kept = append(kept, r)
			}
		}
		rows = kept
	}
	if len(orders) > 0 {
		sort.SliceStable(rows, func(a, b int) bool {
			for _, o := range orders {
				k := bqlSortCmp(rows[a][o.col], rows[b][o.col])
				if k != 0 {
					return (k < 0) != o.desc
				}
			}
			return false
		})
	}

	res := &QueryResult{Kind: "select"}
	for _, cl := range cols[:visible] {
		res.Columns = append(res.Columns, QueryColumn{Name: cl.name, Type: cl.x.typ})
	}
	for i := range rows {
		rows[i] = rows[i][:visible]
	}
	if len(pivot) == 2 {
		res.Columns, rows = bqlPivot(j.Styles, res.Columns, rows, pivot[0], pivot[1])
	}
	if st.limit >= 0 && len(rows) > st.limit {
		rows = rows[:st.limit]
	}
	// A column whose type depends on its values: the first value's.
	for i := range res.Columns {
		if t := res.Columns[i].Type; t == "any" || t == "null" {
			res.Columns[i].Type = "string"
			for _, r := range rows {
				if r[i] != nil {
					res.Columns[i].Type = bqlTypeOf(r[i])
					break
				}
			}
		}
	}
	res.Rows = make([][]QueryValue, len(rows))
	for i, r := range rows {
		out := make([]QueryValue, len(r))
		for k, v := range r {
			out[k] = bqlValue(j.Styles, res.Columns[k].Type, v)
		}
		res.Rows[i] = out
	}
	return res, nil
}

// bqlPivot turns column b's values into columns.
func bqlPivot(ss Styles, cols []QueryColumn, rows [][]any, a, b int) ([]QueryColumn, [][]any) {
	others := []int{}
	for i := range cols {
		if i != a && i != b {
			others = append(others, i)
		}
	}
	rowKeys, rowVals := []string{}, map[string]any{}
	colKeys, colVals := []string{}, map[string]any{}
	cells := map[string]map[string][]any{}
	for _, r := range rows {
		rk, ck := bqlKey(r[a]), bqlKey(r[b])
		if _, ok := rowVals[rk]; !ok {
			rowKeys = append(rowKeys, rk)
			rowVals[rk] = r[a]
			cells[rk] = map[string][]any{}
		}
		if _, ok := colVals[ck]; !ok {
			colKeys = append(colKeys, ck)
			colVals[ck] = r[b]
		}
		cells[rk][ck] = r
	}
	sort.SliceStable(colKeys, func(x, y int) bool { return bqlSortCmp(colVals[colKeys[x]], colVals[colKeys[y]]) < 0 })
	out := []QueryColumn{cols[a]}
	for _, ck := range colKeys {
		name := bqlText(ss, colVals[ck])
		for _, o := range others {
			n := name
			if len(others) > 1 {
				n = name + "/" + cols[o].Name
			}
			out = append(out, QueryColumn{Name: n, Type: cols[o].Type})
		}
	}
	outRows := [][]any{}
	for _, rk := range rowKeys {
		r := []any{rowVals[rk]}
		for _, ck := range colKeys {
			src := cells[rk][ck]
			for _, o := range others {
				if src == nil {
					r = append(r, nil)
				} else {
					r = append(r, src[o])
				}
			}
		}
		outRows = append(outRows, r)
	}
	return out, outRows
}

func bqlAmts(ss Styles, m Mixed) []Amt {
	clean := Mixed{}
	for c, q := range m {
		if !ss.nearZero(c, q) {
			clean[c] = q
		}
	}
	return ss.Amts(clean)
}

// bqlValue is a raw value for a client.
func bqlValue(ss Styles, typ string, v any) QueryValue {
	out := QueryValue{Type: typ, Text: bqlText(ss, v), raw: v}
	switch x := v.(type) {
	case nil:
		out.Null = true
	case bool:
		out.Bool = x
	case *big.Rat:
		out.Number, _ = x.Float64()
		out.Quantity = trimZeros(x.FloatString(10))
	case time.Time:
		out.Date = x.Format("2006-01-02")
	case Amount:
		out.Number, _ = bqlQ(x).Float64()
		out.Quantity = trimZeros(bqlQ(x).FloatString(10))
		out.Amts = ss.Amts(Mixed{x.Commodity: bqlQ(x)})
		if len(out.Amts) == 0 {
			out.Amts = []Amt{{Commodity: x.Commodity, Quantity: "0", Text: out.Text}}
		}
	case bqlPos:
		out.Number, _ = bqlQ(x.Units).Float64()
		out.Quantity = trimZeros(bqlQ(x.Units).FloatString(10))
		out.Amts = ss.Amts(Mixed{x.Units.Commodity: bqlQ(x.Units)})
		if x.Cost != nil {
			out.Cost = ss.Amts(Mixed{x.Cost.Commodity: bqlQ(*x.Cost)})
		}
	case *bqlInv:
		out.Amts = bqlAmts(ss, x.units())
		out.Cost = bqlAmts(ss, x.cost())
	case []string:
		out.Items = x
	}
	return out
}

// bqlPrint is PRINT: each transaction as journal text.
func (j *Journal) bqlPrint(entries []*Transaction) *QueryResult {
	res := &QueryResult{Kind: "print", Columns: []QueryColumn{{Name: "entry", Type: "string"}}, Dialect: j.Dialect}
	for _, t := range entries {
		dialect := t.Dialect
		if dialect == "" {
			dialect = j.Dialect
		}
		nt := TxnOf(j, t, time.Time{})
		bean := dialect == "beancount"
		if t.Synthetic && !bean {
			nt.Status = ""
		}
		for i, p := range t.Postings {
			if i >= len(nt.Postings) || p.Elided {
				continue
			}
			h := bqlHeldCost(t, p)
			if !bean || bqlQ(p.Amount).Sign() == 0 {
				continue
			}
			np := &nt.Postings[i]
			np.Cost, np.Price = "", ""
			if h != nil {
				unit := Amount{h.Commodity, new(big.Rat).Quo(new(big.Rat).Abs(bqlQ(*h)), new(big.Rat).Abs(bqlQ(p.Amount)))}
				np.Cost = formatFor(j.Styles, unit, true)
			}
			if p.Price != nil {
				unit := Amount{p.Price.Commodity, new(big.Rat).Quo(new(big.Rat).Abs(bqlQ(*p.Price)), new(big.Rat).Abs(bqlQ(p.Amount)))}
				np.Price = formatFor(j.Styles, unit, true)
			}
		}
		lines, err := FormatTxn(nt, LayoutOf("", dialect, j), j.Styles)
		if err != nil {
			lines = []string{t.Date.Format("2006-01-02") + " " + t.Description()}
			for _, p := range t.Postings {
				lines = append(lines, "    "+p.Account+"  "+j.Styles.Format(p.Amount.Commodity, bqlQ(p.Amount)))
			}
		}
		text := strings.Join(lines, "\n")
		res.Rows = append(res.Rows, []QueryValue{{Type: "string", Text: text, raw: text}})
	}
	return res
}

// ---------------------------------------------------------------------------
// Writing a result
// ---------------------------------------------------------------------------

func bqlRightAligned(t string) bool {
	switch t {
	case "number", "amount", "position", "inventory":
		return true
	}
	return false
}

// OrgLines is the result as an org table: a header, a rule and the rows,
// amounts written as the journal writes them (with thousands marked) and
// an inventory's commodities joined with ", ". PRINT's is a source block.
func (r *QueryResult) OrgLines(j *Journal) []string {
	if r.Kind == "print" {
		lang := r.Dialect
		if lang == "" {
			lang = "ledger"
		}
		out := []string{"#+begin_src " + lang}
		for i, row := range r.Rows {
			if i > 0 {
				out = append(out, "")
			}
			for _, l := range strings.Split(row[0].Text, "\n") {
				if strings.HasPrefix(l, "*") || strings.HasPrefix(l, "#+") {
					l = "," + l
				}
				out = append(out, l)
			}
		}
		return append(out, "#+end_src")
	}
	var ss Styles
	if j != nil {
		ss = j.Pretty()
	}
	head := []string{}
	for _, c := range r.Columns {
		head = append(head, c.Name)
	}
	rows := [][]string{head, nil}
	for _, row := range r.Rows {
		cells := []string{}
		for _, v := range row {
			if ss != nil && v.raw != nil {
				cells = append(cells, strings.Join(bqlLines(ss, v.raw), ", "))
			} else {
				cells = append(cells, v.Text)
			}
		}
		rows = append(rows, cells)
	}
	return OrgTable(rows)
}

// Text is the result as bean-query writes it: an aligned table, numbers
// and amounts on the right, an inventory one commodity a line. PRINT's is
// the transactions.
func (r *QueryResult) Text() string {
	if r.Kind == "print" {
		parts := []string{}
		for _, row := range r.Rows {
			parts = append(parts, row[0].Text)
		}
		if len(parts) == 0 {
			return ""
		}
		return strings.Join(parts, "\n\n") + "\n"
	}
	n := len(r.Columns)
	width := make([]int, n)
	for i, c := range r.Columns {
		width[i] = utf8.RuneCountInString(c.Name)
	}
	cells := make([][][]string, len(r.Rows))
	for ri, row := range r.Rows {
		cells[ri] = make([][]string, n)
		for i, v := range row {
			ls := []string{v.Text}
			if v.Type == "inventory" {
				ls = strings.Split(v.Text, ", ")
			}
			cells[ri][i] = ls
			for _, l := range ls {
				if w := utf8.RuneCountInString(l); w > width[i] {
					width[i] = w
				}
			}
		}
	}
	var b strings.Builder
	line := func(parts []string, right func(i int) bool) {
		out := make([]string, n)
		for i := range parts {
			pad := strings.Repeat(" ", width[i]-utf8.RuneCountInString(parts[i]))
			if right(i) {
				out[i] = pad + parts[i]
			} else {
				out[i] = parts[i] + pad
			}
		}
		b.WriteString(strings.TrimRight(strings.Join(out, "  "), " ") + "\n")
	}
	head := []string{}
	rule := []string{}
	for i, c := range r.Columns {
		head = append(head, c.Name)
		rule = append(rule, strings.Repeat("-", width[i]))
	}
	line(head, func(int) bool { return false })
	line(rule, func(int) bool { return false })
	for _, row := range cells {
		h := 1
		for _, c := range row {
			if len(c) > h {
				h = len(c)
			}
		}
		for k := 0; k < h; k++ {
			parts := make([]string, n)
			for i, c := range row {
				if k < len(c) {
					parts[i] = c[k]
				}
			}
			line(parts, func(i int) bool { return bqlRightAligned(r.Columns[i].Type) })
		}
	}
	return b.String()
}

// CSV is the result as comma separated values with a header row.
func (r *QueryResult) CSV() string {
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	head := []string{}
	for _, c := range r.Columns {
		head = append(head, c.Name)
	}
	_ = w.Write(head)
	for _, row := range r.Rows {
		rec := []string{}
		for _, v := range row {
			rec = append(rec, v.Text)
		}
		_ = w.Write(rec)
	}
	w.Flush()
	return buf.String()
}

// ---------------------------------------------------------------------------
// Completion
// ---------------------------------------------------------------------------

var bqlKeywords = []string{"SELECT", "DISTINCT", "FROM", "WHERE", "GROUP", "BY", "HAVING", "ORDER", "ASC", "DESC",
	"PIVOT", "LIMIT", "AS", "AND", "OR", "NOT", "IN", "IS", "NULL", "TRUE", "FALSE", "OPEN", "CLOSE", "ON", "CLEAR",
	"BALANCES", "JOURNAL", "PRINT", "AT", "RUN"}

// Where a string being typed is an account.
var bqlAccountCtx = []*regexp.Regexp{
	regexp.MustCompile(`(?i)\b(account|parent\(\s*account\s*\)|root\(\s*account\s*,\s*\d+\s*\))\s*(~|!~|=|!=)\s*$`),
	regexp.MustCompile(`(?i)\baccount\s+(not\s+)?in\s*\((\s*('[^']*'|"[^"]*")\s*,)*\s*$`),
	regexp.MustCompile(`(?i)\bjournal\s*$`),
	regexp.MustCompile(`(?i)\b(has_account|open_date|close_date|account_type)\(\s*$`),
}

// QueryCompletions is what may be typed at cursor (a byte offset into q):
// keywords, columns, functions and aggregates starting with the word
// being typed; or, inside a string after `account ~`, JOURNAL or
// has_account(, the accounts the text typed so far is part of (those it
// starts first).
func QueryCompletions(q string, cursor int, j *Journal) []string {
	if cursor < 0 || cursor > len(q) {
		cursor = len(q)
	}
	before := q[:cursor]
	// Inside a string?
	open, quote := -1, byte(0)
	for i := 0; i < len(before); i++ {
		c := before[i]
		switch {
		case quote != 0 && c == '\\':
			i++
		case quote != 0 && c == quote:
			quote, open = 0, -1
		case quote == 0 && (c == '\'' || c == '"'):
			quote, open = c, i
		}
	}
	if quote != 0 {
		lead := before[:open]
		ok := false
		for _, re := range bqlAccountCtx {
			if re.MatchString(lead) {
				ok = true
				break
			}
		}
		if !ok || j == nil {
			return []string{}
		}
		typed := strings.ToLower(strings.TrimLeft(before[open+1:], "^"))
		seen := map[string]bool{}
		first, then := []string{}, []string{}
		add := func(a string) {
			if a == "" || seen[a] {
				return
			}
			seen[a] = true
			l := strings.ToLower(a)
			switch {
			case strings.HasPrefix(l, typed):
				first = append(first, a)
			case strings.Contains(l, typed):
				then = append(then, a)
			}
		}
		for _, a := range j.Accounts {
			add(a)
		}
		for a := range j.Opens {
			add(a)
		}
		for _, t := range j.Transactions {
			for _, p := range t.Postings {
				add(p.Account)
			}
		}
		sort.Strings(first)
		sort.Strings(then)
		return append(first, then...)
	}
	start := len(before)
	for start > 0 {
		c := before[start-1]
		if c == '_' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') {
			start--
			continue
		}
		break
	}
	word := before[start:]
	low := strings.ToLower(word)
	lowerKw := word != "" && word == low
	out := []string{}
	for _, k := range bqlKeywords {
		if strings.HasPrefix(strings.ToLower(k), low) {
			if lowerKw {
				k = strings.ToLower(k)
			}
			out = append(out, k)
		}
	}
	for _, n := range bqlNames() {
		if strings.HasPrefix(n, low) && !contains(out, n) {
			out = append(out, n)
		}
	}
	return out
}
