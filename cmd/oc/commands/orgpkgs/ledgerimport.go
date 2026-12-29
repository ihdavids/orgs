package orgpkgs

// orgs ledger import, rules, docs, attach: getting money in.

import (
	"bufio"
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/ihdavids/orgs/cmd/oc/commands"
	"github.com/ihdavids/orgs/internal/common"
	"github.com/ihdavids/orgs/internal/common/ledger"
)

type importStatementInfo struct {
	Index       int
	AccountId   string
	Kind        string
	Currency    string
	From, To    string
	Balance     string
	BalanceDate string
	Account     string
	Count       int
}

type importAnswer struct {
	Ok         bool
	Off        bool
	Msg        string
	Format     string
	Rows       []ledger.ImportRow
	Account    string
	Statements []importStatementInfo
	Statement  int
	Check      *ledger.StatementCheck
}

func (self *Ledger) importBank(core *commands.Core, words []string) {
	if len(words) == 0 {
		commands.Fail("orgs ledger import FILE (.csv, .ofx, .qfx, .qbo, .xml camt) [-rules FILE.rules] [-account ACCOUNT] [-sort]")
	}
	file := words[0]
	b, err := os.ReadFile(file)
	if err != nil {
		commands.Fail("%v", err)
	}
	req := map[string]interface{}{"Source": self.Source, "Block": self.Block, "Text": string(b), "Name": filepath.Base(file), "Statement": self.Pick}
	rules := self.Rules
	if rules == "" {
		if _, err := os.Stat(file + ".rules"); err == nil {
			rules = file + ".rules"
		}
	}
	if rules != "" {
		rb, err := os.ReadFile(rules)
		if err != nil && !os.IsNotExist(err) {
			commands.Fail("%v", err)
		}
		req["Rules"] = string(rb)
	}
	var idx *ledgerIndex
	if self.Account != "" {
		i := self.index(core)
		idx = &i
		req["Account"] = resolveAccount(self.Account, accountNames(i))
	}
	res, err := common.RestPost[importAnswer](&core.Rest, "ledger/import", req)
	if err != nil {
		commands.Fail("%v", err)
	}
	failIfOff(offAnswer{res.Ok, res.Off, res.Msg})
	if commands.Machine() && !self.Yes {
		commands.RenderOne(res, nil)
		return
	}
	if len(res.Statements) > 0 {
		for _, st := range res.Statements {
			mark := " "
			if st.Index == res.Statement {
				mark = commands.C(commands.AnsiGreen) + "▸" + commands.C(commands.AnsiReset)
			}
			acct := st.Account
			if acct == "" {
				acct = dim("no account declared with this number")
			}
			fmt.Fprintf(os.Stderr, "%s %s %s %s  %s to %s  %d lines  → %s\n", mark, strings.ToUpper(res.Format), ledgerFirst(st.Kind, "account"), st.AccountId, st.From, st.To, st.Count, acct)
		}
		if len(res.Statements) > 1 {
			fmt.Fprintln(os.Stderr, dim("  -pick N imports another statement of the file"))
		}
		if res.Statements[res.Statement].Account == "" && self.Account == "" {
			fmt.Fprintln(os.Stderr, dim(fmt.Sprintf("  tip: declare `account Assets:Bank:X` with `; number: %s` under it and the account is found by itself", res.Statements[res.Statement].AccountId)))
		}
	}
	dups, unknown := 0, 0
	for _, r := range res.Rows {
		if r.Duplicate {
			dups++
		} else if r.Problem == "" && isUnknown(r) {
			unknown++
		}
	}
	self.printRows(res.Rows)
	if self.Sort || (unknown > 0 && !self.Yes && !commands.DryRun && askYes(fmt.Sprintf("Sort the %d uncategorised now?", unknown), true)) {
		if idx == nil {
			i := self.index(core)
			idx = &i
		}
		learnTo := rules
		if learnTo == "" {
			learnTo = file + ".rules"
		}
		self.sortRows(res.Rows, accountNames(*idx), learnTo)
		self.printRows(res.Rows)
	}
	keep := []ledger.NewTxn{}
	for _, r := range res.Rows {
		if r.Problem == "" && !r.Skip && (!r.Duplicate || self.All) {
			keep = append(keep, r.Txn)
		}
	}
	unknown = 0
	for _, r := range res.Rows {
		if r.Problem == "" && !r.Duplicate && isUnknown(r) {
			unknown++
		}
	}
	fmt.Fprintf(os.Stderr, "%d new, %d already written, %d to categorise (Unknown)\n", len(keep), dups, unknown)
	if c := res.Check; c != nil {
		if c.Ok {
			fmt.Fprintf(os.Stderr, "%s the bank's balance on %s, %s, agrees once these are written\n", commands.C(commands.AnsiGreen)+"✓"+commands.C(commands.AnsiReset), c.Date, c.Expected)
		} else {
			fmt.Fprintf(os.Stderr, "%s the bank says %s on %s; the books would say %s (off by %s)\n", commands.C(commands.AnsiGold)+"!"+commands.C(commands.AnsiReset), c.Expected, c.Date, c.Got, c.Diff)
		}
	}
	if len(keep) == 0 {
		return
	}
	if !commands.DryRun && !commands.Confirm(&commands.TargetFlags{Yes: self.Yes}, "Add %d transactions?", len(keep)) {
		return
	}
	saveYes := self.Yes
	self.Yes = true
	self.write(core, keep)
	self.Yes = saveYes
}

