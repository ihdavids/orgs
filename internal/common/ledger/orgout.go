package ledger

import (
	"fmt"
	"math/big"
	"regexp"
	"strings"
	"unicode/utf8"
)

// Every report written as org: tables a dynamic block fills in, and whole
// documents a person keeps (a month's review, a year's accounts) and exports
// with the org exporters. Text, so it diffs and lives in git.

// indent is a nested account's leading space in a table cell: org trims
// ASCII spaces from a cell when it aligns, but not these.
const orgIndent = "\u2002\u2002"

var numericCell = regexp.MustCompile(`^[-+(]?[^\d\s]{0,4}\s?-?[\d,.]+\s?[^\d\s]{0,6}%?\)?$`)

// OrgTable writes rows as an aligned org table; a nil row is a rule. Columns
// that are mostly numbers are right aligned, as org aligns them.
func OrgTable(rows [][]string) []string {
	cols := 0
	for _, r := range rows {
		if len(r) > cols {
			cols = len(r)
		}
	}
	width := make([]int, cols)
	nums := make([]int, cols)
	cells := make([]int, cols)
	for ri, r := range rows {
		for i, c := range r {
			c = cellText(c)
			if w := utf8.RuneCountInString(c); w > width[i] {
				width[i] = w
			}
			if ri > 0 && c != "" {
				cells[i]++
				if numericCell.MatchString(c) {
					nums[i]++
				}
			}
		}
	}
	right := make([]bool, cols)
	for i := range right {
		right[i] = cells[i] > 0 && nums[i]*2 >= cells[i]
	}
	out := []string{}
	for _, r := range rows {
		if r == nil {
			parts := []string{}
			for _, w := range width {
				parts = append(parts, strings.Repeat("-", w+2))
			}
			out = append(out, "|"+strings.Join(parts, "+")+"|")
			continue
		}
		var b strings.Builder
		b.WriteString("|")
		for i := 0; i < cols; i++ {
			c := ""
			if i < len(r) {
				c = cellText(r[i])
			}
			pad := strings.Repeat(" ", width[i]-utf8.RuneCountInString(c))
			if right[i] {
				b.WriteString(" " + pad + c + " |")
			} else {
				b.WriteString(" " + c + pad + " |")
			}
		}
		out = append(out, b.String())
	}
	return out
}

func cellText(s string) string { return strings.ReplaceAll(strings.ReplaceAll(s, "|", "¦"), "\n", " ") }

// blankZero leaves a cell of nothing empty: 0, $0.00, 0.00 EUR.
func blankZero(s string) string {
	digits := false
	for _, r := range s {
		switch {
		case r >= '1' && r <= '9':
			return s
		case r == '0':
			digits = true
		}
	}
	if digits {
		return ""
	}
	return s
}

func bold(s string) string {
	if s == "" {
		return s
	}
	return "*" + s + "*"
}

// OrgLines is the statement as an org table: an account column, a column
// a period, and a total (and average) column; each section a block with its
// total in bold, and the bottom line last.
func (st *Statement) OrgLines() []string {
	multi := len(st.Columns) > 1
	head := []string{"Account"}
	if multi {
		for _, c := range st.Columns {
			head = append(head, c.Label)
		}
	}
	head = append(head, "Total")
	if multi && !st.Cumulative {
		head = append(head, "Average")
	}
	if st.Cumulative && multi {
		head = head[:len(head)-1]
	}
	rows := [][]string{head, nil}
	line := func(name string, cells []Cell, total Cell, avg *Cell, strong bool) []string {
		r := []string{name}
		if multi {
			for _, c := range cells {
				r = append(r, blankZero(c.Text))
			}
		}
		if !(st.Cumulative && multi) {
			r = append(r, total.Text)
		}
		if multi && !st.Cumulative {
			if avg != nil {
				r = append(r, avg.Text)
			} else {
				r = append(r, "")
			}
		}
		if strong {
			for i := range r {
				r[i] = bold(r[i])
			}
		}
		return r
	}
	for si, sec := range st.Sections {
		if si > 0 {
			rows = append(rows, nil)
		}
		for _, row := range sec.Rows {
			if row.Depth == 0 && len(sec.Rows) > 0 && row.Account == sec.Type {
				continue // the section's total says it
			}
			name := strings.Repeat(orgIndent, max(0, row.Depth-1)) + row.Name
			if row.Depth == 0 {
				name = row.Account
			}
			rows = append(rows, line(name, row.Cells, row.Total, row.Average, false))
		}
		rows = append(rows, line(sec.Title, sec.Totals, sec.Total, nil, true))
	}
	if st.Net != nil {
		rows = append(rows, nil, line(st.NetTitle, st.Net.Cells, st.Net.Total, st.Net.Average, true))
	}
	return OrgTable(rows)
}

