package ledger

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

var fcNow = time.Date(2026, 4, 20, 12, 0, 0, 0, time.UTC)

func fcJ(t *testing.T, text string) *Journal {
	t.Helper()
	j := ParseText("f.ledger", text, Options{Now: fcNow})
	for _, p := range j.Problems {
		t.Logf("problem %v", p)
	}
	return j
}

func TestForecastMergesPeriodicAndRecurring(t *testing.T) {
	j := reportJ(t)
	f, err := j.Forecast(ForecastOptions{Now: fcNow})
	if err != nil {
		t.Fatal(err)
	}
	if f.From != "2026-04-21" || f.Until != "2027-04-20" {
		t.Errorf("span %s..%s", f.From, f.Until)
	}
	count := map[string]int{}
	for _, x := range f.Baseline.Txns {
		count[x.Source+" "+x.Payee]++
		if x.Payee == "Landlord" {
			t.Errorf("rent projected twice: the ~ entry covers Expenses:Rent %s", dump(t, x))
		}
	}
	if count["periodic Rent"] != 12 || count["periodic Food"] != 12 {
		t.Errorf("periodic %v", count)
	}
	if count["recurring Employer"] != 12 || count["recurring Netflix"] != 12 {
		t.Errorf("recurring %v", count)
	}
	for _, x := range f.Baseline.Txns {
		switch x.Payee {
		case "Employer":
			if x.Cash != "Assets:Bank" || x.Amount != 4000 || x.Date[8:] != "02" {
				t.Errorf("salary %s", dump(t, x))
			}
		case "Netflix":
			if x.Cash != "Liabilities:Visa" || x.Amount != -16.99 {
				t.Errorf("netflix %s", dump(t, x))
			}
		case "Rent":
			if x.Cash != "Assets:Bank" || x.Amount != -1500 || x.Date[8:] != "01" {
				t.Errorf("rent %s", dump(t, x))
			}
		}
	}
	// Bank: 5000 + 16000 - 6000 - 1000 + 625 today; each month +4000 -2000.
	bank := -1
	for i, a := range f.Accounts {
		if a.Account == "Assets:Bank" {
			bank = i
		}
	}
	if bank < 0 || f.Accounts[bank].Start != 14625 {
		t.Fatalf("%s", dump(t, f.Accounts))
	}
	may := f.Baseline.Months[1]
	if may.Key != "2026-05" || may.Ends[bank] != 14625+2000 || may.Inflow != 4000 || may.Outflow != 2000+16.99 {
		t.Errorf("may %s", dump(t, may))
	}
	if d := f.Baseline.Months[2].NetWorth - may.NetWorth; d < 1983 || d > 1984 {
		t.Errorf("net worth a month %v", d)
	}
	if len(f.Baseline.Upcoming) == 0 || f.Baseline.Upcoming[0].Date != "2026-05-01" {
		t.Errorf("upcoming %s", dump(t, f.Baseline.Upcoming))
	}
	org := strings.Join(j.ForecastOrg(f), "\n")
	for _, want := range []string{"Month |", "May 2026", "Alerts:", "Next 30 days:", "Employer"} {
		if !strings.Contains(org, want) {
			t.Errorf("org lacks %q:\n%s", want, org)
		}
	}
}

const fcRentJournal = `
2026/01/01 * Opening
    Assets:Bank:Checking   $1000
    Equity:Opening

~ monthly from 2026/05/01  Landlord
    Expenses:Rent   $600
    Assets:Bank:Checking
`

