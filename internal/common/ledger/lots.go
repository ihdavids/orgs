package ledger

// Lots: every purchase of a commodity kept as its own lot (when, how many,
// at what cost), sales matched against them by a method - FIFO, LIFO, HIFO,
// average cost (Canada's adjusted cost base) or the lot a sale names - and
// what that comes to for tax: realised gains by tax year, short and long
// term, losses that a repurchase makes a wash sale (a superficial loss in
// Canada), and the dividends and interest the holdings paid with the tax
// withheld from them. Holdings (analysis.go) is the portfolio view, at
// average cost; this is the tax view, lot by lot.
//
// What counts as a lot: a posting to an asset account of a commodity that
// has a cost somewhere in the journal ({} or @), and that is not itself
// money - not the report's commodity, not an operating currency, not a
// commodity anything is priced or costed in, not a currency (EUR, $, £:
// foreign cash is a balance, not an investment). LotOptions.Commodities
// names them instead (a currency held for its gain, say).
//
// What a lot cost: its {} cost, else its @ price, else the market price on
// the day from the price database (marked estimated), else nothing (marked
// unknown). Costs and proceeds are valued in the report's commodity at the
// rate on the day of the purchase and of the sale, which is how the IRS and
// the CRA want a foreign currency holding reported.
//
// What a sale fetched: its @ price, else the cash the transaction moved
// into asset accounts (net of every other asset posting, so a fee taken
// from the cash is counted back), else the market price on the day.
//
// Fees: a posting to an Expenses account matching fee or commission
// (LotOptions.FeeAccounts) in the same transaction. On a sale it is shared
// among the lots sold by what each fetched and reduces the proceeds
// (Proceeds is net of fees, as Form 8949 and Schedule 3 take it); on a
// purchase with no sale beside it, it is added to the lots' cost.
//
// A posting moving a commodity from one account to another (a sale and a
// purchase of the same units in one transaction) moves the lots, dates and
// costs kept: nothing is realised.
//
// The ledger reader keeps no lot on a posting that has both {cost} and
// @price (the @ replaces it), so such a ledger sale is booked by the
// method; a beancount one names its lot either way.

import (
	"fmt"
	"math/big"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// The ways a sale chooses which lots it sells.
const (
	LotFIFO     = "FIFO"     // oldest first
	LotLIFO     = "LIFO"     // newest first
	LotHIFO     = "HIFO"     // the dearest first (least gain)
	LotAverage  = "AVERAGE"  // every unit at the pool's average cost: Canada's ACB
	LotSpecific = "SPECIFIC" // the lot the sale names (FIFO when it names none)
)

// NormLotMethod is a method from any of its names; "" for none.
func NormLotMethod(s string) string {
	switch strings.ToUpper(strings.TrimSpace(s)) {
	case "", "FIFO", "FIRST":
		return LotFIFO
	case "LIFO", "LAST":
		return LotLIFO
	case "HIFO", "HIGHEST", "HIGHEST_COST":
		return LotHIFO
	case "AVERAGE", "AVG", "ACB", "AVERAGE_COST", "AVERAGE-COST", "NONE":
		return LotAverage
	case "SPECIFIC", "SPEC", "SPECID", "STRICT":
		return LotSpecific
	}
	return ""
}

// LotOptions is what Lots and InvestmentIncome take besides the journal.
// Period limits the gains and income reported (lots are walked from the
// start); open lots are as of its end (or the day after Now). Accounts
// limits which asset accounts' lots are kept; Commodity is what to value
// in.
type LotOptions struct {
	ReportOptions
	// The method for every account ("" = FIFO), and per account: account
	// regular expression → method, the first match (longest pattern first)
	// winning.
	Method    string
	MethodFor map[string]string
	// Average cost pools a commodity across every account using AVERAGE,
	// as the CRA's adjusted cost base does, rather than per account.
	PoolAcrossAccounts bool
	// A lot held more than this many days is long term; 0 makes no
	// distinction. NewLotOptions sets 365.
	LongTermDays int
	// The day a tax year starts, MM-DD: "" is 01-01, the UK's is 04-06.
	YearStart string
	// A loss is flagged as a wash sale (superficial loss) when the same
	// commodity was bought this many days before or after: 0 is 30, a
	// negative number flags none.
	WashDays int
	// Only these commodities are lots (none: as the file comment says).
	Commodities []string
	// Account regular expressions for investment income (default
	// dividend|interest|distribution|coupon, among Income accounts), the
	// tax withheld from it (tax|withholding, among Expenses) and trading
	// fees (fee|commission, among Expenses).
	IncomeAccounts      []string
	WithholdingAccounts []string
	FeeAccounts         []string
}

// NewLotOptions is the usual US-style defaults: FIFO, long term after 365
// days, 30 day wash sales, a calendar tax year.
func NewLotOptions(o ReportOptions) LotOptions {
	return LotOptions{ReportOptions: o, Method: LotFIFO, LongTermDays: 365, WashDays: 30}
}

// LotAmt is a number in the report's commodity and the same written the
// way the journal writes money.
type LotAmt struct {
	Value float64
	Text  string
}

// OpenLot is a lot still held.
type OpenLot struct {
	Account   string
	Commodity string
	Units     string // as the journal writes it: 10 VTI
	Quantity  float64
	Acquired  string
	Days      int    // held, to the report's day
	Term      string `json:",omitempty"` // "short" or "long"; "" when there is no distinction
	Label     string `json:",omitempty"`
	// What one unit cost as written (190.00 USD) and in the report's
	// commodity.
	UnitCost  string
	UnitCostR LotAmt
	Cost      LotAmt
	Price     LotAmt // one unit on the day
	PriceDate string `json:",omitempty"`
	Value     LotAmt
	Gain      LotAmt // not yet realised
	GainPct   float64
	Priced    bool
	Estimated bool `json:",omitempty"` // the cost is the market price that day
	Unknown   bool `json:",omitempty"` // nothing said what it cost
	File      string
	Line      int
}

// RealisedGain is one piece of a lot sold: a Form 8949 / Schedule 3 row.
type RealisedGain struct {
	Description string // 5 VTI
	Account     string
	Commodity   string
	Quantity    float64
	Acquired    string // "various" for an average cost pool's units
	Sold        string
	Days        int
	Term        string `json:",omitempty"`
	TaxYear     string
	Method      string
	Label       string `json:",omitempty"`
	Proceeds    LotAmt // net of Fees
	Fees        LotAmt
	Cost        LotAmt
	Gain        LotAmt
	Wash        bool   `json:",omitempty"`
	WashNote    string `json:",omitempty"` // when it was bought again
	Specific    bool   `json:",omitempty"` // the sale named this lot
	Unknown     bool   `json:",omitempty"` // the cost or the proceeds were not known
	File        string // the sale
	Line        int
}

// GainLine is realised gains added up: a tax year's, or one commodity's in
// it.
type GainLine struct {
	TaxYear   string
	Commodity string `json:",omitempty"`
	Proceeds  LotAmt
	Fees      LotAmt
	Cost      LotAmt
	Short     LotAmt
	Long      LotAmt
	Gain      LotAmt
	Losses    LotAmt // the losses alone, as a negative number
	Wash      LotAmt // the wash-sale losses among them
	Count     int
}

// AcbPool is an average cost pool: Canada's adjusted cost base for one
// commodity in one account (or every account, pooled).
type AcbPool struct {
	Account   string // "" when pooled across accounts
	Commodity string
	Units     string
	Quantity  float64
	ACB       LotAmt
	PerUnit   LotAmt
}

// LotReport is the lots held on a day and the gains realised in a period.
type LotReport struct {
	Date        string
	Period      string `json:",omitempty"`
	Commodity   string
	Method      string
	YearStart   string
	Open        []OpenLot
	Pools       []AcbPool `json:",omitempty"`
	Realised    []RealisedGain
	Years       []GainLine // a tax year each
	ByCommodity []GainLine // a tax year and commodity each
	OpenCost    LotAmt
	OpenValue   LotAmt
	Unrealised  LotAmt
	Warnings    []string
}

// ---------------------------------------------------------------------------
// The walk
// ---------------------------------------------------------------------------

type lotOpen struct {
	acct, com string
	date      time.Time
	units     *big.Rat
	unit      *big.Rat // the native cost of one unit
	costCom   string
	unitR     *big.Rat // in the report's commodity; nil when it could not be valued
	label     string
	file      string
	line      int
	origin    *Transaction
	estimated bool
	unknown   bool
}

type lotTaken struct {
	l        *lotOpen // a copy as it was taken; nil for units not held
	units    *big.Rat
	specific bool
}

type lotWant struct {
	unit  *Amount // per unit
	date  *time.Time
	label string
}

type lotBuy struct {
	date time.Time
	t    *Transaction
}

type lotMethodRe struct {
	re *regexp.Regexp
	m  string
}

type lotWalk struct {
	j        *Journal
	o        LotOptions
	rc       string
	db       *PriceDB
	ss       Styles
	acct     *matcher
	tracked  map[string]bool
	method   string
	methods  []lotMethodRe
	feeRe    *matcher
	book     map[string][]*lotOpen
	buys     map[string][]lotBuy
	gains    []RealisedGain
	gainRats []lotGainRats
	warns    []string
	end      time.Time
	ys       lotYearStart
}

type lotGainRats struct {
	proceeds, fees, cost, gain *big.Rat
}

type lotYearStart struct {
	m time.Month
	d int
}

func lotParseYearStart(s string) (lotYearStart, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return lotYearStart{1, 1}, nil
	}
	parts := strings.FieldsFunc(s, func(r rune) bool { return r == '-' || r == '/' || r == '.' })
	if len(parts) != 2 {
		return lotYearStart{}, fmt.Errorf("tax year start %q: write it MM-DD", s)
	}
	m, err1 := strconv.Atoi(parts[0])
	d, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil || m < 1 || m > 12 || d < 1 || d > 31 || day(2001, time.Month(m), d).Month() != time.Month(m) {
		return lotYearStart{}, fmt.Errorf("tax year start %q is not a day", s)
	}
	return lotYearStart{time.Month(m), d}, nil
}

