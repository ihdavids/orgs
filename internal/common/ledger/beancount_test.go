package ledger

import (
	"strings"
	"testing"
)

const beanSample = `option "title" "Home"
option "operating_currency" "CAD"
plugin "beancount.plugins.implicit_prices"

* Accounts
2026-01-01 open Assets:Bank:Chequing  CAD
2026-01-01 open Assets:Invest:TFSA    HOOL,CAD
2026-01-01 open Income:Salary
2026-01-01 open Income:Gains
2026-01-01 open Expenses:Food:Groceries
2026-01-01 open Expenses:Rent
2026-01-01 open Equity:Opening
  note: "opened when I started"

2026-01-01 commodity HOOL
  name: "Hooli"

2026-01-01 pad Assets:Bank:Chequing Equity:Opening
2026-01-02 balance Assets:Bank:Chequing  1000.00 CAD

pushtag #home
2026-01-05 * "Grocer" "weekly shop" #food ^receipt-12
  trip: "costco"
  Expenses:Food:Groceries   (40 + 5.50) CAD
    item: "bulk"
  Assets:Bank:Chequing
poptag #home

2026-01-10 txn "Paycheque"
  Assets:Bank:Chequing   2000.00 CAD
  Income:Salary

2026-01-12 * "Broker" "buy"
  Assets:Invest:TFSA     10 HOOL {100.00 CAD}
  Assets:Bank:Chequing  -1000.00 CAD

2026-02-12 * "Broker" "buy more"
  Assets:Invest:TFSA     10 HOOL {120.00 CAD, 2026-02-12}
  Assets:Bank:Chequing  -1200.00 CAD

2026-03-01 * "Broker" "sell"
  Assets:Invest:TFSA    -15 HOOL {} @ 150.00 CAD
  Assets:Bank:Chequing  2250.00 CAD
  Income:Gains

2026-03-01 price HOOL 150.00 CAD
2026-03-02 balance Assets:Bank:Chequing  3004.50 CAD
2026-03-02 balance Assets:Invest  5 HOOL
2026-03-03 event "location" "Vancouver"
2026-03-04 custom "budget" Expenses:Food:Groceries "monthly" 400.00 CAD
`

func TestBeancountReads(t *testing.T) {
	j := ParseText("home.beancount", beanSample, Options{Now: now})
	if len(j.Problems) > 0 {
		t.Fatalf("problems:\n%s", problemsOf(j))
	}
	if j.Dialect != "beancount" {
		t.Errorf("dialect %q", j.Dialect)
	}
	if j.Options["operating_currency"] != "CAD" || j.Options["title"] != "Home" {
		t.Errorf("options %v", j.Options)
	}
	// The pad, the grocer, pay, two buys, the sale.
	if len(j.Transactions) != 6 {
		t.Fatalf("%d transactions", len(j.Transactions))
	}
	var grocer, sale, pad *Transaction
	for _, tx := range j.Transactions {
		switch {
		case tx.Synthetic:
			pad = tx
		case tx.Narration == "weekly shop":
			grocer = tx
		case tx.Narration == "sell":
			sale = tx
		}
	}
	if pad == nil || pad.Postings[0].Amount.Q.FloatString(2) != "1000.00" {
		t.Errorf("pad: %+v", pad)
	}
	if grocer.Payee != "Grocer" || grocer.RawPayee != "Grocer" || grocer.Description() != "Grocer | weekly shop" {
		t.Errorf("grocer payee %q narration %q", grocer.Payee, grocer.Narration)
	}
	if _, ok := grocer.Tags["food"]; !ok {
		t.Errorf("no #food: %v", grocer.Tags)
	}
	if _, ok := grocer.Tags["home"]; !ok {
		t.Errorf("no pushed #home: %v", grocer.Tags)
	}
	if grocer.Tags["trip"] != "costco" || grocer.Postings[0].Tags["item"] != "bulk" {
		t.Errorf("metadata: %v / %v", grocer.Tags, grocer.Postings[0].Tags)
	}
	if len(grocer.Links) != 1 || grocer.Links[0] != "receipt-12" {
		t.Errorf("links %v", grocer.Links)
	}
	if got := grocer.Postings[0].Amount.Q.FloatString(2); got != "45.50" {
		t.Errorf("expression: %s", got)
	}
	// FIFO: 10 at 100 and 5 at 120 = 1600 of cost; sold for 2250 = 650 gain.
	if got := sale.Postings[2].Amount.Q.FloatString(2); got != "-650.00" {
		t.Errorf("gain %s", got)
	}
	kinds := []string{}
	for _, d := range j.Directives {
		kinds = append(kinds, d.Kind)
	}
	if strings.Join(kinds, ",") != "open,open,open,open,open,open,open,commodity,event,custom" {
		t.Errorf("directives %v", kinds)
	}
	if j.Directives[6].Meta["note"] != "opened when I started" {
		t.Errorf("open meta %v", j.Directives[6].Meta)
	}
	rows, _, err := j.Balance(Filter{Accounts: []string{"Assets:Bank"}})
	if err != nil || len(rows) == 0 {
		t.Fatal(err)
	}
}

