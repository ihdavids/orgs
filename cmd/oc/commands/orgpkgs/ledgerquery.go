package orgpkgs

// orgs ledger query and orgs ledger prices.

import (
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/ihdavids/orgs/cmd/oc/commands"
	"github.com/ihdavids/orgs/internal/common"
	"github.com/ihdavids/orgs/internal/common/ledger"
)

type ledgerQueryAnswer struct {
	Ok     bool
	Off    bool
	Msg    string
	Line   int
	Col    int
	Result *ledger.QueryResult
	Org    string
	Text   string
	Csv    string
	Ms     int
}

type ledgerSavedQuery struct {
	Name, Query, File, From string
	Line                    int
}

// query runs a query: the words, -saved NAME, or stdin when the words are
// "-". ls lists the saved ones; -save NAME keeps it.
func (self *Ledger) query(core *commands.Core, words []string) {
	if len(words) == 1 && (words[0] == "ls" || words[0] == "list" || words[0] == "saved") {
		self.queryList(core)
		return
	}
	if len(words) >= 2 && (words[0] == "rm" || words[0] == "delete") {
		self.querySave(core, words[1], "", true)
		return
	}
	text := strings.TrimSpace(strings.Join(words, " "))
	if text == "-" {
		b, err := io.ReadAll(os.Stdin)
		if err != nil {
			commands.Fail("%v", err)
		}
		text = strings.TrimSpace(string(b))
	}
	if text == "" && self.Saved != "" {
		text = "RUN " + quoteName(self.Saved)
	}
	if text == "" {
		commands.Fail("orgs ledger query \"SELECT account, sum(position) WHERE account ~ 'Expenses' GROUP BY 1 ORDER BY 2 DESC\"   (query ls: the saved ones)")
	}
	if self.Save != "" {
		self.querySave(core, self.Save, text, false)
	}
	if self.File != "" {
		j := self.localJournal()
		r, err := j.Query(text, time.Now())
		if err != nil {
			self.queryFail(text, err.Error(), 0, 0)
		}
		self.queryPrint(&ledgerQueryAnswer{Ok: true, Result: r, Org: strings.Join(r.OrgLines(j), "\n"), Text: r.Text(), Csv: r.CSV()})
		return
	}
	res, err := common.RestPost[ledgerQueryAnswer](&core.Rest, "ledger/query", map[string]string{"Query": text, "Source": self.Source, "Block": self.Block})
	if err != nil {
		commands.Fail("%v", err)
	}
	failIfOff(offAnswer{res.Ok || res.Line > 0, res.Off, res.Msg})
	if !res.Ok {
		self.queryFail(text, res.Msg, res.Line, res.Col)
	}
	self.queryPrint(&res)
}

func quoteName(n string) string {
	if strings.ContainsAny(n, " \t'") {
		return `"` + n + `"`
	}
	return n
}

// queryFail shows a mistake under the query, a caret at its place.
func (self *Ledger) queryFail(text, msg string, line, col int) {
	if commands.Machine() || line <= 0 || col <= 0 {
		commands.Fail("%s", msg)
	}
	lines := strings.Split(text, "\n")
	if line <= len(lines) {
		fmt.Fprintln(os.Stderr, "  "+lines[line-1])
		fmt.Fprintln(os.Stderr, "  "+strings.Repeat(" ", col-1)+commands.C("31")+"^"+commands.C("0"))
	}
	commands.Fail("%s", msg)
}

func (self *Ledger) queryPrint(res *ledgerQueryAnswer) {
	if commands.RenderOne(res.Result, nil) {
		return
	}
	switch {
	case self.Org:
		fmt.Println(res.Org)
	case self.Csv:
		fmt.Print(res.Csv)
	default:
		text := strings.TrimRight(res.Text, "\n")
		if commands.Colour() && res.Result != nil && res.Result.Kind == "select" {
			// The header and its rule, bold.
			ls := strings.SplitN(text, "\n", 3)
			if len(ls) >= 2 {
				ls[0] = commands.C("1") + ls[0] + commands.C("0")
				ls[1] = dim(ls[1])
				text = strings.Join(ls, "\n")
			}
		}
		fmt.Println(text)
		if res.Result != nil && res.Result.Kind == "select" && !commands.Machine() {
			fmt.Fprintln(os.Stderr, dim(fmt.Sprintf("%d rows", len(res.Result.Rows))))
		}
	}
}

