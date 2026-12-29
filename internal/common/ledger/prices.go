package ledger

import (
	"math/big"
	"sort"
	"strings"
	"time"
)

// ---------------------------------------------------------------------------
// Account types
// ---------------------------------------------------------------------------

// The five kinds of account the statements are made of.
const (
	TypeAssets      = "Assets"
	TypeLiabilities = "Liabilities"
	TypeEquity      = "Equity"
	TypeIncome      = "Income"
	TypeExpenses    = "Expenses"
)

// TypeOf is the kind of account a name is, from its first part: beancount's
// name_assets... options when set, else the usual English words (Asset,
// Revenue and Expense too, any case). "" for an account that is none of them.
func (j *Journal) TypeOf(acct string) string {
	top := acct
	if at := strings.Index(acct, ":"); at >= 0 {
		top = acct[:at]
	}
	for _, t := range []string{TypeAssets, TypeLiabilities, TypeEquity, TypeIncome, TypeExpenses} {
		if j.Options != nil {
			if n := j.Options["name_"+strings.ToLower(t)]; n != "" && n == top {
				return t
			}
		}
	}
	switch strings.ToLower(top) {
	case "assets", "asset":
		return TypeAssets
	case "liabilities", "liability", "debts", "debt":
		return TypeLiabilities
	case "equity":
		return TypeEquity
	case "income", "revenue", "revenues":
		return TypeIncome
	case "expenses", "expense":
		return TypeExpenses
	}
	return ""
}

// IsCash is an asset that is money at hand: a bank, a wallet, savings - what
// a cash flow statement counts (hledger's cf).
func (j *Journal) IsCash(acct string) bool {
	if j.TypeOf(acct) != TypeAssets {
		return false
	}
	l := strings.ToLower(acct)
	for _, w := range []string{"cash", "bank", "check", "chequ", "saving", "wallet", "current", "paypal", "venmo", "debit", "money"} {
		if strings.Contains(l, w) {
			return true
		}
	}
	return false
}

// ---------------------------------------------------------------------------
// Prices
// ---------------------------------------------------------------------------

type pricePoint struct {
	date time.Time
	to   string
	rate *big.Rat
}

// PriceDB is every price a journal knows - P and price directives, and what
// an @ said - by commodity, in date order.
type PriceDB struct {
	by map[string][]pricePoint
}

// PriceDB reads the journal's prices.
func (j *Journal) PriceDB() *PriceDB {
	db := &PriceDB{by: map[string][]pricePoint{}}
	for _, p := range j.Prices {
		if p.Price.Q == nil || p.Price.Q.Sign() == 0 || p.Commodity == p.Price.Commodity {
			continue
		}
		db.by[p.Commodity] = append(db.by[p.Commodity], pricePoint{p.Date, p.Price.Commodity, p.Price.Q})
	}
	for c := range db.by {
		pts := db.by[c]
		sort.SliceStable(pts, func(a, b int) bool { return pts[a].date.Before(pts[b].date) })
	}
	return db
}

// Commodities is every commodity that has a price.
func (db *PriceDB) Commodities() []string {
	out := []string{}
	for c := range db.by {
		out = append(out, c)
	}
	sort.Strings(out)
	return out
}

// direct is from's latest price in to on or before at; with none before,
// its first one after (a holding bought before anyone wrote its price down
// is still worth something). ok false when from was never priced in to.
func (db *PriceDB) direct(from, to string, at time.Time) (*big.Rat, time.Time, bool) {
	var best *pricePoint
	var first *pricePoint
	for i := range db.by[from] {
		p := &db.by[from][i]
		if p.to != to {
			continue
		}
		if first == nil {
			first = p
		}
		if p.date.After(at) {
			break
		}
		best = p
	}
	if best == nil {
		best = first
	}
	if best == nil {
		return nil, time.Time{}, false
	}
	return best.rate, best.date, true
}

