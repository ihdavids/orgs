package ledger

// Writing a transaction: what quick entry, CSV import and the editors send
// the server becomes lines in the syntax of the file they go into, laid
// out the way that file is (date separator, indent, the column amounts end
// at), and placed in date order. Only the new lines are written; the file
// around them is not touched (see Traps: line edits).

import (
	"fmt"
	"math/big"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// NewPosting is one line of a transaction to write. Amount is as a person
// types it: `12.50`, `$12.50`, `12.50 CAD`, `-5`, `40+5.50` (worked out),
// or "" to leave it for the journal to work out.
type NewPosting struct {
	Account string
	Amount  string            `json:",omitempty"`
	Cost    string            `json:",omitempty"` // per unit: {100 CAD} / @ $100
	Price   string            `json:",omitempty"` // @ what one unit sold or bought for
	Status  string            `json:",omitempty"`
	Note    string            `json:",omitempty"`
	Meta    map[string]string `json:",omitempty"`
}

// NewTxn is a transaction to write.
type NewTxn struct {
	Date      string // YYYY-MM-DD
	Status    string `json:",omitempty"` // "*", "!" or ""
	Code      string `json:",omitempty"`
	Payee     string
	Narration string            `json:",omitempty"`
	Note      string            `json:",omitempty"`
	Tags      []string          `json:",omitempty"`
	Links     []string          `json:",omitempty"`
	Meta      map[string]string `json:",omitempty"`
	Postings  []NewPosting
}

// Layout is how a file lays a transaction out.
type Layout struct {
	Dialect   string
	DateSep   string // "/" or "-"
	Indent    string
	AmountEnd int // the column (in runes, from 0) an amount ends before
	// When the file lines amounts up on their left edge instead: the
	// column they start at (0: right-aligned on AmountEnd).
	AmountStart int
	// The commodity an amount with none is in.
	Commodity string
}

var txnHeadRe = regexp.MustCompile(`^(\d{4})([-/.])\d{1,2}[-/.]\d{1,2}`)

// LayoutOf learns a layout from a file's text (or a block's), falling back
// to each dialect's usual one.
func LayoutOf(text, dialect string, j *Journal) Layout {
	l := Layout{Dialect: dialect, DateSep: "-", Indent: "    ", AmountEnd: 52}
	switch dialect {
	case "beancount":
		l.Indent, l.AmountEnd = "  ", 50
	case "ledger":
		l.DateSep = "/"
	}
	lines := strings.Split(text, "\n")
	ends, starts := map[int]int{}, map[int]int{}
	indents := map[string]int{}
	seps := map[string]int{}
	inTxn := false
	for _, ln := range lines {
		if m := txnHeadRe.FindStringSubmatch(ln); m != nil && !strings.Contains(ln, " open ") && !strings.Contains(ln, " balance ") && !strings.Contains(ln, " price ") {
			seps[m[2]]++
			inTxn = true
			continue
		}
		if strings.TrimSpace(ln) == "" || !indented(ln) {
			inTxn = false
			continue
		}
		if !inTxn {
			continue
		}
		trim := strings.TrimSpace(ln)
		if strings.HasPrefix(trim, ";") || beanMetaRe.MatchString(trim) {
			continue
		}
		indents[ln[:len(ln)-len(strings.TrimLeft(ln, " \t"))]]++
		body := ln
		if at := commentAt(body); at >= 0 {
			body = strings.TrimRight(body[:at], " \t")
		}
		if at := strings.IndexAny(body, "{@="); at >= 0 {
			body = strings.TrimRight(body[:at], " \t")
		}
		// An amount follows two spaces (or a tab) after the account.
		if gap := amountGapRe.FindStringIndex(body); gap != nil {
			ends[utf8.RuneCountInString(body)]++
			starts[utf8.RuneCountInString(body[:gap[1]-1])]++
		}
	}
	l.DateSep = most(seps, l.DateSep)
	l.Indent = most(indents, l.Indent)
	if len(ends) > 0 {
		best, n := l.AmountEnd, 0
		for e, c := range ends {
			if c > n || (c == n && e > best) {
				best, n = e, c
			}
		}
		l.AmountEnd = best
		bs, ns := 0, 0
		for e, c := range starts {
			if c > ns || (c == ns && e > bs) {
				bs, ns = e, c
			}
		}
		// More amounts share a left edge than a right one: left-aligned.
		if ns > n {
			l.AmountStart = bs
		}
	}
	if j != nil {
		l.Commodity = MainCommodity(j)
	}
	return l
}

func most[K comparable](m map[K]int, def K) K {
	best, n := def, 0
	for k, c := range m {
		if c > n {
			best, n = k, c
		}
	}
	return best
}

// MainCommodity is the commodity a journal mostly counts in: the one most
// postings use (what they cost, for a purchase), or beancount's operating
// currency when it has none yet. Counting first matters for several
// journals read together: one beancount file's option must not decide for
// a ledger written in dollars.
func MainCommodity(j *Journal) string {
	count := map[string]int{}
	for _, t := range j.Transactions {
		for _, p := range t.Postings {
			if p.Cost != nil {
				count[p.Cost.Commodity]++
			} else {
				count[p.Amount.Commodity]++
			}
		}
	}
	delete(count, "")
	best, n := "", 0
	for c, k := range count {
		if k > n || (k == n && c < best) {
			best, n = c, k
		}
	}
	if best == "" {
		if oc := j.Options["operating_currency"]; oc != "" {
			return strings.Split(oc, ",")[0]
		}
	}
	return best
}

// ParseInput reads an amount as typed: `12.50`, `$12.50`, `-$5`, `12.50
// CAD`, `$40+5.50`, `(3*4.25) USD`, `1.000,50 EUR` with the journal's
// decimal comma. def is the commodity when none is written.
func ParseInput(s, def string, styles Styles) (Amount, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return Amount{}, fmt.Errorf("no amount")
	}
	comma := false
	if st, ok := styles[def]; ok && st.Comma {
		comma = true
	}
	if a, _, rest, err := parseAmount(s, def, comma); err == nil && strings.TrimSpace(rest) == "" {
		return a, nil
	}
	// An expression: take the commodity off the front or the back.
	com := ""
	body := s
	neg := false
	if strings.HasPrefix(body, "-") && !strings.HasPrefix(body, "-(") {
		if r, _ := utf8.DecodeRuneInString(body[1:]); commodityRune(r) {
			neg, body = true, body[1:]
		}
	}
	rs := []rune(body)
	i := 0
	for i < len(rs) && commodityRune(rs[i]) {
		i++
	}
	if i > 0 {
		com, body = string(rs[:i]), strings.TrimSpace(string(rs[i:]))
	} else {
		k := len(rs)
		for k > 0 && commodityRune(rs[k-1]) {
			k--
		}
		if k < len(rs) {
			com, body = string(rs[k:]), strings.TrimSpace(string(rs[:k]))
		}
	}
	if comma {
		body = strings.ReplaceAll(strings.ReplaceAll(body, ".", ""), ",", ".")
	}
	q, _, err := evalExpr(body)
	if err != nil {
		return Amount{}, fmt.Errorf("%q is not an amount: %v", s, err)
	}
	if neg {
		q.Neg(q)
	}
	if com == "" {
		com = def
	}
	return Amount{com, q}, nil
}

