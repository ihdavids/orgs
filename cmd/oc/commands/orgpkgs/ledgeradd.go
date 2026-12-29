package orgpkgs

// orgs ledger's writing verbs: add, tx, import, reconcile, clear, accounts,
// payees. They talk to the server's /ledger/add, /ledger/transactions,
// /ledger/import, /ledger/status and /ledger/index, which write in the
// target file's own syntax (ledger, hledger or beancount) and layout.
//
//	orgs ledger add Safeway 45.10 groceries          payee, amount, what it was for
//	orgs ledger add Safeway 45.10 groc from visa     ... paid from Liabilities:Visa
//	orgs ledger add Safeway                          the payee's last transaction again, today
//	orgs ledger add -date yesterday Acme 2000 salary to chequing
//	orgs ledger add                                  ask for each part (a terminal)
//	orgs ledger tx safeway -period 'this year'       transactions, newest first
//	orgs ledger import bank.csv -account chequing    review a bank export, then add it
//	orgs ledger reconcile chequing -statement 1234.56
//	orgs ledger clear home.ledger:212                mark cleared (-status '!' pending, '' none)
//	orgs ledger accounts | payees

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/ihdavids/orgs/cmd/oc/commands"
	"github.com/ihdavids/orgs/internal/common"
	"github.com/ihdavids/orgs/internal/common/ledger"
)

type ledgerIndex struct {
	Ok bool
	ledger.Index
	Off     bool
	Msg     string
	Today   string
	Targets []struct {
		Name, File, Dialect string
		Transactions        int
	}
}

type ledgerAdded struct {
	Ok      bool
	Off     bool
	Msg     string
	File    string
	Name    string
	Dialect string
	Added   []struct {
		Line     int
		Lines    []string
		Problems []ledger.Problem
	}
}

type ledgerAddReq struct {
	Source  string
	Block   string
	Dialect string
	Create  bool
	Txn     *ledger.NewTxn  `json:",omitempty"`
	Txns    []ledger.NewTxn `json:",omitempty"`
	DryRun  bool
}

func (self *Ledger) index(core *commands.Core) ledgerIndex {
	ps := map[string]string{}
	if self.Source != "" && !self.Create {
		ps["source"] = self.Source
	}
	idx, err := commands.SendReceiveGetErr[ledgerIndex](core, "ledger/index", ps)
	if err != nil {
		commands.Fail("%v", err)
	}
	failIfOff(offAnswer{idx.Ok, idx.Off, idx.Msg})
	return idx
}

func accountNames(idx ledgerIndex) []string {
	out := []string{}
	for _, a := range idx.Accounts {
		if a.Closed == "" {
			out = append(out, a.Name)
		}
	}
	return out
}

// resolveAccount finds the account a word or two means, or takes it as a
// new account when it is written in full (has a colon and matches none).
func resolveAccount(q string, names []string) string {
	q = strings.TrimSpace(q)
	if q == "" {
		return ""
	}
	if m := ledger.MatchAccounts(q, names); len(m) > 0 {
		return m[0]
	}
	if strings.Contains(q, ":") {
		return q
	}
	commands.Fail("no account matches %q (write it in full, e.g. Expenses:%s, to start a new one)", q, strings.Title(q))
	return ""
}

func isMoney(a string) bool {
	l := strings.ToLower(a)
	return strings.HasPrefix(l, "assets") || strings.HasPrefix(l, "liabilities")
}

var amountWordRe = regexp.MustCompile(`^[-+(]?[^\s\d]{0,3}[-+]?\(?\d[\d.,+*/()-]*[^\s\d]{0,4}$`)

func (self *Ledger) date(now time.Time) string {
	if strings.TrimSpace(self.Date) == "" {
		return now.Format("2006-01-02")
	}
	d, _, err := commands.ParseDate(self.Date, now)
	if err != nil {
		commands.Fail("-date: %v", err)
	}
	return d.Day.Format("2006-01-02")
}

// add: one line of words, or questions when there are none.
func (self *Ledger) add(core *commands.Core, words []string) {
	idx := self.index(core)
	names := accountNames(idx)
	date := self.date(time.Now())
	var txn ledger.NewTxn
	if len(words) == 0 {
		if !commands.Interactive() {
			commands.Fail("orgs ledger add PAYEE AMOUNT ACCOUNT [from ACCOUNT] - or run it in a terminal to be asked")
		}
		txn = self.ask(core, idx, names, date)
	} else {
		txn = self.quick(core, idx, names, date, words)
	}
	self.finish(&txn)
	self.write(core, []ledger.NewTxn{txn})
}

