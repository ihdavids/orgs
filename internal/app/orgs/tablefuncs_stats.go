package orgs

// Fits and charts that a formula can write into a table: a sparkline of a
// range, and the least-squares line and correlation between two ranges.
// worg's chart draws the same fit (fitLinear in worg/src/chartfit.ts); this
// is what puts the numbers in the table, so a lab notebook can keep them.

import (
	"fmt"
	"math"

	"github.com/ihdavids/orgs/internal/common"
)

// spark(range...) is the range as a line of ▁▂▃▄▅▆▇█, one mark per cell, a
// blank where a cell is not a number. The bottom is zero or the smallest
// value, whichever is lower, as the trackers draw theirs (common.Sparkline).
func tblSpark(args ...interface{}) (interface{}, error) {
	days := []common.TrackerDay{}
	for _, a := range args {
		walkCells(a, func(_ string, v interface{}) {
			if f, ok := cellFloat(v); ok {
				if _, isBool := v.(bool); !isBool {
					days = append(days, common.TrackerDay{N: 1, Value: f})
					return
				}
			}
			days = append(days, common.TrackerDay{})
		})
	}
	return common.Sparkline(days), nil
}

// pairs walks two ranges side by side and keeps the rows where both cells are
// numbers, as SLOPE and CORREL do.
func pairs(name string, args []interface{}) (ys, xs []float64, err error) {
	if len(args) != 2 {
		return nil, nil, fmt.Errorf("%s expects two ranges", name)
	}
	var a, b []interface{}
	walkCells(args[0], func(_ string, v interface{}) { a = append(a, v) })
	walkCells(args[1], func(_ string, v interface{}) { b = append(b, v) })
	if len(a) != len(b) {
		return nil, nil, fmt.Errorf("%s: the two ranges have %d and %d cells", name, len(a), len(b))
	}
	for i := range a {
		y, ok1 := cellFloat(a[i])
		x, ok2 := cellFloat(b[i])
		if ok1 && ok2 {
			ys = append(ys, y)
			xs = append(xs, x)
		}
	}
	if len(ys) < 2 {
		return nil, nil, fmt.Errorf("%s needs at least two rows with numbers in both ranges", name)
	}
	return ys, xs, nil
}

// linearFit is the least-squares line y = slope*x + intercept, and R².
func linearFit(ys, xs []float64) (slope, intercept, r2 float64, ok bool) {
	n := float64(len(ys))
	var sx, sy float64
	for i := range ys {
		sx += xs[i]
		sy += ys[i]
	}
	mx, my := sx/n, sy/n
	var sxx, sxy, syy float64
	for i := range ys {
		dx, dy := xs[i]-mx, ys[i]-my
		sxx += dx * dx
		sxy += dx * dy
		syy += dy * dy
	}
	if sxx == 0 {
		return 0, 0, 0, false
	}
	slope = sxy / sxx
	intercept = my - slope*mx
	if syy == 0 {
		r2 = 1
	} else {
		r2 = sxy * sxy / (sxx * syy)
	}
	return slope, intercept, r2, true
}

func fitOf(name string, args []interface{}) (slope, intercept, r2 float64, err error) {
	ys, xs, err := pairs(name, args)
	if err != nil {
		return 0, 0, 0, err
	}
	slope, intercept, r2, ok := linearFit(ys, xs)
	if !ok {
		return 0, 0, 0, fmt.Errorf("%s: every x is the same, so there is no line", name)
	}
	return slope, intercept, r2, nil
}

// slope(ys, xs), intercept(ys, xs), rsq(ys, xs): the y-range first, as in a
// spreadsheet.
func tblSlope(args ...interface{}) (interface{}, error) {
	s, _, _, err := fitOf("slope", args)
	return s, err
}

func tblIntercept(args ...interface{}) (interface{}, error) {
	_, i, _, err := fitOf("intercept", args)
	return i, err
}

func tblRsq(args ...interface{}) (interface{}, error) {
	_, _, r2, err := fitOf("rsq", args)
	return r2, err
}

// forecast(x, ys, xs): the fitted line's value at x.
func tblForecast(args ...interface{}) (interface{}, error) {
	if len(args) != 3 {
		return nil, fmt.Errorf("forecast expects (x, ys, xs)")
	}
	x, ok := cellFloat(args[0])
	if !ok {
		return nil, fmt.Errorf("forecast: x is not a number")
	}
	s, i, _, err := fitOf("forecast", args[1:])
	return s*x + i, err
}

// correl(a, b): Pearson's r, from -1 to 1.
func tblCorrel(args ...interface{}) (interface{}, error) {
	ys, xs, err := pairs("correl", args)
	if err != nil {
		return nil, err
	}
	n := float64(len(ys))
	var mx, my float64
	for i := range ys {
		mx += xs[i] / n
		my += ys[i] / n
	}
	var sxx, syy, sxy float64
	for i := range ys {
		sxx += (xs[i] - mx) * (xs[i] - mx)
		syy += (ys[i] - my) * (ys[i] - my)
		sxy += (xs[i] - mx) * (ys[i] - my)
	}
	if sxx == 0 || syy == 0 {
		return nil, fmt.Errorf("correl: one range does not vary")
	}
	return sxy / math.Sqrt(sxx*syy), nil
}

// covar(a, b): the sample covariance (COVARIANCE.S); n-1 below.
func tblCovar(args ...interface{}) (interface{}, error) {
	ys, xs, err := pairs("covar", args)
	if err != nil {
		return nil, err
	}
	n := float64(len(ys))
	var mx, my float64
	for i := range ys {
		mx += xs[i] / n
		my += ys[i] / n
	}
	var s float64
	for i := range ys {
		s += (xs[i] - mx) * (ys[i] - my)
	}
	return s / (n - 1), nil
}

func init() {
	functions["spark"] = tblSpark
	functions["slope"] = tblSlope
	functions["intercept"] = tblIntercept
	functions["rsq"] = tblRsq
	functions["forecast"] = tblForecast
	functions["correl"] = tblCorrel
	functions["covar"] = tblCovar
	tableFuncCatalog = append(tableFuncCatalog,
		TableFuncDoc{"slope", "ys, xs", "slope of the least-squares line through the pairs", "Statistics"},
		TableFuncDoc{"intercept", "ys, xs", "where that line crosses x = 0", "Statistics"},
		TableFuncDoc{"rsq", "ys, xs", "R², how much of ys the line explains, 0 to 1", "Statistics"},
		TableFuncDoc{"forecast", "x, ys, xs", "the line's value at x", "Statistics"},
		TableFuncDoc{"correl", "a, b", "Pearson's r, -1 to 1", "Statistics"},
		TableFuncDoc{"covar", "a, b", "sample covariance", "Statistics"},
		TableFuncDoc{"spark", "range", "the range as a sparkline ▁▃▅▇, a blank for a non-number", "Text"},
	)
}
