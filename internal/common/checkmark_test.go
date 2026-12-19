package common

import "testing"

// The same cases are in worg's orgcmds.test.ts and the vscode extension's
// checkbox-mark test: change them together.
func TestTickMark(t *testing.T) {
	cases := []struct {
		name    string
		lines   []string
		setting string
		want    string
	}{
		{"nothing ticked, unset", []string{"- [ ] a", "- [ ] b"}, "", "X"},
		{"nothing ticked, lower case setting", []string{"- [ ] a"}, "x", "x"},
		{"anything else is X", []string{"- [ ] a"}, "y", "X"},
		{"the list's own lower case wins", []string{"- [ ] a", "- [x] b"}, "", "x"},
		{"the list's own upper case wins", []string{"- [X] a", "- [x] b"}, "x", "X"},
		{"numbered and nested", []string{"1. [ ] a", "   2) [x] b"}, "X", "x"},
		{"a star needs space before it", []string{"* [x] heading?", " * [X] item"}, "x", "X"},
		{"part done is not a tick", []string{"- [-] a", "- [ ] b"}, "x", "x"},
		{"not a list item", []string{"text [x] here"}, "", "X"},
	}
	for _, c := range cases {
		if got := TickMark(c.lines, c.setting); got != c.want {
			t.Errorf("%s: TickMark = %q, want %q", c.name, got, c.want)
		}
	}
}
