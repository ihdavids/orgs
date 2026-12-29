package orgpkgs

// orgs ledger's reports, dashboard, files of reports, budgets, invoices and
// the real tools (features.ledger). The arithmetic is the server's
// (internal/common/ledger); with -f it runs here on a file, no server.

import (
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/ihdavids/orgs/cmd/oc/commands"
	"github.com/ihdavids/orgs/internal/common/ledger"
)

type ledgerReportAnswer struct {
	Ok          bool
	Off         bool
	Msg         string
	Kind        string
	Title       string
	Source      string
	Period      string
	Commodity   string
	Value       string
	Commodities []string
	Report      interface{}
	Org         string
	Notes       []string
}

func (self *Ledger) reportParams(words []string) map[string]string {
	ps := map[string]string{"source": self.Source, "block": self.Block, "period": self.Period, "begin": self.Begin,
		"end": self.End, "account": strings.Join(words, " "), "interval": self.Interval, "value": self.Value,
		"commodity": self.Commodity, "whatif": self.WhatIf, "low": self.Low, "until": self.Until, "scenario": self.Scenario}
	if self.Reset {
		ps["reset"] = "t"
	}
	ps["method"], ps["yearstart"], ps["currencies"] = self.Method, self.YearStart, self.Currencies
	if self.LongTerm >= 0 {
		ps["longterm"] = strconv.Itoa(self.LongTerm)
	}
	if self.Wash != 0 {
		ps["wash"] = strconv.Itoa(self.Wash)
	}
	if self.Depth > 0 {
		ps["depth"] = strconv.Itoa(self.Depth)
	}
	if self.Real {
		ps["real"] = "t"
	}
	if self.Limit > 0 {
		ps["limit"] = strconv.Itoa(self.Limit)
	}
	for k, v := range ps {
		if v == "" {
			delete(ps, k)
		}
	}
	return ps
}

// report runs one of the reports: printed as a table (coloured on a
// terminal), -org as the org table, -json as the server's object.
func (self *Ledger) report(core *commands.Core, kind string, words []string) {
	k := ledger.NormReport(kind)
	if k == "" {
		names := []string{}
		for _, r := range ledger.Reports {
			names = append(names, r.Kind)
		}
		commands.Fail("no report %q: it is one of %s", kind, strings.Join(names, ", "))
	}
	if (k == "budget" || k == "envelopes" || k == "forecast") && self.New != "" {
		self.budgetNew(core, k)
		return
	}
	// A budget's columns are months; a terminal has room for one. Bare,
	// it is this month; over a longer period, one column for the whole.
	if k == "budget" && self.Interval == "" {
		if self.Period == "" && self.Begin == "" && self.End == "" {
			self.Period = "this month"
		} else {
			self.Interval = "none"
		}
	}
	if self.File != "" {
		j := self.localJournal()
		o := ledger.ReportOptions{Interval: ledger.NormInterval(self.Interval), Value: self.Value, Commodity: self.Commodity, Now: time.Now()}
		p, err := ledger.Within(self.Period, self.Begin, self.End, time.Now())
		if err != nil {
			commands.Fail("%v", err)
		}
		o.Filter = ledger.Filter{Period: p, Accounts: words, Depth: self.Depth, Real: self.Real}
		rep, lines, err := j.Report(k, o, ledger.ReportInputs{Limit: self.Limit})
		if err != nil {
			commands.Fail("%v", err)
		}
		if commands.RenderOne(rep, nil) {
			return
		}
		self.printReport(ledger.ReportTitle(k), p.String(), lines, nil)
		return
	}
	res, err := commands.SendReceiveGetErr[ledgerReportAnswer](core, "ledger/report/"+k, self.reportParams(words))
	if err != nil {
		commands.Fail("%v", err)
	}
	failIfOff(offAnswer{res.Ok, res.Off, res.Msg})
	if commands.RenderOne(res.Report, nil) {
		return
	}
	self.printReport(res.Title, res.Period, strings.Split(res.Org, "\n"), res.Notes)
}

