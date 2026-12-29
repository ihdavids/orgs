package ledger

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"
)

// ---------------------------------------------------------------------------
// Forecast: the cash accounts' balances ahead, from ~ periodic entries and
// the payments that come round on a schedule, with what-if scenarios
// ---------------------------------------------------------------------------

// ForecastLow is a balance to stay above: for the cash accounts a pattern
// matches, or every one when Account is "".
type ForecastLow struct {
	Account string
	Amount  float64
}

// ForecastAdjust is one what-if change to the projection.
//
//   - scale: what is projected for accounts matching Account changes by
//     Percent (-10 is a tenth less) from From (until Until).
//   - monthly: Amount posted to Account every month from From (until Until),
//     the other side in Cash: $800 to Expenses:Daycare is $800 out a month; a
//     negative amount takes one away.
//   - once: Amount posted to Account on From.
//   - stop: a projected payment no longer comes from From on: the payee
//     Payee, or anything for an account matching Account.
type ForecastAdjust struct {
	Kind    string
	Account string    `json:",omitempty"`
	Payee   string    `json:",omitempty"`
	Percent float64   `json:",omitempty"`
	Amount  float64   `json:",omitempty"`
	Cash    string    `json:",omitempty"` // monthly, once: the cash account ("" = the biggest)
	From    time.Time `json:",omitempty"`
	Until   time.Time `json:",omitempty"` // exclusive, zero is open
	Text    string    `json:",omitempty"` // as written, for a heading
}

// ForecastOptions is what a forecast takes besides the journal.
type ForecastOptions struct {
	Now time.Time
	// The last day projected; zero is a year after Now.
	Until     time.Time
	Value     string // units, cost, market: how today's balances are valued
	Commodity string // "" = the journal's main one
	// Patterns picking the cash accounts; none: the banks, wallets and
	// savings (IsCash) and the credit cards.
	Cash []string
	// Balances to stay above.
	Low []ForecastLow
	// The what-if: with any, the result has a scenario path beside the
	// baseline.
	Scenario     []ForecastAdjust
	ScenarioName string
	// Goals to see reached on the projected path (GoalsTable's).
	Goals []Goal
	// Leave out the recurring payments guessed from history: only the ~
	// entries (and the scenario).
	NoRecurring bool
	// Leave out typical spending: what an expense (or income) account
	// that nothing else projects came to in an average month.
	NoTypical bool
	// The complete months before now typical spending averages over
	// (default 6); an account needs spending in 3 of them (half, for
	// another number of months).
	TypicalMonths int
	// Leave out card payoffs: a card paid from a bank account in 3 of the
	// last 6 months is paid off in full each month on its usual day.
	NoPayoffs bool
}

// ForecastTypical is an account's average month, projected on the 15th.
type ForecastTypical struct {
	Account     string
	Cash        string  // where it was paid from (or into)
	Monthly     float64 // the change in Cash a month: negative is spending
	MonthlyText string
	Months      int // of the months averaged, how many had any
}

// ForecastTxn is one projected payment.
type ForecastTxn struct {
	Date    string
	Payee   string
	Source  string  // periodic, recurring, typical, scenario, payoff
	Account string  // what it is for (the other side)
	Cash    string  // the account the money moves in
	Amount  float64 // the change in Cash
	Text    string
	File    string `json:",omitempty"`
	Line    int    `json:",omitempty"`

	date     time.Time
	transfer bool // between two cash accounts: not in or out
	worth    bool // changes net worth: the other side is income, an expense or equity
	asset    bool // the other side is an asset or liability (a goal's account, say)
}

// ForecastAccount is a cash account the forecast follows.
type ForecastAccount struct {
	Account   string
	Type      string // Assets or Liabilities
	Start     float64
	StartText string
}

// ForecastPoint is an account's balance at the end of a day.
type ForecastPoint struct {
	Date    string
	Balance float64
}

// ForecastBalance is one cash account's projected path: today, then each
// day it changes.
type ForecastBalance struct {
	Account string
	Points  []ForecastPoint
	Low     float64
	LowText string
	LowDate string
	End     float64
	EndText string
}

// ForecastMonth is one month ahead.
type ForecastMonth struct {
	Key, Label   string
	Inflow       float64
	Outflow      float64 // shown positive
	Net          float64
	InflowText   string
	OutflowText  string
	NetText      string
	Ends         []float64 // each cash account's balance at the month's end, in Forecast.Accounts' order
	EndTexts     []string
	NetWorth     float64
	NetWorthText string
}

// ForecastAlert is a balance going where it should not.
type ForecastAlert struct {
	Kind          string // overdraft (an asset below zero) or low (below its threshold)
	Date          string
	Account       string
	Balance       float64
	BalanceText   string
	Threshold     float64
	ThresholdText string
	// A liability's low: owing more than Threshold.
	Owes bool `json:",omitempty"`
	// The payment that takes it there; none when it is there already today.
	Cause *ForecastTxn `json:",omitempty"`
}

// ForecastGoal is when a goal is reached on the projected path.
type ForecastGoal struct {
	Name        string
	Target      float64
	Current     float64
	AtEnd       float64 // projected at the forecast's last day
	TargetText  string
	CurrentText string
	AtEndText   string
	Reached     bool
	Date        string `json:",omitempty"` // the day it is reached
	By          string `json:",omitempty"`
	InTime      bool   // reached, and by By when there is one
	// What it takes a month from today to be reached by By (0 with no By,
	// or reached already).
	Monthly     float64 `json:",omitempty"`
	MonthlyText string  `json:",omitempty"`
}

// ForecastPath is one projection: the baseline or the scenario.
type ForecastPath struct {
	Name     string
	Txns     []ForecastTxn
	Balances []ForecastBalance
	Months   []ForecastMonth
	Alerts   []ForecastAlert
	Goals    []ForecastGoal `json:",omitempty"`
	// What comes in the next 30 days (typical spending left out: it is
	// Forecast.Typical).
	Upcoming []ForecastTxn
}

// Forecast is the cash accounts ahead: hledger's --forecast, Actual
// Budget's and Monarch's cash flow forecasts.
type Forecast struct {
	Commodity    string
	Value        string
	Today        string
	From, Until  string // the first and last day projected
	Accounts     []ForecastAccount
	NetWorth     float64 // today
	NetWorthText string
	Baseline     ForecastPath
	Scenario     *ForecastPath    `json:",omitempty"`
	Adjustments  []ForecastAdjust `json:",omitempty"`
	// The typical months projected, an account each.
	Typical []ForecastTypical
}

