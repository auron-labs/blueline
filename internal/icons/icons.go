// Package icons resolves `icon` nodes to the bundled icon sets: Lucide (which
// also draws the format's Feather library, whose icons Lucide continues),
// Material Symbols in three styles, and Phosphor, and to Iconify artwork
// loaded into memory by the session. This package never fetches it.
package icons

//go:generate go run ../../cmd/genlucide
//go:generate go run ../../cmd/genicons

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"embed"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/egoist/mygo/ui"
)

// lucideAliases maps names Lucide has renamed, and legacy names, to the
// current icon.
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

// Canonical lowercases a name and turns spaces and underscores into
// hyphens, so "Arrow_Right" finds arrow-right.
func Canonical(name string) string {
	name = strings.ToLower(strings.TrimSpace(name))
	return canonicalReplacer.Replace(name)
}

var canonicalReplacer = strings.NewReplacer("_", "-", " ", "-")

// iconData holds the Material Symbols and Phosphor sets, one gzipped file per
// style or weight, written by `go generate ./internal/icons`.
//
//go:embed icondata/*.tsv.gz
var iconData embed.FS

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
			g.byCanon[Canonical(name)] = name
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

type Library struct {
	Value string   // what the picker writes to `library`
	Label string   // what the picker shows
	keys  []string // canonical names accepted in `library`
	// sets is nil for Lucide and Iconify; otherwise it picks the style for a node weight.
	sets    func(weight float64) *glyphSet
	iconify bool
}

func materialSet(style string) func(float64) *glyphSet {
	set := &glyphSet{file: "material-" + style + ".tsv.gz", viewBox: "0 -960 960 960"}
	return func(float64) *glyphSet { return set }
}

// phosphorSets maps the format's 100-700 weight to the nearest weight Phosphor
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

var Libraries = []Library{
	{Value: "lucide", Label: "Lucide", keys: []string{"lucide", "feather"}},
	{Value: "Material Symbols Outlined", Label: "Material Outlined", keys: []string{"material-symbols-outlined"}, sets: materialSet("outlined")},
	{Value: "Material Symbols Rounded", Label: "Material Rounded", keys: []string{"material-symbols-rounded"}, sets: materialSet("rounded")},
	{Value: "Material Symbols Sharp", Label: "Material Sharp", keys: []string{"material-symbols-sharp"}, sets: materialSet("sharp")},
	{Value: "phosphor", Label: "Phosphor", keys: []string{"phosphor"}, sets: phosphorSets()},
	{Value: IconifyLibrary, Label: "Iconify", keys: []string{IconifyLibrary}, iconify: true},
}

// FindLibrary returns the library a `library` value names; an unset value
// means Lucide, the editor's default.
func FindLibrary(library string) (*Library, bool) {
	key := Canonical(library)
	for i := range Libraries {
		if key == "" && i == 0 || slices.Contains(Libraries[i].keys, key) {
			return &Libraries[i], true
		}
	}
	return nil, false
}

type Ref struct {
	lib    *Library
	weight float64
	name   string
}

// Resolve finds an icon by library and name. When there is none it
// returns why, worded for the person fixing the node.
func Resolve(library, name string, weight float64) (Ref, string) {
	lib, ok := FindLibrary(library)
	if !ok {
		return Ref{}, fmt.Sprintf("there is no %q icon library; use %s", library, libraryChoices())
	}
	if lib.iconify {
		canonical, valid := ParseIconifyName(name)
		if !valid {
			return Ref{}, fmt.Sprintf("%q is not an Iconify icon name: use the form \"prefix:name\" with lowercase letters, digits and single hyphens", name)
		}
		return Ref{lib, weight, canonical}, ""
	}
	canonical := Canonical(name)
	if canonical == "" {
		return Ref{}, "no icon name is set"
	}
	if lib.sets == nil {
		if target, ok := lucideAliases[canonical]; ok {
			canonical = target
		}
		if _, ok := lucideAccessors[canonical]; ok {
			return Ref{lib, weight, canonical}, ""
		}
		return Ref{}, fmt.Sprintf("there is no Lucide icon named %q", name)
	}
	set := lib.sets(weight)
	set.load()
	if real, ok := set.byCanon[canonical]; ok {
		return Ref{lib, weight, real}, ""
	}
	return Ref{}, fmt.Sprintf("there is no %s icon named %q", lib.Label, name)
}