func (self *Ledger) printReport(title, period string, lines []string, notes []string) {
	if self.Org {
		fmt.Println(strings.Join(lines, "\n"))
		return
	}
	head := title
	if period != "" {
		head += "  " + dim(period)
	}
	if commands.Colour() {
		head = commands.C(commands.AnsiBold) + title + commands.C(commands.AnsiReset)
		if period != "" {
			head += "  " + dim(period)
		}
	}
	fmt.Println(head)
	fmt.Println()
	fmt.Println(prettyOrgTable(lines))
	for _, n := range notes {
		fmt.Fprintln(os.Stderr, "note:", n)
	}
}

// prettyOrgTable draws an org table for a terminal: box rules, the header
// and *bold* rows bold, losses red, bars coloured. Lines that are not a
// table pass through.
func prettyOrgTable(lines []string) string {
	col := commands.Colour()
	c := commands.C
	out := []string{}
	header := true
	for _, l := range lines {
		t := strings.TrimSpace(l)
		if !strings.HasPrefix(t, "|") {
			out = append(out, l)
			continue
		}
		if strings.HasPrefix(t, "|-") {
			r := strings.NewReplacer("|", "", "-", "─", "+", "┼").Replace(t[1 : len(t)-1])
			out = append(out, " "+dim(r))
			header = false
			continue
		}
		cells := strings.Split(t[1:len(t)-1], "|")
		var b strings.Builder
		for i, cell := range cells {
			if i > 0 {
				b.WriteString(dim("│"))
			}
			inner, strong := unstar(cell)
			if !col {
				b.WriteString(inner)
				continue
			}
			s := strings.TrimSpace(inner)
			switch {
			case header:
				b.WriteString(c(commands.AnsiBold) + inner + c(commands.AnsiReset))
			case strings.ContainsAny(s, "█▏▎▍▌▋▊▉"):
				colr := commands.AnsiCyan
				if strings.HasSuffix(s, "over") {
					colr = commands.AnsiRed
				}
				b.WriteString(c(colr) + inner + c(commands.AnsiReset))
			case isLoss(s):
				pre := ""
				if strong {
					pre = c(commands.AnsiBold)
				}
				b.WriteString(pre + c(commands.AnsiRed) + inner + c(commands.AnsiReset))
			case strong:
				b.WriteString(c(commands.AnsiBold) + inner + c(commands.AnsiReset))
			case s == "overdue" || s == "stopped":
				b.WriteString(c(commands.AnsiRed) + inner + c(commands.AnsiReset))
			case s == "due" || s == "paid" || strings.HasPrefix(s, "+") && strings.HasSuffix(s, "%"):
				b.WriteString(c(commands.AnsiGreen) + inner + c(commands.AnsiReset))
			default:
				b.WriteString(inner)
			}
		}
		out = append(out, " "+b.String())
	}
	return strings.Join(out, "\n")
}

func looksNumeric(s string) bool {
	for _, r := range s {
		if r >= '0' && r <= '9' {
			return true
		}
	}
	return false
}

// unstar takes org's *bold* off a cell, keeping its width: the two stars
// become spaces on the side away from the text's alignment.
func unstar(cell string) (string, bool) {
	s := strings.TrimSpace(cell)
	if len(s) < 3 || !strings.HasPrefix(s, "*") || !strings.HasSuffix(s, "*") {
		return cell, false
	}
	lead := len(cell) - len(strings.TrimLeft(cell, " "))
	trail := len(cell) - len(strings.TrimRight(cell, " "))
	text := s[1 : len(s)-1]
	if lead > trail || isAmount(text) { // right aligned
		return strings.Repeat(" ", lead+2) + text + strings.Repeat(" ", trail), true
	}
	return strings.Repeat(" ", lead) + text + strings.Repeat(" ", trail+2), true
}

// isAmount is a cell of a number column: $1,200.00, -3.5%, 12 AAPL.
func isAmount(s string) bool {
	return looksNumeric(s) && !strings.ContainsAny(s, "█▏▎▍▌▋▊▉")
}

// isLoss is a negative amount: $-12.00, -12 EUR, -3.5%.
func isLoss(s string) bool {
	if !looksNumeric(s) {
		return false
	}
	at := strings.Index(s, "-")
	if at < 0 || at+1 >= len(s) {
		return false
	}
	next, _ := utf8.DecodeRuneInString(s[at+1:])
	return next >= '0' && next <= '9'
}

