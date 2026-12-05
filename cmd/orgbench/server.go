package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"time"

	"github.com/ihdavids/orgs/internal/common"
)

type server struct {
	cmd    *exec.Cmd
	base   string
	client *http.Client
	logf   *os.File
	// Closed when the process exits; waitErr is why.
	exited  chan struct{}
	waitErr error
	// The profiler's own listener (ORGS_PPROF), when asked for.
	pprof string
}

func freePort() (int, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port, nil
}

// startServer runs `orgs serve` over notes with a config written into dir.
// The config turns on the features worg asks for when a file is open
// (backlink counts, related notes), so their indexes are measured too.
func startServer(bin, dir, notes, logPath string, profile bool) (*server, error) {
	port, err := freePort()
	if err != nil {
		return nil, err
	}
	conf := filepath.Join(dir, "orgs.yaml")
	yaml := fmt.Sprintf(`server:
  port: %d
  allowHttps: false
  noAuth: true
  noUpdateCheck: true
  orgDirs:
    - %q
  exporters:
    - name: "html"
  features:
    backlinkCounts: true
    related: true
`, port, notes)
	if err := os.WriteFile(conf, []byte(yaml), 0o644); err != nil {
		return nil, err
	}
	s := &server{
		base:   fmt.Sprintf("http://127.0.0.1:%d", port),
		client: &http.Client{Timeout: 5 * time.Minute},
	}
	s.cmd = exec.Command(bin, "-config", conf, "serve")
	s.cmd.Dir = dir
	if profile {
		pp, err := freePort()
		if err != nil {
			return nil, err
		}
		s.pprof = fmt.Sprintf("127.0.0.1:%d", pp)
		s.cmd.Env = append(os.Environ(), "ORGS_PPROF="+s.pprof)
	}
	if logPath != "" {
		if s.logf, err = os.Create(logPath); err != nil {
			return nil, err
		}
		s.cmd.Stdout, s.cmd.Stderr = s.logf, s.logf
	}
	if err := s.cmd.Start(); err != nil {
		return nil, err
	}
	s.exited = make(chan struct{})
	go func() { s.waitErr = s.cmd.Wait(); close(s.exited) }()
	return s, nil
}

func (s *server) stop() {
	if s.cmd.Process != nil {
		s.cmd.Process.Signal(os.Interrupt)
		select {
		case <-s.exited:
		case <-time.After(5 * time.Second):
			s.cmd.Process.Kill()
		}
	}
	if s.logf != nil {
		s.logf.Close()
	}
}

// do makes one request and answers with its body and how long it took. A
// status other than 200 is an error: a benchmark of a refusal measures
// nothing.
func (s *server) do(method, path string, body interface{}) ([]byte, time.Duration, error) {
	var rd io.Reader
	if body != nil {
		raw, _ := json.Marshal(body)
		rd = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, s.base+path, rd)
	if err != nil {
		return nil, 0, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	start := time.Now()
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, 0, err
	}
	out, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	took := time.Since(start)
	if err != nil {
		return nil, 0, err
	}
	if resp.StatusCode != http.StatusOK {
		return out, took, fmt.Errorf("%s %s: %s: %.200s", method, path, resp.Status, out)
	}
	return out, took, nil
}

func (s *server) status() (common.ServerStatus, error) {
	var st common.ServerStatus
	raw, _, err := s.do("GET", "/server/status", nil)
	if err != nil {
		return st, err
	}
	return st, json.Unmarshal(raw, &st)
}

// waitLoaded polls until every file is in the database. The time is from
// starting the process, so it includes the binary starting and the watcher
// being set up as well as parsing.
func (s *server) waitLoaded(want int, res *Results) error {
	start := time.Now()
	deadline := start.Add(10 * time.Minute)
	for time.Now().Before(deadline) {
		select {
		case <-s.exited:
			return fmt.Errorf("the server exited while loading (%v); -log shows why", s.waitErr)
		default:
		}
		if st, err := s.status(); err == nil && st.Files.Loaded >= want {
			res.Load = Timing{Name: "load", Ms: ms(time.Since(start))}
			res.LoadedFiles = st.Files.Loaded
			return nil
		}
		time.Sleep(50 * time.Millisecond)
	}
	return fmt.Errorf("the server did not load %d files in 10 minutes", want)
}

// reloadIndex is the database's version: it moves when any file is read.
func (s *server) reloadIndex() uint64 {
	st, err := s.status()
	if err != nil {
		return 0
	}
	return st.Files.ReloadIndex
}

// waitReload waits for the database's version to move past from.
func (s *server) waitReload(from uint64) (time.Duration, error) {
	start := time.Now()
	for time.Since(start) < time.Minute {
		if s.reloadIndex() > from {
			return time.Since(start), nil
		}
		time.Sleep(2 * time.Millisecond)
	}
	return 0, fmt.Errorf("the server did not read the file again within a minute")
}

var footprintRe = regexp.MustCompile(`Physical footprint:\s+([0-9.]+)([KMG])`)

// memory is what the server holds: the Go heap from its own status and, on
// macOS, the physical footprint (RSS there counts the mapped binary).
func (s *server) memory() Memory {
	var m Memory
	if st, err := s.status(); err == nil {
		m.HeapMB = st.Runtime.HeapMB
		m.SysMB = st.Runtime.SysMB
	}
	if runtime.GOOS == "darwin" && s.cmd.Process != nil {
		out, err := exec.Command("vmmap", "--summary", strconv.Itoa(s.cmd.Process.Pid)).Output()
		if err == nil {
			if g := footprintRe.FindSubmatch(out); g != nil {
				v, _ := strconv.ParseFloat(string(g[1]), 64)
				switch string(g[2]) {
				case "K":
					v /= 1024
				case "G":
					v *= 1024
				}
				m.FootprintMB = v
			}
		}
	}
	return m
}

// saveProfile fetches one of the server's profiles into a file: `heap?gc=1`
// (taken after a collection, so it is what is held), `profile?seconds=10`.
func (s *server) saveProfile(what, path string) error {
	resp, err := s.client.Get("http://" + s.pprof + "/debug/pprof/" + what)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = io.Copy(f, resp.Body)
	return err
}

// startCPUProfile profiles the server until the answered function is called.
// Go's profiler wants its length up front, so it is taken in slices of ten
// seconds, saved as path.001, path.002, ...; `go tool pprof` merges them when
// given them all. The last slice runs past the requests by up to ten seconds.
func (s *server) startCPUProfile(path string) func() error {
	done := make(chan error, 1)
	start := time.Now()
	stop := make(chan struct{})
	go func() {
		var n int
		for {
			select {
			case <-stop:
				done <- nil
				return
			default:
			}
			n++
			if err := s.saveProfile("profile?seconds=10", fmt.Sprintf("%s.%03d", path, n)); err != nil {
				done <- err
				return
			}
		}
	}()
	return func() error {
		close(stop)
		err := <-done
		fmt.Fprintf(os.Stderr, "cpu profile of %s in %s.*\n", time.Since(start).Round(time.Second), path)
		return err
	}
}
