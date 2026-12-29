package ledger

// The query language's values: see bql.go.
//
// A value is nil (NULL), bool, *big.Rat (a number), string, time.Time (a
// date), Amount, bqlPos (a position: units and what they cost), *bqlInv
// (an inventory) or []string (a set: tags, links, other accounts).

import (
	"math/big"
	"sort"
	"strings"
	"time"
)

// bqlPos is a posting's units and, when held at cost, what they cost.
type bqlPos struct {
	Units Amount
	Cost  *Amount // the total, signed as the units; nil for none
	Date  *time.Time
	Label string
}

type bqlLotKey struct{ com, cur string }

type bqlLot struct{ units, cost *big.Rat }

// bqlInv is a sum of positions: units by commodity and by the currency
// they cost in, so units(), cost() and value() each answer for it. Lots of
// one commodity at different prices are added together.
type bqlInv struct {
	m map[bqlLotKey]*bqlLot
}

func bqlNewInv() *bqlInv { return &bqlInv{m: map[bqlLotKey]*bqlLot{}} }

func bqlQ(a Amount) *big.Rat {
	if a.Q == nil {
		return new(big.Rat)
	}
	return a.Q
}

func (v *bqlInv) add(units Amount, cost *Amount) {
	k := bqlLotKey{com: units.Commodity}
	if cost != nil {
		k.cur = cost.Commodity
	}
	l := v.m[k]
	if l == nil {
		l = &bqlLot{new(big.Rat), new(big.Rat)}
		v.m[k] = l
	}
	l.units.Add(l.units, bqlQ(units))
	if cost != nil {
		l.cost.Add(l.cost, bqlQ(*cost))
	}
}

// addAny adds an amount, a position or an inventory; false for anything
// else.
func (v *bqlInv) addAny(x any) bool {
	switch a := x.(type) {
	case Amount:
		v.add(a, nil)
	case bqlPos:
		v.add(a.Units, a.Cost)
	case *bqlInv:
		for k, l := range a.m {
			v.addLot(k, l.units, l.cost)
		}
	default:
		return false
	}
	return true
}

func (v *bqlInv) addLot(k bqlLotKey, units, cost *big.Rat) {
	l := v.m[k]
	if l == nil {
		l = &bqlLot{new(big.Rat), new(big.Rat)}
		v.m[k] = l
	}
	l.units.Add(l.units, units)
	l.cost.Add(l.cost, cost)
}

func (v *bqlInv) clone() *bqlInv {
	out := bqlNewInv()
	for k, l := range v.m {
		out.m[k] = &bqlLot{new(big.Rat).Set(l.units), new(big.Rat).Set(l.cost)}
	}
	return out
}

func (v *bqlInv) scale(r *big.Rat) *bqlInv {
	out := bqlNewInv()
	for k, l := range v.m {
		out.m[k] = &bqlLot{new(big.Rat).Mul(l.units, r), new(big.Rat).Mul(l.cost, r)}
	}
	return out
}

// units is what the inventory holds, by commodity.
func (v *bqlInv) units() Mixed {
	out := Mixed{}
	for k, l := range v.m {
		if l.units.Sign() != 0 {
			out.Add(k.com, l.units)
		}
	}
	return out
}

// cost is what it cost (units where it has no cost).
func (v *bqlInv) cost() Mixed {
	out := Mixed{}
	for k, l := range v.m {
		if l.units.Sign() == 0 {
			continue
		}
		if k.cur != "" {
			out.Add(k.cur, l.cost)
		} else {
			out.Add(k.com, l.units)
		}
	}
	return out
}

// lots in a stable order, those holding nothing left out.
func (v *bqlInv) lots() []bqlLotKey {
	ks := []bqlLotKey{}
	for k, l := range v.m {
		if l.units.Sign() != 0 {
			ks = append(ks, k)
		}
	}
	sort.Slice(ks, func(a, b int) bool {
		if ks[a].com != ks[b].com {
			return ks[a].com < ks[b].com
		}
		return ks[a].cur < ks[b].cur
	})
	return ks
}

