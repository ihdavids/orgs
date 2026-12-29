package ledger

import (
	"math/big"
	"strings"
	"testing"
	"time"
)

const envJournal = `
2026/01/02 * Employer
    Assets:Bank   $3000
    Income:Salary

2026/01/10 * Safeway
    Expenses:Food:Groceries   $350
    Assets:Bank

2026/01/15 * Landlord
    Expenses:Rent   $1500
    Assets:Bank

2026/02/02 * Employer
    Assets:Bank   $3000
    Income:Salary

2026/02/10 * Safeway
    Expenses:Food:Groceries   $500
    Assets:Bank

2026/02/15 * Landlord
    Expenses:Rent   $1500
    Assets:Bank

2026/02/20 * Cinema
    Expenses:Fun   $20
    Assets:Bank

2026/03/05 * Safeway
    Expenses:Food:Groceries   $300
    Assets:Bank
`

var envTable = [][]string{
	{"Envelope", "2026-01", "2026-02", "2026-03", "Note"},
	nil,
	{"Food", "$400", "400", "$400", "groceries"},
	{"Expenses:Rent", "$1500", "$1500", "$1500", ""},
	{"Car", "", "", "$100", ""},
}

func TestParseEnvelopeTable(t *testing.T) {
	as, probs := ParseEnvelopeTable(envTable, "b.org", 10)
	if len(probs) != 0 || len(as) != 7 {
		t.Fatalf("%v %s", probs, dump(t, as))
	}
	if as[0].Envelope != "Food" || as[0].Month != "2026-01" || f64(as[0].Amount.Q) != 400 || as[0].Line != 12 {
		t.Errorf("%s", dump(t, as[0]))
	}
	_, probs = ParseEnvelopeTable([][]string{{"Envelope", "2026-01"}, {"Food", "lots"}}, "b.org", 1)
	if len(probs) != 1 || probs[0].Line != 2 {
		t.Errorf("%v", probs)
	}
	if _, probs = ParseEnvelopeTable([][]string{{"Envelope", "Amount"}, {"Food", "$1"}}, "b.org", 1); len(probs) != 1 {
		t.Errorf("no months: %v", probs)
	}
}

func TestEnvelopes(t *testing.T) {
	j := ParseText("e.ledger", envJournal, Options{})
	as, _ := ParseEnvelopeTable(envTable, "b.org", 1)
	now := time.Date(2026, 3, 20, 0, 0, 0, 0, time.UTC)
	cases := []struct {
		name  string
		reset bool
		food  []float64 // available each month
		tba   []float64
	}{
		{"rolls negative over", false, []float64{50, -50, 50}, []float64{1100, 2200, 200}},
		{"resets overspending", true, []float64{50, -50, 100}, []float64{1100, 2200, 150}},
	}
	for _, c := range cases {
		r, err := j.Envelopes(ReportOptions{}, as, now, EnvelopeOptions{ResetNegative: c.reset})
		if err != nil {
			t.Fatal(err)
		}
		if len(r.Columns) != 3 || r.Focus != 2 || len(r.Rows) != 3 {
			t.Fatalf("%s: %s", c.name, dump(t, r))
		}
		food := r.Rows[0]
		if food.Account != "Expenses:Food" {
			t.Errorf("%s: short name resolved to %q", c.name, food.Account)
		}
		for m, want := range c.food {
			if got := food.Cells[m].Available; got != want {
				t.Errorf("%s: food month %d available %v want %v", c.name, m, got, want)
			}
		}
		if !food.Cells[1].Overspent || food.Cells[1].Activity != 500 {
			t.Errorf("%s: %s", c.name, dump(t, food.Cells[1]))
		}
		for m, want := range c.tba {
			if got := r.ToBeAssigned[m].Value; got != want {
				t.Errorf("%s: to be assigned month %d %v want %v", c.name, m, got, want)
			}
		}
		if r.Unenveloped[1].Activity != 20 {
			t.Errorf("%s: unenveloped %s", c.name, dump(t, r.Unenveloped))
		}
		// Car is no account yet: a warning, still a row.
		if len(r.Problems) != 1 || !strings.Contains(r.Problems[0].Msg, "Car") || r.Rows[2].Cells[2].Available != 100 {
			t.Errorf("%s: %v", c.name, r.Problems)
		}
	}
	r, _ := j.Envelopes(ReportOptions{}, as, now)
	org := strings.Join(j.EnvelopesOrg(r), "\n")
	for _, want := range []string{"Envelope (Mar 2026)", "*To be assigned*", "Jan 2026", "$-50"} {
		if !strings.Contains(org, want) {
			t.Errorf("org lacks %q:\n%s", want, org)
		}
	}
}

func TestEnvelopeAmbiguousName(t *testing.T) {
	j := ParseText("e.ledger", `
2026/01/02 * A
    Expenses:Home:Fees   $10
    Assets:Bank

2026/01/03 * B
    Expenses:Bank:Fees   $5
    Assets:Bank
`, Options{})
	as := []EnvelopeAssign{{Envelope: "Fees", Month: "2026-01", Amount: Amount{"$", big.NewRat(20, 1)}}}
	r, err := j.Envelopes(ReportOptions{}, as, time.Date(2026, 1, 20, 0, 0, 0, 0, time.UTC))
	if err != nil || len(r.Problems) != 1 || !strings.Contains(r.Problems[0].Msg, "could be") {
		t.Errorf("%v %s", err, dump(t, r.Problems))
	}
}
