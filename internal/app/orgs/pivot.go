package orgs

/* SDOC: Tables
* Pivot tables

	A pivot block sums (or counts, averages...) one column of a named table
	by the values of others, and writes the answer as a table that refreshes
	like any dynamic block (C-c C-c on the BEGIN line, =orgs dblock=, worg's
	▶ Run):

	#+BEGIN_EXAMPLE
	#+BEGIN: pivot :source sales :rows Region :cols Quarter :value Amount :agg sum
	| Region | Q1  | Q2  | Total |
	|--------+-----+-----+-------|
	| North  | 120 |  80 |   200 |
	| South  |  40 |  60 |   100 |
	|--------+-----+-----+-------|
	| Total  | 160 | 140 |   300 |
	#+END:
	#+END_EXAMPLE

	| Parameter   | Meaning                                                                 |
	|-------------+-------------------------------------------------------------------------|
	| =:source=   | the =#+NAME:= of the table to read (this file's first, then any)        |
	| =:rows=     | the column whose values make the rows; =(Region Product)= for several  |
	| =:cols=     | the column whose values make the columns; leave out for one column     |
	| =:value=    | the column added up; not needed for =count=                             |
	| =:agg=      | =sum= (default), =count=, =mean=, =min=, =max=, =median=                |
	| =:where=    | only rows where =Column=value= (or =<>=, =>=, =<=, =~= for contains); several with =&= |
	| =:sort=     | =label= (default) or =value=, the largest total first                   |
	| =:totals=   | =nil= leaves out the Total row and column                               |
	| =:format=   | a printf format for the numbers, e.g. =%.2f=                            |

	Columns are named by their header text (any case) or as =$3=. The source
	table's header is not data, and nor is a total row under its last rule
	(one or two rows after the last of two or more rules), so a pivot of a
	budget does not count its total twice. Months and weekdays sort in
	calendar order, anything else as numbers where it can.
EDOC */

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/ihdavids/go-org/org"
)

func init() {
	dynGenerators["pivot"] = dynPivot
}

type pivotSpec struct {
	Rows   []string
	Cols   string
	Value  string
	Agg    string
	Where  []pivotCond
	Sort   string
	Totals bool
	Format string
}

type pivotCond struct {
	Col, Op, Value string
}

var pivotCondRe = regexp.MustCompile(`^\s*(.+?)\s*(<>|>=|<=|=|>|<|~)\s*(.*?)\s*$`)

func parsePivotSpec(c *dynCtx) (pivotSpec, error) {
	s := pivotSpec{
		Cols:   unquote(c.param("cols", "")),
		Value:  unquote(c.param("value", "")),
		Agg:    strings.ToLower(unquote(c.param("agg", "sum"))),
		Sort:   strings.ToLower(unquote(c.param("sort", "label"))),
		Totals: c.param("totals", "t") != "nil",
		Format: unquote(c.param("format", "")),
	}
	rows := strings.TrimSpace(c.param("rows", ""))
	if strings.HasPrefix(rows, "(") && strings.HasSuffix(rows, ")") {
		for _, r := range strings.Fields(rows[1 : len(rows)-1]) {
			s.Rows = append(s.Rows, unquote(r))
		}
	} else if rows != "" {
		s.Rows = []string{unquote(rows)}
	}
	if len(s.Rows) == 0 {
		return s, fmt.Errorf("pivot needs :rows, the column whose values make the rows")
	}
	switch s.Agg {
	case "sum", "count", "mean", "avg", "average", "min", "max", "median":
	default:
		return s, fmt.Errorf("pivot :agg %q is not sum, count, mean, min, max or median", s.Agg)
	}
	if s.Agg != "count" && s.Value == "" {
		return s, fmt.Errorf("pivot needs :value, the column to %s", s.Agg)
	}
	if w := unquote(c.param("where", "")); w != "" {
		for _, part := range strings.Split(w, "&") {
			m := pivotCondRe.FindStringSubmatch(part)
			if m == nil {
				return s, fmt.Errorf("pivot :where %q is not Column=value", part)
			}
			s.Where = append(s.Where, pivotCond{m[1], m[2], m[3]})
		}
	}
	return s, nil
}

func unquote(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		if u, err := strconv.Unquote(s); err == nil {
			return u
		}
		return s[1 : len(s)-1]
	}
	return s
}