// FormatTxn writes a transaction in a layout's syntax. Amounts are written
// in the journal's style for their commodity.
func FormatTxn(t NewTxn, l Layout, styles Styles) ([]string, error) {
	d, err := time.Parse("2006-01-02", strings.ReplaceAll(strings.ReplaceAll(t.Date, "/", "-"), ".", "-"))
	if err != nil {
		return nil, fmt.Errorf("%q is not a date (YYYY-MM-DD)", t.Date)
	}
	if len(t.Postings) < 1 {
		return nil, fmt.Errorf("a transaction needs postings")
	}
	if styles == nil {
		styles = Styles{}
	}
	date := d.Format("2006" + l.DateSep + "01" + l.DateSep + "02")
	out := []string{}
	bean := l.Dialect == "beancount"
	var head strings.Builder
	head.WriteString(date)
	status := strings.TrimSpace(t.Status)
	if bean {
		if status == "" {
			status = "*"
		}
		head.WriteString(" " + status)
		if t.Payee != "" && t.Narration != "" {
			head.WriteString(" " + quote(t.Payee) + " " + quote(t.Narration))
		} else {
			head.WriteString(" " + quote(t.Payee+t.Narration))
		}
		for _, tg := range t.Tags {
			head.WriteString(" #" + cleanWord(tg))
		}
		for _, lk := range t.Links {
			head.WriteString(" ^" + cleanWord(lk))
		}
		if t.Note != "" {
			head.WriteString("  ; " + oneLine(t.Note))
		}
	} else {
		if status != "" {
			head.WriteString(" " + status)
		}
		if t.Code != "" {
			head.WriteString(" (" + oneLine(t.Code) + ")")
		}
		payee := oneLine(t.Payee)
		if t.Narration != "" && t.Narration != t.Payee {
			if l.Dialect == "hledger" {
				payee += " | " + oneLine(t.Narration)
			} else if t.Note == "" {
				t.Note = t.Narration
			} else {
				t.Note = t.Narration + " " + t.Note
			}
		}
		if payee != "" {
			head.WriteString(" " + payee)
		}
		note := oneLine(t.Note)
		if len(t.Tags) > 0 {
			tags := []string{}
			for _, tg := range t.Tags {
				tags = append(tags, cleanWord(tg))
			}
			if note != "" {
				note += " "
			}
			note += ":" + strings.Join(tags, ":") + ":"
		}
		if note != "" {
			head.WriteString("  ; " + note)
		}
	}
	out = append(out, head.String())
	for _, k := range sortedKeys(t.Meta) {
		out = append(out, metaLine(l, k, t.Meta[k]))
	}
	elided := 0
	for _, p := range t.Postings {
		acct := strings.TrimSpace(p.Account)
		if acct == "" {
			continue
		}
		line := l.Indent
		if p.Status != "" {
			line += p.Status + " "
		}
		line += acct
		if strings.TrimSpace(p.Amount) == "" {
			elided++
			if elided > 1 {
				return nil, fmt.Errorf("only one posting may leave its amount out")
			}
		} else {
			a, err := ParseInput(p.Amount, l.Commodity, styles)
			if err != nil {
				return nil, fmt.Errorf("%s: %v", acct, err)
			}
			if a.Commodity == "" && bean {
				return nil, fmt.Errorf("%s: %q needs a currency (beancount writes 12.50 CAD)", acct, p.Amount)
			}
			amt := formatFor(styles, a, bean)
			if p.Cost != "" {
				c, err := ParseInput(p.Cost, l.Commodity, styles)
				if err != nil {
					return nil, fmt.Errorf("%s: the cost: %v", acct, err)
				}
				amt += " {" + formatFor(styles, c, bean) + "}"
			}
			if p.Price != "" {
				pr, err := ParseInput(p.Price, l.Commodity, styles)
				if err != nil {
					return nil, fmt.Errorf("%s: the price: %v", acct, err)
				}
				amt += " @ " + formatFor(styles, pr, bean)
			}
			// Right-align the amount's number (not a trailing cost) on the
			// column the file uses, at least two spaces after the account.
			lead := amountLead(amt)
			pad := l.AmountEnd - utf8.RuneCountInString(line) - utf8.RuneCountInString(lead)
			if l.AmountStart > 0 {
				pad = l.AmountStart - utf8.RuneCountInString(line)
			}
			if pad < 2 {
				pad = 2
			}
			line += strings.Repeat(" ", pad) + amt
		}
		if p.Note != "" {
			line += "  ; " + oneLine(p.Note)
		}
		out = append(out, line)
		for _, k := range sortedKeys(p.Meta) {
			out = append(out, l.Indent+metaLine(l, k, p.Meta[k]))
		}
	}
	return out, nil
}