func (j *Journal) money(com string, x float64) string { return j.Pretty().Money(com, x) }

func pct(x float64) string {
	if x == 0 {
		return ""
	}
	return fmt.Sprintf("%.1f%%", x)
}

// HoldingsOrg is the holdings as a table, largest first, with a total.
func (j *Journal) HoldingsOrg(h *HoldingsReport) []string {
	com := h.Commodity
	rows := [][]string{{"Account", "Units", "Avg cost", "Price", "Cost", "Value", "Gain", "Gain %", "Realised", "XIRR", "Weight"}, nil}
	for _, x := range h.Holdings {
		price, avg := "", ""
		if !x.Cash {
			price = j.money(com, x.Price)
			avg = j.money(com, x.AvgCost)
		}
		gain, gp, xi := "", "", ""
		if !x.Cash && x.Priced {
			gain, gp, xi = j.money(com, x.Gain), pct(x.GainPct), pct(x.XIRR)
		}
		real := ""
		if x.Realized != 0 {
			real = j.money(com, x.Realized)
		}
		rows = append(rows, []string{x.Account, x.Units, avg, price, j.money(com, x.Cost), j.money(com, x.Value), gain, gp, real, xi, pct(x.Weight)})
	}
	t := h.Total
	rows = append(rows, nil, []string{bold("Total"), "", "", "", bold(j.money(com, t.Cost)), bold(j.money(com, t.Value)),
		bold(j.money(com, t.Gain)), bold(pct(t.GainPct)), bold(j.money(com, t.Realized)), bold(pct(t.XIRR)), ""})
	return OrgTable(rows)
}

// AllocationOrg is what the holdings come to by commodity, with a bar.
func (j *Journal) AllocationOrg(h *HoldingsReport) []string {
	rows := [][]string{{"Commodity", "Units", "Value", "Weight", ""}, nil}
	for _, x := range h.ByCommodity {
		rows = append(rows, []string{x.Commodity, x.Units, j.money(h.Commodity, x.Value), pct(x.Weight), Bar(x.Weight, 100, 20)})
	}
	return OrgTable(rows)
}

// Bar is a bar of block characters, width wide at full.
func Bar(x, full float64, width int) string {
	if full <= 0 || x <= 0 {
		return ""
	}
	eighths := int(x / full * float64(width) * 8)
	if eighths > width*8 {
		eighths = width * 8
	}
	s := strings.Repeat("█", eighths/8)
	if r := eighths % 8; r > 0 {
		s += string([]rune("▏▎▍▌▋▊▉")[r-1])
	}
	return s
}

// NetWorthOrg is the net worth table, a row a point, ready for #+PLOT.
func (j *Journal) NetWorthOrg(nw *NetWorthReport) []string {
	com := nw.Commodity
	rows := [][]string{{"Date", "Assets", "Liabilities", "Net worth", "Invested", "Gain", "Income", "Expenses", "Savings rate"}, nil}
	for _, p := range nw.Points {
		rows = append(rows, []string{p.Date, j.money(com, p.Assets), j.money(com, p.Liabilities), j.money(com, p.NetWorth),
			j.money(com, p.Invested), j.money(com, p.Gain), j.money(com, p.Income), j.money(com, p.Expenses), pct(p.SavingsRate)})
	}
	return OrgTable(rows)
}

