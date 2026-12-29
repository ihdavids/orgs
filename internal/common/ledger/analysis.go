package ledger

import (
	"math"
	"math/big"
	"sort"
	"strings"
	"time"
)

func f64(q *big.Rat) float64 {
	if q == nil {
		return 0
	}
	f, _ := q.Float64()
	return f
}

func endDay(c Column) time.Time { return c.End.AddDate(0, 0, -1) }

// ---------------------------------------------------------------------------
// Holdings: what each account holds, what it cost, what it is worth
// ---------------------------------------------------------------------------

// Holding is one commodity in one account.
type Holding struct {
	Account   string
	Commodity string
	Units     string  // as the journal writes it: 12.5 AAPL
	Quantity  float64 // the number alone
	Cost      float64 // what it cost, in the report's commodity (average cost)
	AvgCost   float64 // per unit
	Price     float64 // per unit, on the day
	PriceDate string  `json:",omitempty"`
	Value     float64 // Units × Price
	Gain      float64 // Value − Cost: not yet realised
	GainPct   float64 // Gain / Cost × 100
	Realized  float64 // gains taken by selling, over the whole history
	Weight    float64 // percent of all holdings' value
	XIRR      float64 // annual return, percent, money weighted
	Priced    bool    // there was a price to value it with
	Cash      bool    // it is the report's commodity itself
}

// HoldingsReport is every holding on a day, and the same added up.
type HoldingsReport struct {
	Date        string
	Commodity   string
	Holdings    []Holding
	ByCommodity []Holding // one per commodity across accounts
	ByAccount   []Holding // one per account across commodities (Commodity "")
	Total       Holding   // everything
}

type lotAcc struct {
	units    *big.Rat
	basis    *big.Rat // in the report's commodity
	realized *big.Rat
	flows    []cashFlow
}

type cashFlow struct {
	date time.Time
	amt  float64 // negative paid in, positive taken out
}

