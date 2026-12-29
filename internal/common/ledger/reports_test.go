package ledger

import (
	"math/big"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

var reportNow = time.Date(2026, 4, 20, 12, 0, 0, 0, time.UTC)

const reportJournal = `
~ monthly from 2026/01
    Expenses:Food        $500
    Expenses:Rent       $1500
    Assets:Bank

P 2026/01/01 AAPL $100
P 2026/03/31 AAPL $120
P 2026/04/15 AAPL $130

2026/01/01 * Opening
    Assets:Bank        $5000
    Equity:Opening

2026/01/02 * Employer
    Assets:Bank        $4000
    Income:Salary

2026/01/03 * Landlord
    Expenses:Rent      $1500
    Assets:Bank

2026/01/05 * Safeway
    Expenses:Food:Groceries   $120.40
    Liabilities:Visa

2026/01/10 * Broker
    Assets:Invest      10 AAPL @ $100
    Assets:Bank

2026/02/02 * Employer
    Assets:Bank        $4000
    Income:Salary

2026/02/03 * Landlord
    Expenses:Rent      $1500
    Assets:Bank

2026/02/06 * Safeway
    Expenses:Food:Groceries   $210
    Liabilities:Visa

2026/02/07 * Netflix
    Expenses:Subscriptions   $16.99
    Liabilities:Visa

2026/03/02 * Employer
    Assets:Bank        $4000
    Income:Salary

2026/03/03 * Landlord
    Expenses:Rent      $1500
    Assets:Bank

2026/03/07 * Netflix
    Expenses:Subscriptions   $16.99
    Liabilities:Visa

2026/03/20 * Broker
    Assets:Invest      -5 AAPL @ $125
    Assets:Bank

2026/04/02 * Employer
    Assets:Bank        $4000
    Income:Salary

2026/04/03 * Landlord
    Expenses:Rent      $1500
    Assets:Bank

2026/04/07 * Netflix
    Expenses:Subscriptions   $16.99
    Liabilities:Visa
`

func reportJ(t *testing.T) *Journal {
	j := ParseText("r.ledger", reportJournal, Options{Now: reportNow})
	for _, p := range j.Problems {
		t.Logf("problem %v", p)
	}
	return j
}

func dump(t *testing.T, x interface{}) string {
	b, _ := json.MarshalIndent(x, "", " ")
	return string(b)
}

func TestIncomeStatement(t *testing.T) {
	j := reportJ(t)
	p, _ := ParsePeriod("2026", reportNow)
	st, err := j.IncomeStatement(ReportOptions{Filter: Filter{Period: p}, Interval: "monthly", Now: reportNow})
	if err != nil {
		t.Fatal(err)
	}
	if len(st.Columns) != 12 || st.Sections[0].Title != "Income" {
		t.Fatalf("%s", dump(t, st.Columns))
	}
	if got := st.Sections[0].Total.Value; got != 16000 {
		t.Errorf("income %v", got)
	}
	if got := st.Net.Cells[0].Value; got != 4000-1500-120.40 {
		t.Errorf("jan net %v", got)
	}
	if st.Sections[1].Rows[0].Account != "Expenses" || !st.Sections[1].Rows[0].Children {
		t.Errorf("%s", dump(t, st.Sections[1].Rows[0]))
	}
}

func TestBalanceSheetMarket(t *testing.T) {
	j := reportJ(t)
	p, _ := ParsePeriod("2026", reportNow)
	p.End = day(2026, 4, 21)
	st, err := j.BalanceSheet(ReportOptions{Filter: Filter{Period: p}, Interval: "monthly", Now: reportNow}, false)
	if err != nil {
		t.Fatal(err)
	}
	// Jan: bank 5000+4000-1500-1000 = 6500, 10 AAPL at $100 = 1000.
	if got := st.Sections[0].Totals[0].Value; got != 7500 {
		t.Errorf("jan assets %v %s", got, dump(t, st.Sections[0].Rows))
	}
	// Apr: 5 AAPL at $130.
	last := st.Sections[0].Totals[len(st.Columns)-1].Value
	bank := 5000.0 + 16000 - 6000 - 1000 + 625
	if last != bank+650 {
		t.Errorf("apr assets %v want %v", last, bank+650)
	}
	if st.Net == nil || st.Net.Total.Value != last-st.Sections[1].Total.Value {
		t.Errorf("net %s", dump(t, st.Net))
	}
}

func TestHoldingsGains(t *testing.T) {
	j := reportJ(t)
	h, err := j.Holdings(ReportOptions{Now: reportNow})
	if err != nil {
		t.Fatal(err)
	}
	var aapl *Holding
	for i := range h.Holdings {
		if h.Holdings[i].Commodity == "AAPL" {
			aapl = &h.Holdings[i]
		}
	}
	if aapl == nil || aapl.Quantity != 5 || aapl.Cost != 500 || aapl.Value != 650 || aapl.Realized != 125 || aapl.Gain != 150 {
		t.Fatalf("%s", dump(t, h))
	}
	if aapl.XIRR <= 0 {
		t.Errorf("xirr %v", aapl.XIRR)
	}
}

func TestNetWorthAndFlow(t *testing.T) {
	j := reportJ(t)
	p, _ := ParsePeriod("from 2026-01-01 to 2026-04-21", reportNow)
	nw, err := j.NetWorth(ReportOptions{Filter: Filter{Period: p}, Now: reportNow})
	if err != nil || len(nw.Points) != 4 {
		t.Fatalf("%v %s", err, dump(t, nw))
	}
	if nw.Points[0].Invested != 1000 || nw.Points[0].Income != 4000 || nw.Points[0].SavingsRate == 0 {
		t.Errorf("%s", dump(t, nw.Points[0]))
	}
	fl, err := j.Flow(ReportOptions{Filter: Filter{Period: p}, Now: reportNow})
	if err != nil || fl.Income != 16000 || fl.Savings <= 0 {
		t.Fatalf("%v %s", err, dump(t, fl))
	}
}

func TestBudgetFromPeriodic(t *testing.T) {
	j := reportJ(t)
	items := j.BudgetItems(reportNow)
	if len(items) != 2 {
		t.Fatalf("%s", dump(t, items))
	}
	p, _ := ParsePeriod("2026", reportNow)
	b, err := j.Budget(ReportOptions{Filter: Filter{Period: p}, Now: reportNow}, items)
	if err != nil {
		t.Fatal(err)
	}
	var food *BudgetRow
	for i := range b.Rows {
		if b.Rows[i].Account == "Expenses:Food" {
			food = &b.Rows[i]
		}
	}
	if food == nil || food.Cells[1].Budget != 500 || food.Cells[1].Actual != 210 || food.Cells[1].Pct != 42 {
		t.Fatalf("%s", dump(t, b.Rows))
	}
	if b.Unbudgeted.Cells[1].Actual != 16.99 {
		t.Errorf("unbudgeted %s", dump(t, b.Unbudgeted))
	}
	if b.Elapsed <= 0 {
		t.Errorf("elapsed")
	}
}

func TestBudgetTableAndCustom(t *testing.T) {
	items, err := BudgetTable([][]string{{"Account", "Monthly", "Notes"}, nil, {"Expenses:Food", "$400", ""}, {"Expenses:Travel", "1200", "yearly?"}, {"Total", "$1600", ""}}, "$", reportNow, "b.org", 3)
	if err != nil || len(items) != 2 || items[1].Amount.Commodity != "$" {
		t.Fatalf("%v %s", err, dump(t, items))
	}
	items, _ = BudgetTable([][]string{{"Category", "Amount", "Period"}, {"Expenses:Travel", "$1200", "yearly"}}, "$", reportNow, "", 0)
	if items[0].Period != "yearly" || items[0].share(day(2026, 1, 1), day(2026, 2, 1)) != 1.0/12 {
		t.Errorf("%s", dump(t, items))
	}
	bj := ParseText("b.beancount", "2026-01-01 open Expenses:Coffee\n2026-01-01 custom \"budget\" Expenses:Coffee \"weekly\" 20.00 USD\n", Options{Now: reportNow})
	if bi := bj.BudgetItems(reportNow); len(bi) != 1 || bi[0].Period != "weekly" {
		t.Errorf("%s", dump(t, bi))
	}
}

func TestRecurring(t *testing.T) {
	j := reportJ(t)
	rs, err := j.FindRecurring(ReportOptions{Now: reportNow})
	if err != nil {
		t.Fatal(err)
	}
	names := []string{}
	for _, r := range rs {
		names = append(names, r.Payee+":"+r.Interval+":"+r.Status)
	}
	got := strings.Join(names, " ")
	for _, want := range []string{"Landlord:monthly", "Employer:monthly", "Netflix:monthly"} {
		if !strings.Contains(got, want) {
			t.Errorf("%s missing from %s", want, got)
		}
	}
}

func TestStatsPricesDaily(t *testing.T) {
	j := reportJ(t)
	s := j.Statistics(reportNow)
	if s.Transactions != 16 || s.Accounts < 8 {
		t.Errorf("%s", dump(t, s))
	}
	cs := j.CommodityPrices(ReportOptions{})
	if len(cs) != 1 || cs[0].Latest != 130 {
		t.Errorf("%s", dump(t, cs))
	}
	p, _ := ParsePeriod("2026", reportNow)
	d, _ := j.Daily(ReportOptions{Filter: Filter{Period: p}, Now: reportNow})
	if len(d) == 0 || d[0].Date != "2026-01-03" {
		t.Errorf("%s", dump(t, d))
	}
	tr, _ := j.TrialBalance(ReportOptions{Now: reportNow})
	if tr.Net.Total.Value != 0 || len(tr.Net.Total.Amts) != 0 || blankZero(tr.Net.Total.Text) != "" {
		t.Errorf("trial %s", dump(t, tr.Net))
	}
}

func TestXirr(t *testing.T) {
	r := xirr([]cashFlow{{day(2025, 1, 1), -1000}, {day(2026, 1, 1), 1100}})
	if r < 9.9 || r > 10.1 {
		t.Errorf("%v", r)
	}
}

func TestOrgOutput(t *testing.T) {
	j := reportJ(t)
	p, _ := ParsePeriod("from 2026-01-01 to 2026-04-21", reportNow)
	o := ReportOptions{Filter: Filter{Period: p}, Interval: "monthly", Now: reportNow}
	is, _ := j.IncomeStatement(o)
	bs, _ := j.BalanceSheet(o, false)
	h, _ := j.Holdings(ReportOptions{Now: reportNow})
	b, _ := j.Budget(ReportOptions{Filter: Filter{Period: Period{day(2026, 4, 1), day(2026, 5, 1)}}, Interval: "monthly", Now: reportNow}, j.BudgetItems(reportNow))
	rs, _ := j.FindRecurring(ReportOptions{Now: reportNow})
	fl, _ := j.Flow(o)
	out := strings.Join(append(append(append(append(append(is.OrgLines(), bs.OrgLines()...), j.HoldingsOrg(h)...), j.BudgetOrg(b)...), j.RecurringOrg(rs, "$")...), j.FlowOrg(fl)...), "\n")
	t.Log("\n" + out)
	if !strings.Contains(out, "| *Net income*") || !strings.Contains(out, "Groceries") {
		t.Errorf("no net income line")
	}
}

// A budget written twice - the journal's ~ entry and a table started from
// it, or the same table in two files - counts once, the table winning; a
// suggestion starts from what is budgeted and only adds what nothing covers.
func TestBudgetPrecedenceAndSuggestion(t *testing.T) {
	j := reportJ(t)
	q := func(x int64) Amount { return Amount{"$", big.NewRat(x, 1)} }
	items := []BudgetItem{
		{Account: "Expenses:Food", Amount: q(300), Period: "monthly", Source: "periodic"},
		{Account: "Expenses:Food", Amount: q(500), Period: "monthly", Source: "table", File: "a.org"},
		{Account: "Expenses:Food", Amount: q(450), Period: "monthly", Source: "table", File: "b.org"},
		{Account: "Expenses:Rent", Amount: q(12000), Period: "yearly", Source: "custom"},
	}
	eff := Effective(items)
	if len(eff) != 2 || eff[0].File != "b.org" || eff[1].Monthly() != 1000 {
		t.Fatalf("%s", dump(t, eff))
	}
	rep, err := j.Budget(ReportOptions{Now: reportNow, Interval: "none", Filter: Filter{Period: Period{day(2026, 1, 1), day(2026, 2, 1)}}}, items)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rep.Rows {
		if r.Account == "Expenses:Food" && r.Total.Budget != 450 {
			t.Errorf("food budget %v, want 450 (the last table alone)", r.Total.Budget)
		}
	}
	if len(rep.Columns) != 1 {
		t.Errorf("interval none: %d columns", len(rep.Columns))
	}
	sug := j.SuggestBudget(3, 2, reportNow, "$", items...)
	seen := map[string]string{}
	for _, it := range sug {
		seen[it.Account] = it.Source
	}
	if seen["Expenses:Food"] != "table" || seen["Expenses:Rent"] != "custom" {
		t.Errorf("existing budget not kept: %s", dump(t, sug))
	}
	for a, src := range seen {
		if src == "suggested" && (strings.HasPrefix(a, "Expenses:Food") || strings.HasPrefix(a, "Expenses:Rent")) {
			t.Errorf("%s suggested although budgeted", a)
		}
	}
}

func TestRollingPeriods(t *testing.T) {
	now := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)
	for in, want := range map[string]string{
		"last 12 months": "2025-12-23 to 2026-12-22",
		"past 30 days":   "2026-11-23 to 2026-12-22",
		"ytd":            "2026-01-01 to 2026-12-22",
		"mtd":            "2026-12-01 to 2026-12-22",
		"next 6 months":  "2026-12-23 to 2027-06-22",
	} {
		p, err := Within(in, "", "", now)
		if err != nil || p.String() != want {
			t.Errorf("%s: %v %q, want %q", in, err, p.String(), want)
		}
	}
}
