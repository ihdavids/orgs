package ttrpg

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"
)

// A character of any game is an org heading whose property drawer holds the
// game's properties, each name starting with the game's prefix (DH_, PF_).
// Drawer and SetProps read and change that drawer line by line, so the rest
// of the file (and every other drawer) is left as written.

var propLine = regexp.MustCompile(`^\s*:([A-Za-z0-9_\-]+):\s?(.*)$`)

// Drawer reads the first property drawer that holds prefix+marker (PF_CLASS),
// with the lines it starts and ends on. Names come back upper case.
func Drawer(lines []string, prefix, marker string) (map[string]string, int, int) {
	start := -1
	props := map[string]string{}
	for i, l := range lines {
		t := strings.TrimSpace(l)
		if strings.EqualFold(t, ":PROPERTIES:") {
			start = i
			props = map[string]string{}
			continue
		}
		if start >= 0 && strings.EqualFold(t, ":END:") {
			if _, ok := props[prefix+marker]; ok {
				return props, start, i
			}
			start = -1
			continue
		}
		if start >= 0 {
			if m := propLine.FindStringSubmatch(l); m != nil {
				props[strings.ToUpper(m[1])] = strings.TrimSpace(m[2])
			}
		}
	}
	return nil, -1, -1
}

// SetProps rewrites some of the drawer's properties in place (set is keyed
// without the prefix), adding the missing ones at the end of the drawer. A
// value keeps the column the drawer's values start in.
func SetProps(lines []string, prefix, marker string, set map[string]string) ([]string, error) {
	_, start, end := Drawer(lines, prefix, marker)
	if start < 0 {
		return nil, fmt.Errorf("no :%s%s: property here", prefix, marker)
	}
	out := append([]string{}, lines...)
	done := map[string]bool{}
	// The column values start at, from the drawer's lines that have one: a
	// line written empty has lost its padding, and an added line has none.
	col := 0
	for i := start + 1; i < end; i++ {
		if m := propLine.FindStringSubmatch(out[i]); m != nil {
			head := strings.Index(out[i], ":"+m[1]+":") + len(m[1]) + 2
			if rest := out[i][head:]; strings.TrimSpace(rest) != "" {
				c := utf8.RuneCountInString(out[i][:head]) + len(rest) - len(strings.TrimLeft(rest, " "))
				if c > col {
					col = c
				}
			}
		}
	}
	padTo := func(head string) string {
		if n := utf8.RuneCountInString(head); col > n {
			return strings.Repeat(" ", col-n)
		}
		return " "
	}
	for i := start + 1; i < end; i++ {
		m := propLine.FindStringSubmatch(out[i])
		if m == nil {
			continue
		}
		k := strings.ToUpper(m[1])
		v, ok := set[strings.TrimPrefix(k, prefix)]
		if !ok || !strings.HasPrefix(k, prefix) {
			continue
		}
		head := out[i][:strings.Index(out[i], ":"+m[1]+":")+len(m[1])+2]
		pad := padTo(head)
		if rest := out[i][len(head):]; strings.TrimSpace(rest) != "" {
			if p := rest[:len(rest)-len(strings.TrimLeft(rest, " "))]; p != "" {
				pad = p
			}
		}
		out[i] = strings.TrimRight(head+pad+v, " ")
		done[k] = true
	}
	indent := out[start][:len(out[start])-len(strings.TrimLeft(out[start], " \t"))]
	keys := []string{}
	for k := range set {
		if !done[prefix+k] {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	add := []string{}
	for _, k := range keys {
		head := fmt.Sprintf("%s:%s%s:", indent, prefix, k)
		add = append(add, strings.TrimRight(head+padTo(head)+set[k], " "))
	}
	if len(add) > 0 {
		out = append(out[:end], append(add, out[end:]...)...)
	}
	return out, nil
}

// DrawerLines writes a drawer from ordered pairs (names without the prefix),
// the values lined up in one column.
func DrawerLines(prefix, indent string, props [][2]string) []string {
	w := 0
	for _, p := range props {
		if n := utf8.RuneCountInString(prefix + p[0]); n > w {
			w = n
		}
	}
	out := []string{indent + ":PROPERTIES:"}
	for _, p := range props {
		k := prefix + p[0]
		out = append(out, strings.TrimRight(fmt.Sprintf("%s:%s:%s %s", indent, k, strings.Repeat(" ", w-utf8.RuneCountInString(k)), p[1]), " "))
	}
	return append(out, indent+":END:")
}