// localJournal reads -f here.
func (self *Ledger) localJournal() *ledger.Journal {
	abs, err := filepath.Abs(self.File)
	if err != nil {
		commands.Fail("%v", err)
	}
	b, err := os.ReadFile(abs)
	if err != nil {
		commands.Fail("%v", err)
	}
	root := filepath.Dir(abs)
	opt := ledger.Options{Now: time.Now(), Open: func(p string) (string, error) {
		if rel, err := filepath.Rel(root, p); err != nil || strings.HasPrefix(rel, "..") {
			return "", fmt.Errorf("%s is outside %s", p, root)
		}
		t, err := os.ReadFile(p)
		return string(t), err
	}}
	if strings.EqualFold(filepath.Ext(abs), ".org") {
		return ledger.Parse(ledger.Chunks(abs, ledger.OrgBlocks(string(b))), opt)
	}
	return ledger.ParseText(abs, string(b), opt)
}

// ---------------------------------------------------------------------------
// The dashboard
// ---------------------------------------------------------------------------

type ledgerDash struct {
	Ok          bool
	Off         bool
	Msg         string
	Commodity   string
	Today       string
	NetWorth    float64
	Assets      float64
	Liabilities float64
	Change30    float64
	ChangeYear  float64
	ChangeFrom  string
	Month       struct{ Label string; Income, Expenses, Savings, SavingsRate float64 }
	LastMonth   struct{ Label string; Income, Expenses, Savings, SavingsRate float64 }
	Year        struct{ Label string; Income, Expenses, Savings, SavingsRate float64 }
	Series      []ledger.WorthPoint
	TopExpenses []struct {
		Account     string
		Value, Share, Prev float64
	}
	Budget *struct {
		Budget, Actual, Pct, Elapsed float64
		Over                         []ledger.BudgetRow
	}
	Upcoming  []ledger.Recurring
	Holdings  *ledger.Holding
	Goals     []ledger.Goal
	Uncleared int
	Errors    int
	Warnings  int
	Last      string
}

// spark is a row of block heights for a series.
func spark(xs []float64) string {
	if len(xs) == 0 {
		return ""
	}
	lo, hi := xs[0], xs[0]
	for _, x := range xs {
		lo, hi = math.Min(lo, x), math.Max(hi, x)
	}
	bars := []rune("▁▂▃▄▅▆▇█")
	var b strings.Builder
	for _, x := range xs {
		i := 0
		if hi > lo {
			i = int((x - lo) / (hi - lo) * 7.999)
		}
		b.WriteRune(bars[i])
	}
	return b.String()
}

