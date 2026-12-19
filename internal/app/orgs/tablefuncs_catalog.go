package orgs

import (
	"encoding/json"
	"net/http"
)

// What a person can call in a table formula, for an editor to offer as they
// type: the name, its arguments as written in docs/tables.org, one line on
// what it does, and a group to sort it under. worg's Tables view reads it
// from GET /table/functions (worg/src/tblfuncs.ts holds no copy).
//
// One entry per name in `functions` (tablefuncs.go), plus remote, which the
// evaluator adds per table. TestTableFuncCatalog fails when they part.
type TableFuncDoc struct {
	Name  string
	Args  string
	Doc   string
	Group string
}

var tableFuncCatalog = []TableFuncDoc{
	// Columns
	{"vsum", "range", "sum of the numbers in range", "Columns"},
	{"vmean", "range", "mean of the numbers in range", "Columns"},
	{"vmedian", "range", "median of the numbers in range", "Columns"},
	{"vmin", "range", "smallest number in range", "Columns"},
	{"vmax", "range", "largest number in range", "Columns"},
	{"vcount", "range", "how many values range holds", "Columns"},
	{"vlen", "range", "as vcount", "Columns"},
	{"vcounta", "range", "non-empty cells", "Columns"},
	{"vcountblank", "range", "empty cells", "Columns"},
	// Conditional
	{"vsumif", "range, criteria [, values]", "sum of values (or range) where range meets criteria: '>10', '<>done'", "Conditional"},
	{"vcountif", "range, criteria", "count of cells meeting criteria", "Conditional"},
	{"vmeanif", "range, criteria [, values]", "mean where range meets criteria", "Conditional"},
	{"vmaxif", "range, criteria [, values]", "largest where range meets criteria", "Conditional"},
	{"vminif", "range, criteria [, values]", "smallest where range meets criteria", "Conditional"},
	{"vsumifs", "values, range1, criteria1, ...", "sum where every criterion holds", "Conditional"},
	{"vmeanifs", "values, range1, criteria1, ...", "mean where every criterion holds", "Conditional"},
	{"vcountifs", "range1, criteria1, ...", "count where every criterion holds", "Conditional"},
	// Lookups
	{"lookup", "value, keys [, results]", "the result beside the first key equal to value", "Lookups"},
	{"lookupfirst", "value, keys [, results]", "as lookup", "Lookups"},
	{"lookuplast", "value, keys [, results]", "the result beside the last matching key", "Lookups"},
	{"lookupall", "value, keys [, results]", "every match, as a list", "Lookups"},
	{"index", "range, n", "the nth cell from 1; -1 is the last", "Lookups"},
	{"match", "value, range", "position of the first equal cell from 1, 0 when none", "Lookups"},
	{"remote", "Name, ref", "read from the table named Name: $2, @3$2, @2$1..@>$3", "Lookups"},
	// Statistics
	{"vsdev", "range", "sample standard deviation", "Statistics"},
	{"vpsdev", "range", "population standard deviation", "Statistics"},
	{"vvar", "range", "sample variance", "Statistics"},
	{"vpvar", "range", "population variance", "Statistics"},
	{"vprod", "range", "product", "Statistics"},
	{"vmode", "range", "most frequent number", "Statistics"},
	{"vpercentile", "range, p", "p from 0 to 1 (or 0 to 100), like PERCENTILE.INC", "Statistics"},
	{"vquartile", "range, q", "q from 0 to 4", "Statistics"},
	{"vrank", "value, range [, ascending]", "1 for the largest, or the smallest when ascending", "Statistics"},
	// Logic
	{"if", "condition, then [, else]", "then when condition holds, else otherwise", "Logic"},
	{"and", "...", "true when every argument is", "Logic"},
	{"or", "...", "true when any argument is", "Logic"},
	{"xor", "...", "true when an odd number of arguments are", "Logic"},
	{"not", "x", "the opposite of x", "Logic"},
	{"iferror", "value, fallback", "fallback when value is not a number, infinite or missing", "Logic"},
	{"isblank", "x", "whether x is empty", "Logic"},
	{"isnumber", "x", "whether x is a number", "Logic"},
	{"istext", "x", "whether x is text", "Logic"},
	{"isdate", "x", "whether x is a date", "Logic"},
	// Text
	{"concat", "...", "the values joined with nothing between", "Text"},
	{"join", "sep, ...", "the non-empty values joined with sep", "Text"},
	{"len", "text", "length in characters", "Text"},
	{"upper", "text", "in capitals", "Text"},
	{"lower", "text", "in small letters", "Text"},
	{"trim", "text", "ends trimmed, inner runs of spaces squeezed", "Text"},
	{"left", "text [, n]", "the first n characters", "Text"},
	{"right", "text [, n]", "the last n characters", "Text"},
	{"mid", "text, start, n", "n characters from start, counting from 1", "Text"},
	{"substitute", "text, old, new", "old replaced by new", "Text"},
	{"rept", "text, n", "text n times", "Text"},
	{"contains", "text, part", "whether text holds part, ignoring case", "Text"},
	{"startswith", "text, part", "whether text starts with part, ignoring case", "Text"},
	{"endswith", "text, part", "whether text ends with part, ignoring case", "Text"},
	{"value", "text", "the first number in text: 'USD 1,234.50' is 1234.5", "Text"},
	{"fmt", "pattern, ...", "printf: fmt('%.2f kg', $2)", "Text"},
	// Rounding
	{"round", "x [, places]", "to the nearest", "Rounding"},
	{"roundup", "x [, places]", "away from zero", "Rounding"},
	{"rounddown", "x [, places]", "toward zero", "Rounding"},
	{"floor", "x", "down to a whole number", "Rounding"},
	{"ceil", "x", "up to a whole number", "Rounding"},
	{"trunc", "x", "the fraction dropped", "Rounding"},
	{"int", "x", "the fraction dropped, as a whole number", "Rounding"},
	{"float", "x", "as a number", "Rounding"},
	{"bool", "x", "as true or false", "Rounding"},
	{"sign", "x", "-1, 0 or 1", "Rounding"},
	{"clamp", "x, low, high", "x held between low and high", "Rounding"},
	{"abs", "x", "without its sign", "Rounding"},
	{"neg", "x", "with its sign turned over", "Rounding"},
	// Maths
	{"sqrt", "x", "square root", "Maths"},
	{"pow", "x, y", "x to the power y", "Maths"},
	{"pow10", "x", "10 to the power x", "Maths"},
	{"exp", "x", "e to the power x", "Maths"},
	{"exp2", "x", "2 to the power x", "Maths"},
	{"log", "x", "natural logarithm", "Maths"},
	{"log10", "x", "base 10 logarithm", "Maths"},
	{"log2", "x", "base 2 logarithm", "Maths"},
	{"mod", "x, y", "remainder of x / y", "Maths"},
	{"rem", "x, y", "IEEE remainder of x / y", "Maths"},
	{"degrees", "x", "radians to degrees", "Maths"},
	{"radians", "x", "degrees to radians", "Maths"},
	{"sin", "x", "sine", "Maths"},
	{"cos", "x", "cosine", "Maths"},
	{"tan", "x", "tangent", "Maths"},
	{"asin", "x", "arc sine", "Maths"},
	{"acos", "x", "arc cosine", "Maths"},
	{"atan", "x", "arc tangent", "Maths"},
	{"sinh", "x", "hyperbolic sine", "Maths"},
	{"cosh", "x", "hyperbolic cosine", "Maths"},
	{"tanh", "x", "hyperbolic tangent", "Maths"},
	{"asinh", "x", "inverse hyperbolic sine", "Maths"},
	{"acosh", "x", "inverse hyperbolic cosine", "Maths"},
	{"atanh", "x", "inverse hyperbolic tangent", "Maths"},
	{"rand", "", "a random number from 0 to 1", "Maths"},
	{"randint", "low, high", "a random whole number from low to high", "Maths"},
	// Lists
	{"sort", "range", "smallest first, as a list", "Lists"},
	{"rsort", "range", "largest first, as a list", "Lists"},
	{"rdup", "range", "repeats removed, as a list", "Lists"},
	{"rev", "range", "reversed, as a list", "Lists"},
	// Dates
	{"today", "", "today's date", "Dates"},
	{"now", "", "the date and time now", "Dates"},
	{"date", "year, month, day", "a date from its parts", "Dates"},
	{"days", "end, start", "calendar days from start to end", "Dates"},
	{"datedif", "start, end, unit", "unit 'd', 'w', 'm' or 'y'", "Dates"},
	{"adddays", "date, n", "n days on", "Dates"},
	{"addmonths", "date, n", "n months on, keeping month ends", "Dates"},
	{"edate", "date, n", "as addmonths", "Dates"},
	{"addyears", "date, n", "n years on", "Dates"},
	{"addtime", "date, duration", "'2h', '1d 3h', '1:30'", "Dates"},
	{"eomonth", "date [, n]", "last day of the month, n months on", "Dates"},
	{"weeknum", "date", "ISO week number", "Dates"},
	{"quarter", "date", "quarter 1 to 4", "Dates"},
	{"workday", "date, n", "n working days on", "Dates"},
	{"networkdays", "start, end", "working days from start to end", "Dates"},
	{"datefmt", "date, pattern", "strftime: %Y %m %d %a %B ...", "Dates"},
	{"year", "date", "its year", "Dates"},
	{"month", "date", "its month", "Dates"},
	{"day", "date", "its day of the month", "Dates"},
	{"hour", "date", "its hour", "Dates"},
	{"minute", "date", "its minute", "Dates"},
	{"monthname", "date", "its month by name", "Dates"},
	{"weekday", "date", "its day of the week as a number", "Dates"},
	{"weekdayname", "date", "its day of the week by name", "Dates"},
	{"yearday", "date", "its day of the year", "Dates"},
	{"duration", "x", "as a duration", "Dates"},
	// Money
	{"pmt", "rate, nper, pv [, fv [, type]]", "payment per period", "Money"},
	{"pv", "rate, nper, pmt [, fv [, type]]", "present value", "Money"},
	{"fv", "rate, nper, pmt [, pv [, type]]", "future value", "Money"},
	{"nper", "rate, pmt, pv [, fv [, type]]", "number of periods", "Money"},
	{"npv", "rate, values...", "net present value", "Money"},
	{"irr", "values...", "internal rate of return", "Money"},
	// Colour
	{"highlight", "value, colour", "the value, the cell drawn in colour", "Colour"},
	{"gradient", "cell, progress, colours...", "a colour picked by progress from 0 to 100", "Colour"},
	{"passed", "test", "passed or failed, coloured by the verdict", "Colour"},
	{"red", "value", "the value in red", "Colour"},
	{"green", "value", "the value in green", "Colour"},
	{"yellow", "value", "the value in yellow", "Colour"},
	{"blue", "value", "the value in blue", "Colour"},
	{"cyan", "value", "the value in cyan", "Colour"},
	{"purple", "value", "the value in purple", "Colour"},
	{"orange", "value", "the value in orange", "Colour"},
	{"pink", "value", "the value in pink", "Colour"},
}

