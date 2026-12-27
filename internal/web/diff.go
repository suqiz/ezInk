package web

import "strings"

type line struct {
	Text, Class string
}

// Bound the work on large manuscripts. Keep unchanged lines between edits
// when both revisions have the same line count.
func diff(old, current string) []line {
	a, b := strings.Split(old, "\n"), strings.Split(current, "\n")
	var lines []line
	for len(a) > 0 && len(b) > 0 && a[0] == b[0] {
		lines = append(lines, line{a[0], ""})
		a, b = a[1:], b[1:]
	}
	end := len(b)
	original := b
	for len(a) > 0 && len(b) > 0 && a[len(a)-1] == b[len(b)-1] {
		a, b = a[:len(a)-1], b[:len(b)-1]
	}
	if len(a) == len(b) {
		for i := range a {
			if a[i] == b[i] {
				lines = append(lines, line{a[i], ""})
				continue
			}
			lines = append(lines, line{a[i], "removed"}, line{b[i], "added"})
		}
	} else {
		for _, s := range a {
			lines = append(lines, line{s, "removed"})
		}
		for _, s := range b {
			lines = append(lines, line{s, "added"})
		}
	}
	for _, s := range original[len(b):end] {
		lines = append(lines, line{s, ""})
	}
	return lines
}
