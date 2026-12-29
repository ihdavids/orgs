package ledger

// Compiling a query's expressions to closures: see bql.go.

import (
	"fmt"
	"hash/fnv"
	"math/big"
	"regexp"
	"sort"
	"strings"
	"time"
)

type bqlFn func(c *bqlCtx) any

// bqlCtx is the row an expression is evaluated on: a posting of a
// transaction (no posting for FROM), the running balance, and a group's
// aggregates.
type bqlCtx struct {
	t    *Transaction
	p    *Posting
	bal  *bqlInv
	accs []bqlAcc
}

type bqlExpr struct {
	fn    bqlFn
	typ   string
	agg   bool // has an aggregate in it
	konst bool
}

type bqlAggUse struct {
	arg    bqlFn // nil for count(*)
	newAcc func() bqlAcc
}

type bqlEnv struct {
	j        *Journal
	q        string
	now      time.Time
	at       time.Time // what an aggregate is valued at
	db       *PriceDB
	entry    bool // compiling FROM: transactions, no postings
	allowAgg bool
	inAgg    bool
	needBal  bool
	aggs     []*bqlAggUse
	firstUse map[string]time.Time
}

func (e *bqlEnv) prices() *PriceDB {
	if e.db == nil {
		e.db = e.j.PriceDB()
	}
	return e.db
}

func (e *bqlEnv) errAt(n *bqlNode, hint, format string, args ...interface{}) error {
	return bqlErrAt(e.q, n.pos, hint, format, args...)
}

// ---------------------------------------------------------------------------
// Columns
// ---------------------------------------------------------------------------

type bqlColumn struct {
	typ     string
	posting bool // a posting's, not available in FROM
	fn      bqlFn
	about   string
}

// bqlHeldCost is what a posting's units are held at: a lot's cost, or
// ledger's @ (which ledger keeps as the lot price); not beancount's @,
// which is a conversion.
func bqlHeldCost(t *Transaction, p *Posting) *Amount {
	if p.Cost == nil {
		return nil
	}
	if t.Dialect == "beancount" && p.Cost == p.Price {
		return nil
	}
	return p.Cost
}

func bqlPosOf(t *Transaction, p *Posting) bqlPos {
	pos := bqlPos{Units: p.Amount, Cost: bqlHeldCost(t, p)}
	if pos.Units.Q == nil {
		pos.Units.Q = new(big.Rat)
	}
	if pos.Cost != nil {
		d := t.Date
		if p.lot != nil {
			if p.lot.Date != nil {
				d = *p.lot.Date
			}
			pos.Label = p.lot.Label
		}
		pos.Date = &d
	}
	return pos
}

func bqlTags(t *Transaction, p *Posting) []string {
	out := []string{}
	for k, v := range t.Tags {
		if v == "" {
			out = append(out, k)
		}
	}
	if p != nil {
		for k, v := range p.Tags {
			if v == "" && !contains(out, k) {
				out = append(out, k)
			}
		}
	}
	sort.Strings(out)
	return out
}

func bqlID(t *Transaction) string {
	h := fnv.New64a()
	fmt.Fprintf(h, "%s\x00%d\x00%s\x00%s", t.File, t.Line, t.Date.Format("2006-01-02"), t.Description())
	return fmt.Sprintf("%016x", h.Sum64())
}

var bqlColumns = map[string]bqlColumn{
	"date":        {"date", false, func(c *bqlCtx) any { return c.t.Date }, "the transaction's date"},
	"year":        {"number", false, func(c *bqlCtx) any { return bqlRat(c.t.Date.Year()) }, "the date's year"},
	"month":       {"number", false, func(c *bqlCtx) any { return bqlRat(int(c.t.Date.Month())) }, "the date's month, 1-12"},
	"day":         {"number", false, func(c *bqlCtx) any { return bqlRat(c.t.Date.Day()) }, "the date's day of the month"},
	"flag":        {"string", false, func(c *bqlCtx) any { return c.t.Status }, "the transaction's flag: * ! or another letter"},
	"payee":       {"string", false, func(c *bqlCtx) any { return c.t.RawPayee }, "the payee as written"},
	"narration":   {"string", false, func(c *bqlCtx) any { return c.t.Narration }, "beancount's narration, hledger's note after |"},
	"description": {"string", false, func(c *bqlCtx) any { return c.t.Description() }, "payee | narration"},
	"tags":        {"set", false, func(c *bqlCtx) any { return bqlTags(c.t, c.p) }, "the tags (with a posting's own)"},
	"links":       {"set", false, func(c *bqlCtx) any { return append([]string{}, c.t.Links...) }, "beancount's ^links"},
	"filename":    {"string", false, func(c *bqlCtx) any { return c.t.File }, "the file it is written in"},
	"lineno":      {"number", false, func(c *bqlCtx) any { return bqlRat(c.t.Line) }, "the transaction's line"},
	"location": {"string", false, func(c *bqlCtx) any {
		if c.p != nil {
			return fmt.Sprintf("%s:%d", c.t.File, c.p.Line)
		}
		return fmt.Sprintf("%s:%d", c.t.File, c.t.Line)
	}, "file:line of the posting"},
	"type": {"string", false, func(c *bqlCtx) any { return "transaction" }, "the kind of entry"},
	"id":   {"string", false, func(c *bqlCtx) any { return bqlID(c.t) }, "a hash naming the transaction"},
	"accounts": {"set", false, func(c *bqlCtx) any {
		out := []string{}
		for _, p := range c.t.Postings {
			if !contains(out, p.Account) {
				out = append(out, p.Account)
			}
		}
		return out
	}, "every account the transaction posts to"},
	"account": {"string", true, func(c *bqlCtx) any { return c.p.Account }, "the posting's account"},
	"other_accounts": {"set", true, func(c *bqlCtx) any {
		out := []string{}
		for _, p := range c.t.Postings {
			if p != c.p && p.Account != c.p.Account && !contains(out, p.Account) {
				out = append(out, p.Account)
			}
		}
		return out
	}, "the transaction's other accounts"},
	"number":   {"number", true, func(c *bqlCtx) any { return new(big.Rat).Set(bqlQ(c.p.Amount)) }, "the units' number"},
	"currency": {"string", true, func(c *bqlCtx) any { return c.p.Amount.Commodity }, "the units' commodity"},
	"cost_number": {"number", true, func(c *bqlCtx) any {
		h := bqlHeldCost(c.t, c.p)
		if h == nil || bqlQ(c.p.Amount).Sign() == 0 {
			return nil
		}
		return new(big.Rat).Quo(new(big.Rat).Abs(bqlQ(*h)), new(big.Rat).Abs(bqlQ(c.p.Amount)))
	}, "what one unit cost"},
	"cost_currency": {"string", true, func(c *bqlCtx) any {
		if h := bqlHeldCost(c.t, c.p); h != nil {
			return h.Commodity
		}
		return nil
	}, "the currency it cost in"},
	"cost_date": {"date", true, func(c *bqlCtx) any {
		if p := bqlPosOf(c.t, c.p); p.Date != nil {
			return *p.Date
		}
		return nil
	}, "the lot's date"},
	"cost_label": {"string", true, func(c *bqlCtx) any {
		if c.p.lot != nil && c.p.lot.Label != "" {
			return c.p.lot.Label
		}
		return nil
	}, "the lot's label"},
	"position": {"position", true, func(c *bqlCtx) any { return bqlPosOf(c.t, c.p) }, "units {cost}"},
	"price": {"amount", true, func(c *bqlCtx) any {
		if c.p.Price == nil || bqlQ(c.p.Amount).Sign() == 0 {
			return nil
		}
		return Amount{c.p.Price.Commodity, new(big.Rat).Quo(new(big.Rat).Abs(bqlQ(*c.p.Price)), new(big.Rat).Abs(bqlQ(c.p.Amount)))}
	}, "the @ price of one unit"},
	"weight": {"amount", true, func(c *bqlCtx) any {
		if c.p.Cost != nil {
			return *c.p.Cost
		}
		return Amount{c.p.Amount.Commodity, bqlQ(c.p.Amount)}
	}, "what the posting balances with: its cost or price, else its units"},
	"balance": {"inventory", true, func(c *bqlCtx) any { return c.bal }, "the running total of the rows so far"},
}

