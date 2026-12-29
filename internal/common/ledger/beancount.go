package ledger

// Beancount, read into the same Journal as ledger and hledger, so every
// report, chart and check answers for a .beancount file (or a beancount
// source block) the way it does for a ledger one, with no Python installed.
//
// What it reads: transactions (txn, *, ! and the letter flags) with payee,
// narration, #tags, ^links and metadata; postings with expressions, costs
// ({}, {10 USD}, {{100 USD}}, {10 # 5 USD}, a lot date and label) and
// prices (@, @@); open, close, commodity, balance, pad, price, option,
// include, pushtag/poptag, pushmeta/popmeta; note, document, event, query
// and custom are kept as Directives for the reports that want them.
//
// Where it differs from bean-check: lots are booked FIFO in the order the
// file is written (beancount books in date order and honours each
// account's booking method), and a plugin is noted, not run.

import (
	"fmt"
	"math/big"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"
)

// DialectOf is the syntax a file's name says it is written in.
func DialectOf(file string) string {
	switch strings.ToLower(filepath.Ext(file)) {
	case ".beancount", ".bean":
		return "beancount"
	case ".journal", ".hledger", ".hledger-journal":
		return "hledger"
	}
	return "ledger"
}

// LangDialect is the syntax a source block's language is.
func LangDialect(lang string) string {
	switch strings.ToLower(lang) {
	case "beancount", "bean":
		return "beancount"
	case "hledger":
		return "hledger"
	}
	return "ledger"
}

type lotSpec struct {
	Unit  *Amount // the cost of one unit (or of all, with Total)
	Total bool
	Empty bool // {}: whatever the lots held cost
	Date  *time.Time
	Label string
	// {10 # 5 USD}: the 5 USD added to the per-unit cost times quantity.
	hashTotal *Amount
}

type lot struct {
	Q     *big.Rat
	Unit  Amount
	Date  time.Time
	Label string
}

type beanAssert struct {
	File    string
	Line    int
	Date    time.Time
	Account string
	Amount  Amount
	Tol     *big.Rat
}

type beanPad struct {
	File    string
	Line    int
	Date    time.Time
	Account string
	Source  string
	used    bool
}

var beanDateRe = regexp.MustCompile(`^\d{4}[-/]\d{2}[-/]\d{2}$`)
var beanMetaRe = regexp.MustCompile(`^([a-z][A-Za-z0-9_-]*):(?:\s+(.*))?$`)
var beanCurrencyRe = regexp.MustCompile(`^[A-Z/][A-Z0-9'._/-]*$`)

// beanTokens splits a directive's arguments: "quoted strings" (unquoted),
// and words; a ; outside quotes ends them.
func beanTokens(s string) ([]string, []bool) {
	toks, quoted := []string{}, []bool{}
	rs := []rune(s)
	for i := 0; i < len(rs); {
		switch {
		case unicode.IsSpace(rs[i]):
			i++
		case rs[i] == ';':
			return toks, quoted
		case rs[i] == '"':
			var b strings.Builder
			j := i + 1
			for ; j < len(rs) && rs[j] != '"'; j++ {
				if rs[j] == '\\' && j+1 < len(rs) {
					j++
				}
				b.WriteRune(rs[j])
			}
			toks, quoted = append(toks, b.String()), append(quoted, true)
			i = j + 1
		default:
			j := i
			for j < len(rs) && !unicode.IsSpace(rs[j]) {
				j++
			}
			toks, quoted = append(toks, string(rs[i:j])), append(quoted, false)
			i = j
		}
	}
	return toks, quoted
}

func unquote(s string) string {
	t, _ := beanTokens(s)
	if len(t) == 0 {
		return ""
	}
	return t[0]
}