func (self *Ledger) dashboard(core *commands.Core) {
	ps := map[string]string{"source": self.Source, "commodity": self.Commodity, "value": self.Value}
	for k, v := range ps {
		if v == "" {
			delete(ps, k)
		}
	}
	d, err := commands.SendReceiveGetErr[ledgerDash](core, "ledger/dashboard", ps)
	if err != nil {
		commands.Fail("%v", err)
	}
	failIfOff(offAnswer{d.Ok, d.Off, d.Msg})
	if commands.RenderOne(d, nil) {
		return
	}
	st := ledger.Styles{}
	m := func(x float64) string { return st.Money(d.Commodity, x) }
	c := commands.C
	bold := func(s string) string { return c(commands.AnsiBold) + s + c(commands.AnsiReset) }
	signed := func(x float64) string {
		s := m(x)
		if x > 0 {
			s = "+" + s
		}
		if x < 0 {
			return c(commands.AnsiRed) + s + c(commands.AnsiReset)
		}
		return c(commands.AnsiGreen) + s + c(commands.AnsiReset)
	}
	nw := []float64{}
	for _, p := range d.Series {
		nw = append(nw, p.NetWorth)
	}
	fmt.Printf("%s  %s\n\n", bold("Finances"), dim(d.Today))
	since := "this year"
	if d.ChangeFrom != "" && !strings.HasSuffix(d.ChangeFrom, "-12-31") {
		since = "since " + d.ChangeFrom
	}
	fmt.Printf("  Net worth   %s   %s this month, %s %s\n", bold(m(d.NetWorth)), signed(d.Change30), signed(d.ChangeYear), since)
	fmt.Printf("              %s  %s\n", c(commands.AnsiCyan)+spark(nw)+c(commands.AnsiReset), dim("12 months"))
	fmt.Printf("  Assets      %s   Liabilities %s\n\n", m(d.Assets), m(d.Liabilities))
	row := func(label string, s struct{ Label string; Income, Expenses, Savings, SavingsRate float64 }) {
		fmt.Printf("  %-10s  in %s  out %s  kept %s  %s\n", s.Label, m(s.Income), m(s.Expenses), m(s.Savings), dim(fmt.Sprintf("%.0f%% saved", s.SavingsRate)))
		_ = label
	}
	row("month", d.Month)
	if d.LastMonth.Label != "" {
		row("last", d.LastMonth)
	}
	row("year", d.Year)
	if len(d.TopExpenses) > 0 {
		fmt.Printf("\n  %s\n", bold("Spending this month"))
		top := d.TopExpenses[0].Value
		for _, e := range d.TopExpenses {
			fmt.Printf("  %-28s %12s  %s%-20s%s %s\n", e.Account, m(e.Value), c(commands.AnsiCyan), ledger.Bar(e.Value, top, 20), c(commands.AnsiReset), dim(fmt.Sprintf("last month %s", m(e.Prev))))
		}
	}
	if d.Budget != nil {
		b := d.Budget
		colr := commands.AnsiGreen
		if b.Pct > b.Elapsed+5 {
			colr = commands.AnsiGold
		}
		if b.Pct > 100 {
			colr = commands.AnsiRed
		}
		fmt.Printf("\n  %s  %s of %s  %s%s%s  %.0f%% used, %.0f%% of the month gone\n", bold("Budget"), m(b.Actual), m(b.Budget),
			c(colr), ledger.Bar(b.Pct, 100, 20), c(commands.AnsiReset), b.Pct, b.Elapsed)
		for _, o := range b.Over {
			fmt.Printf("    %s over: %s of %s\n", c(commands.AnsiRed)+o.Account+c(commands.AnsiReset), o.Total.ActualText, o.Total.BudgetText)
		}
	}
	if len(d.Upcoming) > 0 {
		fmt.Printf("\n  %s\n", bold("Coming up"))
		for _, r := range d.Upcoming {
			st := r.Status
			if st == "overdue" {
				st = c(commands.AnsiRed) + st + c(commands.AnsiReset)
			}
			fmt.Printf("  %s  %-24s %12s  %s\n", r.Next, r.Payee, r.Text, st)
		}
	}
	if h := d.Holdings; h != nil {
		fmt.Printf("\n  %s  %s, cost %s, gain %s (%.1f%%), %.1f%% a year\n", bold("Investments"), m(h.Value), m(h.Cost), signed(h.Gain), h.GainPct, h.XIRR)
	}
	for _, g := range d.Goals {
		fmt.Printf("  %-20s %s%-20s%s %5.1f%%  %s of %s\n", g.Name, c(commands.AnsiCyan), ledger.Bar(g.Pct, 100, 20), c(commands.AnsiReset), g.Pct, m(g.Current), m(g.Target))
	}
	if d.Uncleared > 0 || d.Errors > 0 {
		fmt.Printf("\n  %s\n", dim(fmt.Sprintf("%d postings not cleared, %d errors, %d warnings; last transaction %s", d.Uncleared, d.Errors, d.Warnings, d.Last)))
	}
}

// ---------------------------------------------------------------------------
// Org files: a file of reports, a budget
// ---------------------------------------------------------------------------

func (self *Ledger) saveReports(core *commands.Core, words []string) {
	if len(words) == 0 {
		commands.Fail("name the org file to write: orgs ledger save finance/2026.org -period 2026")
	}
	req := map[string]interface{}{"File": words[0], "Source": self.Source, "Period": self.Period, "Interval": self.Interval,
		"Value": self.Value, "Commodity": self.Commodity, "Force": self.Force}
	if self.Kinds != "" {
		req["Kinds"] = strings.FieldsFunc(self.Kinds, func(r rune) bool { return r == ',' || r == ' ' })
	}
	self.writeOrgFile(core, "ledger/report/save", req)
}

func (self *Ledger) budgetNew(core *commands.Core, kind string) {
	req := map[string]interface{}{"File": self.New, "Source": self.Source, "Months": self.Months, "Depth": self.Depth,
		"Commodity": self.Commodity, "Force": self.Force, "Kind": kind}
	self.writeOrgFile(core, "ledger/budget/new", req)
}