// ---------------------------------------------------------------------------
// Functions
// ---------------------------------------------------------------------------

type bqlFunc struct {
	min, max int // max -1: any number
	// The result's type for the arguments', or "" and what is wrong.
	check func(ts []string) (string, string)
	build func(e *bqlEnv, args []bqlExpr) bqlFn
	about string
}

func bqlLoose(t string) bool { return t == "any" || t == "null" }

func bqlOneOf(t string, ok ...string) bool {
	if bqlLoose(t) {
		return true
	}
	for _, o := range ok {
		if t == o {
			return true
		}
	}
	return false
}

// bqlSig is a check for fixed argument types, each "a|b" for either.
func bqlSig(result string, params ...string) func([]string) (string, string) {
	return func(ts []string) (string, string) {
		for i, t := range ts {
			if i >= len(params) {
				break
			}
			if !bqlOneOf(t, strings.Split(params[i], "|")...) {
				return "", fmt.Sprintf("argument %d is %s, not %s", i+1, t, strings.ReplaceAll(params[i], "|", " or "))
			}
		}
		return result, ""
	}
}

// bqlEval evaluates every argument and hands them to f.
func bqlEval(f func(c *bqlCtx, v []any) any) func(e *bqlEnv, args []bqlExpr) bqlFn {
	return func(e *bqlEnv, args []bqlExpr) bqlFn {
		return func(c *bqlCtx) any {
			v := make([]any, len(args))
			for i, a := range args {
				v[i] = a.fn(c)
			}
			return f(c, v)
		}
	}
}

func bqlStrArg(v any) (string, bool) { s, ok := v.(string); return s, ok }

func bqlAccountParts(v any) ([]string, bool) {
	s, ok := v.(string)
	if !ok {
		return nil, false
	}
	return strings.Split(s, ":"), true
}

// bqlDateArg is when a function values or converts: its own date
// argument, else the row's date, else (for an aggregate, which has no one
// row) the query's valuation date.
func bqlDateArg(e *bqlEnv, args []bqlExpr, i int) func(c *bqlCtx, v []any) time.Time {
	return func(c *bqlCtx, v []any) time.Time {
		if i < len(v) {
			if d, ok := v[i].(time.Time); ok {
				return d
			}
			if s, ok := v[i].(string); ok {
				if d, ok := bqlParseDate(s); ok {
					return d
				}
			}
		}
		if args[0].agg || c == nil || c.t == nil {
			return e.at
		}
		return c.t.Date
	}
}

func (e *bqlEnv) valueOf(x any, at time.Time) any {
	switch v := x.(type) {
	case bqlPos:
		if v.Cost == nil {
			return v.Units
		}
		if a, ok := e.prices().Convert(v.Units, v.Cost.Commodity, at); ok {
			return a
		}
		return v.Units
	case *bqlInv:
		out := bqlNewInv()
		for k, l := range v.m {
			u := Amount{k.com, l.units}
			if k.cur != "" {
				if a, ok := e.prices().Convert(u, k.cur, at); ok {
					out.add(a, nil)
					continue
				}
			}
			out.add(u, nil)
		}
		return out
	case Amount:
		return v
	}
	return nil
}

func (e *bqlEnv) convert(x any, cur string, at time.Time) any {
	switch v := x.(type) {
	case Amount:
		a, _ := e.prices().Convert(v, cur, at)
		return a
	case bqlPos:
		a, _ := e.prices().Convert(v.Units, cur, at)
		return a
	case *bqlInv:
		out := bqlNewInv()
		for c, q := range v.units() {
			a, _ := e.prices().Convert(Amount{c, q}, cur, at)
			out.add(a, nil)
		}
		return out
	}
	return nil
}

func bqlUnits(x any) any {
	switch v := x.(type) {
	case Amount:
		return v
	case bqlPos:
		return v.Units
	case *bqlInv:
		return bqlInvOf(v.units())
	}
	return nil
}

func bqlCost(x any) any {
	switch v := x.(type) {
	case Amount:
		return v
	case bqlPos:
		if v.Cost != nil {
			return *v.Cost
		}
		return v.Units
	case *bqlInv:
		return bqlInvOf(v.cost())
	}
	return nil
}