// Rate is what one from is worth in to on a day: a price of from in to, the
// inverse of one of to in from, or through one commodity between (shares in
// USD, USD in CAD). ok false when nothing connects them.
func (db *PriceDB) Rate(from, to string, at time.Time) (*big.Rat, time.Time, bool) {
	if from == to {
		return big.NewRat(1, 1), at, true
	}
	if r, d, ok := db.direct(from, to, at); ok {
		return r, d, true
	}
	if r, d, ok := db.direct(to, from, at); ok {
		return new(big.Rat).Inv(r), d, true
	}
	seen := map[string]bool{}
	for _, p := range db.by[from] {
		via := p.to
		if seen[via] || via == to {
			continue
		}
		seen[via] = true
		r1, d1, ok1 := db.direct(from, via, at)
		if !ok1 {
			continue
		}
		r2, d2, ok2 := db.direct(via, to, at)
		if !ok2 {
			if r, d, ok := db.direct(to, via, at); ok {
				r2, d2, ok2 = new(big.Rat).Inv(r), d, true
			}
		}
		if ok2 {
			if d2.Before(d1) {
				d1 = d2
			}
			return new(big.Rat).Mul(r1, r2), d1, true
		}
	}
	return nil, time.Time{}, false
}

// Convert is an amount in to, when it can be; else the amount as it is.
func (db *PriceDB) Convert(a Amount, to string, at time.Time) (Amount, bool) {
	if a.Commodity == to || to == "" {
		return a, a.Commodity == to
	}
	r, _, ok := db.Rate(a.Commodity, to, at)
	if !ok {
		return a, false
	}
	return Amount{to, new(big.Rat).Mul(a.Q, r)}, true
}

// ConvertMixed is a sum valued in to on a day; what has no price stays in
// its own commodity.
func (db *PriceDB) ConvertMixed(m Mixed, to string, at time.Time) Mixed {
	out := Mixed{}
	for c, q := range m {
		a, _ := db.Convert(Amount{c, q}, to, at)
		out.AddAmount(a)
	}
	return out
}

// History is a commodity's prices in to, in date order.
func (db *PriceDB) History(from, to string) []PricePoint {
	out := []PricePoint{}
	for _, p := range db.by[from] {
		r := p.rate
		if p.to != to {
			if x, _, ok := db.Rate(p.to, to, p.date); ok {
				r = new(big.Rat).Mul(r, x)
			} else {
				continue
			}
		}
		f, _ := r.Float64()
		out = append(out, PricePoint{Date: p.date.Format("2006-01-02"), Value: f})
	}
	return out
}

// PricePoint is one price for a chart.
type PricePoint struct {
	Date  string
	Value float64
}

// Valuer turns what postings add up to into what a report shows: as written
// ("units"), at what was paid ("cost"), or at the price on a day ("market",
// the default when the journal has prices).
type Valuer struct {
	J         *Journal
	DB        *PriceDB
	Mode      string
	Commodity string
}

// NewValuer is a valuer for a report: mode units, cost or market ("" picks
// market when there are prices to value with); commodity "" is the
// journal's main one.
func NewValuer(j *Journal, mode, commodity string) *Valuer {
	v := &Valuer{J: j, DB: j.PriceDB(), Mode: strings.ToLower(mode), Commodity: commodity}
	if v.Commodity == "" {
		v.Commodity = MainCommodity(j)
	}
	switch v.Mode {
	case "", "value", "v", "market", "m", "end":
		v.Mode = "market"
		if len(v.DB.by) == 0 {
			v.Mode = "units"
		}
	case "cost", "b", "basis", "at cost":
		v.Mode = "cost"
	default:
		v.Mode = "units"
	}
	return v
}

// Posting is what one posting adds: its cost in cost mode when it has one,
// else its amount.
func (v *Valuer) Posting(p *Posting) Amount {
	if v.Mode == "cost" && p.Cost != nil {
		return *p.Cost
	}
	return p.Amount
}

// Mixed is a sum as of a day: converted in market mode.
func (v *Valuer) Mixed(m Mixed, at time.Time) Mixed {
	if v.Mode != "market" || m == nil {
		return m
	}
	return v.DB.ConvertMixed(m, v.Commodity, at)
}

// Value is the part of a sum in the report's commodity, after valuing, as a
// number for a chart.
func (v *Valuer) Value(m Mixed, at time.Time) float64 {
	q := v.Mixed(m, at).Get(v.Commodity)
	f, _ := q.Float64()
	return f
}

// AmountValue is one amount in the report's commodity on a day (market
// price whatever the mode), and whether it could be.
func (v *Valuer) AmountValue(a Amount, at time.Time) (*big.Rat, bool) {
	c, ok := v.DB.Convert(a, v.Commodity, at)
	if !ok {
		return new(big.Rat), false
	}
	return c.Q, true
}