func bqlInvOf(m Mixed) *bqlInv {
	out := bqlNewInv()
	for c, q := range m {
		out.add(Amount{c, q}, nil)
	}
	return out
}

func bqlTypeOf(v any) string {
	switch v.(type) {
	case nil:
		return "null"
	case bool:
		return "boolean"
	case *big.Rat:
		return "number"
	case string:
		return "string"
	case time.Time:
		return "date"
	case Amount:
		return "amount"
	case bqlPos:
		return "position"
	case *bqlInv:
		return "inventory"
	case []string:
		return "set"
	}
	return "any"
}

func bqlRat(n int) *big.Rat { return big.NewRat(int64(n), 1) }

// bqlNumText is a number as bean-query writes one: whole, or with as many
// decimals as it needs (at least two).
func bqlNumText(q *big.Rat) string {
	if q.IsInt() {
		return q.RatString()
	}
	return q.FloatString(decimalsOf(q))
}

func bqlPosText(ss Styles, p bqlPos) string {
	s := ss.Format(p.Units.Commodity, bqlQ(p.Units))
	if p.Cost != nil && bqlQ(p.Units).Sign() != 0 {
		unit := new(big.Rat).Quo(new(big.Rat).Abs(bqlQ(*p.Cost)), new(big.Rat).Abs(bqlQ(p.Units)))
		s += " {" + ss.Format(p.Cost.Commodity, unit) + "}"
	}
	return s
}

// bqlLines is a value as text, one line per commodity for an inventory.
func bqlLines(ss Styles, v any) []string {
	switch x := v.(type) {
	case nil:
		return []string{""}
	case bool:
		if x {
			return []string{"TRUE"}
		}
		return []string{"FALSE"}
	case *big.Rat:
		return []string{bqlNumText(x)}
	case string:
		return []string{x}
	case time.Time:
		return []string{x.Format("2006-01-02")}
	case Amount:
		return []string{ss.Format(x.Commodity, bqlQ(x))}
	case bqlPos:
		return []string{bqlPosText(ss, x)}
	case *bqlInv:
		m := x.units()
		out := []string{}
		for _, c := range m.Commodities() {
			if !ss.nearZero(c, m[c]) {
				out = append(out, ss.Format(c, m[c]))
			}
		}
		if len(out) == 0 {
			out = append(out, "")
		}
		return out
	case []string:
		return []string{strings.Join(x, ",")}
	}
	return []string{""}
}

func bqlText(ss Styles, v any) string { return strings.Join(bqlLines(ss, v), ", ") }

// bqlKey is a value as a string that two equal values share, for grouping
// and DISTINCT.
func bqlKey(v any) string {
	switch x := v.(type) {
	case nil:
		return "\x01"
	case *big.Rat:
		return "n" + x.RatString()
	case string:
		return "s" + x
	case time.Time:
		return "d" + x.Format("2006-01-02")
	case Amount:
		return "a" + bqlQ(x).RatString() + " " + x.Commodity
	case bqlPos:
		s := "p" + bqlQ(x.Units).RatString() + " " + x.Units.Commodity
		if x.Cost != nil {
			s += "{" + bqlQ(*x.Cost).RatString() + " " + x.Cost.Commodity + "}"
		}
		return s
	case *bqlInv:
		parts := []string{}
		for _, k := range x.lots() {
			parts = append(parts, x.m[k].units.RatString()+" "+k.com+"{"+x.m[k].cost.RatString()+" "+k.cur+"}")
		}
		return "i" + strings.Join(parts, ",")
	case []string:
		return "t" + strings.Join(x, "\x00")
	case bool:
		if x {
			return "bT"
		}
		return "bF"
	}
	return "?"
}

func bqlParseDate(s string) (time.Time, bool) {
	d, err := time.Parse("2006-01-02", strings.ReplaceAll(strings.TrimSpace(s), "/", "-"))
	return d, err == nil
}