func bqlAbs(x any) any {
	switch v := x.(type) {
	case *big.Rat:
		return new(big.Rat).Abs(v)
	case Amount:
		if bqlQ(v).Sign() < 0 {
			return bqlNeg(v)
		}
		return v
	case bqlPos:
		if bqlQ(v.Units).Sign() < 0 {
			return bqlNeg(v)
		}
		return v
	case *bqlInv:
		out := bqlNewInv()
		for k, l := range v.m {
			if l.units.Sign() < 0 {
				out.addLot(k, new(big.Rat).Neg(l.units), new(big.Rat).Neg(l.cost))
			} else {
				out.addLot(k, l.units, l.cost)
			}
		}
		return out
	}
	return nil
}

func (e *bqlEnv) regex(pat string) (*regexp.Regexp, error) {
	return regexp.Compile("(?i)" + pat)
}

// bqlRegexFn compiles a pattern once when it is a constant, else each time
// (keeping the last).
func (e *bqlEnv) regexFn(pat bqlExpr, n *bqlNode) (func(c *bqlCtx) *regexp.Regexp, error) {
	if pat.konst {
		s, ok := pat.fn(nil).(string)
		if !ok {
			return func(*bqlCtx) *regexp.Regexp { return nil }, nil
		}
		re, err := e.regex(s)
		if err != nil {
			return nil, e.errAt(n, "", "%q is not a regular expression: %v", s, err)
		}
		return func(*bqlCtx) *regexp.Regexp { return re }, nil
	}
	cache := map[string]*regexp.Regexp{}
	return func(c *bqlCtx) *regexp.Regexp {
		s, ok := pat.fn(c).(string)
		if !ok {
			return nil
		}
		if re, ok := cache[s]; ok {
			return re
		}
		re, _ := e.regex(s)
		cache[s] = re
		return re
	}, nil
}

var bqlFuncs map[string]bqlFunc