// fcCardLike is a liability paid like a bank account: a credit card, an
// overdraft, a line of credit.
func fcCardLike(a string) bool {
	l := strings.ToLower(a)
	for _, w := range []string{"card", "visa", "mastercard", "amex", "credit", "overdraft", "line of credit", ":loc", "discover"} {
		if strings.Contains(l, w) {
			return true
		}
	}
	return false
}

type fcEngine struct {
	j       *Journal
	o       ForecastOptions
	v       *Valuer
	today   time.Time
	end     time.Time // exclusive
	isCash  func(string) bool
	start   map[string]float64
	order   []string
	nw0     float64
	covered []string // accounts a ~ entry projects
	recur   []string // accounts a recurring payment projects
	typical []ForecastTypical
	lows    []struct {
		m   *matcher
		amt float64
		all bool
	}
}

// Forecast projects the cash accounts from tomorrow to Until: the ~
// periodic entries, and the recurring payments (FindRecurring) for accounts
// no ~ entry already projects, then the scenario's changes beside them.
func (j *Journal) Forecast(o ForecastOptions) (*Forecast, error) {
	if o.Now.IsZero() {
		o.Now = time.Now()
	}
	e := &fcEngine{j: j, o: o, v: NewValuer(j, o.Value, o.Commodity)}
	e.today = day(o.Now.Year(), o.Now.Month(), o.Now.Day())
	until := o.Until
	if until.IsZero() {
		until = e.today.AddDate(1, 0, 0)
	}
	until = day(until.Year(), until.Month(), until.Day())
	if !until.After(e.today) {
		return nil, fmt.Errorf("a forecast's end (%s) is after today (%s)", until.Format("2006-01-02"), e.today.Format("2006-01-02"))
	}
	e.end = until.AddDate(0, 0, 1)
	if len(o.Cash) > 0 {
		m, err := compileAccounts(o.Cash)
		if err != nil {
			return nil, err
		}
		e.isCash = func(a string) bool {
			t := j.TypeOf(a)
			return (t == TypeAssets || t == TypeLiabilities) && m.match(a)
		}
	} else {
		e.isCash = func(a string) bool {
			return j.IsCash(a) || (j.TypeOf(a) == TypeLiabilities && fcCardLike(a))
		}
	}
	for _, l := range o.Low {
		m, err := compileAccounts([]string{l.Account})
		if err != nil {
			return nil, err
		}
		e.lows = append(e.lows, struct {
			m   *matcher
			amt float64
			all bool
		}{m, l.Amount, strings.TrimSpace(l.Account) == ""})
	}

	// Today's balances, valued today.
	bal := map[string]Mixed{}
	for _, t := range j.Transactions {
		if !t.Date.Before(e.today.AddDate(0, 0, 1)) {
			continue
		}
		for _, p := range t.Postings {
			if p.Amount.Q == nil {
				continue
			}
			typ := j.TypeOf(p.Account)
			if typ != TypeAssets && typ != TypeLiabilities {
				continue
			}
			if bal[p.Account] == nil {
				bal[p.Account] = Mixed{}
			}
			bal[p.Account].AddAmount(e.v.Posting(p))
		}
	}
	e.start = map[string]float64{}
	for a, m := range bal {
		x := e.v.Value(m, e.today)
		e.nw0 += x
		if e.isCash(a) && !j.roundsToZero(m) {
			e.start[a] = x
		}
	}

	base := e.periodic()
	if !o.NoRecurring {
		rec, err := e.recurring()
		if err != nil {
			return nil, err
		}
		base = append(base, rec...)
	}
	if !o.NoTypical {
		base = append(base, e.typicals()...)
	}
	fcSort(base)

	f := &Forecast{Commodity: e.v.Commodity, Value: e.v.Mode, Today: e.today.Format("2006-01-02"),
		From: e.today.AddDate(0, 0, 1).Format("2006-01-02"), Until: until.Format("2006-01-02"),
		NetWorth: round2(e.nw0), NetWorthText: j.money(e.v.Commodity, e.nw0), Typical: e.typical}
	if f.Typical == nil {
		f.Typical = []ForecastTypical{}
	}
	var scen []ForecastTxn
	if len(o.Scenario) > 0 {
		scen = e.applyScenario(base, o.Scenario)
		f.Adjustments = o.Scenario
	}
	// Card payoffs last, on each path: what is paid depends on what was
	// charged, scenario included.
	if !o.NoPayoffs {
		pays := e.payoffPlans(base)
		base = e.withPayoffs(base, pays)
		if scen != nil {
			scen = e.withPayoffs(scen, pays)
		}
	}
	// Every account that has money or is paid into or out of.
	for _, ts := range [][]ForecastTxn{base, scen} {
		for _, t := range ts {
			if _, ok := e.start[t.Cash]; !ok {
				e.start[t.Cash] = 0
			}
		}
	}
	for a := range e.start {
		e.order = append(e.order, a)
	}
	sort.Strings(e.order)
	for _, a := range e.order {
		f.Accounts = append(f.Accounts, ForecastAccount{Account: a, Type: j.TypeOf(a), Start: round2(e.start[a]), StartText: j.money(e.v.Commodity, e.start[a])})
	}
	f.Baseline = e.path("baseline", base)
	if len(o.Scenario) > 0 {
		name := o.ScenarioName
		if name == "" {
			name = "scenario"
		}
		p := e.path(name, scen)
		f.Scenario = &p
	}
	return f, nil
}

func fcSort(ts []ForecastTxn) {
	sort.SliceStable(ts, func(a, b int) bool { return ts[a].date.Before(ts[b].date) })
}

// fcStep is the k-th date of a schedule from anchor.
func fcStep(anchor time.Time, period string, every, k int) time.Time {
	if every < 1 {
		every = 1
	}
	n := k * every
	switch period {
	case "daily":
		return anchor.AddDate(0, 0, n)
	case "weekly":
		return anchor.AddDate(0, 0, 7*n)
	case "biweekly":
		return anchor.AddDate(0, 0, 14*n)
	case "monthly":
		return anchor.AddDate(0, n, 0)
	case "quarterly":
		return anchor.AddDate(0, 3*n, 0)
	case "yearly":
		return anchor.AddDate(n, 0, 0)
	}
	return anchor.AddDate(0, n, 0)
}