// label is the tax year a day falls in: 2026 for a calendar year, 2026-27
// for one starting 2026-04-06.
func (y lotYearStart) label(d time.Time) string {
	start := d.Year()
	if d.Before(day(start, y.m, y.d)) {
		start--
	}
	if y.m == 1 && y.d == 1 {
		return strconv.Itoa(start)
	}
	return fmt.Sprintf("%d-%02d", start, (start+1)%100)
}

func (y lotYearStart) String() string { return fmt.Sprintf("%02d-%02d", int(y.m), y.d) }

func lotCompile(pats []string, def string) *matcher {
	if len(pats) == 0 {
		pats = []string{def}
	}
	m, err := compileAccounts(pats)
	if err != nil {
		m, _ = compileAccounts([]string{def})
	}
	return m
}

// lotOperating is the commodities that are money rather than holdings: the
// report's, beancount's operating currencies, and whatever anything is
// costed or priced in.
func (j *Journal) lotOperating(rc string) map[string]bool {
	out := map[string]bool{rc: true}
	for _, c := range strings.Split(j.Options["operating_currency"], ",") {
		if c = strings.TrimSpace(c); c != "" {
			out[c] = true
		}
	}
	for _, t := range j.Transactions {
		for _, p := range t.Postings {
			if p.Cost != nil {
				out[p.Cost.Commodity] = true
			}
			if p.Price != nil {
				out[p.Price.Commodity] = true
			}
		}
	}
	return out
}

func (j *Journal) lotTracked(o LotOptions, rc string) map[string]bool {
	out := map[string]bool{}
	if len(o.Commodities) > 0 {
		for _, c := range o.Commodities {
			out[c] = true
		}
		return out
	}
	money := j.lotOperating(rc)
	for _, t := range j.Transactions {
		for _, p := range t.Postings {
			c := p.Amount.Commodity
			if c == "" || money[c] || j.TypeOf(p.Account) != TypeAssets || IsCurrency(c) {
				continue
			}
			if p.Cost != nil || p.lot != nil {
				out[c] = true
			}
		}
	}
	return out
}

func newLotWalk(j *Journal, o LotOptions) (*lotWalk, error) {
	v := NewValuer(j, "market", o.Commodity)
	ys, err := lotParseYearStart(o.YearStart)
	if err != nil {
		return nil, err
	}
	acct, err := compileAccounts(o.Accounts)
	if err != nil {
		return nil, err
	}
	w := &lotWalk{j: j, o: o, rc: v.Commodity, db: v.DB, ss: j.Pretty(), acct: acct,
		book: map[string][]*lotOpen{}, buys: map[string][]lotBuy{}, ys: ys}
	w.method = NormLotMethod(o.Method)
	if w.method == "" {
		return nil, fmt.Errorf("no lot method %q: it is FIFO, LIFO, HIFO, AVERAGE or SPECIFIC", o.Method)
	}
	pats := []string{}
	for p := range o.MethodFor {
		pats = append(pats, p)
	}
	sort.Slice(pats, func(a, b int) bool {
		if len(pats[a]) != len(pats[b]) {
			return len(pats[a]) > len(pats[b])
		}
		return pats[a] < pats[b]
	})
	for _, p := range pats {
		m := NormLotMethod(o.MethodFor[p])
		if m == "" {
			return nil, fmt.Errorf("no lot method %q (for %s)", o.MethodFor[p], p)
		}
		re, err := regexp.Compile("(?i)" + p)
		if err != nil {
			return nil, fmt.Errorf("account pattern %q: %v", p, err)
		}
		w.methods = append(w.methods, lotMethodRe{re, m})
	}
	w.feeRe = lotCompile(o.FeeAccounts, "fee|commission")
	w.tracked = j.lotTracked(o, w.rc)
	w.end = o.Period.End
	if w.end.IsZero() {
		now := o.Now
		if now.IsZero() {
			_, now = j.span()
		}
		w.end = day(now.Year(), now.Month(), now.Day()).AddDate(0, 0, 1)
	}
	return w, nil
}

func (w *lotWalk) methodOf(acct string) string {
	for _, m := range w.methods {
		if m.re.MatchString(acct) {
			return m.m
		}
	}
	return w.method
}

func (w *lotWalk) warn(file string, line int, format string, args ...interface{}) {
	msg := fmt.Sprintf(format, args...)
	if file != "" {
		msg = fmt.Sprintf("%s:%d: %s", filepath.Base(file), line, msg)
	}
	w.warns = append(w.warns, msg)
}

// inv is the postings of a transaction that buy, sell or move lots.
func (w *lotWalk) inv(t *Transaction, filtered bool) []*Posting {
	out := []*Posting{}
	for _, p := range t.Postings {
		if p.Virtual == "(" || p.Amount.Q == nil || p.Amount.Q.Sign() == 0 {
			continue
		}
		if !w.tracked[p.Amount.Commodity] || w.j.TypeOf(p.Account) != TypeAssets {
			continue
		}
		if filtered && !w.acct.match(p.Account) {
			continue
		}
		out = append(out, p)
	}
	return out
}

// toR is an amount in the report's commodity on a day.
func (w *lotWalk) toR(com string, q *big.Rat, at time.Time) (*big.Rat, bool) {
	if com == w.rc {
		return new(big.Rat).Set(q), true
	}
	r, _, ok := w.db.Rate(com, w.rc, at)
	if !ok {
		return nil, false
	}
	return new(big.Rat).Mul(q, r), true
}

func (w *lotWalk) sortedTxns() []*Transaction {
	ts := append([]*Transaction{}, w.j.Transactions...)
	sort.SliceStable(ts, func(a, b int) bool { return ts[a].Date.Before(ts[b].Date) })
	return ts
}

