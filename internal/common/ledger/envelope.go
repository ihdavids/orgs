package ledger

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// ---------------------------------------------------------------------------
// Envelope budgeting: YNAB's way, from an org table of what each envelope
// was given each month
//
//	| Envelope      | 2026-01 | 2026-02 |
//	|---------------+---------+---------|
//	| Expenses:Food |    $400 |    $400 |
//	| Rent          |   $1500 |   $1500 |
// ---------------------------------------------------------------------------

// EnvelopeAssign is money given to an envelope for a month.
type EnvelopeAssign struct {
	Envelope string // an account, an account above others, or the end of one's name
	Month    string // 2026-01
	Amount   Amount // commodity "" is the report's
	File     string `json:",omitempty"`
	Line     int    `json:",omitempty"`
}

// EnvelopeOptions changes how envelopes roll over.
type EnvelopeOptions struct {
	// Overspending is taken from the next month's to be assigned and the
	// envelope starts the month at zero (YNAB's cash overspending), rather
	// than carrying the negative balance forward (the default).
	ResetNegative bool
}

// EnvelopeCell is one envelope in one month.
type EnvelopeCell struct {
	Assigned      float64
	Activity      float64 // spent: positive is money out
	Available     float64 // carried in + Assigned − Activity
	AssignedText  string
	ActivityText  string
	AvailableText string
	Overspent     bool `json:",omitempty"`
}

// EnvelopeRow is one envelope across the months.
type EnvelopeRow struct {
	Envelope string // as written
	Account  string // the account (and those under it) it is for
	Cells    []EnvelopeCell
}

// EnvelopeTBA is a month's money not yet given to an envelope.
type EnvelopeTBA struct {
	Income       float64 // received in the month (income accounts)
	Assigned     float64 // given to envelopes in the month
	Value        float64 // everything received so far − everything assigned so far (− overspending reset)
	IncomeText   string
	AssignedText string
	ValueText    string
}

// EnvelopeReport is the envelopes month by month.
type EnvelopeReport struct {
	Commodity    string
	Columns      []Column
	Focus        int // the column of now's month (or the last)
	Rows         []EnvelopeRow
	Totals       []EnvelopeCell
	ToBeAssigned []EnvelopeTBA
	// Spending no envelope covers, a column each (Activity only).
	Unenveloped []EnvelopeCell
	Problems    []Problem `json:",omitempty"`
}

// envMonthKey reads a column heading as a month: 2026-01, 2026/01, 2026-1.
func envMonthKey(s string) (time.Time, bool) {
	s = strings.NewReplacer("/", "-", ".", "-").Replace(strings.TrimSpace(s))
	for _, layout := range []string{"2006-01", "2006-1"} {
		if d, err := time.Parse(layout, s); err == nil {
			return d, true
		}
	}
	return time.Time{}, false
}

// ParseEnvelopeTable reads an org table of envelopes: the first column the
// envelope (headed Envelope, Category or Account), then a column a month
// headed YYYY-MM. Amount cells are read as ParseInput reads them; an empty
// cell is nothing. Other columns (a Note, a Total) are left alone. line is
// the header row's line; a rule is a nil row.
func ParseEnvelopeTable(rows [][]string, file string, line int) ([]EnvelopeAssign, []Problem) {
	probs := []Problem{}
	if len(rows) < 2 || len(rows[0]) < 2 {
		return nil, append(probs, Problem{File: file, Line: line, Severity: "error", Msg: "an envelope table needs a header (Envelope, 2026-01, ...) and a row"})
	}
	nameC := 0
	for i, h := range rows[0] {
		switch strings.ToLower(strings.TrimSpace(h)) {
		case "envelope", "envelopes", "category", "account", "budget":
			nameC = i
		}
	}
	months := map[int]string{}
	for i, h := range rows[0] {
		if i == nameC {
			continue
		}
		if d, ok := envMonthKey(h); ok {
			months[i] = d.Format("2006-01")
		}
	}
	if len(months) == 0 {
		return nil, append(probs, Problem{File: file, Line: line, Severity: "error", Msg: "an envelope table's header names months: 2026-01, 2026-02, ..."})
	}
	cols := []int{}
	for i := range months {
		cols = append(cols, i)
	}
	sort.Ints(cols)
	out := []EnvelopeAssign{}
	for ri, r := range rows[1:] {
		ln := line + ri + 1
		if r == nil || nameC >= len(r) {
			continue
		}
		name := strings.TrimSpace(r[nameC])
		if name == "" || strings.EqualFold(name, "total") || strings.EqualFold(name, "to be assigned") {
			continue
		}
		for _, c := range cols {
			if c >= len(r) || strings.TrimSpace(r[c]) == "" {
				continue
			}
			a, err := ParseInput(r[c], "", nil)
			if err != nil {
				probs = append(probs, Problem{File: file, Line: ln, Severity: "error", Msg: fmt.Sprintf("%s %s: %v", name, months[c], err)})
				continue
			}
			out = append(out, EnvelopeAssign{Envelope: name, Month: months[c], Amount: a, File: file, Line: ln})
		}
	}
	return out, probs
}