// Where an amount starts: after two spaces (or a tab) following the
// account, past the indent.
var amountGapRe = regexp.MustCompile(`\S(?: {2,}|\t\s*)\S`)

// The part of an amount that lines up: the amount itself, before a cost
// or price.
func amountLead(s string) string {
	if at := strings.IndexAny(s, "{@"); at > 0 {
		return strings.TrimRight(s[:at], " ")
	}
	return s
}

func formatFor(styles Styles, a Amount, bean bool) string {
	if !bean {
		return styles.Format(a.Commodity, a.Q)
	}
	// Beancount: the number, then the currency, no thousands marks unless
	// the file uses them.
	st := styles.style(a.Commodity)
	prec := st.Precision
	if _, ok := styles[a.Commodity]; !ok {
		prec = decimalsOf(a.Q)
	}
	return numberText(a.Q, prec, Style{Thousands: st.Thousands}) + " " + a.Commodity
}

// The decimals a quantity needs, at least two when it has a fraction.
func decimalsOf(q *big.Rat) int {
	if q.IsInt() {
		return 0
	}
	s := strings.TrimRight(q.FloatString(8), "0")
	n := len(s) - strings.Index(s, ".") - 1
	if n < 2 {
		n = 2
	}
	return n
}

func metaLine(l Layout, k, v string) string {
	if l.Dialect == "beancount" {
		return l.Indent + cleanWord(k) + ": " + quote(v)
	}
	return l.Indent + "; " + cleanWord(k) + ": " + oneLine(v)
}

