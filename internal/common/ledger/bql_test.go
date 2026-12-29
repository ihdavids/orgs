package ledger

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

var bqlNow = time.Date(2026, 3, 31, 12, 0, 0, 0, time.UTC)

const bqlBean = `option "operating_currency" "CAD"
2026-01-01 open Assets:Bank CAD
2026-01-01 open Assets:Invest
2026-01-01 open Assets:Cash USD
2026-01-01 open Expenses:Food
2026-01-01 open Expenses:Rent
2026-01-01 open Income:Salary
2026-01-01 open Equity:Opening
2026-03-01 close Assets:Cash
2026-01-01 query "food" "SELECT sum(position) AS spent WHERE account ~ 'food'"

2026-01-02 * "Opening"
  Assets:Bank   1000.00 CAD
  Equity:Opening

2026-01-05 * "Grocer" "weekly" #food ^r1
  trip: "costco"
  Expenses:Food   45.50 CAD
    item: "bulk"
  Assets:Bank

2026-01-10 * "Employer" "pay"
  Assets:Bank   2000.00 CAD
  Income:Salary

2026-01-15 * "Broker" "buy"
  Assets:Invest  10 HOOL {100.00 CAD, "first"}
  Assets:Bank   -1000.00 CAD

2026-02-01 ! "Landlord" "rent"
  Expenses:Rent  800.00 CAD
  Assets:Bank

2026-02-05 * "Grocer" "weekly" #food
  Expenses:Food  30.00 CAD
  Assets:Bank

2026-02-10 * "Exchange" "travel money"
  Assets:Cash   100.00 USD @ 1.35 CAD
  Assets:Bank   -135.00 CAD

2026-02-20 price HOOL 120.00 CAD
`

func bqlJ(t *testing.T) *Journal {
	t.Helper()
	j := ParseText("main.beancount", bqlBean, Options{Now: bqlNow})
	if j.Errors() > 0 {
		t.Fatalf("problems: %v", j.Problems)
	}
	return j
}

// The same books in ledger's syntax (hledger's payee | note).
const bqlLedger = `account Assets:Bank
account Assets:Invest

2026-01-02 * Opening
    Assets:Bank      1000.00 CAD
    Equity:Opening

2026-01-05 * Grocer | weekly  ; :food:
    ; trip: costco
    Expenses:Food      45.50 CAD
    ; item: bulk
    Assets:Bank

2026-01-10 * Employer | pay
    Assets:Bank      2000.00 CAD
    Income:Salary

2026-01-15 * Broker | buy
    Assets:Invest    10 HOOL {100.00 CAD}
    Assets:Bank     -1000.00 CAD

2026-02-01 ! Landlord | rent
    Expenses:Rent     800.00 CAD
    Assets:Bank

2026-02-05 * Grocer | weekly  ; :food:
    Expenses:Food      30.00 CAD
    Assets:Bank

2026-02-10 * Exchange | travel money
    Assets:Cash       100.00 USD @ 1.35 CAD
    Assets:Bank      -135.00 CAD

P 2026-02-20 HOOL 120.00 CAD
`

func bqlRun(t *testing.T, j *Journal, q string) *QueryResult {
	t.Helper()
	r, err := j.Query(q, bqlNow)
	if err != nil {
		t.Fatalf("%s: %v", q, err)
	}
	return r
}

// bqlCells is a result's cells as text, the header first.
func bqlCells(t *testing.T, j *Journal, q string) [][]string {
	t.Helper()
	r := bqlRun(t, j, q)
	out := [][]string{}
	h := []string{}
	for _, c := range r.Columns {
		h = append(h, c.Name)
	}
	out = append(out, h)
	for _, row := range r.Rows {
		cs := []string{}
		for _, v := range row {
			cs = append(cs, v.Text)
		}
		out = append(out, cs)
	}
	return out
}

func bqlFlat(cells [][]string) string {
	rows := []string{}
	for _, r := range cells {
		rows = append(rows, strings.Join(r, " | "))
	}
	return strings.Join(rows, "\n")
}

func bqlWant(t *testing.T, j *Journal, q, want string) {
	t.Helper()
	if got := bqlFlat(bqlCells(t, j, q)); got != want {
		t.Errorf("%s:\n got: %q\nwant: %q", q, got, want)
	}
}