func (p *parser) beanLine(line, trim string, ln int, depth int) {
	if trim == "" {
		p.finish()
		return
	}
	if indented(line) {
		p.beanIndented(trim, ln)
		return
	}
	p.finish()
	switch line[0] {
	case ';', '*', '#', '%', '|', ':':
		// A comment, or an org heading (beancount files are often org).
		return
	}
	w, rest := firstWord(line)
	switch w {
	case "option":
		toks, _ := beanTokens(rest)
		if len(toks) >= 2 {
			k := toks[0]
			if have, ok := p.j.Options[k]; ok && have != "" {
				p.j.Options[k] = have + "," + toks[1]
			} else {
				p.j.Options[k] = toks[1]
			}
		}
		return
	case "plugin":
		name := unquote(rest)
		p.j.Options["plugin"] = strings.Trim(p.j.Options["plugin"]+","+name, ",")
		return
	case "include":
		p.include(unquote(rest), ln, depth)
		return
	case "pushtag":
		p.tags = append(p.tags, strings.TrimPrefix(strings.TrimSpace(stripComment(rest)), "#"))
		return
	case "poptag":
		t := strings.TrimPrefix(strings.TrimSpace(stripComment(rest)), "#")
		for i := len(p.tags) - 1; i >= 0; i-- {
			if p.tags[i] == t {
				p.tags = append(p.tags[:i], p.tags[i+1:]...)
				return
			}
		}
		p.problem(ln, "error", "poptag #%s: that tag was not pushed", t)
		return
	case "pushmeta":
		if m := beanMetaRe.FindStringSubmatch(stripComment(rest)); m != nil {
			if p.meta == nil {
				p.meta = map[string]string{}
			}
			p.meta[m[1]] = unquote(m[2])
		}
		return
	case "popmeta":
		delete(p.meta, strings.TrimSuffix(strings.TrimSpace(stripComment(rest)), ":"))
		return
	}
	if !beanDateRe.MatchString(w) {
		p.problem(ln, "error", "%q is not a directive beancount has", w)
		return
	}
	d, err := p.date(w)
	if err != nil {
		p.problem(ln, "error", "%v", err)
		return
	}
	kind, rest := firstWord(rest)
	switch kind {
	case "open":
		toks, _ := beanTokens(rest)
		if len(toks) == 0 {
			p.problem(ln, "error", "open names no account")
			return
		}
		acct := toks[0]
		if _, ok := p.j.Opens[acct]; ok {
			p.problem(ln, "error", "%s is opened twice", acct)
		}
		p.j.Opens[acct] = d
		if !p.seenAcct[acct] {
			p.seenAcct[acct] = true
			p.j.Accounts = append(p.j.Accounts, acct)
		}
		if len(toks) > 1 && !strings.HasPrefix(toks[1], `"`) {
			for _, c := range strings.Split(toks[1], ",") {
				if c = strings.TrimSpace(c); c != "" && beanCurrencyRe.MatchString(c) {
					p.j.Currencies[acct] = append(p.j.Currencies[acct], c)
				}
			}
		}
		p.curDir = &Directive{File: p.file, Line: ln, Date: d, Kind: "open", Account: acct, Args: toks[1:]}
		p.j.Directives = append(p.j.Directives, *p.curDir)
		p.curDir = &p.j.Directives[len(p.j.Directives)-1]
	case "close":
		acct := unquote(rest)
		p.j.Closes[acct] = d
	case "commodity":
		c := unquote(rest)
		if _, ok := p.j.Styles[c]; !ok && c != "" {
			p.j.Styles[c] = &Style{Space: true}
		}
		p.addDirective(d, ln, "commodity", "", []string{c})
	case "balance":
		toks, _ := beanTokens(rest)
		if len(toks) < 2 {
			p.problem(ln, "error", "balance needs an account and an amount")
			return
		}
		acct := toks[0]
		amtText := strings.TrimSpace(strings.TrimPrefix(stripComment(rest), acct))
		var tol *big.Rat
		if at := strings.Index(amtText, "~"); at >= 0 {
			// 100.00 ~ 0.01 USD: the tolerance is written before the currency.
			before, after := strings.TrimSpace(amtText[:at]), strings.TrimSpace(amtText[at+1:])
			tw, cur := firstWord(after)
			if t, ok := new(big.Rat).SetString(tw); ok {
				tol = t
			}
			amtText = before + " " + cur
		}
		a, st, err := p.beanAmount(amtText)
		if err != nil {
			p.problem(ln, "error", "balance: %v", err)
			return
		}
		if tol == nil {
			tol = halfUnit(st.Precision)
		}
		p.j.Styles.learn(a.Commodity, st)
		p.asserts = append(p.asserts, beanAssert{File: p.file, Line: ln, Date: d, Account: acct, Amount: a, Tol: tol})
	case "pad":
		toks, _ := beanTokens(rest)
		if len(toks) < 2 {
			p.problem(ln, "error", "pad needs the account and the account it is padded from")
			return
		}
		p.pads = append(p.pads, beanPad{File: p.file, Line: ln, Date: d, Account: toks[0], Source: toks[1]})
	case "price":
		com, r := firstWord(stripComment(rest))
		a, st, err := p.beanAmount(r)
		if err != nil {
			p.problem(ln, "error", "price: %v", err)
			return
		}
		p.j.Styles.learnSide(a.Commodity, st)
		p.j.Prices = append(p.j.Prices, Price{File: p.file, Line: ln, Date: d, Commodity: com, Price: a})
	case "note", "document", "event", "query", "custom":
		toks, _ := beanTokens(rest)
		acct := ""
		if (kind == "note" || kind == "document") && len(toks) > 0 {
			acct, toks = toks[0], toks[1:]
		}
		p.addDirective(d, ln, kind, acct, toks)
	default:
		if kind == "txn" || isBeanFlag(kind) {
			p.beanHeader(d, kind, rest, ln)
			return
		}
		// A transaction may leave its flag out when it has a narration.
		if strings.HasPrefix(kind, `"`) {
			p.beanHeader(d, "txn", kind+" "+rest, ln)
			return
		}
		p.problem(ln, "error", "%q is not a directive beancount has", kind)
	}
}

