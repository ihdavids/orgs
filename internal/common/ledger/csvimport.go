package ledger

// Importing a bank's CSV export: each row becomes a draft transaction,
// categorised by rules (a subset of hledger's .csv.rules, so a rules file
// written for hledger works here) and, where no rule says, by what was
// written for similar descriptions before. Rows already in the journal
// are marked as duplicates rather than left out, so the person decides.
//
// Rules understood: skip N, separator, fields, date-format, currency,
// decimal-mark, newest-first, account1, account2, description, comment,
// and `if` blocks (one pattern a line, case insensitive regular
// expressions matched against the whole row, or `%field pattern`) setting
// account2, description, comment, or skip. With no fields line the header
// row is read: date, description/payee/merchant/memo/name, amount,
// debit/withdrawal/out, credit/deposit/in, balance.

import (
	"encoding/csv"
	"fmt"
	"math/big"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// CsvRules is a rules file read.
type CsvRules struct {
	Skip        int
	SkipSet     bool
	Separator   rune
	Fields      []string
	DateFormat  string
	Currency    string
	Comma       bool
	NewestFirst bool
	Account1    string
	Account2    string
	Description string
	Comment     string
	Ifs         []csvIf
}

type csvIf struct {
	matchers []csvMatch
	set      map[string]string
	skip     bool
}

type csvMatch struct {
	field string // "" for the whole row
	re    *regexp.Regexp
}

// ParseCsvRules reads a rules file's text.
func ParseCsvRules(text string) (CsvRules, error) {
	r := CsvRules{Separator: ','}
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	for i := 0; i < len(lines); i++ {
		ln := strings.TrimRight(lines[i], " \t")
		trim := strings.TrimSpace(ln)
		if trim == "" || strings.HasPrefix(trim, "#") || strings.HasPrefix(trim, ";") || strings.HasPrefix(trim, "*") {
			continue
		}
		w, rest := firstWord(trim)
		switch strings.ToLower(w) {
		case "skip":
			r.SkipSet = true
			if rest == "" {
				r.Skip = 1
			} else if n, err := strconv.Atoi(rest); err == nil {
				r.Skip = n
			}
		case "separator":
			switch strings.ToUpper(rest) {
			case "TAB", `\T`:
				r.Separator = '\t'
			case "SPACE":
				r.Separator = ' '
			case "SEMICOLON", ";":
				r.Separator = ';'
			default:
				if rest != "" {
					r.Separator = []rune(rest)[0]
				}
			}
		case "fields":
			for _, f := range strings.Split(rest, ",") {
				r.Fields = append(r.Fields, strings.ToLower(strings.TrimSpace(f)))
			}
		case "date-format":
			r.DateFormat = rest
		case "currency":
			r.Currency = rest
		case "decimal-mark":
			r.Comma = strings.TrimSpace(rest) == ","
		case "newest-first":
			r.NewestFirst = true
		case "account1":
			r.Account1 = rest
		case "account2":
			r.Account2 = rest
		case "description":
			r.Description = rest
		case "comment":
			r.Comment = rest
		case "if":
			blk := csvIf{set: map[string]string{}}
			pats, patLine := []string{}, []int{}
			if rest != "" {
				pats, patLine = append(pats, rest), append(patLine, i+1)
			}
			for i+1 < len(lines) {
				nx := strings.TrimRight(lines[i+1], " \t")
				if strings.TrimSpace(nx) == "" {
					i++
					if len(blk.set) > 0 || blk.skip {
						break
					}
					continue
				}
				if indented(nx) {
					i++
					k, v := firstWord(strings.TrimSpace(nx))
					if strings.ToLower(k) == "skip" {
						blk.skip = true
					} else {
						blk.set[strings.ToLower(k)] = v
					}
					continue
				}
				if len(blk.set) == 0 && !blk.skip {
					// Another pattern line of the same block.
					i++
					pats, patLine = append(pats, strings.TrimSpace(nx)), append(patLine, i+1)
					continue
				}
				break
			}
			for pi, p := range pats {
				m := csvMatch{}
				if strings.HasPrefix(p, "%") {
					f, pr := firstWord(p)
					m.field, p = strings.ToLower(f[1:]), pr
				}
				re, err := regexp.Compile("(?i)" + p)
				if err != nil {
					return r, fmt.Errorf("line %d: %v", patLine[pi], err)
				}
				m.re = re
				blk.matchers = append(blk.matchers, m)
			}
			r.Ifs = append(r.Ifs, blk)
		default:
			// Unknown rules are left alone (hledger has many).
		}
	}
	return r, nil
}

// ImportRow is a CSV row as a draft transaction.
type ImportRow struct {
	Row         int // the CSV row, from 1
	Date        string
	Description string
	Amount      string
	Balance     string `json:",omitempty"`
	// Where the account and payee came from: "rule", "learned" or "".
	From      string `json:",omitempty"`
	Score     float64
	Duplicate bool
	// The existing transaction it duplicates.
	DupFile string `json:",omitempty"`
	DupLine int    `json:",omitempty"`
	// Why it reads as written already: "same bank id", "same amount on
	// Chequing within 3 days".
	DupWhy string `json:",omitempty"`
	Skip   bool   `json:",omitempty"`
	// The bank's own id for the line, kept on the transaction as `ref`.
	Ref     string `json:",omitempty"`
	Pending bool   `json:",omitempty"`
	// What the journal teaches, best first, for a picker.
	Suggestions []AccountGuess `json:",omitempty"`
	Txn         NewTxn
	Problem string `json:",omitempty"`
}

// ImportOptions say what account the CSV is the statement of.
type ImportOptions struct {
	Account   string // account1 when the rules do not say
	Commodity string
	Unknown   string // account2 when nothing says: Expenses:Unknown / Income:Unknown
	Dialect   string
}

// ImportCsv reads a CSV's text into draft transactions.
func ImportCsv(text string, rules CsvRules, j *Journal, opt ImportOptions) ([]ImportRow, error) {
	rd := csv.NewReader(strings.NewReader(strings.TrimPrefix(text, "\ufeff")))
	rd.Comma = rules.Separator
	rd.FieldsPerRecord = -1
	rd.LazyQuotes = true
	recs, err := rd.ReadAll()
	if err != nil {
		return nil, err
	}
	fields := rules.Fields
	skip := rules.Skip
	if len(fields) == 0 {
		if len(recs) == 0 {
			return nil, fmt.Errorf("the file is empty")
		}
		h := headerOf(recs)
		if h < 0 {
			return nil, fmt.Errorf("could not tell which column is which: write a rules file with a fields line (fields date, description, amount)")
		}
		fields = fieldsFromHeader(recs[h])
		if !rules.SkipSet {
			skip = h + 1
		}
	}
	col := map[string]int{}
	for i, f := range fields {
		f = strings.ReplaceAll(f, "_", "-")
		if f != "" {
			if _, ok := col[f]; !ok {
				col[f] = i
			}
		}
	}
	if _, ok := col["date"]; !ok {
		return nil, fmt.Errorf("no date field")
	}
	_, hasAmt := col["amount"]
	_, hasIn := col["amount-in"]
	_, hasOut := col["amount-out"]
	if !hasAmt && !hasIn && !hasOut {
		return nil, fmt.Errorf("no amount field (amount, or amount-in and amount-out)")
	}
	acct1 := firstNonEmpty(rules.Account1, opt.Account, "Assets:Unknown")
	com := firstNonEmpty(rules.Currency, opt.Commodity)
	dr := newDrafter(j, rules, opt, acct1, com)
	for n, rec := range recs {
		if n < skip {
			continue
		}
		if len(rec) == 1 && strings.TrimSpace(rec[0]) == "" {
			continue
		}
		rec := rec
		get := func(f string) string {
			if i, ok := col[f]; ok && i < len(rec) {
				return strings.TrimSpace(rec[i])
			}
			return ""
		}
		desc := firstNonEmpty(get("description"), get("payee"), get("note"))
		if rules.Description != "" {
			desc = expandFields(rules.Description, rec, col)
		}
		d, err := parseCsvDate(get("date"), rules.DateFormat)
		if err != nil {
			dr.out = append(dr.out, ImportRow{Row: n + 1, Description: desc, Problem: err.Error()})
			continue
		}
		q, err := csvAmount(get, rules.Comma, hasAmt)
		if err != nil {
			dr.out = append(dr.out, ImportRow{Row: n + 1, Description: desc, Date: d.Format("2006-01-02"), Problem: err.Error()})
			continue
		}
		dr.draft(bankLine{row: n + 1, date: d, q: q, cur: get("currency"), desc: desc, ref: firstNonEmpty(get("ref"), get("id"), get("transaction-id")),
			balance: get("balance"), get: get, whole: strings.Join(rec, ","),
			expand: func(tpl string) string { return expandFields(tpl, rec, col) }})
	}
	return dr.finish(rules.NewestFirst), nil
}

func newestFirst(rows []ImportRow) bool {
	if len(rows) < 2 {
		return false
	}
	return rows[0].Date > rows[len(rows)-1].Date
}

func firstNonEmpty(xs ...string) string {
	for _, x := range xs {
		if strings.TrimSpace(x) != "" {
			return strings.TrimSpace(x)
		}
	}
	return ""
}

var fieldRefRe = regexp.MustCompile(`%([A-Za-z0-9_-]+)`)

// expandFields fills %1, %description in a rule's value from the row.
func expandFields(tpl string, rec []string, col map[string]int) string {
	return strings.TrimSpace(fieldRefRe.ReplaceAllStringFunc(tpl, func(m string) string {
		name := strings.ToLower(m[1:])
		if n, err := strconv.Atoi(name); err == nil {
			if n >= 1 && n <= len(rec) {
				return strings.TrimSpace(rec[n-1])
			}
			return ""
		}
		if i, ok := col[name]; ok && i < len(rec) {
			return strings.TrimSpace(rec[i])
		}
		return m
	}))
}

// headerOf is the row (in the first ten) that names a date column.
func headerOf(recs [][]string) int {
	for i := 0; i < len(recs) && i < 10; i++ {
		f := fieldsFromHeader(recs[i])
		hasDate, hasAmt := false, false
		for _, x := range f {
			hasDate = hasDate || x == "date"
			hasAmt = hasAmt || x == "amount" || x == "amount-in" || x == "amount-out"
		}
		if hasDate && hasAmt {
			return i
		}
	}
	return -1
}

func fieldsFromHeader(rec []string) []string {
	out := make([]string, len(rec))
	taken := map[string]bool{}
	for i, h := range rec {
		l := strings.ToLower(strings.TrimSpace(h))
		f := ""
		switch {
		case strings.Contains(l, "date") && !strings.Contains(l, "post") && !taken["date"]:
			f = "date"
		case strings.Contains(l, "date"):
			f = "date2"
		case l == "amount" || strings.HasPrefix(l, "amount (") || l == "value" || l == "transaction amount" || l == "cad$" || l == "usd$":
			f = "amount"
		case strings.Contains(l, "debit") || strings.Contains(l, "withdraw") || l == "out" || strings.Contains(l, "paid out") || strings.Contains(l, "money out"):
			f = "amount-out"
		case strings.Contains(l, "credit") || strings.Contains(l, "deposit") || l == "in" || strings.Contains(l, "paid in") || strings.Contains(l, "money in"):
			f = "amount-in"
		case strings.Contains(l, "balance"):
			f = "balance"
		case strings.Contains(l, "currency"):
			f = "currency"
		case strings.Contains(l, "desc") || strings.Contains(l, "payee") || strings.Contains(l, "merchant") || l == "name" || strings.Contains(l, "details") || strings.Contains(l, "narrative"):
			f = "description"
		case strings.Contains(l, "memo") || strings.Contains(l, "note") || strings.Contains(l, "reference"):
			f = "note"
		case strings.Contains(l, "category"):
			f = "category"
		}
		if f != "" && !taken[f] {
			taken[f] = true
			out[i] = f
		}
	}
	return out
}

func csvAmount(get func(string) string, comma, hasAmt bool) (*big.Rat, error) {
	num := func(s string) (*big.Rat, bool, error) {
		s = strings.TrimSpace(s)
		if s == "" {
			return nil, false, nil
		}
		neg := false
		if strings.HasPrefix(s, "(") && strings.HasSuffix(s, ")") {
			neg, s = true, s[1:len(s)-1]
		}
		s = strings.TrimSpace(strings.TrimRight(strings.TrimLeft(s, "$€£¥ "), " "))
		if strings.HasPrefix(s, "-") {
			neg, s = !neg, s[1:]
		}
		if strings.HasSuffix(s, "-") {
			neg, s = !neg, s[:len(s)-1]
		}
		s = strings.TrimLeft(s, "$€£¥ ")
		q, _, _, _, err := parseNumber(s, comma)
		if err != nil {
			return nil, false, err
		}
		if neg {
			q.Neg(q)
		}
		return q, true, nil
	}
	if hasAmt {
		if q, ok, err := num(get("amount")); err != nil || ok {
			if err == nil && !ok {
				return nil, fmt.Errorf("no amount")
			}
			return q, err
		}
	}
	total := new(big.Rat)
	in, okIn, err := num(get("amount-in"))
	if err != nil {
		return nil, err
	}
	out, okOut, err := num(get("amount-out"))
	if err != nil {
		return nil, err
	}
	if !okIn && !okOut {
		return nil, fmt.Errorf("no amount")
	}
	if okIn {
		total.Add(total, new(big.Rat).Abs(in))
	}
	if okOut {
		total.Sub(total, new(big.Rat).Abs(out))
	}
	return total, nil
}

// parseCsvDate reads a date with hledger's date-format (a strftime
// subset), or, with none, the usual ways banks write one.
func parseCsvDate(s, format string) (time.Time, error) {
	s = strings.TrimSpace(s)
	if format != "" {
		layout := strftimeLayout(format)
		if t, err := time.Parse(layout, s); err == nil {
			return t, nil
		}
		return time.Time{}, fmt.Errorf("%q does not read as %s", s, format)
	}
	if at := strings.IndexAny(s, " T"); at >= 8 {
		s = s[:at]
	}
	for _, l := range []string{"2006-01-02", "2006/01/02", "2006.01.02", "20060102", "01/02/2006", "1/2/2006", "01-02-2006", "02 Jan 2006", "2 Jan 2006", "Jan 2, 2006", "Jan 02, 2006", "02-Jan-2006", "2-Jan-2006", "02-Jan-06", "01/02/06", "1/2/06"} {
		if t, err := time.Parse(l, s); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("%q is not a date I can read: add date-format to the rules (e.g. %%d/%%m/%%Y)", s)
}

func strftimeLayout(f string) string {
	r := strings.NewReplacer("%Y", "2006", "%y", "06", "%m", "01", "%-m", "1", "%d", "02", "%-d", "2", "%e", "_2",
		"%b", "Jan", "%B", "January", "%h", "Jan", "%H", "15", "%M", "04", "%S", "05", "%p", "PM", "%I", "03", "%a", "Mon", "%A", "Monday")
	return r.Replace(f)
}

var spacesRe = regexp.MustCompile(`\s+`)
var refNoiseRe = regexp.MustCompile(`(?i)\b(pos|purchase|debit|visa|interac|e-transfer|#?\d{4,}|\d+/\d+)\b`)

// tidyDescription makes a bank's SHOUTED, numbered description a payee:
// `POS PURCHASE SAFEWAY #4521 VANCOUVER` -> `Safeway Vancouver`.
func tidyDescription(d string) string {
	d = refNoiseRe.ReplaceAllString(d, " ")
	d = strings.Trim(spacesRe.ReplaceAllString(d, " "), " -*#")
	if d == strings.ToUpper(d) {
		ws := strings.Fields(strings.ToLower(d))
		for i, w := range ws {
			if len(w) > 0 {
				ws[i] = strings.ToUpper(w[:1]) + w[1:]
			}
		}
		d = strings.Join(ws, " ")
	}
	return d
}

// findDuplicate is a transaction already written that this row is: the
// same account, the same amount, within three days, not already claimed
// by an earlier row.
func findDuplicate(j *Journal, acct string, amt Amount, d time.Time, claimed []ImportRow) *Transaction {
	taken := map[string]bool{}
	for _, r := range claimed {
		if r.Duplicate {
			taken[fmt.Sprintf("%s:%d", r.DupFile, r.DupLine)] = true
		}
	}
	var best *Transaction
	bestGap := 4 * 24 * time.Hour
	for _, t := range j.Transactions {
		gap := t.Date.Sub(d)
		if gap < 0 {
			gap = -gap
		}
		if gap > 3*24*time.Hour || taken[fmt.Sprintf("%s:%d", t.File, t.Line)] {
			continue
		}
		for _, p := range t.Postings {
			if p.Account == acct && p.Amount.Commodity == amt.Commodity && p.Amount.Q.Cmp(amt.Q) == 0 && gap < bestGap {
				best, bestGap = t, gap
			}
		}
	}
	return best
}