func TestBQLErrors(t *testing.T) {
	j := bqlJ(t)
	for _, c := range []struct{ q, want string }{
		{"SELECT acount", "unknown column 'acount' at 1:8 (did you mean account?)"},
		{"SELECT amout", "unknown column 'amout' at 1:8 (did you mean position?)"},
		{"SELECT category", "unknown column 'category' at 1:8 (did you mean account?)"},
		{"SELECT date,\n  sum(", "expected an expression, found the end of the query at 2:7"},
		{"SELECT 'abc", "a string with no closing ' at 1:8"},
		{"SELEC date", "a query starts with SELECT, BALANCES, JOURNAL, PRINT or RUN, found SELEC at 1:1"},
		{"SELECT date WHERE", "expected an expression, found the end of the query at 1:18"},
		{"SELECT date FROM account ~ 'Bank'", "account is a posting's column: FROM picks transactions, WHERE picks postings at 1:18"},
		{"SELECT date WHERE sum(number) > 0", "an aggregate (sum) cannot go in WHERE or GROUP BY: HAVING filters groups at 1:19"},
		{"SELECT sum(narration)", "sum adds numbers and amounts, not string at 1:8"},
		{"SELECT account, date, sum(number) GROUP BY account", "date is neither in GROUP BY nor inside an aggregate at 1:17"},
		{"SELECT sumx(number)", "unknown function 'sumx' at 1:8 (did you mean sum?)"},
		{"SELECT root(account)", "root takes 2 arguments, not 1 at 1:8"},
		{"SELECT date + 'x'", "cannot work out date + string at 1:13"},
		{"SELECT date WHERE account ~ '('", "\"(\" is not a regular expression: error parsing regexp: missing closing ): `(?i)(` at 1:29"},
		{"SELECT date ORDER BY 3", "there is no column 3 (there are 1) at 1:22"},
		{"SELECT date LIMIT x", "LIMIT takes a whole number at 1:19"},
		{"SELECT date FROM OPEN ON tomorrow", "expected a date (2026-01-01), found tomorrow at 1:26"},
		{"SELECT date, account PIVOT BY date", "PIVOT BY takes two different columns: the rows' and the columns' at 1:31"},
		{"SELECT date @", "unexpected '@' at 1:13"},
		{"SELECT date, number < 'x'", "cannot compare number with string at 1:21"},
		{"SELECT sum", "sum is an aggregate: write sum(…) at 1:8"},
		{"RUN 'fod'", "no saved query named \"fod\" at 1:1 (did you mean food?)"},
		{"SELECT 1 FROM date = 2026-02-30", "2026-02-30 is not a date at 1:22"},
	} {
		_, err := j.Query(c.q, bqlNow)
		if err == nil {
			t.Errorf("%q: no error", c.q)
			continue
		}
		if _, ok := err.(*QueryError); !ok {
			t.Errorf("%q: %T, not a *QueryError", c.q, err)
		}
		if err.Error() != c.want {
			t.Errorf("%q:\n got: %s\nwant: %s", c.q, err, c.want)
		}
	}
}

