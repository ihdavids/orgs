package orgpkgs

// ledger-mode / ob-ledger / beancount-mode from the command line
// (features.ledger): ledger, hledger and beancount journals.
//
//	orgs ledger                                  balance of every source, as ledger bal prints it
//	orgs ledger bal -source money.org -depth 2   one source, two levels deep
//	orgs ledger reg ^Assets:Bank -period 'last month'
//	orgs ledger monthly Expenses -depth 2 -period 'this year'
//	orgs ledger check                            problems, file:line; exits 1 on an error
//	orgs ledger sources                          the journals there are
//	orgs ledger -f money.ledger bal              read a file here, no server needed
//	orgs ledger add Safeway 45.10 groceries      write a transaction (payee, amount, what for)
//	orgs ledger add Safeway 45.10 groc from visa paid from Liabilities:Visa
//	orgs ledger add Safeway                      the payee's last transaction again, today
//	orgs ledger add                              asked for each part, hledger add's way
//	orgs ledger tx safeway -period 'this year'   transactions, newest first
//	orgs ledger import bank.csv -account chq     a bank export: review, then add
//	orgs ledger import december.ofx              OFX/QFX/QBO or CAMT too; the account by its number
//	orgs ledger rules                            the rules files, and learn one: rules learn 'SAFEWAY' groceries
//	orgs ledger docs chq                         receipts and statements kept with the books
//	orgs ledger attach receipt.jpg -to home.ledger:212   file it and link it from the transaction
//	orgs ledger reconcile chq -statement 1234.56 tick uncleared postings off a statement
//	orgs ledger clear home.ledger:212            mark cleared (-status '!' or none)
//	orgs ledger accounts | payees                what entry completes from
//	orgs ledger dashboard                        net worth, this month, budget, bills, goals
//	orgs ledger is -p 2026 -i quarter            income statement (bs, bse, cf, trial too)
//	orgs ledger networth | holdings | allocation  over time, at the day's prices
//	orgs ledger budget                           this month against the budget
//	orgs ledger recurring | payees -p 2026 | flow | calendar | goals | stats
//	orgs ledger report                           every report and its other names
//	orgs ledger is -org                          the org table, to paste or keep
//	orgs ledger save finance/2026.org -p 2026    an org file of reports, to export
//	orgs ledger budget -new finance/budget.org   a budget file to start from
//	orgs ledger invoices                         invoices kept in org, owed, overdue
//	orgs ledger invoice new acme -timesheet lastmonth
//	orgs ledger invoice post|paid|void|show|open INV-2026-004
//	orgs ledger forecast -low 500                the cash accounts a year ahead, with warnings
//	orgs ledger forecast -whatif 'scale Expenses:Food -10% from 2027-01'
//	orgs ledger envelopes                        envelope budgeting from an envelopes table
//	orgs ledger envelopes -new envelopes.org     start one from the budget (forecast -new: a what-if file)
//	orgs ledger lots | gains -p 2026 -method average   lot by lot, realised by tax year
//	orgs ledger investment-income -p 2026        dividends and interest, tax withheld
//	orgs ledger currencies -currencies CAD,USD   every balance in several currencies
//	orgs ledger prices fetch -dry-run            prices for what you hold (ledger.prices sources only)
//	orgs ledger query "SELECT account, sum(position) WHERE year = 2026 GROUP BY 1"
//	orgs ledger query ls | query -saved food     saved queries; -save NAME keeps one
//	orgs ledger tools                            ledger, hledger, bean-query on the server
//	orgs ledger run hledger bs -M                one of them over the journal
//
// Every write goes in the target file's own syntax (ledger, hledger or
// beancount) and layout, in date order; -source picks the file (or org
// file, -block its source block), -create -dialect beancount makes one.
// Words after the report are account regular expressions (any may match;
// `not X` leaves X out). -block reads one source block alone, as ob-ledger
// runs it.

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/ihdavids/orgs/cmd/oc/commands"
	"github.com/ihdavids/orgs/internal/common/ledger"
)