func isBeanFlag(s string) bool {
	if len(s) != 1 {
		return false
	}
	return strings.ContainsAny(s, "*!&#?%PSTCURM")
}

func halfUnit(prec int) *big.Rat {
	return new(big.Rat).SetFrac(big.NewInt(1), new(big.Int).Mul(big.NewInt(2), new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(prec)), nil)))
}

func (p *parser) addDirective(d time.Time, ln int, kind, acct string, args []string) {
	p.j.Directives = append(p.j.Directives, Directive{File: p.file, Line: ln, Date: d, Kind: kind, Account: acct, Args: args})
	p.curDir = &p.j.Directives[len(p.j.Directives)-1]
}

func (p *parser) beanHeader(d time.Time, flag, rest string, ln int) {
	t := &Transaction{File: p.file, Line: ln, EndLine: ln, Date: d, Tags: map[string]string{}, Dialect: "beancount"}
	switch flag {
	case "txn":
		t.Status = "*"
	default:
		t.Status = flag
	}
	if at := commentAt(rest); at >= 0 {
		t.Note = strings.TrimSpace(rest[at+1:])
	}
	toks, quoted := beanTokens(rest)
	strs := []string{}
	for i, tok := range toks {
		switch {
		case quoted[i]:
			strs = append(strs, tok)
		case strings.HasPrefix(tok, "#"):
			t.Tags[tok[1:]] = ""
		case strings.HasPrefix(tok, "^"):
			t.Links = append(t.Links, tok[1:])
		default:
			p.problem(ln, "error", "%q: a transaction line holds a flag, \"payee\", \"narration\", #tags and ^links", tok)
		}
	}
	switch len(strs) {
	case 0:
	case 1:
		t.Narration = strs[0]
	case 2:
		t.RawPayee, t.Narration = strs[0], strs[1]
	default:
		p.problem(ln, "error", "a transaction has a payee and a narration, not %d strings", len(strs))
		t.RawPayee, t.Narration = strs[0], strs[1]
	}
	t.Payee = t.RawPayee
	if t.Payee == "" {
		t.Payee = t.Narration
	}
	for _, tg := range p.tags {
		t.Tags[tg] = ""
	}
	for k, v := range p.meta {
		t.Tags[k] = v
	}
	p.cur, p.last = t, nil
}