func TestBQLColumns(t *testing.T) {
	j := bqlJ(t)
	q := "SELECT date, year, month, day, flag, payee, narration, description, tags, links, account, other_accounts, " +
		"number, currency, cost_number, cost_currency, cost_date, cost_label, position, price, weight, balance, " +
		"filename, lineno, location, type, meta('item'), entry_meta('trip'), any_meta('trip'), any_meta('item'), accounts " +
		"WHERE account ~ 'food|invest|cash'"
	cells := bqlCells(t, j, q)
	want := [][]string{
		{"2026-01-05", "2026", "1", "5", "*", "Grocer", "weekly", "Grocer | weekly", "food", "r1", "Expenses:Food", "Assets:Bank",
			"45.50", "CAD", "", "", "", "", "45.50 CAD", "", "45.50 CAD", "45.50 CAD",
			"main.beancount", "16", "main.beancount:18", "transaction", "bulk", "costco", "costco", "bulk", "Expenses:Food,Assets:Bank"},
		{"2026-01-15", "2026", "1", "15", "*", "Broker", "buy", "Broker | buy", "", "", "Assets:Invest", "Assets:Bank",
			"10.00", "HOOL", "100", "CAD", "2026-01-15", "first", "10 HOOL {100.00 CAD}", "", "1000.00 CAD", "45.50 CAD, 10 HOOL",
			"main.beancount", "26", "main.beancount:27", "transaction", "", "", "", "", "Assets:Invest,Assets:Bank"},
		{"2026-02-05", "2026", "2", "5", "*", "Grocer", "weekly", "Grocer | weekly", "food", "", "Expenses:Food", "Assets:Bank",
			"30.00", "CAD", "", "", "", "", "30.00 CAD", "", "30.00 CAD", "75.50 CAD, 10 HOOL",
			"main.beancount", "34", "main.beancount:35", "transaction", "", "", "", "", "Expenses:Food,Assets:Bank"},
		{"2026-02-10", "2026", "2", "10", "*", "Exchange", "travel money", "Exchange | travel money", "", "", "Assets:Cash", "Assets:Bank",
			"100.00", "USD", "", "", "", "", "100.00 USD", "1.35 CAD", "135.00 CAD", "75.50 CAD, 10 HOOL, 100.00 USD",
			"main.beancount", "38", "main.beancount:39", "transaction", "", "", "", "", "Assets:Cash,Assets:Bank"},
	}
	if len(cells) != len(want)+1 {
		t.Fatalf("%d rows: %v", len(cells)-1, cells)
	}
	for i, w := range want {
		got := cells[i+1]
		for k := range w {
			if got[k] != w[k] {
				t.Errorf("row %d %s: %q, want %q", i+1, cells[0][k], got[k], w[k])
			}
		}
	}
	// The id names a transaction: the same for its postings, different
	// between them.
	ids := bqlCells(t, j, "SELECT id, type WHERE date = 2026-01-05")
	if len(ids) != 3 || ids[1][0] != ids[2][0] || len(ids[1][0]) != 16 {
		t.Errorf("ids: %v", ids)
	}
	other := bqlCells(t, j, "SELECT DISTINCT id")
	if len(other) != 8 {
		t.Errorf("distinct ids: %d, want 7", len(other)-1)
	}
	// Types.
	r := bqlRun(t, j, "SELECT date, number, position, sum(position), tags, account = 'x', price GROUP BY 1, 2, 3, 5, 6, 7")
	types := []string{}
	for _, c := range r.Columns {
		types = append(types, c.Type)
	}
	if got := strings.Join(types, ","); got != "date,number,position,inventory,set,boolean,amount" {
		t.Errorf("types: %s", got)
	}
}

func TestBQLFunctions(t *testing.T) {
	j := bqlJ(t)
	one := "FROM payee = 'Broker' WHERE account = 'Assets:Invest'"
	for _, c := range []struct{ expr, want string }{
		{"units(position)", "10 HOOL"},
		{"cost(position)", "1000.00 CAD"},
		// The row's date; with no price before it, the first after (the
		// package's price lookup).
		{"value(position)", "1200.00 CAD"},
		{"value(position, 2026-03-01)", "1200.00 CAD"},
		{"convert(position, 'CAD', 2026-03-01)", "1200.00 CAD"},
		{"convert(weight, 'HOOL', 2026-03-01)", "8 HOOL"},
		{"getprice('HOOL', 'CAD')", "120"},
		{"getprice('HOOL', 'CAD', 2026-02-25)", "120"},
		{"getprice('CAD', 'HOOL', 2026-02-25)", "0.00833333"},
		{"getprice('HOOL', 'EUR')", ""},
		{"number(position)", "10"},
		{"currency(position)", "HOOL"},
		{"number(weight)", "1000"},
		{"abs(neg(number))", "10"},
		{"neg(position)", "-10 HOOL {100.00 CAD}"},
		{"abs(-3.5)", "3.50"},
		{"safediv(number, 0)", "0"},
		{"safediv(number, 4)", "2.50"},
		{"number / 0", ""},
		{"root(account, 1)", "Assets"},
		{"root('A:B:C', 2)", "A:B"},
		{"parent(account)", "Assets"},
		{"leaf(account)", "Invest"},
		{"parent('Assets')", ""},
		{"grep('[A-Z]+', currency)", "HOOL"},
		{"grep('x', 'abc')", ""},
		{"subst('Assets', 'A', account)", "A:Invest"},
		{"str(position)", "10 HOOL {100.00 CAD}"},
		{"str(date)", "2026-01-15"},
		{"length(account)", "13"},
		{"length(other_accounts)", "1"},
		{"upper(payee)", "BROKER"},
		{"lower(currency)", "hool"},
		{"maxwidth(description, 6)", "Brok.."},
		{"joinstr(accounts, ' ')", "Assets:Invest Assets:Bank"},
		{"coalesce(cost_label, 'none')", "first"},
		{"coalesce(price, weight)", "1000.00 CAD"},
		{"year(date)", "2026"},
		{"month(date)", "1"},
		{"day(date)", "15"},
		{"quarter(date)", "2026-Q1"},
		{"ymonth(date)", "2026-01"},
		{"weekday(date)", "Thu"},
		{"today()", "2026-03-31"},
		{"date(2026, 2, 28)", "2026-02-28"},
		{"date(2026, 2, 30)", ""},
		{"date('2026-07-04')", "2026-07-04"},
		{"date_diff(today(), date)", "75"},
		{"date_add(date, 20)", "2026-02-04"},
		{"date + 1", "2026-01-16"},
		{"date - 2026-01-01", "14"},
		{"open_date(account)", "2026-01-01"},
		{"close_date('Assets:Cash')", "2026-03-01"},
		{"close_date(account)", ""},
		{"has_account('bank')", "TRUE"},
		{"has_account('^Income')", "FALSE"},
		{"possign(number, 'Income:Salary')", "-10"},
		{"possign(position, account)", "10 HOOL {100.00 CAD}"},
		{"account_type(account)", "Assets"},
		{"meta('item')", ""},
		{"entry_meta('trip')", ""},
		{"number * 2 + 1", "21"},
		{"number % 3", "1"},
		{"position * 2", "20 HOOL {100.00 CAD}"},
		{"weight / 4", "250.00 CAD"},
		{"weight + weight", "2000.00 CAD"},
		{"weight + position", "1000.00 CAD, 10 HOOL"},
		{"payee + '!'", "Broker!"},
		{"-number", "-10"},
		{"NOT (number > 5)", "FALSE"},
		{"cost_label IS NULL", "FALSE"},
		{"price IS NULL", "TRUE"},
		{"price IS NOT NULL", "FALSE"},
		{"TRUE AND NULL IS NULL", "TRUE"},
	} {
		q := "SELECT " + c.expr + " " + one
		cells := bqlCells(t, j, q)
		if len(cells) != 2 {
			t.Errorf("%s: %d rows", q, len(cells)-1)
			continue
		}
		if cells[1][0] != c.want {
			t.Errorf("%s: %q, want %q", c.expr, cells[1][0], c.want)
		}
	}
}

