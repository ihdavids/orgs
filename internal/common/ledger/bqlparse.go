package ledger

// Reading a query into a statement: see bql.go for the language.

import (
	"math/big"
	"strings"
	"time"
)

// bqlNode is an expression as read.
type bqlNode struct {
	kind string // lit, col, call, bin, un, tuple, star, in, is
	pos  int
	op   string // the operator, or a column's or function's name (lower case)
	args []*bqlNode
	val  any // a literal's value
	not  bool
}

// String is the expression written out the one way, for naming a column
// and for matching a GROUP BY or ORDER BY expression to a target.
func (n *bqlNode) String() string {
	switch n.kind {
	case "lit":
		switch v := n.val.(type) {
		case nil:
			return "NULL"
		case bool:
			if v {
				return "TRUE"
			}
			return "FALSE"
		case string:
			return "'" + strings.ReplaceAll(v, "'", "''") + "'"
		case *big.Rat:
			return bqlNumText(v)
		case time.Time:
			return v.Format("2006-01-02")
		}
	case "col":
		return n.op
	case "star":
		return "*"
	case "call":
		parts := []string{}
		for _, a := range n.args {
			parts = append(parts, a.String())
		}
		return n.op + "(" + strings.Join(parts, ", ") + ")"
	case "tuple":
		parts := []string{}
		for _, a := range n.args {
			parts = append(parts, a.String())
		}
		return "(" + strings.Join(parts, ", ") + ")"
	case "un":
		if n.op == "not" {
			return "NOT " + n.args[0].String()
		}
		return n.op + n.args[0].String()
	case "is":
		if n.not {
			return n.args[0].String() + " IS NOT NULL"
		}
		return n.args[0].String() + " IS NULL"
	case "in":
		if n.not {
			return n.args[0].String() + " NOT IN " + n.args[1].String()
		}
		return n.args[0].String() + " IN " + n.args[1].String()
	case "bin":
		l, r := n.args[0].String(), n.args[1].String()
		if n.args[0].kind == "bin" {
			l = "(" + l + ")"
		}
		if n.args[1].kind == "bin" {
			r = "(" + r + ")"
		}
		op := n.op
		if op == "and" || op == "or" {
			op = strings.ToUpper(op)
		}
		return l + " " + op + " " + r
	}
	return "?"
}

type bqlTarget struct {
	expr  *bqlNode
	star  bool
	alias string
	pos   int
}

type bqlOrder struct {
	expr *bqlNode
	desc bool
}

type bqlFrom struct {
	expr  *bqlNode
	open  *time.Time
	close *time.Time
	clear bool
	pos   int
}

// bqlStmt is a query read: a SELECT, or a shorthand made into one.
type bqlStmt struct {
	kind     string // select, print, run
	distinct bool
	targets  []bqlTarget
	from     *bqlFrom
	where    *bqlNode
	groupBy  []*bqlNode
	having   *bqlNode
	orderBy  []bqlOrder
	pivot    []*bqlNode
	limit    int // -1: none
	run      string
	pos      int
}

// Words that end an expression rather than name a column.
var bqlReserved = map[string]bool{
	"select": true, "from": true, "where": true, "group": true, "by": true, "order": true, "having": true,
	"limit": true, "pivot": true, "as": true, "asc": true, "desc": true, "and": true, "or": true, "not": true,
	"in": true, "is": true, "distinct": true, "open": true, "close": true, "on": true, "clear": true,
	"balances": true, "journal": true, "print": true, "at": true, "run": true,
}

type bqlParser struct {
	q    string
	toks []bqlTok
	i    int
}

func (p *bqlParser) peek() bqlTok { return p.toks[p.i] }
func (p *bqlParser) next() bqlTok {
	t := p.toks[p.i]
	if t.kind != bqlEOF {
		p.i++
	}
	return t
}

// kw is whether the next token is one of the words (any case).
func (p *bqlParser) kw(words ...string) bool {
	t := p.peek()
	if t.kind != bqlIdent {
		return false
	}
	for _, w := range words {
		if strings.EqualFold(t.text, w) {
			return true
		}
	}
	return false
}

