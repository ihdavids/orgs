package common

import "regexp"

// The letter a ticked checkbox is written with: org's [X], or [x] for
// those who like it (server.checkboxMark). Both are read as ticked
// everywhere; this is only about what gets written.
//
// The twin is tickMark in worg/src/orgcmds.ts and in
// vscode-org-everywhere/src/checkbox.ts: same rule, same cases in
// TestTickMark, orgcmds.test.ts and test/checkbox-mark.test.ts.

// CheckboxMarkOf is the setting read loosely: "x" is lower case, anything
// else (unset included) is org's X.
func CheckboxMarkOf(setting string) string {
	if setting == "x" {
		return "x"
	}
	return "X"
}

// A list item whose box is ticked, either case. The bullets are the ones
// the editors know: -, +, a * with space before it, 1. and 1).
var tickedItemRe = regexp.MustCompile(`^\s*(?:[-+]|\s\*|\d+[.)])\s+\[([xX])\]`)

// TickMark is the letter to tick a box with among these lines (a heading's
// own text): the one the first ticked box already uses, so a list keeps the
// style it was written in, else the setting.
func TickMark(lines []string, setting string) string {
	for _, l := range lines {
		if m := tickedItemRe.FindStringSubmatch(l); m != nil {
			return m[1]
		}
	}
	return CheckboxMarkOf(setting)
}

// EditorSettings is GET /editor/settings: what an editor that writes org
// text itself has to write the way the server would.
type EditorSettings struct {
	CheckboxMark string // "X" or "x"
}