// Holdings is what asset accounts (those matching the filter) hold at the
// end of the period, valued at the price that day, with average cost, gains
// and a money-weighted annual return (XIRR) for each: Fava's Holdings,
// Paisa's Assets › Balance and Gain.
func (j *Journal) Holdings(o ReportOptions) (*HoldingsReport, error) {
	v := NewValuer(j, "market", o.Commodity)
	at := o.Period.End
	if at.IsZero() {
		at = day(o.Now.Year(), o.Now.Month(), o.Now.Day()).AddDate(0, 0, 1)
	}
	asOf := at.AddDate(0, 0, -1)
	accs := map[[2]string]*lotAcc{}
	f := o.Filter
	f.Period = Period{End: at}
	f.Depth = 0
	err := j.each(f, func(t *Transaction, p *Posting) {
		if j.TypeOf(p.Account) != TypeAssets {
			return
		}
		key := [2]string{Truncate(p.Account, o.Depth), p.Amount.Commodity}
		h := accs[key]
		if h == nil {
			h = &lotAcc{units: new(big.Rat), basis: new(big.Rat), realized: new(big.Rat)}
			accs[key] = h
		}
		q := p.Amount.Q
		d := dateOf(t, f.Aux)
		valueAt := func(a Amount) *big.Rat {
			x, _ := v.AmountValue(Amount{a.Commodity, new(big.Rat).Abs(a.Q)}, d)
			return x
		}
		switch {
		case q.Sign() > 0:
			paid := new(big.Rat)
			if p.Cost != nil {
				paid = valueAt(*p.Cost)
			} else {
				paid = valueAt(p.Amount)
			}
			h.units.Add(h.units, q)
			h.basis.Add(h.basis, paid)
			h.flows = append(h.flows, cashFlow{d, -f64(paid)})
		case q.Sign() < 0:
			var proceeds *big.Rat
			switch {
			case p.Price != nil:
				proceeds = valueAt(*p.Price)
			case p.Cost != nil && t.Dialect != "beancount":
				proceeds = valueAt(*p.Cost)
			default:
				proceeds = valueAt(p.Amount)
			}
			var removed *big.Rat
			if p.Cost != nil && p.Cost != p.Price && t.Dialect == "beancount" {
				removed = valueAt(*p.Cost)
			} else if h.units.Sign() > 0 {
				share := new(big.Rat).Quo(new(big.Rat).Neg(q), h.units)
				if share.Cmp(big.NewRat(1, 1)) > 0 {
					share = big.NewRat(1, 1)
				}
				removed = new(big.Rat).Mul(h.basis, share)
			} else {
				removed = new(big.Rat).Set(proceeds)
			}
			h.units.Add(h.units, q)
			h.basis.Sub(h.basis, removed)
			if h.units.Sign() <= 0 {
				h.basis.SetInt64(0)
			}
			h.realized.Add(h.realized, new(big.Rat).Sub(proceeds, removed))
			h.flows = append(h.flows, cashFlow{d, f64(proceeds)})
		}
	})
	if err != nil {
		return nil, err
	}
	rep := &HoldingsReport{Date: asOf.Format("2006-01-02"), Commodity: v.Commodity}
	byCom := map[string]*Holding{}
	byAcc := map[string]*Holding{}
	comFlows := map[string][]cashFlow{}
	accFlows := map[string][]cashFlow{}
	allFlows := []cashFlow{}
	total := &Holding{Account: "Total", Priced: true}
	for key, h := range accs {
		acct, com := key[0], key[1]
		if j.Styles.nearZero(com, h.units) && h.realized.Sign() == 0 {
			continue
		}
		x := Holding{Account: acct, Commodity: com, Units: j.Styles.Format(com, h.units), Quantity: f64(h.units),
			Cost: f64(h.basis), Realized: f64(h.realized), Cash: com == v.Commodity}
		rate, pd, ok := v.DB.Rate(com, v.Commodity, asOf)
		if ok {
			x.Priced = true
			x.Price = f64(rate)
			if com != v.Commodity {
				x.PriceDate = pd.Format("2006-01-02")
			}
			x.Value = f64(new(big.Rat).Mul(h.units, rate))
		}
		if x.Cash {
			x.Cost, x.Value = x.Quantity, x.Quantity
		}
		if x.Quantity != 0 {
			x.AvgCost = x.Cost / x.Quantity
		}
		x.Gain = x.Value - x.Cost
		if !x.Priced {
			x.Gain = 0
		}
		if x.Cost != 0 {
			x.GainPct = x.Gain / x.Cost * 100
		}
		fl := append(append([]cashFlow{}, h.flows...), cashFlow{asOf, x.Value})
		if !x.Cash {
			x.XIRR = xirr(fl)
		}
		rep.Holdings = append(rep.Holdings, x)
		for _, agg := range []struct {
			m   map[string]*Holding
			k   string
			fl  map[string][]cashFlow
			mk  func() *Holding
		}{
			{byCom, com, comFlows, func() *Holding { return &Holding{Commodity: com, Priced: true, Cash: x.Cash} }},
			{byAcc, acct, accFlows, func() *Holding { return &Holding{Account: acct, Priced: true} }},
		} {
			a := agg.m[agg.k]
			if a == nil {
				a = agg.mk()
				agg.m[agg.k] = a
			}
			a.Quantity += x.Quantity
			a.Cost += x.Cost
			a.Value += x.Value
			a.Realized += x.Realized
			a.Priced = a.Priced && x.Priced
			if !x.Cash {
				agg.fl[agg.k] = append(agg.fl[agg.k], fl...)
			}
		}
		total.Cost += x.Cost
		total.Value += x.Value
		total.Realized += x.Realized
		if !x.Cash {
			allFlows = append(allFlows, fl...)
		}
	}
	finish := func(x *Holding, fl []cashFlow) {
		x.Gain = x.Value - x.Cost
		if x.Cost != 0 {
			x.GainPct = x.Gain / x.Cost * 100
		}
		if total.Value != 0 {
			x.Weight = x.Value / total.Value * 100
		}
		if len(fl) > 1 {
			x.XIRR = xirr(fl)
		}
	}
	for i := range rep.Holdings {
		if total.Value != 0 {
			rep.Holdings[i].Weight = rep.Holdings[i].Value / total.Value * 100
		}
	}
	for c, x := range byCom {
		x.Units = j.Styles.Format(c, new(big.Rat).SetFloat64(x.Quantity))
		if x.Quantity != 0 {
			x.AvgCost = x.Cost / x.Quantity
			x.Price = x.Value / x.Quantity
		}
		finish(x, comFlows[c])
		rep.ByCommodity = append(rep.ByCommodity, *x)
	}
	for a, x := range byAcc {
		finish(x, accFlows[a])
		rep.ByAccount = append(rep.ByAccount, *x)
	}
	finish(total, allFlows)
	rep.Total = *total
	sort.Slice(rep.Holdings, func(a, b int) bool { return rep.Holdings[a].Value > rep.Holdings[b].Value })
	sort.Slice(rep.ByCommodity, func(a, b int) bool { return rep.ByCommodity[a].Value > rep.ByCommodity[b].Value })
	sort.Slice(rep.ByAccount, func(a, b int) bool { return rep.ByAccount[a].Account < rep.ByAccount[b].Account })
	if rep.Holdings == nil {
		rep.Holdings = []Holding{}
	}
	return rep, nil
}

