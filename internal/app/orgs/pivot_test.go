package orgs

import (
	"strings"
	"testing"
)

func pivotRows(text string) [][]string {
	out := [][]string{}
	for _, l := range strings.Split(strings.TrimSpace(text), "\n") {
		l = strings.TrimSpace(l)
		if strings.HasPrefix(l, "|-") {
			out = append(out, nil)
			continue
		}
		cells := strings.Split(strings.Trim(l, "|"), "|")
		for i := range cells {
			cells[i] = strings.TrimSpace(cells[i])
		}
		out = append(out, cells)
	}
	return out
}

const pivotSales = `
| Region | Quarter | Product | Amount | Status |
|--------+---------+---------+--------+--------|
| North  | Q1      | tea     |    100 | done   |
| South  | Q2      | tea     |     60 | done   |
| North  | Q1      | cake    |     20 | open   |
| North  | Q2      | tea     |     80 | done   |
| South  | Q1      | cake    |     40 | done   |
| North  | Q10     | tea     |      5 | done   |
|--------+---------+---------+--------+--------|
| Total  |         |         |    305 |        |
`

func pivotText(t *testing.T, spec pivotSpec) string {
	t.Helper()
	out, err := pivotOf(pivotRows(pivotSales), nil, spec)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Join(orgTableLines(out), "\n")
}

func TestPivot(t *testing.T) {
	got := pivotText(t, pivotSpec{Rows: []string{"Region"}, Cols: "quarter", Value: "Amount", Agg: "sum", Totals: true})
	want := `| Region |  Q1 |  Q2 | Q10 | Total |
|--------+-----+-----+-----+-------|
| North  | 120 |  80 |   5 |   205 |
| South  |  40 |  60 |     |   100 |
|--------+-----+-----+-----+-------|
| Total  | 160 | 140 |   5 |   305 |`
	if got != want {
		t.Errorf("sum by region and quarter (the total row is not counted again):\n%s", got)
	}
	got = pivotText(t, pivotSpec{Rows: []string{"Product"}, Agg: "count", Totals: true, Where: []pivotCond{{"Status", "=", "done"}}})
	if !strings.Contains(got, "| cake    |     1 |") || !strings.Contains(got, "| tea     |     4 |") || !strings.Contains(got, "| Total   |     5 |") {
		t.Errorf("count where done:\n%s", got)
	}
	got = pivotText(t, pivotSpec{Rows: []string{"Region", "Product"}, Value: "$4", Agg: "mean", Sort: "value", Totals: false, Format: "%.1f"})
	lines := strings.Split(got, "\n")
	if !strings.HasPrefix(lines[2], "| North  | tea") || !strings.Contains(lines[2], "61.7") || len(lines) != 6 {
		t.Errorf("mean by two keys, largest first, no totals:\n%s", got)
	}
	if _, err := pivotOf(pivotRows(pivotSales), nil, pivotSpec{Rows: []string{"Region"}, Value: "Status", Agg: "sum"}); err == nil || !strings.Contains(err.Error(), "no numbers") {
		t.Errorf("sum of text: %v", err)
	}
	if _, err := pivotOf(pivotRows(pivotSales), nil, pivotSpec{Rows: []string{"Colour"}, Agg: "count"}); err == nil || !strings.Contains(err.Error(), "no column") {
		t.Errorf("unknown column: %v", err)
	}
}

func TestLabelOrder(t *testing.T) {
	xs := []string{"Mar", "Jan", "Feb", "", "Dec"}
	sortLabels(xs)
	if strings.Join(xs, ",") != "Jan,Feb,Mar,Dec," {
		t.Errorf("months: %v", xs)
	}
	ys := []string{"item 10", "item 2", "10", "9"}
	sortLabels(ys)
	if strings.Join(ys, ",") != "9,10,item 2,item 10" {
		t.Errorf("natural: %v", ys)
	}
}

// The block end to end: a named table in one file, the pivot in another.
func TestPivotBlock(t *testing.T) {
	paths := loadOrg(t, map[string]string{
		"sales.org": "* Sales\n#+NAME: sales\n" + strings.TrimSpace(pivotSales) + "\n",
		"report.org": "* Report\n#+BEGIN: pivot :source sales :rows Region :value Amount :where \"Status=done\"\n#+END:\n" +
			"#+BEGIN: pivot :source nothere :rows Region :agg count\n#+END:\n",
	})
	p := paths["report.org"]
	res, err := refreshDynBlocks(p, func(dynBlock) bool { return true })
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Blocks) != 2 || !res.Blocks[0].Ok || res.Blocks[1].Ok || !strings.Contains(res.Blocks[1].Msg, "no table named") {
		t.Fatalf("blocks: %+v", res.Blocks)
	}
	got := readOrg(t, p)
	if !strings.Contains(got, "| North  |    185 |") || !strings.Contains(got, "| South  |    100 |") || !strings.Contains(got, "| Total  |    285 |") {
		t.Errorf("pivot block:\n%s", got)
	}
}

func TestTablePivotWrite(t *testing.T) {
	text := "* Sales\n#+NAME: sales\n" + strings.TrimSpace(pivotSales) + "\nAfter.\n"
	paths := loadOrg(t, map[string]string{"s.org": text})
	p := paths["s.org"]
	res, err := TablePivot(&PivotRequest{Filename: p, Id: 0, Rows: []string{"Product"}, Value: "Amount", Live: true})
	if err != nil || !res.Ok {
		t.Fatalf("%v %+v", err, res)
	}
	got := readOrg(t, p)
	if !strings.Contains(got, "#+BEGIN: pivot :source sales :rows Product :value Amount\n| Product | Amount |") || !strings.HasSuffix(got, "#+END:\nAfter.") {
		t.Errorf("live:\n%s", got)
	}
	// The block refreshes to the same thing.
	if r, err := refreshDynBlocks(p, func(dynBlock) bool { return true }); err != nil || !r.Blocks[0].Ok {
		t.Fatalf("refresh: %v %+v", err, r)
	}
	if readOrg(t, p) != got {
		t.Errorf("refresh changed it:\n%s", readOrg(t, p))
	}
}