// BudgetOrg is budget against actual: for one column, a row an account with
// a progress bar; for several, actual/budget in each.
func (j *Journal) BudgetOrg(b *BudgetReport) []string {
	com := b.Commodity
	if len(b.Columns) == 1 {
		rows := [][]string{{"Account", "Budget", "Actual", "Left", "Used", ""}, nil}
		add := func(r BudgetRow, name string, strong bool) {
			c := r.Total
			row := []string{name, c.BudgetText, c.ActualText, c.RemainingText, pct(c.Pct), Bar(c.Pct, 100, 15)}
			if c.Budget == 0 {
				row[1], row[3], row[4], row[5] = "", "", "", ""
			}
			if c.Pct > 100 {
				row[5] += " over"
			}
			if strong {
				for i := range row[:5] {
					row[i] = bold(row[i])
				}
			}
			rows = append(rows, row)
		}
		for _, r := range b.Rows {
			if r.Depth == 0 {
				continue
			}
			add(r, strings.Repeat(orgIndent, r.Depth-1)+r.Name, false)
		}
		rows = append(rows, nil)
		if b.Income.Total.Budget != 0 || b.Income.Total.Actual != 0 {
			add(b.Income, "Income", true)
		}
		add(b.Expenses, "Expenses", true)
		if b.Unbudgeted.Total.Actual != 0 {
			add(b.Unbudgeted, "Unbudgeted", false)
		}
		return OrgTable(rows)
	}
	head := []string{"Account"}
	for _, c := range b.Columns {
		head = append(head, c.Label)
	}
	head = append(head, "Total")
	rows := [][]string{head, nil}
	add := func(r BudgetRow, name string, strong bool) {
		row := []string{name}
		for _, c := range append(append([]BudgetCell{}, r.Cells...), r.Total) {
			s := c.ActualText
			if c.Actual == 0 && c.Budget == 0 {
				s = ""
			}
			if c.Budget != 0 {
				s = fmt.Sprintf("%s / %s", c.ActualText, j.money(com, c.Budget))
			}
			row = append(row, s)
		}
		if strong {
			for i := range row {
				row[i] = bold(row[i])
			}
		}
		rows = append(rows, row)
	}
	for _, r := range b.Rows {
		if r.Depth == 0 {
			continue
		}
		add(r, strings.Repeat(orgIndent, r.Depth-1)+r.Name, false)
	}
	rows = append(rows, nil)
	add(b.Expenses, "Expenses", true)
	if b.Unbudgeted.Total.Actual != 0 {
		add(b.Unbudgeted, "Unbudgeted", false)
	}
	return OrgTable(rows)
}

// RecurringOrg is the recurring payments, next due first.
func (j *Journal) RecurringOrg(rs []Recurring, com string) []string {
	rows := [][]string{{"Payee", "Account", "Every", "Amount", "A month", "Last", "Next", "Status"}, nil}
	total := 0.0
	for _, r := range rs {
		if r.Status == "stopped" {
			continue
		}
		every := r.Interval
		if r.Income {
			every += " (in)"
		} else {
			total += r.Monthly
		}
		rows = append(rows, []string{r.Payee, r.Account, every, r.Text, j.money(com, r.Monthly), r.Last, r.Next, r.Status})
	}
	rows = append(rows, nil, []string{bold("Out a month"), "", "", "", bold(j.money(com, total)), "", "", ""})
	return OrgTable(rows)
}

// GoalsOrg is each goal's progress.
func (j *Journal) GoalsOrg(gs []Goal) []string {
	rows := [][]string{{"Goal", "Target", "Saved", "Left", "Done", "", "By", "Needs a month", "Pace a month", "ETA"}, nil}
	for _, g := range gs {
		need := ""
		if g.PerMonth != 0 {
			need = j.money(g.Commodity, g.PerMonth)
		}
		rows = append(rows, []string{g.Name, j.money(g.Commodity, g.Target), j.money(g.Commodity, g.Current), j.money(g.Commodity, g.Left),
			pct(g.Pct), Bar(g.Pct, 100, 15), g.By, need, j.money(g.Commodity, g.Pace), g.ETA})
	}
	return OrgTable(rows)
}

