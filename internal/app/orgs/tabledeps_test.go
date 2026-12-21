package orgs

import (
	"strings"
	"testing"
)

func TestTableDepsAndChain(t *testing.T) {
	paths := loadOrg(t, map[string]string{
		"rates.org": "* Rates\n#+NAME: rates\n| item | rate |\n|------+------|\n| tea  |    2 |\n| cake |    3 |\n",
		"costs.org": "* Costs\n#+NAME: costs\n| item | n | cost |\n|------+---+------|\n| tea  | 4 |      |\n| cake | 1 |      |\n#+TBLFM: $3=$2*remote(rates,@@#$2)\n" +
			"* Total\n#+NAME: total\n| sum |\n|-----|\n|     |\n#+TBLFM: @2$1=vsum(remote(costs,@2$3..@>$3))\n",
	})
	deps, err := TableDeps(paths["costs.org"], 1)
	if err != nil {
		t.Fatal(err)
	}
	names := func(ns []TableNode) string {
		out := []string{}
		for _, n := range ns {
			out = append(out, n.Name)
		}
		return strings.Join(out, ",")
	}
	if deps.Table.Name != "total" || names(deps.Reads) != "costs" || names(deps.Chain) != "rates,costs" || names(deps.ReadBy) != "" {
		t.Fatalf("total: %+v", deps)
	}
	d2, _ := TableDeps(paths["costs.org"], 0)
	if names(d2.ReadBy) != "total" || names(d2.Reads) != "rates" {
		t.Fatalf("costs: %+v", d2)
	}
	msg, err := RecalcChain(paths["costs.org"], 1)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(msg, "rates, then costs, then total") {
		t.Errorf("msg %q", msg)
	}
	got := strings.ReplaceAll(readOrg(t, paths["costs.org"]), " ", "")
	if !strings.Contains(got, "|tea|4|8|") || !strings.Contains(got, "|11|") {
		t.Errorf("chain not worked out:\n%s", got)
	}
}
