package ledger

// One way a bank line becomes a draft transaction, whatever file it came
// from (CSV, OFX, CAMT): the rules first, then what the journal teaches,
// then the checks for lines already written.

import (
	"fmt"
	"math/big"
	"sort"
	"strings"
	"time"
)

// RefTag is the metadata key an import writes the bank's own id under, so
// the same line from a later, overlapping statement is known at once.
const RefTag = "ref"

type drafter struct {
	j      *Journal
	rules  CsvRules
	opt    ImportOptions
	acct1  string
	com    string
	styles Styles
	cls    *Classifier
	refs   map[string]*Transaction
	out    []ImportRow
	seen   map[string]bool // refs in this file, so a line repeated in it is caught
}

func newDrafter(j *Journal, rules CsvRules, opt ImportOptions, acct1, com string) *drafter {
	dr := &drafter{j: j, rules: rules, opt: opt, acct1: acct1, com: com, refs: map[string]*Transaction{}, seen: map[string]bool{}}
	if j != nil {
		dr.styles = j.Styles
		dr.cls = NewClassifier(j)
		for _, t := range j.Transactions {
			for _, k := range []string{RefTag, "fitid", "import-id", "bank-ref"} {
				if v := strings.TrimSpace(t.Tags[k]); v != "" {
					dr.refs[v] = t
				}
			}
		}
		if dr.com == "" {
			dr.com = MainCommodity(j)
		}
	}
	return dr
}

// bankLine is one line read from a file, before rules and learning.
type bankLine struct {
	row     int
	date    time.Time
	q       *big.Rat
	cur     string
	desc    string
	payee   string // the bank's name for the other party, when it has one
	memo    string
	ref     string
	pending bool
	balance string
	// For rules: a field by name, the whole line as one string, and a
	// template with %fields filled in.
	get    func(string) string
	whole  string
	expand func(string) string
}

// draft makes the line a draft transaction; false when a rule skips it.
func (dr *drafter) draft(l bankLine) (ImportRow, bool) {
	row := ImportRow{Row: l.row, Description: l.desc, Date: l.date.Format("2006-01-02"), Ref: l.ref, Pending: l.pending, Balance: l.balance}
	acct1, acct2, comment, from, payee := dr.acct1, dr.rules.Account2, dr.rules.Comment, "", ""
	for _, blk := range dr.rules.Ifs {
		hit := false
		for _, m := range blk.matchers {
			target := l.whole
			if m.field != "" {
				target = l.get(m.field)
			}
			if m.re.MatchString(target) {
				hit = true
				break
			}
		}
		if !hit {
			continue
		}
		if blk.skip {
			return row, false
		}
		if v, ok := blk.set["account2"]; ok {
			acct2, from = v, "rule"
		}
		if v, ok := blk.set["account1"]; ok {
			acct1 = v
		}
		if v, ok := blk.set["description"]; ok {
			payee, from = l.expand(v), "rule"
		}
		if v, ok := blk.set["comment"]; ok {
			comment = l.expand(v)
		}
	}
	c := firstNonEmpty(CommodityFor(dr.j, l.cur), dr.com)
	amt := Amount{c, l.q}
	row.Amount = dr.styles.Format(c, l.q)
	x, _ := l.q.Float64()
	text := strings.TrimSpace(l.desc + " " + l.payee)
	if dr.cls != nil && (payee == "" || acct2 == "") {
		g := dr.cls.Predict(text, x)
		if payee == "" && g.PayeeScore >= 0.5 {
			payee = g.Payee
		}
		for _, a := range g.Accounts {
			if a.Account != acct1 {
				row.Suggestions = append(row.Suggestions, a)
			}
		}
		if acct2 == "" && len(row.Suggestions) > 0 && row.Suggestions[0].P >= 0.45 {
			acct2, row.Score = row.Suggestions[0].Account, row.Suggestions[0].P
			if from == "" {
				from = "learned"
			}
		}
		// Beside a confident guess, a few percent is noise; with none, the
		// best three are still worth a tap.
		if len(row.Suggestions) > 0 && row.Suggestions[0].P >= 0.45 {
			keep := row.Suggestions[:1]
			for _, sg := range row.Suggestions[1:] {
				if sg.P >= 0.08 {
					keep = append(keep, sg)
				}
			}
			row.Suggestions = keep
		} else if len(row.Suggestions) > 3 {
			row.Suggestions = row.Suggestions[:3]
		}
	}
	if from == "rule" {
		row.Score = 1
	}
	if payee == "" {
		payee = tidyDescription(firstNonEmpty(l.payee, l.desc))
	}
	if acct2 == "" {
		acct2 = dr.opt.Unknown
		if acct2 == "" {
			if l.q.Sign() < 0 {
				acct2 = "Expenses:Unknown"
			} else {
				acct2 = "Income:Unknown"
			}
		}
	}
	row.From = from
	bean := dr.opt.Dialect == "beancount"
	amtText := dr.styles.Format(c, l.q)
	if bean {
		amtText = formatFor(dr.styles, amt, true)
	}
	status := "*"
	if l.pending {
		status = "!"
	}
	txn := NewTxn{Date: row.Date, Status: status, Payee: payee, Note: comment}
	if bean {
		txn.Payee, txn.Narration = payee, ""
	}
	meta := map[string]string{}
	if !strings.EqualFold(payee, l.desc) && l.desc != "" {
		meta["desc"] = l.desc
	}
	if l.ref != "" {
		meta[RefTag] = l.ref
	}
	if len(meta) > 0 {
		txn.Meta = meta
	}
	txn.Postings = []NewPosting{{Account: acct1, Amount: amtText}, {Account: acct2}}
	row.Txn = txn
	// Already written? By the bank's id first: certain. Then the same
	// amount on the account within three days: likely.
	if l.ref != "" {
		if t := dr.refs[l.ref]; t != nil {
			row.Duplicate, row.DupFile, row.DupLine, row.DupWhy = true, t.File, t.Line, "same bank id"
		} else if dr.seen[l.ref] {
			row.Duplicate, row.DupWhy = true, "twice in this file"
		}
		dr.seen[l.ref] = true
	}
	if !row.Duplicate && dr.j != nil {
		if t := findDuplicate(dr.j, acct1, amt, l.date, dr.out); t != nil {
			row.Duplicate, row.DupFile, row.DupLine = true, t.File, t.Line
			row.DupWhy = "same amount on " + lastPart(acct1) + " within 3 days"
			if t.Date.Equal(l.date) {
				row.DupWhy = "same amount on " + lastPart(acct1) + " the same day"
			}
		}
	}
	dr.out = append(dr.out, row)
	return row, true
}