func TestForecastAlertsAndScenario(t *testing.T) {
	j := fcJ(t, fcRentJournal)
	scale, err := j.ParseForecastAdjust("scale Expenses:Rent -50%", fcNow)
	if err != nil {
		t.Fatal(err)
	}
	f, err := j.Forecast(ForecastOptions{Now: fcNow, Until: day(2026, 8, 31),
		Low:      []ForecastLow{{Amount: 500}},
		Scenario: []ForecastAdjust{scale}, ScenarioName: "cheaper rent"})
	if err != nil {
		t.Fatal(err)
	}
	type al struct{ kind, date string }
	cases := []struct {
		name    string
		p       *ForecastPath
		alerts  []al
		low     float64
		lowDate string
	}{
		{"baseline", &f.Baseline, []al{{"low", "2026-05-01"}, {"overdraft", "2026-06-01"}}, -1400, "2026-08-01"},
		{"scenario", f.Scenario, []al{{"low", "2026-06-01"}, {"overdraft", "2026-08-01"}}, -200, "2026-08-01"},
	}
	for _, c := range cases {
		if c.p == nil || len(c.p.Balances) != 1 {
			t.Fatalf("%s: %s", c.name, dump(t, f))
		}
		b := c.p.Balances[0]
		if b.Low != c.low || b.LowDate != c.lowDate {
			t.Errorf("%s low %v on %s", c.name, b.Low, b.LowDate)
		}
		if len(c.p.Alerts) != len(c.alerts) {
			t.Fatalf("%s alerts %s", c.name, dump(t, c.p.Alerts))
		}
		for i, w := range c.alerts {
			a := c.p.Alerts[i]
			if a.Kind != w.kind || a.Date != w.date || a.Account != "Assets:Bank:Checking" || a.Cause == nil || a.Cause.Payee != "Landlord" {
				t.Errorf("%s alert %d %s", c.name, i, dump(t, a))
			}
		}
	}
	if f.Baseline.Alerts[1].Balance != -200 {
		t.Errorf("overdraft balance %v", f.Baseline.Alerts[1].Balance)
	}
	org := strings.Join(j.ForecastOrg(f), "\n")
	if !strings.Contains(org, "What if (cheaper rent): scale Expenses:Rent -50%") || !strings.Contains(org, "below zero") {
		t.Errorf("%s", org)
	}
}

func TestForecastScenarioKinds(t *testing.T) {
	j := fcJ(t, fcRentJournal)
	lines := []string{
		"stop Landlord from 2026-07-01",
		"monthly Expenses:Daycare $100 from 2026-05-15",
		"once Assets:Bank:Checking $50 on 2026-06-10",
	}
	adj := []ForecastAdjust{}
	for _, l := range lines {
		a, err := j.ParseForecastAdjust(l, fcNow)
		if err != nil {
			t.Fatal(err)
		}
		adj = append(adj, a)
	}
	f, err := j.Forecast(ForecastOptions{Now: fcNow, Until: day(2026, 8, 31), Scenario: adj})
	if err != nil {
		t.Fatal(err)
	}
	// Rent May and June only (1200), daycare May 15 .. Aug 15 (400), +50.
	if got := f.Scenario.Balances[0].End; got != 1000-1200-400+50 {
		t.Errorf("end %v %s", got, dump(t, f.Scenario.Txns))
	}
	if got := f.Baseline.Balances[0].End; got != 1000-2400 {
		t.Errorf("baseline end %v", got)
	}
}

func TestForecastGoals(t *testing.T) {
	j := fcJ(t, `
2026/01/01 * Opening
    Assets:Bank:Checking  $5000
    Assets:Bank:Savings    $500
    Equity:Opening

~ monthly from 2026/05/01  Save
    Assets:Bank:Savings   $500
    Assets:Bank:Checking
`)
	goals, err := GoalsTable([][]string{{"Goal", "Target", "Accounts", "By"},
		{"Cushion", "$2000", "Savings", "2026-06-30"},
		{"House", "$100000", "Savings", ""}}, "$", "g.org", 1)
	if err != nil {
		t.Fatal(err)
	}
	f, err := j.Forecast(ForecastOptions{Now: fcNow, Until: day(2026, 12, 31), Goals: goals})
	if err != nil {
		t.Fatal(err)
	}
	gs := f.Baseline.Goals
	if len(gs) != 2 {
		t.Fatalf("%s", dump(t, gs))
	}
	// $1,500 left over the 2.33 months from Apr 20 to Jun 30.
	if !gs[0].Reached || gs[0].Date != "2026-07-01" || gs[0].InTime || gs[0].Current != 500 || gs[0].Monthly != 642.86 || gs[0].MonthlyText == "" {
		t.Errorf("cushion %s", dump(t, gs[0]))
	}
	if gs[1].Reached || gs[1].AtEnd != 500+8*500 || gs[1].Monthly != 0 {
		t.Errorf("house %s", dump(t, gs[1]))
	}
	// A transfer between cash accounts is neither in nor out, nor net worth.
	if m := f.Baseline.Months[1]; m.Inflow != 0 || m.Outflow != 0 || m.NetWorth != 5500 {
		t.Errorf("transfer month %s", dump(t, m))
	}
}

