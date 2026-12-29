package orgs

// Invoices kept in org: a heading with an :INVOICE: property and a table of
// lines (internal/common/ledger/invoice.go has the arithmetic). Listed
// across every org file, written with line edits, posted into the journal
// and marked paid there, and printed as a page.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"html/template"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gorilla/mux"
	"github.com/ihdavids/orgs/internal/common"
	"github.com/ihdavids/orgs/internal/common/ledger"
)

func registerLedgerInvoiceRoutes(api *mux.Router) {
	api.HandleFunc("/ledger/invoices", RequestLedgerInvoices).Methods("GET")
	api.HandleFunc("/ledger/invoice", RequestLedgerInvoice).Methods("GET")
	api.HandleFunc("/ledger/invoice/new", PostLedgerInvoiceNew).Methods("POST")
	api.HandleFunc("/ledger/invoice/post", PostLedgerInvoicePost).Methods("POST")
	api.HandleFunc("/ledger/invoice/paid", PostLedgerInvoicePaid).Methods("POST")
	api.HandleFunc("/ledger/invoice/status", PostLedgerInvoiceStatus).Methods("POST")
}

var invHeadRe = regexp.MustCompile(`^(\*+)\s+(.*?)\s*$`)
var invPropRe = regexp.MustCompile(`^\s*:([A-Za-z0-9_-]+):\s*(.*?)\s*$`)
var invKeywordRe = regexp.MustCompile(`(?i)^#\+(INVOICE_[A-Z_]+):\s*(.*)$`)

// invoiceAt is one invoice read off a file's lines, with where it is.
type invoiceAt struct {
	inv        ledger.Invoice
	head, end  int // the headline row, the row after its body (0-based)
	ps, pe     int // its PROPERTIES drawer, -1 when none
	level      int
	props      map[string]string
}

// invoicesIn reads every invoice heading in a file's lines, and the file's
// #+INVOICE_FROM:/#+INVOICE_PAYMENT: lines (each one line of the block).
func invoicesIn(file string, lines []string, now time.Time) ([]invoiceAt, map[string][]string) {
	kw := map[string][]string{}
	heads := []int{}
	for i, l := range lines {
		if m := invKeywordRe.FindStringSubmatch(l); m != nil {
			k := strings.ToUpper(m[1])
			kw[k] = append(kw[k], strings.TrimRight(m[2], " "))
		}
		if invHeadRe.MatchString(l) && strings.HasPrefix(l, "*") {
			heads = append(heads, i)
		}
	}
	out := []invoiceAt{}
	for hi, h := range heads {
		end := len(lines)
		if hi+1 < len(heads) {
			end = heads[hi+1]
		}
		m := invHeadRe.FindStringSubmatch(lines[h])
		ia := invoiceAt{head: h, end: end, ps: -1, pe: -1, level: len(m[1]), props: map[string]string{}}
		for i := h + 1; i < end; i++ {
			t := strings.TrimSpace(lines[i])
			if strings.EqualFold(t, ":PROPERTIES:") {
				ia.ps = i
				for k := i + 1; k < end; k++ {
					if strings.EqualFold(strings.TrimSpace(lines[k]), ":END:") {
						ia.pe = k
						break
					}
					if pm := invPropRe.FindStringSubmatch(lines[k]); pm != nil {
						ia.props[strings.ToUpper(pm[1])] = pm[2]
					}
				}
				break
			}
			if t != "" && !planningRe.MatchString(lines[i]) {
				break
			}
		}
		id := ia.props["INVOICE"]
		if id == "" {
			continue
		}
		title := strings.TrimSpace(m[2])
		inv := ledger.Invoice{Id: id, Title: title, Client: ia.props["CLIENT"], Date: ia.props["DATE"], Due: ia.props["DUE"],
			Currency: ia.props["CURRENCY"], Status: ia.props["STATUS"], Posted: ia.props["POSTED"], Paid: ia.props["PAID"],
			IncomeAccount: ia.props["INCOME_ACCOUNT"], ReceivableAccount: ia.props["RECEIVABLE"], TaxAccount: ia.props["TAX_ACCOUNT"],
			Terms: ia.props["TERMS"], File: file, Line: h + 1}
		inv.Taxes = ledger.ParseTaxes(ia.props["TAX"])
		if d := ia.props["DISCOUNT"]; d != "" {
			inv.Discount, _ = strconv.ParseFloat(strings.TrimSuffix(strings.TrimSpace(d), "%"), 64)
		}
		inv.To = strings.ReplaceAll(ia.props["ADDRESS"], `\n`, "\n")
		inv.From = strings.Join(kw["INVOICE_FROM"], "\n")
		if f := ia.props["FROM"]; f != "" {
			inv.From = strings.ReplaceAll(f, `\n`, "\n")
		}
		if inv.Client == "" {
			inv.Client = strings.TrimSpace(strings.TrimPrefix(title, id))
		}
		// The first table in the heading's own body is the lines; text
		// after it (not drawers, not keywords) is the notes.
		rows := [][]string{}
		notes := []string{}
		inTable, done := false, false
		start := h + 1
		if ia.pe > 0 {
			start = ia.pe + 1
		}
		for i := start; i < end; i++ {
			t := strings.TrimSpace(lines[i])
			if strings.HasPrefix(t, "|") && !done {
				inTable = true
				if strings.HasPrefix(t, "|-") {
					continue
				}
				cells := strings.Split(strings.Trim(t, "|"), "|")
				for c := range cells {
					cells[c] = strings.TrimSpace(cells[c])
				}
				rows = append(rows, cells)
				continue
			}
			if inTable {
				done = true
			}
			if strings.HasPrefix(t, "#+") || strings.HasPrefix(t, ":") || planningRe.MatchString(lines[i]) {
				continue
			}
			if done || len(rows) == 0 {
				notes = append(notes, t)
			}
		}
		inv.Notes = strings.TrimSpace(strings.Join(notes, "\n"))
		if len(rows) > 0 {
			ls, err := ledger.InvoiceLines(rows)
			if err != nil {
				inv.Problems = append(inv.Problems, err.Error())
			}
			inv.Lines = ls
		}
		inv.Compute(now)
		ia.inv = inv
		out = append(out, ia)
	}
	return out, kw
}