func lastPart(a string) string {
	parts := strings.Split(a, ":")
	return parts[len(parts)-1]
}

func (dr *drafter) finish(newestFirstRule bool) []ImportRow {
	out := dr.out
	if newestFirstRule || newestFirst(out) {
		for a, b := 0, len(out)-1; a < b; a, b = a+1, b-1 {
			out[a], out[b] = out[b], out[a]
		}
	}
	sort.SliceStable(out, func(a, b int) bool { return out[a].Date < out[b].Date })
	return out
}

// ImportStatement turns a bank statement (OFX or CAMT) into draft
// transactions, with the same rules file a CSV takes (the fields a rule
// can match: date, description, payee, memo, amount, ref, type) and the
// same learning and checks.
func ImportStatement(st BankStatement, rules CsvRules, j *Journal, opt ImportOptions) []ImportRow {
	acct1 := firstNonEmpty(rules.Account1, opt.Account, "Assets:Unknown")
	com := firstNonEmpty(rules.Currency, CommodityFor(j, st.Currency), opt.Commodity)
	dr := newDrafter(j, rules, opt, acct1, com)
	for i, t := range st.Txns {
		d, err := time.Parse("2006-01-02", t.Date)
		if err != nil {
			dr.out = append(dr.out, ImportRow{Row: i + 1, Description: t.Description, Problem: fmt.Sprintf("date %q", t.Date)})
			continue
		}
		f := map[string]string{"date": t.Date, "description": t.Description, "payee": t.Payee, "memo": t.Memo,
			"amount": t.AmountText, "ref": t.Ref, "type": t.Type, "check": t.Check, "currency": t.Currency}
		get := func(k string) string { return f[strings.ToLower(k)] }
		whole := strings.Join([]string{t.Date, t.Description, t.Memo, t.AmountText, t.Type}, ",")
		dr.draft(bankLine{row: i + 1, date: d, q: t.Amount, cur: t.Currency, desc: t.Description, payee: t.Payee, memo: t.Memo,
			ref: t.Ref, pending: t.Pending, get: get, whole: whole,
			expand: func(tpl string) string {
				return strings.TrimSpace(fieldRefRe.ReplaceAllStringFunc(tpl, func(m string) string {
					if v, ok := f[strings.ToLower(m[1:])]; ok {
						return v
					}
					return m
				}))
			}})
	}
	return dr.finish(rules.NewestFirst)
}

// StatementCheck compares the balance a statement states with what the
// account will hold once its new lines are written: Expected is the
// bank's, Got the journal's after the import, both on the bank's day.
type StatementCheck struct {
	Date     string
	Expected string
	Got      string
	Diff     string
	Ok       bool
}

// CheckStatement works the check out for an import of st into account.
func CheckStatement(st BankStatement, rows []ImportRow, j *Journal, account string) *StatementCheck {
	if st.balance == nil || st.BalanceDate == "" || j == nil {
		return nil
	}
	at, err := time.Parse("2006-01-02", st.BalanceDate)
	if err != nil {
		return nil
	}
	com := firstNonEmpty(CommodityFor(j, st.Currency), MainCommodity(j))
	for _, r := range rows {
		if r.Problem == "" && len(r.Txn.Postings) > 0 {
			if a, err := ParseInput(r.Txn.Postings[0].Amount, "", j.Styles); err == nil && a.Commodity != "" {
				com = a.Commodity
				break
			}
		}
	}
	got := new(big.Rat)
	for _, t := range j.Transactions {
		if t.Date.After(at) {
			continue
		}
		for _, p := range t.Postings {
			if p.Account == account && p.Amount.Commodity == com && p.Amount.Q != nil {
				got.Add(got, p.Amount.Q)
			}
		}
	}
	for _, r := range rows {
		if r.Duplicate || r.Skip || r.Problem != "" || r.Date > st.BalanceDate {
			continue
		}
		if q := rowAmount(r); q != nil {
			got.Add(got, q)
		}
	}
	diff := new(big.Rat).Sub(st.balance, got)
	return &StatementCheck{Date: st.BalanceDate, Expected: j.Styles.Format(com, st.balance), Got: j.Styles.Format(com, got),
		Diff: j.Styles.Format(com, diff), Ok: diff.Sign() == 0}
}

// rowAmount reads back the amount of a draft's first posting.
func rowAmount(r ImportRow) *big.Rat {
	if len(r.Txn.Postings) == 0 {
		return nil
	}
	a, err := ParseInput(r.Txn.Postings[0].Amount, "", nil)
	if err != nil {
		return nil
	}
	return a.Q
}