// xirr is the annual rate, in percent, at which the flows come to nothing
// today: Newton's method from 10%, then bisection when that wanders off. 0
// when there is no answer (all in, nothing out).
func xirr(flows []cashFlow) float64 {
	if len(flows) < 2 {
		return 0
	}
	pos, neg := false, false
	for _, f := range flows {
		if f.amt > 0 {
			pos = true
		}
		if f.amt < 0 {
			neg = true
		}
	}
	if !pos || !neg {
		return 0
	}
	t0 := flows[0].date
	for _, f := range flows {
		if f.date.Before(t0) {
			t0 = f.date
		}
	}
	npv := func(r float64) (float64, float64) {
		v, dv := 0.0, 0.0
		for _, f := range flows {
			y := f.date.Sub(t0).Hours() / 24 / 365.0
			den := math.Pow(1+r, y)
			v += f.amt / den
			dv -= y * f.amt / (den * (1 + r))
		}
		return v, dv
	}
	r := 0.1
	for i := 0; i < 60; i++ {
		v, dv := npv(r)
		if math.Abs(v) < 1e-7 {
			return round2(r * 100)
		}
		if dv == 0 {
			break
		}
		nr := r - v/dv
		if nr <= -0.999 || math.IsNaN(nr) || math.IsInf(nr, 0) {
			break
		}
		if math.Abs(nr-r) < 1e-10 {
			return round2(nr * 100)
		}
		r = nr
	}
	lo, hi := -0.999, 100.0
	vlo, _ := npv(lo)
	vhi, _ := npv(hi)
	if vlo*vhi > 0 {
		return 0
	}
	for i := 0; i < 200; i++ {
		mid := (lo + hi) / 2
		vm, _ := npv(mid)
		if vm*vlo > 0 {
			lo, vlo = mid, vm
		} else {
			hi = mid
		}
	}
	return round2((lo + hi) / 2 * 100)
}

func round2(f float64) float64 { return math.Round(f*100) / 100 }

// ---------------------------------------------------------------------------
// Net worth over time
// ---------------------------------------------------------------------------

// WorthPoint is one day of the net worth chart.
type WorthPoint struct {
	Date        string
	Assets      float64
	Liabilities float64 // shown positive: what is owed
	NetWorth    float64
	Invested    float64 // what the non-cash holdings cost
	Market      float64 // what they are worth
	Gain        float64 // Market − Invested
	Income      float64 // in the column
	Expenses    float64 // in the column
	Savings     float64 // Income − Expenses
	SavingsRate float64 // percent of income
}

// NetWorthReport is a point per column's end.
type NetWorthReport struct {
	Commodity string
	Interval  string
	Points    []WorthPoint
	// The change over the whole span, and per year at that pace.
	Change    float64
	ChangePct float64
}