// purchases notes every purchase in the journal, any account, for wash
// sales: the ones before the period and after it count too.
func (w *lotWalk) purchases(ts []*Transaction) {
	for _, t := range ts {
		ps := w.inv(t, false)
		sells, buys := map[string]bool{}, map[string]bool{}
		for _, p := range ps {
			if p.Amount.Q.Sign() < 0 {
				sells[p.Amount.Commodity] = true
			} else {
				buys[p.Amount.Commodity] = true
			}
		}
		for c := range buys {
			if !sells[c] {
				w.buys[c] = append(w.buys[c], lotBuy{t.Date, t})
			}
		}
	}
}

func (w *lotWalk) run() {
	ts := w.sortedTxns()
	w.purchases(ts)
	for _, t := range ts {
		if !t.Date.Before(w.end) {
			break
		}
		w.txn(t)
	}
}

func (w *lotWalk) txn(t *Transaction) {
	ps := w.inv(t, true)
	if len(ps) == 0 {
		return
	}
	d := t.Date
	fees := new(big.Rat)
	for _, p := range t.Postings {
		if w.j.TypeOf(p.Account) != TypeExpenses || !w.feeRe.match(p.Account) || p.Amount.Q == nil {
			continue
		}
		x, ok := w.toR(p.Amount.Commodity, p.Amount.Q, d)
		if !ok {
			w.warn(t.File, p.Line, "the fee %s has no price in %s: left out", w.ss.Format(p.Amount.Commodity, p.Amount.Q), w.rc)
			continue
		}
		fees.Add(fees, x)
	}
	byCom := map[string][2][]*Posting{}
	coms := []string{}
	for _, p := range ps {
		c := p.Amount.Commodity
		sb, ok := byCom[c]
		if !ok {
			coms = append(coms, c)
		}
		if p.Amount.Q.Sign() < 0 {
			sb[0] = append(sb[0], p)
		} else {
			sb[1] = append(sb[1], p)
		}
		byCom[c] = sb
	}
	sells, buys := []*Posting{}, []*Posting{}
	for _, c := range coms {
		sb := byCom[c]
		if len(sb[0]) > 0 && len(sb[1]) > 0 {
			if w.transfer(t, c, sb[0], sb[1]) {
				continue
			}
		}
		sells = append(sells, sb[0]...)
		buys = append(buys, sb[1]...)
	}
	buyFees, sellFees := new(big.Rat), new(big.Rat)
	if len(sells) > 0 {
		sellFees = fees
	} else {
		buyFees = fees
	}
	if len(sells) > 0 {
		w.sell(t, sells, ps, sellFees)
	}
	if len(buys) > 0 {
		w.buy(t, buys, buyFees)
	}
}

func lotKey(acct, com string) string { return acct + "\x00" + com }

func lotSum(ps []*Posting) *big.Rat {
	s := new(big.Rat)
	for _, p := range ps {
		s.Add(s, new(big.Rat).Abs(p.Amount.Q))
	}
	return s
}

// transfer moves lots from the accounts a commodity leaves to those it
// enters, when as many units leave as enter.
func (w *lotWalk) transfer(t *Transaction, com string, out, in []*Posting) bool {
	if lotSum(out).Cmp(lotSum(in)) != 0 {
		w.warn(t.File, t.Line, "%s both leaves and enters accounts, in different amounts: booked as a sale and a purchase", com)
		return false
	}
	moved := []*lotTaken{}
	for _, p := range out {
		for _, tk := range w.take(t, p, new(big.Rat).Neg(p.Amount.Q)) {
			x := tk
			moved = append(moved, &x)
		}
	}
	k := 0
	for _, p := range in {
		need := new(big.Rat).Set(p.Amount.Q)
		for need.Sign() > 0 && k < len(moved) {
			tk := moved[k]
			take := new(big.Rat).Set(tk.units)
			if take.Cmp(need) > 0 {
				take.Set(need)
			}
			var l lotOpen
			if tk.l != nil {
				l = *tk.l
			} else {
				l = lotOpen{com: com, date: t.Date, unit: new(big.Rat), costCom: w.rc, unknown: true, file: t.File, line: p.Line, origin: t}
			}
			l.acct = p.Account
			l.units = new(big.Rat).Set(take)
			w.add(&l)
			tk.units.Sub(tk.units, take)
			need.Sub(need, take)
			if tk.units.Sign() == 0 {
				k++
			}
		}
		w.reaverage(p.Account, com)
	}
	return true
}

// add puts a lot in its account's book, in date order.
func (w *lotWalk) add(l *lotOpen) {
	key := lotKey(l.acct, l.com)
	ls := append(w.book[key], l)
	sort.SliceStable(ls, func(a, b int) bool { return ls[a].date.Before(ls[b].date) })
	w.book[key] = ls
}

func (w *lotWalk) buy(t *Transaction, buys []*Posting, fees *big.Rat) {
	type made struct {
		l    *lotOpen
		cost *big.Rat
	}
	ms := []made{}
	total := new(big.Rat)
	for _, p := range buys {
		q := p.Amount.Q
		l := &lotOpen{acct: p.Account, com: p.Amount.Commodity, date: t.Date, units: new(big.Rat).Set(q),
			file: t.File, line: p.Line, origin: t}
		if p.lot != nil {
			if p.lot.Date != nil {
				l.date = *p.lot.Date
			}
			l.label = p.lot.Label
		}
		switch {
		case p.Cost != nil:
			l.unit = new(big.Rat).Quo(new(big.Rat).Abs(p.Cost.Q), q)
			l.costCom = p.Cost.Commodity
		default:
			r, pd, ok := w.db.Rate(l.com, w.rc, t.Date)
			if ok {
				l.unit, l.costCom, l.estimated = new(big.Rat).Set(r), w.rc, true
				w.warn(t.File, p.Line, "%s has no cost: the market price of %s is used", w.ss.Format(l.com, q), pd.Format("2006-01-02"))
			} else {
				l.unit, l.costCom, l.unknown = new(big.Rat), w.rc, true
				w.warn(t.File, p.Line, "%s has no cost and no price: its cost is unknown", w.ss.Format(l.com, q))
			}
		}
		if !l.unknown {
			if r, ok := w.toR(l.costCom, l.unit, t.Date); ok {
				l.unitR = r
			} else {
				w.warn(t.File, p.Line, "%s has no price in %s on %s: the lot's cost is not valued", l.costCom, w.rc, t.Date.Format("2006-01-02"))
			}
		} else {
			l.unitR = new(big.Rat)
		}
		c := new(big.Rat)
		if l.unitR != nil {
			c.Mul(l.unitR, q)
		}
		total.Add(total, c)
		ms = append(ms, made{l, c})
	}
	if fees.Sign() != 0 {
		for _, m := range ms {
			if m.l.unitR == nil {
				continue
			}
			share := new(big.Rat)
			if total.Sign() != 0 {
				share.Mul(fees, new(big.Rat).Quo(m.cost, total))
			} else {
				share.Quo(fees, big.NewRat(int64(len(ms)), 1))
			}
			per := new(big.Rat).Quo(share, m.l.units)
			m.l.unitR.Add(m.l.unitR, per)
			if m.l.costCom == w.rc {
				m.l.unit.Add(m.l.unit, per)
			}
		}
	}
	for _, m := range ms {
		w.add(m.l)
		w.reaverage(m.l.acct, m.l.com)
	}
}

// reaverage sets every lot in an average cost pool to the pool's average:
// after which a sale's cost is the units times the ACB per unit whichever
// lots it takes.
func (w *lotWalk) reaverage(acct, com string) {
	if w.methodOf(acct) != LotAverage {
		return
	}
	members := []*lotOpen{}
	for key, ls := range w.book {
		a, c := lotSplitKey(key)
		if c != com || w.methodOf(a) != LotAverage {
			continue
		}
		if !w.o.PoolAcrossAccounts && a != acct {
			continue
		}
		members = append(members, ls...)
	}
	units, cost, native := new(big.Rat), new(big.Rat), new(big.Rat)
	costCom := ""
	sameCom := true
	for _, l := range members {
		if l.unitR == nil {
			return
		}
		units.Add(units, l.units)
		cost.Add(cost, new(big.Rat).Mul(l.unitR, l.units))
		native.Add(native, new(big.Rat).Mul(l.unit, l.units))
		if costCom == "" {
			costCom = l.costCom
		} else if costCom != l.costCom {
			sameCom = false
		}
	}
	if units.Sign() == 0 {
		return
	}
	avg := new(big.Rat).Quo(cost, units)
	navg := new(big.Rat).Quo(native, units)
	for _, l := range members {
		l.unitR = new(big.Rat).Set(avg)
		if sameCom {
			l.unit = new(big.Rat).Set(navg)
		}
	}
}

