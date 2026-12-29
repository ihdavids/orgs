package ledger

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// An invoice is an org heading with an INVOICE property and a table of
// lines:
//
//	* INV-2026-014 Acme Corp
//	  :PROPERTIES:
//	  :INVOICE:  INV-2026-014
//	  :CLIENT:   Acme Corp
//	  :DATE:     2026-12-22
//	  :DUE:      2027-01-21
//	  :CURRENCY: $
//	  :TAX:      GST 5%
//	  :END:
//	  | Description        | Qty | Rate | Amount |
//	  |--------------------+-----+------+--------|
//	  | Design review      |   6 |  120 |    720 |
//
// The server reads it (internal/app/orgs/invoice.go); this half is the
// arithmetic and the ledger transactions, free of org.

// InvoiceLine is one row of an invoice's table.
type InvoiceLine struct {
	Description string
	Qty         float64
	Unit        string `json:",omitempty"` // h, days, ea
	Rate        float64
	Amount      float64
}

// InvoiceTax is one tax on an invoice: GST 5%.
type InvoiceTax struct {
	Name   string
	Rate   float64 // percent
	Amount float64
}

// Invoice is one invoice, read and added up.
type Invoice struct {
	Id       string
	Client   string
	Title    string
	Date     string
	Due      string `json:",omitempty"`
	Currency string
	Lines    []InvoiceLine
	Subtotal float64
	Discount float64 `json:",omitempty"` // percent off the subtotal
	Taxes    []InvoiceTax
	Total    float64
	// draft (not posted to the ledger), sent (posted), paid, overdue (sent
	// and past due), void.
	Status string
	Posted string `json:",omitempty"` // the day it went into the journal
	Paid   string `json:",omitempty"`
	// Where it is posted: the income and receivable accounts, and the
	// liability each tax is owed into (Liabilities:Tax:<name>).
	IncomeAccount     string
	ReceivableAccount string
	TaxAccount        string `json:",omitempty"`
	From              string `json:",omitempty"` // the sender's name and address, lines joined with \n
	To                string `json:",omitempty"` // the client's address
	Notes             string `json:",omitempty"` // the heading's text after the table
	Terms             string `json:",omitempty"`
	File              string
	Line              int
	Hash              string `json:",omitempty"`
	// The written amounts, for a client that does no arithmetic.
	Texts map[string]string `json:",omitempty"`
	Problems []string `json:",omitempty"`
}

var hoursRe = regexp.MustCompile(`^(\d+):(\d{2})$`)

// number reads a cell: 1,250.00, $120, 6.5h, 1:30 (hours).
func number(s string) (float64, string, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, "", false
	}
	if m := hoursRe.FindStringSubmatch(s); m != nil {
		h, _ := strconv.Atoi(m[1])
		mm, _ := strconv.Atoi(m[2])
		return float64(h) + float64(mm)/60, "h", true
	}
	clean := strings.Map(func(r rune) rune {
		switch {
		case r >= '0' && r <= '9', r == '.', r == '-':
			return r
		}
		return -1
	}, s)
	unit := strings.TrimSpace(strings.TrimLeft(s, "$€£¥0123456789.,- "))
	f, err := strconv.ParseFloat(clean, 64)
	if err != nil {
		return 0, "", false
	}
	return f, unit, true
}

