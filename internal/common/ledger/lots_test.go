package ledger

import (
	"math"
	"strings"
	"testing"
	"time"
)

var lotNow = time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)

const lotJournal = `
2025/01/10 * Buy
    Assets:Broker   10 VTI @ $100
    Assets:Bank

2025/06/10 * Buy
    Assets:Broker   10 VTI @ $150
    Assets:Bank

2026/03/01 * Buy
    Assets:Broker   10 VTI @ $120
    Assets:Bank

2026/04/01 * Sell
    Assets:Broker   -15 VTI @ $130
    Assets:Bank

P 2026/12/01 VTI $140
`

func lotJ(t *testing.T, name, text string) *Journal {
	t.Helper()
	j := ParseText(name, text, Options{Now: lotNow})
	for _, p := range j.Problems {
		if p.Severity == "error" {
			t.Fatalf("problem %v", p)
		}
	}
	return j
}

func lotOpts(method string) LotOptions {
	o := NewLotOptions(ReportOptions{Now: lotNow})
	o.Method = method
	return o
}

func lotNear(a, b float64) bool { return math.Abs(a-b) < 0.005 }

func lotGains(r *LotReport) []float64 {
	out := []float64{}
	for _, g := range r.Realised {
		out = append(out, g.Gain.Value)
	}
	return out
}

func TestLotMethods(t *testing.T) {
	j := lotJ(t, "l.ledger", lotJournal)
	for _, c := range []struct {
		method string
		gains  []float64
		costs  []float64
		open   []string
	}{
		{LotFIFO, []float64{300, -100}, []float64{1000, 750}, []string{"2025-06-10 5", "2026-03-01 10"}},
		{LotLIFO, []float64{100, -100}, []float64{1200, 750}, []string{"2025-01-10 10", "2025-06-10 5"}},
		{LotHIFO, []float64{-200, 50}, []float64{1500, 600}, []string{"2025-01-10 10", "2026-03-01 5"}},
		{LotAverage, []float64{350 - 33.33333, -250 + 33.33333}, nil, nil},
	} {
		r, err := j.Lots(lotOpts(c.method))
		if err != nil {
			t.Fatal(err)
		}
		if c.method == LotAverage {
			// Every unit at (1000+1500+1200)/30: 15 cost 1850, fetched 1950.
			total := 0.0
			for _, g := range r.Realised {
				total += g.Gain.Value
				if g.Acquired != "various" {
					t.Errorf("average: acquired %q", g.Acquired)
				}
			}
			if !lotNear(total, 100) {
				t.Errorf("average: gain %v\n%s", total, dump(t, r.Realised))
			}
			if len(r.Pools) != 1 || !lotNear(r.Pools[0].PerUnit.Value, 123.33) || r.Pools[0].Quantity != 15 {
				t.Errorf("average pool %s", dump(t, r.Pools))
			}
			continue
		}
		gs := lotGains(r)
		if len(gs) != len(c.gains) {
			t.Fatalf("%s: %s", c.method, dump(t, r.Realised))
		}
		for i := range gs {
			if !lotNear(gs[i], c.gains[i]) || !lotNear(r.Realised[i].Cost.Value, c.costs[i]) {
				t.Errorf("%s piece %d: gain %v cost %v, want %v %v", c.method, i, gs[i], r.Realised[i].Cost.Value, c.gains[i], c.costs[i])
			}
		}
		got := []string{}
		for _, o := range r.Open {
			got = append(got, o.Acquired+" "+strings.Fields(o.Units)[0])
		}
		if strings.Join(got, ",") != strings.Join(c.open, ",") {
			t.Errorf("%s open %v, want %v", c.method, got, c.open)
		}
	}
}