func dynPivot(c *dynCtx) ([]string, error) {
	spec, err := parsePivotSpec(c)
	if err != nil {
		return nil, err
	}
	src := unquote(c.param("source", ""))
	if src == "" {
		return nil, fmt.Errorf("pivot needs :source, the #+NAME: of a table")
	}
	tf := GetDb().GetNamedTable(src, c.File.Filename)
	if tf == nil || tf.Table == nil {
		return nil, fmt.Errorf("there is no table named %q", src)
	}
	out, err := pivotOf(pivotSourceRows(tf.Table), tf.Table.ColNames, spec)
	if err != nil {
		return nil, err
	}
	return orgTableLines(out), nil
}

// The table as rows of cells, nil for a rule, as the pivot reads it.
func pivotSourceRows(tbl *org.Table) [][]string {
	out := [][]string{}
	for _, r := range tableRows(tbl) {
		if r.Kind == "sep" {
			out = append(out, nil)
			continue
		}
		cells := make([]string, len(r.Cells))
		for i, c := range r.Cells {
			cells[i] = strings.TrimSpace(c)
		}
		out = append(out, cells)
	}
	return out
}

var advancedMarks = map[string]bool{"!": true, "^": true, "_": true, "$": true, "/": true}

// pivotOf works the pivot out from a table's rows (nil = a rule). The
// header is the first row when a rule follows it; a footer is one or two
// rows after the last of two or more rules - worg's fixedRows
// (worg/src/sheetops.ts) reads a table the same way.
func pivotOf(rows [][]string, names map[string]int, spec pivotSpec) ([][]string, error) {
	header := []string{}
	body := []int{}
	hasHeader := len(rows) > 1 && rows[0] != nil && rows[1] == nil
	if hasHeader {
		header = rows[0]
	}
	rules := []int{}
	for i, r := range rows {
		if r == nil {
			rules = append(rules, i)
		}
	}
	footer := len(rows)
	if len(rules) >= 2 {
		last := rules[len(rules)-1]
		if tail := len(rows) - 1 - last; tail >= 1 && tail <= 2 {
			footer = last + 1
		}
	}
	for i, r := range rows {
		if r == nil || (hasHeader && i == 0) || i >= footer {
			continue
		}
		if len(r) > 0 && advancedMarks[r[0]] {
			continue
		}
		body = append(body, i)
	}
	col := func(name string) (int, error) {
		n := strings.TrimSpace(name)
		if m := regexp.MustCompile(`^\$(\d+)$`).FindStringSubmatch(n); m != nil {
			v, _ := strconv.Atoi(m[1])
			return v - 1, nil
		}
		for i, h := range header {
			if strings.EqualFold(strings.TrimSpace(h), n) {
				return i, nil
			}
		}
		if v, ok := names[strings.TrimPrefix(n, "$")]; ok {
			return v - 1, nil
		}
		return -1, fmt.Errorf("the source table has no column %q (its header: %s)", name, strings.Join(header, ", "))
	}
	rowCols := []int{}
	for _, r := range spec.Rows {
		c, err := col(r)
		if err != nil {
			return nil, err
		}
		rowCols = append(rowCols, c)
	}
	colCol, valCol := -1, -1
	var err error
	if spec.Cols != "" {
		if colCol, err = col(spec.Cols); err != nil {
			return nil, err
		}
	}
	if spec.Value != "" {
		if valCol, err = col(spec.Value); err != nil {
			return nil, err
		}
	}
	type condCol struct {
		c    int
		cond pivotCond
	}
	conds := []condCol{}
	for _, w := range spec.Where {
		c, err := col(w.Col)
		if err != nil {
			return nil, err
		}
		conds = append(conds, condCol{c, w})
	}
	at := func(r []string, c int) string {
		if c >= 0 && c < len(r) {
			return r[c]
		}
		return ""
	}
	// Values per (row key, column key); "" column key when no :cols.
	cells := map[string]map[string][]float64{}
	counts := map[string]map[string]int{}
	rowKeys, colKeys := []string{}, []string{}
	seenRow, seenCol := map[string]bool{}, map[string]bool{}
	rowParts := map[string][]string{}
	for _, i := range body {
		r := rows[i]
		ok := true
		for _, cc := range conds {
			if !pivotHolds(at(r, cc.c), cc.cond) {
				ok = false
				break
			}
		}
		if !ok {
			continue
		}
		parts := []string{}
		for _, c := range rowCols {
			parts = append(parts, at(r, c))
		}
		rk := strings.Join(parts, "\x1f")
		ck := ""
		if colCol >= 0 {
			ck = at(r, colCol)
		}
		if !seenRow[rk] {
			seenRow[rk] = true
			rowKeys = append(rowKeys, rk)
			rowParts[rk] = parts
		}
		if !seenCol[ck] {
			seenCol[ck] = true
			colKeys = append(colKeys, ck)
		}
		if cells[rk] == nil {
			cells[rk] = map[string][]float64{}
			counts[rk] = map[string]int{}
		}
		if spec.Agg == "count" {
			if valCol < 0 || at(r, valCol) != "" {
				counts[rk][ck]++
			}
			continue
		}
		if v, ok := pivotNumber(at(r, valCol)); ok {
			cells[rk][ck] = append(cells[rk][ck], v)
		}
	}
	if spec.Agg != "count" && len(rowKeys) > 0 {
		any := false
		for _, m := range cells {
			for _, xs := range m {
				if len(xs) > 0 {
					any = true
				}
			}
		}
		if !any {
			return nil, fmt.Errorf("%s holds no numbers to %s: count it instead, or pick another column", spec.Value, spec.Agg)
		}
	}
	agg := func(xs []float64, n int) (float64, bool) {
		if spec.Agg == "count" {
			return float64(n), true
		}
		if len(xs) == 0 {
			return 0, false
		}
		switch spec.Agg {
		case "sum":
			s := 0.0
			for _, x := range xs {
				s += x
			}
			return s, true
		case "mean", "avg", "average":
			s := 0.0
			for _, x := range xs {
				s += x
			}
			return s / float64(len(xs)), true
		case "min":
			m := xs[0]
			for _, x := range xs {
				m = math.Min(m, x)
			}
			return m, true
		case "max":
			m := xs[0]
			for _, x := range xs {
				m = math.Max(m, x)
			}
			return m, true
		case "median":
			s := append([]float64{}, xs...)
			sort.Float64s(s)
			if len(s)%2 == 1 {
				return s[len(s)/2], true
			}
			return (s[len(s)/2-1] + s[len(s)/2]) / 2, true
		}
		return 0, false
	}
	fmtNum := func(v float64) string {
		if spec.Format != "" {
			return fmt.Sprintf(spec.Format, v)
		}
		if v == math.Trunc(v) && math.Abs(v) < 1e15 {
			return strconv.FormatFloat(v, 'f', 0, 64)
		}
		return strconv.FormatFloat(v, 'f', 2, 64)
	}
	// Totals are the aggregate over all the values of the row or column,
	// not the sum of the cells: a mean's total is the mean of everything.
	rowAll := func(rk string) ([]float64, int) {
		var xs []float64
		n := 0
		for _, ck := range colKeys {
			xs = append(xs, cells[rk][ck]...)
			n += counts[rk][ck]
		}
		return xs, n
	}
	colAll := func(ck string) ([]float64, int) {
		var xs []float64
		n := 0
		for _, rk := range rowKeys {
			xs = append(xs, cells[rk][ck]...)
			n += counts[rk][ck]
		}
		return xs, n
	}
	sortLabels(colKeys)
	if spec.Sort == "value" {
		tot := map[string]float64{}
		for _, rk := range rowKeys {
			xs, n := rowAll(rk)
			tot[rk], _ = agg(xs, n)
		}
		sort.SliceStable(rowKeys, func(i, j int) bool { return tot[rowKeys[i]] > tot[rowKeys[j]] })
	} else {
		sortRowKeys(rowKeys, rowParts)
	}
	head := append([]string{}, spec.Rows...)
	for i, r := range rowCols {
		if r < len(header) && header[r] != "" {
			head[i] = header[r]
		}
	}
	single := colCol < 0
	if single {
		label := strings.ToUpper(spec.Agg[:1]) + spec.Agg[1:]
		if valCol >= 0 && valCol < len(header) && spec.Agg != "count" {
			label = header[valCol]
		}
		head = append(head, label)
	} else {
		for _, ck := range colKeys {
			if ck == "" {
				ck = "(none)"
			}
			head = append(head, ck)
		}
		if spec.Totals {
			head = append(head, "Total")
		}
	}
	out := [][]string{head, nil}
	for _, rk := range rowKeys {
		line := []string{}
		for _, p := range rowParts[rk] {
			if p == "" {
				p = "(none)"
			}
			line = append(line, strings.ReplaceAll(p, "|", "\\vert{}"))
		}
		for _, ck := range colKeys {
			if v, ok := agg(cells[rk][ck], counts[rk][ck]); ok {
				line = append(line, fmtNum(v))
			} else {
				line = append(line, "")
			}
		}
		if !single && spec.Totals {
			xs, n := rowAll(rk)
			v, ok := agg(xs, n)
			if ok {
				line = append(line, fmtNum(v))
			} else {
				line = append(line, "")
			}
		}
		out = append(out, line)
	}
	if spec.Totals && len(rowKeys) > 1 {
		line := []string{"Total"}
		for range rowCols[1:] {
			line = append(line, "")
		}
		var all []float64
		n := 0
		for _, ck := range colKeys {
			xs, cn := colAll(ck)
			all = append(all, xs...)
			n += cn
			if v, ok := agg(xs, cn); ok {
				line = append(line, fmtNum(v))
			} else {
				line = append(line, "")
			}
		}
		if !single {
			if v, ok := agg(all, n); ok {
				line = append(line, fmtNum(v))
			} else {
				line = append(line, "")
			}
		}
		out = append(out, nil, line)
	}
	return out, nil
}