func TestBQLOperators(t *testing.T) {
	j := bqlJ(t)
	bqlWant(t, j, "SELECT DISTINCT payee WHERE payee ~ '^g' OR payee IN ('Broker', 'Nobody') ORDER BY payee",
		"payee\nBroker\nGrocer")
	bqlWant(t, j, "SELECT DISTINCT payee WHERE payee !~ 'r' ORDER BY 1", "payee\n\nExchange")
	bqlWant(t, j, "SELECT date, account WHERE 'food' IN tags AND account ~ 'expenses:'",
		"date | account\n2026-01-05 | Expenses:Food\n2026-02-05 | Expenses:Food")
	bqlWant(t, j, "SELECT count(*) WHERE 'food' NOT IN tags", "count(*)\n10")
	bqlWant(t, j, "SELECT count(*) WHERE 'r1' IN links", "count(*)\n2")
	bqlWant(t, j, "SELECT count(*) WHERE number >= 100 AND number < 1000 AND currency != 'HOOL'", "count(*)\n2")
	bqlWant(t, j, "SELECT count(*) WHERE date > '2026-02-01' AND date <= 2026-02-10", "count(*)\n4")
	bqlWant(t, j, "SELECT count(*) WHERE flag = '!'", "count(*)\n2")
	bqlWant(t, j, "SELECT count(*) WHERE other_accounts ~ 'salary'", "count(*)\n1")
	bqlWant(t, j, "SELECT count(*) WHERE month IN (1, 3)", "count(*)\n8")
	bqlWant(t, j, "SELECT count(*) WHERE NOT account ~ 'Bank' AND (number > 40 OR number < 0)", "count(*)\n5")
	bqlWant(t, j, "-- a comment\nSELECT count(*) WHERE description ~ \"WEEKLY\";", "count(*)\n4")
}