func lotSplitKey(k string) (string, string) {
	at := strings.Index(k, "\x00")
	return k[:at], k[at+1:]
}

// want is the lot a sale names: beancount's {cost, date, "label"}, or a
// ledger {cost} with no @ beside it.
func (w *lotWalk) want(p *Posting) *lotWant {
	q := new(big.Rat).Abs(p.Amount.Q)
	if p.lot != nil {
		x := &lotWant{date: p.lot.Date, label: p.lot.Label}
		if p.lot.Unit != nil {
			u := new(big.Rat).Set(p.lot.Unit.Q)
			if p.lot.Total && q.Sign() != 0 {
				u.Quo(u, q)
			}
			x.unit = &Amount{p.lot.Unit.Commodity, u}
		}
		if x.unit == nil && x.date == nil && x.label == "" {
			return nil
		}
		return x
	}
	if p.LotCost != nil && q.Sign() != 0 {
		return &lotWant{unit: &Amount{p.LotCost.Commodity, new(big.Rat).Quo(new(big.Rat).Abs(p.LotCost.Q), q)}}
	}
	if p.Cost != nil && p.Price == nil && q.Sign() != 0 {
		return &lotWant{unit: &Amount{p.Cost.Commodity, new(big.Rat).Quo(new(big.Rat).Abs(p.Cost.Q), q)}}
	}
	return nil
}

func (w *lotWalk) matches(l *lotOpen, x *lotWant) bool {
	if x.unit != nil {
		if l.costCom != x.unit.Commodity {
			return false
		}
		st := w.j.Styles.style(l.costCom)
		prec := st.Precision
		if prec < 2 {
			prec = 2
		}
		diff := new(big.Rat).Abs(new(big.Rat).Sub(l.unit, x.unit.Q))
		if diff.Cmp(halfUnit(prec)) >= 0 {
			return false
		}
	}
	if x.date != nil && !l.date.Equal(*x.date) {
		return false
	}
	if x.label != "" && l.label != x.label {
		return false
	}
	return true
}

// order is the account's lots in the order a method sells them.
func (w *lotWalk) order(ls []*lotOpen, method string) []*lotOpen {
	out := append([]*lotOpen{}, ls...)
	switch method {
	case LotLIFO:
		sort.SliceStable(out, func(a, b int) bool { return out[a].date.After(out[b].date) })
	case LotHIFO:
		cost := func(l *lotOpen) *big.Rat {
			if l.unitR != nil {
				return l.unitR
			}
			return l.unit
		}
		sort.SliceStable(out, func(a, b int) bool { return cost(out[a]).Cmp(cost(out[b])) > 0 })
	}
	return out
}

// take removes units from a posting's account's lots: the lot it names
// first, then by the account's method.
func (w *lotWalk) take(t *Transaction, p *Posting, need *big.Rat) []lotTaken {
	acct, com := p.Account, p.Amount.Commodity
	key := lotKey(acct, com)
	ls := w.book[key]
	method := w.methodOf(acct)
	out := []lotTaken{}
	need = new(big.Rat).Set(need)
	takeFrom := func(l *lotOpen, specific bool) {
		if need.Sign() == 0 || l.units.Sign() == 0 {
			return
		}
		x := new(big.Rat).Set(need)
		if l.units.Cmp(x) < 0 {
			x.Set(l.units)
		}
		cp := *l
		cp.units = new(big.Rat).Set(x)
		cp.unit = new(big.Rat).Set(l.unit)
		if l.unitR != nil {
			cp.unitR = new(big.Rat).Set(l.unitR)
		}
		out = append(out, lotTaken{l: &cp, units: x, specific: specific})
		l.units.Sub(l.units, x)
		need.Sub(need, x)
	}
	if x := w.want(p); x != nil && method != LotAverage {
		held := new(big.Rat)
		for _, l := range ls {
			if w.matches(l, x) {
				held.Add(held, l.units)
			}
		}
		if held.Cmp(need) < 0 {
			w.warn(t.File, p.Line, "%s names a lot of %s holding %s: the rest is sold %s", acct, com, w.j.Styles.Format(com, held), w.fallback(method))
		}
		for _, l := range ls {
			if w.matches(l, x) {
				takeFrom(l, true)
			}
		}
	} else if method == LotSpecific && w.methodsWarnSpecific(ls) {
		w.warn(t.File, p.Line, "%s's method is SPECIFIC but this sale of %s names no lot: sold FIFO", acct, com)
	}
	for _, l := range w.order(ls, w.fallback(method)) {
		takeFrom(l, false)
	}
	kept := ls[:0]
	for _, l := range ls {
		if l.units.Sign() != 0 {
			kept = append(kept, l)
		}
	}
	w.book[key] = kept
	if need.Sign() > 0 {
		w.warn(t.File, p.Line, "%s sells %s more than it holds: their cost is unknown", acct, w.j.Styles.Format(com, need))
		out = append(out, lotTaken{units: need})
	}
	return out
}

// methodsWarnSpecific is whether a SPECIFIC sale naming nothing is worth a
// warning: not when only one lot could be sold.
func (w *lotWalk) methodsWarnSpecific(ls []*lotOpen) bool { return len(ls) > 1 }

func (w *lotWalk) fallback(m string) string {
	switch m {
	case LotSpecific, LotAverage:
		return LotFIFO
	}
	return m
}

