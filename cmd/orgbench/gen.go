package main

// The synthetic org files the benchmark runs against.
//
// Deterministic for a seed, so two runs (before and after a change) read the
// same notes. Shaped like a real collection rather than like a stress test:
// headings two or three deep, about a third of them tasks, some scheduled
// around the benchmark's fixed "today", property drawers with ids, and links
// between files both by id and by file and heading. Drawers are indented, as
// most files written by hand are.

import (
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// The day the agenda is asked about. Fixed, so a run does not depend on the
// wall clock.
var benchToday = time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)

type genSpec struct {
	Files    int // how many org files
	Headings int // average headings per file
	Seed     int64
}

var words = strings.Fields(`project review garden kitchen budget meeting draft
report server backup invoice travel doctor friend letter recipe chapter scene
character plot outline release design sketch music piano lesson school email
phone call plan quarter goal habit reading paper notes archive table chart
query index cache latency memory profile benchmark parser heading drawer
property agenda capture refile link graph search mountain river village castle
dragon wizard tavern market harbour lantern compass journal ledger account`)

var tags = []string{"work", "home", "errand", "reading", "writing", "health", "money", "code", "call", "waiting"}

func (g *genSpec) id(file, heading int) string {
	return fmt.Sprintf("bench-%05d-%03d", file, heading)
}

// The path of file i under dir: spread over ten folders, as notes usually are.
func (g *genSpec) rel(i int) string {
	return filepath.Join(fmt.Sprintf("area%d", i%10), fmt.Sprintf("note%05d.org", i))
}

// Write generates the files under dir and answers with their paths.
func (g *genSpec) Write(dir string) ([]string, error) {
	r := rand.New(rand.NewSource(g.Seed))
	// How many headings each file has is decided first, so a link can name a
	// heading in a file not yet written.
	counts := make([]int, g.Files)
	for i := range counts {
		counts[i] = g.Headings/2 + r.Intn(g.Headings+1)
	}
	var paths []string
	for i := 0; i < g.Files; i++ {
		p := filepath.Join(dir, g.rel(i))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return nil, err
		}
		if err := os.WriteFile(p, []byte(g.file(r, i, counts)), 0o644); err != nil {
			return nil, err
		}
		paths = append(paths, p)
	}
	return paths, nil
}

func phrase(r *rand.Rand, n int) string {
	out := make([]string, n)
	for i := range out {
		out[i] = words[r.Intn(len(words))]
	}
	return strings.Join(out, " ")
}

// Every third heading has an :ID:, so a link can name one without the
// generator remembering which.
func hasID(h int) bool { return h%3 == 0 }

func capital(s string) string {
	return strings.ToUpper(s[:1]) + s[1:]
}

func stamp(d time.Time) string {
	return d.Format("2006-01-02 Mon")
}

func (g *genSpec) file(r *rand.Rand, i int, counts []int) string {
	var b strings.Builder
	fmt.Fprintf(&b, "#+TITLE: Note %d %s\n#+FILETAGS: :area%d:\n\n", i, phrase(r, 2), i%10)
	fmt.Fprintf(&b, "%s.\n\n", capital(phrase(r, 12)))
	level := 0
	for h := 0; h < counts[i]; h++ {
		// Mostly stay at a level, sometimes go down one or back up to the top.
		switch {
		case level == 0:
			level = 1
		case r.Intn(4) == 0 && level < 3:
			level++
		case r.Intn(4) == 0:
			level = 1
		}
		g.heading(&b, r, i, h, level, counts)
	}
	return b.String()
}

func (g *genSpec) heading(b *strings.Builder, r *rand.Rand, file, h, level int, counts []int) {
	indent := strings.Repeat(" ", level+1)
	b.WriteString(strings.Repeat("*", level) + " ")
	task := level > 1 && r.Intn(3) == 0
	if task {
		if r.Intn(4) == 0 {
			b.WriteString("DONE ")
		} else {
			b.WriteString("TODO ")
		}
		if r.Intn(3) == 0 {
			b.WriteString("[#" + string(rune('A'+r.Intn(3))) + "] ")
		}
	}
	// The heading number keeps titles unique within a file, so a file link by
	// title lands on one heading.
	fmt.Fprintf(b, "%s %d", capital(phrase(r, 1+r.Intn(4))), h)
	if r.Intn(3) == 0 {
		t1, t2 := tags[r.Intn(len(tags))], tags[r.Intn(len(tags))]
		if t1 == t2 {
			fmt.Fprintf(b, " :%s:", t1)
		} else {
			fmt.Fprintf(b, " :%s:%s:", t1, t2)
		}
	}
	b.WriteString("\n")
	if task && r.Intn(2) == 0 {
		d := benchToday.AddDate(0, 0, r.Intn(60)-30)
		if r.Intn(4) == 0 {
			fmt.Fprintf(b, "%sDEADLINE: <%s>\n", indent, stamp(d))
		} else {
			fmt.Fprintf(b, "%sSCHEDULED: <%s>\n", indent, stamp(d))
		}
	}
	if hasID(h) {
		fmt.Fprintf(b, "%s:PROPERTIES:\n%s:ID: %s\n", indent, indent, g.id(file, h))
		if task {
			fmt.Fprintf(b, "%s:EFFORT: %d:%02d\n", indent, r.Intn(3), 15*r.Intn(4))
		}
		fmt.Fprintf(b, "%s:END:\n", indent)
	}
	for p := r.Intn(3); p > 0; p-- {
		fmt.Fprintf(b, "%s%s", indent, phrase(r, 8+r.Intn(10)))
		switch r.Intn(5) {
		case 0:
			// An id link to a heading that has one; one in twenty names a
			// heading that does not, as real notes do after a heading is
			// deleted.
			f := r.Intn(g.Files)
			h := 3 * r.Intn((counts[f]+2)/3)
			if r.Intn(20) == 0 {
				h++
			}
			fmt.Fprintf(b, " see [[id:%s][%s]]", g.id(f, h), phrase(r, 2))
		case 1:
			f := r.Intn(g.Files)
			fmt.Fprintf(b, " and [[file:../%s][%s]]", filepath.ToSlash(g.rel(f)), phrase(r, 2))
		}
		b.WriteString(".\n")
	}
	if r.Intn(8) == 0 {
		for n := 1 + r.Intn(4); n > 0; n-- {
			box := " "
			if r.Intn(2) == 0 {
				box = "X"
			}
			fmt.Fprintf(b, "%s- [%s] %s\n", indent, box, phrase(r, 3))
		}
	}
	if r.Intn(25) == 0 {
		fmt.Fprintf(b, "%s| %s | %s | n |\n%s|---+---+---|\n", indent, words[0], words[1], indent)
		for n := 2 + r.Intn(5); n > 0; n-- {
			fmt.Fprintf(b, "%s| %s | %s | %d |\n", indent, phrase(r, 1), phrase(r, 1), r.Intn(100))
		}
	}
}
