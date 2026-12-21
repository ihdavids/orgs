package orgs

import (
	"strings"
	"testing"

	"github.com/ihdavids/go-org/org"
	"github.com/ihdavids/orgs/internal/common"
)

const refsTable = `* B
| Cat | P | A  |
|-----+---+----|
| a   | 1 | 10 |
| b   | 2 | 20 |
| c   | 4 | 40 |
|-----+---+----|
| T   |   |    |
#+TBLFM: `

// Row-only ranges are this column's rows, and rule references are rows, as
// in org. vsum(@2..@-1) used to add the first row across.
func TestRowOnlyRangesAndRuleRefs(t *testing.T) {
	for f, want := range map[string]string{
		"@>$2=vsum(@2..@-1)":     "7",
		"@>$3=vsum(@2..@-1)":     "70",
		"@>$2=vsum(@I..@II)":     "7",
		"@>$2=vsum(@I$2..@II$2)": "7",
		"@>$2=vsum(@-II..@-I)":   "7",
		"@>$2=vsum(@I+2..@II)":   "6",
		"@>$2=vsum(@I..@II-2)":   "3",
		"@>$2=vsum(@<<..@>>)":    "7",
		"@>$2=vsum(@2$2..@-1$2)": "7",
		"@>$2=@I+1$3":            "10",
	} {
		tbl := evalOrgTable(t, refsTable+f+"\n")
		col := 2
		if strings.HasPrefix(f, "@>$3") {
			col = 3
		}
		if got := cell(tbl, 5, col); got != want {
			t.Errorf("%s: got %q want %q", f, got, want)
		}
	}
}

func TestRuleRefMissingRule(t *testing.T) {
	doc := org.New().Parse(strings.NewReader(refsTable+"@>$2=vsum(@III..@IV)\n"), "test.org")
	sec := doc.Outline.Children[0]
	err := ExecuteFormula(nil, sec, &common.OrgFile{Filename: "test.org", Doc: doc}, sec.Headline.Tables[0])
	if err == nil || !strings.Contains(err.Error(), "rule") {
		t.Fatalf("want a missing-rule error, got %v", err)
	}
}

// The demo budget: totals under a rule, a column formula beside them.
func TestBudgetTotals(t *testing.T) {
	tbl := evalOrgTable(t, `* Budget
| Category  | Planned | Actual | Difference |
|-----------+---------+--------+------------|
| Rent      |    1800 |   1800 |            |
| Groceries |     600 |    642 |            |
| Transport |     150 |    118 |            |
| Utilities |     220 |    205 |            |
| Fun       |     200 |    260 |            |
|-----------+---------+--------+------------|
| Total     |         |        |            |
#+TBLFM: $4=$2-$3::@>$2=vsum(@2..@-1)::@>$3=vsum(@2..@-1)
`)
	expectCells(t, tbl, map[string]string{"@7$2": "2970", "@7$3": "3025", "@3$4": "-42"})
}