func pivotNumber(s string) (float64, bool) {
	t := strings.NewReplacer(",", "", "$", "", "€", "", "£", "").Replace(strings.TrimSpace(s))
	if t == "" {
		return 0, false
	}
	v, err := strconv.ParseFloat(t, 64)
	return v, err == nil
}

func pivotHolds(cell string, c pivotCond) bool {
	if c.Op == "~" {
		return strings.Contains(strings.ToLower(cell), strings.ToLower(c.Value))
	}
	a, okA := pivotNumber(cell)
	b, okB := pivotNumber(c.Value)
	var cmp int
	if okA && okB {
		switch {
		case a < b:
			cmp = -1
		case a > b:
			cmp = 1
		}
	} else {
		cmp = strings.Compare(strings.ToLower(cell), strings.ToLower(c.Value))
	}
	switch c.Op {
	case "=":
		return cmp == 0
	case "<>":
		return cmp != 0
	case "<":
		return cmp < 0
	case ">":
		return cmp > 0
	case "<=":
		return cmp <= 0
	case ">=":
		return cmp >= 0
	}
	return false
}

var calendarWords = [][]string{
	{"jan", "feb", "mar", "apr", "may", "jun", "jul", "aug", "sep", "oct", "nov", "dec"},
	{"mon", "tue", "wed", "thu", "fri", "sat", "sun"},
}