func isUnknown(r ledger.ImportRow) bool {
	return len(r.Txn.Postings) > 1 && strings.HasSuffix(r.Txn.Postings[1].Account, ":Unknown")
}

func (self *Ledger) printRows(rows []ledger.ImportRow) {
	for _, r := range rows {
		mark, why := "+", ""
		switch {
		case r.Problem != "":
			mark, why = commands.C(commands.AnsiRed)+"✗"+commands.C(commands.AnsiReset), r.Problem
		case r.Skip:
			mark, why = dim("-"), dim("skipped")
		case r.Duplicate:
			where := ledgerFirst(r.DupWhy, "already written")
			if r.DupFile != "" {
				where += fmt.Sprintf(", %s:%d", filepath.Base(r.DupFile), r.DupLine)
			}
			mark, why = dim("="), dim(where)
		default:
			mark = commands.C(commands.AnsiGreen) + "+" + commands.C(commands.AnsiReset)
			if r.Pending {
				why = dim("pending")
			}
		}
		acct := ""
		if len(r.Txn.Postings) > 1 {
			acct = r.Txn.Postings[1].Account
			if isUnknown(r) {
				acct = commands.C(commands.AnsiGold) + acct + commands.C(commands.AnsiReset)
				if len(r.Suggestions) > 0 && !r.Duplicate {
					acct += dim(" maybe " + shortAcct(r.Suggestions[0].Account))
				}
			} else if r.From != "" {
				acct += dim(" (" + r.From + ")")
			}
		}
		fmt.Fprintf(os.Stderr, "%s %s %12s  %-28s → %s %s\n", mark, r.Date, r.Amount, clipRunes(r.Txn.Payee, 28), acct, why)
	}
}

var stdin = bufio.NewReader(os.Stdin)

func askLine(prompt string) string {
	fmt.Fprint(os.Stderr, prompt)
	s, err := stdin.ReadString('\n')
	if err != nil && s == "" {
		fmt.Fprintln(os.Stderr)
		os.Exit(1)
	}
	return strings.TrimSpace(s)
}

func askYes(q string, def bool) bool {
	if commands.Machine() {
		return false
	}
	hint := "[Y/n]"
	if !def {
		hint = "[y/N]"
	}
	a := strings.ToLower(askLine(q + " " + dim(hint) + " "))
	if a == "" {
		return def
	}
	return a == "y" || a == "yes"
}