func (p *parser) beanIndented(trim string, ln int) {
	if trim[0] == ';' {
		if p.cur != nil {
			p.indentedInTxn(trim, ln)
		}
		return
	}
	if m := beanMetaRe.FindStringSubmatch(trim); m != nil {
		v := ""
		if m[2] != "" {
			v = unquote(m[2])
			if !strings.HasPrefix(strings.TrimSpace(m[2]), `"`) {
				v = strings.TrimSpace(stripComment(m[2]))
			}
		}
		switch {
		case p.cur != nil && p.last != nil:
			p.last.Tags[m[1]] = v
			p.cur.EndLine = ln
		case p.cur != nil:
			p.cur.Tags[m[1]] = v
			p.cur.EndLine = ln
		case p.curDir != nil:
			if p.curDir.Meta == nil {
				p.curDir.Meta = map[string]string{}
			}
			p.curDir.Meta[m[1]] = v
			if p.curDir.Kind == "open" && p.curDir.Account != "" {
				if p.j.AccountMeta[p.curDir.Account] == nil {
					p.j.AccountMeta[p.curDir.Account] = map[string]string{}
				}
				p.j.AccountMeta[p.curDir.Account][strings.ToLower(m[1])] = v
			}
		}
		return
	}
	if p.cur == nil {
		if p.curDir == nil {
			p.problem(ln, "warning", "an indented line that is not part of a transaction")
		}
		return
	}
	p.cur.EndLine = ln
	po, err := p.beanPosting(trim, ln)
	if err != nil {
		p.problem(ln, "error", "%v", err)
		return
	}
	p.cur.Postings = append(p.cur.Postings, po)
	p.last = po
}

// beanAmount reads `10.00 USD`, `-5 HOOL`, `(10 + 2) / 4 USD`.
func (p *parser) beanAmount(s string) (Amount, Style, error) {
	s = strings.TrimSpace(s)
	num, cur := s, ""
	if at := strings.LastIndexAny(s, " \t"); at >= 0 {
		if c := strings.TrimSpace(s[at+1:]); beanCurrencyRe.MatchString(c) {
			num, cur = strings.TrimSpace(s[:at]), c
		}
	} else if beanCurrencyRe.MatchString(s) {
		return Amount{}, Style{}, fmt.Errorf("%q has no number", s)
	}
	if num == "" {
		return Amount{}, Style{}, fmt.Errorf("%q has no number", s)
	}
	st := Style{Space: true}
	if plainNumberRe.MatchString(num) {
		q, prec, thousands, _, err := parseNumber(strings.TrimLeft(num, "+-"), false)
		if err != nil {
			return Amount{}, st, err
		}
		if strings.HasPrefix(num, "-") {
			q.Neg(q)
		}
		st.Precision, st.Thousands = prec, thousands
		return Amount{cur, q}, st, nil
	}
	q, prec, err := evalExpr(num)
	if err != nil {
		return Amount{}, st, fmt.Errorf("%q: %v", num, err)
	}
	st.Precision = prec
	return Amount{cur, q}, st, nil
}

var plainNumberRe = regexp.MustCompile(`^[-+]?[0-9][0-9,]*(\.[0-9]*)?$|^[-+]?\.[0-9]+$`)

// evalExpr is beancount's arithmetic: + - * / and brackets on decimals.
// It also answers the most decimals written, for the commodity's style.
func evalExpr(s string) (*big.Rat, int, error) {
	e := &exprReader{s: strings.ReplaceAll(s, ",", "")}
	q, err := e.sum()
	if err != nil {
		return nil, 0, err
	}
	e.space()
	if e.i < len(e.s) {
		return nil, 0, fmt.Errorf("could not read %q", e.s[e.i:])
	}
	return q, e.prec, nil
}