// Names somebody coming from a spreadsheet will type, and the function that
// does that here (docs/tables.org, "Spreadsheet names").
var spreadsheetFuncNames = map[string]string{
	"sum": "vsum",
	"average": "vmean",
	"median": "vmedian",
	"min": "vmin",
	"max": "vmax",
	"count": "vcount",
	"counta": "vcounta",
	"countblank": "vcountblank",
	"product": "vprod",
	"sumif": "vsumif",
	"countif": "vcountif",
	"averageif": "vmeanif",
	"sumifs": "vsumifs",
	"countifs": "vcountifs",
	"averageifs": "vmeanifs",
	"maxifs": "vmaxif",
	"minifs": "vminif",
	"vlookup": "lookup",
	"xlookup": "lookup",
	"stdev": "vsdev",
	"stdev.p": "vpsdev",
	"var": "vvar",
	"var.p": "vpvar",
	"mode": "vmode",
	"percentile": "vpercentile",
	"quartile": "vquartile",
	"rank": "vrank",
	"textjoin": "join",
	"text": "fmt",
	"search": "contains",
	"randbetween": "randint",
}

/* SDOC: API
* GET /table/functions — The Functions a Table Formula May Call

	*Response:* ={"Functions": [{"Name": "vsum", "Args": "range", "Doc": "sum of the numbers in range", "Group": "Columns"}, ...], "Spreadsheet": {"sum": "vsum", ...}}=.

	Every function the formula evaluator knows, with its arguments and a
	line on what it does, and the spreadsheet names (SUM, VLOOKUP) that
	mean one of them. What worg's table editor completes from.
EDOC */
func RequestTableFunctions(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(struct {
		Functions   []TableFuncDoc
		Spreadsheet map[string]string
	}{tableFuncCatalog, spreadsheetFuncNames})
}
