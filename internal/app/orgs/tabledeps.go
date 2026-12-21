package orgs

// Which tables read which: a formula's remote(name, ...) reads the table
// #+NAME:d name (in the formula's own file first, as remote() resolves it).
// GET /table/deps answers one table's neighbours both ways and the order to
// work its sources out in; POST /table/recalc-chain works them out in that
// order and then the table itself, writing each to its file.

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"sort"
	"strings"

	"github.com/ihdavids/orgs/internal/common"
)

var remoteNameRe = regexp.MustCompile(`remote\(\s*['"]?([A-Za-z][A-Za-z0-9_-]*)['"]?\s*,`)

// TableNode is one table in the dependency answer.
type TableNode struct {
	Filename string
	Id       int
	Name     string
	Heading  string
}

type TableDepsResult struct {
	Ok     bool
	Msg    string
	Table  TableNode
	Reads  []TableNode // what its formulas read directly
	ReadBy []TableNode // tables whose formulas read it
	// Every table it depends on, directly or not, sources first: the order
	// recalc-chain works them out in. A cycle is reported in Msg and cut.
	Chain []TableNode
	// Names its formulas read that no table has.
	Missing []string `json:",omitempty"`
}

type tableGraphNode struct {
	ref   *tableRef
	reads []string // remote names, in order, unique
}

func tableNodeOf(r *tableRef) TableNode {
	return TableNode{Filename: r.File.Filename, Id: r.Id, Name: r.Name, Heading: r.Heading()}
}

func tableKey(filename string, id int) string { return fmt.Sprintf("%s#%d", filename, id) }

// tableGraph is every table the server knows with the remote names its
// formulas read.
func tableGraph() map[string]*tableGraphNode {
	out := map[string]*tableGraphNode{}
	files := GetDb().GetFiles()
	sort.Strings(files)
	for _, name := range files {
		f := GetDb().GetFile(name)
		if f == nil {
			continue
		}
		var lines []string
		for _, ref := range collectFileTables(f) {
			if ref.Sec == nil && ref.Table.Formulas == nil {
				if lines == nil {
					lines, _ = readFileLines(f.Filename)
				}
				attachOrphanFormulas(ref.Table, lines)
			}
			n := &tableGraphNode{ref: ref}
			seen := map[string]bool{}
			for _, frml := range tableFormulaList(ref.Table) {
				for _, m := range remoteNameRe.FindAllStringSubmatch(frml, -1) {
					if !seen[m[1]] {
						seen[m[1]] = true
						n.reads = append(n.reads, m[1])
					}
				}
			}
			out[tableKey(f.Filename, ref.Id)] = n
		}
	}
	return out
}

// resolveRemote finds the table remote(name) means from a formula in file:
// that file's table of the name first, then the first elsewhere.
func resolveRemote(g map[string]*tableGraphNode, name, file string) *tableGraphNode {
	var first *tableGraphNode
	keys := make([]string, 0, len(g))
	for k := range g {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		n := g[k]
		if n.ref.Name != name {
			continue
		}
		if n.ref.File.Filename == file {
			return n
		}
		if first == nil {
			first = n
		}
	}
	return first
}