type exprReader struct {
	s    string
	i    int
	prec int
}

func (e *exprReader) space() {
	for e.i < len(e.s) && (e.s[e.i] == ' ' || e.s[e.i] == '\t') {
		e.i++
	}
}

func (e *exprReader) sum() (*big.Rat, error) {
	q, err := e.product()
	if err != nil {
		return nil, err
	}
	for {
		e.space()
		if e.i >= len(e.s) || (e.s[e.i] != '+' && e.s[e.i] != '-') {
			return q, nil
		}
		op := e.s[e.i]
		e.i++
		r, err := e.product()
		if err != nil {
			return nil, err
		}
		if op == '+' {
			q.Add(q, r)
		} else {
			q.Sub(q, r)
		}
	}
}

func (e *exprReader) product() (*big.Rat, error) {
	q, err := e.unary()
	if err != nil {
		return nil, err
	}
	for {
		e.space()
		if e.i >= len(e.s) || (e.s[e.i] != '*' && e.s[e.i] != '/') {
			return q, nil
		}
		op := e.s[e.i]
		e.i++
		r, err := e.unary()
		if err != nil {
			return nil, err
		}
		if op == '*' {
			q.Mul(q, r)
		} else {
			if r.Sign() == 0 {
				return nil, fmt.Errorf("divides by zero")
			}
			q.Quo(q, r)
		}
	}
}

func (e *exprReader) unary() (*big.Rat, error) {
	e.space()
	if e.i < len(e.s) && (e.s[e.i] == '-' || e.s[e.i] == '+') {
		neg := e.s[e.i] == '-'
		e.i++
		q, err := e.unary()
		if err != nil {
			return nil, err
		}
		if neg {
			q.Neg(q)
		}
		return q, nil
	}
	if e.i < len(e.s) && e.s[e.i] == '(' {
		e.i++
		q, err := e.sum()
		if err != nil {
			return nil, err
		}
		e.space()
		if e.i >= len(e.s) || e.s[e.i] != ')' {
			return nil, fmt.Errorf("a bracket is not closed")
		}
		e.i++
		return q, nil
	}
	start := e.i
	for e.i < len(e.s) && (e.s[e.i] >= '0' && e.s[e.i] <= '9' || e.s[e.i] == '.') {
		e.i++
	}
	if start == e.i {
		return nil, fmt.Errorf("expected a number at %q", e.s[start:])
	}
	num := e.s[start:e.i]
	if at := strings.Index(num, "."); at >= 0 && len(num)-at-1 > e.prec {
		e.prec = len(num) - at - 1
	}
	if strings.HasPrefix(num, ".") {
		num = "0" + num
	}
	q, ok := new(big.Rat).SetString(num)
	if !ok {
		return nil, fmt.Errorf("%q is not a number", num)
	}
	return q, nil
}