func (self *Ledger) finish(t *ledger.NewTxn) {
	if self.Status != "" {
		t.Status = map[string]string{"cleared": "*", "pending": "!", "none": "", "*": "*", "!": "!"}[self.Status]
	}
	if self.Note != "" {
		t.Note = self.Note
	}
	for _, tg := range strings.Split(self.Tags, ",") {
		if tg = strings.TrimSpace(tg); tg != "" {
			t.Tags = append(t.Tags, strings.TrimPrefix(tg, "#"))
		}
	}
}

func template(core *commands.Core, source, payee, date string) (ledger.NewTxn, bool) {
	ps := map[string]string{"payee": payee, "date": date}
	if source != "" {
		ps["source"] = source
	}
	res, err := commands.SendReceiveGetErr[struct {
		Ok, Found bool
		Txn       ledger.NewTxn
	}](core, "ledger/template", ps)
	if err != nil || !res.Ok {
		return ledger.NewTxn{}, false
	}
	return res.Txn, res.Found
}

// quick reads `PAYEE AMOUNT [ACCOUNT] [from|to ACCOUNT]`.
func (self *Ledger) quick(core *commands.Core, idx ledgerIndex, names []string, date string, words []string) ledger.NewTxn {
	at := -1
	for i, w := range words {
		if i > 0 && amountWordRe.MatchString(w) {
			at = i
			break
		}
	}
	payeeWords := words
	if at > 0 {
		payeeWords = words[:at]
	}
	payee := strings.Join(payeeWords, " ")
	// A payee written loosely is the known one it matches.
	for _, p := range idx.Payees {
		if strings.EqualFold(p.Name, payee) {
			payee = p.Name
		}
	}
	tpl, found := template(core, self.Source, payee, date)
	if at < 0 {
		if !found {
			commands.Fail("%q has no transaction to repeat: give an amount (orgs ledger add %s 12.50 groceries)", payee, payee)
		}
		return tpl
	}
	amount := words[at]
	rest := words[at+1:]
	cat, money, flow := []string{}, []string{}, ""
	for _, w := range rest {
		switch strings.ToLower(w) {
		case "from", "to", "via", "on", "with":
			if flow == "" {
				flow = strings.ToLower(w)
				continue
			}
		}
		if flow == "" {
			cat = append(cat, w)
		} else {
			money = append(money, w)
		}
	}
	category := resolveAccount(strings.Join(cat, " "), names)
	moneyAcct := resolveAccount(strings.Join(money, " "), names)
	if found {
		for _, p := range tpl.Postings {
			if category == "" && !isMoney(p.Account) {
				category = p.Account
			}
			if moneyAcct == "" && isMoney(p.Account) {
				moneyAcct = p.Account
			}
		}
	}
	if category == "" {
		commands.Fail("what was %s for? (orgs ledger add %s %s groceries)", payee, payee, amount)
	}
	if moneyAcct == "" {
		for _, n := range names {
			if isMoney(n) {
				moneyAcct = n
				break
			}
		}
	}
	if moneyAcct == "" {
		commands.Fail("paid from where? (… from chequing)")
	}
	if strings.HasPrefix(strings.ToLower(category), "income") && !strings.HasPrefix(amount, "-") {
		amount = "-" + amount
	}
	t := ledger.NewTxn{Date: date, Status: "*", Payee: payee, Narration: tpl.Narration, Tags: tpl.Tags,
		Postings: []ledger.NewPosting{{Account: category, Amount: amount}, {Account: moneyAcct}}}
	if !found {
		t.Narration = ""
	}
	return t
}