func (p *bqlParser) op(ops ...string) bool {
	t := p.peek()
	if t.kind != bqlOp {
		return false
	}
	for _, o := range ops {
		if t.text == o {
			return true
		}
	}
	return false
}

func (p *bqlParser) describe(t bqlTok) string {
	switch t.kind {
	case bqlEOF:
		return "the end of the query"
	case bqlString:
		return "'" + t.text + "'"
	case bqlIdent:
		if bqlReserved[strings.ToLower(t.text)] {
			return strings.ToUpper(t.text)
		}
	}
	return p.q[t.pos:t.end]
}

func (p *bqlParser) errHere(format string, args ...interface{}) error {
	t := p.peek()
	return bqlErrAt(p.q, t.pos, "", format+", found %s", append(args, p.describe(t))...)
}

func (p *bqlParser) expectKw(w string) error {
	if !p.kw(w) {
		return p.errHere("expected %s", strings.ToUpper(w))
	}
	p.next()
	return nil
}

func (p *bqlParser) expectOp(o string) error {
	if !p.op(o) {
		return p.errHere("expected %s", o)
	}
	p.next()
	return nil
}

// bqlParse reads a query.
func bqlParse(q string) (*bqlStmt, error) {
	toks, err := bqlLex(q)
	if err != nil {
		return nil, err
	}
	p := &bqlParser{q: q, toks: toks}
	st, err := p.statement()
	if err != nil {
		return nil, err
	}
	if p.op(";") {
		p.next()
	}
	if p.peek().kind != bqlEOF {
		return nil, p.errHere("expected the end of the query")
	}
	return st, nil
}

func bqlCol(name string, pos int) *bqlNode { return &bqlNode{kind: "col", op: name, pos: pos} }
func bqlCall(name string, pos int, args ...*bqlNode) *bqlNode {
	return &bqlNode{kind: "call", op: name, pos: pos, args: args}
}

func (p *bqlParser) statement() (*bqlStmt, error) {
	t := p.peek()
	st := &bqlStmt{kind: "select", limit: -1, pos: t.pos}
	switch {
	case p.kw("select"):
		p.next()
		return st, p.selectRest(st)
	case p.kw("balances"):
		p.next()
		var at string
		if p.kw("at") {
			p.next()
			w := p.next()
			at = strings.ToLower(w.text)
			if w.kind != bqlIdent || (at != "cost" && at != "units" && at != "value") {
				return nil, bqlErrAt(p.q, w.pos, "", "BALANCES AT takes cost, units or value")
			}
		}
		sum := bqlCall("sum", t.pos, bqlCol("position", t.pos))
		if at != "" {
			sum = bqlCall(at, t.pos, sum)
		}
		st.targets = []bqlTarget{{expr: bqlCol("account", t.pos), pos: t.pos}, {expr: sum, pos: t.pos}}
		if err := p.fromWhere(st, true); err != nil {
			return nil, err
		}
		st.groupBy = []*bqlNode{bqlCol("account", t.pos)}
		st.orderBy = []bqlOrder{{expr: bqlCol("account", t.pos)}}
		return st, nil
	case p.kw("journal"):
		p.next()
		var pat *bqlNode
		if p.peek().kind == bqlString {
			s := p.next()
			pat = &bqlNode{kind: "lit", val: s.text, pos: s.pos}
		}
		at := ""
		if p.kw("at") {
			p.next()
			w := p.next()
			at = strings.ToLower(w.text)
			if w.kind != bqlIdent || (at != "cost" && at != "units" && at != "value") {
				return nil, bqlErrAt(p.q, w.pos, "", "JOURNAL AT takes cost, units or value")
			}
		}
		posE, balE := bqlCol("position", t.pos), bqlCol("balance", t.pos)
		if at != "" {
			posE, balE = bqlCall(at, t.pos, posE), bqlCall(at, t.pos, balE)
		}
		st.targets = []bqlTarget{}
		for _, c := range []string{"date", "flag", "payee", "narration", "account"} {
			st.targets = append(st.targets, bqlTarget{expr: bqlCol(c, t.pos), pos: t.pos})
		}
		st.targets = append(st.targets, bqlTarget{expr: posE, alias: "position", pos: t.pos}, bqlTarget{expr: balE, alias: "balance", pos: t.pos})
		if err := p.fromWhere(st, false); err != nil {
			return nil, err
		}
		if pat != nil {
			st.where = &bqlNode{kind: "bin", op: "~", pos: pat.pos, args: []*bqlNode{bqlCol("account", pat.pos), pat}}
		}
		return st, nil
	case p.kw("print"):
		p.next()
		st.kind = "print"
		return st, p.fromWhere(st, false)
	case p.kw("run"):
		p.next()
		w := p.next()
		if w.kind != bqlIdent && w.kind != bqlString {
			return nil, bqlErrAt(p.q, w.pos, "", "RUN takes the name of a saved query")
		}
		st.kind, st.run = "run", w.text
		return st, nil
	}
	return nil, p.errHere("a query starts with SELECT, BALANCES, JOURNAL, PRINT or RUN")
}

