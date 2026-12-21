package orgs

import "testing"

func TestFitsAndSpark(t *testing.T) {
	tbl := evalOrgTable(t, `* Lab
| x | y    | note |
|---+------+------|
| 1 | 2.1  |      |
| 2 | 3.9  |      |
| 3 | 6.2  |      |
| 4 | 7.8  |      |
| 5 | n/a  |      |
|---+------+------|
|   |      |      |
|   |      |      |
#+TBLFM: @7$1=slope(@2$2..@6$2,@2$1..@6$1);%.3f::@7$2=intercept(@2$2..@6$2,@2$1..@6$1);%.3f::@7$3=rsq(@2$2..@6$2,@2$1..@6$1);%.4f::@8$1=correl(@2$1..@6$1,@2$2..@6$2);%.4f::@8$2=spark(@I..@II)::@8$3=forecast(6,@2$2..@6$2,@2$1..@6$1);%.2f
`)
	// The pairs are (1,2.1) (2,3.9) (3,6.2) (4,7.8): n/a is not a number,
	// so its row is left out (and is a blank in the sparkline).
	expectCells(t, tbl, map[string]string{
		"@7$1": "1.940",
		"@7$2": "0.150",
		"@7$3": "0.9957",
		"@8$1": "0.9978",
		"@8$3": "11.79",
	})
	if got := cell(tbl, 8, 2); got != "▂▄▆█" {
		t.Errorf("spark: %q", got)
	}
}