// ask is hledger add's conversation: each answer has a default, the
// payee's last transaction fills the rest.
func (self *Ledger) ask(core *commands.Core, idx ledgerIndex, names []string, date string) ledger.NewTxn {
	in := bufio.NewReader(os.Stdin)
	prompt := func(label, def string) string {
		if def != "" {
			fmt.Fprintf(os.Stderr, "%s %s: ", label, dim("["+def+"]"))
		} else {
			fmt.Fprintf(os.Stderr, "%s: ", label)
		}
		s, err := in.ReadString('\n')
		if err != nil && s == "" {
			fmt.Fprintln(os.Stderr)
			os.Exit(1)
		}
		s = strings.TrimSpace(s)
		if s == "" {
			return def
		}
		return s
	}
	for {
		d := prompt("Date", date)
		if p, _, err := commands.ParseDate(d, time.Now()); err == nil {
			date = p.Day.Format("2006-01-02")
			break
		} else if x, err := time.Parse("2006-01-02", d); err == nil {
			date = x.Format("2006-01-02")
			break
		}
		fmt.Fprintln(os.Stderr, "  not a date: try today, yesterday, fri, -2d or 2026-12-20")
	}
	recent := []string{}
	for i, p := range idx.Payees {
		if i >= 6 {
			break
		}
		recent = append(recent, p.Name)
	}
	if len(recent) > 0 {
		fmt.Fprintln(os.Stderr, dim("  recent: "+strings.Join(recent, ", ")))
	}
	payee := ""
	for payee == "" {
		payee = prompt("Payee", "")
	}
	for _, p := range idx.Payees {
		if strings.EqualFold(p.Name, payee) {
			payee = p.Name
		}
	}
	tpl, found := template(core, self.Source, payee, date)
	t := ledger.NewTxn{Date: date, Status: "*", Payee: payee}
	if found {
		t.Narration, t.Tags = tpl.Narration, tpl.Tags
		fmt.Fprintln(os.Stderr, dim("  as last time:"))
	}
	if idx.Dialect == "beancount" {
		t.Narration = prompt("Narration", t.Narration)
	}
	for i := 0; ; i++ {
		defAcct, defAmt := "", ""
		if found && i < len(tpl.Postings) {
			defAcct, defAmt = tpl.Postings[i].Account, tpl.Postings[i].Amount
		}
		label := fmt.Sprintf("Account %d", i+1)
		if i >= 2 {
			label += dim(" (blank when done)")
		}
		a := prompt(label, defAcct)
		if a == "" || a == "." {
			if i >= 2 {
				break
			}
			i--
			continue
		}
		matches := ledger.MatchAccounts(a, names)
		acct := a
		if len(matches) > 0 && !strings.EqualFold(matches[0], a) {
			acct = matches[0]
			fmt.Fprintln(os.Stderr, dim("  → "+acct))
		} else if len(matches) == 0 && !strings.Contains(a, ":") {
			fmt.Fprintln(os.Stderr, "  no account matches; write it in full to start a new one")
			i--
			continue
		}
		amtLabel := fmt.Sprintf("Amount %d", i+1)
		if i >= 1 {
			amtLabel += dim(" (blank to balance)")
		}
		amt := prompt(amtLabel, defAmt)
		if amt == "." {
			amt = ""
		}
		t.Postings = append(t.Postings, ledger.NewPosting{Account: acct, Amount: amt})
		if amt == "" && i >= 1 {
			break
		}
	}
	return t
}

// write sends the transactions; with a terminal, shows them first.
func (self *Ledger) write(core *commands.Core, txns []ledger.NewTxn) {
	req := ledgerAddReq{Source: self.Source, Block: self.Block, Dialect: self.Dialect, Create: self.Create, Txns: txns}
	if commands.DryRun || (commands.Interactive() && !self.Yes && len(txns) == 1) {
		pv := req
		pv.DryRun = true
		res, err := common.RestPost[ledgerAdded](&core.Rest, "ledger/add", &pv)
		if err != nil {
			commands.Fail("%v", err)
		}
		failIfOff(offAnswer{true, res.Off, res.Msg})
		self.show(res, true)
		if !res.Ok {
			commands.Fail("%s", res.Msg)
		}
		if commands.DryRun {
			return
		}
		if !commands.Confirm(nil, "Write it to %s?", res.Name) {
			return
		}
	}
	res, err := commands.SendReceivePostErr[ledgerAddReq, ledgerAdded](core, "ledger/add", &req)
	if err == commands.ErrDryRun {
		return
	}
	if err != nil {
		commands.Fail("%v", err)
	}
	failIfOff(offAnswer{true, res.Off, res.Msg})
	if !res.Ok {
		self.show(res, true)
		commands.Fail("%s", res.Msg)
	}
	commands.RenderOne(res, func() {
		if commands.Interactive() && len(txns) == 1 && !self.Yes {
			fmt.Printf("%swritten%s %s:%d\n", commands.C(commands.AnsiGreen), commands.C(commands.AnsiReset), res.Name, res.Added[0].Line)
			return
		}
		self.show(res, false)
	})
}

