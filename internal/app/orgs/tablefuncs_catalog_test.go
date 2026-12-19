package orgs

import "testing"

// The catalog an editor completes from says exactly what the evaluator runs:
// a function added to `functions` needs a line in tableFuncCatalog, and a
// name there has to be callable.
func TestTableFuncCatalog(t *testing.T) {
	seen := map[string]bool{}
	for _, f := range tableFuncCatalog {
		if seen[f.Name] {
			t.Errorf("%s is in the catalog twice", f.Name)
		}
		seen[f.Name] = true
		if f.Doc == "" || f.Group == "" {
			t.Errorf("%s has no doc or group", f.Name)
		}
		if _, ok := functions[f.Name]; !ok && f.Name != "remote" {
			t.Errorf("%s is in the catalog but not a table function", f.Name)
		}
	}
	for name := range functions {
		if !seen[name] {
			t.Errorf("table function %s has no entry in tableFuncCatalog", name)
		}
	}
	for s, n := range spreadsheetFuncNames {
		if !seen[n] {
			t.Errorf("spreadsheet name %s means %s, which is not in the catalog", s, n)
		}
	}
}
