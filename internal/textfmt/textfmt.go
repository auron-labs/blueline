// Package textfmt formats text for people to read.
package textfmt

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/dustin/go-humanize"
)

// Truncate shortens s to at most limit runes, adding an ellipsis when it had
// to cut something.
func Truncate(s string, limit int) string {
	runes := []rune(s)
	if len(runes) <= limit {
		return s
	}
	return string(runes[:limit]) + "…"
}

// Capitalise upper-cases the first letter of s.
func Capitalise(s string) string {
	r, size := utf8.DecodeRuneInString(s)
	if size == 0 {
		return s
	}
	return string(unicode.ToUpper(r)) + s[size:]
}

// Plural is one when n is 1, otherwise many.
func Plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// Count is n with its thousands set apart and the noun for it: "1 file",
// "1,204 files".
func Count(n int, one, many string) string {
	return Thousands(n) + " " + Plural(n, one, many)
}

// Times is "once", "twice" or "5 times".
func Times(n int) string {
	switch n {
	case 1:
		return "once"
	case 2:
		return "twice"
	}
	return Thousands(n) + " times"
}

// Thousands writes n with its thousands set apart: 11,428.
func Thousands(n int) string { return humanize.Comma(int64(n)) }

// Percent is a share from 0 to 1 as a whole percentage. It rounds as fmt's
// %.0f does, an exact half to even: 0.125 is "12%".
func Percent(share float64) string {
	return strconv.FormatFloat(share*100, 'f', 0, 64) + "%"
}

// List joins parts as a sentence does: "a", "a and b" or "a, b and c".
func List(parts []string) string {
	if len(parts) < 2 {
		return strings.Join(parts, "")
	}
	return strings.Join(parts[:len(parts)-1], ", ") + " and " + parts[len(parts)-1]
}

// Elide keeps the first n items and, when there were more, ends with one that
// says how many were left out, from the format more ("and %d more"). It never
// writes into items.
func Elide(items []string, n int, more string) []string {
	if len(items) <= n {
		return items
	}
	return slices.Concat(items[:n], []string{fmt.Sprintf(more, len(items)-n)})
}
