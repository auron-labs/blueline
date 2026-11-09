package editor

// icons.go resolves `icon` nodes to the bundled icon sets: Lucide (which also
// draws the schema's Feather library, whose icons Lucide continues), Material
// Symbols in three styles, and Phosphor.

//go:generate go run ../../cmd/genlucide
//go:generate go run ../../cmd/genicons

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"embed"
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

// iconData holds the Material Symbols and Phosphor sets, one gzipped file per
// style or weight, written by `go generate ./internal/editor`.
//
//go:embed icondata/*.tsv.gz
var iconData embed.FS

// glyphSet is one style of a filled icon library, decoded on first use.
type glyphSet struct {
	file    string
	viewBox string

	once    sync.Once
	paths   map[string]string // icon name to path data
	byCanon map[string]string // canonical name to icon name
	names   []string          // sorted
	svgs    sync.Map          // icon name to *ui.SVG
}

func (g *glyphSet) load() {
	g.once.Do(func() {
		g.paths, g.byCanon = map[string]string{}, map[string]string{}
		raw, err := iconData.ReadFile("icondata/" + g.file)
		if err != nil {
			panic(err)
		}
		zr, err := gzip.NewReader(bytes.NewReader(raw))
		if err != nil {
			panic(err)
		}
		defer zr.Close()
		scanner := bufio.NewScanner(zr)
		scanner.Buffer(nil, 1<<20)
		for scanner.Scan() {
			name, d, ok := strings.Cut(scanner.Text(), "\t")
			if !ok {
				continue
			}
			g.paths[name] = d
			g.byCanon[canonicalIconName(name)] = name
			g.names = append(g.names, name)
		}
		if err := scanner.Err(); err != nil {
			panic(err)
		}
	})
}

func (g *glyphSet) svg(name string) *ui.SVG {
	if cached, ok := g.svgs.Load(name); ok {
		return cached.(*ui.SVG)
	}
	svg := ui.MustParseSVG([]byte(fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="%s" fill="currentColor"><path d="%s"/></svg>`, g.viewBox, g.paths[name])))
	cached, _ := g.svgs.LoadOrStore(name, svg)
	return cached.(*ui.SVG)
}

// iconLibrary is a library the schema's `library` property can name.
type iconLibrary struct {
	value string   // what the picker writes to `library`
	label string   // what the picker shows
	keys  []string // canonical names accepted in `library`
	// sets is nil for Lucide; otherwise it picks the style for a node weight.
	sets func(weight float64) *glyphSet
}

func materialSet(style string) func(float64) *glyphSet {
	set := &glyphSet{file: "material-" + style + ".tsv.gz", viewBox: "0 -960 960 960"}
	return func(float64) *glyphSet { return set }
}

// phosphorSets maps the schema's 100-700 weight to the nearest weight Phosphor
// draws.
func phosphorSets() func(float64) *glyphSet {
	mk := func(w string) *glyphSet { return &glyphSet{file: "phosphor-" + w + ".tsv.gz", viewBox: "0 0 256 256"} }
	thin, light, regular, bold := mk("thin"), mk("light"), mk("regular"), mk("bold")
	return func(weight float64) *glyphSet {
		switch {
		case weight <= 0:
			return regular
		case weight < 200:
			return thin
		case weight < 350:
			return light
		case weight <= 500:
			return regular
		}
		return bold
	}
}

var iconLibraries = []iconLibrary{
	{value: "lucide", label: "Lucide", keys: []string{"lucide", "feather"}},
	{value: "Material Symbols Outlined", label: "Material Outlined", keys: []string{"material-symbols-outlined"}, sets: materialSet("outlined")},
	{value: "Material Symbols Rounded", label: "Material Rounded", keys: []string{"material-symbols-rounded"}, sets: materialSet("rounded")},
	{value: "Material Symbols Sharp", label: "Material Sharp", keys: []string{"material-symbols-sharp"}, sets: materialSet("sharp")},
	{value: "phosphor", label: "Phosphor", keys: []string{"phosphor"}, sets: phosphorSets()},
}

// findIconLibrary returns the library a `library` value names; an unset value
// means Lucide, the editor's default.
func findIconLibrary(library string) (*iconLibrary, bool) {
	key := canonicalIconName(library)
	for i := range iconLibraries {
		if key == "" && i == 0 || slices.Contains(iconLibraries[i].keys, key) {
			return &iconLibraries[i], true
		}
	}
	return nil, false
}

// iconRef is a resolved icon: its library, drawing weight and exact name.
type iconRef struct {
	lib    *iconLibrary
	weight float64
	name   string
}

// resolveIcon finds an icon by library and name. When there is none it
// returns why, worded for the person fixing the node.
func resolveIcon(library, name string, weight float64) (iconRef, string) {
	lib, ok := findIconLibrary(library)
	if !ok {
		return iconRef{}, fmt.Sprintf("there is no %q icon library; use %s", library, iconLibraryChoices())
	}
	canonical := canonicalIconName(name)
	if canonical == "" {
		return iconRef{}, "no icon name is set"
	}
	if lib.sets == nil {
		if target, ok := lucideAliases[canonical]; ok {
			canonical = target
		}
		if _, ok := lucideAccessors[canonical]; ok {
			return iconRef{lib, weight, canonical}, ""
		}
		return iconRef{}, fmt.Sprintf("there is no Lucide icon named %q", name)
	}
	set := lib.sets(weight)
	set.load()
	if real, ok := set.byCanon[canonical]; ok {
		return iconRef{lib, weight, real}, ""
	}
	return iconRef{}, fmt.Sprintf("there is no %s icon named %q", lib.label, name)
}

func iconLibraryChoices() string {
	values := make([]string, len(iconLibraries))
	for i, lib := range iconLibraries {
		values[i] = lib.value
	}
	return strings.Join(values, ", ")
}

func (r iconRef) svg() *ui.SVG {
	if r.lib.sets == nil {
		return lucideAccessors[r.name]()
	}
	return r.lib.sets(r.weight).svg(r.name)
}

// lookupIcon returns the SVG for a library, icon name and weight, or why
// there is none.
func lookupIcon(library, name string, weight float64) (*ui.SVG, string) {
	ref, problem := resolveIcon(library, name, weight)
	if problem != "" {
		return nil, problem
	}
	return ref.svg(), ""
}

// iconLibraryNames lists a library's icon names, sorted.
func iconLibraryNames(lib *iconLibrary) []string {
	if lib.sets != nil {
		set := lib.sets(0)
		set.load()
		return set.names
	}
	return lucideNames()
}

// lucideNames lists every Lucide icon name, sorted.
var lucideNames = sync.OnceValue(func() []string {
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
func searchIcons(lib *iconLibrary, query string, limit int) []string {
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
	for _, name := range iconLibraryNames(lib) {
		key := canonicalIconName(name)
		if !containsAll(key, words) {
			continue
		}
		rank := 3
		switch {
		case key == canonical:
			rank = 0
		case strings.HasPrefix(key, canonical):
			rank = 1
		case strings.Contains(key, "-"+canonical):
			rank = 2
		}
		matches = append(matches, match{name, rank})
	}
	if target, ok := lucideAliases[canonical]; ok && lib.sets == nil {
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
