package orgs

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ihdavids/orgs/internal/common"
)

const ledgerQueryBook = `2026/01/05 * Buy
    Assets:Broker   10 ABC @ $100
    Assets:Bank

2026/02/05 * Buy
    Assets:Broker   10 ABC @ $150
    Assets:Bank

2026/03/05 * Sell
    Assets:Broker   -5 ABC @ $160
    Assets:Bank     $800
    Income:Gains

2026/03/10 * Safeway
    Expenses:Food   $52.10
    Assets:Bank
`

func TestLedgerQueryEndpointsBlocksAndGains(t *testing.T) {
	paths := ledgerOn(t, map[string]string{"notes.org": "#+TITLE: Notes\n\n* Questions\n#+NAME: food\n#+BEGIN_SRC bql\nSELECT account, sum(position) WHERE account ~ 'Food' GROUP BY account\n#+END_SRC\n\n#+BEGIN: ledger :report query :query \"SELECT payee, position WHERE account ~ 'Food'\"\n#+END:\n"})
	dir := filepath.Dir(paths["notes.org"])
	os.WriteFile(filepath.Join(dir, "book.ledger"), []byte(ledgerQueryBook), 0644)

	// The endpoint, and a mistake with its place.
	ans := ledgerPost(t, RequestLedgerQuery, map[string]interface{}{"Query": "SELECT account, sum(position) WHERE account ~ 'Food' GROUP BY account"})
	if ans["Ok"] != true || !strings.Contains(ans["Org"].(string), "Expenses:Food") || !strings.Contains(ans["Org"].(string), "$52.10") {
		t.Fatalf("%v", ans)
	}
	ans = ledgerPost(t, RequestLedgerQuery, map[string]interface{}{"Query": "SELECT acount"})
	if ans["Ok"] != false || ans["Col"] == nil || !strings.Contains(ans["Msg"].(string), "account") {
		t.Errorf("mistake: %v", ans)
	}
	w := httptest.NewRecorder()
	RequestLedgerQueryComplete(w, httptest.NewRequest("GET", "/?q=SELECT%20acc&cursor=10", nil))
	if !strings.Contains(w.Body.String(), `"account"`) {
		t.Errorf("complete: %s", w.Body.String())
	}

	// Saved: the org block is found; save, replace, run by name, delete.
	w = httptest.NewRecorder()
	RequestLedgerQueries(w, httptest.NewRequest("GET", "/", nil))
	if !strings.Contains(w.Body.String(), `"Name":"food"`) {
		t.Errorf("queries: %s", w.Body.String())
	}
	ans = ledgerPost(t, PostLedgerQuerySave, map[string]interface{}{"Name": "big", "Query": "SELECT date, payee, position WHERE number > 100", "About": "large lines"})
	if ans["Ok"] != true {
		t.Fatalf("%v", ans)
	}
	ans = ledgerPost(t, PostLedgerQuerySave, map[string]interface{}{"Name": "big", "Query": "SELECT date, payee WHERE number > 100"})
	q := readText(t, filepath.Join(dir, "queries.org"))
	if strings.Count(q, "#+NAME: big") != 1 || !strings.Contains(q, "SELECT date, payee WHERE number > 100\n#+END_SRC") || !strings.Contains(q, "large lines") {
		t.Errorf("replace:\n%s", q)
	}
	if ans := ledgerPost(t, RequestLedgerQuery, map[string]interface{}{"Query": "RUN big"}); ans["Ok"] != true {
		t.Errorf("run by name: %v", ans)
	}
	if ans := ledgerPost(t, PostLedgerQuerySave, map[string]interface{}{"Name": "bad", "Query": "SELEC x"}); ans["Ok"] != false {
		t.Errorf("a query that does not read was saved: %v", ans)
	}
	ledgerPost(t, PostLedgerQuerySave, map[string]interface{}{"Name": "big", "Delete": true})
	if q := readText(t, filepath.Join(dir, "queries.org")); strings.Contains(q, "big") {
		t.Errorf("delete:\n%s", q)
	}

	// The bql block runs in place; the dynamic block fills.
	babelOn(t, nil)
	res := ExecBabel(&common.BabelExec{Filename: paths["notes.org"], Line: 4})
	if !res.Ok {
		t.Fatalf("exec: %+v", res)
	}
	if got := readOrg(t, paths["notes.org"]); !strings.Contains(got, "#+RESULTS: food\n| account") || !strings.Contains(got, "Expenses:Food") {
		t.Errorf("bql block:\n%s", got)
	}
	if _, err := refreshDynBlocks(paths["notes.org"], func(dynBlock) bool { return true }); err != nil {
		t.Fatal(err)
	}
	if got := readOrg(t, paths["notes.org"]); !strings.Contains(got, "| Safeway") {
		t.Errorf("query block:\n%s", got)
	}

	// Gains, FIFO: 5 of the $100 lot sold at $160.
	if org, _ := reportGet(t, "gains", "period=2026")["Org"].(string); !strings.Contains(org, "$300.00") {
		t.Errorf("gains:\n%s", org)
	}
	if org, _ := reportGet(t, "gains", "period=2026&method=hifo")["Org"].(string); !strings.Contains(org, "$50.00") {
		t.Errorf("gains hifo:\n%s", org)
	}

	// No sources: nothing is fetched, and it says how to name some.
	if ans := ledgerPost(t, PostLedgerPricesFetch, map[string]interface{}{"DryRun": true}); ans["Ok"] != false || !strings.Contains(ans["Msg"].(string), "nothing is fetched") {
		t.Errorf("prices: %v", ans)
	}
}
