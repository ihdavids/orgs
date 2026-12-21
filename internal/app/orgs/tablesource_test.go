package orgs

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ihdavids/orgs/internal/common/xlsx"
)

func TestTableSource(t *testing.T) {
	paths := loadOrg(t, map[string]string{
		"lab.org": "* Lab\nBefore.\n#+TBLSOURCE: readings.csv\n| old | x | twice |\n|-----+---+-------|\n| 1 | 2 |       |\n#+TBLFM: $3=$2*2\nAfter.\n",
	})
	p := paths["lab.org"]
	dir := filepath.Dir(p)
	if err := os.WriteFile(filepath.Join(dir, "readings.csv"), []byte("day,value\nmon,3\ntue,5\n\n"), 0644); err != nil {
		t.Fatal(err)
	}
	changed, err := fillTableFromSource(p, 0)
	if err != nil || !changed {
		t.Fatalf("fill: %v %v", changed, err)
	}
	got := strings.ReplaceAll(readOrg(t, p), " ", "")
	for _, want := range []string{"Before.\n#+TBLSOURCE:readings.csv\n|day|value||", "|mon|3|6|", "|tue|5|10|", "#+TBLFM:$3=$2*2\nAfter."} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in\n%s", want, readOrg(t, p))
		}
	}
	// The same again changes nothing.
	if changed, err := fillTableFromSource(p, 0); err != nil || changed {
		t.Fatalf("refill: %v %v", changed, err)
	}
	// The watcher: the first look notes the time, a newer file fills.
	syncTableSources()
	data, _ := xlsx.Write([][]string{{"day", "value"}, {"wed", "7"}}, "S", true)
	os.Remove(filepath.Join(dir, "readings.csv"))
	os.WriteFile(filepath.Join(dir, "readings.csv"), []byte("day,value\nwed,7\n"), 0644)
	future := time.Now().Add(time.Minute)
	os.Chtimes(filepath.Join(dir, "readings.csv"), future, future)
	syncTableSources()
	if got := strings.ReplaceAll(readOrg(t, p), " ", ""); !strings.Contains(got, "|wed|7|14|") || strings.Contains(got, "mon") {
		t.Fatalf("watcher did not fill:\n%s", readOrg(t, p))
	}
	// An xlsx source, header off.
	os.WriteFile(filepath.Join(dir, "book.xlsx"), data, 0644)
	lines := strings.Replace(readOrg(t, p), "#+TBLSOURCE: readings.csv", "#+TBLSOURCE: book.xlsx :header nil", 1)
	os.WriteFile(p, []byte(lines+"\n"), 0644)
	GetDb().ReloadFile(p)
	if _, err := fillTableFromSource(p, 0); err != nil {
		t.Fatal(err)
	}
	if got := strings.ReplaceAll(readOrg(t, p), " ", ""); !strings.Contains(got, "|day|value|0|\n|wed|7|14|") {
		t.Fatalf("xlsx:\n%s", readOrg(t, p))
	}
}

func TestParseTableSource(t *testing.T) {
	s, _ := parseTableSource(`"My Data/x.xlsx" :sheet "Q 1" :header nil`)
	if s.Path != "My Data/x.xlsx" || s.Sheet != "Q 1" || s.Header {
		t.Fatalf("%+v", s)
	}
	s, _ = parseTableSource(`a.csv :sep ";"`)
	if s.Path != "a.csv" || s.Sep != ";" || !s.Header {
		t.Fatalf("%+v", s)
	}
}