// calendarIndex places a month or weekday name (Jan, january, Mon...) in its
// year or week, or -1.
func calendarIndex(list []string, s string) int {
	t := strings.ToLower(strings.TrimSpace(s))
	if len(t) < 3 {
		return -1
	}
	for i, w := range list {
		if strings.HasPrefix(t, w) {
			return i
		}
	}
	return -1
}

// labelLess orders labels as a person expects: numbers as numbers, months
// and weekdays in calendar order, other text by its letters with the digits
// in it read as numbers (Q2 before Q10). Empty sorts last.
func labelLess(a, b string) bool {
	if a == "" || b == "" {
		return b == "" && a != ""
	}
	if x, ok := pivotNumber(a); ok {
		if y, ok := pivotNumber(b); ok {
			return x < y
		}
	}
	for _, list := range calendarWords {
		i, j := calendarIndex(list, a), calendarIndex(list, b)
		if i >= 0 && j >= 0 {
			return i < j
		}
	}
	return naturalLess(strings.ToLower(a), strings.ToLower(b))
}

var digitRun = regexp.MustCompile(`\d+|\D+`)

func naturalLess(a, b string) bool {
	pa, pb := digitRun.FindAllString(a, -1), digitRun.FindAllString(b, -1)
	for i := 0; i < len(pa) && i < len(pb); i++ {
		if pa[i] == pb[i] {
			continue
		}
		x, e1 := strconv.Atoi(pa[i])
		y, e2 := strconv.Atoi(pb[i])
		if e1 == nil && e2 == nil {
			return x < y
		}
		return pa[i] < pb[i]
	}
	return len(pa) < len(pb)
}

func sortLabels(xs []string) {
	sort.SliceStable(xs, func(i, j int) bool { return labelLess(xs[i], xs[j]) })
}

func sortRowKeys(keys []string, parts map[string][]string) {
	sort.SliceStable(keys, func(i, j int) bool {
		a, b := parts[keys[i]], parts[keys[j]]
		for k := range a {
			if a[k] != b[k] {
				return labelLess(a[k], b[k])
			}
		}
		return false
	})
}

// PivotRequest is POST /table/pivot: a pivot of one table, written under it.
type PivotRequest struct {
	Filename string
	Id       int
	Rows     []string
	Cols     string
	Value    string
	Agg      string
	Where    string // Column=value, several joined with &
	Sort     string
	NoTotals bool
	Format   string
	// Live writes a #+BEGIN: pivot block that refreshes (the table needs a
	// #+NAME:); otherwise the pivot is written once as a plain table, named
	// Name when given.
	Live bool
	Name string
	// Preview answers the table without writing anything.
	Preview bool
}

