package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"os"
	"sort"
	"strings"
	"time"
)

type Timing struct {
	Name string
	// One number, for the things measured once (loading).
	Ms float64 `json:",omitempty"`
	// The first request after the files loaded; the median of the runs once
	// warm; the median of the runs each made straight after an edit to
	// another file.
	FirstMs     float64 `json:",omitempty"`
	WarmMs      float64 `json:",omitempty"`
	AfterEditMs float64 `json:",omitempty"`
	Bytes       int     `json:",omitempty"`
}

type Memory struct {
	HeapMB      float64
	SysMB       float64
	FootprintMB float64 `json:",omitempty"`
}

type Results struct {
	When        string
	Commit      string
	Files       int
	Headings    int
	Seed        int64
	LoadedFiles int
	Load        Timing
	Reads       []Timing
	Edits       []Timing
	Memory      Memory
}

type bench struct {
	s     *server
	paths []string
	runs  int
	res   *Results
	// One TODO's hash per file, used up an edit at a time so that no edit
	// lands in a file an earlier one changed (whose hashes have moved).
	todos  []todoRef
	target string
}

type todoRef struct{ Hash, Filename string }

type read struct {
	name string
	path string
}

func (b *bench) reads() []read {
	f := url.QueryEscape(b.target)
	day := benchToday.Format("2006-01-02")
	week := benchToday.AddDate(0, 0, 6).Format("2006-01-02")
	return []read{
		{"files", "/files"},
		{"search IsTodo()", "/search?query=" + url.QueryEscape("IsTodo()")},
		{"search HasTags(work)", "/search?query=" + url.QueryEscape(`HasTags("work")`)},
		{"agenda week", "/agenda?today=" + day + "&from=" + day + "&to=" + week},
		{"file headings", "/filecontents/headings?filename=" + f},
		{"file html", "/file/html?query=" + f},
		{"backlinks", "/links?filename=" + f},
		{"link counts", "/links/counts?filename=" + f},
		{"link graph", "/links/graph"},
		{"refile targets", "/refile/targets"},
		{"related", "/related?filename=" + f},
	}
}

func ms(d time.Duration) float64 { return float64(d.Microseconds()) / 1000 }

func median(xs []float64) float64 {
	if len(xs) == 0 {
		return 0
	}
	s := append([]float64(nil), xs...)
	sort.Float64s(s)
	return s[len(s)/2]
}

func (b *bench) all() error {
	// The file the per-file requests ask about: one in the middle, so it is
	// neither the first nor the last the database read.
	b.target = b.paths[len(b.paths)/2]
	if err := b.findTodos(); err != nil {
		return err
	}
	for _, r := range b.reads() {
		t, err := b.read(r)
		if err != nil {
			return err
		}
		fmt.Fprintf(os.Stderr, "  %-22s first %8.1f  warm %8.1f  after edit %8.1f ms\n", t.Name, t.FirstMs, t.WarmMs, t.AfterEditMs)
		b.res.Reads = append(b.res.Reads, t)
	}
	return b.edits()
}

func (b *bench) findTodos() error {
	raw, _, err := b.s.do("GET", "/search?query="+url.QueryEscape(`IsStatus("TODO")`), nil)
	if err != nil {
		return err
	}
	var todos []todoRef
	if err := json.Unmarshal(raw, &todos); err != nil {
		return fmt.Errorf("search: %w: %.200s", err, raw)
	}
	seen := map[string]bool{b.target: true}
	for _, t := range todos {
		if !seen[t.Filename] {
			seen[t.Filename] = true
			b.todos = append(b.todos, t)
		}
	}
	// The order a search answers in is the files' order; spread the edits
	// across the database instead.
	sort.Slice(b.todos, func(i, j int) bool { return b.todos[i].Hash < b.todos[j].Hash })
	if len(b.todos) == 0 {
		return fmt.Errorf("no TODO headings to edit in the generated files")
	}
	return nil
}

// editOther marks the next unused TODO done and waits until the server has
// read its file again, answering with the request's own time and the time
// until the reload was visible.
func (b *bench) editOther() (req, reload time.Duration, err error) {
	if len(b.todos) == 0 {
		return 0, 0, fmt.Errorf("ran out of TODO headings to edit; use more -files")
	}
	t := b.todos[0]
	b.todos = b.todos[1:]
	before := b.s.reloadIndex()
	start := time.Now()
	raw, req, err := b.s.do("POST", "/status/change", map[string]string{"Hash": t.Hash, "Value": "DONE"})
	if err != nil {
		return 0, 0, err
	}
	var r struct{ Ok bool }
	if json.Unmarshal(raw, &r); !r.Ok {
		return 0, 0, fmt.Errorf("status change refused: %.200s", raw)
	}
	if _, err := b.s.waitReload(before); err != nil {
		return 0, 0, err
	}
	return req, time.Since(start), nil
}