// fcDates is the schedule's days after today and before end (and before
// stop, when it is set).
func (e *fcEngine) fcDates(anchor time.Time, period string, every int, stop time.Time) []time.Time {
	end := e.end
	if !stop.IsZero() && stop.Before(end) {
		end = stop
	}
	out := []time.Time{}
	for k := 0; k < 200000; k++ {
		d := fcStep(anchor, period, every, k)
		if !d.Before(end) {
			break
		}
		if d.After(e.today) {
			out = append(out, d)
		}
	}
	return out
}

// value is an amount in the report's commodity, today.
func (e *fcEngine) value(a Amount) float64 {
	if a.Q == nil {
		return 0
	}
	if a.Commodity == "" || a.Commodity == e.v.Commodity {
		return f64(a.Q)
	}
	x, _ := e.v.AmountValue(a, e.today)
	return f64(x)
}

func (e *fcEngine) txn(d time.Time, payee, source, acct, cash string, amt float64, file string, line int) ForecastTxn {
	typ := e.j.TypeOf(acct)
	t := ForecastTxn{Date: d.Format("2006-01-02"), Payee: payee, Source: source, Account: acct, Cash: cash,
		Amount: round2(amt), File: file, Line: line, date: d}
	t.Text = e.j.money(e.v.Commodity, t.Amount)
	t.transfer = acct != cash && e.isCash(acct)
	t.asset = typ == TypeAssets || typ == TypeLiabilities
	t.worth = !t.asset
	return t
}

// periodic is the ~ entries' payments: one per posting to something that
// is not a cash account, against the entry's cash account.
func (e *fcEngine) periodic() []ForecastTxn {
	out := []ForecastTxn{}
	for _, d := range e.j.Directives {
		if d.Kind != "periodic" || len(d.Args) == 0 {
			continue
		}
		spec, desc := d.Args[0], ""
		if at := strings.Index(spec, "  "); at >= 0 {
			spec, desc = spec[:at], strings.TrimSpace(spec[at:])
		} else if at := strings.Index(spec, "\t"); at >= 0 {
			spec, desc = spec[:at], strings.TrimSpace(spec[at:])
		}
		period, every, from, stop, ok := ParseBudgetPeriod(spec, e.o.Now)
		if !ok {
			continue
		}
		// The postings valued, the elided one balancing the rest.
		type line struct {
			acct string
			x    float64
			ln   int
		}
		lines := []line{}
		sum, elided := 0.0, -1
		for _, p := range d.Postings {
			if p.Virtual == "(" {
				continue
			}
			if p.Elided || p.Amount.Q == nil {
				elided = len(lines)
				lines = append(lines, line{p.Account, 0, p.Line})
				continue
			}
			x := e.value(p.Amount)
			sum += x
			lines = append(lines, line{p.Account, x, p.Line})
		}
		if elided >= 0 {
			lines[elided].x = -sum
		}
		cash, other := []line{}, []line{}
		for _, l := range lines {
			if e.isCash(l.acct) {
				cash = append(cash, l)
			} else {
				other = append(other, l)
			}
		}
		if len(cash) == 0 {
			// A ~ entry against Assets, say: its asset or liability side is
			// the money.
			for i, l := range other {
				if t := e.j.TypeOf(l.acct); t == TypeAssets || t == TypeLiabilities {
					cash = append(cash, l)
					other = append(other[:i:i], other[i+1:]...)
					break
				}
			}
		}
		if len(cash) == 0 {
			continue
		}
		for _, l := range other {
			e.covered = append(e.covered, l.acct)
		}
		anchor := from
		if anchor.IsZero() {
			anchor = startOf(e.today, period)
		}
		name := func(acct string) string {
			if desc != "" {
				return desc
			}
			return acct[strings.LastIndex(acct, ":")+1:]
		}
		for _, dt := range e.fcDates(anchor, period, every, stop) {
			if len(cash) == 1 {
				for _, l := range other {
					out = append(out, e.txn(dt, name(l.acct), "periodic", l.acct, cash[0].acct, -l.x, d.File, l.ln))
				}
				continue
			}
			// Between cash accounts: each moves by its own posting.
			for i, c := range cash {
				against := ""
				if len(other) > 0 {
					against = other[0].acct
				} else {
					against = cash[(i+1)%len(cash)].acct
				}
				out = append(out, e.txn(dt, name(against), "periodic", against, c.acct, c.x, d.File, c.ln))
			}
		}
	}
	return out
}

// fcCovers is whether a ~ entry already projects an account: it, above it
// or under it.
func fcCovers(covered []string, a string) bool {
	for _, c := range covered {
		if c == a || strings.HasPrefix(a, c+":") || strings.HasPrefix(c, a+":") {
			return true
		}
	}
	return false
}

// recurring is the payments that come round, for accounts no ~ entry
// projects, paid from the cash account each payee is usually paid from.
func (e *fcEngine) recurring() ([]ForecastTxn, error) {
	rs, err := e.j.FindRecurring(ReportOptions{Now: e.o.Now, Value: e.o.Value, Commodity: e.v.Commodity})
	if err != nil {
		return nil, err
	}
	out := []ForecastTxn{}
	for _, r := range rs {
		if r.Status == "stopped" || fcCovers(e.covered, r.Account) {
			continue
		}
		e.recur = append(e.recur, r.Account)
		cash := e.paidFrom(r.Payee)
		if cash == "" {
			continue
		}
		next, err := time.Parse("2006-01-02", r.Next)
		if err != nil {
			continue
		}
		amt := -r.Amount
		if r.Income {
			amt = r.Amount
		}
		for _, dt := range e.fcDates(next, r.Interval, 1, time.Time{}) {
			out = append(out, e.txn(dt, r.Payee, "recurring", r.Account, cash, amt, "", 0))
		}
	}
	return out, nil
}

// fcPayoff is a card the books pay off from a bank account.
type fcPayoff struct {
	card, from string
	day        int
	// A fixed transfer between asset accounts (savings): this much each
	// month into card (here the account saved into). 0 pays a card off.
	amount float64
}