func libraryChoices() string {
	values := make([]string, len(Libraries))
	for i, lib := range Libraries {
		values[i] = lib.Value
	}
	return strings.Join(values, ", ")
}

func (r Ref) SVG() *ui.SVG {
	if r.lib.iconify {
		if artwork := r.iconifyArtwork(); artwork != nil {
			return artwork.svg
		}
		return nil
	}
	if r.lib.sets == nil {
		return lucideAccessors[r.name]()
	}
	return r.lib.sets(r.weight).svg(r.name)
}

// Lookup returns the SVG for a library, icon name and weight, or why
// there is none. Iconify artwork must already have been loaded by the session.
func Lookup(library, name string, weight float64) (*ui.SVG, string) {
	ref, problem := Resolve(library, name, weight)
	if problem != "" {
		return nil, problem
	}
	if ref.IsIconify() {
		if svg := ref.SVG(); svg != nil {
			return svg, ""
		}
		return nil, iconifyProblem(ref.name, ref.IconifyStatus())
	}
	return ref.SVG(), ""
}

func libraryNames(lib *Library) []string {
	if lib.iconify {
		return nil
	}
	if lib.sets != nil {
		set := lib.sets(0)
		set.load()
		return set.names
	}
	return lucideNames()
}

var lucideNames = sync.OnceValue(func() []string {
	names := make([]string, 0, len(lucideAccessors))
	for name := range lucideAccessors {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
})

// Search returns up to limit icon names matching every word of query:
// names starting with the query first, then names with a hyphen-separated
// word starting with it, then the rest. A renamed icon's old name finds its
// current icon.
func Search(lib *Library, query string, limit int) []string {
	canonical := Canonical(query)
	if canonical == "" || limit <= 0 {
		return nil
	}
	words := strings.Split(canonical, "-")
	type match struct {
		name string
		rank int
	}
	var matches []match
	for _, name := range libraryNames(lib) {
		key := Canonical(name)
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
	if target, ok := lucideAliases[canonical]; ok && lib.sets == nil && !lib.iconify {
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

// lucideMarkup holds the shapes of every Lucide icon by name, written by
// `go generate ./internal/icons`.
//
//go:embed lucide_markup.json.gz
var lucideMarkup []byte

var lucideShapes = sync.OnceValue(func() map[string]string {
	zr, err := gzip.NewReader(bytes.NewReader(lucideMarkup))
	if err != nil {
		return nil
	}
	defer zr.Close()
	var shapes map[string]string
	if err := json.NewDecoder(zr).Decode(&shapes); err != nil {
		return nil
	}
	return shapes
})

// Drawing is an icon's shapes and the view box they are drawn in. Lucide
// icons are strokes (Outline); Material and Phosphor icons are filled.
// Iconify drawings carry their own artwork: PreserveColors says their palette
// is part of the artwork rather than the node ink, and UsesCurrentColor says
// some of it follows the node ink.
type Drawing struct {
	ViewBox          string
	Inner            string
	Outline          bool
	Iconify          bool
	PreserveColors   bool
	UsesCurrentColor bool
}

// Drawing returns the shapes of a resolved icon; ok is false when the bundled
// markup has none for it.
func (r Ref) Drawing() (Drawing, bool) {
	if r.lib.iconify {
		if artwork := r.iconifyArtwork(); artwork != nil {
			return artwork.drawing, true
		}
		return Drawing{}, false
	}
	if r.lib.sets == nil {
		shapes, found := lucideShapes()[r.name]
		return Drawing{ViewBox: "0 0 24 24", Inner: shapes, Outline: true}, found
	}
	set := r.lib.sets(r.weight)
	return Drawing{ViewBox: set.viewBox, Inner: fmt.Sprintf(`<path d="%s"/>`, set.paths[r.name])}, true
}

// Name is the icon's canonical name in its library.
func (r Ref) Name() string { return r.name }