type ledgerFileAnswer struct {
	Ok    bool
	Off   bool
	Msg   string
	File  string
	Name  string
	Text  string
	Items int
}

func (self *Ledger) writeOrgFile(core *commands.Core, path string, req map[string]interface{}) {
	if commands.DryRun {
		req["DryRun"] = true
		commands.DryRun = false
		defer func() { commands.DryRun = true }()
		res, err := commands.SendReceivePostErr[map[string]interface{}, ledgerFileAnswer](core, path, &req)
		if err != nil {
			commands.Fail("%v", err)
		}
		failIfOff(offAnswer{res.Ok, res.Off, res.Msg})
		fmt.Print(res.Text)
		return
	}
	res, err := commands.SendReceivePostErr[map[string]interface{}, ledgerFileAnswer](core, path, &req)
	if err != nil {
		commands.Fail("%v", err)
	}
	failIfOff(offAnswer{res.Ok, res.Off, res.Msg})
	if commands.RenderOne(res, nil) {
		return
	}
	commands.Wrote(res.Name, "")
}

// ---------------------------------------------------------------------------
// Invoices
// ---------------------------------------------------------------------------

type ledgerInvoiceList struct {
	Ok       bool
	Off      bool
	Msg      string
	Invoices []ledger.Invoice
	Summary  struct {
		Currency                                  string
		Outstanding, Overdue, PaidYear, Invoiced float64
		OverdueN, Drafts                          int
	}
	Next string
	File string
}

type ledgerActAnswer struct {
	Ok    bool
	Off   bool
	Msg   string
	Id    string
	File  string
	Name  string
	Line  int
	Text  string
	Lines []string
	Org   string
}

func (self *Ledger) invoice(core *commands.Core, words []string) {
	verb := "list"
	if len(words) > 0 {
		verb, words = strings.ToLower(words[0]), words[1:]
	}
	switch verb {
	case "list", "ls":
		self.invoiceList(core)
	case "new", "add":
		self.invoiceNew(core, words)
	case "post", "send", "sent":
		self.invoiceAct(core, "post", words, nil)
	case "paid", "pay":
		if self.Account == "" {
			commands.Fail("say where the money went: -account Assets:Bank")
		}
		self.invoiceAct(core, "paid", words, map[string]interface{}{"Account": self.Account, "Date": self.dateOr("")})
	case "void", "draft":
		self.invoiceAct(core, "status", words, map[string]interface{}{"Status": verb})
	case "show", "html", "open", "org":
		self.invoiceShow(core, verb, words)
	default:
		commands.Fail("orgs ledger invoice list | new CLIENT | post ID | paid ID -account A | void ID | show ID [-html out.html] | open ID")
	}
}

func (self *Ledger) dateOr(def string) string {
	if self.Date == "" {
		return def
	}
	return self.date(time.Now())
}

func (self *Ledger) invoiceList(core *commands.Core) {
	res, err := commands.SendReceiveGetErr[ledgerInvoiceList](core, "ledger/invoices", nil)
	if err != nil {
		commands.Fail("%v", err)
	}
	failIfOff(offAnswer{res.Ok, res.Off, res.Msg})
	if commands.Render(res.Invoices, nil) {
		return
	}
	if len(res.Invoices) == 0 {
		fmt.Println("No invoices yet: orgs ledger invoice new CLIENT -timesheet lastmonth")
		return
	}
	st := ledger.Styles{}
	rows := [][]string{{"Invoice", "Client", "Date", "Due", "Total", "Status"}, nil}
	for _, inv := range res.Invoices {
		rows = append(rows, []string{inv.Id, inv.Client, inv.Date, inv.Due, st.Money(inv.Currency, inv.Total), inv.Status})
	}
	s := res.Summary
	fmt.Println(prettyOrgTable(ledger.OrgTable(rows)))
	fmt.Printf("\n Outstanding %s", st.Money(s.Currency, s.Outstanding))
	if s.OverdueN > 0 {
		fmt.Printf(", %d overdue (%s)", s.OverdueN, st.Money(s.Currency, s.Overdue))
	}
	drafts := fmt.Sprintf("%d drafts", s.Drafts)
	if s.Drafts == 1 {
		drafts = "1 draft"
	}
	fmt.Printf("; paid this year %s; %s. Next number %s\n", st.Money(s.Currency, s.PaidYear), drafts, res.Next)
}