func TestParseForecastAdjustErrors(t *testing.T) {
	j := fcJ(t, fcRentJournal)
	for _, s := range []string{"scale Expenses:Rent lots", "once Expenses:Car $5000", "frobnicate x", "monthly Expenses:X"} {
		if _, err := j.ParseForecastAdjust(s, fcNow); err == nil {
			t.Errorf("%q: no error", s)
		}
	}
	a, err := j.ParseForecastAdjust("monthly Expenses:Daycare $800 from 2027-01-15 until 2028-09 cash Assets:Bank:Checking", fcNow)
	if err != nil || a.Amount != 800 || a.Cash != "Assets:Bank:Checking" || a.Until != day(2028, 9, 1) || a.From != day(2027, 1, 15) {
		t.Errorf("%v %s", err, dump(t, a))
	}
}

const fcTypicalJournal = `
2025/09/01 * Opening
    Assets:Bank:Checking   $5000
    Liabilities:Visa       $-500
    Equity:Opening

2025/10/04 * Safeway
    Expenses:Food:Groceries   $210
    Liabilities:Visa

2025/10/22 * Safeway
    Expenses:Food:Groceries   $95
    Liabilities:Visa

2025/11/13 * Safeway
    Expenses:Food:Groceries   $340
    Liabilities:Visa

2026/01/09 * Safeway
    Expenses:Food:Groceries   $180
    Assets:Bank:Checking

2026/02/18 * Safeway
    Expenses:Food:Groceries   $260
    Liabilities:Visa

2026/03/02 * Safeway
    Expenses:Food:Groceries   $115
    Liabilities:Visa

2026/02/11 * Best Buy
    Expenses:Electronics   $1400
    Assets:Bank:Checking

2025/10/30 * Gig
    Assets:Bank:Checking   $300
    Income:Gig

2025/12/30 * Gig
    Assets:Bank:Checking   $150
    Income:Gig

2026/03/30 * Gig
    Assets:Bank:Checking   $450
    Income:Gig
`

func TestForecastTypical(t *testing.T) {
	j := fcJ(t, fcTypicalJournal)
	f, err := j.Forecast(ForecastOptions{Now: fcNow, Until: day(2026, 8, 31)})
	if err != nil {
		t.Fatal(err)
	}
	// Oct..Mar: groceries in 5 of 6 months, $1200 → $200 a month, mostly
	// on the Visa; the TV once (left out); the gig in 3 of 6, $900 → $150.
	want := map[string]ForecastTypical{
		"Expenses:Food:Groceries": {Account: "Expenses:Food:Groceries", Cash: "Liabilities:Visa", Monthly: -200, Months: 5},
		"Income:Gig":              {Account: "Income:Gig", Cash: "Assets:Bank:Checking", Monthly: 150, Months: 3},
	}
	if len(f.Typical) != len(want) {
		t.Fatalf("%s", dump(t, f.Typical))
	}
	for _, x := range f.Typical {
		w := want[x.Account]
		x.MonthlyText = ""
		if x != w {
			t.Errorf("typical %s want %s", dump(t, x), dump(t, w))
		}
	}
	n := 0
	for _, x := range f.Baseline.Txns {
		if x.Account == "Expenses:Electronics" {
			t.Errorf("a one-off projected: %s", dump(t, x))
		}
		if x.Source == "typical" && x.Payee == "Typical Groceries" {
			n++
			if x.Date[8:] != "15" || x.Amount != -200 {
				t.Errorf("%s", dump(t, x))
			}
		}
	}
	if n != 4 { // May..Aug: April's 15th is past
		t.Errorf("%d typical grocery payments", n)
	}
	if m := f.Baseline.Months[1]; m.Inflow != 150 || m.Outflow != 200 {
		t.Errorf("may %s", dump(t, m))
	}
	for _, x := range f.Baseline.Upcoming {
		if x.Source == "typical" {
			t.Errorf("typical in upcoming: %s", dump(t, x))
		}
	}
	org := strings.Join(j.ForecastOrg(f), "\n")
	if !strings.Contains(org, "Typical month") || !strings.Contains(org, "Income:Gig") {
		t.Errorf("%s", org)
	}
	off, _ := j.Forecast(ForecastOptions{Now: fcNow, Until: day(2026, 8, 31), NoTypical: true})
	if len(off.Typical) != 0 || len(off.Baseline.Txns) != 0 {
		t.Errorf("NoTypical %s", dump(t, off.Typical))
	}
}

