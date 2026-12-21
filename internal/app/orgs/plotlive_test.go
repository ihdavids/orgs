package orgs

import (
	"strings"
	"testing"
)

func TestPlotFigureLines(t *testing.T) {
	in := strings.Split(`* Lab
  #+NAME: dose
  #+PLOT: ind:1 deps:(2±3) fit:linear
  | x | y | e |
  | 1 | 2 | 0 |
  #+TBLFM: $3=0
Text.
#+PLOT: ind:1 file:"p.png"
| a |
#+BEGIN_SRC python :results value table chart
return [[1, 2], [2, 4]]
#+END_SRC

#+RESULTS:
| 1 | 2 |
| 2 | 4 |
#+BEGIN_EXAMPLE
#+PLOT: ind:1
| not | a table here |
#+END_EXAMPLE`, "\n")
	out, changed := plotFigureLines(in)
	got := strings.Join(out, "\n")
	if !changed {
		t.Fatal("nothing changed")
	}
	for _, want := range []string{
		"  #+HTML: <figure class=\"org-plot\" data-plot=\"ind:1 deps:(2±3) fit:linear\">\n  #+NAME: dose\n  #+PLOT:",
		"  #+TBLFM: $3=0\n  #+HTML: </figure>\nText.",
		"#+HTML: <figure class=\"org-plot\" data-plot=\"\">\n#+RESULTS:\n| 1 | 2 |\n| 2 | 4 |\n#+HTML: </figure>",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in\n%s", want, got)
		}
	}
	if strings.Count(got, "<figure") != 2 {
		t.Errorf("a gnuplot file: plot or a table in a block got a figure:\n%s", got)
	}
}