type Ledger struct {
	base
	Source string
	Block  string
	Period string
	Begin  string
	End    string
	Depth  int
	Real   bool
	Flat   bool
	File   string

	// add, tx, import, reconcile, clear
	Date      string
	Status    string
	Note      string
	Tags      string
	Create    bool
	Dialect   string
	Rules     string
	Account   string
	Statement string
	Limit     int
	Yes       bool
	All       bool

	// Reports, files and invoices (ledgerreports.go).
	Interval  string
	Value     string
	Commodity string
	Org       bool
	New       string
	Months    int
	Force     bool
	Kinds     string
	Tax       string
	Due       int
	Timesheet string
	Clock     string
	Tag       string
	Rate      float64
	Html      string
	Pick      int
	Sort      bool
	Payee     string
	To        string
	Key       string
	// lots, gains, investment-income, currencies, query, prices
	Method     string
	YearStart  string
	LongTerm   int
	Wash       int
	Currencies string
	Saved      string
	Csv        bool
	Save       string
	From       string
	WhatIf    string
	Low       string
	Until     string
	Scenario  string
	Reset     bool
	lines     []map[string]interface{}
}

func (self *Ledger) SetupParameters(fset *flag.FlagSet) {
	self.fset = fset
	fset.StringVar(&self.Source, "source", "", "a source: money.org, books.ledger (orgs ledger sources lists them); every one when not given")
	fset.StringVar(&self.Block, "block", "", "one ledger block of an org source alone: its index from 0, its #+NAME: or line:N")
	fset.StringVar(&self.Period, "period", "", "the period: this month, last year, 2026, 2026-11, q3, from 2026-01-01 to 2026-04-01")
	fset.StringVar(&self.Period, "p", "", "the period (as -period)")
	fset.StringVar(&self.Begin, "begin", "", "from this day (or month, year)")
	fset.StringVar(&self.End, "end", "", "before this day (or month, year)")
	fset.IntVar(&self.Depth, "depth", 0, "fold accounts below this depth into their parent")
	fset.BoolVar(&self.Real, "real", false, "only real postings, no virtual ones")
	fset.BoolVar(&self.Flat, "flat", false, "bal: full account names, no tree")
	fset.StringVar(&self.File, "f", "", "read this journal or org file here instead of asking the server")
	fset.StringVar(&self.Date, "date", "", "add: the day (today, yesterday, fri, -2d, 2026-12-20); today when not given")
	fset.StringVar(&self.Status, "status", "", "add: cleared, pending or none; tx: cleared, pending, uncleared; clear: *, !, none or toggle")
	fset.StringVar(&self.Note, "note", "", "add: a note on the transaction")
	fset.StringVar(&self.Tags, "tags", "", "add: tags, comma separated")
	fset.BoolVar(&self.Create, "create", false, "add, import: make -source when it does not exist (a .ledger, .journal or .beancount file)")
	fset.StringVar(&self.Dialect, "dialect", "", "with -create: ledger (the default), hledger or beancount")
	fset.StringVar(&self.Rules, "rules", "", "import: an hledger CSV rules file (FILE.csv.rules beside the CSV is used when there is one)")
	fset.StringVar(&self.Account, "account", "", "import: the account the CSV is a statement of; tx: only this account's transactions")
	fset.StringVar(&self.Statement, "statement", "", "reconcile: the statement's closing balance, to check the ticks against")
	fset.IntVar(&self.Limit, "limit", 0, "tx: at most this many (40)")
	fset.BoolVar(&self.Yes, "yes", false, "add, import: write without asking")
	fset.BoolVar(&self.All, "all", false, "import: rows that look already written too")
	fset.StringVar(&self.Interval, "interval", "", "reports: a column per day, week, month, quarter or year")
	fset.StringVar(&self.Interval, "i", "", "reports: the column interval (as -interval)")
	fset.StringVar(&self.Value, "value", "", "reports: units, cost or market (market when there are prices)")
	fset.StringVar(&self.Commodity, "commodity", "", "reports: the commodity to value in (the journal's main one)")
	fset.BoolVar(&self.Org, "org", false, "reports: print the org table, to paste or pipe into a file")
	fset.StringVar(&self.New, "new", "", "budget, envelopes, forecast: start an org file of that kind here, filled in from the books")
	fset.IntVar(&self.Months, "months", 6, "budget -new: months of spending to suggest from")
	fset.BoolVar(&self.Force, "force", false, "save, budget -new: replace a file that exists")
	fset.StringVar(&self.Kinds, "kinds", "", "save: the reports to put in the file, comma separated (a sensible set)")
	fset.StringVar(&self.Tax, "tax", "", "invoice new: taxes, as 'GST 5%, PST 7%' (the invoice settings')")
	fset.IntVar(&self.Due, "due", 0, "invoice new: days to pay (the settings', else 30)")
	fset.StringVar(&self.Timesheet, "timesheet", "", "invoice new: bill the client's clocked time over this range (lastmonth, 2026-11, thisweek)")
	fset.StringVar(&self.Clock, "clock", "", "invoice new: bill the clocked time under this heading, FILE:LINE")
	fset.StringVar(&self.Tag, "tag", "", "invoice new: bill the clocked time on headings with this tag")
	fset.Float64Var(&self.Rate, "rate", 0, "invoice new: the hourly rate for -clock/-tag time")
	fset.StringVar(&self.Html, "html", "", "invoice show: write the printable page here")
	fset.IntVar(&self.Pick, "pick", 0, "import: which statement of a file with several (from 0)")
	fset.BoolVar(&self.Sort, "sort", false, "import: ask for the account of each row nothing categorised")
	fset.StringVar(&self.Payee, "payee", "", "rules learn: the payee the rule writes")
	fset.StringVar(&self.To, "to", "", "attach: the transaction, FILE:LINE (as tx -json gives them)")
	fset.StringVar(&self.WhatIf, "whatif", "", "forecast: what-if changes, ; apart: 'scale Expenses:Food -10% from 2027-01; once Expenses:Car $5000 on 2027-03-01; stop Netflix'")
	fset.StringVar(&self.Low, "low", "", "forecast: warn below this ($500, or 'Assets:Bank:Chequing $500, Assets:Savings $2000')")
	fset.StringVar(&self.Until, "until", "", "forecast: how far ahead (a day, or a period: 2027, next 6 months); a year when not given")
	fset.StringVar(&self.Scenario, "scenario", "", "forecast: a what-if table's #+NAME: (its first column holds the changes)")
	fset.BoolVar(&self.Reset, "reset", false, "envelopes: overspending starts the next month at zero, YNAB's way, instead of carrying over")
	fset.StringVar(&self.Key, "key", "", "attach: document (the default), receipt or statement")
	fset.StringVar(&self.Method, "method", "", "lots, gains: fifo, lifo, hifo, average (Canada's adjusted cost base) or specific (the settings', else fifo)")
	fset.StringVar(&self.YearStart, "yearstart", "", "gains, investment-income: the day the tax year starts, MM-DD (the UK's is 04-06)")
	fset.IntVar(&self.LongTerm, "longterm", -1, "gains: days held before a gain is long term (365; 0 for no split)")
	fset.IntVar(&self.Wash, "wash", 0, "gains: days either side of a loss a purchase makes it a wash sale (30; -1 for none)")
	fset.StringVar(&self.Currencies, "currencies", "", "currencies: the currencies to show, comma separated (CAD,USD,EUR)")
	fset.StringVar(&self.Saved, "saved", "", "query: run a saved query by name (query ls lists them)")
	fset.BoolVar(&self.Csv, "csv", false, "query: print csv")
	fset.StringVar(&self.Save, "save", "", "query: keep the query under this name (a bql block in queries.org)")
	fset.StringVar(&self.From, "from", "", "prices fetch: from this day (the last 30 days when not given)")
}