// bqlCompare orders two values of kinds that compare; ok false when they
// do not (a NULL, a string against a number).
func bqlCompare(a, b any) (int, bool) {
	switch x := a.(type) {
	case *big.Rat:
		switch y := b.(type) {
		case *big.Rat:
			return x.Cmp(y), true
		case Amount:
			return x.Cmp(bqlQ(y)), true
		case bqlPos:
			return x.Cmp(bqlQ(y.Units)), true
		}
	case string:
		switch y := b.(type) {
		case string:
			return strings.Compare(x, y), true
		case time.Time:
			if d, ok := bqlParseDate(x); ok {
				return d.Compare(y), true
			}
		}
	case time.Time:
		switch y := b.(type) {
		case time.Time:
			return x.Compare(y), true
		case string:
			if d, ok := bqlParseDate(y); ok {
				return x.Compare(d), true
			}
		}
	case bool:
		if y, ok := b.(bool); ok {
			switch {
			case x == y:
				return 0, true
			case !x:
				return -1, true
			}
			return 1, true
		}
	case Amount:
		switch y := b.(type) {
		case Amount:
			if x.Commodity == y.Commodity {
				return bqlQ(x).Cmp(bqlQ(y)), true
			}
		case *big.Rat:
			return bqlQ(x).Cmp(y), true
		}
	case bqlPos:
		switch y := b.(type) {
		case bqlPos:
			if x.Units.Commodity == y.Units.Commodity {
				return bqlQ(x.Units).Cmp(bqlQ(y.Units)), true
			}
		case Amount:
			if x.Units.Commodity == y.Commodity {
				return bqlQ(x.Units).Cmp(bqlQ(y)), true
			}
		case *big.Rat:
			return bqlQ(x.Units).Cmp(y), true
		}
	case []string:
		if y, ok := b.([]string); ok {
			return strings.Compare(strings.Join(x, "\x00"), strings.Join(y, "\x00")), true
		}
	}
	return 0, false
}

// bqlSortCmp is a total order for ORDER BY: NULL first, then what compares,
// then by kind and text.
func bqlSortCmp(a, b any) int {
	if a == nil || b == nil {
		switch {
		case a == nil && b == nil:
			return 0
		case a == nil:
			return -1
		}
		return 1
	}
	if c, ok := bqlCompare(a, b); ok {
		return c
	}
	if ia, ok := a.(*bqlInv); ok {
		if ib, ok := b.(*bqlInv); ok {
			// By the first commodity's number, as people sort balances.
			ma, mb := ia.units(), ib.units()
			ca, cb := ma.Commodities(), mb.Commodities()
			if len(ca) > 0 && len(cb) > 0 && ca[0] == cb[0] {
				return ma[ca[0]].Cmp(mb[cb[0]])
			}
		}
	}
	if ta, tb := bqlTypeOf(a), bqlTypeOf(b); ta != tb {
		return strings.Compare(ta, tb)
	}
	return strings.Compare(bqlKey(a), bqlKey(b))
}

func bqlTruthy(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case string:
		return x != ""
	case *big.Rat:
		return x.Sign() != 0
	case []string:
		return len(x) > 0
	case *bqlInv:
		return len(x.lots()) > 0
	}
	return true
}

func bqlNeg(v any) any {
	switch x := v.(type) {
	case *big.Rat:
		return new(big.Rat).Neg(x)
	case Amount:
		return Amount{x.Commodity, new(big.Rat).Neg(bqlQ(x))}
	case bqlPos:
		out := x
		out.Units = Amount{x.Units.Commodity, new(big.Rat).Neg(bqlQ(x.Units))}
		if x.Cost != nil {
			c := Amount{x.Cost.Commodity, new(big.Rat).Neg(bqlQ(*x.Cost))}
			out.Cost = &c
		}
		return out
	case *bqlInv:
		return x.scale(big.NewRat(-1, 1))
	}
	return nil
}

func bqlAmountish(v any) bool {
	switch v.(type) {
	case Amount, bqlPos, *bqlInv:
		return true
	}
	return false
}