func TestForecastLiabilityLow(t *testing.T) {
	j := fcJ(t, fcTypicalJournal)
	cases := []struct {
		name string
		low  []ForecastLow
		visa string // the Visa alert's date, "" none
	}{
		// Visa owes $1,520 today, $2,120 by July: a global threshold is for assets only.
		{"global", []ForecastLow{{Amount: 2000}}, ""},
		// Its own: owing more than $2,000 after July's typical groceries.
		{"own", []ForecastLow{{Account: "Visa", Amount: 2000}}, "2026-07-15"},
	}
	for _, c := range cases {
		f, err := j.Forecast(ForecastOptions{Now: fcNow, Until: day(2026, 8, 31), Low: c.low})
		if err != nil {
			t.Fatal(err)
		}
		got := ""
		for _, a := range f.Baseline.Alerts {
			if a.Account == "Liabilities:Visa" {
				if got == "" {
					got = a.Date
				}
				if !a.Owes || a.Kind != "low" {
					t.Errorf("%s: %s", c.name, dump(t, a))
				}
			}
		}
		if got != c.visa {
			t.Errorf("%s: visa alert %q want %q %s", c.name, got, c.visa, dump(t, f.Baseline.Alerts))
		}
		if c.visa != "" && !strings.Contains(strings.Join(j.ForecastOrg(f), "\n"), "Liabilities:Visa owes more than $2,000:") {
			t.Errorf("%s: org\n%s", c.name, strings.Join(j.ForecastOrg(f), "\n"))
		}
	}
}

