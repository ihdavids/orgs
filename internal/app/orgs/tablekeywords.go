package orgs

// The keyword lines right above a table (#+NAME:, #+PLOT:, #+COLFMT:,
// #+TBLVALID:, #+TBLSOURCE:, #+CAPTION: ...) are org's affiliated keywords:
// they belong to the table. GET /table answers them as TableData.Keywords so
// a client can read the ones it knows; POST /table with SetKeywords writes
// them back one line each, touching no other line.
//
// #+NAME: has its own field (Name/SetName) and #+TBLFM: lives under the
// table, so neither goes through here.

import (
	"regexp"
	"sort"
	"strings"

	"github.com/ihdavids/go-org/org"
	"github.com/ihdavids/orgs/internal/common"
)

var tableKeywordLineRe = regexp.MustCompile(`^\s*#\+([A-Za-z][A-Za-z0-9_]*):[ \t]?(.*)$`)

// The keys this may write: affiliated keyword names, upper case, never NAME
// or TBLFM.
var tableKeywordKeyRe = regexp.MustCompile(`^[A-Z][A-Z0-9_]*$`)

func tableKeywordWritable(key string) bool {
	return tableKeywordKeyRe.MatchString(key) && key != "NAME" && key != "TBLFM" && !strings.HasPrefix(key, "BEGIN") && !strings.HasPrefix(key, "END")
}

// tableKeywordsAbove reads the run of #+KEY: lines directly above row (the
// table's first line), keys upper-cased. A key written twice keeps its first
// value, as go-org's keyword lookup does.
func tableKeywordsAbove(lines []string, row int) map[string]string {
	out := map[string]string{}
	for r := row - 1; r >= 0 && r < len(lines); r-- {
		m := tableKeywordLineRe.FindStringSubmatch(lines[r])
		if m == nil {
			break
		}
		key := strings.ToUpper(m[1])
		if strings.HasPrefix(key, "BEGIN") || strings.HasPrefix(key, "END") {
			break
		}
		out[key] = strings.TrimRight(m[2], " \t")
	}
	return out
}

// setTableKeywords writes each key of kv as a line in the keyword run above
// the table that starts at row start: an existing line is replaced in place,
// a new one goes straight above the table (above its #+NAME:, which has to
// stay next to the table), and an empty value removes the line. It answers the new lines and where the table now starts.
func setTableKeywords(lines []string, start int, indent string, kv map[string]string) ([]string, int) {
	// Keys in a fixed order, so the lines a save adds are always written the
	// same way round.
	keys := make([]string, 0, len(kv))
	for k := range kv {
		keys = append(keys, strings.ToUpper(strings.TrimSpace(k)))
	}
	sort.Strings(keys)
	vals := map[string]string{}
	for k, v := range kv {
		vals[strings.ToUpper(strings.TrimSpace(k))] = strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(v, "\r", " "), "\n", " "))
	}
	for _, key := range keys {
		if !tableKeywordWritable(key) {
			continue
		}
		val := vals[key]
		at := -1
		for r := start - 1; r >= 0; r-- {
			m := tableKeywordLineRe.FindStringSubmatch(lines[r])
			if m == nil {
				break
			}
			if strings.ToUpper(m[1]) == key {
				at = r
				break
			}
		}
		line := indent + "#+" + key + ": " + val
		switch {
		case at >= 0 && val == "":
			lines = append(lines[:at], lines[at+1:]...)
			start--
		case at >= 0:
			lines[at] = line
		case val != "":
			// Above the run's #+NAME:: go-org gives the name to the element
			// right after it, so a keyword line between the two took the
			// table's name.
			at := start
			for r := start - 1; r >= 0 && tableKeywordLineRe.MatchString(lines[r]); r-- {
				if nameKeywordRe.MatchString(lines[r]) {
					at = r
					break
				}
			}
			lines = append(lines[:at], append([]string{line}, lines[at:]...)...)
			start++
		}
	}
	return lines, start
}

// repairTableNames gives a table the #+NAME: that go-org gave to a keyword
// line between the two. go-org names the element straight after #+NAME:, so
//
//	#+NAME: dose
//	#+PLOT: ind:1 deps:(2)
//	| ... |
//
// named the #+PLOT: line, and the table had no name: remote(dose, ...), a
// pivot's :source and the table list all missed it. The table keeps the
// lines between as Table.Keywords, so the keyword the name went to is found
// among them by its position.
func repairTableNames(doc *org.Document) {
	if doc == nil || len(doc.NamedNodes) == 0 {
		return
	}
	var tables []*org.Table
	for _, ref := range collectFileTables(&common.OrgFile{Doc: doc}) {
		tables = append(tables, ref.Table)
	}
	for name, node := range doc.NamedNodes {
		var pos org.Pos
		switch k := node.(type) {
		case org.Keyword:
			pos = k.Pos
		case *org.Keyword:
			pos = k.Pos
		default:
			continue
		}
		for _, t := range tables {
			for _, k := range t.Keywords {
				if k.Pos == pos {
					doc.NamedNodes[name] = t
				}
			}
		}
	}
}
