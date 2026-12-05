// orgbench measures an orgs server against a large set of generated org files.
//
//	go build -o orgs ./cmd/orgs && go run ./cmd/orgbench -orgs ./orgs -files 2000
//	go run ./cmd/orgbench -orgs ./orgs -files 2000 -out after.json -compare before.json
//
// It writes the files (deterministic for -seed), starts `orgs serve` on them
// with a config of its own (http only, no auth, no plugins beyond the html
// exporter), and times:
//
//   - loading: from starting the process until every file is in the database,
//     and the memory it holds once it has;
//   - each read worg makes often, warm (the median of several runs once its
//     caches are built) and straight after an edit to some other file (what
//     the request costs when something has just been saved, which is what
//     somebody working in their notes sees);
//   - the edits themselves: a status change through the api, and a file saved
//     on disk, timed until the server has read it again.
//
// The "after edit" column is the one this exists for. A cache keyed on the
// whole database's version makes a request after any save cost what a cold
// request costs; the gap between it and "warm" is what one saved file costs
// that request.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

type options struct {
	orgs    string
	dir     string
	keep    bool
	runs    int
	out     string
	compare string
	log     string
	profile string
	spec    genSpec
}

func main() {
	var o options
	flag.StringVar(&o.orgs, "orgs", "./orgs", "the orgs binary to run")
	flag.StringVar(&o.dir, "dir", "", "where to write the org files (default: a temporary folder)")
	flag.BoolVar(&o.keep, "keep", false, "leave the generated files behind")
	flag.IntVar(&o.spec.Files, "files", 1000, "how many org files")
	flag.IntVar(&o.spec.Headings, "headings", 40, "average headings per file")
	flag.Int64Var(&o.spec.Seed, "seed", 1, "seed for the generated files")
	flag.IntVar(&o.runs, "runs", 5, "timed runs of each request")
	flag.StringVar(&o.out, "out", "", "write the results here as json")
	flag.StringVar(&o.compare, "compare", "", "a previous -out to compare with")
	flag.StringVar(&o.log, "log", "", "write the server's stderr here (default: discarded)")
	flag.StringVar(&o.profile, "profile", "", "save heap.pprof (once loaded), cpu.pprof.* (the requests) and heap-end.pprof in this folder")
	flag.Parse()

	if err := run(o); err != nil {
		fmt.Fprintln(os.Stderr, "orgbench:", err)
		os.Exit(1)
	}
}

func run(o options) error {
	bin, err := exec.LookPath(o.orgs)
	if err != nil {
		return fmt.Errorf("no orgs binary at %s (go build -o orgs ./cmd/orgs): %w", o.orgs, err)
	}
	if bin, err = filepath.Abs(bin); err != nil {
		return err
	}
	dir := o.dir
	if dir == "" {
		if dir, err = os.MkdirTemp("", "orgbench-"); err != nil {
			return err
		}
		if !o.keep {
			defer os.RemoveAll(dir)
		}
	}
	notes := filepath.Join(dir, "notes")
	os.RemoveAll(notes)
	fmt.Fprintf(os.Stderr, "writing %d files under %s\n", o.spec.Files, notes)
	paths, err := o.spec.Write(notes)
	if err != nil {
		return err
	}

	s, err := startServer(bin, dir, notes, o.log, o.profile != "")
	if err != nil {
		return err
	}
	defer s.stop()

	res := Results{
		When:     time.Now().UTC().Format(time.RFC3339),
		Files:    o.spec.Files,
		Headings: o.spec.Headings,
		Seed:     o.spec.Seed,
		Commit:   gitCommit(),
	}
	if err := s.waitLoaded(len(paths), &res); err != nil {
		return err
	}
	var cpuDone func() error
	if o.profile != "" {
		if err := os.MkdirAll(o.profile, 0o755); err != nil {
			return err
		}
		if err := s.saveProfile("heap?gc=1", filepath.Join(o.profile, "heap.pprof")); err != nil {
			return err
		}
		cpuDone = s.startCPUProfile(filepath.Join(o.profile, "cpu.pprof"))
	}
	b := &bench{s: s, paths: paths, runs: o.runs, res: &res}
	if err := b.all(); err != nil {
		return err
	}
	if cpuDone != nil {
		if err := cpuDone(); err != nil {
			return err
		}
		// What the requests left built (indexes, caches), beside what loading
		// alone holds.
		if err := s.saveProfile("heap?gc=1", filepath.Join(o.profile, "heap-end.pprof")); err != nil {
			return err
		}
	}
	res.Memory = s.memory()

	var old *Results
	if o.compare != "" {
		raw, err := os.ReadFile(o.compare)
		if err != nil {
			return err
		}
		old = &Results{}
		if err := json.Unmarshal(raw, old); err != nil {
			return fmt.Errorf("%s: %w", o.compare, err)
		}
	}
	res.print(os.Stdout, old)
	if o.out != "" {
		raw, _ := json.MarshalIndent(res, "", "  ")
		if err := os.WriteFile(o.out, raw, 0o644); err != nil {
			return err
		}
	}
	return nil
}

func gitCommit() string {
	out, err := exec.Command("git", "rev-parse", "--short", "HEAD").Output()
	if err != nil {
		return ""
	}
	c := string(out[:len(out)-1])
	if st, err := exec.Command("git", "status", "--porcelain", "--untracked-files=no").Output(); err == nil && len(st) > 0 {
		c += "+dirty"
	}
	return c
}