func init() {
	dateOf := func(f func(d time.Time) any) func(e *bqlEnv, args []bqlExpr) bqlFn {
		return bqlEval(func(c *bqlCtx, v []any) any {
			if d, ok := v[0].(time.Time); ok {
				return f(d)
			}
			if s, ok := v[0].(string); ok {
				if d, ok := bqlParseDate(s); ok {
					return f(d)
				}
			}
			return nil
		})
	}
	str := func(f func(s string) any) func(e *bqlEnv, args []bqlExpr) bqlFn {
		return bqlEval(func(c *bqlCtx, v []any) any {
			if s, ok := v[0].(string); ok {
				return f(s)
			}
			return nil
		})
	}
	amountTyped := func(ts []string) (string, string) {
		if !bqlOneOf(ts[0], "amount", "position", "inventory") {
			return "", fmt.Sprintf("argument 1 is %s, not an amount, position or inventory", ts[0])
		}
		switch ts[0] {
		case "position":
			return "amount", ""
		case "inventory":
			return "inventory", ""
		case "amount":
			return "amount", ""
		}
		return "any", ""
	}
	sameType := func(ok ...string) func(ts []string) (string, string) {
		return func(ts []string) (string, string) {
			if !bqlOneOf(ts[0], ok...) {
				return "", fmt.Sprintf("argument 1 is %s, not %s", ts[0], strings.Join(ok, " or "))
			}
			return ts[0], ""
		}
	}
	bqlFuncs = map[string]bqlFunc{
		"units": {1, 1, amountTyped, bqlEval(func(c *bqlCtx, v []any) any { return bqlUnits(v[0]) }), "the units of a position or inventory"},
		"cost":  {1, 1, amountTyped, bqlEval(func(c *bqlCtx, v []any) any { return bqlCost(v[0]) }), "what a position or inventory cost"},
		"value": {1, 2, func(ts []string) (string, string) {
			if len(ts) == 2 && !bqlOneOf(ts[1], "date", "string") {
				return "", "argument 2 is " + ts[1] + ", not a date"
			}
			return amountTyped(ts)
		}, func(e *bqlEnv, args []bqlExpr) bqlFn {
			when := bqlDateArg(e, args, 1)
			return bqlEval(func(c *bqlCtx, v []any) any { return e.valueOf(v[0], when(c, v)) })(e, args)
		}, "market value in the cost currency, at the row's date or the date given"},
		"convert": {2, 3, func(ts []string) (string, string) {
			if r, bad := bqlSig("", "amount|position|inventory", "string", "date|string")(ts); bad != "" {
				return r, bad
			}
			return amountTyped(ts)
		}, func(e *bqlEnv, args []bqlExpr) bqlFn {
			when := bqlDateArg(e, args, 2)
			return bqlEval(func(c *bqlCtx, v []any) any {
				cur, ok := v[1].(string)
				if !ok {
					return nil
				}
				return e.convert(v[0], cur, when(c, v))
			})(e, args)
		}, "converted into a currency at the market price"},
		"getprice": {2, 3, bqlSig("number", "string", "string", "date|string"), func(e *bqlEnv, args []bqlExpr) bqlFn {
			return bqlEval(func(c *bqlCtx, v []any) any {
				from, ok1 := v[0].(string)
				to, ok2 := v[1].(string)
				if !ok1 || !ok2 {
					return nil
				}
				at := e.at
				if len(v) > 2 {
					if d, ok := v[2].(time.Time); ok {
						at = d
					} else if d, ok := bqlParseDate(fmt.Sprint(v[2])); ok {
						at = d
					}
				} else if c != nil && c.t != nil && !args[0].agg {
					at = c.t.Date
				}
				r, _, ok := e.prices().Rate(from, to, at)
				if !ok {
					return nil
				}
				return new(big.Rat).Set(r)
			})(e, args)
		}, "the price of one commodity in another"},
		"number": {1, 1, func(ts []string) (string, string) {
			if !bqlOneOf(ts[0], "amount", "position", "number") {
				return "", "argument 1 is " + ts[0] + ", not an amount or position"
			}
			return "number", ""
		}, bqlEval(func(c *bqlCtx, v []any) any {
			switch x := v[0].(type) {
			case Amount:
				return new(big.Rat).Set(bqlQ(x))
			case bqlPos:
				return new(big.Rat).Set(bqlQ(x.Units))
			case *big.Rat:
				return x
			}
			return nil
		}), "an amount's number"},
		"currency": {1, 1, bqlSig("string", "amount|position"), bqlEval(func(c *bqlCtx, v []any) any {
			switch x := v[0].(type) {
			case Amount:
				return x.Commodity
			case bqlPos:
				return x.Units.Commodity
			}
			return nil
		}), "an amount's currency"},
		"abs": {1, 1, sameType("number", "amount", "position", "inventory"), bqlEval(func(c *bqlCtx, v []any) any { return bqlAbs(v[0]) }), "without its sign"},
		"neg": {1, 1, sameType("number", "amount", "position", "inventory"), bqlEval(func(c *bqlCtx, v []any) any { return bqlNeg(v[0]) }), "the sign turned over"},
		"safediv": {2, 2, func(ts []string) (string, string) {
			if r, bad := bqlSig("", "number|amount", "number")(ts); bad != "" {
				return r, bad
			}
			return ts[0], ""
		}, bqlEval(func(c *bqlCtx, v []any) any {
			if r, ok := v[1].(*big.Rat); ok && r.Sign() == 0 {
				switch x := v[0].(type) {
				case Amount:
					return Amount{x.Commodity, new(big.Rat)}
				case *big.Rat:
					return new(big.Rat)
				}
				return nil
			}
			return bqlArith("/", v[0], v[1])
		}), "a / b, 0 when b is 0"},
		"root": {2, 2, bqlSig("string", "string", "number"), bqlEval(func(c *bqlCtx, v []any) any {
			parts, ok := bqlAccountParts(v[0])
			n, ok2 := v[1].(*big.Rat)
			if !ok || !ok2 {
				return nil
			}
			k := int(new(big.Int).Quo(n.Num(), n.Denom()).Int64())
			if k < len(parts) && k >= 0 {
				parts = parts[:k]
			}
			return strings.Join(parts, ":")
		}), "the account's first n parts"},
		"parent": {1, 1, bqlSig("string", "string"), str(func(s string) any {
			if at := strings.LastIndex(s, ":"); at >= 0 {
				return s[:at]
			}
			return nil
		}), "the account's parent"},
		"leaf":  {1, 1, bqlSig("string", "string"), str(func(s string) any { return s[strings.LastIndex(s, ":")+1:] }), "the account's last part"},
		"grep":  {2, 2, bqlSig("string", "string", "string"), nil, "the part of a string a pattern matches"},
		"subst": {3, 3, bqlSig("string", "string", "string", "string"), nil, "a string with what a pattern matches replaced"},
		"str": {1, 1, func(ts []string) (string, string) { return "string", "" }, func(e *bqlEnv, args []bqlExpr) bqlFn {
			return bqlEval(func(c *bqlCtx, v []any) any {
				if v[0] == nil {
					return nil
				}
				return bqlText(e.j.Styles, v[0])
			})(e, args)
		}, "a value as text"},
		"length": {1, 1, bqlSig("number", "string|set"), bqlEval(func(c *bqlCtx, v []any) any {
			switch x := v[0].(type) {
			case string:
				return bqlRat(len([]rune(x)))
			case []string:
				return bqlRat(len(x))
			}
			return nil
		}), "a string's length, a set's size"},
		"upper": {1, 1, bqlSig("string", "string"), str(func(s string) any { return strings.ToUpper(s) }), "in capitals"},
		"lower": {1, 1, bqlSig("string", "string"), str(func(s string) any { return strings.ToLower(s) }), "in small letters"},
		"maxwidth": {2, 2, bqlSig("string", "string", "number"), bqlEval(func(c *bqlCtx, v []any) any {
			s, ok := v[0].(string)
			n, ok2 := v[1].(*big.Rat)
			if !ok || !ok2 {
				return v[0]
			}
			return clip(s, int(n.Num().Int64()))
		}), "a string cut to n characters"},
		"joinstr": {1, 2, bqlSig("string", "set", "string"), bqlEval(func(c *bqlCtx, v []any) any {
			s, ok := v[0].([]string)
			if !ok {
				return nil
			}
			sep := ","
			if len(v) > 1 {
				if x, ok := v[1].(string); ok {
					sep = x
				}
			}
			return strings.Join(s, sep)
		}), "a set as one string"},
		"coalesce": {1, -1, func(ts []string) (string, string) {
			for _, t := range ts {
				if t != "null" {
					return t, ""
				}
			}
			return "null", ""
		}, bqlEval(func(c *bqlCtx, v []any) any {
			for _, x := range v {
				if x != nil {
					return x
				}
			}
			return nil
		}), "the first argument that is not NULL"},
		"year":    {1, 1, bqlSig("number", "date|string"), dateOf(func(d time.Time) any { return bqlRat(d.Year()) }), "a date's year"},
		"month":   {1, 1, bqlSig("number", "date|string"), dateOf(func(d time.Time) any { return bqlRat(int(d.Month())) }), "a date's month"},
		"day":     {1, 1, bqlSig("number", "date|string"), dateOf(func(d time.Time) any { return bqlRat(d.Day()) }), "a date's day"},
		"quarter": {1, 1, bqlSig("string", "date|string"), dateOf(func(d time.Time) any { return fmt.Sprintf("%d-Q%d", d.Year(), (int(d.Month())+2)/3) }), "a date's quarter, 2026-Q1"},
		"ymonth":  {1, 1, bqlSig("string", "date|string"), dateOf(func(d time.Time) any { return d.Format("2006-01") }), "a date's year and month, 2026-01"},
		"weekday": {1, 1, bqlSig("string", "date|string"), dateOf(func(d time.Time) any { return d.Format("Mon") }), "a date's day of the week, Mon"},
		"today": {0, 0, bqlSig("date"), func(e *bqlEnv, args []bqlExpr) bqlFn {
			d := time.Date(e.now.Year(), e.now.Month(), e.now.Day(), 0, 0, 0, 0, time.UTC)
			return func(*bqlCtx) any { return d }
		}, "today's date"},
		"date": {1, 3, func(ts []string) (string, string) {
			if len(ts) == 2 {
				return "", "date takes a string, or a year, month and day"
			}
			if len(ts) == 1 {
				return bqlSig("date", "string|date")(ts)
			}
			return bqlSig("date", "number", "number", "number")(ts)
		}, bqlEval(func(c *bqlCtx, v []any) any {
			if len(v) == 1 {
				switch x := v[0].(type) {
				case time.Time:
					return x
				case string:
					if d, ok := bqlParseDate(x); ok {
						return d
					}
				}
				return nil
			}
			ns := [3]int{}
			for i := range ns {
				n, ok := v[i].(*big.Rat)
				if !ok || !n.IsInt() {
					return nil
				}
				ns[i] = int(n.Num().Int64())
			}
			d := time.Date(ns[0], time.Month(ns[1]), ns[2], 0, 0, 0, 0, time.UTC)
			if d.Month() != time.Month(ns[1]) {
				return nil
			}
			return d
		}), "a date from a string, or a year, month and day"},
		"date_diff": {2, 2, bqlSig("number", "date|string", "date|string"), bqlEval(func(c *bqlCtx, v []any) any {
			a, ok1 := bqlAsDate(v[0])
			b, ok2 := bqlAsDate(v[1])
			if !ok1 || !ok2 {
				return nil
			}
			return bqlRat(bqlDays(a, b))
		}), "the days from b to a"},
		"date_add": {2, 2, bqlSig("date", "date|string", "number"), bqlEval(func(c *bqlCtx, v []any) any {
			a, ok := bqlAsDate(v[0])
			n, ok2 := v[1].(*big.Rat)
			if !ok || !ok2 || !n.IsInt() {
				return nil
			}
			return a.AddDate(0, 0, int(n.Num().Int64()))
		}), "a date n days on"},
		"open_date": {1, 1, bqlSig("date", "string"), func(e *bqlEnv, args []bqlExpr) bqlFn {
			return bqlEval(func(c *bqlCtx, v []any) any {
				a, ok := v[0].(string)
				if !ok {
					return nil
				}
				if d, ok := e.j.Opens[a]; ok {
					return d
				}
				if e.firstUse == nil {
					e.firstUse = map[string]time.Time{}
					for _, t := range e.j.Transactions {
						for _, p := range t.Postings {
							if d, ok := e.firstUse[p.Account]; !ok || t.Date.Before(d) {
								e.firstUse[p.Account] = t.Date
							}
						}
					}
				}
				if d, ok := e.firstUse[a]; ok {
					return d
				}
				return nil
			})(e, args)
		}, "when an account was opened (first used, when it has no open)"},
		"close_date": {1, 1, bqlSig("date", "string"), func(e *bqlEnv, args []bqlExpr) bqlFn {
			return bqlEval(func(c *bqlCtx, v []any) any {
				if a, ok := v[0].(string); ok {
					if d, ok := e.j.Closes[a]; ok {
						return d
					}
				}
				return nil
			})(e, args)
		}, "when an account was closed"},
		"has_account": {1, 1, bqlSig("boolean", "string"), nil, "whether the transaction posts to an account the pattern matches"},
		"possign": {2, 2, func(ts []string) (string, string) {
			if !bqlOneOf(ts[0], "number", "amount", "position", "inventory") {
				return "", "argument 1 is " + ts[0] + ", not a number or amount"
			}
			if !bqlOneOf(ts[1], "string") {
				return "", "argument 2 is " + ts[1] + ", not an account"
			}
			return ts[0], ""
		}, func(e *bqlEnv, args []bqlExpr) bqlFn {
			return bqlEval(func(c *bqlCtx, v []any) any {
				a, _ := v[1].(string)
				switch e.j.TypeOf(a) {
				case TypeLiabilities, TypeEquity, TypeIncome:
					return bqlNeg(v[0])
				}
				return v[0]
			})(e, args)
		}, "the sign turned over for a credit account (liabilities, equity, income)"},
		"meta":       {1, 1, bqlSig("string", "string"), nil, "the posting's metadata"},
		"entry_meta": {1, 1, bqlSig("string", "string"), nil, "the transaction's metadata"},
		"any_meta":   {1, 1, bqlSig("string", "string"), nil, "the posting's metadata, else the transaction's"},
		"account_type": {1, 1, bqlSig("string", "string"), func(e *bqlEnv, args []bqlExpr) bqlFn {
			return bqlEval(func(c *bqlCtx, v []any) any {
				if a, ok := v[0].(string); ok {
					return e.j.TypeOf(a)
				}
				return nil
			})(e, args)
		}, "Assets, Liabilities, Equity, Income or Expenses"},
	}
	// Those that need the pattern compiled once.
	grep := bqlFuncs["grep"]
	grep.build = func(e *bqlEnv, args []bqlExpr) bqlFn {
		re := e.mustRegex(args[0])
		return func(c *bqlCtx) any {
			r := re(c)
			s, ok := args[1].fn(c).(string)
			if r == nil || !ok {
				return nil
			}
			if m := r.FindString(s); m != "" || r.MatchString(s) {
				return m
			}
			return nil
		}
	}
	bqlFuncs["grep"] = grep
	subst := bqlFuncs["subst"]
	subst.build = func(e *bqlEnv, args []bqlExpr) bqlFn {
		re := e.mustRegex(args[0])
		return func(c *bqlCtx) any {
			r := re(c)
			repl, ok1 := args[1].fn(c).(string)
			s, ok2 := args[2].fn(c).(string)
			if r == nil || !ok1 || !ok2 {
				return nil
			}
			return r.ReplaceAllString(s, repl)
		}
	}
	bqlFuncs["subst"] = subst
	has := bqlFuncs["has_account"]
	has.build = func(e *bqlEnv, args []bqlExpr) bqlFn {
		re := e.mustRegex(args[0])
		return func(c *bqlCtx) any {
			r := re(c)
			if r == nil {
				return false
			}
			for _, p := range c.t.Postings {
				if r.MatchString(p.Account) {
					return true
				}
			}
			return false
		}
	}
	bqlFuncs["has_account"] = has
	meta := func(posting, entry bool) func(e *bqlEnv, args []bqlExpr) bqlFn {
		return bqlEval(func(c *bqlCtx, v []any) any {
			k, ok := v[0].(string)
			if !ok {
				return nil
			}
			if posting && c.p != nil {
				if x := c.p.Tags[k]; x != "" {
					return x
				}
			}
			if entry {
				if x := c.t.Tags[k]; x != "" {
					return x
				}
			}
			return nil
		})
	}
	for name, how := range map[string][2]bool{"meta": {true, false}, "entry_meta": {false, true}, "any_meta": {true, true}} {
		f := bqlFuncs[name]
		f.build = meta(how[0], how[1])
		bqlFuncs[name] = f
	}
}

