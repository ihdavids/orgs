package orgs

// A table with a #+PLOT: line and no file: is drawn by worg rather than by
// gnuplot. On export to html (only), this pass wraps such a table in
//
//	<figure class="org-plot" data-plot="ind:1 deps:(2)">  ...table...  </figure>
//
// so worg's rendered view (wirePlotFrame in worg/src/plotframe.ts) can put
// the chart above it from the cells on the page. Outside worg the figure is
// just the table. A source block with :results ... chart gets the same for
// its #+RESULTS: table: the results of an analysis drawn as they are made,
// which is the notebook half of babel.

import (
	"html"
	"regexp"
	"strings"
)

var resultsChartRe = regexp.MustCompile(`(?i)^\s*#\+BEGIN_SRC\b.*:results\s+[^:]*\bchart\b`)
var plotResultsRe = regexp.MustCompile(`(?i)^\s*#\+RESULTS(\[[^\]]*\])?:`)

func plotLiveMayApply(text, backend string) bool {
	if trackerBackendKind(backend) != "html" {
		return false
	}
	l := strings.ToLower(text)
	return strings.Contains(l, "#+plot:") || (strings.Contains(l, ":results") && strings.Contains(l, "chart"))
}

// plotFigureLines is the pass: lines in, lines out, and whether anything
// changed. Tables inside blocks are left alone.
func plotFigureLines(lines []string) ([]string, bool) {
	out := make([]string, 0, len(lines)+8)
	changed := false
	chartNext := false // a :results ... chart block ended: its results get a figure
	inBlock := false
	for i := 0; i < len(lines); i++ {
		t := strings.TrimSpace(lines[i])
		lt := strings.ToLower(t)
		if strings.HasPrefix(lt, "#+begin_") {
			if resultsChartRe.MatchString(lines[i]) {
				chartNext = true
			}
			inBlock = true
			out = append(out, lines[i])
			continue
		}
		if inBlock {
			if strings.HasPrefix(lt, "#+end_") {
				inBlock = false
			}
			out = append(out, lines[i])
			continue
		}
		// The keyword run above a table: #+NAME:, #+PLOT:, #+CAPTION:,
		// #+RESULTS:...
		if strings.HasPrefix(t, "#+") && !strings.HasPrefix(lt, "#+tblfm:") {
			start := i
			end := i
			opts := ""
			hasPlot, hasFile, isResults := false, false, false
			for end < len(lines) && strings.HasPrefix(strings.TrimSpace(lines[end]), "#+") && !strings.HasPrefix(strings.ToLower(strings.TrimSpace(lines[end])), "#+begin_") {
				if m := plotLineRe.FindStringSubmatch(lines[end]); m != nil {
					hasPlot = true
					opts = strings.TrimSpace(m[1])
					if v := plotOptions(opts)["file"]; len(v) > 0 && v[len(v)-1] != "" {
						hasFile = true
					}
				}
				if plotResultsRe.MatchString(lines[end]) {
					isResults = true
				}
				end++
			}
			if end < len(lines) && strings.HasPrefix(strings.TrimSpace(lines[end]), "|") &&
				((hasPlot && !hasFile) || (isResults && chartNext && !hasPlot)) {
				tblEnd := end
				for tblEnd < len(lines) && strings.HasPrefix(strings.TrimSpace(lines[tblEnd]), "|") {
					tblEnd++
				}
				for tblEnd < len(lines) && strings.HasPrefix(strings.ToLower(strings.TrimSpace(lines[tblEnd])), "#+tblfm:") {
					tblEnd++
				}
				indent := leadingWhitespace(lines[start])
				out = append(out, indent+`#+HTML: <figure class="org-plot" data-plot="`+html.EscapeString(opts)+`">`)
				out = append(out, lines[start:tblEnd]...)
				out = append(out, indent+"#+HTML: </figure>")
				changed = true
				chartNext = false
				i = tblEnd - 1
				continue
			}
			out = append(out, lines[start:end]...)
			i = end - 1
			continue
		}
		if t != "" && chartNext && !strings.HasPrefix(t, "|") {
			// Something other than the block's results came first.
			chartNext = false
		}
		out = append(out, lines[i])
	}
	return out, changed
}