func (p *parser) beanPosting(s string, ln int) (*Posting, error) {
	po := &Posting{Line: ln, Tags: map[string]string{}}
	if len(s) > 1 && isBeanFlag(s[:1]) && (s[1] == ' ' || s[1] == '\t') {
		po.Status, s = s[:1], strings.TrimSpace(s[1:])
	}
	if at := commentAt(s); at >= 0 {
		po.Note = strings.TrimSpace(s[at+1:])
		s = strings.TrimRight(s[:at], " \t")
	}
	acct, rest := firstWord(s)
	if acct == "" {
		return nil, fmt.Errorf("a posting with no account")
	}
	po.Account = acct
	if rest == "" {
		po.Elided = true
		return po, nil
	}
	amtText, costText, priceText, priceTotal := rest, "", "", false
	if at := strings.Index(amtText, "@"); at >= 0 {
		priceText = strings.TrimSpace(amtText[at+1:])
		if strings.HasPrefix(priceText, "@") {
			priceTotal, priceText = true, strings.TrimSpace(priceText[1:])
		}
		amtText = amtText[:at]
	}
	if at := strings.Index(amtText, "{"); at >= 0 {
		end := strings.LastIndex(amtText, "}")
		if end < at {
			return nil, fmt.Errorf("a cost with no closing }")
		}
		costText = strings.TrimSpace(amtText[at : end+1])
		amtText = amtText[:at]
	}
	amtText = strings.TrimSpace(amtText)
	if amtText == "" {
		return nil, fmt.Errorf("a posting with a cost or price needs an amount")
	}
	a, st, err := p.beanAmount(amtText)
	if err != nil {
		return nil, err
	}
	if a.Commodity == "" {
		return nil, fmt.Errorf("%q needs a currency", amtText)
	}
	p.j.Styles.learn(a.Commodity, st)
	po.Amount = a
	if costText != "" {
		spec, err := p.costSpec(costText)
		if err != nil {
			return nil, err
		}
		po.lot = spec
		if spec.Unit != nil {
			po.Cost = costOf(a, *spec.Unit, spec.Total)
		}
	}
	if priceText != "" {
		pr, pst, err := p.beanAmount(priceText)
		if err != nil {
			return nil, fmt.Errorf("the price: %v", err)
		}
		p.j.Styles.learnSide(pr.Commodity, pst)
		total := costOf(a, pr, priceTotal)
		po.Price = total
		if po.lot == nil {
			po.Cost = total
		}
		if a.Q.Sign() != 0 && p.cur != nil {
			unit := new(big.Rat).Quo(new(big.Rat).Abs(total.Q), new(big.Rat).Abs(a.Q))
			p.j.Prices = append(p.j.Prices, Price{File: p.file, Line: ln, Date: p.cur.Date, Commodity: a.Commodity, Price: Amount{pr.Commodity, unit}})
		}
	}
	return po, nil
}

// costSpec reads {}, {10 USD}, {{100 USD}}, {10 # 5 USD}, {10 USD, 2026-01-02, "lot"}.
func (p *parser) costSpec(s string) (*lotSpec, error) {
	total := strings.HasPrefix(s, "{{")
	inner := strings.TrimSuffix(strings.TrimPrefix(s, "{"), "}")
	if total {
		inner = strings.TrimSuffix(strings.TrimPrefix(inner, "{"), "}")
	}
	spec := &lotSpec{Total: total}
	for _, part := range strings.Split(inner, ",") {
		part = strings.TrimSpace(part)
		switch {
		case part == "" || part == "*":
		case beanDateRe.MatchString(part):
			d, err := p.date(part)
			if err != nil {
				return nil, err
			}
			spec.Date = &d
		case strings.HasPrefix(part, `"`):
			spec.Label = unquote(part)
		case strings.Contains(part, "#"):
			// per-unit # total: kept as the per-unit part; the total is
			// added when the posting is booked (rare by hand).
			bits := strings.SplitN(part, "#", 2)
			unitText := strings.TrimSpace(bits[0])
			totalText := strings.TrimSpace(bits[1])
			ta, _, err := p.beanAmount(totalText)
			if err != nil {
				return nil, err
			}
			if unitText == "" {
				spec.Unit, spec.Total = &ta, true
				continue
			}
			ua, _, err := p.beanAmount(unitText + " " + ta.Commodity)
			if err != nil {
				return nil, err
			}
			// Made a total when the posting is booked and its quantity known.
			spec.Unit = &Amount{ua.Commodity, ua.Q}
			spec.hashTotal = &ta
		default:
			a, st, err := p.beanAmount(part)
			if err != nil {
				return nil, fmt.Errorf("the cost: %v", err)
			}
			p.j.Styles.learnSide(a.Commodity, st)
			spec.Unit = &a
		}
	}
	spec.Empty = spec.Unit == nil
	return spec, nil
}

