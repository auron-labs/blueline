package editor

// icons.go resolves `icon` nodes to the bundled Lucide set. The schema's
// `library` also names Feather, whose icons Lucide continues, so both draw
// from the same set; the Material Symbols and Phosphor libraries are not
// bundled.

//go:generate go run ../../cmd/genlucide

import (
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/egoist/mygo/ui"
)

// lucideAliases maps names Lucide has since renamed, and the names the
// editor's earlier icon subset used, to the current icon.
var lucideAliases = map[string]string{
	"home": "house", "edit": "square-pen", "edit-2": "pencil", "edit-3": "pen-line",
	"trash-2": "trash", "sidebar": "panel-left", "unlock": "lock-open",
	"user-circle": "circle-user", "wand-2": "wand-sparkles", "loader-2": "loader-circle",
	"alert-circle": "circle-alert", "alert-octagon": "octagon-alert", "alert-triangle": "triangle-alert",
	"check-circle": "circle-check", "check-circle-2": "circle-check-big", "check-square": "square-check",
	"x-circle": "circle-x", "x-octagon": "octagon-x", "x-square": "square-x",
	"plus-circle": "circle-plus", "plus-square": "square-plus",
	"minus-circle": "circle-minus", "minus-square": "square-minus",
	"help-circle":        "circle-question-mark",
	"arrow-up-circle":    "circle-arrow-up",
	"arrow-down-circle":  "circle-arrow-down",
	"arrow-left-circle":  "circle-arrow-left",
	"arrow-right-circle": "circle-arrow-right",
	"more-horizontal":    "ellipsis", "more-vertical": "ellipsis-vertical",
	"pie-chart": "chart-pie", "line-chart": "chart-line",
}

// canonicalIconName lowercases a name and turns spaces and underscores into
// hyphens, so "Arrow_Right" finds arrow-right.
func canonicalIconName(name string) string {
	name = strings.ToLower(strings.TrimSpace(name))
	return strings.NewReplacer("_", "-", " ", "-").Replace(name)
}

// iconLibraryBundled reports whether library names a set drawn from Lucide.
// An unset library means Lucide, the editor's default.
func iconLibraryBundled(library string) bool {
	switch strings.ToLower(strings.TrimSpace(library)) {
	case "", "lucide", "feather":
		return true
	}
	return false
}

// resolveIconName returns the Lucide name for a library and icon name. When
// there is none it returns why, worded for the person fixing the node.
func resolveIconName(library, name string) (string, string) {
	if !iconLibraryBundled(library) {
		return "", fmt.Sprintf("the %q icon library is not bundled; use a Lucide icon name", library)
	}
	canonical := canonicalIconName(name)
	if canonical == "" {
		return "", "no icon name is set"
	}
	if target, ok := lucideAliases[canonical]; ok {
		canonical = target
	}
	if _, ok := lucideAccessors[canonical]; ok {
		return canonical, ""
	}
	return "", fmt.Sprintf("there is no Lucide icon named %q", name)
}

// lookupIcon returns the SVG for a library and icon name, or why there is
// none.
func lookupIcon(library, name string) (*ui.SVG, string) {
	canonical, problem := resolveIconName(library, name)
	if problem != "" {
		return nil, problem
	}
	return lucideAccessors[canonical](), ""
}

// iconNames lists every Lucide icon name, sorted.
var iconNames = sync.OnceValue(func() []string {
	names := make([]string, 0, len(lucideAccessors))
	for name := range lucideAccessors {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
})

// searchIcons returns up to limit icon names matching every word of query:
// names starting with the query first, then names with a hyphen-separated
// word starting with it, then the rest. A renamed icon's old name finds its
// current icon.
func searchIcons(query string, limit int) []string {
	canonical := canonicalIconName(query)
	if canonical == "" || limit <= 0 {
		return nil
	}
	words := strings.Split(canonical, "-")
	type match struct {
		name string
		rank int
	}
	var matches []match
	for _, name := range iconNames() {
		if !containsAll(name, words) {
			continue
		}
		rank := 3
		switch {
		case name == canonical:
			rank = 0
		case strings.HasPrefix(name, canonical):
			rank = 1
		case strings.Contains(name, "-"+canonical):
			rank = 2
		}
		matches = append(matches, match{name, rank})
	}
	if target, ok := lucideAliases[canonical]; ok {
		matches = append(matches, match{target, 0})
	}
	slices.SortStableFunc(matches, func(a, b match) int {
		if a.rank != b.rank {
			return a.rank - b.rank
		}
		return strings.Compare(a.name, b.name)
	})
	var out []string
	for _, m := range matches {
		if len(out) == limit {
			break
		}
		if !slices.Contains(out, m.name) {
			out = append(out, m.name)
		}
	}
	return out
}

func containsAll(name string, words []string) bool {
	for _, word := range words {
		if !strings.Contains(name, word) {
			return false
		}
	}
	return true
}