// NetWorth is assets, liabilities and net worth at the end of each
// interval (monthly when none is given), at the prices of the day, with what
// holdings cost beside what they are worth and the period's income and
// spending: Paisa's dashboard, Fava's Net Worth chart.
func (j *Journal) NetWorth(o ReportOptions) (*NetWorthReport, error) {
	if o.Interval == "" {
		o.Interval = "monthly"
	}
	v := NewValuer(j, "market", o.Commodity)
	cols := j.Columns(o.Period, o.Interval, o.Now)
	rep := &NetWorthReport{Commodity: v.Commodity, Interval: o.Interval}
	type acc struct {
		units, basis *big.Rat
	}
	bal := map[string]Mixed{} // account -> balance
	hold := map[[2]string]*acc{}
	ts := append([]*Transaction{}, j.Transactions...)
	sort.SliceStable(ts, func(a, b int) bool { return dateOf(ts[a], o.Aux).Before(dateOf(ts[b], o.Aux)) })
	m, err := compileAccounts(o.Accounts)
	if err != nil {
		return nil, err
	}
	ti := 0
	for _, c := range cols {
		inc, exp := Mixed{}, Mixed{}
		for ; ti < len(ts) && dateOf(ts[ti], o.Aux).Before(c.End); ti++ {
			t := ts[ti]
			d := dateOf(t, o.Aux)
			for _, p := range t.Postings {
				if o.Real && p.Virtual != "" {
					continue
				}
				typ := j.TypeOf(p.Account)
				if !d.Before(c.Begin) {
					switch typ {
					case TypeIncome:
						if m.match(p.Account) {
							inc.AddAmount(p.Amount)
						}
					case TypeExpenses:
						if m.match(p.Account) {
							exp.AddAmount(p.Amount)
						}
					}
				}
				if typ != TypeAssets && typ != TypeLiabilities {
					continue
				}
				if !m.match(p.Account) {
					continue
				}
				if bal[p.Account] == nil {
					bal[p.Account] = Mixed{}
				}
				bal[p.Account].AddAmount(p.Amount)
				if typ != TypeAssets || p.Amount.Commodity == v.Commodity {
					continue
				}
				k := [2]string{p.Account, p.Amount.Commodity}
				h := hold[k]
				if h == nil {
					h = &acc{new(big.Rat), new(big.Rat)}
					hold[k] = h
				}
				q := p.Amount.Q
				if q.Sign() > 0 {
					src := p.Amount
					if p.Cost != nil {
						src = *p.Cost
					}
					x, _ := v.AmountValue(Amount{src.Commodity, new(big.Rat).Abs(src.Q)}, d)
					h.units.Add(h.units, q)
					h.basis.Add(h.basis, x)
				} else if h.units.Sign() > 0 {
					share := new(big.Rat).Quo(new(big.Rat).Neg(q), h.units)
					if share.Cmp(big.NewRat(1, 1)) > 0 {
						share = big.NewRat(1, 1)
					}
					h.basis.Sub(h.basis, new(big.Rat).Mul(h.basis, share))
					h.units.Add(h.units, q)
				}
			}
		}
		at := endDay(c)
		pt := WorthPoint{Date: at.Format("2006-01-02")}
		for a, b := range bal {
			val := v.Value(b, at)
			if j.TypeOf(a) == TypeAssets {
				pt.Assets += val
			} else {
				pt.Liabilities -= val
			}
		}
		for k, h := range hold {
			if h.units.Sign() <= 0 {
				continue
			}
			pt.Invested += f64(h.basis)
			x, _ := v.AmountValue(Amount{k[1], h.units}, at)
			pt.Market += f64(x)
		}
		pt.NetWorth = pt.Assets - pt.Liabilities
		pt.Gain = pt.Market - pt.Invested
		pt.Income = -v.Value(inc, at)
		pt.Expenses = v.Value(exp, at)
		pt.Savings = pt.Income - pt.Expenses
		if pt.Income > 0 {
			pt.SavingsRate = round2(pt.Savings / pt.Income * 100)
		}
		for _, p := range []*float64{&pt.Assets, &pt.Liabilities, &pt.NetWorth, &pt.Invested, &pt.Market, &pt.Gain, &pt.Income, &pt.Expenses, &pt.Savings} {
			*p = round2(*p)
		}
		rep.Points = append(rep.Points, pt)
	}
	if n := len(rep.Points); n > 1 {
		first, last := rep.Points[0].NetWorth, rep.Points[n-1].NetWorth
		rep.Change = round2(last - first)
		if first != 0 {
			rep.ChangePct = round2((last - first) / math.Abs(first) * 100)
		}
	}
	return rep, nil
}

// ---------------------------------------------------------------------------
// Where the money went: flows, the calendar, payees
// ---------------------------------------------------------------------------

// FlowNode and FlowLink are a Sankey diagram: income on the left, through
// the budget in the middle, to spending and savings on the right.
type FlowNode struct {
	Name  string
	Kind  string // income, hub, expense, savings, deficit
	Value float64
}

type FlowLink struct {
	Source string
	Target string
	Value  float64
}

// FlowReport is the money that came in and where it went over a period:
// Paisa's Cash Flow, at depth (2 by default) accounts.
type FlowReport struct {
	Commodity string
	Period    string
	Income    float64
	Expenses  float64
	Savings   float64
	Nodes     []FlowNode
	Links     []FlowLink
}