// book matches a transaction's cost postings against what each account
// holds: a purchase adds a lot, a sale takes lots FIFO (those at the cost
// it names, when it names one) and costs what they cost.
func (p *parser) book(t *Transaction) {
	for _, po := range t.Postings {
		spec := po.lot
		if spec == nil || po.Elided {
			continue
		}
		if spec.hashTotal != nil && spec.Unit != nil && !spec.Total {
			c := costOf(po.Amount, *spec.Unit, false)
			extra := new(big.Rat).Set(spec.hashTotal.Q)
			if po.Amount.Q.Sign() < 0 {
				extra.Neg(extra)
			}
			c.Q.Add(c.Q, extra)
			po.Cost = c
		}
		key := po.Account + "\x00" + po.Amount.Commodity
		q := po.Amount.Q
		if q.Sign() > 0 {
			if po.Cost == nil {
				p.problem(po.Line, "error", "{} on a purchase: write what one %s cost", po.Amount.Commodity)
				continue
			}
			unit := Amount{po.Cost.Commodity, new(big.Rat).Quo(new(big.Rat).Abs(po.Cost.Q), q)}
			d := t.Date
			if spec.Date != nil {
				d = *spec.Date
			}
			p.lots[key] = append(p.lots[key], lot{Q: new(big.Rat).Set(q), Unit: unit, Date: d, Label: spec.Label})
			continue
		}
		need := new(big.Rat).Neg(q)
		held := p.lots[key]
		cost := Mixed{}
		for i := range held {
			if need.Sign() == 0 {
				break
			}
			l := &held[i]
			if l.Q.Sign() == 0 {
				continue
			}
			if spec.Unit != nil && !spec.Total && (l.Unit.Commodity != spec.Unit.Commodity || !p.j.Styles.nearZero(l.Unit.Commodity, new(big.Rat).Sub(l.Unit.Q, spec.Unit.Q))) {
				continue
			}
			if spec.Date != nil && !l.Date.Equal(*spec.Date) {
				continue
			}
			if spec.Label != "" && l.Label != spec.Label {
				continue
			}
			take := new(big.Rat).Set(need)
			if l.Q.Cmp(take) < 0 {
				take.Set(l.Q)
			}
			l.Q.Sub(l.Q, take)
			need.Sub(need, take)
			cost.Add(l.Unit.Commodity, new(big.Rat).Mul(take, l.Unit.Q))
		}
		kept := held[:0]
		for _, l := range held {
			if l.Q.Sign() != 0 {
				kept = append(kept, l)
			}
		}
		p.lots[key] = kept
		if need.Sign() != 0 && spec.Unit == nil {
			p.problem(po.Line, "error", "%s holds %s fewer %s than this sells", po.Account, need.FloatString(p.j.Styles.style(po.Amount.Commodity).Precision), po.Amount.Commodity)
		}
		if po.Cost == nil {
			cs := cost.Commodities()
			if len(cs) == 1 {
				po.Cost = &Amount{cs[0], new(big.Rat).Neg(cost[cs[0]])}
			}
		}
	}
}