func (self *Ledger) invoiceNew(core *commands.Core, words []string) {
	if len(words) == 0 {
		commands.Fail("name the client: orgs ledger invoice new 'Acme Corp' -timesheet lastmonth")
	}
	req := map[string]interface{}{"Client": strings.Join(words, " "), "Tax": self.Tax, "DueDays": self.Due,
		"Date": self.dateOr(""), "File": self.Source}
	if self.Timesheet != "" {
		req["FromTimesheet"] = self.Timesheet
	}
	if self.Clock != "" || self.Tag != "" {
		fc := map[string]interface{}{"Rate": self.Rate, "Period": self.Period, "Tag": self.Tag}
		if self.Clock != "" {
			file, line := self.Clock, 0
			if at := strings.LastIndex(self.Clock, ":"); at > 0 {
				if n, err := strconv.Atoi(self.Clock[at+1:]); err == nil {
					file, line = self.Clock[:at], n
				}
			}
			fc["File"], fc["Line"] = file, line
		}
		req["FromClock"] = fc
	}
	for _, l := range self.lines {
		req["Lines"] = append(asLines(req["Lines"]), l)
	}
	if commands.DryRun {
		req["DryRun"] = true
	}
	commands.DryRun = false
	res, err := commands.SendReceivePostErr[map[string]interface{}, ledgerActAnswer](core, "ledger/invoice/new", &req)
	if err != nil {
		commands.Fail("%v", err)
	}
	failIfOff(offAnswer{res.Ok, res.Off, res.Msg})
	if commands.RenderOne(res, nil) {
		return
	}
	fmt.Println(res.Text)
	if req["DryRun"] == nil {
		commands.Wrote(fmt.Sprintf("%s:%d", res.Name, res.Line), res.Id)
	}
}

func asLines(x interface{}) []map[string]interface{} {
	if l, ok := x.([]map[string]interface{}); ok {
		return l
	}
	return nil
}

func (self *Ledger) invoiceAct(core *commands.Core, what string, words []string, extra map[string]interface{}) {
	if len(words) == 0 {
		commands.Fail("which invoice? orgs ledger invoices lists them")
	}
	req := map[string]interface{}{"Id": words[0], "Source": self.Source}
	for k, v := range extra {
		req[k] = v
	}
	if commands.DryRun {
		req["DryRun"] = true
		commands.DryRun = false
	}
	res, err := commands.SendReceivePostErr[map[string]interface{}, ledgerActAnswer](core, "ledger/invoice/"+what, &req)
	if err != nil {
		commands.Fail("%v", err)
	}
	failIfOff(offAnswer{res.Ok, res.Off, res.Msg})
	if commands.RenderOne(res, nil) {
		return
	}
	for _, l := range res.Lines {
		fmt.Println(colourLedgerLine(l))
	}
	if req["DryRun"] == nil {
		commands.Wrote(words[0], what)
	}
}

