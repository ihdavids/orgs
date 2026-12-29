package ledger

// What entry helpers suggest: the accounts, payees, commodities and tags a
// journal uses (most used and most recent first), the last transaction of
// a payee as a template, and a best guess at the account a bank's
// description belongs to, learned from what was written before.

import (
	"math/big"
	"regexp"
	"sort"
	"strings"
	"time"
)

// AccountInfo is an account and how it is used.
type AccountInfo struct {
	Name   string
	Count  int
	Last   string `json:",omitempty"` // YYYY-MM-DD
	Opened string `json:",omitempty"`
	Closed string `json:",omitempty"`
	// The commodities it holds.
	Commodities []string `json:",omitempty"`
	Balance     []Amt    `json:",omitempty"`
}

// PayeeInfo is a payee and how often and lately it was paid.
type PayeeInfo struct {
	Name  string
	Count int
	Last  string
	// The account its money mostly goes to or comes from (not the bank).
	Account string `json:",omitempty"`
	// What it last came to, for showing beside the name.
	Amount string `json:",omitempty"`
}

// Index is everything quick entry completes from.
type Index struct {
	Dialect     string
	Commodity   string
	Accounts    []AccountInfo
	Payees      []PayeeInfo
	Commodities []string
	Tags        []string
	Links       []string `json:",omitempty"`
	MetaKeys    []string `json:",omitempty"`
	// The main commodity's decimal mark ("." or ","), its decimals, and
	// where its symbol goes: what a client needs to show and read amounts
	// as the journal writes them.
	DecimalMark string
	Precision   int
	Prefix      bool
}

// BuildIndex reads a journal's names. now orders by recency.
func BuildIndex(j *Journal) Index {
	idx := Index{Dialect: j.Dialect, Commodity: MainCommodity(j), DecimalMark: ".", Precision: 2, Prefix: true}
	if st, ok := j.Styles[idx.Commodity]; ok {
		if st.Comma {
			idx.DecimalMark = ","
		}
		idx.Precision, idx.Prefix = st.Precision, st.Prefix
	}
	accts := map[string]*AccountInfo{}
	acctBal := map[string]Mixed{}
	get := func(a string) *AccountInfo {
		if ai, ok := accts[a]; ok {
			return ai
		}
		ai := &AccountInfo{Name: a}
		accts[a] = ai
		return ai
	}
	for _, a := range j.Accounts {
		get(a)
	}
	for a, d := range j.Opens {
		get(a).Opened = d.Format("2006-01-02")
	}
	for a, d := range j.Closes {
		get(a).Closed = d.Format("2006-01-02")
	}
	type payeeAcc struct {
		info  *PayeeInfo
		accts map[string]int
		last  *Transaction
	}
	payees := map[string]*payeeAcc{}
	tags, links, metas, coms := map[string]bool{}, map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, t := range j.Transactions {
		if t.Synthetic {
			continue
		}
		d := t.Date.Format("2006-01-02")
		for _, p := range t.Postings {
			ai := get(p.Account)
			ai.Count++
			if d > ai.Last {
				ai.Last = d
			}
			if acctBal[p.Account] == nil {
				acctBal[p.Account] = Mixed{}
			}
			acctBal[p.Account].AddAmount(p.Amount)
			coms[p.Amount.Commodity] = true
			for k, v := range p.Tags {
				if v != "" {
					metas[k] = true
				}
			}
		}
		for k, v := range t.Tags {
			if v == "" {
				tags[k] = true
			} else {
				metas[k] = true
			}
		}
		for _, l := range t.Links {
			links[l] = true
		}
		if t.Payee == "" {
			continue
		}
		key := strings.ToLower(t.Payee)
		pa := payees[key]
		if pa == nil {
			pa = &payeeAcc{info: &PayeeInfo{Name: t.Payee}, accts: map[string]int{}}
			payees[key] = pa
		}
		pa.info.Count++
		if d >= pa.info.Last {
			pa.info.Last, pa.last = d, t
			pa.info.Name = t.Payee
		}
		for _, p := range t.Postings {
			if !isMoneyAccount(p.Account) {
				pa.accts[p.Account]++
			}
		}
	}
	for c := range coms {
		if c != "" {
			idx.Commodities = append(idx.Commodities, c)
		}
	}
	for c := range j.Styles {
		if c != "" && !coms[c] {
			idx.Commodities = append(idx.Commodities, c)
		}
	}
	sort.Strings(idx.Commodities)
	for _, ai := range accts {
		if b := acctBal[ai.Name]; b != nil {
			ai.Balance = j.Styles.Amts(b)
			ai.Commodities = b.Commodities()
		}
		idx.Accounts = append(idx.Accounts, *ai)
	}
	sort.Slice(idx.Accounts, func(a, b int) bool {
		x, y := idx.Accounts[a], idx.Accounts[b]
		if x.Count != y.Count {
			return x.Count > y.Count
		}
		return x.Name < y.Name
	})
	for _, pa := range payees {
		pa.info.Account = bestKey(pa.accts)
		if pa.last != nil {
			for _, p := range pa.last.Postings {
				if p.Account == pa.info.Account || (pa.info.Account == "" && p.Amount.Q.Sign() > 0) {
					pa.info.Amount = j.Styles.Format(p.Amount.Commodity, p.Amount.Q)
					break
				}
			}
		}
		idx.Payees = append(idx.Payees, *pa.info)
	}
	sort.Slice(idx.Payees, func(a, b int) bool {
		x, y := idx.Payees[a], idx.Payees[b]
		if x.Last != y.Last {
			return x.Last > y.Last
		}
		return x.Name < y.Name
	})
	idx.Tags = keysOf(tags)
	idx.Links = keysOf(links)
	idx.MetaKeys = keysOf(metas)
	return idx
}