type PivotResult struct {
	Ok    bool
	Msg   string
	Lines []string `json:",omitempty"`
	Line  int      // zero based line the written block or table starts on
}

/* SDOC: API
* POST /table/pivot — Pivot A Table
	#+BEGIN_EXAMPLE
	{ "Filename": "/org/sales.org", "Id": 0, "Rows": ["Region"], "Cols": "Quarter",
	  "Value": "Amount", "Agg": "sum", "Live": true }
	#+END_EXAMPLE

	Works out a pivot of table =Id= of =Filename= (see Pivot tables) and
	writes it under the table: with =Live= a =#+BEGIN: pivot= block naming the
	table as =:source= (so the table needs a =#+NAME:=), filled in at once;
	without, the pivot as a plain table, with =#+NAME: Name= above it when
	=Name= is given. =Preview= answers the lines in =Lines= and writes
	nothing. Only the added lines change in the file.
EDOC */
func PostTablePivot(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	var req PivotRequest
	if err := json.Unmarshal(body, &req); err != nil {
		dynJson(w, PivotResult{Msg: err.Error()})
		return
	}
	res, err := TablePivot(&req)
	if err != nil {
		res = PivotResult{Msg: err.Error()}
	}
	dynJson(w, res)
}

// pivotHeader is the BEGIN line's parameters for a request.
func pivotHeader(source string, req *PivotRequest) string {
	q := func(s string) string {
		if s == "" || strings.ContainsAny(s, " \t\"()") {
			return strconv.Quote(s)
		}
		return s
	}
	parts := []string{":source " + q(source)}
	if len(req.Rows) == 1 {
		parts = append(parts, ":rows "+q(req.Rows[0]))
	} else {
		rs := []string{}
		for _, r := range req.Rows {
			rs = append(rs, q(r))
		}
		parts = append(parts, ":rows ("+strings.Join(rs, " ")+")")
	}
	if req.Cols != "" {
		parts = append(parts, ":cols "+q(req.Cols))
	}
	if req.Value != "" {
		parts = append(parts, ":value "+q(req.Value))
	}
	if req.Agg != "" && req.Agg != "sum" {
		parts = append(parts, ":agg "+req.Agg)
	}
	if req.Where != "" {
		parts = append(parts, ":where "+strconv.Quote(req.Where))
	}
	if req.Sort == "value" {
		parts = append(parts, ":sort value")
	}
	if req.NoTotals {
		parts = append(parts, ":totals nil")
	}
	if req.Format != "" {
		parts = append(parts, ":format "+strconv.Quote(req.Format))
	}
	return strings.Join(parts, " ")
}

func TablePivot(req *PivotRequest) (PivotResult, error) {
	ref, lines, err := loadTable(req.Filename, req.Id)
	if err != nil {
		return PivotResult{}, err
	}
	header := pivotHeader(ref.Name, req)
	c := &dynCtx{File: ref.File, Block: dynBlock{Name: "pivot", Params: parseDynParams(header)}}
	spec, err := parsePivotSpec(c)
	if err != nil {
		return PivotResult{}, err
	}
	rows, err := pivotOf(pivotSourceRows(ref.Table), ref.Table.ColNames, spec)
	if err != nil {
		return PivotResult{}, err
	}
	indent := ""
	if ref.Table.Pos.Row < len(lines) {
		indent = leadingWhitespace(lines[ref.Table.Pos.Row])
	}
	body := orgTableLines(rows)
	add := []string{""}
	if req.Live {
		if ref.Name == "" {
			return PivotResult{}, fmt.Errorf("a live pivot reads its table by #+NAME:, and this table has none: name it first")
		}
		add = append(add, indent+"#+BEGIN: pivot "+header)
		for _, l := range body {
			add = append(add, indent+l)
		}
		add = append(add, indent+"#+END:")
	} else {
		if n := strings.TrimSpace(req.Name); n != "" {
			add = append(add, indent+"#+NAME: "+n)
		}
		for _, l := range body {
			add = append(add, indent+l)
		}
	}
	at := tableLastLine(ref.Table) + 1
	if req.Preview {
		return PivotResult{Ok: true, Lines: add[1:], Line: at + 1}, nil
	}
	if at > len(lines) {
		at = len(lines)
	}
	next := append(append(append([]string{}, lines[:at]...), add...), lines[at:]...)
	if err := writeLines(ref.File.Filename, next); err != nil {
		return PivotResult{}, err
	}
	return PivotResult{Ok: true, Msg: fmt.Sprintf("pivot written at line %d", at+2), Lines: add[1:], Line: at + 1}, nil
}
