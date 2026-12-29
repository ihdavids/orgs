package ledger

import (
	"fmt"
	"strings"
	"time"
)

// Reports is every report there is, by its name: what /ledger/report/{kind},
// the dynamic block's :report and the CLI's `orgs ledger report KIND` take.
var Reports = []struct {
	Kind, Title, About string
	Aliases            []string
}{
	{"income", "Income Statement", "income and expenses over the period, by interval, with net income (hledger is)", []string{"is", "incomestatement", "income-statement", "pnl", "profit"}},
	{"balancesheet", "Balance Sheet", "assets and liabilities at each interval's end, with net worth (hledger bs)", []string{"bs", "balance-sheet", "sheet"}},
	{"balancesheet-equity", "Balance Sheet with Equity", "the balance sheet with equity (hledger bse)", []string{"bse", "balancesheetequity"}},
	{"cashflow", "Cash Flow", "how the cash accounts changed (hledger cf)", []string{"cf", "cash", "cash-flow"}},
	{"trial", "Trial Balance", "every account's balance at cost; the total is zero when the books balance", []string{"trialbalance", "trial-balance", "tb"}},
	{"networth", "Net Worth", "assets, liabilities, net worth, invested and gains over time, with income, spending and savings rate", []string{"nw", "net-worth", "worth"}},
	{"holdings", "Holdings", "what each account holds: units, average cost, price, value, gains, XIRR, weight", []string{"portfolio", "investments", "roi"}},
	{"lots", "Lots", "each lot held: when bought, what it cost, its value and unrealised gain; average cost pools", []string{"tax-lots", "taxlots", "openlots", "open-lots"}},
	{"gains", "Realised Gains", "gains lot by lot by tax year, short and long term, wash sales flagged (Schedule D / 8949, Schedule 3)", []string{"realised", "realized", "capital-gains", "capitalgains", "8949", "schedule-d"}},
	{"investment-income", "Investment Income", "dividends, interest and distributions by tax year, with tax withheld", []string{"dividends", "investmentincome", "interest"}},
	{"currencies", "Currencies", "net worth and every balance in several currencies at once", []string{"multicurrency", "multi-currency", "fx"}},
	{"allocation", "Allocation", "the holdings by commodity, as shares of the whole", []string{"alloc"}},
	{"budget", "Budget", "budget against actual by interval, from ~ entries, custom \"budget\" and org budget tables", []string{"budgets"}},
	{"flow", "Where the Money Went", "income through to spending and savings, for a Sankey diagram", []string{"sankey", "flows"}},
	{"calendar", "Spending Calendar", "what each day spent, for a heat map", []string{"daily", "heatmap"}},
	{"payees", "Top Payees", "who the money went to, most first", []string{"top", "toppayees", "top-payees"}},
	{"recurring", "Recurring", "payments that come round on a schedule, and when each is next due", []string{"subscriptions", "bills"}},
	{"goals", "Goals", "savings goals from an org goals table, with progress and pace", []string{"goal"}},
	{"commodities", "Commodities", "each priced commodity: latest price, change, history", []string{"prices", "pricedb"}},
	{"events", "Events", "beancount events, notes and documents", []string{"notes", "documents"}},
	{"forecast", "Forecast", "the cash accounts ahead from ~ entries and recurring payments: monthly balances, lowest points, overdraft and low-balance alerts, what-if scenarios, goals", []string{"cashforecast", "cash-forecast", "projection", "whatif", "what-if"}},
	{"envelopes", "Envelopes", "envelope budgeting from an org table: assigned, spent and available per envelope a month, rolled over, with to be assigned", []string{"envelope", "ynab", "zerobased", "zero-based"}},
	{"stats", "Statistics", "what the journal holds (hledger stats)", []string{"statistics"}},
}

// NormReport is a report's kind from any of its names; "" for none.
func NormReport(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	for _, r := range Reports {
		if s == r.Kind {
			return r.Kind
		}
		for _, a := range r.Aliases {
			if s == a {
				return r.Kind
			}
		}
	}
	return ""
}

// ReportTitle is a kind's title.
func ReportTitle(kind string) string {
	for _, r := range Reports {
		if r.Kind == kind {
			return r.Title
		}
	}
	return kind
}

// ReportInputs is what some reports read besides the journal: budget items
// from org tables, goals from an org goals table.
type ReportInputs struct {
	Budget []BudgetItem
	Goals  []Goal
	Limit  int // payees: how many
	// envelopes: an org table of what each envelope was given a month.
	Envelopes     []EnvelopeAssign
	EnvelopeReset bool
	// forecast: what-if changes, low-balance lines, how far, which accounts.
	Scenario     []ForecastAdjust
	ScenarioName string
	Low          []ForecastLow
	Until        time.Time
	Cash         []string
	NoPayoffs    bool // forecast: leave cards unpaid
	// lots, gains, investment-income: the method and tax rules (nil:
	// NewLotOptions, FIFO, long term after a year, 30-day wash sales).
	Lots *LotOptions
	// currencies: the currencies to show (none: the operating ones).
	Currencies []string
}