// envResolve finds the account an envelope names: an account (or one above
// others) as written, any case; else the account whose name ends with it,
// when exactly one does.
func (j *Journal) envResolve(name string, known map[string]bool) (string, error) {
	l := strings.ToLower(strings.TrimSpace(name))
	exact, ends := []string{}, []string{}
	for a := range known {
		al := strings.ToLower(a)
		if al == l {
			exact = append(exact, a)
		} else if strings.HasSuffix(al, ":"+l) {
			ends = append(ends, a)
		}
	}
	sort.Strings(exact)
	sort.Strings(ends)
	switch {
	case len(exact) > 0:
		return exact[0], nil
	case len(ends) == 1:
		return ends[0], nil
	case len(ends) > 1:
		return name, fmt.Errorf("envelope %q could be %s", name, strings.Join(ends, " or "))
	}
	return name, fmt.Errorf("envelope %q is no account yet", name)
}

// Envelopes is each envelope month by month: what it was given, what was
// spent from it (postings to its account and those under it; a posting
// counts in the deepest envelope that covers it) and what is left, rolled
// over into the next month. To be assigned is the income received since the
// first month less everything assigned so far. The months run from the
// first assigned to now's (or o.Period's end, or the last assigned).
func (j *Journal) Envelopes(o ReportOptions, assigned []EnvelopeAssign, now time.Time, opts ...EnvelopeOptions) (*EnvelopeReport, error) {
	var opt EnvelopeOptions
	if len(opts) > 0 {
		opt = opts[0]
	}
	if now.IsZero() {
		now = o.Now
	}
	v := NewValuer(j, o.Value, o.Commodity)
	com := v.Commodity
	rep := &EnvelopeReport{Commodity: com}

	known := map[string]bool{}
	addKnown := func(a string) {
		for ; a != ""; a = parentOf(a) {
			known[a] = true
		}
	}
	for _, a := range j.Accounts {
		addKnown(a)
	}
	for _, t := range j.Transactions {
		for _, p := range t.Postings {
			addKnown(p.Account)
		}
	}

	// The envelopes in the order first written, and the months.
	var first, last time.Time
	acctOf := map[string]string{}
	order := []string{}
	for _, a := range assigned {
		m, ok := envMonthKey(a.Month)
		if !ok {
			rep.Problems = append(rep.Problems, Problem{File: a.File, Line: a.Line, Severity: "error", Msg: fmt.Sprintf("%q is not a month", a.Month)})
			continue
		}
		if first.IsZero() || m.Before(first) {
			first = m
		}
		if m.After(last) {
			last = m
		}
		if _, ok := acctOf[a.Envelope]; ok {
			continue
		}
		acct, err := j.envResolve(a.Envelope, known)
		if err != nil {
			rep.Problems = append(rep.Problems, Problem{File: a.File, Line: a.Line, Severity: "warning", Msg: err.Error()})
		}
		acctOf[a.Envelope] = acct
		order = append(order, a.Envelope)
	}
	if first.IsZero() {
		return rep, fmt.Errorf("no envelopes: a table headed | Envelope | 2026-01 | ... |")
	}
	nowM := day(now.Year(), now.Month(), 1)
	if !o.Period.End.IsZero() {
		e := o.Period.End.AddDate(0, 0, -1)
		nowM = day(e.Year(), e.Month(), 1)
	}
	if nowM.After(last) {
		last = nowM
	}
	cols := []Column{}
	for m := first; !m.After(last) && len(cols) < 1200; m = m.AddDate(0, 1, 0) {
		cols = append(cols, columnOf(m, "monthly"))
	}
	rep.Columns = cols
	rep.Focus = len(cols) - 1
	if i := colIndex(cols, day(now.Year(), now.Month(), now.Day())); i >= 0 {
		rep.Focus = i
	}

	n := len(cols)
	row := map[string]int{}
	asg := make([][]float64, len(order))
	act := make([][]float64, len(order))
	for i, e := range order {
		row[e] = i
		asg[i] = make([]float64, n)
		act[i] = make([]float64, n)
	}
	for _, a := range assigned {
		m, ok := envMonthKey(a.Month)
		if !ok {
			continue
		}
		ci := colIndex(cols, m)
		if ci < 0 || a.Amount.Q == nil {
			continue
		}
		x := f64(a.Amount.Q)
		if a.Amount.Commodity != "" && a.Amount.Commodity != com {
			q, _ := v.AmountValue(a.Amount, m)
			x = f64(q)
		}
		asg[row[a.Envelope]][ci] += x
	}

	// The deepest envelope covering an account.
	cover := func(acct string) int {
		best, depth := -1, -1
		for i, e := range order {
			a := acctOf[e]
			if acct == a || strings.HasPrefix(acct, a+":") {
				if d := strings.Count(a, ":"); d > depth {
					best, depth = i, d
				}
			}
		}
		return best
	}
	income := make([]float64, n)
	loose := make([]float64, n)
	for _, t := range j.Transactions {
		ci := colIndex(cols, t.Date)
		if ci < 0 {
			continue
		}
		for _, p := range t.Postings {
			if p.Amount.Q == nil || (o.Real && p.Virtual != "") {
				continue
			}
			x, _ := v.AmountValue(v.Posting(p), t.Date)
			val := f64(x)
			if j.TypeOf(p.Account) == TypeIncome {
				income[ci] -= val
				continue
			}
			if i := cover(p.Account); i >= 0 {
				act[i][ci] += val
			} else if j.TypeOf(p.Account) == TypeExpenses {
				loose[ci] += val
			}
		}
	}

	cell := func(as, ac, av float64) EnvelopeCell {
		c := EnvelopeCell{Assigned: round2(as), Activity: round2(ac), Available: round2(av)}
		c.AssignedText, c.ActivityText, c.AvailableText = j.money(com, c.Assigned), j.money(com, c.Activity), j.money(com, c.Available)
		c.Overspent = c.Available < 0
		return c
	}
	reset := make([]float64, n) // overspending taken back from to be assigned, by month
	totals := make([][3]float64, n)
	for i, e := range order {
		r := EnvelopeRow{Envelope: e, Account: acctOf[e]}
		carry := 0.0
		for ci := 0; ci < n; ci++ {
			av := carry + asg[i][ci] - act[i][ci]
			r.Cells = append(r.Cells, cell(asg[i][ci], act[i][ci], av))
			totals[ci][0] += asg[i][ci]
			totals[ci][1] += act[i][ci]
			totals[ci][2] += av
			carry = av
			if opt.ResetNegative && round2(av) < 0 {
				reset[ci] -= av
				carry = 0
			}
		}
		rep.Rows = append(rep.Rows, r)
	}
	inSum, asSum, resetSum := 0.0, 0.0, 0.0
	for ci := 0; ci < n; ci++ {
		rep.Totals = append(rep.Totals, cell(totals[ci][0], totals[ci][1], totals[ci][2]))
		inSum += income[ci]
		asSum += totals[ci][0]
		tba := EnvelopeTBA{Income: round2(income[ci]), Assigned: round2(totals[ci][0]), Value: round2(inSum - asSum - resetSum)}
		// Overspending reset this month comes out of the next month's.
		resetSum += reset[ci]
		tba.IncomeText, tba.AssignedText, tba.ValueText = j.money(com, tba.Income), j.money(com, tba.Assigned), j.money(com, tba.Value)
		rep.ToBeAssigned = append(rep.ToBeAssigned, tba)
		u := cell(0, loose[ci], 0)
		u.Overspent = false
		rep.Unenveloped = append(rep.Unenveloped, u)
	}
	return rep, nil
}