func (self *Ledger) invoiceShow(core *commands.Core, verb string, words []string) {
	if len(words) == 0 {
		commands.Fail("which invoice? orgs ledger invoices lists them")
	}
	id := words[0]
	if verb == "org" {
		res, err := commands.SendReceiveGetErr[ledgerActAnswer](core, "ledger/invoice", map[string]string{"id": id, "format": "org"})
		if err != nil {
			commands.Fail("%v", err)
		}
		failIfOff(offAnswer{res.Ok, res.Off, res.Msg})
		fmt.Println(res.Org)
		return
	}
	if verb == "show" && self.Html == "" {
		res, err := commands.SendReceiveGetErr[struct {
			Ok      bool
			Off     bool
			Msg     string
			Invoice ledger.Invoice
		}](core, "ledger/invoice", map[string]string{"id": id})
		if err != nil {
			commands.Fail("%v", err)
		}
		failIfOff(offAnswer{res.Ok, res.Off, res.Msg})
		if commands.RenderOne(res.Invoice, nil) {
			return
		}
		inv := res.Invoice
		st := ledger.Styles{}
		fmt.Printf("%s  %s  %s\n%s  due %s\n\n", inv.Id, inv.Client, inv.Status, inv.Date, inv.Due)
		rows := [][]string{{"Description", "Qty", "Rate", "Amount"}, nil}
		for _, l := range inv.Lines {
			rows = append(rows, []string{l.Description, strconv.FormatFloat(l.Qty, 'f', -1, 64), st.Money(inv.Currency, l.Rate), st.Money(inv.Currency, l.Amount)})
		}
		rows = append(rows, nil, []string{"Subtotal", "", "", st.Money(inv.Currency, inv.Subtotal)})
		for _, x := range inv.Taxes {
			rows = append(rows, []string{fmt.Sprintf("%s %g%%", x.Name, x.Rate), "", "", st.Money(inv.Currency, x.Amount)})
		}
		rows = append(rows, []string{"*Total*", "", "", "*" + st.Money(inv.Currency, inv.Total) + "*"})
		fmt.Println(prettyOrgTable(ledger.OrgTable(rows)))
		return
	}
	// The page, from the server.
	b, _, code, err := core.Rest.GetRaw("ledger/invoice", map[string]string{"id": id, "format": "html"})
	if err != nil {
		commands.Fail("%v", err)
	}
	if code >= 400 {
		commands.Fail("%s", strings.TrimSpace(string(b)))
	}
	if strings.HasPrefix(strings.TrimSpace(string(b)), "{") {
		commands.Fail("%s", strings.TrimSpace(string(b)))
	}
	out := self.Html
	if out == "" {
		f, err := os.CreateTemp("", "invoice-*.html")
		if err != nil {
			commands.Fail("%v", err)
		}
		out = f.Name()
		f.Close()
	}
	if err := os.WriteFile(out, b, 0644); err != nil {
		commands.Fail("%v", err)
	}
	if verb == "open" || self.Html == "" {
		openPage(out)
	}
	commands.Wrote(out, "print it from the browser to save a PDF")
}

func openPage(path string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", path)
	case "windows":
		cmd = exec.Command("cmd", "/c", "start", "", path)
	default:
		cmd = exec.Command("xdg-open", path)
	}
	cmd.Start()
}

// ---------------------------------------------------------------------------
// The real tools
// ---------------------------------------------------------------------------

func (self *Ledger) tools(core *commands.Core) {
	res, err := commands.SendReceiveGetErr[struct {
		Ok    bool
		Off   bool
		Msg   string
		Tools []struct {
			Name      string
			Installed bool
			Version   string
			Commands  []string
		}
	}](core, "ledger/tools", nil)
	if err != nil {
		commands.Fail("%v", err)
	}
	failIfOff(offAnswer{res.Ok, res.Off, res.Msg})
	if commands.Render(res.Tools, nil) {
		return
	}
	for _, t := range res.Tools {
		state := dim("not installed on the server")
		if t.Installed {
			state = t.Version
		}
		fmt.Printf("%-11s %s\n", t.Name, state)
	}
}

func (self *Ledger) run(core *commands.Core, words []string) {
	if len(words) < 2 {
		commands.Fail("orgs ledger run hledger bs -M   (or ledger …, bean-query 'SELECT …')")
	}
	req := map[string]interface{}{"Program": words[0], "Args": words[1:], "Source": self.Source, "Block": self.Block}
	commands.DryRun = false
	res, err := commands.SendReceivePostErr[map[string]interface{}, struct {
		Ok     bool
		Off    bool
		Msg    string
		Output string
		Took   string
	}](core, "ledger/cli", &req)
	if err != nil {
		commands.Fail("%v", err)
	}
	if !res.Ok {
		fmt.Print(res.Output)
	}
	failIfOff(offAnswer{res.Ok, res.Off, res.Msg})
	fmt.Print(res.Output)
}

// reportWords are the first words that name a report rather than a verb.
func reportWord(w string) bool {
	k := ledger.NormReport(w)
	if k == "" {
		return false
	}
	switch strings.ToLower(w) {
	case "payees", "accounts", "balance", "bal", "notes":
		return false
	}
	return true
}


func (self *Ledger) listReports() {
	if commands.Render(ledger.Reports, nil) {
		return
	}
	for _, r := range ledger.Reports {
		fmt.Printf("%-20s %s  %s\n", r.Kind, r.Title, dim(strings.Join(r.Aliases, " ")))
	}
}