func bqlAsDate(v any) (time.Time, bool) {
	switch x := v.(type) {
	case time.Time:
		return x, true
	case string:
		return bqlParseDate(x)
	}
	return time.Time{}, false
}

// mustRegex is a pattern argument whose errors were found when compiled
// (see compileCall): a constant pattern is compiled once.
func (e *bqlEnv) mustRegex(pat bqlExpr) func(c *bqlCtx) *regexp.Regexp {
	f, err := e.regexFn(pat, &bqlNode{})
	if err != nil {
		return func(*bqlCtx) *regexp.Regexp { return nil }
	}
	return f
}

// ---------------------------------------------------------------------------
// Aggregates
// ---------------------------------------------------------------------------

type bqlAcc interface {
	add(v any)
	result() any
}

type bqlSumAcc struct {
	n   *big.Rat
	inv *bqlInv
	typ string
}

func (a *bqlSumAcc) add(v any) {
	switch x := v.(type) {
	case nil:
	case *big.Rat:
		if a.n == nil {
			a.n = new(big.Rat)
		}
		a.n.Add(a.n, x)
	default:
		if a.inv == nil {
			a.inv = bqlNewInv()
		}
		a.inv.addAny(x)
	}
}

func (a *bqlSumAcc) result() any {
	switch {
	case a.inv != nil:
		if a.n != nil {
			a.inv.add(Amount{"", a.n}, nil)
		}
		return a.inv
	case a.n != nil:
		return a.n
	case a.typ == "number":
		return new(big.Rat)
	case a.typ == "inventory":
		return bqlNewInv()
	}
	return nil
}