func TestBQLAggregates(t *testing.T) {
	j := bqlJ(t)
	bqlWant(t, j, "SELECT sum(position), count(*), count(price), first(date), last(date), min(number), max(number), avg(number) WHERE account ~ '^Assets'",
		"sum(position) | count(*) | count(price) | first(date) | last(date) | min(number) | max(number) | avg(number)\n"+
			"989.50 CAD, 10 HOOL, 100.00 USD | 9 | 1 | 2026-01-02 | 2026-02-10 | -1000 | 2000 | 122.16666667")
	r := bqlRun(t, j, "SELECT sum(position) AS total, cost(sum(position)) AS spent, value(sum(position)) AS worth WHERE account ~ '^Assets'")
	v := r.Rows[0]
	if len(v[0].Amts) != 3 || v[0].Amts[0].Commodity != "CAD" || v[0].Amts[1].Text != "10 HOOL" {
		t.Errorf("amounts: %+v", v[0].Amts)
	}
	if v[1].Text != "1989.50 CAD, 100.00 USD" {
		t.Errorf("cost: %s", v[1].Text)
	}
	if v[2].Text != "2189.50 CAD, 100.00 USD" {
		t.Errorf("value at now: %s", v[2].Text)
	}
	// Grouped, implicitly by the other targets, and HAVING.
	bqlWant(t, j, "SELECT root(account, 1) AS top, sum(weight) ORDER BY top",
		"top | sum(weight)\nAssets | 2124.50 CAD\nEquity | -1000.00 CAD\nExpenses | 875.50 CAD\nIncome | -2000.00 CAD")
	bqlWant(t, j, "SELECT account, count(*) AS n GROUP BY account HAVING count(*) > 1 ORDER BY n DESC, account",
		"account | n\nAssets:Bank | 7\nExpenses:Food | 2")
	bqlWant(t, j, "SELECT year, month, sum(number) WHERE account ~ '^Expenses' GROUP BY year, month",
		"year | month | sum(number)\n2026 | 1 | 45.50\n2026 | 2 | 830.00")
	// Nothing matched: one row of zero.
	bqlWant(t, j, "SELECT count(*), sum(number), sum(position) WHERE account = 'nowhere'", "count(*) | sum(number) | sum(position)\n0 | 0 | ")
	bqlWant(t, j, "SELECT account, sum(position) WHERE account = 'nowhere'", "account | sum(position)")
	bqlWant(t, j, "SELECT avg(weight) WHERE account ~ 'Food'", "avg(weight)\n37.75 CAD")
	bqlWant(t, j, "SELECT str(count(*)) + ' rows'", "str(count(*)) + ' rows'\n14 rows")
}

func TestBQLFromOpenCloseClear(t *testing.T) {
	j := bqlJ(t)
	bqlWant(t, j, "BALANCES FROM OPEN ON 2026-02-01",
		"account | sum(position)\n"+
			"Assets:Bank | 989.50 CAD\n"+
			"Assets:Cash | 100.00 USD\n"+
			"Assets:Invest | 10 HOOL\n"+
			"Equity:Earnings:Previous | -1954.50 CAD\n"+
			"Equity:Opening | -1000.00 CAD\n"+
			"Equity:Opening-Balances | \n"+
			"Expenses:Food | 30.00 CAD\n"+
			"Expenses:Rent | 800.00 CAD")
	// The summary is dated the day before and says so.
	bqlWant(t, j, "SELECT date, flag, narration, position FROM OPEN ON 2026-02-01 WHERE account = 'Assets:Invest'",
		"date | flag | narration | position\n2026-01-31 | S | Opening balance for 'Assets:Invest' (Summarization) | 10 HOOL {100.00 CAD}")
	bqlWant(t, j, "BALANCES FROM CLOSE ON 2026-01-15",
		"account | sum(position)\nAssets:Bank | 2954.50 CAD\nEquity:Opening | -1000.00 CAD\nExpenses:Food | 45.50 CAD\nIncome:Salary | -2000.00 CAD")
	bqlWant(t, j, "BALANCES FROM CLOSE ON 2026-01-15 CLEAR WHERE account ~ 'Equity|Income'",
		"account | sum(position)\nEquity:Earnings:Current | -1954.50 CAD\nEquity:Opening | -1000.00 CAD\nIncome:Salary | ")
	// The FROM expression picks transactions before the summary.
	bqlWant(t, j, "SELECT account, sum(number) FROM 'food' IN tags OPEN ON 2026-02-01 GROUP BY 1 ORDER BY 1",
		"account | sum(number)\nAssets:Bank | -75.50\nEquity:Earnings:Previous | 45.50\nEquity:Opening-Balances | 0.00\nExpenses:Food | 30.00")
	// A value of an aggregate is at CLOSE ON's eve.
	bqlWant(t, j, "SELECT value(sum(position)) FROM CLOSE ON 2026-02-21 WHERE account ~ 'Invest'", "value(sum(position))\n1200.00 CAD")
	bqlWant(t, j, "SELECT count(*) FROM year = 2026 AND month = 2 AND has_account('Rent')", "count(*)\n2")
}