func TestLotTermsAndValue(t *testing.T) {
	j := lotJ(t, "l.ledger", lotJournal)
	r, err := j.Lots(lotOpts(LotFIFO))
	if err != nil {
		t.Fatal(err)
	}
	if r.Realised[0].Term != "long" || r.Realised[1].Term != "short" || r.Realised[0].Days != 446 {
		t.Errorf("terms %s", dump(t, r.Realised))
	}
	// Open: 5 at 150 and 10 at 120, at $140.
	if !lotNear(r.OpenCost.Value, 1950) || !lotNear(r.OpenValue.Value, 2100) || !lotNear(r.Unrealised.Value, 150) {
		t.Errorf("open %v %v %v", r.OpenCost, r.OpenValue, r.Unrealised)
	}
	if r.Years[0].TaxYear != "2026" || !lotNear(r.Years[0].Long.Value, 300) || !lotNear(r.Years[0].Short.Value, -100) {
		t.Errorf("years %s", dump(t, r.Years))
	}
	// No distinction.
	o := lotOpts(LotFIFO)
	o.LongTermDays = 0
	r, _ = j.Lots(o)
	if r.Realised[0].Term != "" {
		t.Errorf("term with no distinction: %q", r.Realised[0].Term)
	}
	lines := strings.Join(j.LotsOrg(r), "\n")
	if !strings.Contains(lines, "*Total*") || !strings.Contains(lines, "$1,950") || !strings.Contains(lines, "Assets:Broker") {
		t.Errorf("LotsOrg:\n%s", lines)
	}
}

func TestLotPartialSales(t *testing.T) {
	j := lotJ(t, "p.ledger", `
2026/01/05 * Buy
    Assets:Broker   10 ABC @ $10
    Assets:Bank

2026/02/05 * Sell
    Assets:Broker   -3 ABC @ $12
    Assets:Bank

2026/03/05 * Sell
    Assets:Broker   -4 ABC @ $13
    Assets:Bank
`)
	r, err := j.Lots(lotOpts(LotFIFO))
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Realised) != 2 || !lotNear(r.Realised[0].Gain.Value, 6) || !lotNear(r.Realised[1].Gain.Value, 12) {
		t.Fatalf("%s", dump(t, r.Realised))
	}
	if len(r.Open) != 1 || r.Open[0].Quantity != 3 || r.Open[0].Acquired != "2026-01-05" {
		t.Errorf("open %s", dump(t, r.Open))
	}
}

func TestLotWashSale(t *testing.T) {
	j := lotJ(t, "w.ledger", `
2026/01/05 * Buy
    Assets:Broker   10 ABC @ $100
    Assets:Bank

2026/02/01 * Sell at a loss
    Assets:Broker   -10 ABC @ $80
    Assets:Bank

2026/02/15 * Buy back
    Assets:IRA   10 ABC @ $85
    Assets:Bank

2026/03/01 * Buy
    Assets:Broker   5 XYZ @ $50
    Assets:Bank

2026/06/01 * Sell at a loss
    Assets:Broker   -5 XYZ @ $40
    Assets:Bank
`)
	r, err := j.Lots(lotOpts(LotFIFO))
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Realised) != 2 {
		t.Fatalf("%s", dump(t, r.Realised))
	}
	abc, xyz := r.Realised[0], r.Realised[1]
	if !abc.Wash || !strings.Contains(abc.WashNote, "2026-02-15") || !lotNear(abc.Gain.Value, -200) {
		t.Errorf("abc %s", dump(t, abc))
	}
	if xyz.Wash {
		t.Errorf("xyz flagged: %s", dump(t, xyz))
	}
	if !lotNear(r.Years[0].Wash.Value, -200) || !lotNear(r.Years[0].Losses.Value, -250) {
		t.Errorf("year %s", dump(t, r.Years))
	}
	gains := strings.Join(j.GainsOrg(r), "\n")
	if !strings.Contains(gains, "| W ") || !strings.Contains(gains, "*2026*") {
		t.Errorf("GainsOrg:\n%s", gains)
	}
	o := lotOpts(LotFIFO)
	o.WashDays = -1
	r, _ = j.Lots(o)
	if r.Realised[0].Wash {
		t.Error("wash flagged with WashDays -1")
	}
}