// bqlArith is a + b, a - b, a * b, a / b or a % b. NULL for what has no
// answer (a NULL, a division by zero, a string times a date).
func bqlArith(op string, a, b any) any {
	if a == nil || b == nil {
		return nil
	}
	switch x := a.(type) {
	case *big.Rat:
		switch y := b.(type) {
		case *big.Rat:
			switch op {
			case "+":
				return new(big.Rat).Add(x, y)
			case "-":
				return new(big.Rat).Sub(x, y)
			case "*":
				return new(big.Rat).Mul(x, y)
			case "/":
				if y.Sign() == 0 {
					return nil
				}
				return new(big.Rat).Quo(x, y)
			case "%":
				if !x.IsInt() || !y.IsInt() || y.Sign() == 0 {
					return nil
				}
				return new(big.Rat).SetInt(new(big.Int).Rem(x.Num(), y.Num()))
			}
		case Amount, bqlPos, *bqlInv:
			if op == "*" {
				return bqlArith("*", b, a)
			}
		}
	case string:
		if y, ok := b.(string); ok && op == "+" {
			return x + y
		}
	case time.Time:
		switch y := b.(type) {
		case *big.Rat:
			if !y.IsInt() {
				return nil
			}
			n := int(y.Num().Int64())
			switch op {
			case "+":
				return x.AddDate(0, 0, n)
			case "-":
				return x.AddDate(0, 0, -n)
			}
		case time.Time:
			if op == "-" {
				return bqlRat(bqlDays(x, y))
			}
		}
	case Amount, bqlPos, *bqlInv:
		if r, ok := b.(*big.Rat); ok {
			switch op {
			case "*":
				return bqlScale(a, r)
			case "/":
				if r.Sign() == 0 {
					return nil
				}
				return bqlScale(a, new(big.Rat).Inv(r))
			}
			return nil
		}
		if !bqlAmountish(b) || (op != "+" && op != "-") {
			return nil
		}
		if op == "-" {
			b = bqlNeg(b)
		}
		if xa, ok := a.(Amount); ok {
			if ya, ok := b.(Amount); ok && xa.Commodity == ya.Commodity {
				return Amount{xa.Commodity, new(big.Rat).Add(bqlQ(xa), bqlQ(ya))}
			}
		}
		inv := bqlNewInv()
		inv.addAny(a)
		inv.addAny(b)
		return inv
	}
	return nil
}

func bqlScale(v any, r *big.Rat) any {
	switch x := v.(type) {
	case Amount:
		return Amount{x.Commodity, new(big.Rat).Mul(bqlQ(x), r)}
	case bqlPos:
		out := x
		out.Units = Amount{x.Units.Commodity, new(big.Rat).Mul(bqlQ(x.Units), r)}
		if x.Cost != nil {
			c := Amount{x.Cost.Commodity, new(big.Rat).Mul(bqlQ(*x.Cost), r)}
			out.Cost = &c
		}
		return out
	case *bqlInv:
		return x.scale(r)
	}
	return nil
}

// bqlDays is a - b in whole days.
func bqlDays(a, b time.Time) int {
	a = time.Date(a.Year(), a.Month(), a.Day(), 0, 0, 0, 0, time.UTC)
	b = time.Date(b.Year(), b.Month(), b.Day(), 0, 0, 0, 0, time.UTC)
	return int(a.Sub(b).Hours() / 24)
}

// bqlArithType is the type a + b has, or a complaint.
func bqlArithType(op, a, b string) (string, bool) {
	loose := func(t string) bool { return t == "any" || t == "null" }
	amountish := func(t string) bool { return t == "amount" || t == "position" || t == "inventory" }
	switch {
	case loose(a) || loose(b):
		return "any", true
	case a == "number" && b == "number":
		return "number", true
	case amountish(a) && b == "number" && (op == "*" || op == "/"):
		return a, true
	case a == "number" && amountish(b) && op == "*":
		return b, true
	case amountish(a) && amountish(b) && (op == "+" || op == "-"):
		if a == "amount" && b == "amount" {
			return "any", true
		}
		return "inventory", true
	case a == "string" && b == "string" && op == "+":
		return "string", true
	case a == "date" && b == "number" && (op == "+" || op == "-"):
		return "date", true
	case a == "date" && b == "date" && op == "-":
		return "number", true
	}
	return "", false
}