func keysOf(m map[string]bool) []string {
	out := []string{}
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func bestKey(m map[string]int) string {
	best, n := "", 0
	for k, c := range m {
		if c > n || (c == n && k < best) {
			best, n = k, c
		}
	}
	return best
}

// isMoneyAccount is an account money is paid from or into (a bank, a
// card, cash), as opposed to what it was for.
func isMoneyAccount(a string) bool {
	l := strings.ToLower(a)
	return strings.HasPrefix(l, "assets") || strings.HasPrefix(l, "liabilities") || strings.HasPrefix(l, "equity")
}

// Template is a payee's last transaction as a NewTxn dated d: quick entry
// fills its postings when the payee is picked, the way ledger xact and
// hledger add do.
func Template(j *Journal, payee string, d time.Time) (NewTxn, bool) {
	var last *Transaction
	key := strings.ToLower(strings.TrimSpace(payee))
	for _, t := range j.Transactions {
		if t.Synthetic || strings.ToLower(t.Payee) != key {
			continue
		}
		if last == nil || !t.Date.Before(last.Date) {
			last = t
		}
	}
	if last == nil {
		return NewTxn{}, false
	}
	nt := TxnOf(j, last, d)
	// What this one was about is not what the next one is.
	nt.Note, nt.Code, nt.Meta, nt.Links = "", "", nil, nil
	nt.Status = "*"
	// What it was for first, with the amount; the bank or card last, left
	// to balance - the order a person types it in (an import writes the
	// bank's line first).
	if len(nt.Postings) == 2 && len(last.Postings) == 2 {
		a, b := last.Postings[0], last.Postings[1]
		if isMoneyAccount(a.Account) && !isMoneyAccount(b.Account) {
			amt := b.Amount
			if b.Elided || b.Cost != nil {
				amt = a.Amount.Neg()
			}
			cat := nt.Postings[1]
			cat.Amount = amountText(j, amt, last.Dialect)
			cat.Price = ""
			money := nt.Postings[0]
			money.Amount, money.Price = "", ""
			nt.Postings = []NewPosting{cat, money}
		}
	}
	return nt, true
}

// TxnOf is a transaction as a NewTxn (amounts written in the journal's
// style), dated d when d is not zero.
func TxnOf(j *Journal, t *Transaction, d time.Time) NewTxn {
	if d.IsZero() {
		d = t.Date
	}
	nt := NewTxn{Date: d.Format("2006-01-02"), Payee: t.RawPayee, Narration: t.Narration, Code: t.Code, Status: t.Status, Links: t.Links}
	if t.Dialect != "beancount" {
		nt.Payee = t.Payee
		// A comment's `key: value` lines are metadata and its :tags: lines
		// are the tags: kept as such, so an edit writes them back as they
		// were rather than folding them into the note.
		note := []string{}
		for _, l := range strings.Split(t.Note, "\n") {
			l = strings.TrimSpace(l)
			switch {
			case l == "":
			case metaRe.MatchString(l):
				m := metaRe.FindStringSubmatch(l)
				if nt.Meta == nil {
					nt.Meta = map[string]string{}
				}
				nt.Meta[m[1]] = strings.TrimSpace(m[2])
			case tagOnlyRe.MatchString(l):
			default:
				note = append(note, tagListRe.ReplaceAllString(l, ""))
			}
		}
		nt.Note = strings.TrimSpace(strings.Join(note, " "))
	} else {
		for k, v := range t.Tags {
			if v != "" {
				if nt.Meta == nil {
					nt.Meta = map[string]string{}
				}
				nt.Meta[k] = v
			}
		}
	}
	for _, k := range sortedTagKeys(t.Tags) {
		if t.Tags[k] == "" {
			nt.Tags = append(nt.Tags, k)
		}
	}
	for _, p := range t.Postings {
		np := NewPosting{Account: p.Account, Status: p.Status}
		if t.Dialect == "beancount" {
			for k, v := range p.Tags {
				if v != "" {
					if np.Meta == nil {
						np.Meta = map[string]string{}
					}
					np.Meta[k] = v
				}
			}
		} else {
			np.Note = p.Note
		}
		if !p.Elided {
			if t.Dialect == "beancount" {
				np.Amount = formatFor(j.Styles, p.Amount, true)
			} else {
				np.Amount = j.Styles.Format(p.Amount.Commodity, p.Amount.Q)
			}
			if p.Cost != nil && p.Amount.Q.Sign() != 0 {
				unit := Amount{p.Cost.Commodity, new(big.Rat).Quo(new(big.Rat).Abs(p.Cost.Q), new(big.Rat).Abs(p.Amount.Q))}
				np.Price = j.Styles.Format(unit.Commodity, unit.Q)
			}
		}
		nt.Postings = append(nt.Postings, np)
	}
	return nt
}

func amountText(j *Journal, a Amount, dialect string) string {
	if dialect == "beancount" {
		return formatFor(j.Styles, a, true)
	}
	return j.Styles.Format(a.Commodity, a.Q)
}

func sortedTagKeys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

var tagOnlyRe = regexp.MustCompile(`^(:[^\s:]+)+:$`)

var wordRe = regexp.MustCompile(`[\p{L}]{3,}`)

// words is a description's distinctive words: lower case, three letters
// and more, no numbers (card numbers, store numbers, dates).
func words(s string) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, w := range wordRe.FindAllString(strings.ToLower(s), -1) {
		if !seen[w] && !noiseWords[w] {
			seen[w] = true
			out = append(out, w)
		}
	}
	return out
}