// A card paid from the bank each month is paid off in the forecast, in
// full, on its usual day; a scenario's spending on it is paid too.
func TestForecastCardPayoff(t *testing.T) {
	text := "2026/01/01 * Open\n    Assets:Bank:Checking   $5000.00\n    Equity:Opening\n\n"
	for m := 1; m <= 3; m++ {
		text += fmt.Sprintf("2026/%02d/05 * Grocer\n    Expenses:Food   $200.00\n    Liabilities:Visa\n\n", m)
		text += fmt.Sprintf("2026/%02d/20 * Visa payment\n    Liabilities:Visa   $200.00\n    Assets:Bank:Checking\n\n", m)
	}
	text += "2026/04/05 * Grocer\n    Expenses:Food   $120.00\n    Liabilities:Visa\n"
	j := fcJ(t, text)
	adj := []ForecastAdjust{{Kind: "monthly", Account: "Expenses:Food", Amount: 50, Cash: "Liabilities:Visa", From: day(2026, 5, 1)}}
	f, err := j.Forecast(ForecastOptions{Now: fcNow, Until: day(2026, 7, 31), Scenario: adj})
	if err != nil {
		t.Fatal(err)
	}
	pays := map[string]float64{}
	for _, x := range f.Baseline.Txns {
		if x.Source == "payoff" && x.Cash == "Assets:Bank:Checking" {
			pays[x.Date] = x.Amount
		}
	}
	// Today is the 20th, so the $120 on the card goes with May's $200 on
	// May 20th; groceries keep coming at $200 a month (typical), paid each
	// 20th.
	if len(pays) != 3 || pays["2026-05-20"] != -320 || pays["2026-06-20"] != -200 || pays["2026-07-20"] != -200 {
		t.Errorf("baseline payoffs %v", pays)
	}
	for _, b := range f.Baseline.Balances {
		if b.Account == "Liabilities:Visa" && b.Points[len(b.Points)-1].Balance < -1 {
			t.Errorf("the card still grows: %s", dump(t, b.Points))
		}
	}
	if f.Scenario == nil {
		t.Fatal("no scenario")
	}
	for _, x := range f.Scenario.Txns {
		if x.Source == "payoff" && x.Cash == "Assets:Bank:Checking" && x.Date == "2026-05-20" && x.Amount != -370 {
			t.Errorf("scenario payoff %v", x.Amount)
		}
	}
	if f2, _ := j.Forecast(ForecastOptions{Now: fcNow, Until: day(2026, 7, 31), NoPayoffs: true}); f2 != nil {
		for _, x := range f2.Baseline.Txns {
			if x.Source == "payoff" {
				t.Errorf("NoPayoffs: %v", x)
			}
		}
	}
}

func TestForecastAdjustSpacesAndQuotes(t *testing.T) {
	j := fcJ(t, "2026/01/01 * x\n    Expenses:Housing:Property Tax   $10.00\n    Assets:Bank\n")
	cases := []struct{ in, kind, acct, payee string }{
		{"monthly Expenses:Housing:Property Tax $200 from 2027-01", "monthly", "Expenses:Housing:Property Tax", ""},
		{"scale Expenses:Housing:Property Tax +5% from 2027-01", "scale", "Expenses:Housing:Property Tax", ""},
		{`stop "Work From Home Co" from 2027-02`, "stop", "", "Work From Home Co"},
		{`once "Expenses:Trip to Japan" $3000 on 2027-06-01`, "once", "Expenses:Trip to Japan", ""},
	}
	for _, c := range cases {
		a, err := j.ParseForecastAdjust(c.in, fcNow)
		if err != nil || a.Kind != c.kind || a.Account != c.acct || a.Payee != c.payee || a.From.IsZero() {
			t.Errorf("%s: %+v %v", c.in, a, err)
		}
	}
	if a, _ := j.ParseForecastAdjust("monthly Expenses:Car $400", fcNow); a.Amount != 400 || a.Account != "Expenses:Car" {
		t.Errorf("%+v", a)
	}
}

// A fixed monthly transfer to savings goes on; a one-off does not.
func TestForecastSavingsTransfer(t *testing.T) {
	text := "2026/01/01 * Open\n    Assets:Bank:Checking   $9000.00\n    Equity:Opening\n\n"
	for m := 1; m <= 3; m++ {
		text += fmt.Sprintf("2026/%02d/21 * Savings\n    Assets:Bank:Savings   $500.00\n    Assets:Bank:Checking\n\n", m)
	}
	text += "2026/02/02 * Once\n    Assets:Bank:Brokerage   $700.00\n    Assets:Bank:Checking\n"
	j := fcJ(t, text)
	f, err := j.Forecast(ForecastOptions{Now: fcNow, Until: day(2026, 7, 31)})
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, x := range f.Baseline.Txns {
		if x.Source == "transfer" && x.Cash == "Assets:Bank:Savings" {
			n++
			if x.Amount != 500 || !strings.HasSuffix(x.Date, "-21") {
				t.Errorf("%+v", x)
			}
		}
		if x.Cash == "Assets:Bank:Brokerage" {
			t.Errorf("a one-off projected: %+v", x)
		}
	}
	// April 21st (tomorrow), May, June, July.
	if n != 4 {
		t.Errorf("transfers %d", n)
	}
}