// sell books the sales of a transaction: what each fetched, which lots it
// took, the gain on each piece.
func (w *lotWalk) sell(t *Transaction, sells, inv []*Posting, fees *big.Rat) {
	d := t.Date
	gross := make([]*big.Rat, len(sells))
	priced := make([]bool, len(sells))
	noPrice := []int{}
	for i, p := range sells {
		if p.Price != nil {
			if x, ok := w.toR(p.Price.Commodity, new(big.Rat).Abs(p.Price.Q), d); ok {
				gross[i], priced[i] = x, true
				continue
			}
		}
		noPrice = append(noPrice, i)
	}
	if len(noPrice) > 0 {
		// The cash: every other asset posting's change, plus the fees it
		// paid.
		isInv := map[*Posting]bool{}
		for _, p := range inv {
			isInv[p] = true
		}
		cash := new(big.Rat)
		cashOK := true
		for _, p := range t.Postings {
			if isInv[p] || p.Virtual == "(" || w.j.TypeOf(p.Account) != TypeAssets || p.Amount.Q == nil || w.tracked[p.Amount.Commodity] {
				continue
			}
			x, ok := w.toR(p.Amount.Commodity, p.Amount.Q, d)
			if !ok {
				cashOK = false
				continue
			}
			cash.Add(cash, x)
		}
		cash.Add(cash, fees)
		// Less what the priced ones fetched.
		for i := range sells {
			if priced[i] {
				cash.Sub(cash, gross[i])
			}
		}
		weights := make([]*big.Rat, len(noPrice))
		wsum := new(big.Rat)
		byValue := true
		for k, i := range noPrice {
			p := sells[i]
			r, _, ok := w.db.Rate(p.Amount.Commodity, w.rc, d)
			if !ok {
				byValue = false
				break
			}
			weights[k] = new(big.Rat).Mul(r, new(big.Rat).Neg(p.Amount.Q))
		}
		for k, i := range noPrice {
			if !byValue {
				weights[k] = new(big.Rat).Neg(sells[i].Amount.Q)
			}
			wsum.Add(wsum, weights[k])
		}
		for k, i := range noPrice {
			p := sells[i]
			if cashOK && cash.Sign() > 0 && wsum.Sign() > 0 {
				gross[i] = new(big.Rat).Mul(cash, new(big.Rat).Quo(weights[k], wsum))
				continue
			}
			if r, pd, ok := w.db.Rate(p.Amount.Commodity, w.rc, d); ok {
				gross[i] = new(big.Rat).Mul(r, new(big.Rat).Neg(p.Amount.Q))
				w.warn(t.File, p.Line, "the sale of %s says nothing of what it fetched: the market price of %s is used", w.j.Styles.Format(p.Amount.Commodity, new(big.Rat).Neg(p.Amount.Q)), pd.Format("2006-01-02"))
				continue
			}
			w.warn(t.File, p.Line, "what the sale of %s fetched is unknown", p.Amount.Commodity)
		}
	}
	gsum := new(big.Rat)
	for _, g := range gross {
		if g != nil {
			gsum.Add(gsum, g)
		}
	}
	for i, p := range sells {
		s := new(big.Rat).Neg(p.Amount.Q)
		feeShare := new(big.Rat)
		if fees.Sign() != 0 {
			if gsum.Sign() != 0 && gross[i] != nil {
				feeShare.Mul(fees, new(big.Rat).Quo(gross[i], gsum))
			} else {
				feeShare.Quo(fees, big.NewRat(int64(len(sells)), 1))
			}
		}
		method := w.methodOf(p.Account)
		for _, tk := range w.take(t, p, s) {
			share := new(big.Rat).Quo(tk.units, s)
			g := lotGainRats{proceeds: new(big.Rat), fees: new(big.Rat).Mul(feeShare, share), cost: new(big.Rat)}
			unknown := gross[i] == nil
			if gross[i] != nil {
				g.proceeds.Mul(gross[i], share)
			}
			g.proceeds.Sub(g.proceeds, g.fees)
			r := RealisedGain{Account: p.Account, Commodity: p.Amount.Commodity, Quantity: f64(tk.units),
				Description: w.j.Styles.Format(p.Amount.Commodity, tk.units), Sold: d.Format("2006-01-02"),
				TaxYear: w.ys.label(d), Method: method, Specific: tk.specific, File: t.File, Line: p.Line}
			if tk.l != nil {
				r.Acquired = tk.l.date.Format("2006-01-02")
				r.Days = int(d.Sub(tk.l.date).Hours() / 24)
				r.Label = tk.l.label
				if tk.l.unitR != nil {
					g.cost.Mul(tk.l.unitR, tk.units)
				}
				unknown = unknown || tk.l.unitR == nil || tk.l.unknown
				if method == LotAverage {
					r.Acquired = "various"
				}
			} else {
				unknown = true
			}
			r.Unknown = unknown
			g.gain = new(big.Rat).Sub(g.proceeds, g.cost)
			if w.o.LongTermDays > 0 && tk.l != nil {
				r.Term = "short"
				if r.Days > w.o.LongTermDays {
					r.Term = "long"
				}
			}
			if g.gain.Sign() < 0 {
				w.washCheck(&r, t, tk.l)
			}
			w.gains = append(w.gains, r)
			w.gainRats = append(w.gainRats, g)
		}
	}
}

func (w *lotWalk) washCheck(r *RealisedGain, sale *Transaction, l *lotOpen) {
	days := w.o.WashDays
	if days < 0 {
		return
	}
	if days == 0 {
		days = 30
	}
	best := -1
	var when time.Time
	for _, b := range w.buys[r.Commodity] {
		if b.t == sale || (l != nil && b.t == l.origin) {
			continue
		}
		gap := int(b.date.Sub(sale.Date).Hours() / 24)
		if gap < 0 {
			gap = -gap
		}
		if gap <= days && (best < 0 || gap < best) {
			best, when = gap, b.date
		}
	}
	if best >= 0 {
		r.Wash = true
		rel := "after"
		if when.Before(sale.Date) {
			rel = "before"
		}
		r.WashNote = fmt.Sprintf("bought %s, %d days %s", when.Format("2006-01-02"), best, rel)
	}
}

// ---------------------------------------------------------------------------
// Lots
// ---------------------------------------------------------------------------

func (w *lotWalk) amt(q *big.Rat) LotAmt {
	if q == nil {
		q = new(big.Rat)
	}
	f := f64(q)
	return LotAmt{Value: round2(f), Text: w.ss.Money(w.rc, f)}
}