// Flow is income → expenses for a period as a Sankey diagram.
func (j *Journal) Flow(o ReportOptions) (*FlowReport, error) {
	depth := o.Depth
	if depth <= 0 {
		depth = 2
	}
	v := NewValuer(j, o.Value, o.Commodity)
	cols := j.Columns(o.Period, "", o.Now)
	at := endDay(cols[0])
	sums := map[string]Mixed{}
	f := o.Filter
	f.Period = Period{Begin: cols[0].Begin, End: cols[0].End}
	f.Depth = 0
	err := j.each(f, func(t *Transaction, p *Posting) {
		typ := j.TypeOf(p.Account)
		if typ != TypeIncome && typ != TypeExpenses {
			return
		}
		a := Truncate(p.Account, depth)
		if sums[a] == nil {
			sums[a] = Mixed{}
		}
		sums[a].AddAmount(v.Posting(p))
	})
	if err != nil {
		return nil, err
	}
	rep := &FlowReport{Commodity: v.Commodity, Period: Period{cols[0].Begin, cols[0].End}.String()}
	const hub = "Budget"
	names := []string{}
	for a := range sums {
		names = append(names, a)
	}
	sort.Strings(names)
	for _, a := range names {
		val := v.Value(sums[a], at)
		switch j.TypeOf(a) {
		case TypeIncome:
			if -val <= 0 {
				continue
			}
			rep.Income += -val
			rep.Nodes = append(rep.Nodes, FlowNode{a, "income", round2(-val)})
			rep.Links = append(rep.Links, FlowLink{a, hub, round2(-val)})
		case TypeExpenses:
			if val <= 0 {
				continue
			}
			rep.Expenses += val
			rep.Nodes = append(rep.Nodes, FlowNode{a, "expense", round2(val)})
			rep.Links = append(rep.Links, FlowLink{hub, a, round2(val)})
		}
	}
	rep.Savings = round2(rep.Income - rep.Expenses)
	rep.Nodes = append(rep.Nodes, FlowNode{hub, "hub", round2(math.Max(rep.Income, rep.Expenses))})
	if rep.Savings > 0 {
		rep.Nodes = append(rep.Nodes, FlowNode{"Savings", "savings", rep.Savings})
		rep.Links = append(rep.Links, FlowLink{hub, "Savings", rep.Savings})
	} else if rep.Savings < 0 {
		rep.Nodes = append(rep.Nodes, FlowNode{"From savings", "deficit", -rep.Savings})
		rep.Links = append(rep.Links, FlowLink{"From savings", hub, -rep.Savings})
	}
	rep.Income, rep.Expenses = round2(rep.Income), round2(rep.Expenses)
	return rep, nil
}

// DayTotal is one day's spending for the calendar.
type DayTotal struct {
	Date  string
	Value float64
	Count int
	Top   string `json:",omitempty"` // the payee that took the most
}

// Daily is what each day of the period spent (expense accounts, or those
// matching the filter), for a calendar heat map: Paisa's Expense calendar.
func (j *Journal) Daily(o ReportOptions) ([]DayTotal, error) {
	v := NewValuer(j, o.Value, o.Commodity)
	cols := j.Columns(o.Period, "", o.Now)
	f := o.Filter
	f.Period = Period{Begin: cols[0].Begin, End: cols[0].End}
	byDay := map[string]*DayTotal{}
	top := map[string]map[string]float64{}
	err := j.each(f, func(t *Transaction, p *Posting) {
		if len(o.Accounts) == 0 && j.TypeOf(p.Account) != TypeExpenses {
			return
		}
		d := dateOf(t, f.Aux)
		k := d.Format("2006-01-02")
		x, _ := v.AmountValue(v.Posting(p), d)
		if byDay[k] == nil {
			byDay[k] = &DayTotal{Date: k}
			top[k] = map[string]float64{}
		}
		byDay[k].Value += f64(x)
		byDay[k].Count++
		top[k][t.Payee] += f64(x)
	})
	if err != nil {
		return nil, err
	}
	out := []DayTotal{}
	for k, d := range byDay {
		best, bv := "", 0.0
		for p, x := range top[k] {
			if x > bv || (x == bv && p < best) {
				best, bv = p, x
			}
		}
		d.Top = best
		d.Value = round2(d.Value)
		out = append(out, *d)
	}
	sort.Slice(out, func(a, b int) bool { return out[a].Date < out[b].Date })
	return out, nil
}

// PayeeTotal is one payee's share of the spending.
type PayeeTotal struct {
	Payee   string
	Value   float64
	Count   int
	Account string // where most of it went
	Last    string
}