// sortRows asks for the account of every row nothing categorised: a
// number picks a suggestion, words find an account, Enter leaves it, `s`
// skips the row, `q` stops asking. "Always" writes a rule to learnTo.
func (self *Ledger) sortRows(rows []ledger.ImportRow, names []string, learnTo string) {
	if commands.Machine() {
		commands.Fail("-sort asks questions; it needs a terminal")
	}
	learned := 0
	for i := range rows {
		r := &rows[i]
		if r.Problem != "" || r.Duplicate || r.Skip || !isUnknown(*r) {
			continue
		}
		fmt.Fprintf(os.Stderr, "\n%s  %s  %s\n", r.Date, r.Amount, r.Description)
		for n, s := range r.Suggestions {
			if n >= 3 {
				break
			}
			fmt.Fprintf(os.Stderr, "  %d %s %s\n", n+1, s.Account, dim(fmt.Sprintf("%.0f%%", s.P*100)))
		}
		var acct string
		for {
			a := askLine("  account " + dim("(1-3, words, Enter leave, s skip, q stop)") + ": ")
			switch {
			case a == "":
			case a == "q":
				return
			case a == "s":
				r.Skip = true
			default:
				if n, err := strconv.Atoi(a); err == nil && n >= 1 && n <= len(r.Suggestions) && n <= 3 {
					acct = r.Suggestions[n-1].Account
				} else {
					acct = resolveAccount(a, names)
					if acct == "" {
						fmt.Fprintln(os.Stderr, dim("  no account like that; a new one is written as typed with a colon (Expenses:Pets)"))
						if strings.Contains(a, ":") {
							acct = a
						} else {
							continue
						}
					}
				}
			}
			break
		}
		if acct == "" {
			continue
		}
		r.Txn.Postings[1].Account = acct
		r.From = "you"
		payee := askLine("  payee " + dim("["+r.Txn.Payee+"]") + ": ")
		if payee != "" {
			r.Txn.Payee = payee
		}
		if askYes("  always for lines like this?", false) {
			rule := ledger.RuleFor(r.Description, acct, r.Txn.Payee)
			if err := appendRule(learnTo, rule); err != nil {
				fmt.Fprintf(os.Stderr, "  %v\n", err)
			} else {
				learned++
				fmt.Fprintf(os.Stderr, "  %s %s\n", dim("rule written to"), learnTo)
				// The rest of the file: the same rule now applies.
				if rs, err := ledger.ParseCsvRules(rule); err == nil && len(rs.Ifs) == 1 {
					for k := i + 1; k < len(rows); k++ {
						o := &rows[k]
						if isUnknown(*o) && ledger.RuleMatches(rs, o.Description) {
							o.Txn.Postings[1].Account, o.Txn.Payee, o.From = acct, r.Txn.Payee, "rule"
						}
					}
				}
			}
		}
	}
	if learned > 0 {
		fmt.Fprintf(os.Stderr, "%d rule(s) learned; the next import uses them\n", learned)
	}
}

func appendRule(path, rule string) error {
	old, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	text := string(old)
	if strings.Contains(text, rule) {
		return nil
	}
	if text == "" {
		text = "# Rules for importing bank files (hledger's CSV rules). Learned rules go at the end.\n"
	}
	if !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	if commands.DryRun {
		commands.Wrote(path, rule)
		return nil
	}
	return os.WriteFile(path, []byte(text+"\n"+rule), 0o644)
}

// rules: the rules files on the server, one's text, or learn one.
func (self *Ledger) rules(core *commands.Core, words []string) {
	if len(words) == 0 || words[0] == "ls" || words[0] == "list" {
		res, err := commands.SendReceiveGetErr[struct {
			Ok, Off bool
			Msg     string
			Rules   []struct{ Name, File, Account string }
		}](core, "ledger/rules", nil)
		if err != nil {
			commands.Fail("%v", err)
		}
		failIfOff(offAnswer{res.Ok, res.Off, res.Msg})
		commands.Render(res.Rules, func() {
			if len(res.Rules) == 0 {
				fmt.Println("No .rules files under the org directories.")
			}
			for _, r := range res.Rules {
				fmt.Printf("%-36s %s\n", r.Name, dim(r.Account))
			}
		})
		return
	}
	switch words[0] {
	case "show", "cat":
		if len(words) < 2 {
			commands.Fail("orgs ledger rules show FILE.rules")
		}
		res, err := commands.SendReceiveGetErr[struct {
			Ok, Off bool
			Msg     string
			Text    string
			Problem string
		}](core, "ledger/rules/file", map[string]string{"file": words[1]})
		if err != nil {
			commands.Fail("%v", err)
		}
		failIfOff(offAnswer{res.Ok, res.Off, res.Msg})
		fmt.Print(res.Text)
		if res.Problem != "" {
			fmt.Fprintln(os.Stderr, res.Problem)
		}
	case "learn", "add":
		// rules learn 'DESCRIPTION' ACCOUNT -rules FILE [-payee P]
		if len(words) < 3 {
			commands.Fail("orgs ledger rules learn 'BANK DESCRIPTION' ACCOUNT -rules FILE.rules [-payee NAME]")
		}
		i := self.index(core)
		acct := resolveAccount(strings.Join(words[2:], " "), accountNames(i))
		if acct == "" {
			acct = strings.Join(words[2:], " ")
		}
		rule := ledger.RuleFor(words[1], acct, self.Payee)
		if self.Rules == "" {
			fmt.Print(rule)
			fmt.Fprintln(os.Stderr, dim("(-rules FILE writes it into a rules file here; the server's are under the org directories)"))
			return
		}
		if err := appendRule(self.Rules, rule); err != nil {
			commands.Fail("%v", err)
		}
		fmt.Fprint(os.Stderr, rule)
	default:
		commands.Fail("orgs ledger rules [ls | show FILE | learn 'DESCRIPTION' ACCOUNT -rules FILE]")
	}
}