// EnvelopesOrg is the focus month's envelopes (assigned, activity,
// available, with to be assigned at the foot), then what each envelope had
// left at the end of every month.
func (j *Journal) EnvelopesOrg(r *EnvelopeReport) []string {
	if r == nil || len(r.Columns) == 0 {
		return []string{"No envelopes yet: add an org table headed | Envelope | 2026-01 | ... | with what each was given."}
	}
	f := r.Focus
	rows := [][]string{{"Envelope (" + r.Columns[f].Label + ")", "Assigned", "Activity", "Available", ""}, nil}
	for _, e := range r.Rows {
		c := e.Cells[f]
		flag := ""
		if c.Overspent {
			flag = "overspent"
		}
		rows = append(rows, []string{e.Envelope, blankZero(c.AssignedText), blankZero(c.ActivityText), c.AvailableText, flag})
	}
	rows = append(rows, nil)
	t := r.Totals[f]
	rows = append(rows, []string{bold("Total"), bold(t.AssignedText), bold(t.ActivityText), bold(t.AvailableText), ""})
	if u := r.Unenveloped[f]; u.Activity != 0 {
		rows = append(rows, []string{"No envelope", "", u.ActivityText, "", ""})
	}
	tba := r.ToBeAssigned[f]
	rows = append(rows, []string{bold("To be assigned"), "", "", bold(tba.ValueText), "income " + tba.IncomeText})
	out := OrgTable(rows)
	if len(r.Columns) > 1 {
		head := []string{"Available"}
		for _, c := range r.Columns {
			head = append(head, c.Label)
		}
		rows = [][]string{head, nil}
		for _, e := range r.Rows {
			x := []string{e.Envelope}
			for _, c := range e.Cells {
				x = append(x, c.AvailableText)
			}
			rows = append(rows, x)
		}
		rows = append(rows, nil)
		x := []string{bold("To be assigned")}
		for _, t := range r.ToBeAssigned {
			x = append(x, bold(t.ValueText))
		}
		rows = append(rows, x)
		out = append(append(out, ""), OrgTable(rows)...)
	}
	return out
}