// InvoiceLines reads the lines table: Description (or Item, Service),
// Qty (Hours, Quantity, Units), Rate (Price, Unit price) and Amount (Total).
// A row with Qty and Rate is their product, whatever Amount says; a row
// with only an amount is that. Rows after the last rule that say Total,
// Subtotal or Tax are the table's own footer and are passed over.
func InvoiceLines(rows [][]string) ([]InvoiceLine, error) {
	if len(rows) < 1 {
		return nil, fmt.Errorf("no table of lines")
	}
	desc, qty, rate, amt := -1, -1, -1, -1
	for i, h := range rows[0] {
		switch strings.ToLower(strings.TrimSpace(h)) {
		case "description", "item", "service", "what", "task":
			desc = i
		case "qty", "quantity", "hours", "units", "days", "hrs", "time":
			qty = i
		case "rate", "price", "unit price", "each", "per":
			rate = i
		case "amount", "total", "line total", "sum":
			amt = i
		}
	}
	if desc < 0 {
		desc = 0
	}
	if amt < 0 && (qty < 0 || rate < 0) {
		return nil, fmt.Errorf("the lines table needs Qty and Rate columns, or an Amount column")
	}
	cell := func(r []string, i int) string {
		if i < 0 || i >= len(r) {
			return ""
		}
		return strings.TrimSpace(r[i])
	}
	out := []InvoiceLine{}
	for _, r := range rows[1:] {
		if r == nil {
			continue
		}
		d := cell(r, desc)
		switch strings.ToLower(strings.Trim(d, "*/ ")) {
		case "total", "subtotal", "sub-total", "tax", "gst", "vat", "hst", "pst", "balance due", "amount due":
			continue
		}
		l := InvoiceLine{Description: d}
		q, unit, okq := number(cell(r, qty))
		rt, _, okr := number(cell(r, rate))
		a, _, oka := number(cell(r, amt))
		switch {
		case okq && okr:
			l.Qty, l.Unit, l.Rate, l.Amount = q, unit, rt, math.Round(q*rt*100)/100
		case oka:
			l.Qty, l.Rate, l.Amount = 1, a, a
			if okq && q != 0 {
				l.Qty, l.Rate = q, a/q
			}
		default:
			if d == "" {
				continue
			}
			l.Qty = q
		}
		if l.Description == "" && l.Amount == 0 {
			continue
		}
		out = append(out, l)
	}
	return out, nil
}

var taxRe = regexp.MustCompile(`^\s*(.*?)\s*(-?\d+(?:\.\d+)?)\s*%\s*$`)

// ParseTaxes reads a TAX property: "GST 5%", "GST 5%, PST 7%", "13% HST",
// "VAT 20%". A bare "5%" is called Tax.
func ParseTaxes(s string) []InvoiceTax {
	out := []InvoiceTax{}
	for _, part := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ';' || r == '+' }) {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		// "13% HST": the name after.
		if at := strings.Index(part, "%"); at >= 0 && strings.TrimSpace(part[at+1:]) != "" {
			part = strings.TrimSpace(part[at+1:]) + " " + strings.TrimSpace(part[:at+1])
		}
		m := taxRe.FindStringSubmatch(part)
		if m == nil {
			continue
		}
		rate, _ := strconv.ParseFloat(m[2], 64)
		name := m[1]
		if name == "" {
			name = "Tax"
		}
		out = append(out, InvoiceTax{Name: name, Rate: rate})
	}
	return out
}

// Compute adds the invoice up and works out its status on the day now.
func (inv *Invoice) Compute(now time.Time) {
	inv.Subtotal = 0
	for _, l := range inv.Lines {
		inv.Subtotal += l.Amount
	}
	inv.Subtotal = round2(inv.Subtotal)
	base := inv.Subtotal
	if inv.Discount != 0 {
		base = round2(base * (1 - inv.Discount/100))
	}
	inv.Total = base
	for i := range inv.Taxes {
		inv.Taxes[i].Amount = round2(base * inv.Taxes[i].Rate / 100)
		inv.Total += inv.Taxes[i].Amount
	}
	inv.Total = round2(inv.Total)
	if inv.Currency == "" {
		inv.Currency = "$"
	}
	if inv.IncomeAccount == "" {
		inv.IncomeAccount = "Income:Consulting"
	}
	if inv.ReceivableAccount == "" {
		inv.ReceivableAccount = "Assets:Receivable:" + accountWord(inv.Client)
	}
	if inv.TaxAccount == "" {
		inv.TaxAccount = "Liabilities:Tax"
	}
	switch {
	case strings.EqualFold(inv.Status, "void"):
		inv.Status = "void"
	case inv.Paid != "":
		inv.Status = "paid"
	case inv.Posted != "" || strings.EqualFold(inv.Status, "sent"):
		inv.Status = "sent"
		if inv.Due != "" {
			if d, err := time.Parse("2006-01-02", inv.Due[:min(10, len(inv.Due))]); err == nil && now.After(d.AddDate(0, 0, 1)) {
				inv.Status = "overdue"
			}
		}
	default:
		inv.Status = "draft"
	}
	if len(inv.Lines) == 0 {
		inv.Problems = append(inv.Problems, "no lines")
	}
}