// allInvoices is every invoice in every org file, newest first, with the
// journal's word on what has been posted and paid.
func allInvoices() ([]ledger.Invoice, map[string][]string) {
	now := ledgerNow()
	out := []ledger.Invoice{}
	kws := map[string][]string{}
	db := GetDb()
	if db == nil {
		return out, kws
	}
	files := []string{}
	for f := range db.ByFile {
		files = append(files, f)
	}
	sort.Strings(files)
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil || !bytes.Contains(b, []byte(":INVOICE:")) {
			continue
		}
		ias, kw := invoicesIn(f, strings.Split(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n"), now)
		for k, v := range kw {
			if len(kws[k]) == 0 {
				kws[k] = v
			}
		}
		for _, ia := range ias {
			if ia.inv.From == "" {
				ia.inv.From = strings.Join(kws["INVOICE_FROM"], "\n")
			}
			invoiceDefaults(&ia.inv, map[string][]string{})
			out = append(out, ia.inv)
		}
	}
	// What the journal says: a posting into the receivable tagged with the
	// invoice is the sale, one out of it the payment.
	if j, _, err := loadLedger("", ""); err == nil {
		posted, paid := map[string]string{}, map[string]string{}
		for _, t := range j.Transactions {
			id := t.Tags["invoice"]
			if id == "" {
				continue
			}
			for _, p := range t.Postings {
				if !strings.HasPrefix(strings.ToLower(p.Account), "assets:receivable") || p.Amount.Q == nil {
					continue
				}
				if p.Amount.Q.Sign() > 0 {
					posted[id] = t.Date.Format("2006-01-02")
				} else {
					paid[id] = t.Date.Format("2006-01-02")
				}
			}
		}
		for i := range out {
			inv := &out[i]
			changed := false
			if inv.Posted == "" && posted[inv.Id] != "" {
				inv.Posted, changed = posted[inv.Id], true
			}
			if inv.Paid == "" && paid[inv.Id] != "" {
				inv.Paid, changed = paid[inv.Id], true
			}
			if changed {
				if inv.Status != "void" {
					inv.Status = ""
				}
				inv.Problems = nil
				inv.Compute(now)
			}
		}
	}
	for i := range out {
		inv := &out[i]
		inv.Texts = map[string]string{}
		st := ledger.Styles{}
		inv.Texts["Subtotal"] = st.Money(inv.Currency, inv.Subtotal)
		inv.Texts["Total"] = st.Money(inv.Currency, inv.Total)
		for _, x := range inv.Taxes {
			inv.Texts[x.Name] = st.Money(inv.Currency, x.Amount)
		}
	}
	sort.SliceStable(out, func(a, b int) bool {
		if out[a].Date != out[b].Date {
			return out[a].Date > out[b].Date
		}
		return out[a].Id > out[b].Id
	})
	return out, kws
}

// InvoiceSummary is the invoices added up.
type InvoiceSummary struct {
	Currency    string
	Outstanding float64 // sent and not paid
	Overdue     float64
	OverdueN    int
	Drafts      int
	PaidYear    float64 // paid this calendar year
	Invoiced    float64 // dated this year, not void
	ByClient    []InvoiceClient
}

type InvoiceClient struct {
	Client      string
	Invoiced    float64
	Paid        float64
	Outstanding float64
	Count       int
	Last        string
}

func summarizeInvoices(invs []ledger.Invoice) InvoiceSummary {
	now := ledgerNow()
	year := strconv.Itoa(now.Year())
	s := InvoiceSummary{}
	by := map[string]*InvoiceClient{}
	cur := map[string]int{}
	for _, inv := range invs {
		cur[inv.Currency]++
		if inv.Status == "void" {
			continue
		}
		c := by[inv.Client]
		if c == nil {
			c = &InvoiceClient{Client: inv.Client}
			by[inv.Client] = c
		}
		c.Count++
		c.Invoiced += inv.Total
		if inv.Date > c.Last {
			c.Last = inv.Date
		}
		switch inv.Status {
		case "draft":
			s.Drafts++
		case "sent", "overdue":
			s.Outstanding += inv.Total
			c.Outstanding += inv.Total
			if inv.Status == "overdue" {
				s.Overdue += inv.Total
				s.OverdueN++
			}
		case "paid":
			c.Paid += inv.Total
			if strings.HasPrefix(inv.Paid, year) {
				s.PaidYear += inv.Total
			}
		}
		if strings.HasPrefix(inv.Date, year) {
			s.Invoiced += inv.Total
		}
	}
	best := 0
	for c, n := range cur {
		if n > best {
			s.Currency, best = c, n
		}
	}
	for _, c := range by {
		s.ByClient = append(s.ByClient, *c)
	}
	sort.Slice(s.ByClient, func(a, b int) bool { return s.ByClient[a].Invoiced > s.ByClient[b].Invoiced })
	return s
}

/* SDOC: API
* GET /ledger/invoices — Every Invoice

	#+BEGIN_EXAMPLE
	GET /ledger/invoices
	-> {"Ok": true, "Invoices": [{"Id": "INV-2026-014", "Client": "Acme Corp", "Date": "2026-12-22",
	    "Due": "2027-01-21", "Currency": "$", "Lines": [...], "Subtotal": 720, "Taxes": [{"Name": "GST",
	    "Rate": 5, "Amount": 36}], "Total": 756, "Status": "sent", "File": "...", "Line": 12}],
	    "Summary": {"Outstanding": 756, "Overdue": 0, "ByClient": [...]}, "Next": "INV-2026-015"}
	#+END_EXAMPLE

	An invoice is an org heading with an =:INVOICE:= property (its number),
	=:CLIENT:=, =:DATE:=, =:DUE:=, =:CURRENCY:=, =:TAX:= (=GST 5%, PST 7%=),
	optional =:DISCOUNT:=, =:ADDRESS:= (=\n= between lines), =:TERMS:=,
	=:INCOME_ACCOUNT:=, =:RECEIVABLE:=, and a table of lines (Description,
	Qty or Hours, Rate, Amount) in its body; text after the table is the
	notes. =#+INVOICE_FROM:= lines in the file are the sender's name and
	address, =#+INVOICE_PAYMENT:= lines how to pay. Status is draft, sent
	(posted to the journal), overdue, paid or void, from =:POSTED:=, =:PAID:=,
	=:STATUS:= and the journal's transactions tagged =invoice: ID=.
EDOC */
func RequestLedgerInvoices(w http.ResponseWriter, r *http.Request) {
	if featureOff(w, "ledger") {
		return
	}
	invs, _ := allInvoices()
	ids := []string{}
	for _, inv := range invs {
		ids = append(ids, inv.Id)
	}
	dynJson(w, map[string]interface{}{"Ok": true, "Invoices": invs, "Summary": summarizeInvoices(invs),
		"Next": ledger.NextInvoiceId(ids, ledgerNow().Year()), "File": relToOrgDir(defaultInvoiceFile())})
}

func findInvoice(id string) (*ledger.Invoice, map[string][]string, error) {
	invs, kw := allInvoices()
	for i := range invs {
		if strings.EqualFold(invs[i].Id, id) {
			return &invs[i], kw, nil
		}
	}
	return nil, kw, fmt.Errorf("no invoice %q", id)
}

/* SDOC: API
* GET /ledger/invoice — One Invoice, or Its Printed Page

	#+BEGIN_EXAMPLE
	GET /ledger/invoice?id=INV-2026-014              -> {"Ok": true, "Invoice": {...}}
	GET /ledger/invoice?id=INV-2026-014&format=html  -> the invoice as a page to print or save as PDF
	GET /ledger/invoice?id=INV-2026-014&format=org   -> the heading as org text
	#+END_EXAMPLE
EDOC */
func RequestLedgerInvoice(w http.ResponseWriter, r *http.Request) {
	if featureOff(w, "ledger") {
		return
	}
	inv, kw, err := findInvoice(r.URL.Query().Get("id"))
	if err != nil {
		dynJson(w, map[string]interface{}{"Ok": false, "Msg": err.Error()})
		return
	}
	invoiceDefaults(inv, kw)
	switch r.URL.Query().Get("format") {
	case "html":
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write([]byte(InvoiceHTML(*inv, kw)))
		return
	case "org":
		lines, _ := readFileLines(inv.File)
		ias, _ := invoicesIn(inv.File, lines, ledgerNow())
		for _, ia := range ias {
			if ia.inv.Id == inv.Id {
				dynJson(w, map[string]interface{}{"Ok": true, "Org": strings.Join(lines[ia.head:ia.end], "\n")})
				return
			}
		}
	}
	dynJson(w, map[string]interface{}{"Ok": true, "Invoice": inv})
}

// invoiceSets is server.invoice: who bills, how to pay, and each client's
// address, rate, currency, tax and terms - shared with /timesheet.
func invoiceSets() *common.InvoiceSettings {
	if Conf().Server == nil {
		return &common.InvoiceSettings{}
	}
	return &Conf().Server.Invoice
}

// partyLines writes a party as the lines of an address block.
func partyLines(p common.InvoiceParty) []string {
	out := []string{}
	if p.Name != "" {
		out = append(out, p.Name)
	}
	if p.Contact != "" {
		out = append(out, p.Contact)
	}
	out = append(out, p.Address...)
	for _, x := range []string{p.Email, p.Phone, p.Website, p.TaxId} {
		if x != "" {
			out = append(out, x)
		}
	}
	return out
}

// invoiceDefaults fills what an org invoice leaves out from the settings:
// the sender, how to pay, the client's address.
func invoiceDefaults(inv *ledger.Invoice, kw map[string][]string) {
	sets := invoiceSets()
	if inv.From == "" {
		inv.From = strings.Join(partyLines(sets.From), "\n")
	}
	if len(kw["INVOICE_PAYMENT"]) == 0 && len(sets.Payment) > 0 {
		kw["INVOICE_PAYMENT"] = sets.Payment
	}
	if _, c := invoiceClient(inv.Client); c != nil {
		if inv.To == "" {
			lines := partyLines(c.InvoiceParty)
			if len(lines) > 0 && lines[0] == inv.Client {
				lines = lines[1:]
			}
			inv.To = strings.Join(lines, "\n")
		}
		if inv.Notes == "" {
			inv.Notes = c.Notes
		}
	}
	if inv.Notes == "" {
		inv.Notes = sets.Notes
	}
}

// invoiceClient finds a client of the settings by key, alias or name: an
// invoice is written with the name, a timesheet goes by the key.
func invoiceClient(who string) (string, *common.InvoiceClient) {
	sets := invoiceSets()
	if k, c := sets.ClientFor(who); c != nil {
		return k, c
	}
	for k, c := range sets.Clients {
		if c.Name != "" && strings.EqualFold(c.Name, who) {
			c := c
			return k, &c
		}
	}
	return "", nil
}

// clientTerms is what a new invoice for a client starts with: its currency
// (the symbol), tax, days to pay and rate.
func clientTerms(client string) (currency, tax string, days int, rate float64) {
	sets := invoiceSets()
	currency, rate, days = sets.Currency, sets.Rate, sets.TermDays
	if sets.CurrencySymbol != "" {
		currency = sets.CurrencySymbol
	}
	if sets.TaxRate != 0 {
		tax = fmt.Sprintf("%s %s%%", firstNonBlank(sets.TaxName, "Tax"), fmtQty(sets.TaxRate))
	}
	if _, c := invoiceClient(client); c != nil {
		if c.Currency != "" {
			currency = c.Currency
		}
		if c.Rate != 0 {
			rate = c.Rate
		}
		if c.TermDays != nil {
			days = *c.TermDays
		}
		if c.TaxRate != nil {
			tax = ""
			if *c.TaxRate != 0 {
				tax = fmt.Sprintf("%s %s%%", firstNonBlank(c.TaxName, sets.TaxName, "Tax"), fmtQty(*c.TaxRate))
			}
		}
	}
	switch strings.ToUpper(currency) {
	case "USD", "CAD", "AUD", "NZD":
		currency = "$"
	case "EUR":
		currency = "€"
	case "GBP":
		currency = "£"
	}
	return
}

// timesheetLines are a client's invoice lines as the timesheet works them
// out (its rates, rounding and billable rules), over a clock range.
func timesheetLines(client, block string) ([]ledger.InvoiceLine, error) {
	now := time.Now()
	if block == "" {
		block = "lastmonth"
	}
	rng, err := clockRangeOf(map[string]string{"block": block}, now)
	if err != nil {
		return nil, err
	}
	files := []*common.OrgFile{}
	for _, f := range GetDb().GetFiles() {
		files = append(files, GetDb().GetFile(f))
	}
	registerAllSections()
	ts := buildTimesheet(files, invoiceSets(), rng, timesheetOpts{Client: client}, now)
	out := []ledger.InvoiceLine{}
	for _, c := range ts.Clients {
		for _, l := range c.Lines {
			d := l.Description
			if l.Project != "" && l.Project != d {
				d = l.Project + ": " + d
			}
			out = append(out, ledger.InvoiceLine{Description: d, Qty: l.Hours, Unit: "h", Rate: l.Rate, Amount: l.Amount})
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no billable time for %s in %s", client, ts.Range)
	}
	return out, nil
}

// defaultInvoiceFile is where a new invoice goes when none is named: the
// file the last invoice is in, else invoices.org in the first org directory.
func defaultInvoiceFile() string {
	invs, _ := allInvoices()
	if len(invs) > 0 {
		return invs[0].File
	}
	if p, ok := insideOrgDirs("invoices.org"); ok {
		return p
	}
	return "invoices.org"
}

// InvoiceFromClock asks for the lines from clocked time: the subtree of a
// heading (File + Line) or every heading with a tag, over a period, at a
// rate, rounded up to Round minutes (15 by default).
type InvoiceFromClock struct {
	File   string `json:",omitempty"`
	Line   int    `json:",omitempty"`
	Tag    string `json:",omitempty"`
	Period string `json:",omitempty"`
	Rate   float64
	Round  int `json:",omitempty"`
}

// LedgerInvoiceNew makes an invoice heading.
type LedgerInvoiceNew struct {
	File      string `json:",omitempty"` // where; the last invoice's file, else invoices.org
	Id        string `json:",omitempty"` // the next number when empty
	Client    string
	Date      string `json:",omitempty"` // today
	DueDays   int    `json:",omitempty"` // 30
	Currency  string `json:",omitempty"`
	Tax       string `json:",omitempty"` // GST 5%
	Address   string `json:",omitempty"`
	Terms     string `json:",omitempty"`
	Income    string `json:",omitempty"` // Income:Consulting
	Lines     []ledger.InvoiceLine
	FromClock *InvoiceFromClock `json:",omitempty"`
	// Lines from the timesheet: the client's clocked time over a range
	// (lastmonth, 2026-11, thisweek...), with its rates and rounding.
	FromTimesheet string `json:",omitempty"`
	Notes     string            `json:",omitempty"`
	DryRun    bool              `json:",omitempty"`
}

var clockLineRe = regexp.MustCompile(`^\s*CLOCK:\s*\[(\d{4}-\d{2}-\d{2})[^\]]*\]--\[[^\]]*\]\s*=>\s*(\d+):(\d{2})`)

// clockedLines is clocked time grouped by the heading it was clocked
// under: a line each, hours rounded up.
func clockedLines(fc InvoiceFromClock) ([]ledger.InvoiceLine, error) {
	now := ledgerNow()
	period, err := ledger.ParsePeriod(fc.Period, now)
	if err != nil {
		return nil, err
	}
	round := fc.Round
	if round <= 0 {
		round = 15
	}
	type acc struct {
		title string
		mins  int
		order int
	}
	by := map[string]*acc{}
	n := 0
	scan := func(file string, lines []string, from, to int, tagOnly string) {
		titles := []string{}
		levels := []int{}
		tagged := []bool{}
		for i := from; i < to && i < len(lines); i++ {
			l := lines[i]
			if m := invHeadRe.FindStringSubmatch(l); m != nil && strings.HasPrefix(l, "*") {
				lv := len(m[1])
				for len(levels) > 0 && levels[len(levels)-1] >= lv {
					levels, titles, tagged = levels[:len(levels)-1], titles[:len(titles)-1], tagged[:len(tagged)-1]
				}
				title, tags := splitHeadTags(m[2])
				has := len(tagged) > 0 && tagged[len(tagged)-1]
				for _, t := range tags {
					if tagOnly != "" && strings.EqualFold(t, tagOnly) {
						has = true
					}
				}
				levels, titles, tagged = append(levels, lv), append(titles, title), append(tagged, has)
				continue
			}
			m := clockLineRe.FindStringSubmatch(l)
			if m == nil || len(titles) == 0 {
				continue
			}
			if tagOnly != "" && !tagged[len(tagged)-1] {
				continue
			}
			d, err := time.Parse("2006-01-02", m[1])
			if err != nil || !period.Contains(d) {
				continue
			}
			h, _ := strconv.Atoi(m[2])
			mm, _ := strconv.Atoi(m[3])
			key := file + "\x00" + titles[len(titles)-1]
			if by[key] == nil {
				n++
				by[key] = &acc{title: titles[len(titles)-1], order: n}
			}
			by[key].mins += h*60 + mm
		}
	}
	switch {
	case fc.File != "":
		path := fc.File
		if p, ok := insideOrgDirs(fc.File); ok {
			path = p
		}
		lines, err := readFileLines(path)
		if err != nil {
			return nil, err
		}
		from, to := 0, len(lines)
		if fc.Line > 0 && fc.Line <= len(lines) {
			from = fc.Line - 1
			m := invHeadRe.FindStringSubmatch(lines[from])
			if m == nil {
				return nil, fmt.Errorf("%s:%d is not a heading", relToOrgDir(path), fc.Line)
			}
			lv := len(m[1])
			for k := from + 1; k < len(lines); k++ {
				if hm := invHeadRe.FindStringSubmatch(lines[k]); hm != nil && strings.HasPrefix(lines[k], "*") && len(hm[1]) <= lv {
					to = k
					break
				}
			}
		}
		scan(path, lines, from, to, "")
	case fc.Tag != "":
		db := GetDb()
		if db == nil {
			return nil, fmt.Errorf("no database")
		}
		files := []string{}
		for f := range db.ByFile {
			files = append(files, f)
		}
		sort.Strings(files)
		for _, f := range files {
			lines, err := readFileLines(f)
			if err == nil {
				scan(f, lines, 0, len(lines), strings.Trim(fc.Tag, ":"))
			}
		}
	default:
		return nil, fmt.Errorf("name the heading (File and Line) or a Tag whose clocked time to bill")
	}
	list := []*acc{}
	for _, a := range by {
		list = append(list, a)
	}
	sort.Slice(list, func(x, y int) bool { return list[x].order < list[y].order })
	out := []ledger.InvoiceLine{}
	for _, a := range list {
		mins := (a.mins + round - 1) / round * round
		hrs := float64(mins) / 60
		out = append(out, ledger.InvoiceLine{Description: a.title, Qty: hrs, Unit: "h", Rate: fc.Rate, Amount: hrs * fc.Rate})
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no clocked time there in %s", firstNonBlank(fc.Period, "all time"))
	}
	return out, nil
}

func firstNonBlank(a ...string) string {
	for _, s := range a {
		if strings.TrimSpace(s) != "" {
			return s
		}
	}
	return ""
}

var headTagsRe = regexp.MustCompile(`^(.*?)\s+(:[\w@#%:]+:)\s*$`)

func splitHeadTags(s string) (string, []string) {
	m := headTagsRe.FindStringSubmatch(s)
	if m == nil {
		return strings.TrimSpace(s), nil
	}
	return strings.TrimSpace(m[1]), strings.Split(strings.Trim(m[2], ":"), ":")
}

func fmtQty(x float64) string {
	s := strconv.FormatFloat(x, 'f', 2, 64)
	s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	return s
}

/* SDOC: API
* POST /ledger/invoice/new — Write an Invoice

	#+BEGIN_EXAMPLE
	POST /ledger/invoice/new
	{"Client": "Acme Corp", "Tax": "GST 5%", "DueDays": 30,
	 "FromClock": {"File": "work.org", "Line": 4, "Period": "last month", "Rate": 120}}
	-> {"Ok": true, "Id": "INV-2026-015", "File": "...", "Line": 41, "Text": "* INV-2026-015 Acme Corp ..."}
	#+END_EXAMPLE

	Appends an invoice heading to =File= (the last invoice's file, else
	=invoices.org=, made with a header to fill in). =Lines= are written as
	given; =FromClock= makes them from clocked time - a heading's subtree or
	every heading with a tag - a line per heading, hours rounded up to
	=Round= minutes. =FromTimesheet= (a range: =lastmonth=, =2026-11=,
	=thisweek=) takes the client's lines from the timesheet (=GET
	/timesheet=: its rates, rounding and billable rules). Currency, tax,
	days to pay and rate left out come from the =invoice:= settings for the
	client. The amount column has a =#+TBLFM= so org recalculates it.
	=DryRun= answers the text and writes nothing.
EDOC */
func PostLedgerInvoiceNew(w http.ResponseWriter, r *http.Request) {
	if featureOff(w, "ledger") {
		return
	}
	var req LedgerInvoiceNew
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		ledgerFail(w, "%v", err)
		return
	}
	if strings.TrimSpace(req.Client) == "" {
		ledgerFail(w, "name the client")
		return
	}
	now := ledgerNow()
	lines := req.Lines
	cur0, tax0, days0, rate0 := clientTerms(req.Client)
	if req.FromTimesheet != "" {
		key := req.Client
		if k, _ := invoiceClient(req.Client); k != "" {
			key = k
		}
		tl, err := timesheetLines(key, req.FromTimesheet)
		if err != nil {
			ledgerFail(w, "%v", err)
			return
		}
		lines = append(lines, tl...)
	}
	if req.FromClock != nil && req.FromClock.Rate == 0 {
		req.FromClock.Rate = rate0
	}
	if req.Tax == "" {
		req.Tax = tax0
	}
	// The invoice says who it is to as the settings name them.
	if _, c := invoiceClient(req.Client); c != nil && c.Name != "" {
		req.Client = c.Name
	}
	if req.FromClock != nil {
		cl, err := clockedLines(*req.FromClock)
		if err != nil {
			ledgerFail(w, "%v", err)
			return
		}
		lines = append(lines, cl...)
	}
	invs, _ := allInvoices()
	ids := []string{}
	for _, inv := range invs {
		ids = append(ids, inv.Id)
		if req.Id != "" && strings.EqualFold(inv.Id, req.Id) {
			ledgerFail(w, "%s is already %s:%d", inv.Id, relToOrgDir(inv.File), inv.Line)
			return
		}
	}
	id := req.Id
	if id == "" {
		id = ledger.NextInvoiceId(ids, now.Year())
	}
	date := req.Date
	if date == "" {
		date = now.Format("2006-01-02")
	}
	dd, err := time.Parse("2006-01-02", date)
	if err != nil {
		ledgerFail(w, "Date %q is not YYYY-MM-DD", date)
		return
	}
	due := req.DueDays
	if due == 0 {
		due = days0
	}
	if due == 0 {
		due = 30
	}
	cur := req.Currency
	if cur == "" {
		cur = cur0
	}
	if cur == "" {
		cur = defaultCommodity()
		if j, _, err := loadLedger("", ""); err == nil {
			if c := ledger.MainCommodity(j); c != "" {
				cur = c
			}
		}
	}
	file := req.File
	if file == "" {
		file = defaultInvoiceFile()
	} else if p, ok := insideOrgDirs(file); ok {
		file = p
	} else {
		ledgerFail(w, "%s is not inside the org directories", req.File)
		return
	}
	if !strings.EqualFold(filepath.Ext(file), ".org") {
		file += ".org"
	}
	text := []string{"* " + id + " " + req.Client, ":PROPERTIES:", ":INVOICE:  " + id, ":CLIENT:   " + req.Client,
		":DATE:     " + date, ":DUE:      " + dd.AddDate(0, 0, due).Format("2006-01-02"), ":CURRENCY: " + cur}
	if req.Tax != "" {
		text = append(text, ":TAX:      "+req.Tax)
	}
	if req.Address != "" {
		text = append(text, ":ADDRESS:  "+strings.ReplaceAll(req.Address, "\n", `\n`))
	}
	if req.Terms != "" {
		text = append(text, ":TERMS:    "+req.Terms)
	}
	if req.Income != "" {
		text = append(text, ":INCOME_ACCOUNT: "+req.Income)
	}
	text = append(text, ":END:")
	rows := [][]string{{"Description", "Qty", "Rate", "Amount"}, nil}
	for _, l := range lines {
		rows = append(rows, []string{l.Description, fmtQty(l.Qty), fmtQty(l.Rate), strconv.FormatFloat(round2f(l.Qty*l.Rate), 'f', 2, 64)})
	}
	if len(lines) == 0 {
		rows = append(rows, []string{"", "1", "0", "0.00"})
	}
	text = append(text, ledger.OrgTable(rows)...)
	text = append(text, "#+TBLFM: $4=$2*$3;%.2f")
	if req.Notes != "" {
		text = append(text, "", req.Notes)
	}
	if req.DryRun {
		dynJson(w, map[string]interface{}{"Ok": true, "Id": id, "File": file, "Text": strings.Join(text, "\n")})
		return
	}
	ledgerWriteMu.Lock()
	defer ledgerWriteMu.Unlock()
	existing, err := readFileLines(file)
	if err != nil {
		if !os.IsNotExist(err) {
			ledgerFail(w, "%v", err)
			return
		}
		existing = []string{"#+TITLE: Invoices", "#+STARTUP: content",
			"#+INVOICE_FROM: Your Name", "#+INVOICE_FROM: Your street", "#+INVOICE_FROM: Your town",
			"#+INVOICE_PAYMENT: Pay by bank transfer to ...", ""}
		if _, err := newOrgFile(relToOrgDirOrAbs(file), strings.Join(existing, "\n")+"\n", false); err != nil {
			ledgerFail(w, "%v", err)
			return
		}
	}
	for len(existing) > 0 && strings.TrimSpace(existing[len(existing)-1]) == "" {
		existing = existing[:len(existing)-1]
	}
	at := len(existing) + 2
	out := append(append(existing, ""), text...)
	if err := writeLines(file, out); err != nil {
		ledgerFail(w, "%v", err)
		return
	}
	dynJson(w, map[string]interface{}{"Ok": true, "Id": id, "File": file, "Name": relToOrgDir(file), "Line": at, "Text": strings.Join(text, "\n")})
}

func relToOrgDirOrAbs(p string) string {
	if r := relToOrgDir(p); r != "" && !filepath.IsAbs(r) {
		return r
	}
	return p
}

func round2f(x float64) float64 { return float64(int64(x*100+0.5*invSign(x))) / 100 }

func invSign(x float64) float64 {
	if x < 0 {
		return -1
	}
	return 1
}

// setInvoiceProps writes properties on an invoice heading, line edits only.
func setInvoiceProps(inv *ledger.Invoice, set map[string]string) error {
	lines, err := readFileLines(inv.File)
	if err != nil {
		return err
	}
	ias, _ := invoicesIn(inv.File, lines, ledgerNow())
	for _, ia := range ias {
		if ia.inv.Id != inv.Id {
			continue
		}
		keys := []string{}
		for k := range set {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		ind := ""
		ps, pe := ia.ps, ia.pe
		to := ia.end - 1
		if ps < 0 {
			lines, ps, pe, to = ensurePropertyDrawer(lines, ia.head, to, ind)
		}
		_ = to
		for _, k := range keys {
			lines, pe = setPropIn(lines, ps, pe, ind, k, set[k])
		}
		alignDrawer(lines, ps, pe)
		return writeLines(inv.File, lines)
	}
	return fmt.Errorf("invoice %s moved: look again", inv.Id)
}

// LedgerInvoiceAct posts, pays or changes the status of an invoice.
type LedgerInvoiceAct struct {
	Id      string
	Source  string `json:",omitempty"` // the journal; the main one by default
	Date    string `json:",omitempty"` // paid: when (today)
	Account string `json:",omitempty"` // paid: where the money went
	Status  string `json:",omitempty"` // status: draft, sent, void
	DryRun  bool   `json:",omitempty"`
}

func invoiceAct(w http.ResponseWriter, r *http.Request) (*LedgerInvoiceAct, *ledger.Invoice, bool) {
	if featureOff(w, "ledger") {
		return nil, nil, false
	}
	var req LedgerInvoiceAct
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		ledgerFail(w, "%v", err)
		return nil, nil, false
	}
	inv, _, err := findInvoice(req.Id)
	if err != nil {
		ledgerFail(w, "%v", err)
		return nil, nil, false
	}
	return &req, inv, true
}

// writeInvoiceTxn adds a transaction to the journal (or previews it).
func writeInvoiceTxn(req *LedgerInvoiceAct, nt ledger.NewTxn) (*ledgerTarget, []string, error) {
	t, err := ledgerTargetOf(req.Source, "", "", false)
	if err != nil {
		return nil, nil, err
	}
	_, lines, probs, err := t.add(nt)
	if err != nil {
		return nil, nil, err
	}
	for _, p := range probs {
		if p.Severity == "error" {
			return nil, nil, fmt.Errorf("%s", p.Msg)
		}
	}
	if req.DryRun {
		return t, lines, nil
	}
	return t, lines, t.write()
}

/* SDOC: API
* POST /ledger/invoice/post — Book an Invoice

	#+BEGIN_EXAMPLE
	POST /ledger/invoice/post {"Id": "INV-2026-014"}
	-> {"Ok": true, "File": "home.ledger", "Lines": ["2026/12/22 * Acme Corp", "    ; invoice: INV-2026-014",
	    "    Assets:Receivable:AcmeCorp    $756.00", "    Liabilities:Tax:GST    $-36.00",
	    "    Income:Consulting    $-720.00"]}
	#+END_EXAMPLE

	Writes the sale into the journal (=Source=, the main one by default):
	the client owes the total, income earns the lines and each tax is owed
	into =Liabilities:Tax:<name>=, tagged =invoice: ID=; then sets
	=:POSTED:= and =:STATUS: sent= on the heading. Refused when the journal
	already has it.
EDOC */
func PostLedgerInvoicePost(w http.ResponseWriter, r *http.Request) {
	req, inv, ok := invoiceAct(w, r)
	if !ok {
		return
	}
	if inv.Posted != "" {
		ledgerFail(w, "%s was posted on %s", inv.Id, inv.Posted)
		return
	}
	if inv.Total == 0 {
		ledgerFail(w, "%s comes to nothing", inv.Id)
		return
	}
	ledgerWriteMu.Lock()
	defer ledgerWriteMu.Unlock()
	t, lines, err := writeInvoiceTxn(req, inv.SaleTxn())
	if err != nil {
		ledgerFail(w, "%v", err)
		return
	}
	if !req.DryRun {
		if err := setInvoiceProps(inv, map[string]string{"POSTED": inv.Date, "STATUS": "sent"}); err != nil {
			ledgerFail(w, "the transaction is written, but not the heading: %v", err)
			return
		}
	}
	dynJson(w, map[string]interface{}{"Ok": true, "File": t.Name, "Lines": lines})
}

/* SDOC: API
* POST /ledger/invoice/paid — An Invoice Was Paid

	#+BEGIN_EXAMPLE
	POST /ledger/invoice/paid {"Id": "INV-2026-014", "Date": "2027-01-10", "Account": "Assets:Bank:Chequing"}
	-> {"Ok": true, "Lines": [...]}
	#+END_EXAMPLE

	Writes the payment (the money into =Account=, the receivable cleared,
	tagged =invoice: ID=) and sets =:PAID:= and =:STATUS: paid=. An invoice
	never posted is posted first, so the receivable balances.
EDOC */
func PostLedgerInvoicePaid(w http.ResponseWriter, r *http.Request) {
	req, inv, ok := invoiceAct(w, r)
	if !ok {
		return
	}
	if inv.Paid != "" {
		ledgerFail(w, "%s was paid on %s", inv.Id, inv.Paid)
		return
	}
	if req.Account == "" {
		ledgerFail(w, "name the account the money went into")
		return
	}
	date := req.Date
	if date == "" {
		date = ledgerNow().Format("2006-01-02")
	}
	ledgerWriteMu.Lock()
	defer ledgerWriteMu.Unlock()
	all := []string{}
	set := map[string]string{"PAID": date, "STATUS": "paid"}
	if inv.Posted == "" {
		_, lines, err := writeInvoiceTxn(req, inv.SaleTxn())
		if err != nil {
			ledgerFail(w, "%v", err)
			return
		}
		all = append(all, lines...)
		set["POSTED"] = inv.Date
	}
	t, lines, err := writeInvoiceTxn(req, inv.PaymentTxn(date, req.Account))
	if err != nil {
		ledgerFail(w, "%v", err)
		return
	}
	all = append(all, lines...)
	if !req.DryRun {
		if err := setInvoiceProps(inv, set); err != nil {
			ledgerFail(w, "the transaction is written, but not the heading: %v", err)
			return
		}
	}
	dynJson(w, map[string]interface{}{"Ok": true, "File": t.Name, "Lines": all})
}

/* SDOC: API
* POST /ledger/invoice/status — Mark an Invoice

	#+BEGIN_EXAMPLE
	POST /ledger/invoice/status {"Id": "INV-2026-014", "Status": "void"}
	#+END_EXAMPLE

	Sets =:STATUS:= (draft, sent or void) without touching the journal.
EDOC */
func PostLedgerInvoiceStatus(w http.ResponseWriter, r *http.Request) {
	req, inv, ok := invoiceAct(w, r)
	if !ok {
		return
	}
	st := strings.ToLower(req.Status)
	if st != "draft" && st != "sent" && st != "void" {
		ledgerFail(w, "Status is draft, sent or void")
		return
	}
	if req.DryRun {
		dynJson(w, map[string]interface{}{"Ok": true})
		return
	}
	if err := setInvoiceProps(inv, map[string]string{"STATUS": st}); err != nil {
		ledgerFail(w, "%v", err)
		return
	}
	dynJson(w, map[string]interface{}{"Ok": true})
}

// ---------------------------------------------------------------------------
// The printed page
// ---------------------------------------------------------------------------

var invoiceTpl = template.Must(template.New("invoice").Funcs(template.FuncMap{
	"lines": func(s string) []string { return strings.Split(s, "\n") },
}).Parse(`<!DOCTYPE html>
<html lang="en"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{.Inv.Id}} · {{.Inv.Client}}</title>
<style>
@page { size: A4; margin: 18mm 16mm; }
:root { --ink:#1d2430; --soft:#5b6472; --faint:#9aa3b0; --rule:#e4e7ec; --band:#f5f7fa; --accent:{{if .Accent}}{{.Accent}}{{else}}#2f6fde{{end}}; }
* { box-sizing: border-box; }
body { margin:0; background:#eef1f5; color:var(--ink); font: 14px/1.5 "Inter", -apple-system, "Segoe UI", Roboto, "Helvetica Neue", Arial, sans-serif; -webkit-font-smoothing: antialiased; }
.sheet { max-width: 820px; margin: 32px auto; background:#fff; padding: 56px 60px 48px; border-radius: 10px; box-shadow: 0 10px 40px rgba(20,30,50,.10); }
header { display:flex; justify-content:space-between; align-items:flex-start; gap:32px; }
.from { color:var(--soft); font-size:13px; line-height:1.6; }
.from b { color:var(--ink); font-size:16px; display:block; margin-bottom:2px; }
h1 { margin:0; font-size:34px; letter-spacing:.06em; font-weight:300; text-transform:uppercase; color:var(--accent); text-align:right; }
.status { display:inline-block; margin-top:8px; padding:3px 10px; border-radius:99px; font-size:11px; font-weight:600; letter-spacing:.08em; text-transform:uppercase; }
.status.paid { background:#e3f6ea; color:#1d7a43; } .status.overdue { background:#fde8e8; color:#b42318; }
.status.sent { background:#e8f0fd; color:#2f5fb3; } .status.draft { background:#f1f2f4; color:#5b6472; } .status.void { background:#f1f2f4; color:#9aa3b0; text-decoration: line-through; }
.meta { display:grid; grid-template-columns: 1.4fr 1fr; gap:24px; margin:40px 0 28px; padding:20px 24px; background:var(--band); border-radius:8px; }
.label { font-size:10.5px; letter-spacing:.12em; text-transform:uppercase; color:var(--faint); font-weight:600; margin-bottom:4px; }
.to b { font-size:16px; }
.facts { display:grid; grid-template-columns:auto 1fr; gap:4px 18px; font-size:13px; }
.facts span:nth-child(odd) { color:var(--soft); }
.facts span:nth-child(even) { text-align:right; font-variant-numeric: tabular-nums; }
table { width:100%; border-collapse:collapse; font-variant-numeric: tabular-nums; }
thead th { font-size:10.5px; letter-spacing:.12em; text-transform:uppercase; color:var(--faint); font-weight:600; text-align:right; padding:0 0 10px; border-bottom:2px solid var(--ink); }
thead th:first-child { text-align:left; }
tbody td { padding:12px 0; border-bottom:1px solid var(--rule); text-align:right; vertical-align:top; }
tbody td:first-child { text-align:left; padding-right:24px; }
tbody td.unit { color:var(--soft); }
.totals { margin-left:auto; width: 300px; margin-top:18px; }
.totals div { display:flex; justify-content:space-between; padding:6px 0; font-variant-numeric: tabular-nums; }
.totals div span:first-child { color:var(--soft); }
.totals .grand { border-top:2px solid var(--ink); margin-top:6px; padding-top:12px; font-size:20px; font-weight:700; }
.totals .grand span:first-child { color:var(--ink); }
.notes { margin-top:40px; display:grid; grid-template-columns: 1fr 1fr; gap:32px; font-size:13px; color:var(--soft); white-space:pre-line; }
footer { margin-top:48px; padding-top:16px; border-top:1px solid var(--rule); color:var(--faint); font-size:12px; text-align:center; }
.print { position:fixed; right:24px; bottom:24px; background:var(--accent); color:#fff; border:0; padding:10px 18px; border-radius:8px; font: 600 14px/1 inherit; cursor:pointer; box-shadow:0 6px 20px rgba(47,111,222,.35); }
@media print { body { background:#fff; } .sheet { margin:0; padding:0; box-shadow:none; max-width:none; border-radius:0; } .print { display:none; } }
@media (max-width: 640px) { .sheet { padding:28px 20px; margin:0; border-radius:0; } header, .meta, .notes { display:block; } h1 { text-align:left; margin-top:20px; } .totals { width:100%; } }
</style></head>
<body><div class="sheet">
<header>
  <div class="from">{{if .Logo}}<img src="{{.Logo}}" alt="" style="max-height:56px;max-width:220px;display:block;margin-bottom:12px">{{end}}{{range $i, $l := lines .Inv.From}}{{if eq $i 0}}<b>{{$l}}</b>{{else}}{{$l}}<br>{{end}}{{end}}</div>
  <div style="text-align:right"><h1>Invoice</h1><div class="status {{.Inv.Status}}">{{.Inv.Status}}</div></div>
</header>
<section class="meta">
  <div class="to"><div class="label">Billed to</div><b>{{.Inv.Client}}</b>{{if .Inv.To}}<div style="color:var(--soft);font-size:13px;white-space:pre-line">{{.Inv.To}}</div>{{end}}</div>
  <div class="facts">
    <span>Invoice</span><span><b>{{.Inv.Id}}</b></span>
    <span>Date</span><span>{{.Date}}</span>
    {{if .Due}}<span>Due</span><span>{{.Due}}</span>{{end}}
    {{if .Paid}}<span>Paid</span><span>{{.Paid}}</span>{{end}}
    <span>Amount due</span><span><b>{{.Due0}}</b></span>
  </div>
</section>
<table>
  <thead><tr><th>Description</th><th>Qty</th><th>Rate</th><th>Amount</th></tr></thead>
  <tbody>{{range .Lines}}<tr><td>{{.Description}}</td><td>{{.Qty}}{{if .Unit}} <span class="unit">{{.Unit}}</span>{{end}}</td><td>{{.Rate}}</td><td>{{.Amount}}</td></tr>{{end}}</tbody>
</table>
<div class="totals">
  <div><span>Subtotal</span><span>{{.Subtotal}}</span></div>
  {{if .Discount}}<div><span>Discount {{.Inv.Discount}}%</span><span>−{{.Discount}}</span></div>{{end}}
  {{range .Taxes}}<div><span>{{.Name}}</span><span>{{.Text}}</span></div>{{end}}
  <div class="grand"><span>Total</span><span>{{.Total}}</span></div>
</div>
{{if or .Inv.Notes .Payment .Inv.Terms}}<div class="notes">
  <div>{{if .Payment}}<div class="label">Payment</div>{{.Payment}}{{end}}</div>
  <div>{{if .Inv.Terms}}<div class="label">Terms</div>{{.Inv.Terms}}{{"\n\n"}}{{end}}{{if .Inv.Notes}}<div class="label">Notes</div>{{.Inv.Notes}}{{end}}</div>
</div>{{end}}
<footer>Thank you for your business.</footer>
</div>
<button class="print" onclick="window.print()">Print / Save as PDF</button>
<script>if (window.self !== window.top) document.querySelector('.print').style.display = 'none';</script>
</body></html>`))

// InvoiceHTML is the invoice as a page to print: A4, clean, with a print
// button that is not printed.
func InvoiceHTML(inv ledger.Invoice, kw map[string][]string) string {
	st := ledger.Styles{}
	m := func(x float64) string { return st.Money(inv.Currency, x) }
	nice := func(d string) string {
		if t, err := time.Parse("2006-01-02", dateOnlyStr(d)); err == nil {
			return t.Format("2 January 2006")
		}
		return d
	}
	type line struct{ Description, Qty, Unit, Rate, Amount string }
	type tax struct{ Name, Text string }
	data := struct {
		Inv                                   ledger.Invoice
		Date, Due, Due0, Subtotal, Total, Discount, Paid string
		Lines                                 []line
		Taxes                                 []tax
		Payment                               string
		Accent                                template.CSS
		Logo                                  template.URL
	}{Inv: inv, Date: nice(inv.Date), Subtotal: m(inv.Subtotal), Total: m(inv.Total), Payment: strings.Join(kw["INVOICE_PAYMENT"], "\n")}
	if inv.Due != "" {
		data.Due = nice(inv.Due)
	}
	if inv.Paid != "" {
		data.Paid = nice(inv.Paid)
	}
	data.Due0 = m(inv.Total)
	if inv.Status == "paid" {
		data.Due0 = m(0)
	}
	if inv.Discount != 0 {
		data.Discount = m(inv.Subtotal * inv.Discount / 100)
	}
	if data.Inv.From == "" {
		data.Inv.From = strings.Join(kw["INVOICE_FROM"], "\n")
	}
	for _, l := range inv.Lines {
		data.Lines = append(data.Lines, line{l.Description, fmtQty(l.Qty), l.Unit, m(l.Rate), m(l.Amount)})
	}
	for _, x := range inv.Taxes {
		data.Taxes = append(data.Taxes, tax{fmt.Sprintf("%s %s%%", x.Name, fmtQty(x.Rate)), m(x.Amount)})
	}
	sets := invoiceSets()
	if cssColorRe.MatchString(sets.Accent) {
		data.Accent = template.CSS(sets.Accent)
	}
	if u, err := logoURL(sets.Logo); err == nil && u != "" {
		data.Logo = template.URL(u)
	}
	var b bytes.Buffer
	if err := invoiceTpl.Execute(&b, data); err != nil {
		return "<pre>" + template.HTMLEscapeString(err.Error()) + "</pre>"
	}
	return b.String()
}

func dateOnlyStr(s string) string {
	s = strings.TrimSpace(strings.Trim(s, "<>[]"))
	if len(s) >= 10 {
		return s[:10]
	}
	return s
}
