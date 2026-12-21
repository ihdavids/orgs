package orgs

/* SDOC: Tables
* A table read from a file

	A =#+TBLSOURCE:= line above a table fills it from a csv, tsv or .xlsx file
	and fills it again whenever that file changes:

	#+BEGIN_EXAMPLE
	#+TBLSOURCE: data/readings.csv
	#+TBLSOURCE: ~/Downloads/budget.xlsx :sheet "Q1" :header nil
	#+TBLSOURCE: export.txt :sep ";"
	#+END_EXAMPLE

	The path is read from the org file's folder (then its org directory, then
	the others, as a link is). =:header nil= takes the first row as data, not
	a header with a rule under it; =:sep= gives the separator when guessing
	from the first line would get it wrong; =:sheet= picks a workbook's sheet.

	Columns the file does not have stay: a table with =#+TBLFM:= column
	formulas to the right of the file's columns keeps them, and they are
	worked out again after every fill. The lines above and below the table
	are never touched.

	The server looks at every source every 15 seconds and fills a table when
	its file is newer than the last fill; =POST /table/source= fills one now.
EDOC */

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/ihdavids/orgs/internal/common"
	"github.com/ihdavids/orgs/internal/common/xlsx"
)

type tableSourceSpec struct {
	Path   string
	Sheet  string
	Sep    string
	Header bool
}

func parseTableSource(v string) (tableSourceSpec, error) {
	v = strings.TrimSpace(v)
	spec := tableSourceSpec{Header: true}
	if v == "" {
		return spec, fmt.Errorf("#+TBLSOURCE: names no file")
	}
	file := v
	rest := ""
	if v[0] == '"' {
		if end := strings.Index(v[1:], "\""); end >= 0 {
			file, rest = v[1:end+1], v[end+2:]
		}
	} else if i := strings.Index(v, " :"); i >= 0 {
		file, rest = v[:i], v[i:]
	}
	spec.Path = strings.TrimSpace(file)
	p := parseDynParams(rest)
	spec.Sheet = unquote(p["sheet"])
	spec.Sep = unquote(p["sep"])
	if h, ok := p["header"]; ok && (h == "nil" || h == "no" || h == "f") {
		spec.Header = false
	}
	return spec, nil
}

// tableSourcePath is the file a #+TBLSOURCE: names, from the org file it is in.
func tableSourcePath(orgFile, name string) string {
	if strings.HasPrefix(name, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, name[2:])
		}
	}
	if filepath.IsAbs(name) {
		return name
	}
	if p := common.ResolveFromFile(Conf().Server.OrgDirs, orgFile, name); p != "" {
		return p
	}
	return filepath.Join(filepath.Dir(orgFile), name)
}

func readTableSource(path string, spec tableSourceSpec) ([][]string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("cannot read %s: %v", path, err)
	}
	var rows [][]string
	if strings.EqualFold(filepath.Ext(path), ".xlsx") || (len(data) > 2 && data[0] == 'P' && data[1] == 'K') {
		if rows, err = xlsx.Read(data, spec.Sheet); err != nil {
			return nil, err
		}
		for _, row := range rows {
			for i, c := range row {
				row[i] = cellText(strings.ReplaceAll(strings.ReplaceAll(c, "\r", ""), "\n", " "))
			}
		}
	} else {
		sep := spec.Sep
		if sep == "" && strings.EqualFold(filepath.Ext(path), ".tsv") {
			sep = "\t"
		}
		if rows, err = csvRows(string(data), sep); err != nil {
			return nil, err
		}
	}
	// Blank lines at the end of a file are not rows.
	for len(rows) > 0 && strings.Join(rows[len(rows)-1], "") == "" {
		rows = rows[:len(rows)-1]
	}
	if len(rows) == 0 {
		return nil, fmt.Errorf("%s holds nothing", path)
	}
	return rows, nil
}