func TestBeancountProblems(t *testing.T) {
	cases := []struct{ name, text, want string }{
		{"not opened", "2026-01-01 * \"x\"\n  Assets:A  1 CAD\n  Assets:B\n",
			"t.beancount:2: error: Assets:A is not opened (add: 2026-01-01 open Assets:A)\nt.beancount:3: error: Assets:B is not opened (add: 2026-01-01 open Assets:B)"},
		{"balance", "2026-01-01 open Assets:A\n2026-01-01 open Equity:E\n2026-01-02 * \"x\"\n  Assets:A  1.00 CAD\n  Equity:E\n2026-01-03 balance Assets:A 2.00 CAD\n",
			"t.beancount:6: error: balance failed: Assets:A is 1.00 CAD on 2026-01-03, not 2.00 CAD (off by 1.00 CAD)"},
		{"balance is at the start of the day", "2026-01-01 open Assets:A\n2026-01-01 open Equity:E\n2026-01-02 balance Assets:A 0 CAD\n2026-01-02 * \"x\"\n  Assets:A  1 CAD\n  Equity:E\n",
			""},
		{"currency", "2026-01-01 open Assets:A USD\n2026-01-01 open Equity:E\n2026-01-02 * \"x\"\n  Assets:A  1 CAD\n  Equity:E\n",
			"t.beancount:4: error: Assets:A holds only USD, not CAD"},
		{"closed", "2026-01-01 open Assets:A\n2026-01-01 open Equity:E\n2026-01-02 close Assets:A\n2026-01-03 * \"x\"\n  Assets:A  1 CAD\n  Equity:E\n",
			"t.beancount:5: error: Assets:A is used after it was closed on 2026-01-02"},
		{"unbalanced", "2026-01-01 open Assets:A\n2026-01-01 open Equity:E\n2026-01-03 * \"x\"\n  Assets:A  1.00 CAD\n  Equity:E  -2.00 CAD\n",
			"t.beancount:3: error: the transaction does not balance: off by -1.00 CAD"},
		{"unused pad", "2026-01-01 open Assets:A\n2026-01-01 open Equity:E\n2026-01-02 pad Assets:A Equity:E\n",
			"t.beancount:3: warning: pad Assets:A is not used: no balance of Assets:A comes after it"},
		{"auto accounts", "plugin \"beancount.plugins.auto_accounts\"\n2026-01-01 * \"x\"\n  Assets:A  1 CAD\n  Assets:B\n", ""},
	}
	for _, c := range cases {
		j := ParseText("t.beancount", c.text, Options{Now: now})
		if got := problemsOf(j); got != c.want {
			t.Errorf("%s:\n got %s\nwant %s", c.name, got, c.want)
		}
	}
}

// A beancount block and a ledger block in one org file read as one journal.
func TestMixedDialects(t *testing.T) {
	j := Parse([]Chunk{
		{File: "m.org", Line: 2, Text: "2026-01-01 open Assets:A\n2026-01-01 open Equity:E\n2026-01-02 * \"x\"\n  Assets:A  5.00 CAD\n  Equity:E\n", Dialect: "beancount"},
		{File: "m.org", Line: 20, Text: "2026/01/03 y\n  Assets:A  5.00 CAD\n  Equity:E\n", Dialect: "ledger"},
	}, Options{Now: now})
	if len(j.Problems) > 0 {
		t.Fatal(problemsOf(j))
	}
	rows, _, _ := j.Balance(Filter{Accounts: []string{"^Assets:A$"}})
	if len(rows) != 2 || rows[1].Total[0].Quantity != "10" {
		t.Errorf("rows %+v", rows)
	}
}

func TestPeriodicKept(t *testing.T) {
	j := ParseText("b.ledger", "~ monthly\n  Expenses:Food  $400\n  Assets:Bank\n\n2026/01/01 x\n  A  $1\n  B\n", Options{Now: now})
	if len(j.Problems) > 0 {
		t.Fatal(problemsOf(j))
	}
	if len(j.Directives) != 1 || j.Directives[0].Kind != "periodic" || j.Directives[0].Args[0] != "monthly" || len(j.Directives[0].Postings) != 2 {
		t.Errorf("%+v", j.Directives)
	}
}