// FlowOrg is where the money went, as shares of what came in.
func (j *Journal) FlowOrg(f *FlowReport) []string {
	rows := [][]string{{"", "Account", "Amount", "Of income", ""}, nil}
	for _, n := range f.Nodes {
		if n.Kind != "income" {
			continue
		}
		rows = append(rows, []string{"In", n.Name, j.money(f.Commodity, n.Value), pct(share(n.Value, f.Income)), Bar(n.Value, f.Income, 20)})
	}
	rows = append(rows, nil)
	for _, n := range f.Nodes {
		if n.Kind != "expense" && n.Kind != "savings" && n.Kind != "deficit" {
			continue
		}
		dir := "Out"
		if n.Kind == "savings" {
			dir = "Kept"
		}
		if n.Kind == "deficit" {
			dir = "Drawn"
		}
		rows = append(rows, []string{dir, n.Name, j.money(f.Commodity, n.Value), pct(share(n.Value, f.Income)), Bar(n.Value, f.Income, 20)})
	}
	return OrgTable(rows)
}

func share(x, of float64) float64 {
	if of == 0 {
		return 0
	}
	return round2(x / of * 100)
}

// PayeesOrg is the top payees.
func (j *Journal) PayeesOrg(ps []PayeeTotal, com string) []string {
	top := 0.0
	if len(ps) > 0 {
		top = ps[0].Value
	}
	rows := [][]string{{"Payee", "Spent", "Times", "Mostly", "Last", ""}, nil}
	for _, p := range ps {
		rows = append(rows, []string{p.Payee, j.money(com, p.Value), fmt.Sprint(p.Count), p.Account, p.Last, Bar(p.Value, top, 15)})
	}
	return OrgTable(rows)
}

// CommoditiesOrg is each priced commodity's latest price and change.
func (j *Journal) CommoditiesOrg(cs []CommodityInfo) []string {
	rows := [][]string{{"Commodity", "Price", "On", "Change", "Since first", "Held"}, nil}
	for _, c := range cs {
		rows = append(rows, []string{c.Commodity, j.money(c.Quote, c.Latest), c.Date, signedPct(c.Change), signedPct(c.ChangeAll), c.Held})
	}
	return OrgTable(rows)
}

func signedPct(x float64) string {
	if x == 0 {
		return ""
	}
	return fmt.Sprintf("%+.1f%%", x)
}

// StatsOrg is the journal's statistics as a two column table.
func StatsOrg(s Stats) []string {
	rows := [][]string{{"", ""}, nil}
	add := func(k string, v interface{}) { rows = append(rows, []string{k, fmt.Sprint(v)}) }
	add("Dialect", s.Dialect)
	add("Files", len(s.Files))
	add("First", s.First)
	add("Last", s.Last)
	add("Days", s.Days)
	add("Transactions", s.Transactions)
	add("A day", s.PerDay)
	add("In the last 30 days", s.Last30)
	add("Postings", s.Postings)
	add("Accounts", s.Accounts)
	add("Payees", s.Payees)
	add("Commodities", strings.Join(s.Commodities, " "))
	add("Prices", s.Prices)
	add("Uncleared postings", s.Uncleared)
	add("Pending postings", s.Pending)
	add("Errors", s.Errors)
	add("Warnings", s.Warnings)
	rows = rows[2:]
	return OrgTable(rows)
}

// EventsOrg is the events, notes and documents, newest first.
func EventsOrg(es []Event) []string {
	rows := [][]string{{"Date", "Kind", "Type", "Account", "Text"}, nil}
	for _, e := range es {
		rows = append(rows, []string{e.Date, e.Kind, e.Type, e.Account, e.Text})
	}
	return OrgTable(rows)
}

// BudgetTableOrg writes budget items as the table a budget file keeps.
func (j *Journal) BudgetTableOrg(items []BudgetItem) []string {
	rows := [][]string{{"Account", "Monthly", "Notes"}, nil}
	total := new(big.Rat)
	com := ""
	for _, it := range items {
		rows = append(rows, []string{it.Account, j.Styles.Money(it.Amount.Commodity, f64(it.Amount.Q)), ""})
		total.Add(total, it.Amount.Q)
		com = it.Amount.Commodity
	}
	rows = append(rows, nil, []string{"Total", j.Styles.Money(com, f64(total)), ""})
	return OrgTable(rows)
}