func TestLotSpecificBeancount(t *testing.T) {
	j := lotJ(t, "s.beancount", `
option "operating_currency" "USD"
2026-01-01 open Assets:Broker
2026-01-01 open Assets:Bank
2026-01-01 open Income:Gains

2026-01-03 * "Buy"
  Assets:Broker  10 VTI {190.00 USD, 2026-01-03, "first"}
  Assets:Bank   -1900.00 USD

2026-02-03 * "Buy"
  Assets:Broker  10 VTI {200.00 USD}
  Assets:Bank   -2000.00 USD

2026-03-03 * "Sell the dear ones"
  Assets:Broker  -4 VTI {200.00 USD} @ 210.00 USD
  Assets:Bank    840.00 USD
  Income:Gains   -40.00 USD

2026-04-03 * "Sell by label"
  Assets:Broker  -3 VTI {"first"} @ 210.00 USD
  Assets:Bank    630.00 USD
  Income:Gains   -60.00 USD
`)
	r, err := j.Lots(lotOpts(LotFIFO))
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Realised) != 2 {
		t.Fatalf("%s", dump(t, r.Realised))
	}
	a, b := r.Realised[0], r.Realised[1]
	if !a.Specific || !lotNear(a.Cost.Value, 800) || !lotNear(a.Gain.Value, 40) || a.Acquired != "2026-02-03" {
		t.Errorf("by cost %s", dump(t, a))
	}
	if !b.Specific || !lotNear(b.Cost.Value, 570) || b.Label != "first" || b.Acquired != "2026-01-03" {
		t.Errorf("by label %s", dump(t, b))
	}
	if len(r.Warnings) != 0 {
		t.Errorf("warnings %v", r.Warnings)
	}
}

func TestLotSpecificLedgerFallback(t *testing.T) {
	j := lotJ(t, "s.ledger", `
2026/01/05 * Buy
    Assets:Broker   10 ABC @ $100
    Assets:Bank

2026/02/05 * Buy
    Assets:Broker   10 ABC @ $150
    Assets:Bank

2026/03/05 * Sell the second lot
    Assets:Broker   -5 ABC {$150}
    Assets:Bank     $800
    Income:Gains

2026/04/05 * Sell a lot it does not hold
    Assets:Broker   -2 ABC {$999}
    Assets:Bank     $320
    Income:Gains
`)
	r, err := j.Lots(lotOpts(LotSpecific))
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Realised) != 2 {
		t.Fatalf("%s", dump(t, r.Realised))
	}
	if !r.Realised[0].Specific || !lotNear(r.Realised[0].Gain.Value, 50) {
		t.Errorf("named %s", dump(t, r.Realised[0]))
	}
	// Falls back to FIFO: the $100 lot, with a warning.
	if r.Realised[1].Specific || !lotNear(r.Realised[1].Cost.Value, 200) || !lotNear(r.Realised[1].Gain.Value, 120) {
		t.Errorf("fallback %s", dump(t, r.Realised[1]))
	}
	if len(r.Warnings) != 1 || !strings.Contains(r.Warnings[0], "names a lot") {
		t.Errorf("warnings %v", r.Warnings)
	}
}

func TestLotMethodForAndPooling(t *testing.T) {
	j := lotJ(t, "m.ledger", `
2026/01/05 * Buy
    Assets:TFSA   10 XEQT @ 20.00 CAD
    Assets:Bank

2026/01/06 * Buy
    Assets:Margin   10 XEQT @ 30.00 CAD
    Assets:Bank

2026/02/05 * Sell
    Assets:Margin   -5 XEQT @ 35.00 CAD
    Assets:Bank
`)
	o := lotOpts(LotFIFO)
	o.MethodFor = map[string]string{"tfsa|margin": "acb"}
	r, err := j.Lots(o)
	if err != nil {
		t.Fatal(err)
	}
	if !lotNear(r.Realised[0].Gain.Value, 25) || r.Realised[0].Method != LotAverage {
		t.Errorf("per account %s", dump(t, r.Realised))
	}
	o.PoolAcrossAccounts = true
	r, _ = j.Lots(o)
	// The CRA's way: ACB per unit 25 across both accounts.
	if !lotNear(r.Realised[0].Gain.Value, 50) || len(r.Pools) != 1 || r.Pools[0].Account != "" || !lotNear(r.Pools[0].PerUnit.Value, 25) {
		t.Errorf("pooled %s %s", dump(t, r.Realised), dump(t, r.Pools))
	}
}