func (self *Ledger) docs(core *commands.Core, words []string) {
	ps := map[string]string{}
	if self.Source != "" {
		ps["source"] = self.Source
	}
	if len(words) > 0 {
		i := self.index(core)
		ps["account"] = ledgerFirst(resolveAccount(strings.Join(words, " "), accountNames(i)), strings.Join(words, " "))
	}
	res, err := commands.SendReceiveGetErr[struct {
		Ok, Off   bool
		Msg       string
		Root      string
		Documents []ledger.Document
	}](core, "ledger/documents", ps)
	if err != nil {
		commands.Fail("%v", err)
	}
	failIfOff(offAnswer{res.Ok, res.Off, res.Msg})
	commands.Render(res.Documents, func() {
		if len(res.Documents) == 0 {
			fmt.Printf("No documents yet. They are kept in %s; orgs ledger attach FILE -to JOURNAL:LINE files one.\n", res.Root)
			return
		}
		for _, d := range res.Documents {
			miss := ""
			if !d.Exists {
				miss = commands.C(commands.AnsiRed) + " missing" + commands.C(commands.AnsiReset)
			}
			fmt.Printf("%s  %-30s %s%s\n", d.Date, clipRunes(d.Account, 30), d.Path, miss)
		}
	})
}

func (self *Ledger) attach(core *commands.Core, words []string) {
	if len(words) == 0 || (self.To == "" && self.Account == "") {
		commands.Fail("orgs ledger attach FILE -to JOURNAL:LINE [-key receipt]  (or -account ACCOUNT -date DAY to file it only)")
	}
	b, err := os.ReadFile(words[0])
	if err != nil {
		commands.Fail("%v", err)
	}
	req := map[string]interface{}{"Source": self.Source, "Name": filepath.Base(words[0]), "Data": base64.StdEncoding.EncodeToString(b), "Key": self.Key}
	if self.To != "" {
		i := strings.LastIndex(self.To, ":")
		n, err := strconv.Atoi(self.To[i+1:])
		if i < 0 || err != nil {
			commands.Fail("-to is FILE:LINE, as tx -json gives them")
		}
		req["File"], req["Line"] = self.To[:i], n
	} else {
		i := self.index(core)
		req["Account"] = ledgerFirst(resolveAccount(self.Account, accountNames(i)), self.Account)
		req["Date"] = self.date(time.Now())
	}
	res, err := commands.SendReceivePostErr[map[string]interface{}, struct {
		Ok, Off    bool
		Msg        string
		Path, Link string
		Line       int
	}](core, "ledger/document", &req)
	if err == commands.ErrDryRun {
		return
	}
	if err != nil {
		commands.Fail("%v", err)
	}
	failIfOff(offAnswer{res.Ok, res.Off, res.Msg})
	commands.RenderOne(res, func() {
		fmt.Printf("Filed as %s\n", res.Path)
		if res.Link != "" {
			fmt.Printf("Linked from %s (line %d): %s\n", self.To, res.Line+1, res.Link)
		}
	})
}

func ledgerFirst(xs ...string) string {
	for _, x := range xs {
		if strings.TrimSpace(x) != "" {
			return x
		}
	}
	return ""
}
