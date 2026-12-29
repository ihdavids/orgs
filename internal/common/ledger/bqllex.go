package ledger

// The query language's words: see bql.go.

import (
	"fmt"
	"math/big"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	bqlEOF = iota
	bqlIdent
	bqlString
	bqlNumber
	bqlDate
	bqlOp
)

type bqlTok struct {
	kind int
	text string // an identifier as written, a string's contents, an operator
	pos  int    // byte offset into the query
	end  int
	num  *big.Rat
	date time.Time
}

// QueryError is a query that could not be read or run, at a line and
// column (from 1, in characters) of the query.
type QueryError struct {
	Line, Col int
	Msg       string
	// A name that was probably meant, for an unknown one.
	Hint string `json:",omitempty"`
}

func (e *QueryError) Error() string {
	s := fmt.Sprintf("%s at %d:%d", e.Msg, e.Line, e.Col)
	if e.Hint != "" {
		s += " (did you mean " + e.Hint + "?)"
	}
	return s
}

// bqlErrAt is an error at a byte offset of q.
func bqlErrAt(q string, pos int, hint string, format string, args ...interface{}) *QueryError {
	if pos > len(q) {
		pos = len(q)
	}
	if pos < 0 {
		pos = 0
	}
	line, col := 1, 1
	for _, r := range q[:pos] {
		if r == '\n' {
			line, col = line+1, 1
		} else {
			col++
		}
	}
	return &QueryError{Line: line, Col: col, Msg: fmt.Sprintf(format, args...), Hint: hint}
}

func bqlIsDigit(b byte) bool { return b >= '0' && b <= '9' }

// bqlLex splits a query into tokens.
func bqlLex(q string) ([]bqlTok, error) {
	toks := []bqlTok{}
	for i := 0; i < len(q); {
		r, size := utf8.DecodeRuneInString(q[i:])
		switch {
		case unicode.IsSpace(r):
			i += size
		case strings.HasPrefix(q[i:], "--"):
			for i < len(q) && q[i] != '\n' {
				i++
			}
		case r == '_' || unicode.IsLetter(r):
			j := i
			for j < len(q) {
				r2, s2 := utf8.DecodeRuneInString(q[j:])
				if r2 != '_' && !unicode.IsLetter(r2) && !unicode.IsDigit(r2) {
					break
				}
				j += s2
			}
			toks = append(toks, bqlTok{kind: bqlIdent, text: q[i:j], pos: i, end: j})
			i = j
		case bqlIsDigit(q[i]) || (q[i] == '.' && i+1 < len(q) && bqlIsDigit(q[i+1])):
			// A date: 2026-01-31 (or 2026/01/31).
			if i+10 <= len(q) && (q[i+4] == '-' || q[i+4] == '/') && q[i+7] == q[i+4] &&
				bqlAllDigits(q[i:i+4]) && bqlAllDigits(q[i+5:i+7]) && bqlAllDigits(q[i+8:i+10]) &&
				(i+10 == len(q) || !bqlIsDigit(q[i+10])) {
				d, err := time.Parse("2006-01-02", strings.ReplaceAll(q[i:i+10], "/", "-"))
				if err != nil {
					return nil, bqlErrAt(q, i, "", "%s is not a date", q[i:i+10])
				}
				toks = append(toks, bqlTok{kind: bqlDate, text: q[i : i+10], pos: i, end: i + 10, date: d})
				i += 10
				continue
			}
			j := i
			for j < len(q) && (bqlIsDigit(q[j]) || q[j] == '.' || q[j] == '_') {
				j++
			}
			n, ok := new(big.Rat).SetString(strings.ReplaceAll(q[i:j], "_", ""))
			if !ok {
				return nil, bqlErrAt(q, i, "", "%s is not a number", q[i:j])
			}
			toks = append(toks, bqlTok{kind: bqlNumber, text: q[i:j], pos: i, end: j, num: n})
			i = j
		case r == '\'' || r == '"':
			var b strings.Builder
			j := i + 1
			closed := false
			for j < len(q) {
				c := q[j]
				if c == '\\' && j+1 < len(q) {
					b.WriteByte(q[j+1])
					j += 2
					continue
				}
				if c == byte(r) {
					// '' inside a '…' string is a quote, as in SQL.
					if j+1 < len(q) && q[j+1] == byte(r) {
						b.WriteByte(c)
						j += 2
						continue
					}
					closed = true
					j++
					break
				}
				b.WriteByte(c)
				j++
			}
			if !closed {
				return nil, bqlErrAt(q, i, "", "a string with no closing %c", r)
			}
			toks = append(toks, bqlTok{kind: bqlString, text: b.String(), pos: i, end: j})
			i = j
		default:
			op := ""
			for _, o := range []string{"!=", "<>", "<=", ">=", "!~", "=~", "==", "=", "<", ">", "~", "+", "-", "*", "/", "%", "(", ")", ",", ";"} {
				if strings.HasPrefix(q[i:], o) {
					op = o
					break
				}
			}
			if op == "" {
				return nil, bqlErrAt(q, i, "", "unexpected %q", r)
			}
			n := len(op)
			switch op {
			case "<>":
				op = "!="
			case "==":
				op = "="
			case "=~":
				op = "~"
			}
			toks = append(toks, bqlTok{kind: bqlOp, text: op, pos: i, end: i + n})
			i += n
		}
	}
	toks = append(toks, bqlTok{kind: bqlEOF, pos: len(q), end: len(q)})
	return toks, nil
}

func bqlAllDigits(s string) bool {
	for i := 0; i < len(s); i++ {
		if !bqlIsDigit(s[i]) {
			return false
		}
	}
	return s != ""
}