func TestLotTaxYearAndFees(t *testing.T) {
	j := lotJ(t, "uk.ledger", `
2025/03/01 * Buy
    Assets:ISA   10 XYZ @ 10.00 GBP
    Expenses:Fees   1.00 GBP
    Assets:Bank

2025/04/05 * Sell
    Assets:ISA   -2 XYZ @ 12.00 GBP
    Assets:Bank

2025/04/06 * Sell, cash net of commission
    Assets:ISA   -2 XYZ
    Expenses:Commission   2.00 GBP
    Assets:Bank   22.00 GBP
`)
	o := lotOpts(LotFIFO)
	o.YearStart = "04-06"
	r, err := j.Lots(o)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Years) != 2 || r.Years[0].TaxYear != "2024-25" || r.Years[1].TaxYear != "2025-26" {
		t.Fatalf("years %s", dump(t, r.Years))
	}
	// Cost 10.10 a unit with the purchase fee.
	if !lotNear(r.Realised[0].Cost.Value, 20.2) || !lotNear(r.Realised[0].Gain.Value, 3.8) {
		t.Errorf("first %s", dump(t, r.Realised[0]))
	}
	// Fetched 22 + 2 = 24, less the 2 commission: 22.
	if !lotNear(r.Realised[1].Proceeds.Value, 22) || !lotNear(r.Realised[1].Fees.Value, 2) || !lotNear(r.Realised[1].Gain.Value, 1.8) {
		t.Errorf("second %s", dump(t, r.Realised[1]))
	}
	o.Period = Period{Begin: day(2025, 4, 6)}
	r, _ = j.Lots(o)
	if len(r.Realised) != 1 || r.Realised[0].TaxYear != "2025-26" {
		t.Errorf("period %s", dump(t, r.Realised))
	}
	o.YearStart = "13-01"
	if _, err := j.Lots(o); err == nil {
		t.Error("a 13th month was taken")
	}
}

func TestLotTransfer(t *testing.T) {
	j := lotJ(t, "t.ledger", `
2026/01/05 * Buy
    Assets:Old   10 ABC @ $10
    Assets:Bank

2026/02/05 * Move brokers
    Assets:Old   -10 ABC
    Assets:New    10 ABC

2026/03/05 * Sell
    Assets:New   -10 ABC @ $15
    Assets:Bank
`)
	r, err := j.Lots(lotOpts(LotFIFO))
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Realised) != 1 || r.Realised[0].Account != "Assets:New" || r.Realised[0].Acquired != "2026-01-05" || !lotNear(r.Realised[0].Gain.Value, 50) {
		t.Errorf("%s", dump(t, r.Realised))
	}
}

func TestInvestmentIncome(t *testing.T) {
	j := lotJ(t, "i.ledger", `
2026/02/01 * Employer
    Assets:Bank   $1000
    Income:Salary

2026/03/15 * Vanguard
    Assets:Broker:Cash   $85
    Expenses:Taxes:Withholding   $15
    Income:Dividends:VTI   $-100

2026/06/30 * Bank
    Assets:Bank   $10
    Income:Interest

2027/03/15 * Vanguard
    Assets:Broker:Cash   $170
    Expenses:Taxes:Withholding   $30
    Income:Dividends:VTI   $-200
`)
	r, err := j.InvestmentIncome(lotOpts(LotFIFO))
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Items) != 3 || !lotNear(r.Total.Amount.Value, 310) || !lotNear(r.Total.Withheld.Value, 45) {
		t.Fatalf("%s", dump(t, r))
	}
	if r.Items[0].Kind != "dividend" || r.Items[1].Kind != "interest" || !lotNear(r.Items[0].Net.Value, 85) {
		t.Errorf("items %s", dump(t, r.Items))
	}
	if len(r.Years) != 2 || r.Years[0].TaxYear != "2026" || !lotNear(r.Years[0].Amount.Value, 110) || !lotNear(r.Years[0].Withheld.Value, 15) {
		t.Errorf("years %s", dump(t, r.Years))
	}
	if r.BySource[0].Source != "Income:Dividends:VTI" || r.BySource[0].Rate != 15 {
		t.Errorf("by source %s", dump(t, r.BySource))
	}
	lines := strings.Join(j.InvestmentIncomeOrg(r), "\n")
	if !strings.Contains(lines, "Income:Dividends:VTI") || !strings.Contains(lines, "*$110*") || !strings.Contains(lines, "15.0%") {
		t.Errorf("org:\n%s", lines)
	}
}