var noiseWords = map[string]bool{"the": true, "and": true, "pos": true, "purchase": true, "debit": true, "credit": true, "visa": true,
	"interac": true, "payment": true, "online": true, "www": true, "com": true, "inc": true, "ltd": true, "card": true, "transaction": true}

// Guess is the payee and account a bank's description most likely is,
// from the transactions already written: the payee whose words (and whose
// earlier imported descriptions, kept as a `desc` tag) share the most with
// it, and that payee's usual account. Score is how sure, 0 to 1.
type Guess struct {
	Payee   string
	Account string
	Score   float64
}

// Guesser answers Guess quickly for many descriptions.
type Guesser struct {
	payees []guessPayee
}

type guessPayee struct {
	name  string
	words map[string]bool
	accts map[string]int
	count int
}

func NewGuesser(j *Journal) *Guesser {
	by := map[string]*guessPayee{}
	for _, t := range j.Transactions {
		if t.Synthetic || t.Payee == "" {
			continue
		}
		k := strings.ToLower(t.Payee)
		gp := by[k]
		if gp == nil {
			gp = &guessPayee{name: t.Payee, words: map[string]bool{}, accts: map[string]int{}}
			by[k] = gp
		}
		gp.count++
		for _, w := range words(t.Payee + " " + t.Tags["desc"] + " " + t.Tags["description"]) {
			gp.words[w] = true
		}
		for _, p := range t.Postings {
			if !isMoneyAccount(p.Account) {
				gp.accts[p.Account]++
			}
		}
	}
	g := &Guesser{}
	for _, gp := range by {
		g.payees = append(g.payees, *gp)
	}
	sort.Slice(g.payees, func(a, b int) bool { return g.payees[a].name < g.payees[b].name })
	return g
}