func TestBQLOrderLimitDistinct(t *testing.T) {
	j := bqlJ(t)
	bqlWant(t, j, "SELECT date, account, number ORDER BY number DESC LIMIT 3",
		"date | account | number\n2026-01-10 | Assets:Bank | 2000\n2026-01-02 | Assets:Bank | 1000\n2026-02-01 | Expenses:Rent | 800")
	bqlWant(t, j, "SELECT date, number WHERE account = 'Assets:Bank' ORDER BY abs(number) LIMIT 2",
		"date | number\n2026-02-05 | -30.00\n2026-01-05 | -45.50")
	bqlWant(t, j, "SELECT DISTINCT root(account, 1) ORDER BY 1 DESC", "root(account, 1)\nIncome\nExpenses\nEquity\nAssets")
	bqlWant(t, j, "SELECT account AS a, sum(number) AS s GROUP BY a ORDER BY s LIMIT 1", "a | s\nIncome:Salary | -2000")
	bqlWant(t, j, "SELECT date LIMIT 0", "date")
}

func TestBQLPivot(t *testing.T) {
	j := bqlJ(t)
	bqlWant(t, j, "SELECT account, month, sum(position) WHERE account ~ '^Expenses' GROUP BY 1, 2 PIVOT BY account, month",
		"account | 1 | 2\nExpenses:Food | 45.50 CAD | 30.00 CAD\nExpenses:Rent |  | 800.00 CAD")
	bqlWant(t, j, "SELECT ymonth(date) AS m, root(account, 1) AS top, sum(number), count(*) WHERE account ~ '^Expenses|^Income' GROUP BY m, top PIVOT BY m, top",
		"m | Expenses/sum(number) | Expenses/count(*) | Income/sum(number) | Income/count(*)\n2026-01 | 45.50 | 1 | -2000 | 1\n2026-02 | 830.00 | 2 |  | ")
}

func TestBQLShorthands(t *testing.T) {
	j := bqlJ(t)
	bqlWant(t, j, "BALANCES WHERE account ~ 'Assets'",
		"account | sum(position)\nAssets:Bank | 989.50 CAD\nAssets:Cash | 100.00 USD\nAssets:Invest | 10 HOOL")
	bqlWant(t, j, "BALANCES AT cost WHERE account ~ 'Invest'", "account | cost(sum(position))\nAssets:Invest | 1000.00 CAD")
	bqlWant(t, j, "balances at value from close on 2026-03-01 where account ~ 'Invest'", "account | value(sum(position))\nAssets:Invest | 1200.00 CAD")
	bqlWant(t, j, "JOURNAL 'Invest|Cash'",
		"date | flag | payee | narration | account | position | balance\n"+
			"2026-01-15 | * | Broker | buy | Assets:Invest | 10 HOOL {100.00 CAD} | 10 HOOL\n"+
			"2026-02-10 | * | Exchange | travel money | Assets:Cash | 100.00 USD | 10 HOOL, 100.00 USD")
	bqlWant(t, j, "JOURNAL 'Invest' AT cost FROM month = 1",
		"date | flag | payee | narration | account | position | balance\n2026-01-15 | * | Broker | buy | Assets:Invest | 1000.00 CAD | 1000.00 CAD")
	r := bqlRun(t, j, "PRINT FROM payee = 'Broker' OR narration = 'travel money'")
	want := "2026-01-15 * \"Broker\" \"buy\"\n" +
		"  Assets:Invest                            10 HOOL {100.00 CAD}\n" +
		"  Assets:Bank                         -1000.00 CAD\n\n" +
		"2026-02-10 * \"Exchange\" \"travel money\"\n" +
		"  Assets:Cash                           100.00 USD @ 1.35 CAD\n" +
		"  Assets:Bank                          -135.00 CAD\n"
	if r.Kind != "print" || r.Text() != want {
		t.Errorf("print:\n%s\nwant:\n%s", r.Text(), want)
	}
	org := r.OrgLines(j)
	if org[0] != "#+begin_src beancount" || org[len(org)-1] != "#+end_src" {
		t.Errorf("print as org: %q", org)
	}
	// The printed text reads back as the same books.
	back := ParseText("p.beancount", "plugin \"beancount.plugins.auto_accounts\"\n"+r.Text(), Options{Now: bqlNow})
	if back.Errors() > 0 || len(back.Transactions) != 2 {
		t.Errorf("printed text: %v", back.Problems)
	}
	// Ledger prints as ledger.
	l := ParseText("main.ledger", bqlLedger, Options{Now: bqlNow})
	r = bqlRun(t, l, "PRINT FROM payee = 'Broker'")
	if !strings.HasPrefix(r.Text(), "2026/01/15 * Broker  ; buy\n") && !strings.HasPrefix(r.Text(), "2026-01-15 * Broker") {
		t.Errorf("ledger print: %q", r.Text())
	}
	if again := ParseText("p.ledger", r.Text(), Options{Now: bqlNow}); again.Errors() > 0 || len(again.Transactions) != 1 {
		t.Errorf("ledger print reads back: %v\n%s", again.Problems, r.Text())
	}
}