// fromWhere reads the FROM (and, for BALANCES, WHERE) of a shorthand.
func (p *bqlParser) fromWhere(st *bqlStmt, where bool) error {
	if p.kw("from") {
		f, err := p.from()
		if err != nil {
			return err
		}
		st.from = f
	}
	if where && p.kw("where") {
		p.next()
		e, err := p.expr()
		if err != nil {
			return err
		}
		st.where = e
	}
	return nil
}

func (p *bqlParser) selectRest(st *bqlStmt) error {
	if p.kw("distinct") {
		p.next()
		st.distinct = true
	}
	for {
		t := p.peek()
		tg := bqlTarget{pos: t.pos}
		if p.op("*") {
			p.next()
			tg.star = true
		} else {
			e, err := p.expr()
			if err != nil {
				return err
			}
			tg.expr = e
			if p.kw("as") {
				p.next()
				a := p.next()
				if a.kind != bqlIdent && a.kind != bqlString {
					return bqlErrAt(p.q, a.pos, "", "AS needs a name")
				}
				tg.alias = a.text
			}
		}
		st.targets = append(st.targets, tg)
		if !p.op(",") {
			break
		}
		p.next()
	}
	if p.kw("from") {
		f, err := p.from()
		if err != nil {
			return err
		}
		st.from = f
	}
	if p.kw("where") {
		p.next()
		e, err := p.expr()
		if err != nil {
			return err
		}
		st.where = e
	}
	if p.kw("group") {
		p.next()
		if err := p.expectKw("by"); err != nil {
			return err
		}
		l, err := p.exprList()
		if err != nil {
			return err
		}
		st.groupBy = l
		if p.kw("having") {
			p.next()
			e, err := p.expr()
			if err != nil {
				return err
			}
			st.having = e
		}
	}
	if p.kw("order") {
		p.next()
		if err := p.expectKw("by"); err != nil {
			return err
		}
		for {
			e, err := p.expr()
			if err != nil {
				return err
			}
			o := bqlOrder{expr: e}
			if p.kw("asc") {
				p.next()
			} else if p.kw("desc") {
				p.next()
				o.desc = true
			}
			st.orderBy = append(st.orderBy, o)
			if !p.op(",") {
				break
			}
			p.next()
		}
	}
	if p.kw("pivot") {
		p.next()
		if err := p.expectKw("by"); err != nil {
			return err
		}
		l, err := p.exprList()
		if err != nil {
			return err
		}
		st.pivot = l
	}
	if p.kw("limit") {
		p.next()
		n := p.next()
		if n.kind != bqlNumber || !n.num.IsInt() || n.num.Sign() < 0 {
			return bqlErrAt(p.q, n.pos, "", "LIMIT takes a whole number")
		}
		st.limit = int(n.num.Num().Int64())
	}
	return nil
}