// Report runs one report: the result for a client (JSON) and the same as
// org lines.
func (j *Journal) Report(kind string, o ReportOptions, in ReportInputs) (interface{}, []string, error) {
	if o.Now.IsZero() {
		o.Now = time.Now()
	}
	k := NormReport(kind)
	switch k {
	case "income":
		st, err := j.IncomeStatement(o)
		if err != nil {
			return nil, nil, err
		}
		return st, st.OrgLines(), nil
	case "balancesheet", "balancesheet-equity":
		st, err := j.BalanceSheet(o, k == "balancesheet-equity")
		if err != nil {
			return nil, nil, err
		}
		return st, st.OrgLines(), nil
	case "cashflow":
		st, err := j.CashFlow(o)
		if err != nil {
			return nil, nil, err
		}
		return st, st.OrgLines(), nil
	case "trial":
		st, err := j.TrialBalance(o)
		if err != nil {
			return nil, nil, err
		}
		return st, st.OrgLines(), nil
	case "networth":
		nw, err := j.NetWorth(o)
		if err != nil {
			return nil, nil, err
		}
		return nw, j.NetWorthOrg(nw), nil
	case "holdings", "allocation":
		h, err := j.Holdings(o)
		if err != nil {
			return nil, nil, err
		}
		if k == "allocation" {
			return h, j.AllocationOrg(h), nil
		}
		return h, j.HoldingsOrg(h), nil
	case "lots", "gains", "investment-income":
		lo := NewLotOptions(o)
		if in.Lots != nil {
			lo = *in.Lots
			lo.ReportOptions = o
		}
		if k == "investment-income" {
			r, err := j.InvestmentIncome(lo)
			if err != nil {
				return nil, nil, err
			}
			return r, j.InvestmentIncomeOrg(r), nil
		}
		r, err := j.Lots(lo)
		if err != nil {
			return nil, nil, err
		}
		if k == "gains" {
			return r, j.GainsOrg(r), nil
		}
		return r, j.LotsOrg(r), nil
	case "currencies":
		r, err := j.CurrencySummary(o, in.Currencies)
		if err != nil {
			return nil, nil, err
		}
		return r, j.CurrencySummaryOrg(r), nil
	case "forecast":
		f, err := j.Forecast(ForecastOptions{Now: o.Now, Until: in.Until, Value: o.Value, Commodity: o.Commodity,
			Cash: in.Cash, Low: in.Low, Scenario: in.Scenario, ScenarioName: in.ScenarioName, Goals: in.Goals, NoPayoffs: in.NoPayoffs})
		if err != nil {
			return nil, nil, err
		}
		return f, j.ForecastOrg(f), nil
	case "envelopes":
		if len(in.Envelopes) == 0 {
			return &EnvelopeReport{}, []string{"No envelopes yet: add an org table named envelopes, headed | Envelope | 2026-01 | 2026-02 | ... |, with what each envelope was given a month (orgs ledger envelopes -new)."}, nil
		}
		r, err := j.Envelopes(o, in.Envelopes, o.Now, EnvelopeOptions{ResetNegative: in.EnvelopeReset})
		if err != nil {
			return nil, nil, err
		}
		return r, j.EnvelopesOrg(r), nil
	case "budget":
		items := append(j.BudgetItems(o.Now), in.Budget...)
		b, err := j.Budget(o, items)
		if err != nil {
			return nil, nil, err
		}
		if len(items) == 0 {
			return b, []string{"No budget yet: add ~ monthly entries, custom \"budget\" lines, or an org table named budget (orgs ledger budget -new)."}, nil
		}
		return b, j.BudgetOrg(b), nil
	case "flow":
		f, err := j.Flow(o)
		if err != nil {
			return nil, nil, err
		}
		return f, j.FlowOrg(f), nil
	case "calendar":
		d, err := j.Daily(o)
		if err != nil {
			return nil, nil, err
		}
		rows := [][]string{{"Date", "Spent", "Top payee", ""}, nil}
		top := 0.0
		for _, x := range d {
			if x.Value > top {
				top = x.Value
			}
		}
		v := NewValuer(j, o.Value, o.Commodity)
		for _, x := range d {
			rows = append(rows, []string{x.Date, j.money(v.Commodity, x.Value), x.Top, Bar(x.Value, top, 20)})
		}
		return d, OrgTable(rows), nil
	case "payees":
		limit := in.Limit
		if limit <= 0 {
			limit = 25
		}
		ps, err := j.TopPayees(o, limit)
		if err != nil {
			return nil, nil, err
		}
		return ps, j.PayeesOrg(ps, NewValuer(j, o.Value, o.Commodity).Commodity), nil
	case "recurring":
		rs, err := j.FindRecurring(o)
		if err != nil {
			return nil, nil, err
		}
		return rs, j.RecurringOrg(rs, NewValuer(j, o.Value, o.Commodity).Commodity), nil
	case "goals":
		gs := j.GoalProgress(in.Goals, o.Now, o.Commodity)
		if len(gs) == 0 {
			return gs, []string{"No goals yet: add an org table named goals with Goal, Target, Accounts and By columns."}, nil
		}
		return gs, j.GoalsOrg(gs), nil
	case "commodities":
		cs := j.CommodityPrices(o)
		return cs, j.CommoditiesOrg(cs), nil
	case "events":
		es := j.Events()
		return es, EventsOrg(es), nil
	case "stats":
		s := j.Statistics(o.Now)
		return s, StatsOrg(s), nil
	}
	names := []string{}
	for _, r := range Reports {
		names = append(names, r.Kind)
	}
	return nil, nil, fmt.Errorf("no report %q: it is one of %s", kind, strings.Join(names, ", "))
}

// LooksLikeQuery says whether words are a query (SELECT, BALANCES,
// JOURNAL, PRINT, RUN) rather than ledger's report words.
func LooksLikeQuery(s string) bool {
	w := strings.ToUpper(strings.TrimSpace(s))
	for _, k := range []string{"SELECT ", "SELECT\n", "BALANCES", "JOURNAL", "PRINT", "RUN "} {
		if strings.HasPrefix(w, k) {
			return true
		}
	}
	return false
}