func TestBQLSavedQueries(t *testing.T) {
	j := bqlJ(t)
	sq := j.SavedQueries()
	if len(sq) != 1 || sq[0].Name != "food" || sq[0].Line != 10 || !strings.HasPrefix(sq[0].Query, "SELECT sum(position)") {
		t.Fatalf("saved: %+v", sq)
	}
	bqlWant(t, j, "RUN food", "spent\n75.50 CAD")
	bqlWant(t, j, "run 'FOOD'", "spent\n75.50 CAD")
}

// The same question of the same books, written for beancount and for
// ledger, has the same answer.
func TestBQLDialectsAgree(t *testing.T) {
	bean := bqlJ(t)
	led := ParseText("main.ledger", bqlLedger, Options{Now: bqlNow})
	if led.Errors() > 0 {
		t.Fatalf("ledger: %v", led.Problems)
	}
	for _, q := range []string{
		"BALANCES",
		"SELECT date, flag, description, account, position, balance WHERE account !~ 'Cash'",
		"SELECT account, sum(position), cost(sum(position)), value(sum(position)) WHERE account ~ 'Invest|Bank' GROUP BY account ORDER BY account",
		"SELECT ymonth(date) AS m, account, sum(number) WHERE 'food' IN tags AND account ~ '^Expenses' GROUP BY 1, 2",
		"SELECT account, any_meta('trip'), meta('item') WHERE account ~ 'Food'",
		"BALANCES FROM OPEN ON 2026-02-01 CLOSE ON 2026-03-01 CLEAR WHERE account !~ 'Cash|Opening-Balances'",
		"SELECT count(*), sum(weight) WHERE has_account('Salary')",
		"JOURNAL 'Bank' FROM month = 2",
		// Not cost(): ledger's @ is a held cost, beancount's a conversion.
		"SELECT units(sum(position)) WHERE account ~ 'Cash'",
	} {
		a, b := bqlFlat(bqlCells(t, bean, q)), bqlFlat(bqlCells(t, led, q))
		if a != b {
			t.Errorf("%s:\nbeancount: %q\nledger:    %q", q, a, b)
		}
	}
}