type bqlCountAcc struct {
	n    int
	star bool
}

func (a *bqlCountAcc) add(v any) {
	if a.star || v != nil {
		a.n++
	}
}
func (a *bqlCountAcc) result() any { return bqlRat(a.n) }

type bqlPickAcc struct {
	v    any
	seen bool
	keep func(old, new any) bool
}

func (a *bqlPickAcc) add(v any) {
	if v == nil {
		return
	}
	if !a.seen || a.keep(a.v, v) {
		a.v, a.seen = v, true
	}
}
func (a *bqlPickAcc) result() any { return a.v }

type bqlAvgAcc struct {
	sum any
	n   int
}

func (a *bqlAvgAcc) add(v any) {
	switch v.(type) {
	case *big.Rat, Amount:
	default:
		return
	}
	a.n++
	if a.sum == nil {
		a.sum = v
		return
	}
	a.sum = bqlArith("+", a.sum, v)
}

func (a *bqlAvgAcc) result() any {
	if a.n == 0 || a.sum == nil {
		return nil
	}
	return bqlArith("/", a.sum, bqlRat(a.n))
}

var bqlAggregates = map[string]string{
	"sum":   "a sum: a number, or an inventory of amounts in every commodity",
	"count": "how many rows (count(*)), or how many are not NULL",
	"first": "the first row's value",
	"last":  "the last row's value",
	"min":   "the least",
	"max":   "the greatest",
	"avg":   "the average of numbers, or of amounts in one commodity",
}

func bqlAggType(name, t string) (string, string) {
	switch name {
	case "sum":
		switch t {
		case "number":
			return "number", ""
		case "amount", "position", "inventory":
			return "inventory", ""
		case "any", "null":
			return "any", ""
		}
		return "", "sum adds numbers and amounts, not " + t
	case "count":
		return "number", ""
	case "avg":
		switch t {
		case "number", "amount", "any", "null":
			return t, ""
		}
		return "", "avg takes numbers or amounts, not " + t
	}
	return t, ""
}

func bqlNewAcc(name, typ string, star bool) func() bqlAcc {
	switch name {
	case "sum":
		return func() bqlAcc { return &bqlSumAcc{typ: typ} }
	case "count":
		return func() bqlAcc { return &bqlCountAcc{star: star} }
	case "first":
		return func() bqlAcc { return &bqlPickAcc{keep: func(o, n any) bool { return false }} }
	case "last":
		return func() bqlAcc { return &bqlPickAcc{keep: func(o, n any) bool { return true }} }
	case "min":
		return func() bqlAcc { return &bqlPickAcc{keep: func(o, n any) bool { return bqlSortCmp(n, o) < 0 }} }
	case "max":
		return func() bqlAcc { return &bqlPickAcc{keep: func(o, n any) bool { return bqlSortCmp(n, o) > 0 }} }
	case "avg":
		return func() bqlAcc { return &bqlAvgAcc{} }
	}
	return nil
}

// ---------------------------------------------------------------------------
// Compiling
// ---------------------------------------------------------------------------