func (b *bench) read(r read) (Timing, error) {
	t := Timing{Name: r.name}
	raw, d, err := b.s.do("GET", r.path, nil)
	if err != nil {
		return t, err
	}
	t.FirstMs, t.Bytes = ms(d), len(raw)
	var warm, after []float64
	for i := 0; i < b.runs; i++ {
		_, d, err := b.s.do("GET", r.path, nil)
		if err != nil {
			return t, err
		}
		warm = append(warm, ms(d))
	}
	for i := 0; i < b.runs; i++ {
		if _, _, err := b.editOther(); err != nil {
			return t, err
		}
		_, d, err := b.s.do("GET", r.path, nil)
		if err != nil {
			return t, err
		}
		after = append(after, ms(d))
	}
	t.WarmMs, t.AfterEditMs = median(warm), median(after)
	return t, nil
}

func (b *bench) edits() error {
	var req, reload []float64
	for i := 0; i < b.runs; i++ {
		q, r, err := b.editOther()
		if err != nil {
			return err
		}
		req, reload = append(req, ms(q)), append(reload, ms(r))
	}
	b.res.Edits = append(b.res.Edits,
		Timing{Name: "status change (request)", Ms: median(req)},
		Timing{Name: "status change (until read)", Ms: median(reload)})

	// A file saved by an editor: appended to on disk, timed until the watcher
	// has had the server read it again.
	var saved []float64
	for i := 0; i < b.runs; i++ {
		p := b.paths[(len(b.paths)/3+i*7)%len(b.paths)]
		before := b.s.reloadIndex()
		f, err := os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0)
		if err != nil {
			return err
		}
		start := time.Now()
		fmt.Fprintf(f, "* Saved by the benchmark %d\n", i)
		f.Close()
		if _, err := b.s.waitReload(before); err != nil {
			return err
		}
		saved = append(saved, ms(time.Since(start)))
	}
	b.res.Edits = append(b.res.Edits, Timing{Name: "file saved (until read)", Ms: median(saved)})
	return nil
}

func (r *Results) print(w io.Writer, old *Results) {
	fmt.Fprintf(w, "\n%d files (asked %d), ~%d headings each, seed %d, %s\n", r.LoadedFiles, r.Files, r.Headings, r.Seed, r.Commit)
	if old != nil {
		fmt.Fprintf(w, "compared with %s (%s); numbers in brackets are the old ones\n", old.Commit, old.When)
	}
	was := func(name string, list []Timing, get func(Timing) float64) string {
		if old == nil {
			return ""
		}
		for _, t := range list {
			if t.Name == name {
				return fmt.Sprintf(" [%7.1f]", get(t))
			}
		}
		return "          "
	}
	line := strings.Repeat("-", 96)
	fmt.Fprintln(w, line)
	fmt.Fprintf(w, "%-28s %10.1f ms%s\n", "load (start to all read)", r.Load.Ms, was("load", oldList(old, func(o *Results) []Timing { return []Timing{o.Load} }), func(t Timing) float64 { return t.Ms }))
	fmt.Fprintf(w, "%-28s heap %.0f MB, sys %.0f MB", "memory", r.Memory.HeapMB, r.Memory.SysMB)
	if r.Memory.FootprintMB > 0 {
		fmt.Fprintf(w, ", footprint %.0f MB", r.Memory.FootprintMB)
	}
	if old != nil {
		fmt.Fprintf(w, " [heap %.0f, footprint %.0f]", old.Memory.HeapMB, old.Memory.FootprintMB)
	}
	fmt.Fprintln(w)
	fmt.Fprintln(w, line)
	fmt.Fprintf(w, "%-28s %10s %10s %10s %10s\n", "request (ms)", "first", "warm", "after edit", "bytes")
	olds := oldList(old, func(o *Results) []Timing { return o.Reads })
	for _, t := range r.Reads {
		fmt.Fprintf(w, "%-28s %10.1f %10.1f %10.1f %10d", t.Name, t.FirstMs, t.WarmMs, t.AfterEditMs, t.Bytes)
		if old != nil {
			fmt.Fprintf(w, "  warm%s  after%s", was(t.Name, olds, func(t Timing) float64 { return t.WarmMs }), was(t.Name, olds, func(t Timing) float64 { return t.AfterEditMs }))
		}
		fmt.Fprintln(w)
	}
	fmt.Fprintln(w, line)
	olde := oldList(old, func(o *Results) []Timing { return o.Edits })
	for _, t := range r.Edits {
		fmt.Fprintf(w, "%-28s %10.1f ms%s\n", t.Name, t.Ms, was(t.Name, olde, func(t Timing) float64 { return t.Ms }))
	}
}

func oldList(old *Results, get func(*Results) []Timing) []Timing {
	if old == nil {
		return nil
	}
	return get(old)
}