// payoffPlans finds the cards (liability cash accounts) paid from an asset
// cash account in at least 3 of the last 6 complete months, with nothing
// already projecting their payments: who pays them, and on which day of
// the month (the middle of the days seen).
func (e *fcEngine) payoffPlans(base []ForecastTxn) []fcPayoff {
	projected := map[string]bool{}
	for _, t := range base {
		if t.transfer {
			projected[t.Cash], projected[t.Account] = true, true
		}
	}
	end := day(e.today.Year(), e.today.Month(), 1)
	begin := end.AddDate(0, -6, 0)
	type seen struct {
		months map[string]bool
		from   map[string]int
		days   []int
		amts   []float64
	}
	cards := map[string]*seen{}
	saves := map[string]*seen{} // "from\x00to" for transfers between assets
	for _, t := range e.j.Transactions {
		if t.Synthetic || t.Date.Before(begin) || !t.Date.Before(end) {
			continue
		}
		var card, from, into string
		var intoAmt float64
		other := false
		for _, p := range t.Postings {
			if p.Amount.Q == nil || !e.isCash(p.Account) {
				other = other || p.Amount.Q != nil && p.Amount.Q.Sign() != 0
				continue
			}
			switch e.j.TypeOf(p.Account) {
			case TypeLiabilities:
				if p.Amount.Q.Sign() > 0 {
					card = p.Account
				}
			case TypeAssets:
				if p.Amount.Q.Sign() < 0 {
					from = p.Account
				} else {
					into, intoAmt = p.Account, e.v.Value(Mixed{p.Amount.Commodity: p.Amount.Q}, t.Date)
				}
			}
		}
		if card == "" && from != "" && into != "" && !other && !projected[into] {
			k := from + "\x00" + into
			c := saves[k]
			if c == nil {
				c = &seen{months: map[string]bool{}, from: map[string]int{}}
				saves[k] = c
			}
			c.months[t.Date.Format("2006-01")] = true
			c.days = append(c.days, t.Date.Day())
			c.amts = append(c.amts, intoAmt)
			continue
		}
		if card == "" || from == "" || projected[card] {
			continue
		}
		c := cards[card]
		if c == nil {
			c = &seen{months: map[string]bool{}, from: map[string]int{}}
			cards[card] = c
		}
		c.months[t.Date.Format("2006-01")] = true
		c.from[from]++
		c.days = append(c.days, t.Date.Day())
	}
	out := []fcPayoff{}
	for card, c := range cards {
		if len(c.months) < 3 {
			continue
		}
		from, n := "", 0
		for a, k := range c.from {
			if k > n || (k == n && a < from) {
				from, n = a, k
			}
		}
		sort.Ints(c.days)
		out = append(out, fcPayoff{card: card, from: from, day: min(c.days[len(c.days)/2], 28)})
	}
	// Savings: the same amount (within 1%) in 3 of the 6 months, the last
	// of them in the last two months (a habit that stopped is not one).
	recent := end.AddDate(0, -2, 0).Format("2006-01")
	for k, c := range saves {
		if len(c.months) < 3 || len(c.amts) == 0 {
			continue
		}
		last := ""
		for m := range c.months {
			last = max(last, m)
		}
		if last < recent {
			continue
		}
		amts := append([]float64{}, c.amts...)
		sort.Float64s(amts)
		mid := amts[len(amts)/2]
		same := 0
		for _, x := range amts {
			if math.Abs(x-mid) <= math.Abs(mid)*0.01 {
				same++
			}
		}
		if same < 3 {
			continue
		}
		from, into, _ := strings.Cut(k, "\x00")
		sort.Ints(c.days)
		out = append(out, fcPayoff{card: into, from: from, day: min(c.days[len(c.days)/2], 28), amount: mid})
	}
	sort.Slice(out, func(a, b int) bool { return out[a].card+out[a].from < out[b].card+out[b].from })
	return out
}

// withPayoffs adds each card's payment to ts: on its day every month, the
// card's whole balance by then, out of the bank account and into the card.
func (e *fcEngine) withPayoffs(ts []ForecastTxn, pays []fcPayoff) []ForecastTxn {
	if len(pays) == 0 {
		return ts
	}
	out := append([]ForecastTxn{}, ts...)
	fcSort(out)
	added := []ForecastTxn{}
	for _, p := range pays {
		bal := e.start[p.card]
		ti := 0
		for m := day(e.today.Year(), e.today.Month(), 1); m.Before(e.end); m = m.AddDate(0, 1, 0) {
			d := day(m.Year(), m.Month(), p.day)
			if !d.After(e.today) || !d.Before(e.end) {
				continue
			}
			if p.amount > 0 {
				// A fixed transfer: no balance to read.
				added = append(added, e.txn(d, "Transfer to "+lastPart(p.card), "transfer", p.card, p.from, -p.amount, "", 0),
					e.txn(d, "Transfer to "+lastPart(p.card), "transfer", p.from, p.card, p.amount, "", 0))
				continue
			}
			for ; ti < len(out) && !out[ti].date.After(d); ti++ {
				if out[ti].Cash == p.card {
					bal += out[ti].Amount
				}
			}
			if round2(bal) >= 0 {
				continue
			}
			amt := -bal
			added = append(added, e.txn(d, "Pay "+lastPart(p.card), "payoff", p.card, p.from, -amt, "", 0),
				e.txn(d, "Pay "+lastPart(p.card), "payoff", p.from, p.card, amt, "", 0))
			bal = 0
		}
	}
	out = append(out, added...)
	fcSort(out)
	return out
}