// show prints written (or would-be) transactions, coloured.
func (self *Ledger) show(res ledgerAdded, preview bool) {
	out := os.Stdout
	if preview {
		out = os.Stderr
	}
	for _, a := range res.Added {
		fmt.Fprintln(out, dim(fmt.Sprintf("%s:%d", res.Name, a.Line)))
		for _, l := range a.Lines {
			fmt.Fprintln(out, colourLedgerLine(l))
		}
		for _, p := range a.Problems {
			col := commands.AnsiGold
			if p.Severity == "error" {
				col = commands.AnsiRed
			}
			fmt.Fprintf(out, "  %s%s%s: %s\n", commands.C(col), p.Severity, commands.C(commands.AnsiReset), p.Msg)
		}
	}
}

var ledgerHeadRe = regexp.MustCompile(`^(\s*)(\d{4}[-/.]\d{1,2}[-/.]\d{1,2})(\s+[*!]|\s+txn)?(.*)$`)
var ledgerPostRe = regexp.MustCompile(`^(\s+)([*!]\s+)?(\S(?:\S| \S)*)(\s{2,}|\t)?(.*)$`)

// colourLedgerLine is a display colouring, nothing more: dates and amounts
// stand out, comments fade.
func colourLedgerLine(l string) string {
	if !commands.Colour() {
		return l
	}
	c := commands.C
	if m := ledgerHeadRe.FindStringSubmatch(l); m != nil {
		return m[1] + c(commands.AnsiCyan) + m[2] + c(commands.AnsiReset) + c(commands.AnsiGreen) + m[3] + c(commands.AnsiReset) + c(commands.AnsiBold) + m[4] + c(commands.AnsiReset)
	}
	trim := strings.TrimSpace(l)
	if strings.HasPrefix(trim, ";") {
		return dim(l)
	}
	if m := ledgerPostRe.FindStringSubmatch(l); m != nil {
		amt := m[5]
		col := commands.AnsiReset
		if strings.Contains(amt, "-") {
			col = commands.AnsiRed
		}
		return m[1] + c(commands.AnsiGreen) + m[2] + c(commands.AnsiReset) + m[3] + m[4] + c(col) + amt + c(commands.AnsiReset)
	}
	return l
}

// ---------------------------------------------------------------------------
// tx
// ---------------------------------------------------------------------------

type ledgerTxView struct {
	File, Name, Date, Status, Payee, Narration string
	Line                                       int
	Tags                                       []string
	Amount                                     ledger.Amt
	Postings                                   []struct {
		Line          int
		Account       string
		Status        string
		Amount        ledger.Amt
	}
	Txn ledger.NewTxn
}

type ledgerTxAnswer struct {
	Ok           bool
	Off          bool
	Msg          string
	Total        int
	Transactions []ledgerTxView
}

func (self *Ledger) txList(core *commands.Core, words []string) {
	ps := map[string]string{"source": self.Source, "period": self.Period, "begin": self.Begin, "end": self.End,
		"q": strings.Join(words, " "), "status": self.Status, "account": self.Account}
	if self.Limit > 0 {
		ps["limit"] = strconv.Itoa(self.Limit)
	} else {
		ps["limit"] = "40"
	}
	for k, v := range ps {
		if v == "" {
			delete(ps, k)
		}
	}
	res, err := commands.SendReceiveGetErr[ledgerTxAnswer](core, "ledger/transactions", ps)
	if err != nil {
		commands.Fail("%v", err)
	}
	failIfOff(offAnswer{res.Ok, res.Off, res.Msg})
	commands.Render(res.Transactions, func() {
		width := 0
		for _, t := range res.Transactions {
			if n := len([]rune(t.Amount.Text)); n > width {
				width = n
			}
		}
		for _, t := range res.Transactions {
			mark := " "
			switch t.Status {
			case "*":
				mark = commands.C(commands.AnsiGreen) + "✓" + commands.C(commands.AnsiReset)
			case "!":
				mark = commands.C(commands.AnsiGold) + "!" + commands.C(commands.AnsiReset)
			}
			desc := t.Payee
			if t.Narration != "" && t.Narration != t.Payee {
				desc += dim(" · " + t.Narration)
			}
			accts := []string{}
			for _, p := range t.Postings {
				accts = append(accts, shortAcct(p.Account))
			}
			col := commands.AnsiReset
			if strings.HasPrefix(t.Amount.Quantity, "-") {
				col = commands.AnsiRed
			}
			fmt.Printf("%s %s %s%*s%s  %s  %s\n", dim(t.Date), mark, commands.C(col), width, t.Amount.Text, commands.C(commands.AnsiReset),
				desc, dim(strings.Join(accts, " → ")+fmt.Sprintf("  %s:%d", t.Name, t.Line)))
		}
		if res.Total > len(res.Transactions) {
			fmt.Println(dim(fmt.Sprintf("… %d more (-limit)", res.Total-len(res.Transactions))))
		}
	})
}