// Lots walks the journal's purchases and sales lot by lot: the lots held at
// the end of the period, with their market value, and the gains realised in
// it, by tax year and commodity, with wash sales flagged.
func (j *Journal) Lots(o LotOptions) (*LotReport, error) {
	w, err := newLotWalk(j, o)
	if err != nil {
		return nil, err
	}
	w.run()
	asOf := w.end.AddDate(0, 0, -1)
	rep := &LotReport{Date: asOf.Format("2006-01-02"), Period: o.Period.String(), Commodity: w.rc, Method: w.method,
		YearStart: w.ys.String(), Open: []OpenLot{}, Realised: []RealisedGain{}, Years: []GainLine{}, ByCommodity: []GainLine{}}
	openCost, openValue, unreal := new(big.Rat), new(big.Rat), new(big.Rat)
	keys := []string{}
	for k := range w.book {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	pools := map[string]*AcbPool{}
	poolRats := map[string][2]*big.Rat{}
	poolKeys := []string{}
	for _, k := range keys {
		for _, l := range w.book[k] {
			if l.units.Sign() == 0 {
				continue
			}
			x := OpenLot{Account: l.acct, Commodity: l.com, Units: j.Styles.Format(l.com, l.units), Quantity: f64(l.units),
				Acquired: l.date.Format("2006-01-02"), Days: int(asOf.Sub(l.date).Hours() / 24), Label: l.label,
				UnitCost: j.Pretty().Format(l.costCom, l.unit), Estimated: l.estimated, Unknown: l.unknown || l.unitR == nil,
				File: l.file, Line: l.line}
			if w.o.LongTermDays > 0 {
				x.Term = "short"
				if x.Days > w.o.LongTermDays {
					x.Term = "long"
				}
			}
			cost := new(big.Rat)
			if l.unitR != nil {
				x.UnitCostR = w.amt(l.unitR)
				cost.Mul(l.unitR, l.units)
			}
			x.Cost = w.amt(cost)
			openCost.Add(openCost, cost)
			if r, pd, ok := w.db.Rate(l.com, w.rc, asOf); ok {
				x.Priced = true
				x.Price = w.amt(r)
				x.PriceDate = pd.Format("2006-01-02")
				val := new(big.Rat).Mul(r, l.units)
				x.Value = w.amt(val)
				gain := new(big.Rat).Sub(val, cost)
				x.Gain = w.amt(gain)
				if cost.Sign() != 0 {
					x.GainPct = round2(f64(gain) / f64(cost) * 100)
				}
				openValue.Add(openValue, val)
				unreal.Add(unreal, gain)
			}
			rep.Open = append(rep.Open, x)
			if w.methodOf(l.acct) == LotAverage {
				pa := l.acct
				if w.o.PoolAcrossAccounts {
					pa = ""
				}
				pk := lotKey(pa, l.com)
				if pools[pk] == nil {
					pools[pk] = &AcbPool{Account: pa, Commodity: l.com}
					poolRats[pk] = [2]*big.Rat{new(big.Rat), new(big.Rat)}
					poolKeys = append(poolKeys, pk)
				}
				poolRats[pk][0].Add(poolRats[pk][0], l.units)
				poolRats[pk][1].Add(poolRats[pk][1], cost)
			}
		}
	}
	sort.Strings(poolKeys)
	for _, pk := range poolKeys {
		p := pools[pk]
		u, c := poolRats[pk][0], poolRats[pk][1]
		p.Units, p.Quantity, p.ACB = j.Styles.Format(p.Commodity, u), f64(u), w.amt(c)
		if u.Sign() != 0 {
			p.PerUnit = w.amt(new(big.Rat).Quo(c, u))
		}
		rep.Pools = append(rep.Pools, *p)
	}
	rep.OpenCost, rep.OpenValue, rep.Unrealised = w.amt(openCost), w.amt(openValue), w.amt(unreal)

	type agg struct {
		proceeds, fees, cost, short, long, gain, losses, wash *big.Rat
		n                                                     int
	}
	newAgg := func() *agg {
		return &agg{new(big.Rat), new(big.Rat), new(big.Rat), new(big.Rat), new(big.Rat), new(big.Rat), new(big.Rat), new(big.Rat), 0}
	}
	years, coms := map[string]*agg{}, map[[2]string]*agg{}
	for i, r := range w.gains {
		sold, _ := time.Parse("2006-01-02", r.Sold)
		if !o.Period.Contains(sold) {
			continue
		}
		g := w.gainRats[i]
		r.Proceeds, r.Fees, r.Cost, r.Gain = w.amt(g.proceeds), w.amt(g.fees), w.amt(g.cost), w.amt(g.gain)
		rep.Realised = append(rep.Realised, r)
		for _, a := range []*agg{lotAggOf(years, r.TaxYear, newAgg), lotAggOf2(coms, [2]string{r.TaxYear, r.Commodity}, newAgg)} {
			a.proceeds.Add(a.proceeds, g.proceeds)
			a.fees.Add(a.fees, g.fees)
			a.cost.Add(a.cost, g.cost)
			a.gain.Add(a.gain, g.gain)
			if r.Term == "long" {
				a.long.Add(a.long, g.gain)
			} else {
				a.short.Add(a.short, g.gain)
			}
			if g.gain.Sign() < 0 {
				a.losses.Add(a.losses, g.gain)
				if r.Wash {
					a.wash.Add(a.wash, g.gain)
				}
			}
			a.n++
		}
	}
	line := func(y, c string, a *agg) GainLine {
		return GainLine{TaxYear: y, Commodity: c, Proceeds: w.amt(a.proceeds), Fees: w.amt(a.fees), Cost: w.amt(a.cost),
			Short: w.amt(a.short), Long: w.amt(a.long), Gain: w.amt(a.gain), Losses: w.amt(a.losses), Wash: w.amt(a.wash), Count: a.n}
	}
	ys := []string{}
	for y := range years {
		ys = append(ys, y)
	}
	sort.Strings(ys)
	for _, y := range ys {
		rep.Years = append(rep.Years, line(y, "", years[y]))
	}
	cks := [][2]string{}
	for k := range coms {
		cks = append(cks, k)
	}
	sort.Slice(cks, func(a, b int) bool {
		if cks[a][0] != cks[b][0] {
			return cks[a][0] < cks[b][0]
		}
		return cks[a][1] < cks[b][1]
	})
	for _, k := range cks {
		rep.ByCommodity = append(rep.ByCommodity, line(k[0], k[1], coms[k]))
	}
	rep.Warnings = w.warns
	if rep.Warnings == nil {
		rep.Warnings = []string{}
	}
	return rep, nil
}

func lotAggOf[T any](m map[string]*T, k string, mk func() *T) *T {
	if m[k] == nil {
		m[k] = mk()
	}
	return m[k]
}

func lotAggOf2[T any](m map[[2]string]*T, k [2]string, mk func() *T) *T {
	if m[k] == nil {
		m[k] = mk()
	}
	return m[k]
}

// ---------------------------------------------------------------------------
// Investment income
// ---------------------------------------------------------------------------

// IncomeItem is one payment of investment income.
type IncomeItem struct {
	Date     string
	TaxYear  string
	Account  string // the income account: its source
	Payee    string
	Kind     string // dividend, interest, distribution, coupon...
	Amount   LotAmt
	Withheld LotAmt // tax withheld from it
	Net      LotAmt
	File     string
	Line     int
}

// IncomeGroup is investment income added up: by tax year, and by source
// account, payee or kind in it.
type IncomeGroup struct {
	TaxYear  string
	Source   string `json:",omitempty"` // account, payee or kind, by the list it is in
	Count    int
	Amount   LotAmt
	Withheld LotAmt
	Net      LotAmt
	Rate     float64 // withheld as a percent of the amount
}

// IncomeReport is dividends, interest and distributions with the tax
// withheld from them.
type IncomeReport struct {
	Commodity string
	Period    string `json:",omitempty"`
	YearStart string
	Items     []IncomeItem
	Years     []IncomeGroup
	BySource  []IncomeGroup
	ByPayee   []IncomeGroup
	ByKind    []IncomeGroup
	Total     IncomeGroup
	Warnings  []string
}

var lotKindRe = regexp.MustCompile(`(?i)dividend|interest|distribution|coupon|reit|royalt`)

// InvestmentIncome is the income accounts matching LotOptions.IncomeAccounts
// in the period, a row a payment, with the tax withheld in the same
// transaction (Expenses accounts matching WithholdingAccounts) shared among
// its payments by size. The Accounts filter is not used: income accounts
// are chosen by the patterns.
func (j *Journal) InvestmentIncome(o LotOptions) (*IncomeReport, error) {
	ys, err := lotParseYearStart(o.YearStart)
	if err != nil {
		return nil, err
	}
	v := NewValuer(j, "market", o.Commodity)
	rc, ss := v.Commodity, j.Pretty()
	amt := func(q *big.Rat) LotAmt {
		f := f64(q)
		return LotAmt{Value: round2(f), Text: ss.Money(rc, f)}
	}
	inc := lotCompile(o.IncomeAccounts, "dividend|interest|distribution|coupon")
	wh := lotCompile(o.WithholdingAccounts, "tax|withhold")
	rep := &IncomeReport{Commodity: rc, Period: o.Period.String(), YearStart: ys.String(), Items: []IncomeItem{}, Warnings: []string{}}
	ts := append([]*Transaction{}, j.Transactions...)
	sort.SliceStable(ts, func(a, b int) bool { return ts[a].Date.Before(ts[b].Date) })
	type acc struct {
		n                int
		amount, withheld *big.Rat
	}
	groups := [4]map[[2]string]*acc{{}, {}, {}, {}}
	total := &acc{0, new(big.Rat), new(big.Rat)}
	toR := func(a Amount, d time.Time) (*big.Rat, bool) {
		if a.Commodity == rc {
			return new(big.Rat).Set(a.Q), true
		}
		r, _, ok := v.DB.Rate(a.Commodity, rc, d)
		if !ok {
			return nil, false
		}
		return new(big.Rat).Mul(a.Q, r), true
	}
	for _, t := range ts {
		if !o.Period.Contains(t.Date) {
			continue
		}
		type pay struct {
			p   *Posting
			amt *big.Rat
		}
		pays := []pay{}
		sum := new(big.Rat)
		for _, p := range t.Postings {
			if j.TypeOf(p.Account) != TypeIncome || !inc.match(p.Account) || p.Amount.Q == nil || p.Virtual == "(" {
				continue
			}
			x, ok := toR(p.Amount.Neg(), t.Date)
			if !ok {
				rep.Warnings = append(rep.Warnings, fmt.Sprintf("%s:%d: %s has no price in %s: left out", filepath.Base(t.File), p.Line, ss.Format(p.Amount.Commodity, p.Amount.Q), rc))
				continue
			}
			pays = append(pays, pay{p, x})
			sum.Add(sum, x)
		}
		if len(pays) == 0 {
			continue
		}
		withheld := new(big.Rat)
		for _, p := range t.Postings {
			if j.TypeOf(p.Account) != TypeExpenses || !wh.match(p.Account) || p.Amount.Q == nil {
				continue
			}
			if x, ok := toR(p.Amount, t.Date); ok {
				withheld.Add(withheld, x)
			}
		}
		for _, py := range pays {
			share := new(big.Rat)
			if sum.Sign() != 0 {
				share.Mul(withheld, new(big.Rat).Quo(py.amt, sum))
			} else {
				share.Quo(withheld, big.NewRat(int64(len(pays)), 1))
			}
			kind := strings.ToLower(lotKindRe.FindString(py.p.Account))
			if kind == "" {
				kind = strings.ToLower(lotKindRe.FindString(t.Payee + " " + t.Narration))
			}
			if kind == "" {
				kind = "income"
			}
			y := ys.label(t.Date)
			it := IncomeItem{Date: t.Date.Format("2006-01-02"), TaxYear: y, Account: py.p.Account, Payee: t.Payee, Kind: kind,
				Amount: amt(py.amt), Withheld: amt(share), Net: amt(new(big.Rat).Sub(py.amt, share)), File: t.File, Line: py.p.Line}
			rep.Items = append(rep.Items, it)
			for gi, k := range []string{"", py.p.Account, t.Payee, kind} {
				key := [2]string{y, k}
				a := groups[gi][key]
				if a == nil {
					a = &acc{0, new(big.Rat), new(big.Rat)}
					groups[gi][key] = a
				}
				a.n++
				a.amount.Add(a.amount, py.amt)
				a.withheld.Add(a.withheld, share)
			}
			total.n++
			total.amount.Add(total.amount, py.amt)
			total.withheld.Add(total.withheld, share)
		}
	}
	group := func(y, s string, a *acc) IncomeGroup {
		g := IncomeGroup{TaxYear: y, Source: s, Count: a.n, Amount: amt(a.amount), Withheld: amt(a.withheld),
			Net: amt(new(big.Rat).Sub(a.amount, a.withheld))}
		if a.amount.Sign() != 0 {
			g.Rate = round2(f64(a.withheld) / f64(a.amount) * 100)
		}
		return g
	}
	lists := []*[]IncomeGroup{&rep.Years, &rep.BySource, &rep.ByPayee, &rep.ByKind}
	for gi, m := range groups {
		keys := [][2]string{}
		for k := range m {
			keys = append(keys, k)
		}
		sort.Slice(keys, func(a, b int) bool {
			if keys[a][0] != keys[b][0] {
				return keys[a][0] < keys[b][0]
			}
			// largest first within a year
			if c := m[keys[a]].amount.Cmp(m[keys[b]].amount); c != 0 {
				return c > 0
			}
			return keys[a][1] < keys[b][1]
		})
		*lists[gi] = []IncomeGroup{}
		for _, k := range keys {
			*lists[gi] = append(*lists[gi], group(k[0], k[1], m[k]))
		}
	}
	rep.Total = group("", "Total", total)
	return rep, nil
}

// ---------------------------------------------------------------------------
// Several currencies at once
// ---------------------------------------------------------------------------

// CurrencyRow is one account's balance as held and in each currency.
type CurrencyRow struct {
	Account string
	Held    []string // as the journal writes each commodity in it
	Values  []LotAmt // one per currency, in the report's order
	// The commodities in it that could not be valued, per currency
	// ("VTI→EUR").
	Missing []string `json:",omitempty"`
}

// CurrencyRate is how one commodity became one currency.
type CurrencyRate struct {
	From, To string
	Rate     float64
	Date     string // of the price used
	How      string // direct, inverse, via (the price database's own step through another commodity) or "via X"
}

// CurrencyReport is the balance sheet's accounts and net worth in several
// operating currencies side by side.
type CurrencyReport struct {
	Date        string
	Currencies  []string
	Rows        []CurrencyRow
	Assets      CurrencyRow
	Liabilities CurrencyRow
	NetWorth    CurrencyRow
	Rates       []CurrencyRate
	Missing     []string // every conversion no price allowed
}

// CurrencySummary is every asset and liability account's balance at the
// end of the period, and net worth, in each of currencies at once
// (beancount's operating currencies, else the main commodity, when none
// are given): converted at the price database's rate that day, directly, as
// the inverse of the other way's, or through a commodity between. What
// could not be converted is listed, and left out of that currency's total.
func (j *Journal) CurrencySummary(o ReportOptions, currencies []string) (*CurrencyReport, error) {
	if len(currencies) == 0 {
		for _, c := range strings.Split(j.Options["operating_currency"], ",") {
			if c = strings.TrimSpace(c); c != "" {
				currencies = append(currencies, c)
			}
		}
	}
	if len(currencies) == 0 {
		currencies = []string{MainCommodity(j)}
	}
	end := o.Period.End
	if end.IsZero() {
		now := o.Now
		if now.IsZero() {
			_, now = j.span()
		}
		end = day(now.Year(), now.Month(), now.Day()).AddDate(0, 0, 1)
	}
	asOf := end.AddDate(0, 0, -1)
	f := o.Filter
	f.Period = Period{End: end}
	f.Depth = 0
	bal := map[string]Mixed{}
	err := j.each(f, func(t *Transaction, p *Posting) {
		typ := j.TypeOf(p.Account)
		if typ != TypeAssets && typ != TypeLiabilities {
			return
		}
		a := Truncate(p.Account, o.Depth)
		if bal[a] == nil {
			bal[a] = Mixed{}
		}
		bal[a].AddAmount(p.Amount)
	})
	if err != nil {
		return nil, err
	}
	db := j.PriceDB()
	ss := j.Pretty()
	rep := &CurrencyReport{Date: asOf.Format("2006-01-02"), Currencies: currencies, Rows: []CurrencyRow{}, Missing: []string{}, Rates: []CurrencyRate{}}
	missing := map[string]bool{}
	rated := map[[2]string]bool{}
	value := func(m Mixed) ([]*big.Rat, []bool, []string) {
		out := make([]*big.Rat, len(currencies))
		some := make([]bool, len(currencies))
		miss := []string{}
		for i, cur := range currencies {
			out[i] = new(big.Rat)
			for _, c := range m.Commodities() {
				r, pd, how, ok := lotRate(db, c, cur, asOf)
				if !ok {
					k := c + "→" + cur
					miss = append(miss, k)
					if !missing[k] {
						missing[k] = true
						rep.Missing = append(rep.Missing, k)
					}
					continue
				}
				some[i] = true
				out[i].Add(out[i], new(big.Rat).Mul(m[c], r))
				if c != cur && !rated[[2]string{c, cur}] {
					rated[[2]string{c, cur}] = true
					rep.Rates = append(rep.Rates, CurrencyRate{From: c, To: cur, Rate: f64(r), Date: pd.Format("2006-01-02"), How: how})
				}
			}
		}
		return out, some, miss
	}
	row := func(name string, m Mixed) CurrencyRow {
		vs, some, miss := value(m)
		r := CurrencyRow{Account: name, Held: ss.FormatMixed(m), Missing: miss}
		for i, cur := range currencies {
			x := LotAmt{Value: round2(f64(vs[i])), Text: ss.Money(cur, f64(vs[i]))}
			if !some[i] && !m.IsZero() {
				x.Text = "" // nothing in it could be valued in cur
			}
			r.Values = append(r.Values, x)
		}
		return r
	}
	accts := []string{}
	for a := range bal {
		accts = append(accts, a)
	}
	sort.Strings(accts)
	assets, liabs, all := Mixed{}, Mixed{}, Mixed{}
	for _, a := range accts {
		m := bal[a]
		if m.IsZero() || j.roundsToZero(m) {
			continue
		}
		rep.Rows = append(rep.Rows, row(a, m))
		if j.TypeOf(a) == TypeAssets {
			assets.AddMixed(m)
		} else {
			liabs.AddMixed(m)
		}
		all.AddMixed(m)
	}
	rep.Assets = row("Assets", assets)
	rep.Liabilities = row("Liabilities", liabs)
	rep.NetWorth = row("Net worth", all)
	sort.Strings(rep.Missing)
	sort.Slice(rep.Rates, func(a, b int) bool {
		if rep.Rates[a].From != rep.Rates[b].From {
			return rep.Rates[a].From < rep.Rates[b].From
		}
		return rep.Rates[a].To < rep.Rates[b].To
	})
	return rep, nil
}

// lotRate is the price database's rate, or, when it has none, one through
// any commodity it can reach from both sides (CAD in EUR when only USD in
// CAD and EUR in USD are written); and how it was found.
func lotRate(db *PriceDB, from, to string, at time.Time) (*big.Rat, time.Time, string, bool) {
	if r, d, ok := db.Rate(from, to, at); ok {
		how := "via"
		if from == to {
			how = "same"
		} else if _, _, ok := db.direct(from, to, at); ok {
			how = "direct"
		} else if _, _, ok := db.direct(to, from, at); ok {
			how = "inverse"
		}
		return r, d, how, true
	}
	for _, via := range db.Commodities() {
		vias := []string{via}
		for _, p := range db.by[via] {
			vias = append(vias, p.to)
		}
		for _, x := range vias {
			if x == from || x == to {
				continue
			}
			r1, d1, ok1 := db.Rate(from, x, at)
			if !ok1 {
				continue
			}
			r2, d2, ok2 := db.Rate(x, to, at)
			if !ok2 {
				continue
			}
			if d2.Before(d1) {
				d1 = d2
			}
			return new(big.Rat).Mul(r1, r2), d1, "via " + x, true
		}
	}
	return nil, time.Time{}, "", false
}

// ---------------------------------------------------------------------------
// As org
// ---------------------------------------------------------------------------

// LotsOrg is the open lots as a table, oldest first within an account, with
// a total; then the average cost pools, when there are any.
func (j *Journal) LotsOrg(r *LotReport) []string {
	rows := [][]string{{"Account", "Units", "Acquired", "Days", "Term", "Unit cost", "Cost", "Price", "Value", "Gain", "Gain %", "Lot"}, nil}
	for _, x := range r.Open {
		cost := x.Cost.Text
		if x.Unknown {
			cost = "?"
		} else if x.Estimated {
			cost += " ~"
		}
		price, value, gain := "", "", ""
		if x.Priced {
			price, value, gain = x.Price.Text, x.Value.Text, x.Gain.Text
		}
		rows = append(rows, []string{x.Account, x.Units, x.Acquired, strconv.Itoa(x.Days), x.Term, x.UnitCost, cost, price, value, gain, signedPct(x.GainPct), x.Label})
	}
	rows = append(rows, nil, []string{bold("Total"), "", "", "", "", "", bold(r.OpenCost.Text), "", bold(r.OpenValue.Text), bold(r.Unrealised.Text), "", ""})
	labelled := false
	for _, x := range r.Open {
		labelled = labelled || x.Label != ""
	}
	if !labelled {
		// No lot has a name: no column for one.
		for i, row := range rows {
			if row != nil {
				rows[i] = row[:len(row)-1]
			}
		}
	}
	out := OrgTable(rows)
	if len(r.Pools) > 0 {
		pr := [][]string{{"Pool", "Commodity", "Units", "ACB", "ACB per unit"}, nil}
		for _, p := range r.Pools {
			a := p.Account
			if a == "" {
				a = "all accounts"
			}
			pr = append(pr, []string{a, p.Commodity, p.Units, p.ACB.Text, p.PerUnit.Text})
		}
		out = append(out, "")
		out = append(out, OrgTable(pr)...)
	}
	return out
}

// GainsOrg is the realised gains, a block per tax year (a Schedule D /
// Form 8949 style row per lot piece sold - "?" after the commodity when its
// cost or proceeds were unknown, W for a wash sale - then the year's short term, long
// term and total in bold), and a table by commodity after.
func (j *Journal) GainsOrg(r *LotReport) []string {
	if len(r.Realised) == 0 {
		return []string{"No gains realised" + lotPeriodWords(r.Period) + "."}
	}
	rows := [][]string{{"Commodity", "Units", "Acquired", "Sold", "Proceeds", "Cost", "Gain", "Term", "Wash"}}
	byYear := map[string][]RealisedGain{}
	for _, g := range r.Realised {
		byYear[g.TaxYear] = append(byYear[g.TaxYear], g)
	}
	terms := false
	for _, g := range r.Realised {
		if g.Term != "" {
			terms = true
		}
	}
	for _, y := range r.Years {
		rows = append(rows, nil)
		for _, g := range byYear[y.TaxYear] {
			wash := ""
			if g.Wash {
				wash = "W"
			}
			com := g.Commodity
			if g.Unknown {
				com += " ?"
			}
			units := strings.TrimSpace(strings.TrimSuffix(g.Description, quoteCommodity(g.Commodity)))
			rows = append(rows, []string{com, units, g.Acquired, g.Sold, g.Proceeds.Text, g.Cost.Text, g.Gain.Text, g.Term, wash})
		}
		if terms {
			rows = append(rows, []string{bold(y.TaxYear + " short term"), "", "", "", "", "", bold(y.Short.Text), "", ""},
				[]string{bold(y.TaxYear + " long term"), "", "", "", "", "", bold(y.Long.Text), "", ""})
		}
		rows = append(rows, []string{bold(y.TaxYear), "", "", "", bold(y.Proceeds.Text), bold(y.Cost.Text), bold(y.Gain.Text), "", ""})
	}
	out := OrgTable(rows)
	if len(r.ByCommodity) > 1 {
		cr := [][]string{{"Tax year", "Commodity", "Sales", "Proceeds", "Cost", "Short term", "Long term", "Gain"}, nil}
		for _, c := range r.ByCommodity {
			cr = append(cr, []string{c.TaxYear, c.Commodity, strconv.Itoa(c.Count), c.Proceeds.Text, c.Cost.Text, blankZero(c.Short.Text), blankZero(c.Long.Text), c.Gain.Text})
		}
		out = append(out, "")
		out = append(out, OrgTable(cr)...)
	}
	return out
}

func lotPeriodWords(p string) string {
	if p == "" {
		return ""
	}
	return " " + p
}

// InvestmentIncomeOrg is investment income by tax year and source, with the
// tax withheld beside it and each year's total in bold.
func (j *Journal) InvestmentIncomeOrg(r *IncomeReport) []string {
	if len(r.Items) == 0 {
		return []string{"No dividends, interest or distributions" + lotPeriodWords(r.Period) + "."}
	}
	rows := [][]string{{"Tax year", "Source", "Payments", "Income", "Withheld", "Net", "Rate"}}
	bySource := map[string][]IncomeGroup{}
	for _, g := range r.BySource {
		bySource[g.TaxYear] = append(bySource[g.TaxYear], g)
	}
	for _, y := range r.Years {
		rows = append(rows, nil)
		for _, g := range bySource[y.TaxYear] {
			rows = append(rows, []string{y.TaxYear, g.Source, strconv.Itoa(g.Count), g.Amount.Text, blankZero(g.Withheld.Text), g.Net.Text, pct(g.Rate)})
		}
		rows = append(rows, []string{bold(y.TaxYear), "", bold(strconv.Itoa(y.Count)), bold(y.Amount.Text), bold(blankZero(y.Withheld.Text)), bold(y.Net.Text), bold(pct(y.Rate))})
	}
	if len(r.Years) > 1 {
		t := r.Total
		rows = append(rows, nil, []string{bold("Total"), "", bold(strconv.Itoa(t.Count)), bold(t.Amount.Text), bold(blankZero(t.Withheld.Text)), bold(t.Net.Text), bold(pct(t.Rate))})
	}
	return OrgTable(rows)
}

// CurrencySummaryOrg is the accounts and net worth in each currency, a
// column each, and what could not be converted after.
func (j *Journal) CurrencySummaryOrg(r *CurrencyReport) []string {
	head := []string{"Account", "Held"}
	head = append(head, r.Currencies...)
	rows := [][]string{head, nil}
	line := func(x CurrencyRow, strong bool) []string {
		row := []string{x.Account, strings.Join(x.Held, ", ")}
		if strong {
			row[1] = ""
		}
		for _, v := range x.Values {
			row = append(row, v.Text)
		}
		if strong {
			for i := range row {
				row[i] = bold(row[i])
			}
		}
		return row
	}
	for _, x := range r.Rows {
		rows = append(rows, line(x, false))
	}
	rows = append(rows, nil, line(r.Assets, true), line(r.Liabilities, true), line(r.NetWorth, true))
	out := OrgTable(rows)
	if len(r.Missing) > 0 {
		out = append(out, "", "No price for: "+strings.Join(r.Missing, ", ")+" (left out of those totals).")
	}
	return out
}