func TestCurrencySummary(t *testing.T) {
	j := lotJ(t, "c.ledger", `
P 2026/12/01 VTI $290
P 2026/12/01 $ 1.35 CAD
P 2026/12/01 EUR $1.10

2026/12/02 * Opening
    Assets:Broker   10 VTI {$280}
    Assets:Bank:CAD   1000.00 CAD
    Assets:Bank:EUR   100.00 EUR
    Assets:Bank:JPY   5000 JPY
    Liabilities:Visa   $-100.00
    Equity:Opening
`)
	r, err := j.CurrencySummary(ReportOptions{Now: lotNow}, []string{"$", "CAD", "EUR"})
	if err != nil {
		t.Fatal(err)
	}
	find := func(a string) CurrencyRow {
		for _, x := range r.Rows {
			if x.Account == a {
				return x
			}
		}
		t.Fatalf("no row %s in %s", a, dump(t, r.Rows))
		return CurrencyRow{}
	}
	vti := find("Assets:Broker")
	if !lotNear(vti.Values[0].Value, 2900) || !lotNear(vti.Values[1].Value, 3915) || !lotNear(vti.Values[2].Value, 2636.36) {
		t.Errorf("VTI %s", dump(t, vti))
	}
	eur := find("Assets:Bank:EUR")
	if !lotNear(eur.Values[1].Value, 148.5) {
		t.Errorf("EUR in CAD (via $) %s", dump(t, eur))
	}
	cad := find("Assets:Bank:CAD")
	if !lotNear(cad.Values[2].Value, 1000/1.35/1.10) {
		t.Errorf("CAD in EUR (inverse, then inverse) %s", dump(t, cad))
	}
	if len(r.Missing) != 3 || !strings.Contains(strings.Join(r.Missing, ","), "JPY→CAD") {
		t.Errorf("missing %v", r.Missing)
	}
	// 2900 + 1000/1.35 + 110 - 100, JPY left out.
	if !lotNear(r.NetWorth.Values[0].Value, 2900+1000/1.35+110-100) {
		t.Errorf("net worth %s", dump(t, r.NetWorth))
	}
	hows := map[string]string{}
	for _, x := range r.Rates {
		hows[x.From+">"+x.To] = x.How
	}
	if hows["VTI>$"] != "direct" || hows["CAD>$"] != "inverse" || hows["VTI>EUR"] != "via" || hows["CAD>EUR"] != "via $" {
		t.Errorf("rates %v", hows)
	}
	lines := strings.Join(j.CurrencySummaryOrg(r), "\n")
	if !strings.Contains(lines, "*Net worth*") || !strings.Contains(lines, "No price for: JPY→$") {
		t.Errorf("org:\n%s", lines)
	}
}

func TestLotSpecificLedgerCostAndPrice(t *testing.T) {
	// {lot} @ price: the lot names which, the @ says what it fetched.
	j := lotJ(t, "s.ledger", `
2026/01/05 * Buy
    Assets:Broker   10 ABC @ $100
    Assets:Bank

2026/02/05 * Buy
    Assets:Broker   10 ABC @ $150
    Assets:Bank

2026/03/05 * Sell the second lot
    Assets:Broker   -5 ABC {$150} @ $160
    Assets:Bank     $800
`)
	r, err := j.Lots(lotOpts(LotSpecific))
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Realised) != 1 || !r.Realised[0].Specific || !lotNear(r.Realised[0].Gain.Value, 50) {
		t.Errorf("%s %v", dump(t, r.Realised), r.Warnings)
	}
}