// typicals is the spending (and income) nothing else projects: for each
// expense or income account no ~ entry or recurring payment covers, its
// average over the last complete months, as one payment on the 15th of
// each month ahead, from the cash account it was mostly paid from. An
// account with spending in fewer than half the months is left out.
func (e *fcEngine) typicals() []ForecastTxn {
	months := e.o.TypicalMonths
	if months <= 0 {
		months = 6
	}
	need := (months + 1) / 2
	end := day(e.today.Year(), e.today.Month(), 1)
	begin := end.AddDate(0, -months, 0)
	type acc struct {
		sum  float64
		seen map[int]bool
		cash map[string]int
		any  map[string]int
	}
	accs := map[string]*acc{}
	for _, t := range e.j.Transactions {
		if t.Synthetic || t.Date.Before(begin) || !t.Date.Before(end) {
			continue
		}
		mi := (t.Date.Year()-begin.Year())*12 + int(t.Date.Month()) - int(begin.Month())
		for _, p := range t.Postings {
			typ := e.j.TypeOf(p.Account)
			if p.Amount.Q == nil || (typ != TypeExpenses && typ != TypeIncome) {
				continue
			}
			if fcCovers(e.covered, p.Account) || fcCovers(e.recur, p.Account) {
				continue
			}
			x, _ := e.v.AmountValue(e.v.Posting(p), t.Date)
			a := accs[p.Account]
			if a == nil {
				a = &acc{seen: map[int]bool{}, cash: map[string]int{}, any: map[string]int{}}
				accs[p.Account] = a
			}
			a.sum += f64(x)
			a.seen[mi] = true
			for _, q := range t.Postings {
				qt := e.j.TypeOf(q.Account)
				if qt != TypeAssets && qt != TypeLiabilities {
					continue
				}
				a.any[q.Account]++
				if e.isCash(q.Account) {
					a.cash[q.Account]++
				}
			}
		}
	}
	pick := func(m map[string]int) string {
		best, n := "", 0
		for a, k := range m {
			if k > n || (k == n && a < best) {
				best, n = a, k
			}
		}
		return best
	}
	names := []string{}
	for a := range accs {
		names = append(names, a)
	}
	sort.Strings(names)
	out := []ForecastTxn{}
	anchor := day(e.today.Year(), e.today.Month(), 15)
	for _, name := range names {
		a := accs[name]
		amt := round2(-a.sum / float64(months))
		if len(a.seen) < need || amt == 0 {
			continue
		}
		cash := pick(a.cash)
		if cash == "" {
			cash = pick(a.any)
		}
		if cash == "" {
			cash = e.mainCash()
		}
		e.typical = append(e.typical, ForecastTypical{Account: name, Cash: cash, Monthly: amt,
			MonthlyText: e.j.money(e.v.Commodity, amt), Months: len(a.seen)})
		leaf := name[strings.LastIndex(name, ":")+1:]
		for _, d := range e.fcDates(anchor, "monthly", 1, time.Time{}) {
			out = append(out, e.txn(d, "Typical "+leaf, "typical", name, cash, amt, "", 0))
		}
	}
	return out
}

// paidFrom is the cash account a payee's transactions use most (any asset
// or liability when none is a cash account).
func (e *fcEngine) paidFrom(payee string) string {
	cash, any := map[string]int{}, map[string]int{}
	for _, t := range e.j.Transactions {
		if t.Payee != payee && t.Tags["recurring"] != payee {
			continue
		}
		for _, p := range t.Postings {
			typ := e.j.TypeOf(p.Account)
			if typ != TypeAssets && typ != TypeLiabilities {
				continue
			}
			any[p.Account]++
			if e.isCash(p.Account) {
				cash[p.Account]++
			}
		}
	}
	pick := func(m map[string]int) string {
		best, n := "", 0
		for a, k := range m {
			if k > n || (k == n && a < best) {
				best, n = a, k
			}
		}
		return best
	}
	if c := pick(cash); c != "" {
		return c
	}
	return pick(any)
}

// mainCash is where a scenario's payments go when none is named: the asset
// cash account that paid the most expenses over the last year (the
// chequing account, not the savings that holds the most), else the one
// with the most in it.
func (e *fcEngine) mainCash() string {
	paid := map[string]int{}
	since := e.today.AddDate(-1, 0, 0)
	for _, t := range e.j.Transactions {
		if t.Synthetic || t.Date.Before(since) || t.Date.After(e.today) {
			continue
		}
		spent := false
		for _, p := range t.Postings {
			spent = spent || e.j.TypeOf(p.Account) == TypeExpenses
		}
		if !spent {
			continue
		}
		for _, p := range t.Postings {
			if e.j.TypeOf(p.Account) == TypeAssets && e.isCash(p.Account) && p.Amount.Q != nil && p.Amount.Q.Sign() < 0 {
				paid[p.Account]++
			}
		}
	}
	if len(paid) > 0 {
		best, n := "", 0
		for a, c := range paid {
			if c > n || (c == n && a < best) {
				best, n = a, c
			}
		}
		return best
	}
	best, n := "", math.Inf(-1)
	for a, x := range e.start {
		if e.j.TypeOf(a) != TypeAssets {
			continue
		}
		if x > n || (x == n && a < best) {
			best, n = a, x
		}
	}
	if best == "" {
		return "Assets:Cash"
	}
	return best
}

func fcIn(d, from, until time.Time) bool {
	return (from.IsZero() || !d.Before(from)) && (until.IsZero() || d.Before(until))
}

// applyScenario is the baseline with the adjustments made: stops, then
// scales, then the added payments.
func (e *fcEngine) applyScenario(base []ForecastTxn, adj []ForecastAdjust) []ForecastTxn {
	out := append([]ForecastTxn{}, base...)
	for _, a := range adj {
		var m *matcher
		if strings.TrimSpace(a.Account) != "" {
			m, _ = compileAccounts([]string{a.Account})
		}
		switch strings.ToLower(a.Kind) {
		case "stop":
			keep := out[:0:0]
			for _, t := range out {
				hit := (a.Payee != "" && strings.EqualFold(t.Payee, a.Payee)) || (m != nil && m.match(t.Account))
				if hit && t.Source != "scenario" && fcIn(t.date, a.From, a.Until) {
					continue
				}
				keep = append(keep, t)
			}
			out = keep
		case "scale":
			if m == nil {
				continue
			}
			for i := range out {
				t := &out[i]
				if t.Source != "scenario" && m.match(t.Account) && fcIn(t.date, a.From, a.Until) {
					t.Amount = round2(t.Amount * (1 + a.Percent/100))
					t.Text = e.j.money(e.v.Commodity, t.Amount)
				}
			}
		case "monthly", "once":
			if a.Account == "" || a.Amount == 0 {
				continue
			}
			from := a.From
			if from.IsZero() {
				from = e.today.AddDate(0, 0, 1)
			}
			cash, amt := a.Cash, -a.Amount
			if e.isCash(a.Account) {
				cash, amt = a.Account, a.Amount
			} else if cash == "" {
				cash = e.mainCash()
			}
			payee := a.Payee
			if payee == "" {
				payee = a.Account[strings.LastIndex(a.Account, ":")+1:]
			}
			dates := []time.Time{from}
			if strings.ToLower(a.Kind) == "monthly" {
				dates = e.fcDates(from, "monthly", 1, a.Until)
			} else if !from.After(e.today) || !from.Before(e.end) {
				dates = nil
			}
			against := a.Account
			if cash == a.Account {
				against = "Equity:What-if"
			}
			for _, d := range dates {
				out = append(out, e.txn(d, payee, "scenario", against, cash, amt, "", 0))
			}
		}
	}
	fcSort(out)
	return out
}