// fillTableFromSource writes the source's rows into table id of filename.
// It answers whether the file changed.
func fillTableFromSource(filename string, id int) (bool, error) {
	ref, lines, err := loadTable(filename, id)
	if err != nil {
		return false, err
	}
	kw := tableKeywordsAbove(lines, ref.Table.Pos.Row)
	src, ok := kw["TBLSOURCE"]
	if !ok {
		return false, fmt.Errorf("the table has no #+TBLSOURCE: line")
	}
	spec, err := parseTableSource(src)
	if err != nil {
		return false, err
	}
	path := tableSourcePath(ref.File.Filename, spec.Path)
	rows, err := readTableSource(path, spec)
	if err != nil {
		return false, err
	}
	// Keep the table's own extra columns (computed ones) as empty cells for
	// the formulas to fill.
	width := len(ref.Table.ColumnInfos)
	table := [][]string{}
	for i, r := range rows {
		for len(r) < width {
			r = append(r, "")
		}
		table = append(table, r)
		if i == 0 && spec.Header && len(rows) > 1 {
			table = append(table, nil)
		}
	}
	indent := leadingWhitespace(lines[ref.Table.Pos.Row])
	fresh := orgTableLines(table)
	for i := range fresh {
		fresh[i] = indent + fresh[i]
	}
	start := ref.Table.Pos.Row
	end := start + len(ref.Table.Rows) // the first line after the rows (a #+TBLFM: or anything)
	if sameSourceRows(tableRows(ref.Table), table) {
		markTableSourceSeen(ref.File.Filename, id, path)
		return false, nil
	}
	next := append(append(append([]string{}, lines[:start]...), fresh...), lines[end:]...)
	if err := writeLines(ref.File.Filename, next); err != nil {
		return false, err
	}
	markTableSourceSeen(ref.File.Filename, id, path)
	if ref2, _, err := loadTable(filename, id); err == nil && ref2.Table.Formulas != nil {
		if err := evalTable(filename, id); err != nil {
			return true, fmt.Errorf("filled from %s, but its formulas failed: %v", filepath.Base(path), err)
		}
	}
	return true, nil
}

// sameSourceRows is whether a table already holds the source: the same rules
// in the same places and the same cells in the source's columns. Columns past
// the source's are the table's own (formulas fill them) and do not count.
func sameSourceRows(have []common.TableRow, want [][]string) bool {
	if len(have) != len(want) {
		return false
	}
	for i, w := range want {
		if (w == nil) != (have[i].Kind == "sep") {
			return false
		}
		if w == nil {
			continue
		}
		srcWidth := 0
		for j, c := range w {
			if c != "" {
				srcWidth = j + 1
			}
		}
		for j := 0; j < srcWidth; j++ {
			h := ""
			if j < len(have[i].Cells) {
				h = strings.TrimSpace(have[i].Cells[j])
			}
			if h != strings.TrimSpace(w[j]) {
				return false
			}
		}
	}
	return true
}

// When each source was last filled from, by org file and table.
var tableSourceSeen = struct {
	sync.Mutex
	at map[string]time.Time
}{at: map[string]time.Time{}}

func markTableSourceSeen(file string, id int, path string) {
	st, err := os.Stat(path)
	if err != nil {
		return
	}
	tableSourceSeen.Lock()
	tableSourceSeen.at[tableKey(file, id)+"|"+path] = st.ModTime()
	tableSourceSeen.Unlock()
}

// syncTableSources fills every table whose source changed since it was last
// filled (or has never been, this run). Errors go to stderr.
func syncTableSources() {
	files := GetDb().GetFiles()
	for _, name := range files {
		f := GetDb().GetFile(name)
		if f == nil {
			continue
		}
		var lines []string
		for _, ref := range collectFileTables(f) {
			if lines == nil {
				var err error
				if lines, err = readFileLines(f.Filename); err != nil {
					break
				}
			}
			if ref.Table.Pos.Row >= len(lines) {
				continue
			}
			src, ok := tableKeywordsAbove(lines, ref.Table.Pos.Row)["TBLSOURCE"]
			if !ok {
				continue
			}
			spec, err := parseTableSource(src)
			if err != nil {
				continue
			}
			path := tableSourcePath(f.Filename, spec.Path)
			st, err := os.Stat(path)
			if err != nil {
				continue
			}
			tableSourceSeen.Lock()
			seen, was := tableSourceSeen.at[tableKey(f.Filename, ref.Id)+"|"+path]
			tableSourceSeen.Unlock()
			if was && !st.ModTime().After(seen) {
				continue
			}
			if !was {
				// The first look this run only notes the time: a server
				// starting is not a reason to rewrite every linked table.
				markTableSourceSeen(f.Filename, ref.Id, path)
				continue
			}
			if changed, err := fillTableFromSource(f.Filename, ref.Id); err != nil {
				fmt.Fprintf(os.Stderr, "TBLSOURCE: %s table %d: %v\n", f.Filename, ref.Id, err)
			} else if changed {
				fmt.Fprintf(os.Stderr, "TBLSOURCE: filled %s table %d from %s\n", f.Filename, ref.Id, path)
			}
			// The file was rewritten: its tables moved, look again next tick.
			break
		}
	}
}