func (p *bqlParser) exprList() ([]*bqlNode, error) {
	out := []*bqlNode{}
	for {
		e, err := p.expr()
		if err != nil {
			return nil, err
		}
		out = append(out, e)
		if !p.op(",") {
			return out, nil
		}
		p.next()
	}
}

// from reads FROM [expr] [OPEN ON date] [CLOSE [ON date]] [CLEAR].
func (p *bqlParser) from() (*bqlFrom, error) {
	f := &bqlFrom{pos: p.next().pos}
	if !p.kw("open", "close", "clear", "where", "group", "order", "pivot", "limit") && !p.op(";") && p.peek().kind != bqlEOF {
		e, err := p.expr()
		if err != nil {
			return nil, err
		}
		f.expr = e
	}
	if p.kw("open") {
		p.next()
		if err := p.expectKw("on"); err != nil {
			return nil, err
		}
		d, err := p.dateLit()
		if err != nil {
			return nil, err
		}
		f.open = &d
	}
	if p.kw("close") {
		p.next()
		if p.kw("on") {
			p.next()
			d, err := p.dateLit()
			if err != nil {
				return nil, err
			}
			f.close = &d
		}
	}
	if p.kw("clear") {
		p.next()
		f.clear = true
	}
	return f, nil
}

func (p *bqlParser) dateLit() (time.Time, error) {
	t := p.next()
	switch t.kind {
	case bqlDate:
		return t.date, nil
	case bqlString:
		if d, err := time.Parse("2006-01-02", strings.ReplaceAll(t.text, "/", "-")); err == nil {
			return d, nil
		}
	}
	return time.Time{}, bqlErrAt(p.q, t.pos, "", "expected a date (2026-01-01), found %s", p.describe(t))
}

func (p *bqlParser) expr() (*bqlNode, error) { return p.or() }

func (p *bqlParser) or() (*bqlNode, error) {
	l, err := p.and()
	if err != nil {
		return nil, err
	}
	for p.kw("or") {
		t := p.next()
		r, err := p.and()
		if err != nil {
			return nil, err
		}
		l = &bqlNode{kind: "bin", op: "or", pos: t.pos, args: []*bqlNode{l, r}}
	}
	return l, nil
}

func (p *bqlParser) and() (*bqlNode, error) {
	l, err := p.not()
	if err != nil {
		return nil, err
	}
	for p.kw("and") {
		t := p.next()
		r, err := p.not()
		if err != nil {
			return nil, err
		}
		l = &bqlNode{kind: "bin", op: "and", pos: t.pos, args: []*bqlNode{l, r}}
	}
	return l, nil
}

func (p *bqlParser) not() (*bqlNode, error) {
	if p.kw("not") {
		t := p.next()
		e, err := p.not()
		if err != nil {
			return nil, err
		}
		return &bqlNode{kind: "un", op: "not", pos: t.pos, args: []*bqlNode{e}}, nil
	}
	return p.cmp()
}

func (p *bqlParser) cmp() (*bqlNode, error) {
	l, err := p.add()
	if err != nil {
		return nil, err
	}
	switch {
	case p.op("=", "!=", "<", "<=", ">", ">=", "~", "!~"):
		t := p.next()
		r, err := p.add()
		if err != nil {
			return nil, err
		}
		return &bqlNode{kind: "bin", op: t.text, pos: t.pos, args: []*bqlNode{l, r}}, nil
	case p.kw("in") || (p.kw("not") && p.i+1 < len(p.toks) && strings.EqualFold(p.toks[p.i+1].text, "in") && p.toks[p.i+1].kind == bqlIdent):
		t := p.next()
		not := false
		if strings.EqualFold(t.text, "not") {
			p.next()
			not = true
		}
		r, err := p.add()
		if err != nil {
			return nil, err
		}
		return &bqlNode{kind: "in", pos: t.pos, not: not, args: []*bqlNode{l, r}}, nil
	case p.kw("is"):
		t := p.next()
		not := false
		if p.kw("not") {
			p.next()
			not = true
		}
		if !p.kw("null") {
			return nil, p.errHere("expected NULL after IS")
		}
		p.next()
		return &bqlNode{kind: "is", pos: t.pos, not: not, args: []*bqlNode{l}}, nil
	}
	return l, nil
}