func shortAcct(a string) string {
	parts := strings.Split(a, ":")
	if len(parts) <= 2 {
		return a
	}
	return parts[0][:1] + ":" + strings.Join(parts[len(parts)-2:], ":")
}

// ---------------------------------------------------------------------------
// import
// ---------------------------------------------------------------------------

func clipRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}

// ---------------------------------------------------------------------------
// reconcile, clear
// ---------------------------------------------------------------------------

func (self *Ledger) reconcile(core *commands.Core, words []string) {
	idx := self.index(core)
	acct := resolveAccount(strings.Join(words, " "), accountNames(idx))
	if acct == "" {
		commands.Fail("orgs ledger reconcile ACCOUNT [-statement AMOUNT]")
	}
	ps := map[string]string{"account": "^" + regexp.QuoteMeta(acct) + "$", "limit": "500", "source": self.Source}
	if self.Source == "" {
		delete(ps, "source")
	}
	res, err := commands.SendReceiveGetErr[ledgerTxAnswer](core, "ledger/transactions", ps)
	if err != nil {
		commands.Fail("%v", err)
	}
	failIfOff(offAnswer{res.Ok, res.Off, res.Msg})
	type item struct {
		file string
		line int
		date string
		desc string
		amt  ledger.Amt
	}
	cleared := 0.0
	open := []item{}
	for i := len(res.Transactions) - 1; i >= 0; i-- {
		t := res.Transactions[i]
		for _, p := range t.Postings {
			if p.Account != acct {
				continue
			}
			st := p.Status
			if st == "" {
				st = t.Status
			}
			if st == "*" {
				cleared += p.Amount.Number
				continue
			}
			line := p.Line
			if p.Status == "" && t.Status != "" {
				line = t.Line
			}
			open = append(open, item{t.File, line, t.Date, t.Payee, p.Amount})
		}
	}
	fmt.Printf("%s  cleared balance %s%.2f%s\n", acct, commands.C(commands.AnsiBold), cleared, commands.C(commands.AnsiReset))
	if len(open) == 0 {
		fmt.Println("nothing uncleared")
		return
	}
	run := cleared
	for i, it := range open {
		run += it.amt.Number
		fmt.Printf("%3d  %s  %12s  %-30s %s\n", i+1, dim(it.date), it.amt.Text, clipRunes(it.desc, 30), dim(fmt.Sprintf("→ %.2f", run)))
	}
	target, hasTarget := 0.0, false
	if self.Statement != "" {
		a, err := ledger.ParseInput(self.Statement, "", nil)
		if err != nil {
			commands.Fail("-statement: %v", err)
		}
		target, _ = a.Q.Float64()
		hasTarget = true
	}
	if !commands.Interactive() {
		return
	}
	fmt.Fprint(os.Stderr, "Clear which? (1-3,5 · a for all · blank for none) ")
	s, _ := bufio.NewReader(os.Stdin).ReadString('\n')
	pick := pickNumbers(strings.TrimSpace(s), len(open))
	if len(pick) == 0 {
		return
	}
	byFile := map[string][]int{}
	sum := cleared
	for _, n := range pick {
		it := open[n-1]
		byFile[it.file] = append(byFile[it.file], it.line)
		sum += it.amt.Number
	}
	if hasTarget {
		diff := target - sum
		if diff > -0.005 && diff < 0.005 {
			fmt.Printf("%sreconciled%s: %.2f matches the statement\n", commands.C(commands.AnsiGreen), commands.C(commands.AnsiReset), sum)
		} else {
			fmt.Printf("%soff by %.2f%s: cleared would be %.2f, the statement says %.2f\n", commands.C(commands.AnsiGold), diff, commands.C(commands.AnsiReset), sum, target)
			if !commands.Confirm(nil, "Clear them anyway?") {
				return
			}
		}
	}
	for f, lines := range byFile {
		r, err := commands.SendReceivePostErr[map[string]interface{}, offAnswer](core, "ledger/status", &map[string]interface{}{"File": f, "Lines": lines, "Status": "*"})
		if err == commands.ErrDryRun {
			continue
		}
		if err != nil {
			commands.Fail("%v", err)
		}
		if !r.Ok {
			commands.Fail("%s", r.Msg)
		}
	}
	fmt.Printf("cleared %d\n", len(pick))
}