// lowFor is an account's threshold: its own pattern's, else (for an asset
// only) the global one. A liability's is how much it may owe.
func (e *fcEngine) lowFor(a string) (float64, bool) {
	for _, l := range e.lows {
		if !l.all && l.m.match(a) {
			return l.amt, true
		}
	}
	if e.j.TypeOf(a) != TypeAssets {
		return 0, false
	}
	for _, l := range e.lows {
		if l.all {
			return l.amt, true
		}
	}
	return 0, false
}

// path runs the balances forward through the payments.
func (e *fcEngine) path(name string, ts []ForecastTxn) ForecastPath {
	j, com := e.j, e.v.Commodity
	p := ForecastPath{Name: name, Txns: ts}
	if p.Txns == nil {
		p.Txns = []ForecastTxn{}
	}
	idx := map[string]int{}
	bal := make([]float64, len(e.order))
	belowZero := make([]bool, len(e.order))
	belowLow := make([]bool, len(e.order))
	todayText := e.today.Format("2006-01-02")
	for i, a := range e.order {
		idx[a] = i
		bal[i] = e.start[a]
		p.Balances = append(p.Balances, ForecastBalance{Account: a, Points: []ForecastPoint{{todayText, round2(bal[i])}}, Low: round2(bal[i]), LowDate: todayText})
	}
	alert := func(kind string, i int, d string, thr float64, cause *ForecastTxn) {
		al := ForecastAlert{Kind: kind, Date: d, Account: e.order[i], Balance: round2(bal[i]), BalanceText: j.money(com, bal[i]),
			Threshold: thr, ThresholdText: j.money(com, thr), Owes: kind == "low" && j.TypeOf(e.order[i]) == TypeLiabilities}
		if cause != nil {
			c := *cause
			al.Cause = &c
		}
		p.Alerts = append(p.Alerts, al)
	}
	check := func(i int, d string, cause *ForecastTxn) {
		over := j.TypeOf(e.order[i]) == TypeAssets && round2(bal[i]) < 0
		thr, hasLow := e.lowFor(e.order[i])
		low := hasLow && round2(bal[i]) < thr
		if j.TypeOf(e.order[i]) == TypeLiabilities {
			low = hasLow && round2(bal[i]) < -thr
		}
		if over && !belowZero[i] {
			alert("overdraft", i, d, 0, cause)
		} else if low && !belowLow[i] && !over {
			alert("low", i, d, thr, cause)
		}
		belowZero[i], belowLow[i] = over, low
	}
	for i := range e.order {
		check(i, todayText, nil)
	}

	cols := []Column{}
	for m := day(e.today.Year(), e.today.Month(), 1); m.Before(e.end); m = m.AddDate(0, 1, 0) {
		cols = append(cols, columnOf(m, "monthly"))
	}
	nw := e.nw0
	ti := 0
	soon := e.today.AddDate(0, 0, 31)
	for _, c := range cols {
		mo := ForecastMonth{Key: c.Key, Label: c.Label}
		for ; ti < len(ts) && ts[ti].date.Before(c.End); ti++ {
			t := &ts[ti]
			i, ok := idx[t.Cash]
			if !ok {
				continue
			}
			bal[i] += t.Amount
			b := &p.Balances[i]
			if n := len(b.Points); b.Points[n-1].Date == t.Date {
				b.Points[n-1].Balance = round2(bal[i])
			} else {
				b.Points = append(b.Points, ForecastPoint{t.Date, round2(bal[i])})
			}
			if round2(bal[i]) < b.Low {
				b.Low, b.LowDate = round2(bal[i]), t.Date
			}
			check(i, t.Date, t)
			if t.worth {
				nw += t.Amount
			}
			if !t.transfer {
				if t.Amount > 0 {
					mo.Inflow += t.Amount
				} else {
					mo.Outflow -= t.Amount
				}
			}
			if t.date.Before(soon) && t.Source != "typical" {
				p.Upcoming = append(p.Upcoming, *t)
			}
		}
		mo.Inflow, mo.Outflow = round2(mo.Inflow), round2(mo.Outflow)
		mo.Net = round2(mo.Inflow - mo.Outflow)
		mo.InflowText, mo.OutflowText, mo.NetText = j.money(com, mo.Inflow), j.money(com, mo.Outflow), j.money(com, mo.Net)
		for i := range e.order {
			mo.Ends = append(mo.Ends, round2(bal[i]))
			mo.EndTexts = append(mo.EndTexts, j.money(com, bal[i]))
		}
		mo.NetWorth = round2(nw)
		mo.NetWorthText = j.money(com, nw)
		p.Months = append(p.Months, mo)
	}
	for i := range p.Balances {
		b := &p.Balances[i]
		b.End = round2(bal[i])
		b.EndText, b.LowText = j.money(com, b.End), j.money(com, b.Low)
	}
	if p.Alerts == nil {
		p.Alerts = []ForecastAlert{}
	}
	if p.Upcoming == nil {
		p.Upcoming = []ForecastTxn{}
	}
	p.Goals = e.goals(ts)
	return p
}