func TableDeps(filename string, id int) (TableDepsResult, error) {
	g := tableGraph()
	me, ok := g[tableKey(filename, id)]
	if !ok {
		if f := GetDb().GetFile(filename); f != nil {
			filename = f.Filename
			me, ok = g[tableKey(filename, id)]
		}
	}
	if !ok {
		return TableDepsResult{}, fmt.Errorf("no table %d in %s", id, filename)
	}
	res := TableDepsResult{Ok: true, Table: tableNodeOf(me.ref), Reads: []TableNode{}, ReadBy: []TableNode{}, Chain: []TableNode{}}
	for _, name := range me.reads {
		if n := resolveRemote(g, name, me.ref.File.Filename); n != nil {
			res.Reads = append(res.Reads, tableNodeOf(n.ref))
		} else {
			res.Missing = append(res.Missing, name)
		}
	}
	keys := make([]string, 0, len(g))
	for k := range g {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		n := g[k]
		for _, name := range n.reads {
			if r := resolveRemote(g, name, n.ref.File.Filename); r == me {
				res.ReadBy = append(res.ReadBy, tableNodeOf(n.ref))
				break
			}
		}
	}
	// Depth first, sources before the tables that read them.
	state := map[*tableGraphNode]int{} // 1 visiting, 2 done
	var cycle []string
	var visit func(n *tableGraphNode, path []string)
	visit = func(n *tableGraphNode, path []string) {
		if state[n] == 2 {
			return
		}
		if state[n] == 1 {
			if cycle == nil {
				cycle = append(append([]string{}, path...), n.ref.Name)
			}
			return
		}
		state[n] = 1
		for _, name := range n.reads {
			if d := resolveRemote(g, name, n.ref.File.Filename); d != nil {
				visit(d, append(path, n.ref.Name))
			}
		}
		state[n] = 2
		if n != me {
			res.Chain = append(res.Chain, tableNodeOf(n.ref))
		}
	}
	visit(me, nil)
	if cycle != nil {
		res.Msg = "these tables read each other round in a circle: " + strings.Join(cycle, " → ")
	}
	return res, nil
}

/* SDOC: API
* GET /table/deps — Which Tables A Table Reads And Is Read By
	=GET /table/deps?filename=/org/budget.org&id=0= answers the tables its
	formulas read through =remote(name, ...)= (=Reads=), the tables whose
	formulas read it (=ReadBy=), every table it depends on directly or not,
	sources first (=Chain=), and names it reads that no table has
	(=Missing=). A circle of tables reading each other is said in =Msg=.
EDOC */
func RequestTableDeps(w http.ResponseWriter, r *http.Request) {
	id := 0
	fmt.Sscanf(r.URL.Query().Get("id"), "%d", &id)
	res, err := TableDeps(strings.TrimSpace(r.URL.Query().Get("filename")), id)
	if err != nil {
		res = TableDepsResult{Msg: err.Error()}
	}
	dynJson(w, res)
}

/* SDOC: API
* POST /table/recalc-chain — Recalculate A Table And Everything It Reads
	={"Filename": "/org/budget.org", "Id": 0}= works out every table in the
	table's =Chain= (see =/table/deps=), sources first, then the table, and
	writes each to its file, as =/table/eval= does for one. It stops at the
	first table whose formulas fail and says which. *Response:* a
	=TableResult= holding the table as it now reads, =Msg= listing what was
	worked out.
EDOC */
func PostTableRecalcChain(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	var args common.TableEdit
	if err := json.Unmarshal(body, &args); err != nil {
		json.NewEncoder(w).Encode(common.TableResult{Ok: false, Msg: err.Error()})
		return
	}
	msg, err := RecalcChain(args.Filename, args.Id)
	ok := err == nil
	if err != nil {
		msg = err.Error()
	}
	ref, lines, lerr := loadTable(args.Filename, args.Id)
	if lerr != nil {
		json.NewEncoder(w).Encode(common.TableResult{Ok: false, Msg: lerr.Error()})
		return
	}
	json.NewEncoder(w).Encode(common.TableResult{Ok: ok, Msg: msg, Table: tableData(ref, lines)})
}

func RecalcChain(filename string, id int) (string, error) {
	deps, err := TableDeps(filename, id)
	if err != nil {
		return "", err
	}
	done := []string{}
	for _, n := range append(append([]TableNode{}, deps.Chain...), deps.Table) {
		if err := evalTable(n.Filename, n.Id); err != nil {
			label := n.Name
			if label == "" {
				label = fmt.Sprintf("table %d of %s", n.Id, n.Filename)
			}
			return "", fmt.Errorf("%s: %v (worked out before it: %s)", label, err, strings.Join(done, ", "))
		}
		label := n.Name
		if label == "" {
			label = "this table"
		}
		done = append(done, label)
	}
	msg := "worked out " + strings.Join(done, ", then ")
	if deps.Msg != "" {
		msg += " - " + deps.Msg
	}
	return msg, nil
}