func (self *Ledger) queryList(core *commands.Core) {
	res, err := commands.SendReceiveGetErr[struct {
		Ok      bool
		Off     bool
		Msg     string
		Queries []ledgerSavedQuery
	}](core, "ledger/queries", map[string]string{"source": self.Source})
	if err != nil {
		commands.Fail("%v", err)
	}
	failIfOff(offAnswer{res.Ok, res.Off, res.Msg})
	if commands.Render(res.Queries, nil) {
		return
	}
	if len(res.Queries) == 0 {
		fmt.Println("No saved queries. Keep one with: orgs ledger query \"SELECT …\" -save NAME")
		return
	}
	for _, q := range res.Queries {
		one := strings.Join(strings.Fields(q.Query), " ")
		fmt.Printf("%s  %s\n    %s\n", commands.C("1")+q.Name+commands.C("0"), dim(fmt.Sprintf("%s:%d", q.File, q.Line)), clipRunes(one, 100))
	}
}

func (self *Ledger) querySave(core *commands.Core, name, text string, del bool) {
	res, err := commands.SendReceivePostErr[map[string]interface{}, struct {
		Ok   bool
		Off  bool
		Msg  string
		Name string
		Line int
	}](core, "ledger/queries/save", &map[string]interface{}{"Name": name, "Query": text, "Delete": del})
	if err == commands.ErrDryRun {
		return
	}
	if err != nil {
		commands.Fail("%v", err)
	}
	failIfOff(offAnswer{res.Ok, res.Off, res.Msg})
	if del {
		fmt.Fprintf(os.Stderr, "Removed %s from %s\n", name, res.Name)
	} else {
		fmt.Fprintf(os.Stderr, "Saved as %s in %s:%d\n", name, res.Name, res.Line)
	}
}

// prices: fetch prices for what is held, from the configured sources only.
func (self *Ledger) prices(core *commands.Core, words []string) {
	if len(words) == 0 || (words[0] != "fetch" && words[0] != "get") {
		commands.Fail("orgs ledger prices fetch [-from DAY] [-end DAY] [-dry-run]   (sources: ledger.prices in the server's settings; to see prices: orgs ledger prices-report)")
	}
	req := map[string]interface{}{"Source": self.Source, "From": self.From, "To": self.End, "DryRun": commands.DryRun}
	res, err := common.RestPost[struct {
		Ok       bool
		Off      bool
		Msg      string
		Lines    []string
		Unmapped []string
		Skipped  int
		Errors   []string
		Name     string
		Included bool
		Wrote    int
	}](&core.Rest, "ledger/prices/fetch", req)
	if err != nil {
		commands.Fail("%v", err)
	}
	failIfOff(offAnswer{res.Ok, res.Off, res.Msg})
	if commands.RenderOne(res, nil) {
		return
	}
	for _, l := range res.Lines {
		fmt.Println(l)
	}
	for _, e := range res.Errors {
		fmt.Fprintln(os.Stderr, commands.C("31")+"✗ "+commands.C("0")+e)
	}
	if len(res.Unmapped) > 0 {
		fmt.Fprintf(os.Stderr, "Nothing says where to price %s: add them under ledger.prices.symbols, or `; price: yahoo:SYM` under their commodity line.\n", strings.Join(res.Unmapped, ", "))
	}
	switch {
	case len(res.Lines) == 0:
		fmt.Fprintf(os.Stderr, "No new prices (%d already in the books).\n", res.Skipped)
	case commands.DryRun:
		fmt.Fprintf(os.Stderr, "%d prices would go into %s.\n", len(res.Lines), res.Name)
	default:
		fmt.Fprintf(os.Stderr, "Wrote %d prices to %s.\n", res.Wrote, res.Name)
	}
	if len(res.Lines) > 0 && !res.Included {
		fmt.Fprintf(os.Stderr, "%s is not read by the books yet: include it from the main journal.\n", res.Name)
	}
}