func TestBQLOutput(t *testing.T) {
	j := bqlJ(t)
	r := bqlRun(t, j, "SELECT account, sum(position) AS total, count(*) AS n WHERE account ~ 'Assets|Opening' GROUP BY 1 ORDER BY 1")
	wantText := `account         total         n
--------------  ------------  -
Assets:Bank       989.50 CAD  7
Assets:Cash       100.00 USD  1
Assets:Invest        10 HOOL  1
Equity:Opening  -1000.00 CAD  1
`
	if got := r.Text(); got != wantText {
		t.Errorf("text:\n%s\nwant:\n%s", got, wantText)
	}
	wantOrg := []string{
		"| account        |         total | n |",
		"|----------------+---------------+---|",
		"| Assets:Bank    |    989.50 CAD | 7 |",
		"| Assets:Cash    |    100.00 USD | 1 |",
		"| Assets:Invest  |       10 HOOL | 1 |",
		"| Equity:Opening | -1,000.00 CAD | 1 |",
	}
	if got := r.OrgLines(j); strings.Join(got, "\n") != strings.Join(wantOrg, "\n") {
		t.Errorf("org:\n%s", strings.Join(got, "\n"))
	}
	if got := r.CSV(); got != "account,total,n\nAssets:Bank,989.50 CAD,7\nAssets:Cash,100.00 USD,1\nAssets:Invest,10 HOOL,1\nEquity:Opening,-1000.00 CAD,1\n" {
		t.Errorf("csv: %q", got)
	}
	// An inventory of several commodities: a line each in text, joined in org.
	r = bqlRun(t, j, "SELECT 'all' AS what, sum(position) AS total WHERE account ~ '^Assets'")
	if got := r.Text(); got != "what  total\n----  ----------\nall   989.50 CAD\n         10 HOOL\n      100.00 USD\n" {
		t.Errorf("multi-line text:\n%s", got)
	}
	if got := r.OrgLines(j)[2]; got != "| all  | 989.50 CAD, 10 HOOL, 100.00 USD |" {
		t.Errorf("org inventory: %q", got)
	}
	// JSON for a client that charts.
	r = bqlRun(t, j, "SELECT date, number, weight, position, tags, number > 0 WHERE account = 'Assets:Invest'")
	b, err := json.Marshal(r.Rows[0])
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"Date":"2026-01-15"`, `"Number":10`, `"Quantity":"1000"`, `"Commodity":"CAD"`, `"Cost":[{"Commodity":"CAD","Quantity":"1000"`, `"Bool":true`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("json lacks %s: %s", want, b)
		}
	}
}

func TestBQLCompletions(t *testing.T) {
	j := bqlJ(t)
	has := func(xs []string, x string) bool {
		for _, y := range xs {
			if y == x {
				return true
			}
		}
		return false
	}
	for _, c := range []struct {
		q    string
		want []string
		not  []string
	}{
		{"SEL", []string{"SELECT"}, nil},
		{"sel", []string{"select"}, nil},
		{"SELECT acc", []string{"account", "accounts", "account_type"}, []string{"SELECT"}},
		{"SELECT date FROM year = 2026 WH", []string{"WHERE"}, nil},
		{"SELECT su", []string{"sum"}, nil},
		{"SELECT date WHERE account ~ 'ass", []string{"Assets:Bank", "Assets:Cash", "Assets:Invest"}, []string{"Expenses:Food"}},
		{"SELECT date WHERE account ~ 'food", []string{"Expenses:Food"}, nil},
		{"JOURNAL 'Inc", []string{"Income:Salary"}, nil},
		{"SELECT date WHERE payee ~ 'ass", nil, []string{"Assets:Bank"}},
	} {
		got := QueryCompletions(c.q, len(c.q), j)
		for _, w := range c.want {
			if !has(got, w) {
				t.Errorf("%q: %v lacks %s", c.q, got, w)
			}
		}
		for _, w := range c.not {
			if has(got, w) {
				t.Errorf("%q: %v has %s", c.q, got, w)
			}
		}
	}
	// At a cursor in the middle.
	q := "SELECT acc WHERE x"
	if got := QueryCompletions(q, 10, j); !has(got, "account") {
		t.Errorf("mid: %v", got)
	}
}

// A few thousand transactions are answered well inside 100ms.
func TestBQLSpeed(t *testing.T) {
	var b strings.Builder
	b.WriteString("2020-01-01 open Assets:Bank\n2020-01-01 open Expenses:Food\n2020-01-01 open Expenses:Rent\n2020-01-01 open Income:Pay\n")
	d := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := 0; i < 4000; i++ {
		acct := "Expenses:Food"
		if i%5 == 0 {
			acct = "Expenses:Rent"
		}
		fmt.Fprintf(&b, "%s * \"Payee %d\" \"thing\" #t%d\n  %s  %d.%02d CAD\n  Assets:Bank\n\n", d.AddDate(0, 0, i/4).Format("2006-01-02"), i%37, i%3, acct, i%200, i%100)
	}
	j := ParseText("big.beancount", b.String(), Options{Now: bqlNow})
	if j.Errors() > 0 {
		t.Fatalf("%v", j.Problems[0])
	}
	for _, q := range []string{
		"SELECT account, year, sum(position), count(*) WHERE account ~ '^Expenses' AND 't1' IN tags GROUP BY account, year ORDER BY account, year",
		"SELECT date, payee, account, position, balance WHERE account ~ 'Bank' ORDER BY date DESC LIMIT 20",
		"SELECT ymonth(date) AS m, root(account, 2) AS a, sum(number) GROUP BY m, a PIVOT BY m, a",
		"BALANCES FROM OPEN ON 2021-01-01 CLOSE ON 2022-01-01 CLEAR",
	} {
		start := time.Now()
		if _, err := j.Query(q, bqlNow); err != nil {
			t.Fatal(err)
		}
		el := time.Since(start)
		t.Logf("%v: %s", el, q)
		// Generous for a slow CI machine; the aim is far under 100ms.
		if el > 2*time.Second {
			t.Errorf("%s took %v", q, el)
		}
	}
}