// beanPost runs the checks that need the whole journal: accounts opened
// before they are used and not used after they close, and balance
// assertions (at the start of their day, with subaccounts), filling pads
// as it goes.
func (p *parser) beanPost() {
	auto := strings.Contains(p.j.Options["plugin"], "auto_accounts")
	for _, t := range p.j.Transactions {
		if t.Dialect != "beancount" || auto {
			continue
		}
		for _, po := range t.Postings {
			open, ok := p.j.Opens[po.Account]
			switch {
			case !ok:
				p.j.Problems = append(p.j.Problems, Problem{File: t.File, Line: po.Line, Severity: "error", Msg: fmt.Sprintf("%s is not opened (add: %s open %s)", po.Account, t.Date.Format("2006-01-02"), po.Account)})
			case t.Date.Before(open):
				p.j.Problems = append(p.j.Problems, Problem{File: t.File, Line: po.Line, Severity: "error", Msg: fmt.Sprintf("%s is used before it is opened on %s", po.Account, open.Format("2006-01-02"))})
			default:
				if cl, ok := p.j.Closes[po.Account]; ok && t.Date.After(cl) {
					p.j.Problems = append(p.j.Problems, Problem{File: t.File, Line: po.Line, Severity: "error", Msg: fmt.Sprintf("%s is used after it was closed on %s", po.Account, cl.Format("2006-01-02"))})
				}
				if cs := p.j.Currencies[po.Account]; len(cs) > 0 && !contains(cs, po.Amount.Commodity) {
					p.j.Problems = append(p.j.Problems, Problem{File: t.File, Line: po.Line, Severity: "error", Msg: fmt.Sprintf("%s holds only %s, not %s", po.Account, strings.Join(cs, ", "), po.Amount.Commodity)})
				}
			}
		}
	}
	sort.SliceStable(p.asserts, func(i, k int) bool { return p.asserts[i].Date.Before(p.asserts[k].Date) })
	sort.SliceStable(p.pads, func(i, k int) bool { return p.pads[i].Date.Before(p.pads[k].Date) })
	var today []*beanPad
	var day time.Time
	for _, a := range p.asserts {
		if !a.Date.Equal(day) {
			for _, pd := range today {
				pd.used = true
			}
			today, day = nil, a.Date
		}
		have := p.treeBalanceBefore(a.Account, a.Date).Get(a.Amount.Commodity)
		diff := new(big.Rat).Sub(a.Amount.Q, have)
		// The latest pad of this account before the assertion that no
		// assertion has come after yet.
		var pad *beanPad
		for i := range p.pads {
			pd := &p.pads[i]
			if pd.Account == a.Account && pd.Date.Before(a.Date) && !pd.used {
				pad = pd
			}
		}
		if pad != nil {
			if diff.Sign() != 0 {
				t := &Transaction{File: pad.File, Line: pad.Line, EndLine: pad.Line, Date: pad.Date, Status: "P", Dialect: "beancount", Synthetic: true,
					Tags: map[string]string{}, Payee: fmt.Sprintf("(Padding inserted for Balance of %s for difference %s)", a.Account, p.j.Styles.Format(a.Amount.Commodity, diff))}
				t.Narration = t.Payee
				t.Postings = []*Posting{
					{Line: pad.Line, Account: pad.Account, Amount: Amount{a.Amount.Commodity, diff}, Tags: map[string]string{}},
					{Line: pad.Line, Account: pad.Source, Amount: Amount{a.Amount.Commodity, new(big.Rat).Neg(diff)}, Tags: map[string]string{}},
				}
				p.j.Transactions = append(p.j.Transactions, t)
			}
			// Used once its day's assertions are done: the other
			// currencies asserted the same day still use it.
			today = append(today, pad)
			continue
		}
		if new(big.Rat).Abs(diff).Cmp(a.Tol) > 0 {
			p.j.Problems = append(p.j.Problems, Problem{File: a.File, Line: a.Line, Severity: "error",
				Msg: fmt.Sprintf("balance failed: %s is %s on %s, not %s (off by %s)", a.Account, p.j.Styles.Format(a.Amount.Commodity, have), a.Date.Format("2006-01-02"),
					p.j.Styles.Format(a.Amount.Commodity, a.Amount.Q), p.j.Styles.Format(a.Amount.Commodity, diff))})
		}
	}
	for _, pd := range today {
		pd.used = true
	}
	for _, pd := range p.pads {
		if !pd.used {
			p.j.Problems = append(p.j.Problems, Problem{File: pd.File, Line: pd.Line, Severity: "warning",
				Msg: fmt.Sprintf("pad %s is not used: no balance of %s comes after it", pd.Account, pd.Account)})
		}
	}
}

func contains(xs []string, x string) bool {
	for _, y := range xs {
		if y == x {
			return true
		}
	}
	return false
}

// treeBalanceBefore is what an account and its subaccounts held at the
// start of a day.
func (p *parser) treeBalanceBefore(acct string, d time.Time) Mixed {
	out := Mixed{}
	for _, t := range p.j.Transactions {
		if !t.Date.Before(d) {
			continue
		}
		for _, po := range t.Postings {
			if po.Account == acct || strings.HasPrefix(po.Account, acct+":") {
				out.AddAmount(po.Amount)
			}
		}
	}
	return out
}