// goals walks each goal's accounts along the path to the day it is reached.
func (e *fcEngine) goals(ts []ForecastTxn) []ForecastGoal {
	if len(e.o.Goals) == 0 {
		return nil
	}
	gs := e.j.GoalProgress(append([]Goal{}, e.o.Goals...), e.o.Now, e.v.Commodity)
	com := e.v.Commodity
	out := []ForecastGoal{}
	for _, g := range gs {
		fg := ForecastGoal{Name: g.Name, Target: g.Target, Current: g.Current, By: g.By,
			TargetText: e.j.money(com, g.Target), CurrentText: e.j.money(com, g.Current)}
		m, err := compileAccounts(g.Accounts)
		x := g.Current
		if g.Target > 0 && x >= g.Target {
			fg.Reached, fg.Date = true, e.today.Format("2006-01-02")
		}
		if err == nil && len(g.Accounts) > 0 {
			for _, t := range ts {
				d := 0.0
				if m.match(t.Cash) {
					d += t.Amount
				}
				if !t.transfer && t.asset && t.Account != t.Cash && m.match(t.Account) {
					d -= t.Amount
				}
				x += d
				if !fg.Reached && g.Target > 0 && round2(x) >= g.Target {
					fg.Reached, fg.Date = true, t.Date
				}
			}
		}
		fg.AtEnd = round2(x)
		fg.AtEndText = e.j.money(com, fg.AtEnd)
		fg.InTime = fg.Reached
		if g.PerMonth > 0 {
			fg.Monthly = g.PerMonth
			fg.MonthlyText = e.j.money(com, g.PerMonth)
		}
		if fg.Reached && g.By != "" {
			if p, err := ParsePeriod(g.By, e.o.Now); err == nil && !p.Begin.IsZero() {
				fg.InTime = fg.Date <= p.Begin.Format("2006-01-02")
			}
		}
		out = append(out, fg)
	}
	return out
}

// ---------------------------------------------------------------------------
// Scenarios as people write them
// ---------------------------------------------------------------------------

// ParseForecastAdjust reads one what-if line:
//
//	scale Expenses:Food -10% from 2027-01
//	monthly Expenses:Daycare $800 from 2027-01-15 until 2028-09 [cash Assets:Bank]
//	once Expenses:Car $5000 on 2027-03-01
//	stop Netflix from 2027-01        (a payee; "stop account Expenses:Gym" for an account)
// fcWords splits a what-if line into words, a "quoted run" or 'quoted
// run' being one word (in which from, on, until… are only words).
func fcWords(s string) ([]string, []bool) {
	words, quoted := []string{}, []bool{}
	rs := []rune(s)
	for i := 0; i < len(rs); {
		switch {
		case rs[i] == ' ' || rs[i] == '\t':
			i++
		case rs[i] == '"' || rs[i] == '\'':
			q, k := rs[i], i+1
			for k < len(rs) && rs[k] != q {
				k++
			}
			words, quoted = append(words, string(rs[i+1:min(k, len(rs))])), append(quoted, true)
			i = k + 1
		default:
			k := i
			for k < len(rs) && rs[k] != ' ' && rs[k] != '\t' {
				k++
			}
			words, quoted = append(words, string(rs[i:k])), append(quoted, false)
			i = k
		}
	}
	return words, quoted
}

func (j *Journal) ParseForecastAdjust(s string, now time.Time) (ForecastAdjust, error) {
	a := ForecastAdjust{Text: strings.TrimSpace(s)}
	words, quoted := fcWords(s)
	if len(words) < 2 {
		return a, fmt.Errorf("what-if %q: a kind (scale, monthly, once, stop) and what it changes", s)
	}
	a.Kind = strings.ToLower(words[0])
	rest := words[1:]
	// Trailing keywords: from, on, until, to, cash.
	kw := map[string]string{}
	body := []string{}
	isQ := quoted[1:]
	for i := 0; i < len(rest); i++ {
		w := strings.ToLower(rest[i])
		if isQ[i] {
			w = ""
		}
		switch w {
		case "from", "on", "since", "starting", "until", "to", "cash", "in":
			k := w
			switch w {
			case "on", "since", "starting":
				k = "from"
			case "to":
				k = "until"
			case "in":
				k = "cash"
			}
			val := []string{}
		collect:
			for i+1 < len(rest) {
				nx := strings.ToLower(rest[i+1])
				if isQ[i+1] {
					nx = ""
				}
				switch nx {
				case "from", "on", "since", "starting", "until", "to", "cash", "in":
					break collect
				}
				i++
				val = append(val, rest[i])
			}
			kw[k] = strings.Join(val, " ")
		default:
			body = append(body, rest[i])
		}
	}
	readDay := func(x string) (time.Time, error) {
		x = strings.TrimSpace(x)
		for _, layout := range []string{"2006-01-02", "2006/01/02", "2006-01", "2006/01"} {
			if d, err := time.Parse(layout, x); err == nil {
				return d, nil
			}
		}
		p, err := ParsePeriod(x, now)
		if err != nil || p.Begin.IsZero() {
			return time.Time{}, fmt.Errorf("what-if %q: no date in %q", s, x)
		}
		return p.Begin, nil
	}
	var err error
	if x, ok := kw["from"]; ok {
		if a.From, err = readDay(x); err != nil {
			return a, err
		}
	}
	if x, ok := kw["until"]; ok {
		if a.Until, err = readDay(x); err != nil {
			return a, err
		}
	}
	a.Cash = kw["cash"]
	def := MainCommodity(j)
	switch a.Kind {
	case "scale", "change", "grow":
		a.Kind = "scale"
		if len(body) < 2 {
			return a, fmt.Errorf("what-if %q: scale ACCOUNT PERCENT", s)
		}
		// The percent is the last word; the account is everything before
		// it (an account may have spaces).
		a.Account = strings.Join(body[:len(body)-1], " ")
		pc := strings.TrimSuffix(body[len(body)-1], "%")
		if a.Percent, err = strconv.ParseFloat(strings.TrimPrefix(pc, "+"), 64); err != nil {
			return a, fmt.Errorf("what-if %q: %q is not a percent", s, body[len(body)-1])
		}
	case "monthly", "add", "once", "oneoff", "one-off":
		if a.Kind == "add" {
			a.Kind = "monthly"
		} else if a.Kind != "monthly" {
			a.Kind = "once"
		}
		if len(body) < 2 {
			return a, fmt.Errorf("what-if %q: %s ACCOUNT AMOUNT", s, a.Kind)
		}
		// The amount is the shortest tail that reads as one ($800, 800
		// CAD); the account is the words before it.
		var amt Amount
		err = fmt.Errorf("no amount")
		for k := len(body) - 1; k >= 1 && err != nil; k-- {
			if x, e := ParseInput(strings.Join(body[k:], " "), def, j.Styles); e == nil && !strings.Contains(body[k], ":") {
				amt, err, a.Account = x, nil, strings.Join(body[:k], " ")
			}
		}
		if err != nil {
			return a, fmt.Errorf("what-if %q: %s ACCOUNT AMOUNT (no amount at the end)", s, a.Kind)
		}
		a.Amount = f64(amt.Q)
		if amt.Commodity != "" && amt.Commodity != def {
			x, _ := NewValuer(j, "market", def).AmountValue(amt, now)
			a.Amount = f64(x)
		}
		if a.Kind == "once" && a.From.IsZero() {
			return a, fmt.Errorf("what-if %q: once needs a day (on 2027-03-01)", s)
		}
	case "stop", "cancel", "drop":
		a.Kind = "stop"
		if len(body) >= 2 && strings.EqualFold(body[0], "account") {
			a.Account = strings.Join(body[1:], " ")
		} else {
			a.Payee = strings.Join(body, " ")
		}
	default:
		return a, fmt.Errorf("what-if %q: the kind is scale, monthly, once or stop", s)
	}
	return a, nil
}