// TopPayees is who the money went to over the period, most first.
func (j *Journal) TopPayees(o ReportOptions, limit int) ([]PayeeTotal, error) {
	v := NewValuer(j, o.Value, o.Commodity)
	cols := j.Columns(o.Period, "", o.Now)
	f := o.Filter
	f.Period = Period{Begin: cols[0].Begin, End: cols[0].End}
	by := map[string]*PayeeTotal{}
	accts := map[string]map[string]float64{}
	err := j.each(f, func(t *Transaction, p *Posting) {
		if len(o.Accounts) == 0 && j.TypeOf(p.Account) != TypeExpenses {
			return
		}
		if t.Synthetic {
			return
		}
		d := dateOf(t, f.Aux)
		x, _ := v.AmountValue(v.Posting(p), d)
		pt := by[t.Payee]
		if pt == nil {
			pt = &PayeeTotal{Payee: t.Payee}
			by[t.Payee] = pt
			accts[t.Payee] = map[string]float64{}
		}
		pt.Value += f64(x)
		pt.Count++
		if ds := d.Format("2006-01-02"); ds > pt.Last {
			pt.Last = ds
		}
		accts[t.Payee][p.Account] += f64(x)
	})
	if err != nil {
		return nil, err
	}
	out := []PayeeTotal{}
	for name, p := range by {
		best, bv := "", 0.0
		for a, x := range accts[name] {
			if x > bv || (x == bv && a < best) {
				best, bv = a, x
			}
		}
		p.Account = best
		p.Value = round2(p.Value)
		out = append(out, *p)
	}
	sort.Slice(out, func(a, b int) bool {
		if out[a].Value != out[b].Value {
			return out[a].Value > out[b].Value
		}
		return out[a].Payee < out[b].Payee
	})
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

// ---------------------------------------------------------------------------
// Recurring payments
// ---------------------------------------------------------------------------

// Recurring is a payment that comes round on a schedule: Paisa's Recurring.
type Recurring struct {
	Payee    string
	Account  string // where it goes (or comes from, for income)
	Interval string // weekly, biweekly, monthly, quarterly, yearly
	Amount   float64
	Text     string // Amount, written in the report's commodity
	LastText string // the last one as the journal wrote it
	Monthly  float64 // what it costs a month, for comparing
	Count    int
	First    string
	Last     string
	Next     string
	// due (within a week), overdue (past next by more than a few days),
	// upcoming, or stopped (missed twice).
	Status string
	Income bool
	// Tagged recurring: in the journal rather than guessed.
	Tagged bool
	Dates  []string
}

var recurKinds = []struct {
	name     string
	days     float64
	tol      float64
	perMonth float64
}{
	{"weekly", 7, 1.5, 52.0 / 12},
	{"biweekly", 14, 2, 26.0 / 12},
	{"monthly", 30.44, 5, 1},
	{"quarterly", 91.3, 10, 1.0 / 3},
	{"yearly", 365.25, 15, 1.0 / 12},
}

// FindRecurring guesses the payments that repeat: a payee paid three or more
// times (twice for yearly) at a steady interval, or any transaction tagged
// recurring (its value names the group). Sorted by when the next is due.
func (j *Journal) FindRecurring(o ReportOptions) ([]Recurring, error) {
	v := NewValuer(j, o.Value, o.Commodity)
	now := o.Now
	if now.IsZero() {
		now = time.Now()
	}
	type obs struct {
		d      time.Time
		amt    float64
		text   string
		acct   string
		income bool
	}
	groups := map[string][]obs{}
	tagged := map[string]bool{}
	m, err := compileAccounts(o.Accounts)
	if err != nil {
		return nil, err
	}
	for _, t := range j.Transactions {
		if t.Synthetic || (!o.Period.Begin.IsZero() && t.Date.Before(o.Period.Begin)) || (!o.Period.End.IsZero() && !t.Date.Before(o.Period.End)) {
			continue
		}
		key := t.Payee
		if g, ok := t.Tags["recurring"]; ok {
			if g != "" {
				key = g
			}
			tagged[key] = true
		}
		// The side that is not a bank: an expense, else income.
		var best *Posting
		for _, p := range t.Postings {
			typ := j.TypeOf(p.Account)
			if (typ == TypeExpenses || typ == TypeIncome) && m.match(p.Account) {
				if best == nil || new(big.Rat).Abs(p.Amount.Q).Cmp(new(big.Rat).Abs(best.Amount.Q)) > 0 {
					best = p
				}
			}
		}
		if best == nil {
			continue
		}
		x, _ := v.AmountValue(best.Amount, t.Date)
		inc := j.TypeOf(best.Account) == TypeIncome
		val := f64(x)
		text := j.Styles.Format(best.Amount.Commodity, best.Amount.Q)
		if inc {
			val = -val
			text = j.Styles.Format(best.Amount.Commodity, new(big.Rat).Neg(best.Amount.Q))
		}
		groups[key] = append(groups[key], obs{t.Date, val, text, best.Account, inc})
	}
	out := []Recurring{}
	for key, os := range groups {
		sort.Slice(os, func(a, b int) bool { return os[a].d.Before(os[b].d) })
		// One a day at most: two on a day are one payment split.
		dedup := []obs{}
		for _, x := range os {
			if n := len(dedup); n > 0 && dedup[n-1].d.Equal(x.d) {
				dedup[n-1].amt += x.amt
				continue
			}
			dedup = append(dedup, x)
		}
		os = dedup
		if len(os) < 2 {
			continue
		}
		gaps := []float64{}
		for i := 1; i < len(os); i++ {
			gaps = append(gaps, os[i].d.Sub(os[i-1].d).Hours()/24)
		}
		med := median(gaps)
		kind := -1
		for k, rk := range recurKinds {
			if math.Abs(med-rk.days) <= rk.tol {
				kind = k
				break
			}
		}
		if kind < 0 {
			continue
		}
		rk := recurKinds[kind]
		steady := 0
		for _, g := range gaps {
			if math.Abs(g-rk.days) <= rk.tol*1.6 {
				steady++
			}
		}
		need := 3
		if rk.name == "yearly" || rk.name == "quarterly" {
			need = 2
		}
		if !tagged[key] && (len(os) < need || float64(steady) < 0.6*float64(len(gaps))) {
			continue
		}
		amts := []float64{}
		accts := map[string]int{}
		for _, x := range os {
			amts = append(amts, x.amt)
			accts[x.acct]++
		}
		last := os[len(os)-1]
		r := Recurring{Payee: key, Interval: rk.name, Amount: round2(median(amts)), LastText: last.text,
			Count: len(os), First: os[0].d.Format("2006-01-02"), Last: last.d.Format("2006-01-02"),
			Income: last.income, Tagged: tagged[key]}
		r.Text = j.Pretty().Money(v.Commodity, r.Amount)
		r.Monthly = round2(r.Amount * rk.perMonth)
		best := 0
		for a, n := range accts {
			if n > best || (n == best && a < r.Account) {
				r.Account, best = a, n
			}
		}
		var next time.Time
		switch rk.name {
		case "monthly":
			next = last.d.AddDate(0, 1, 0)
		case "quarterly":
			next = last.d.AddDate(0, 3, 0)
		case "yearly":
			next = last.d.AddDate(1, 0, 0)
		default:
			next = last.d.AddDate(0, 0, int(rk.days))
		}
		r.Next = next.Format("2006-01-02")
		today := day(now.Year(), now.Month(), now.Day())
		late := today.Sub(next).Hours() / 24
		switch {
		case late > 2*rk.days:
			r.Status = "stopped"
		case late > rk.tol:
			r.Status = "overdue"
		case late >= -7:
			r.Status = "due"
		default:
			r.Status = "upcoming"
		}
		for _, x := range os {
			r.Dates = append(r.Dates, x.d.Format("2006-01-02"))
		}
		out = append(out, r)
	}
	sort.Slice(out, func(a, b int) bool {
		if out[a].Next != out[b].Next {
			return out[a].Next < out[b].Next
		}
		return out[a].Payee < out[b].Payee
	})
	return out, nil
}

func median(xs []float64) float64 {
	if len(xs) == 0 {
		return 0
	}
	s := append([]float64{}, xs...)
	sort.Float64s(s)
	n := len(s)
	if n%2 == 1 {
		return s[n/2]
	}
	return (s[n/2-1] + s[n/2]) / 2
}

// ---------------------------------------------------------------------------
// Statistics, commodities, events
// ---------------------------------------------------------------------------

// Stats is hledger's stats and ledger's stats: what the journal holds.
type Stats struct {
	Files          []string
	First          string
	Last           string
	Days           int
	Transactions   int
	PerDay         float64
	Last30         int // transactions in the last 30 days
	Postings       int
	Accounts       int
	AccountsByType map[string]int
	Payees         int
	Commodities    []string
	Prices         int
	Directives     map[string]int
	Uncleared      int
	Pending        int
	Errors         int
	Warnings       int
	Dialect        string
}

// Statistics counts what the journal holds.
func (j *Journal) Statistics(now time.Time) Stats {
	s := Stats{AccountsByType: map[string]int{}, Directives: map[string]int{}, Dialect: j.Dialect, Prices: len(j.Prices)}
	files := map[string]bool{}
	accts := map[string]bool{}
	payees := map[string]bool{}
	coms := map[string]bool{}
	first, last := j.span()
	cut := now.AddDate(0, 0, -30)
	for _, t := range j.Transactions {
		files[t.File] = true
		payees[t.Payee] = true
		s.Transactions++
		if t.Date.After(cut) && !t.Date.After(now) {
			s.Last30++
		}
		st := t.Status
		for _, p := range t.Postings {
			s.Postings++
			accts[p.Account] = true
			coms[p.Amount.Commodity] = true
			ps := p.Status
			if ps == "" {
				ps = st
			}
			switch ps {
			case "":
				s.Uncleared++
			case "!":
				s.Pending++
			}
		}
	}
	for a := range accts {
		t := j.TypeOf(a)
		if t == "" {
			t = "Other"
		}
		s.AccountsByType[t]++
	}
	for _, d := range j.Directives {
		s.Directives[d.Kind]++
	}
	for f := range files {
		s.Files = append(s.Files, f)
	}
	sort.Strings(s.Files)
	for c := range coms {
		if c != "" {
			s.Commodities = append(s.Commodities, c)
		}
	}
	sort.Strings(s.Commodities)
	s.Accounts, s.Payees = len(accts), len(payees)
	if !first.IsZero() {
		s.First, s.Last = first.Format("2006-01-02"), last.Format("2006-01-02")
		s.Days = int(last.Sub(first).Hours()/24) + 1
		s.PerDay = round2(float64(s.Transactions) / float64(s.Days))
	}
	for _, p := range j.Problems {
		if p.Severity == "error" {
			s.Errors++
		} else {
			s.Warnings++
		}
	}
	return s
}

// CommodityInfo is one commodity with a price: Fava's Commodities.
type CommodityInfo struct {
	Commodity string
	Quote     string // what it is priced in
	Latest    float64
	Date      string
	Previous  float64 // the price before the latest
	Change    float64 // percent from Previous
	First     float64
	FirstDate string
	ChangeAll float64 // percent from the first price
	Points    []PricePoint
	Held      string `json:",omitempty"` // what the journal holds, as written
}

// CommodityPrices is every priced commodity with its history in the
// report's commodity (or what it was priced in, when that cannot be).
func (j *Journal) CommodityPrices(o ReportOptions) []CommodityInfo {
	v := NewValuer(j, "market", o.Commodity)
	held := Mixed{}
	for _, t := range j.Transactions {
		for _, p := range t.Postings {
			if j.TypeOf(p.Account) == TypeAssets {
				held.AddAmount(p.Amount)
			}
		}
	}
	out := []CommodityInfo{}
	for _, c := range v.DB.Commodities() {
		if c == v.Commodity {
			continue
		}
		quote := v.Commodity
		pts := v.DB.History(c, quote)
		if len(pts) == 0 {
			quote = v.DB.by[c][0].to
			pts = v.DB.History(c, quote)
		}
		if len(pts) == 0 {
			continue
		}
		// One point a day: the last written.
		dedup := []PricePoint{}
		for _, p := range pts {
			if n := len(dedup); n > 0 && dedup[n-1].Date == p.Date {
				dedup[n-1] = p
				continue
			}
			dedup = append(dedup, p)
		}
		pts = dedup
		ci := CommodityInfo{Commodity: c, Quote: quote, Points: pts}
		lastP := pts[len(pts)-1]
		ci.Latest, ci.Date = lastP.Value, lastP.Date
		ci.First, ci.FirstDate = pts[0].Value, pts[0].Date
		if len(pts) > 1 {
			ci.Previous = pts[len(pts)-2].Value
			if ci.Previous != 0 {
				ci.Change = round2((ci.Latest - ci.Previous) / ci.Previous * 100)
			}
			if ci.First != 0 {
				ci.ChangeAll = round2((ci.Latest - ci.First) / ci.First * 100)
			}
		}
		if q := held.Get(c); q.Sign() != 0 {
			ci.Held = j.Styles.Format(c, q)
		}
		out = append(out, ci)
	}
	return out
}

// Event is a beancount event, note or document, or a ledger/hledger
// comment-free directive worth listing.
type Event struct {
	Date    string
	Kind    string // event, note, document, query, custom
	Account string `json:",omitempty"`
	Type    string `json:",omitempty"` // an event's type, a custom's name
	Text    string
	File    string
	Line    int
}

// Events is every dated directive that is not a balance or price: Fava's
// Events, Documents and the notes in an account's journal.
func (j *Journal) Events(kinds ...string) []Event {
	want := map[string]bool{}
	for _, k := range kinds {
		want[k] = true
	}
	out := []Event{}
	for _, d := range j.Directives {
		switch d.Kind {
		case "event", "note", "document", "query", "custom":
		default:
			continue
		}
		if len(want) > 0 && !want[d.Kind] {
			continue
		}
		e := Event{Date: d.Date.Format("2006-01-02"), Kind: d.Kind, Account: d.Account, File: d.File, Line: d.Line}
		args := d.Args
		if (d.Kind == "event" || d.Kind == "custom" || d.Kind == "query") && len(args) > 0 {
			e.Type, args = args[0], args[1:]
		}
		e.Text = strings.Join(args, " ")
		out = append(out, e)
	}
	sort.SliceStable(out, func(a, b int) bool { return out[a].Date > out[b].Date })
	return out
}