// accountWord is a name made fit for an account: Acme Corp. → AcmeCorp.
func accountWord(s string) string {
	var b strings.Builder
	up := true
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r > 127:
			if up && r >= 'a' && r <= 'z' {
				r -= 'a' - 'A'
			}
			b.WriteRune(r)
			up = false
		default:
			up = true
		}
	}
	if b.Len() == 0 {
		return "Client"
	}
	return b.String()
}

func money(x float64) string { return strconv.FormatFloat(round2(x), 'f', 2, 64) }

// SaleTxn is the transaction that books the invoice: the client owes the
// total, income earns the lines, each tax is owed to the government.
func (inv *Invoice) SaleTxn() NewTxn {
	com := inv.Currency
	amt := func(x float64) string {
		if len([]rune(com)) == 1 {
			return com + money(x)
		}
		return money(x) + " " + com
	}
	t := NewTxn{Date: dateOnly(inv.Date), Status: "*", Payee: inv.Client, Narration: "Invoice " + inv.Id,
		Meta: map[string]string{"invoice": inv.Id}}
	t.Postings = append(t.Postings, NewPosting{Account: inv.ReceivableAccount, Amount: amt(inv.Total)})
	base := inv.Total
	for _, x := range inv.Taxes {
		if x.Amount == 0 {
			continue
		}
		t.Postings = append(t.Postings, NewPosting{Account: inv.TaxAccount + ":" + accountWord(x.Name), Amount: amt(-x.Amount)})
		base -= x.Amount
	}
	t.Postings = append(t.Postings, NewPosting{Account: inv.IncomeAccount, Amount: amt(-round2(base))})
	return t
}

// PaymentTxn is the client paying: money into account, the receivable
// cleared.
func (inv *Invoice) PaymentTxn(date, account string) NewTxn {
	com := inv.Currency
	amt := inv.Total
	a := money(amt) + " " + com
	if len([]rune(com)) == 1 {
		a = com + money(amt)
	}
	return NewTxn{Date: dateOnly(date), Status: "*", Payee: inv.Client, Narration: "Payment of " + inv.Id,
		Meta: map[string]string{"invoice": inv.Id},
		Postings: []NewPosting{{Account: account, Amount: a}, {Account: inv.ReceivableAccount}}}
}

func dateOnly(s string) string {
	s = strings.TrimSpace(strings.Trim(s, "<>[]"))
	if len(s) >= 10 {
		return s[:10]
	}
	return s
}

// NextInvoiceId is the number after the highest of a year's ids
// (INV-2026-014 → INV-2026-015), in the same shape; INV-<year>-001 first.
func NextInvoiceId(ids []string, year int) string {
	prefix := fmt.Sprintf("INV-%d-", year)
	best, width := 0, 3
	re := regexp.MustCompile(`^(.*?)(\d+)$`)
	for _, id := range ids {
		m := re.FindStringSubmatch(id)
		if m == nil {
			continue
		}
		if !strings.Contains(m[1], strconv.Itoa(year)) && strings.Contains(m[1], "-20") {
			continue
		}
		n, _ := strconv.Atoi(m[2])
		if n >= best {
			// A running number with no year in it keeps its shape.
			best, width, prefix = n, len(m[2]), m[1]
		}
	}
	return fmt.Sprintf("%s%0*d", prefix, width, best+1)
}