func bqlNames() []string {
	out := []string{}
	for n := range bqlColumns {
		out = append(out, n)
	}
	for n := range bqlFuncs {
		out = append(out, n)
	}
	for n := range bqlAggregates {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// bqlNearest is the name most like s, "" when none is close.
// bqlOtherWords are the names other tools give columns this language
// spells another way: a hint names the real one.
var bqlOtherWords = map[string]string{
	"amount": "position", "amt": "position", "value": "value(position)", "description": "narration",
	"desc": "narration", "memo": "narration", "note": "narration", "category": "account", "acct": "account",
	"commodity": "currency", "symbol": "currency", "tag": "tags", "status": "flag", "cleared": "flag",
	"quantity": "number", "qty": "number", "units": "units(position)", "day_of_month": "day",
}

// bqlColumnHint is a name close to s, or the column s means in other
// tools' words (amount: position), typos of those included.
func bqlColumnHint(s string, names []string) string {
	if h := bqlNearest(s, names); h != "" {
		return h
	}
	low := strings.ToLower(s)
	if h, ok := bqlOtherWords[low]; ok {
		return h
	}
	words := []string{}
	for w := range bqlOtherWords {
		words = append(words, w)
	}
	if w := bqlNearest(low, words); w != "" {
		return bqlOtherWords[w]
	}
	return ""
}

func bqlNearest(s string, names []string) string {
	best, bd := "", 1<<30
	for _, n := range names {
		d := bqlEditDistance(s, n)
		if d < bd || (d == bd && n < best) {
			best, bd = n, d
		}
	}
	lim := 2
	if len(s) <= 3 {
		lim = 1
	}
	if bd <= lim || (bd <= len(s)/3) {
		return best
	}
	return ""
}

func bqlEditDistance(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	prev := make([]int, len(rb)+1)
	cur := make([]int, len(rb)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ra); i++ {
		cur[0] = i
		for j := 1; j <= len(rb); j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev, cur = cur, prev
	}
	return prev[len(rb)]
}

func (e *bqlEnv) compile(n *bqlNode) (bqlExpr, error) {
	switch n.kind {
	case "lit":
		v := n.val
		return bqlExpr{fn: func(*bqlCtx) any { return v }, typ: bqlTypeOf(v), konst: true}, nil
	case "col":
		col, ok := bqlColumns[n.op]
		if !ok {
			if _, f := bqlFuncs[n.op]; f {
				return bqlExpr{}, e.errAt(n, "", "%s is a function: write %s(…)", n.op, n.op)
			}
			if _, f := bqlAggregates[n.op]; f {
				return bqlExpr{}, e.errAt(n, "", "%s is an aggregate: write %s(…)", n.op, n.op)
			}
			names := []string{}
			for c := range bqlColumns {
				names = append(names, c)
			}
			return bqlExpr{}, e.errAt(n, bqlColumnHint(n.op, names), "unknown column '%s'", n.op)
		}
		if e.entry && col.posting {
			return bqlExpr{}, e.errAt(n, "", "%s is a posting's column: FROM picks transactions, WHERE picks postings", n.op)
		}
		if n.op == "balance" {
			e.needBal = true
		}
		return bqlExpr{fn: col.fn, typ: col.typ}, nil
	case "star":
		return bqlExpr{}, e.errAt(n, "", "* only goes in SELECT * or count(*)")
	case "tuple":
		return bqlExpr{}, e.errAt(n, "", "a list (a, b, …) only goes after IN")
	case "call":
		return e.compileCall(n)
	case "un":
		a, err := e.compile(n.args[0])
		if err != nil {
			return bqlExpr{}, err
		}
		if n.op == "not" {
			return bqlExpr{fn: func(c *bqlCtx) any { return !bqlTruthy(a.fn(c)) }, typ: "boolean", agg: a.agg}, nil
		}
		if !bqlOneOf(a.typ, "number", "amount", "position", "inventory") {
			return bqlExpr{}, e.errAt(n, "", "- turns over a number or amount, not %s", a.typ)
		}
		return bqlExpr{fn: func(c *bqlCtx) any { return bqlNeg(a.fn(c)) }, typ: a.typ, agg: a.agg}, nil
	case "is":
		a, err := e.compile(n.args[0])
		if err != nil {
			return bqlExpr{}, err
		}
		not := n.not
		return bqlExpr{fn: func(c *bqlCtx) any { return (a.fn(c) == nil) != not }, typ: "boolean", agg: a.agg}, nil
	case "in":
		return e.compileIn(n)
	case "bin":
		return e.compileBin(n)
	}
	return bqlExpr{}, e.errAt(n, "", "cannot read this expression")
}

func (e *bqlEnv) compileIn(n *bqlNode) (bqlExpr, error) {
	l, err := e.compile(n.args[0])
	if err != nil {
		return bqlExpr{}, err
	}
	not := n.not
	rn := n.args[1]
	if rn.kind == "tuple" {
		items := []bqlExpr{}
		for _, a := range rn.args {
			x, err := e.compile(a)
			if err != nil {
				return bqlExpr{}, err
			}
			items = append(items, x)
		}
		return bqlExpr{typ: "boolean", agg: l.agg, fn: func(c *bqlCtx) any {
			v := l.fn(c)
			if v == nil {
				return false
			}
			for _, it := range items {
				if r, ok := bqlCompare(v, it.fn(c)); ok && r == 0 {
					return !not
				}
			}
			return not
		}}, nil
	}
	r, err := e.compile(rn)
	if err != nil {
		return bqlExpr{}, err
	}
	if !bqlOneOf(r.typ, "set", "string") {
		return bqlExpr{}, e.errAt(rn, "", "IN looks in a set (tags, links) or a list (a, b), not %s", r.typ)
	}
	return bqlExpr{typ: "boolean", agg: l.agg || r.agg, fn: func(c *bqlCtx) any {
		v, ok := l.fn(c).(string)
		if !ok {
			return false
		}
		switch s := r.fn(c).(type) {
		case []string:
			for _, x := range s {
				if x == v {
					return !not
				}
			}
		case string:
			if strings.Contains(s, v) {
				return !not
			}
		}
		return not
	}}, nil
}

func (e *bqlEnv) compileBin(n *bqlNode) (bqlExpr, error) {
	l, err := e.compile(n.args[0])
	if err != nil {
		return bqlExpr{}, err
	}
	r, err := e.compile(n.args[1])
	if err != nil {
		return bqlExpr{}, err
	}
	agg := l.agg || r.agg
	switch n.op {
	case "and":
		return bqlExpr{typ: "boolean", agg: agg, fn: func(c *bqlCtx) any { return bqlTruthy(l.fn(c)) && bqlTruthy(r.fn(c)) }}, nil
	case "or":
		return bqlExpr{typ: "boolean", agg: agg, fn: func(c *bqlCtx) any { return bqlTruthy(l.fn(c)) || bqlTruthy(r.fn(c)) }}, nil
	case "~", "!~":
		if !bqlOneOf(l.typ, "string", "set") {
			return bqlExpr{}, e.errAt(n, "", "~ matches a string, not %s", l.typ)
		}
		if !bqlOneOf(r.typ, "string") {
			return bqlExpr{}, e.errAt(n.args[1], "", "~ wants a pattern (a string), not %s", r.typ)
		}
		re, err := e.regexFn(r, n.args[1])
		if err != nil {
			return bqlExpr{}, err
		}
		want := n.op == "~"
		return bqlExpr{typ: "boolean", agg: agg, fn: func(c *bqlCtx) any {
			rx := re(c)
			if rx == nil {
				return false
			}
			switch s := l.fn(c).(type) {
			case string:
				return rx.MatchString(s) == want
			case []string:
				for _, x := range s {
					if rx.MatchString(x) {
						return want
					}
				}
				return !want
			}
			return false
		}}, nil
	case "=", "!=", "<", "<=", ">", ">=":
		if !bqlLoose(l.typ) && !bqlLoose(r.typ) {
			dateText := (l.typ == "date" && r.typ == "string") || (l.typ == "string" && r.typ == "date")
			if _, ok := bqlCompare(bqlZero(l.typ), bqlZero(r.typ)); !ok && l.typ != r.typ && !dateText {
				return bqlExpr{}, e.errAt(n, "", "cannot compare %s with %s", l.typ, r.typ)
			}
		}
		op := n.op
		// A constant string against a date is read as a date once.
		if l.typ == "date" && r.konst && r.typ == "string" {
			if d, ok := bqlParseDate(r.fn(nil).(string)); ok {
				r = bqlExpr{fn: func(*bqlCtx) any { return d }, typ: "date", konst: true}
			} else {
				return bqlExpr{}, e.errAt(n.args[1], "", "%q is not a date", r.fn(nil))
			}
		}
		return bqlExpr{typ: "boolean", agg: agg, fn: func(c *bqlCtx) any {
			a, b := l.fn(c), r.fn(c)
			k, ok := bqlCompare(a, b)
			if !ok {
				if op == "!=" && (a == nil) != (b == nil) {
					return true
				}
				return false
			}
			switch op {
			case "=":
				return k == 0
			case "!=":
				return k != 0
			case "<":
				return k < 0
			case "<=":
				return k <= 0
			case ">":
				return k > 0
			}
			return k >= 0
		}}, nil
	}
	t, ok := bqlArithType(n.op, l.typ, r.typ)
	if !ok {
		return bqlExpr{}, e.errAt(n, "", "cannot work out %s %s %s", l.typ, n.op, r.typ)
	}
	op := n.op
	return bqlExpr{typ: t, agg: agg, fn: func(c *bqlCtx) any { return bqlArith(op, l.fn(c), r.fn(c)) }}, nil
}

// bqlZero is a value of a type, for asking whether two types compare.
func bqlZero(t string) any {
	switch t {
	case "number":
		return new(big.Rat)
	case "string":
		return ""
	case "date":
		return time.Time{}
	case "boolean":
		return false
	case "amount":
		return Amount{"", new(big.Rat)}
	case "position":
		return bqlPos{Units: Amount{"", new(big.Rat)}}
	case "set":
		return []string{}
	}
	return nil
}

func (e *bqlEnv) compileCall(n *bqlNode) (bqlExpr, error) {
	if _, ok := bqlAggregates[n.op]; ok {
		if !e.allowAgg {
			if e.entry {
				return bqlExpr{}, e.errAt(n, "", "an aggregate (%s) cannot go in FROM", n.op)
			}
			return bqlExpr{}, e.errAt(n, "", "an aggregate (%s) cannot go in WHERE or GROUP BY: HAVING filters groups", n.op)
		}
		if e.inAgg {
			return bqlExpr{}, e.errAt(n, "", "an aggregate (%s) inside another", n.op)
		}
		if len(n.args) != 1 {
			return bqlExpr{}, e.errAt(n, "", "%s takes one argument, not %d", n.op, len(n.args))
		}
		use := &bqlAggUse{}
		typ := "number"
		star := n.args[0].kind == "star"
		if star {
			if n.op != "count" {
				return bqlExpr{}, e.errAt(n.args[0], "", "only count takes *")
			}
		} else {
			e.inAgg = true
			a, err := e.compile(n.args[0])
			e.inAgg = false
			if err != nil {
				return bqlExpr{}, err
			}
			t, bad := bqlAggType(n.op, a.typ)
			if bad != "" {
				return bqlExpr{}, e.errAt(n, "", "%s", bad)
			}
			typ = t
			use.arg = a.fn
		}
		use.newAcc = bqlNewAcc(n.op, typ, star)
		idx := len(e.aggs)
		e.aggs = append(e.aggs, use)
		return bqlExpr{typ: typ, agg: true, fn: func(c *bqlCtx) any {
			if c.accs == nil {
				return nil
			}
			return c.accs[idx].result()
		}}, nil
	}
	f, ok := bqlFuncs[n.op]
	if !ok {
		hint := bqlNearest(n.op, bqlNames())
		if _, col := bqlColumns[n.op]; col {
			return bqlExpr{}, e.errAt(n, "", "%s is a column, not a function: write %s with no ( )", n.op, n.op)
		}
		return bqlExpr{}, e.errAt(n, hint, "unknown function '%s'", n.op)
	}
	if len(n.args) < f.min || (f.max >= 0 && len(n.args) > f.max) {
		want := fmt.Sprintf("%d", f.min)
		switch {
		case f.max < 0:
			want = fmt.Sprintf("at least %d", f.min)
		case f.max != f.min:
			want = fmt.Sprintf("%d to %d", f.min, f.max)
		}
		return bqlExpr{}, e.errAt(n, "", "%s takes %s arguments, not %d", n.op, want, len(n.args))
	}
	args := []bqlExpr{}
	types := []string{}
	agg, konst := false, true
	for _, a := range n.args {
		x, err := e.compile(a)
		if err != nil {
			return bqlExpr{}, err
		}
		args = append(args, x)
		types = append(types, x.typ)
		agg = agg || x.agg
		konst = konst && x.konst
	}
	typ, bad := f.check(types)
	if bad != "" {
		return bqlExpr{}, e.errAt(n, "", "%s: %s", n.op, bad)
	}
	switch n.op {
	case "grep", "subst", "has_account":
		if _, err := e.regexFn(args[0], n.args[0]); err != nil {
			return bqlExpr{}, err
		}
	case "meta":
		if e.entry {
			return bqlExpr{}, e.errAt(n, "", "meta is a posting's: use entry_meta in FROM")
		}
	}
	fn := f.build(e, args)
	switch n.op {
	case "today", "has_account", "meta", "entry_meta", "any_meta", "open_date", "value", "convert", "getprice":
		konst = false
	}
	if konst && len(args) > 0 {
		v := fn(nil)
		fn = func(*bqlCtx) any { return v }
	}
	return bqlExpr{fn: fn, typ: typ, agg: agg, konst: konst && len(args) > 0}, nil
}
