package jsrun

import (
	"cmp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/agnivade/levenshtein"
)

// Similar returns up to limit of names that resemble name, closest first, for
// a "did you mean" hint. A name resembles another when one contains the other
// or they are a few edits apart; an "alias:" prefix does not count against a
// name that has none.
func Similar(name string, names []string, limit int) []string {
	name = strings.ToLower(name)
	type match struct {
		name string
		rank int // 0 when one contains the other, else the edit distance
	}
	var matches []match
	for _, candidate := range slices.Compact(slices.Sorted(slices.Values(names))) {
		key := strings.ToLower(candidate)
		if !strings.Contains(name, ":") {
			key = key[strings.LastIndexByte(key, ':')+1:]
		}
		switch d := levenshtein.ComputeDistance(name, key); {
		case strings.Contains(key, name) || strings.Contains(name, key):
			matches = append(matches, match{candidate, 0})
		case d <= max(2, utf8.RuneCountInString(name)/3):
			matches = append(matches, match{candidate, d})
		}
	}
	slices.SortStableFunc(matches, func(a, b match) int { return cmp.Compare(a.rank, b.rank) })
	out := make([]string, 0, min(limit, len(matches)))
	for _, m := range matches[:min(limit, len(matches))] {
		out = append(out, m.name)
	}
	return out
}
