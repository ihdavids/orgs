package ledger

// Learning categories from the journal itself. Every transaction that
// moves money between a bank-like account and something else is an
// example: its words (payee, and the bank's description an import keeps
// as `desc`) and the direction and size of the money say which account it
// went to. A correction made at import is written into the journal like
// any other transaction, so it is learned the next time without a
// training store of its own.

import (
	"math"
	"sort"
	"strings"
)

// Classifier is a naive Bayes model of which account a bank line goes to.
type Classifier struct {
	accts   map[string]*classAcct
	vocab   map[string]bool
	total   int
	guesser *Guesser
}

type classAcct struct {
	docs  int
	words map[string]int
	n     int
}

// AccountGuess is one account a line could go to, with how likely.
type AccountGuess struct {
	Account string
	P       float64
}

// Learned is a line's best guesses: the payee to write and the accounts
// in order.
type Learned struct {
	Payee      string
	PayeeScore float64
	Accounts   []AccountGuess
}

// amountFeatures are words for the money: its direction, and its size
// on a rough log scale, so a $4 coffee and a $1,850 rent read apart.
func amountFeatures(x float64) []string {
	dir := "amt:out"
	if x > 0 {
		dir = "amt:in"
	}
	a := math.Abs(x)
	size := "amt:0"
	switch {
	case a >= 1000:
		size = "amt:1000"
	case a >= 200:
		size = "amt:200"
	case a >= 50:
		size = "amt:50"
	case a >= 10:
		size = "amt:10"
	}
	return []string{dir, size}
}

// NewClassifier learns from the journal.
func NewClassifier(j *Journal) *Classifier {
	c := &Classifier{accts: map[string]*classAcct{}, vocab: map[string]bool{}, guesser: NewGuesser(j)}
	for _, t := range j.Transactions {
		if t.Synthetic {
			continue
		}
		var money *Posting
		others := []*Posting{}
		for _, p := range t.Postings {
			if isMoneyAccount(p.Account) && money == nil {
				money = p
			} else if !isMoneyAccount(p.Account) {
				others = append(others, p)
			}
		}
		if money == nil || len(others) == 0 {
			continue
		}
		x, _ := money.Amount.Q.Float64()
		feats := append(words(t.Payee+" "+t.Tags["desc"]+" "+t.Tags["description"]), amountFeatures(x)...)
		// The posting with the most money is the one the line is about.
		best := others[0]
		for _, p := range others[1:] {
			if absOf(p) > absOf(best) {
				best = p
			}
		}
		ca := c.accts[best.Account]
		if ca == nil {
			ca = &classAcct{words: map[string]int{}}
			c.accts[best.Account] = ca
		}
		ca.docs++
		c.total++
		for _, w := range feats {
			ca.words[w]++
			ca.n++
			c.vocab[w] = true
		}
	}
	return c
}

// Predict is the accounts a bank line most likely goes to, best first,
// with probabilities that add to one across the accounts the journal has.
func (c *Classifier) Predict(desc string, amount float64) Learned {
	out := Learned{}
	if c.guesser != nil {
		g := c.guesser.Guess(desc)
		out.Payee, out.PayeeScore = g.Payee, g.Score
	}
	if c.total == 0 {
		return out
	}
	ws := words(desc)
	if len(ws) == 0 {
		return out
	}
	feats := append(ws, amountFeatures(amount)...)
	v := float64(len(c.vocab) + 1)
	type sc struct {
		a string
		l float64
	}
	scores := []sc{}
	known := false
	for _, w := range ws {
		if c.vocab[w] {
			known = true
		}
	}
	if !known {
		// Nothing it has seen: the amount alone says too little.
		return out
	}
	for a, ca := range c.accts {
		l := math.Log(float64(ca.docs) / float64(c.total))
		for _, w := range feats {
			l += math.Log((float64(ca.words[w]) + 0.5) / (float64(ca.n) + 0.5*v))
		}
		scores = append(scores, sc{a, l})
	}
	sort.Slice(scores, func(x, y int) bool {
		if scores[x].l != scores[y].l {
			return scores[x].l > scores[y].l
		}
		return scores[x].a < scores[y].a
	})
	maxL := scores[0].l
	sum := 0.0
	for _, s := range scores {
		sum += math.Exp(s.l - maxL)
	}
	p := map[string]float64{}
	for _, s := range scores {
		p[s.a] = math.Exp(s.l-maxL) / sum
	}
	// A payee recognised for sure brings its own history: where its lines
	// went before counts as much as the words do.
	if out.PayeeScore >= 0.5 && c.guesser != nil {
		if hist := c.guesser.accountsOf(out.Payee); len(hist) > 0 {
			n := 0
			for _, k := range hist {
				n += k
			}
			w := 0.5 * out.PayeeScore
			for a := range p {
				p[a] *= 1 - w
			}
			for a, k := range hist {
				p[a] += w * float64(k) / float64(n)
			}
		}
	}
	type pa struct {
		a string
		p float64
	}
	ranked := []pa{}
	for a, x := range p {
		ranked = append(ranked, pa{a, x})
	}
	sort.Slice(ranked, func(x, y int) bool {
		if ranked[x].p != ranked[y].p {
			return ranked[x].p > ranked[y].p
		}
		return ranked[x].a < ranked[y].a
	})
	for i, r := range ranked {
		if i >= 4 {
			break
		}
		out.Accounts = append(out.Accounts, AccountGuess{r.a, round2(r.p)})
	}
	return out
}

// absOf is the size of a posting's amount.
func absOf(p *Posting) float64 {
	if p.Amount.Q == nil {
		return 0
	}
	x, _ := p.Amount.Q.Float64()
	return math.Abs(x)
}

// RuleFor is an hledger rules block that sends lines like desc to an
// account (and names the payee), for "always do this": the words the line
// has that are most its own, as one case-insensitive pattern.
func RuleFor(desc, account, payee string) string {
	ws := []string{}
	for _, w := range words(desc) {
		if len(w) >= 3 && !strings.ContainsAny(w, "0123456789") {
			ws = append(ws, w)
		}
		if len(ws) == 2 {
			break
		}
	}
	pat := strings.Join(ws, ".*")
	if pat == "" {
		pat = regexpQuote(strings.TrimSpace(desc))
	}
	var b strings.Builder
	b.WriteString("if " + pat + "\n")
	b.WriteString("  account2 " + account + "\n")
	if payee != "" {
		b.WriteString("  description " + payee + "\n")
	}
	return b.String()
}

func regexpQuote(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `.`, `\.`, `*`, `\*`, `+`, `\+`, `?`, `\?`, `(`, `\(`, `)`, `\)`, `[`, `\[`, `]`, `\]`, `{`, `\{`, `}`, `\}`, `|`, `\|`, `^`, `\^`, `$`, `\$`)
	return r.Replace(s)
}

// RuleMatches says whether any `if` block of the rules matches a bank
// description (a block's %field patterns match it when the field is the
// description or payee).
func RuleMatches(r CsvRules, desc string) bool {
	for _, blk := range r.Ifs {
		for _, m := range blk.matchers {
			if (m.field == "" || m.field == "description" || m.field == "payee") && m.re.MatchString(desc) {
				return true
			}
		}
	}
	return false
}