// accountsOf is how often a payee's lines went to each account.
func (g *Guesser) accountsOf(payee string) map[string]int {
	for _, gp := range g.payees {
		if strings.EqualFold(gp.name, payee) {
			return gp.accts
		}
	}
	return nil
}

func (g *Guesser) Guess(desc string) Guess {
	ws := words(desc)
	if len(ws) == 0 {
		return Guess{}
	}
	best := Guess{}
	bestCount := 0
	for _, gp := range g.payees {
		hit := 0
		for _, w := range ws {
			if gp.words[w] {
				hit++
			}
		}
		if hit == 0 {
			continue
		}
		score := float64(hit) / float64(len(ws))
		if score > best.Score || (score == best.Score && gp.count > bestCount) {
			best = Guess{Payee: gp.name, Account: bestKey(gp.accts), Score: score}
			bestCount = gp.count
		}
	}
	return best
}

// MatchAccounts ranks account names against what a person typed for one:
// `ex:gro`, `ex gro` and `groc` all find Expenses:Groceries. Each word
// must start (or, scoring less, be inside) one of the account's parts, in
// order. names comes most used first, which breaks ties.
func MatchAccounts(query string, names []string) []string {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return append([]string{}, names...)
	}
	parts := strings.FieldsFunc(q, func(r rune) bool { return r == ':' || r == ' ' })
	type hit struct {
		name  string
		score int
		order int
	}
	hits := []hit{}
	for i, n := range names {
		ln := strings.ToLower(n)
		if ln == q {
			hits = append(hits, hit{n, 1000, i})
			continue
		}
		segs := strings.Split(ln, ":")
		score, at := 0, 0
		ok := true
		for _, p := range parts {
			found := false
			for ; at < len(segs); at++ {
				switch {
				case segs[at] == p:
					score += 4
					found = true
				case strings.HasPrefix(segs[at], p):
					score += 3
					found = true
				case strings.Contains(segs[at], p):
					score++
					found = true
				}
				if found {
					at++
					break
				}
			}
			if !found {
				ok = false
				break
			}
		}
		if !ok {
			continue
		}
		// The last word on the account's own last part reads best.
		if strings.HasPrefix(segs[len(segs)-1], parts[len(parts)-1]) {
			score += 2
		}
		hits = append(hits, hit{n, score, i})
	}
	sort.SliceStable(hits, func(a, b int) bool {
		if hits[a].score != hits[b].score {
			return hits[a].score > hits[b].score
		}
		return hits[a].order < hits[b].order
	})
	out := []string{}
	for _, h := range hits {
		out = append(out, h.name)
	}
	return out
}