type ledgerAnswer struct {
	Ok           bool
	Off          bool
	Msg          string
	Source       string
	Period       string
	Text         string
	Problems     []ledger.Problem
	Rows         []map[string]interface{}
	Total        []ledger.Amt
	Months       []string
	Series       []ledger.Series
	Sources      []map[string]interface{}
	Transactions int
}

func (self *Ledger) Exec(core *commands.Core) {
	// run hands the rest of the line to the tool as it is: its flags are
	// not ours (orgs ledger -source books.ledger run hledger bs -M).
	if a := self.fset.Args(); len(a) > 0 && a[0] == "run" {
		self.run(core, a[1:])
		return
	}
	words := commands.FreeArgs(self.fset)
	report := "bal"
	if len(words) > 0 {
		switch strings.ToLower(words[0]) {
		case "bal", "balance", "b":
			report, words = "balance", words[1:]
		case "reg", "register", "r":
			report, words = "register", words[1:]
		case "monthly", "month", "m":
			report, words = "monthly", words[1:]
		case "check", "sources":
			report, words = strings.ToLower(words[0]), words[1:]
		case "add", "a", "new":
			self.add(core, words[1:])
			return
		case "tx", "txns", "transactions", "journal", "j":
			self.txList(core, words[1:])
			return
		case "import":
			self.importBank(core, words[1:])
			return
		case "rules":
			self.rules(core, words[1:])
			return
		case "docs", "documents", "receipts":
			self.docs(core, words[1:])
			return
		case "attach":
			self.attach(core, words[1:])
			return
		case "reconcile", "rec":
			self.reconcile(core, words[1:])
			return
		case "clear":
			self.clear(core, words[1:])
			return
		case "accounts", "payees":
			if strings.ToLower(words[0]) == "payees" && (self.Period != "" || self.Limit > 0) {
				self.report(core, "payees", words[1:])
				return
			}
			self.names(core, strings.ToLower(words[0]), words[1:])
			return
		case "report", "reports", "rep":
			if len(words) < 2 {
				self.listReports()
				return
			}
			self.report(core, words[1], words[2:])
			return
		case "dashboard", "dash", "overview":
			self.dashboard(core)
			return
		case "save":
			self.saveReports(core, words[1:])
			return
		case "invoice", "invoices", "inv":
			self.invoice(core, words[1:])
			return
		case "run":
			self.run(core, words[1:])
			return
		case "tools":
			self.tools(core)
			return
		case "query", "q", "bql", "select":
			if strings.EqualFold(words[0], "select") {
				self.query(core, words)
			} else {
				self.query(core, words[1:])
			}
			return
		case "prices", "price":
			self.prices(core, words[1:])
			return
		default:
			if reportWord(words[0]) {
				self.report(core, words[0], words[1:])
				return
			}
			report = "balance"
		}
	} else {
		report = "balance"
	}
	if self.File != "" {
		self.local(report, words)
		return
	}
	ps := map[string]string{"source": self.Source, "block": self.Block, "period": self.Period,
		"begin": self.Begin, "end": self.End, "account": strings.Join(words, " ")}
	if self.Depth > 0 {
		ps["depth"] = strconv.Itoa(self.Depth)
	}
	if self.Real {
		ps["real"] = "t"
	}
	if self.Flat {
		ps["flat"] = "t"
	}
	for k, v := range ps {
		if v == "" {
			delete(ps, k)
		}
	}
	res, err := commands.SendReceiveGetErr[ledgerAnswer](core, "ledger/"+report, ps)
	if err != nil {
		commands.Fail("%v", err)
	}
	failIfOff(offAnswer{res.Ok, res.Off, res.Msg})
	switch report {
	case "sources":
		commands.Render(res.Sources, func() {
			for _, s := range res.Sources {
				line := fmt.Sprintf("%-30v %5v transactions", s["Name"], s["Transactions"])
				if f, l := s["First"], s["Last"]; f != nil {
					line += dim(fmt.Sprintf("  %v .. %v", f, l))
				}
				if n, _ := s["Errors"].(float64); n > 0 {
					line += commands.C(commands.AnsiRed) + fmt.Sprintf("  %v errors", n) + commands.C(commands.AnsiReset)
				}
				if b, ok := s["Blocks"].([]interface{}); ok && len(b) > 0 {
					line += dim(fmt.Sprintf("  %d blocks", len(b)))
				}
				if inc, _ := s["IncludedBy"].(string); inc != "" {
					line += dim("  included by " + inc)
				}
				fmt.Println(line)
			}
		})
	case "check":
		showProblems(res.Problems, res.Transactions)
		exitOnErrors(res.Problems)
	case "monthly":
		commands.RenderOne(struct {
			Months []string
			Series []ledger.Series
		}{res.Months, res.Series}, func() {
			fmt.Print(res.Text)
			warnProblems(res.Problems)
		})
	default:
		commands.Render(res.Rows, func() {
			fmt.Print(res.Text)
			warnProblems(res.Problems)
		})
	}
}

