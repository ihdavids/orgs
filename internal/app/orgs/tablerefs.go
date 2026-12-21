package orgs

// Two readings of a formula's references that org has and the range matcher
// (rowColRe) does not, applied to the expression before it is matched:
//
//   - Rule references. @I is the first horizontal rule, @II the second, @-I
//     the first rule above the row being worked out, @+I the first below,
//     and @I+2 / @II-1 count data rows from a rule. They become plain row
//     numbers here. A bare rule is the row after it, except as the end of a
//     range, where it is the row before it: @I..@II is the rows between the
//     first two rules, which is what org means by it.
//   - A range given by rows alone (@2..@-1) is those rows of the column
//     being worked out, as in org. It used to be read as whole rows, so the
//     budget's @>$2=vsum(@2..@-1) added up the first row across (3600 for
//     2970).

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/ihdavids/go-org/org"
)

// @, an optional direction, a roman numeral of I, V and X, an optional count
// of rows from the rule. Not followed by a letter, so @Ix is left alone.
var hlineRefRe = regexp.MustCompile(`@([-+]?)([IVX]+)([-+][0-9]+)?(\.\.)?`)

// rowsAboveRules lists, for each horizontal rule in order, how many data
// rows (the ones @N counts) are above it.
func rowsAboveRules(tbl *org.Table) []int {
	var out []int
	data := 0
	for i := range tbl.Rows {
		if tbl.IsSeparatorRow(i) {
			out = append(out, data)
		} else {
			data++
		}
	}
	return out
}

// resolveHlineRefs writes every rule reference in expr as the row number it
// stands for while row cur is worked out.
func resolveHlineRefs(expr string, tbl *org.Table, cur int) (string, error) {
	if !strings.Contains(expr, "@") {
		return expr, nil
	}
	var bad error
	rules := rowsAboveRules(tbl)
	locs := hlineRefRe.FindAllStringSubmatchIndex(expr, -1)
	if len(locs) == 0 {
		return expr, nil
	}
	var b strings.Builder
	last := 0
	for _, m := range locs {
		end := m[1]
		// A letter or digit right after the numeral means this was a name
		// that happens to start with I, V or X.
		numEnd := m[5]
		if m[6] >= 0 {
			numEnd = m[7]
		}
		if numEnd < len(expr) && isNameChar(expr[numEnd]) {
			continue
		}
		dir := expr[m[2]:m[3]]
		n, err := org.RomanStringToInt(expr[m[4]:m[5]])
		if err != nil || n < 1 {
			continue
		}
		offset := 0
		hasOffset := m[6] >= 0
		if hasOffset {
			offset, _ = strconv.Atoi(expr[m[6]:m[7]])
		}
		isRangeStart := m[8] >= 0
		// The end of a range is a reference preceded by "..".
		isRangeEnd := m[0] >= 2 && expr[m[0]-2:m[0]] == ".."
		// Which rule: counted from the top, or from the current row up or down.
		idx := -1
		switch dir {
		case "":
			idx = n - 1
		case "-":
			// rules above row cur: those with fewer than cur data rows above
			seen := 0
			for k := len(rules) - 1; k >= 0; k-- {
				if rules[k] < cur {
					seen++
					if seen == n {
						idx = k
						break
					}
				}
			}
		case "+":
			seen := 0
			for k := 0; k < len(rules); k++ {
				if rules[k] >= cur {
					seen++
					if seen == n {
						idx = k
						break
					}
				}
			}
		}
		if idx < 0 || idx >= len(rules) {
			if bad == nil {
				bad = fmt.Errorf("%s names a horizontal rule the table does not have", expr[m[0]:numEnd])
			}
			continue
		}
		above := rules[idx]
		var row int
		switch {
		case hasOffset && offset > 0:
			row = above + offset
		case hasOffset && offset < 0:
			row = above + 1 + offset
		case isRangeEnd && !isRangeStart:
			row = above
		default:
			row = above + 1
		}
		b.WriteString(expr[last:m[0]])
		b.WriteString("@")
		b.WriteString(strconv.Itoa(row))
		if isRangeStart {
			b.WriteString("..")
		}
		last = end
	}
	b.WriteString(expr[last:])
	return b.String(), bad
}

func isNameChar(c byte) bool {
	return c == '_' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
}

// rowOnlyRangeInColumn gives a range written by rows alone the current
// column at both ends: @2..@-1 in column 3 is @2$3..@-1$3. Anything else is
// returned as it came.
func rowOnlyRangeInColumn(txt string, col int) string {
	parts := strings.Split(txt, "..")
	if len(parts) != 2 {
		return txt
	}
	a, b := strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1])
	if !strings.HasPrefix(a, "@") || !strings.HasPrefix(b, "@") || strings.Contains(a, "$") || strings.Contains(b, "$") {
		return txt
	}
	lead := txt[:len(txt)-len(strings.TrimLeft(txt, " \t"))]
	c := "$" + strconv.Itoa(col)
	return lead + a + c + ".." + b + c
}