var tableSourceOnce sync.Once

// startTableSources watches linked tables' files, every 15 seconds.
func startTableSources() {
	tableSourceOnce.Do(func() {
		go func() {
			tick := time.NewTicker(15 * time.Second)
			defer tick.Stop()
			for range tick.C {
				func() {
					defer func() {
						if r := recover(); r != nil {
							fmt.Fprintf(os.Stderr, "TBLSOURCE: %v\n", r)
						}
					}()
					syncTableSources()
				}()
			}
		}()
	})
}

/* SDOC: API
* POST /table/source — Fill A Table From Its File Now
	={"Filename": "/org/lab.org", "Id": 0}= reads the file the table's
	=#+TBLSOURCE:= line names and writes its rows into the table (see A table
	read from a file), then works out the table's formulas. *Response:* a
	=TableResult= holding the table as it now reads; =Msg= says when nothing
	had changed.
EDOC */
func PostTableSource(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	var args common.TableEdit
	if err := json.Unmarshal(body, &args); err != nil {
		json.NewEncoder(w).Encode(common.TableResult{Ok: false, Msg: err.Error()})
		return
	}
	changed, err := fillTableFromSource(args.Filename, args.Id)
	msg := ""
	if err != nil {
		msg = err.Error()
	} else if !changed {
		msg = "the table already holds what the file does"
	}
	ref, lines, lerr := loadTable(args.Filename, args.Id)
	if lerr != nil {
		json.NewEncoder(w).Encode(common.TableResult{Ok: false, Msg: lerr.Error()})
		return
	}
	json.NewEncoder(w).Encode(common.TableResult{Ok: err == nil, Msg: msg, Table: tableData(ref, lines)})
}

/* SDOC: API
* GET /table/download — A Table As A Csv Or Xlsx File
	=GET /table/download?filename=/org/lab.org&id=0&format=xlsx= answers the
	table's rows (rules left out) as a file to save: =csv= (the default) or
	=xlsx= (one sheet named after the table, its header bold and frozen when
	the table has one). Cells are written as they read in the file.
EDOC */
func RequestTableDownload(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	id := 0
	fmt.Sscanf(q.Get("id"), "%d", &id)
	ref, _, err := loadTable(strings.TrimSpace(q.Get("filename")), id)
	if err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	rows := [][]string{}
	header := false
	for i, row := range tableRows(ref.Table) {
		if row.Kind == "sep" {
			if i == 1 {
				header = true
			}
			continue
		}
		cells := make([]string, len(row.Cells))
		for j, c := range row.Cells {
			cells[j] = strings.TrimSpace(c)
		}
		rows = append(rows, cells)
	}
	base := ref.Name
	if base == "" {
		base = strings.TrimSuffix(filepath.Base(ref.File.Filename), filepath.Ext(ref.File.Filename)) + fmt.Sprintf("-table%d", id+1)
	}
	switch strings.ToLower(q.Get("format")) {
	case "xlsx":
		data, err := xlsx.Write(rows, base, header)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename=%q`, base+".xlsx"))
		w.Write(data)
	default:
		var b strings.Builder
		for _, row := range rows {
			for j, c := range row {
				if j > 0 {
					b.WriteByte(',')
				}
				if strings.ContainsAny(c, ",\"\n") {
					c = `"` + strings.ReplaceAll(c, `"`, `""`) + `"`
				}
				b.WriteString(c)
			}
			b.WriteString("\r\n")
		}
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename=%q`, base+".csv"))
		w.Write([]byte(b.String()))
	}
}
