package ledger

import (
	"fmt"
	"math"
	"math/big"
	"strings"
	"time"
)

// Goal is something to save toward: Paisa's Goals, kept in an org table
//
//	| Goal           | Target  | Accounts                | By         |
//	| Emergency fund | $15000  | Assets:Bank:Savings     | 2027-06-01 |
//	| House          | $80000  | Assets:Invest Assets:TFSA |          |
type Goal struct {
	Name     string
	Target   float64
	Text     string // the target as written
	// Target, Current and Left in the commodity, as reports write money.
	TargetText  string
	CurrentText string
	LeftText    string
	Accounts []string
	By       string `json:",omitempty"`
	Current  float64
	Pct      float64
	Left     float64
	// What it takes a month to get there by By; and the pace of the last
	// six months, with when that pace arrives.
	PerMonth   float64 `json:",omitempty"`
	Pace       float64
	ETA        string `json:",omitempty"`
	OnTrack    bool
	Commodity  string
	History    []PricePoint // month ends, last twelve
	File       string `json:",omitempty"`
	Line       int    `json:",omitempty"`
	targetAmt  Amount
}

// GoalsTable reads an org table of goals: Goal (or Name), Target, Accounts
// (patterns, as reports take them, space separated) and By (a date).
func GoalsTable(rows [][]string, def string, file string, line int) ([]Goal, error) {
	if len(rows) < 2 {
		return nil, fmt.Errorf("a goals table needs a header row and a row")
	}
	nameC, tgtC, accC, byC := -1, -1, -1, -1
	for i, h := range rows[0] {
		switch strings.ToLower(strings.TrimSpace(h)) {
		case "goal", "name":
			nameC = i
		case "target", "amount":
			tgtC = i
		case "accounts", "account":
			accC = i
		case "by", "date", "deadline", "when":
			byC = i
		}
	}
	if nameC < 0 || tgtC < 0 || accC < 0 {
		return nil, fmt.Errorf("a goals table's header names Goal, Target and Accounts columns")
	}
	out := []Goal{}
	for ri, r := range rows[1:] {
		if r == nil || nameC >= len(r) || tgtC >= len(r) || accC >= len(r) {
			continue
		}
		name := strings.TrimSpace(r[nameC])
		if name == "" || strings.EqualFold(name, "total") || strings.TrimSpace(r[tgtC]) == "" {
			continue
		}
		a, err := ParseInput(r[tgtC], def, nil)
		if err != nil {
			return nil, fmt.Errorf("row %d: %v", ri+2, err)
		}
		g := Goal{Name: name, Text: strings.TrimSpace(r[tgtC]), Accounts: strings.Fields(r[accC]), targetAmt: a, File: file, Line: line + ri + 1}
		if byC >= 0 && byC < len(r) {
			g.By = strings.TrimSpace(r[byC])
		}
		out = append(out, g)
	}
	return out, nil
}

// GoalProgress values each goal's accounts now, and the pace toward it.
func (j *Journal) GoalProgress(goals []Goal, now time.Time, commodity string) []Goal {
	v := NewValuer(j, "market", commodity)
	today := day(now.Year(), now.Month(), now.Day())
	for i := range goals {
		g := &goals[i]
		g.Commodity = v.Commodity
		t, _ := v.AmountValue(g.targetAmt, today)
		g.Target = f64(t)
		m, err := compileAccounts(g.Accounts)
		if err != nil {
			continue
		}
		valueAt := func(at time.Time) float64 {
			sum := Mixed{}
			for _, t := range j.Transactions {
				if !t.Date.Before(at) {
					continue
				}
				for _, p := range t.Postings {
					if m.match(p.Account) {
						sum.AddAmount(p.Amount)
					}
				}
			}
			return v.Value(sum, at.AddDate(0, 0, -1))
		}
		g.Current = round2(valueAt(today.AddDate(0, 0, 1)))
		g.Left = round2(math.Max(0, g.Target-g.Current))
		ps := j.Pretty()
		g.TargetText, g.CurrentText, g.LeftText = ps.Money(v.Commodity, g.Target), ps.Money(v.Commodity, g.Current), ps.Money(v.Commodity, g.Left)
		if g.Target != 0 {
			g.Pct = round2(g.Current / g.Target * 100)
		}
		for k := 11; k >= 0; k-- {
			at := day(today.Year(), today.Month(), 1).AddDate(0, -k+1, 0)
			if at.After(today.AddDate(0, 0, 1)) {
				at = today.AddDate(0, 0, 1)
			}
			g.History = append(g.History, PricePoint{Date: at.AddDate(0, 0, -1).Format("2006-01-02"), Value: round2(valueAt(at))})
		}
		six := valueAt(today.AddDate(0, -6, 1))
		g.Pace = round2((g.Current - six) / 6)
		if g.By != "" {
			if p, err := ParsePeriod(g.By, now); err == nil && !p.Begin.IsZero() {
				months := monthsIn(today, p.Begin)
				if months > 0 {
					g.PerMonth = round2(g.Left / months)
				}
				g.OnTrack = g.Left == 0 || (g.Pace > 0 && g.Pace >= g.PerMonth)
			}
		} else {
			g.OnTrack = g.Left == 0 || g.Pace > 0
		}
		if g.Left > 0 && g.Pace > 0 {
			eta := today.AddDate(0, int(math.Ceil(g.Left/g.Pace)), 0)
			g.ETA = eta.Format("2006-01")
		}
	}
	return goals
}

// ---------------------------------------------------------------------------
// Money written for people: invoices and org tables
// ---------------------------------------------------------------------------

// Pretty is the journal's styles for a report: as written, but with
// thousands marked ($16,000.00 where the journal writes $16000.00).
func (j *Journal) Pretty() Styles {
	// Made afresh each time: a cached journal is read by requests at once,
	// and there are only a few commodities.
	out := Styles{}
	for c, st := range j.Styles {
		x := *st
		x.Thousands = true
		out[c] = &x
	}
	return out
}

// Money writes a number in a commodity the way the journal does (or $1,234.50
// style for a commodity it has never seen).
func (ss Styles) Money(com string, x float64) string {
	q := new(big.Rat).SetFloat64(math.Round(x*100) / 100)
	if q == nil {
		q = new(big.Rat)
	}
	if _, ok := ss[com]; !ok {
		st := Style{Prefix: len([]rune(com)) == 1, Precision: 2, Thousands: true, Space: len([]rune(com)) > 1}
		tmp := Styles{com: &st}
		return tmp.Format(com, q)
	}
	return ss.Format(com, q)
}