// ---------------------------------------------------------------------------
// The forecast as org
// ---------------------------------------------------------------------------

// fcShortNames is each account's last part, or more parts where two would
// read the same.
func fcShortNames(accts []string) []string {
	out := make([]string, len(accts))
	for depth := 1; ; depth++ {
		seen := map[string]int{}
		for i, a := range accts {
			parts := strings.Split(a, ":")
			k := len(parts) - depth
			if k < 0 {
				k = 0
			}
			out[i] = strings.Join(parts[k:], ":")
			seen[out[i]]++
		}
		clash := false
		for _, n := range seen {
			if n > 1 {
				clash = true
			}
		}
		if !clash || depth > 8 {
			return out
		}
	}
}

// ForecastOrg is the forecast as org: a month a row (in, out, each cash
// account's balance at the month's end, net worth), the lowest points, the
// alerts, what is due in the next 30 days and the goals. With a scenario
// the tables are the scenario's, and the lowest points compare it with the
// baseline.
func (j *Journal) ForecastOrg(f *Forecast) []string {
	com := f.Commodity
	p := &f.Baseline
	if f.Scenario != nil {
		p = f.Scenario
	}
	accts := []string{}
	for _, a := range f.Accounts {
		accts = append(accts, a.Account)
	}
	short := fcShortNames(accts)
	out := []string{}
	if f.Scenario != nil {
		what := []string{}
		for _, a := range f.Adjustments {
			if a.Text != "" {
				what = append(what, a.Text)
			} else {
				what = append(what, a.Kind+" "+a.Account+a.Payee)
			}
		}
		out = append(out, fmt.Sprintf("What if (%s): %s", p.Name, strings.Join(what, "; ")), "")
	}
	head := append([]string{"Month", "In", "Out"}, short...)
	head = append(head, "Net worth")
	rows := [][]string{head, nil}
	for _, m := range p.Months {
		r := []string{m.Label, blankZero(m.InflowText), blankZero(m.OutflowText)}
		r = append(r, m.EndTexts...)
		r = append(r, m.NetWorthText)
		rows = append(rows, r)
	}
	out = append(out, OrgTable(rows)...)

	out = append(out, "")
	if f.Scenario != nil {
		rows = [][]string{{"Account", "Now", "Lowest", "On", "What if lowest", "On", "End", "What if end"}, nil}
		for i, a := range f.Accounts {
			b, s := f.Baseline.Balances[i], f.Scenario.Balances[i]
			rows = append(rows, []string{short[i], a.StartText, b.LowText, b.LowDate, s.LowText, s.LowDate, b.EndText, s.EndText})
		}
	} else {
		rows = [][]string{{"Account", "Now", "Lowest", "On", "End"}, nil}
		for i, a := range f.Accounts {
			b := p.Balances[i]
			rows = append(rows, []string{short[i], a.StartText, b.LowText, b.LowDate, b.EndText})
		}
	}
	out = append(out, OrgTable(rows)...)

	out = append(out, "", "Alerts:")
	if len(p.Alerts) == 0 {
		out = append(out, "- None before "+f.Until+".")
	}
	for _, a := range p.Alerts {
		what := "below zero"
		if a.Kind == "low" {
			what = "below " + a.ThresholdText
			if a.Owes {
				what = "owes more than " + a.ThresholdText
			}
		}
		line := fmt.Sprintf("- %s %s %s: %s", a.Date, a.Account, what, a.BalanceText)
		if a.Cause != nil {
			line += fmt.Sprintf(" after %s (%s, %s %s)", a.Cause.Payee, a.Cause.Account, a.Cause.Source, a.Cause.Text)
		} else {
			line += " already"
		}
		out = append(out, line)
	}

	out = append(out, "", "Next 30 days:")
	if len(p.Upcoming) == 0 {
		out = append(out, "- Nothing projected.")
	} else {
		rows = [][]string{{"Date", "Payee", "Account", "From", "Amount", "Source"}, nil}
		total := 0.0
		for _, t := range p.Upcoming {
			if t.transfer {
				continue
			}
			total += t.Amount
			rows = append(rows, []string{t.Date, t.Payee, t.Account, t.Cash, t.Text, t.Source})
		}
		rows = append(rows, nil, []string{bold("Net"), "", "", "", bold(j.money(com, total)), ""})
		out = append(out, OrgTable(rows)...)
	}

	if len(f.Typical) > 0 {
		out = append(out, "", "Typical month (averages, on the 15th):")
		rows = [][]string{{"Account", "A month", "From", "Months seen"}, nil}
		total := 0.0
		for _, t := range f.Typical {
			total += t.Monthly
			rows = append(rows, []string{t.Account, t.MonthlyText, t.Cash, strconv.Itoa(t.Months)})
		}
		rows = append(rows, nil, []string{bold("Net"), bold(j.money(com, total)), "", ""})
		out = append(out, OrgTable(rows)...)
	}

	if len(p.Goals) > 0 {
		out = append(out, "")
		rows = [][]string{{"Goal", "Target", "Now", "At " + f.Until, "Reached", "By", "Needs a month", "In time"}, nil}
		for _, g := range p.Goals {
			when := "not by " + f.Until
			if g.Reached {
				when = g.Date
			}
			ok := "no"
			if g.InTime {
				ok = "yes"
			}
			rows = append(rows, []string{g.Name, g.TargetText, g.CurrentText, g.AtEndText, when, g.By, g.MonthlyText, ok})
		}
		out = append(out, OrgTable(rows)...)
	}
	return out
}