func (p *bqlParser) add() (*bqlNode, error) {
	l, err := p.mul()
	if err != nil {
		return nil, err
	}
	for p.op("+", "-") {
		t := p.next()
		r, err := p.mul()
		if err != nil {
			return nil, err
		}
		l = &bqlNode{kind: "bin", op: t.text, pos: t.pos, args: []*bqlNode{l, r}}
	}
	return l, nil
}

func (p *bqlParser) mul() (*bqlNode, error) {
	l, err := p.unary()
	if err != nil {
		return nil, err
	}
	for p.op("*", "/", "%") {
		t := p.next()
		r, err := p.unary()
		if err != nil {
			return nil, err
		}
		l = &bqlNode{kind: "bin", op: t.text, pos: t.pos, args: []*bqlNode{l, r}}
	}
	return l, nil
}

func (p *bqlParser) unary() (*bqlNode, error) {
	if p.op("-", "+") {
		t := p.next()
		e, err := p.unary()
		if err != nil {
			return nil, err
		}
		if t.text == "+" {
			return e, nil
		}
		if e.kind == "lit" {
			if n, ok := e.val.(*big.Rat); ok {
				return &bqlNode{kind: "lit", pos: t.pos, val: new(big.Rat).Neg(n)}, nil
			}
		}
		return &bqlNode{kind: "un", op: "-", pos: t.pos, args: []*bqlNode{e}}, nil
	}
	return p.primary()
}

func (p *bqlParser) primary() (*bqlNode, error) {
	t := p.peek()
	switch t.kind {
	case bqlString:
		p.next()
		return &bqlNode{kind: "lit", pos: t.pos, val: t.text}, nil
	case bqlNumber:
		p.next()
		return &bqlNode{kind: "lit", pos: t.pos, val: t.num}, nil
	case bqlDate:
		p.next()
		return &bqlNode{kind: "lit", pos: t.pos, val: t.date}, nil
	case bqlOp:
		if t.text == "(" {
			p.next()
			first, err := p.expr()
			if err != nil {
				return nil, err
			}
			if p.op(")") {
				p.next()
				return first, nil
			}
			tup := &bqlNode{kind: "tuple", pos: t.pos, args: []*bqlNode{first}}
			for p.op(",") {
				p.next()
				e, err := p.expr()
				if err != nil {
					return nil, err
				}
				tup.args = append(tup.args, e)
			}
			if err := p.expectOp(")"); err != nil {
				return nil, err
			}
			return tup, nil
		}
	case bqlIdent:
		name := strings.ToLower(t.text)
		switch name {
		case "true", "false":
			p.next()
			return &bqlNode{kind: "lit", pos: t.pos, val: name == "true"}, nil
		case "null":
			p.next()
			return &bqlNode{kind: "lit", pos: t.pos, val: nil}, nil
		}
		if bqlReserved[name] {
			break
		}
		p.next()
		if !p.op("(") {
			return bqlCol(name, t.pos), nil
		}
		p.next()
		call := bqlCall(name, t.pos)
		if p.op(")") {
			p.next()
			return call, nil
		}
		for {
			if p.op("*") && (p.toks[p.i+1].text == ")" || p.toks[p.i+1].text == ",") && p.toks[p.i+1].kind == bqlOp {
				s := p.next()
				call.args = append(call.args, &bqlNode{kind: "star", pos: s.pos})
			} else {
				e, err := p.expr()
				if err != nil {
					return nil, err
				}
				call.args = append(call.args, e)
			}
			if p.op(",") {
				p.next()
				continue
			}
			if err := p.expectOp(")"); err != nil {
				return nil, err
			}
			return call, nil
		}
	}
	return nil, p.errHere("expected an expression")
}