func pickNumbers(s string, max int) []int {
	if s == "" {
		return nil
	}
	if s == "a" || s == "all" {
		out := []int{}
		for i := 1; i <= max; i++ {
			out = append(out, i)
		}
		return out
	}
	seen := map[int]bool{}
	for _, part := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' }) {
		lo, hi := part, part
		if at := strings.Index(part, "-"); at > 0 {
			lo, hi = part[:at], part[at+1:]
		}
		a, e1 := strconv.Atoi(lo)
		b, e2 := strconv.Atoi(hi)
		if e1 != nil || e2 != nil {
			continue
		}
		for n := a; n <= b; n++ {
			if n >= 1 && n <= max {
				seen[n] = true
			}
		}
	}
	out := []int{}
	for n := range seen {
		out = append(out, n)
	}
	sort.Ints(out)
	return out
}

// clear FILE:LINE... marks lines cleared (or -status).
func (self *Ledger) clear(core *commands.Core, words []string) {
	if len(words) == 0 {
		commands.Fail("orgs ledger clear FILE:LINE [FILE:LINE...] [-status '!' | -status none]")
	}
	status := "*"
	switch self.Status {
	case "":
	case "none", "uncleared":
		status = ""
	case "pending", "!":
		status = "!"
	case "toggle":
		status = "toggle"
	}
	for _, w := range words {
		at := strings.LastIndex(w, ":")
		if at < 0 {
			commands.Fail("%q: write FILE:LINE", w)
		}
		n, err := strconv.Atoi(w[at+1:])
		if err != nil {
			commands.Fail("%q: write FILE:LINE", w)
		}
		file := w[:at]
		if abs, err := filepath.Abs(file); err == nil {
			if _, err := os.Stat(abs); err == nil {
				file = abs
			}
		}
		r, err := commands.SendReceivePostErr[map[string]interface{}, struct {
			Ok     bool
			Msg    string
			Text   string
			Status string
		}](core, "ledger/status", &map[string]interface{}{"File": file, "Line": n, "Status": status})
		if err == commands.ErrDryRun {
			continue
		}
		if err != nil {
			commands.Fail("%v", err)
		}
		if !r.Ok {
			commands.Fail("%s", r.Msg)
		}
		fmt.Println(colourLedgerLine(r.Text))
	}
}

// ---------------------------------------------------------------------------
// accounts, payees
// ---------------------------------------------------------------------------

func (self *Ledger) names(core *commands.Core, what string, words []string) {
	idx := self.index(core)
	q := strings.Join(words, " ")
	if what == "accounts" {
		list := idx.Accounts
		if q != "" {
			order := map[string]int{}
			for i, n := range ledger.MatchAccounts(q, accountNames(idx)) {
				order[n] = i + 1
			}
			kept := list[:0]
			for _, a := range list {
				if order[a.Name] > 0 {
					kept = append(kept, a)
				}
			}
			sort.SliceStable(kept, func(a, b int) bool { return order[kept[a].Name] < order[kept[b].Name] })
			list = kept
		}
		commands.Render(list, func() {
			for _, a := range list {
				bal := []string{}
				for _, b := range a.Balance {
					bal = append(bal, b.Text)
				}
				extra := ""
				if a.Closed != "" {
					extra = dim(" closed " + a.Closed)
				}
				fmt.Printf("%-40s %16s  %s%s\n", a.Name, strings.Join(bal, ", "), dim(fmt.Sprintf("%d postings, last %s", a.Count, a.Last)), extra)
			}
		})
		return
	}
	list := idx.Payees
	if q != "" {
		kept := list[:0]
		for _, p := range list {
			if strings.Contains(strings.ToLower(p.Name), strings.ToLower(q)) {
				kept = append(kept, p)
			}
		}
		list = kept
	}
	commands.Render(list, func() {
		for _, p := range list {
			fmt.Printf("%-32s %12s  %s\n", clipRunes(p.Name, 32), p.Amount, dim(fmt.Sprintf("%s · %d× · last %s", p.Account, p.Count, p.Last)))
		}
	})
}