// showProblems is check's answer: -format quickfix as file:line:col, -json
// the problems, else one coloured line each.
func showProblems(ps []ledger.Problem, txs int) {
	diags := []commands.Diagnostic{}
	for _, p := range ps {
		diags = append(diags, commands.Diagnostic{File: p.File, Line: p.Line, Col: 1, Severity: p.Severity, Rule: "ledger", Msg: p.Msg})
	}
	if commands.QuickfixFormat() {
		commands.RenderDiagnostics(diags, nil)
		return
	}
	commands.Render(ps, func() { printProblems(ps, txs) })
}

func printProblems(ps []ledger.Problem, txs int) {
	if len(ps) == 0 {
		fmt.Printf("%d transactions, no problems\n", txs)
		return
	}
	for _, p := range ps {
		col := commands.AnsiGold
		if p.Severity == "error" {
			col = commands.AnsiRed
		}
		fmt.Printf("%s:%d: %s%s%s: %s\n", p.File, p.Line, commands.C(col), p.Severity, commands.C(commands.AnsiReset), p.Msg)
	}
}

// Problems under a report go to stderr: the report is the answer.
func warnProblems(ps []ledger.Problem) {
	errs := 0
	for _, p := range ps {
		if p.Severity == "error" {
			errs++
		}
	}
	if errs > 0 {
		fmt.Fprintf(os.Stderr, "%d error%s in the journal (orgs ledger check)\n", errs, map[bool]string{true: "", false: "s"}[errs == 1])
	}
}