func quote(s string) string {
	return `"` + strings.ReplaceAll(strings.ReplaceAll(oneLine(s), `\`, `\\`), `"`, `\"`) + `"`
}

func oneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func cleanWord(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || r == ':' || r == '#' || r == '^' {
			return '-'
		}
		return r
	}, strings.TrimSpace(s))
}

func sortedKeys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// InsertAfter is the line (from 1, within [from, to]) a transaction dated
// d goes after, to keep the file in date order: after the last
// transaction of that day or before, or, when every transaction is later,
// before the first of them (the line before it). With no transaction in
// the range, after the last line that is not blank. from and to bound a
// source block's lines; 0 and 0 is the whole file.
func InsertAfter(j *Journal, file string, lines []string, d time.Time, from, to int) int {
	if to == 0 || to > len(lines) {
		to = len(lines)
	}
	if from < 1 {
		from = 1
	}
	var before, after *Transaction
	for _, t := range j.Transactions {
		if t.File != file || t.Synthetic || t.Line < from || t.Line > to {
			continue
		}
		if !t.Date.After(d) {
			if before == nil || t.Date.After(before.Date) || (t.Date.Equal(before.Date) && t.Line > before.Line) {
				before = t
			}
		} else if after == nil || t.Line < after.Line {
			after = t
		}
	}
	switch {
	case before != nil:
		return before.EndLine
	case after != nil:
		return after.Line - 1
	}
	at := to
	for at >= from && strings.TrimSpace(lines[at-1]) == "" {
		at--
	}
	if at < from-1 {
		at = from - 1
	}
	return at
}

// Splice puts a transaction's lines after line `after` (from 1; 0 is the
// top), with a blank line between it and its neighbours.
func Splice(lines []string, after int, txn []string) ([]string, int) {
	if after < 0 {
		after = 0
	}
	if after > len(lines) {
		after = len(lines)
	}
	add := []string{}
	if after > 0 && strings.TrimSpace(lines[after-1]) != "" {
		add = append(add, "")
	}
	first := after + len(add) + 1
	add = append(add, txn...)
	if after < len(lines) && strings.TrimSpace(lines[after]) != "" {
		add = append(add, "")
	}
	out := make([]string, 0, len(lines)+len(add))
	out = append(out, lines[:after]...)
	out = append(out, add...)
	out = append(out, lines[after:]...)
	return out, first
}

// SetStatus marks a transaction (its header) or one posting cleared ("*"),
// pending ("!") or neither (""): ledger-mode's C-c C-c, a reconcile tick.
// line is the header's or the posting's line text; the answer is the line
// rewritten.
func SetStatus(line, status, dialect string, header bool) (string, error) {
	if header {
		m := regexp.MustCompile(`^(\S+)(\s+)([*!]|txn)?(\s*)(.*)$`).FindStringSubmatch(line)
		if m == nil || !txnHeadRe.MatchString(line) {
			return "", fmt.Errorf("not a transaction's first line")
		}
		rest := m[5]
		if dialect == "beancount" {
			if status == "" {
				status = "txn"
			}
			return m[1] + " " + status + " " + rest, nil
		}
		if status == "" {
			return m[1] + " " + rest, nil
		}
		return m[1] + " " + status + " " + rest, nil
	}
	ind := line[:len(line)-len(strings.TrimLeft(line, " \t"))]
	body := strings.TrimLeft(line, " \t")
	had := len(body) > 1 && (body[0] == '*' || body[0] == '!') && (body[1] == ' ' || body[1] == '\t')
	if had {
		body = strings.TrimLeft(body[1:], " \t")
	}
	if status != "" {
		body = status + " " + body
	}
	// Keep the amount on its column: the gap after the account gives up
	// (or takes) the two characters the status uses.
	shift := 0
	switch {
	case had && status == "":
		shift = 2
	case !had && status != "":
		shift = -2
	}
	if gap := postingGapRe.FindStringIndex(body); gap != nil && shift != 0 {
		width := gap[1] - gap[0] - 2 + shift
		if width < 2 {
			width = 2
		}
		body = body[:gap[0]+1] + strings.Repeat(" ", width) + body[gap[1]-1:]
	}
	return ind + body, nil
}

var postingGapRe = regexp.MustCompile(`\S {2,}\S`)