func exitOnErrors(ps []ledger.Problem) {
	for _, p := range ps {
		if p.Severity == "error" {
			os.Exit(1)
		}
	}
}

// local reads a file here, with no server: a journal, or an org file's
// ledger blocks. Includes are read beside it, never above its folder.
func (self *Ledger) local(report string, words []string) {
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
	var j *ledger.Journal
	if strings.EqualFold(filepath.Ext(abs), ".org") {
		blocks := ledger.OrgBlocks(string(b))
		if self.Block != "" {
			pick := []ledger.OrgBlock{}
			for _, bl := range blocks {
				if bl.Name == self.Block || strconv.Itoa(bl.Index) == self.Block {
					pick = append(pick, bl)
				}
			}
			if len(pick) == 0 {
				commands.Fail("%s has no ledger block %q", self.File, self.Block)
			}
			blocks = pick
		}
		j = ledger.Parse(ledger.Chunks(abs, blocks), opt)
	} else {
		j = ledger.ParseText(abs, string(b), opt)
	}
	p, err := ledger.Within(self.Period, self.Begin, self.End, time.Now())
	if err != nil {
		commands.Fail("%v", err)
	}
	f := ledger.Filter{Period: p, Accounts: words, Depth: self.Depth, Real: self.Real}
	switch report {
	case "sources":
		commands.Fail("sources asks the server; -f reads one file")
	case "check":
		showProblems(j.Problems, len(j.Transactions))
		exitOnErrors(j.Problems)
	case "monthly":
		months, series, err := j.Monthly(f)
		if err != nil {
			commands.Fail("%v", err)
		}
		commands.RenderOne(struct {
			Months []string
			Series []ledger.Series
		}{months, series}, func() { fmt.Print(ledger.FormatMonthly(months, series)); warnProblems(j.Problems) })
	case "register":
		rows, err := j.Register(f)
		if err != nil {
			commands.Fail("%v", err)
		}
		commands.Render(rows, func() { fmt.Print(j.FormatRegister(rows)); warnProblems(j.Problems) })
	default:
		rows, total, err := j.Balance(f)
		if err != nil {
			commands.Fail("%v", err)
		}
		commands.Render(rows, func() {
			if self.Flat {
				fmt.Print(j.FormatFlat(rows, total))
			} else {
				fmt.Print(j.FormatBalance(rows, total))
			}
			warnProblems(j.Problems)
		})
	}
}

func init() {
	commands.AddCmd("ledger", "finances: ledger/hledger/beancount - add, tx, import, reconcile, bal, reg, monthly, check",
		func() commands.Cmd { return &Ledger{} })
}
