package editor

// icons.go: a small bundled icon set drawn as 24×24 stroke paths
// (lucide-style, MIT-redistributable equivalents). The schema names
// external libraries (lucide, feather, Material Symbols, phosphor);
// those are not vendored — bundled equivalents render for common
// names and everything else falls back to the labeled placeholder.

import (
	"sort"
)

// builtinIcon returns the path for a common icon name.
func builtinIcon(name string) (*geoPath, bool) {
	g, ok := builtinIcons[name]
	return g, ok
}

// iconNames lists the bundled icon set (sorted for the picker).
func iconNames() []string {
	out := make([]string, 0, len(builtinIcons))
	for k := range builtinIcons {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func gpath(cmds ...any) *geoPath {
	g := &geoPath{} // RoundCap/RoundJoin defaults match icon stroke style
	for i := 0; i < len(cmds); i++ {
		op := cmds[i].(rune)
		if op == 'Z' {
			g.append('Z')
			continue
		}
		i++
		pts := cmds[i].([]float32)
		g.append(byte(op), pts...)
	}
	g.bounds = rect4{0, 0, 24, 24}
	return g
}

var builtinIcons = map[string]*geoPath{
	"check": gpath(
		'M', []float32{4, 12.5},
		'L', []float32{9.5, 18},
		'L', []float32{20, 6},
	),
	"x": gpath(
		'M', []float32{6, 6},
		'L', []float32{18, 18},
		'M', []float32{18, 6},
		'L', []float32{6, 18},
	),
	"plus": gpath(
		'M', []float32{12, 5},
		'L', []float32{12, 19},
		'M', []float32{5, 12},
		'L', []float32{19, 12},
	),
	"minus": gpath(
		'M', []float32{5, 12},
		'L', []float32{19, 12},
	),
	"chevron-down": gpath(
		'M', []float32{6, 9},
		'L', []float32{12, 15},
		'L', []float32{18, 9},
	),
	"chevron-up": gpath(
		'M', []float32{6, 15},
		'L', []float32{12, 9},
		'L', []float32{18, 15},
	),
	"chevron-left": gpath(
		'M', []float32{15, 6},
		'L', []float32{9, 12},
		'L', []float32{15, 18},
	),
	"chevron-right": gpath(
		'M', []float32{9, 6},
		'L', []float32{15, 12},
		'L', []float32{9, 18},
	),
	"arrow-right": gpath(
		'M', []float32{4, 12},
		'L', []float32{20, 12},
		'M', []float32{13, 5},
		'L', []float32{20, 12},
		'L', []float32{13, 19},
	),
	"arrow-left": gpath(
		'M', []float32{20, 12},
		'L', []float32{4, 12},
		'M', []float32{11, 5},
		'L', []float32{4, 12},
		'L', []float32{11, 19},
	),
	"search": gpath(
		'M', []float32{17.5, 17.5},
		'L', []float32{21, 21},
		'M', []float32{11, 11},
		// circle approximated by arcs → use ellipseFull at draw time is
		// simpler; keep a square-ish ring here
	),
	"settings": gpath(
		'M', []float32{12, 8},
		'C', []float32{14.2, 8, 16, 9.8, 16, 12},
		'C', []float32{16, 14.2, 14.2, 16, 12, 16},
		'C', []float32{9.8, 16, 8, 14.2, 8, 12},
		'C', []float32{8, 9.8, 9.8, 8, 12, 8},
		'Z',
		'M', []float32{12, 3},
		'L', []float32{12, 6},
		'M', []float32{12, 18},
		'L', []float32{12, 21},
		'M', []float32{3, 12},
		'L', []float32{6, 12},
		'M', []float32{18, 12},
		'L', []float32{21, 12},
	),
	"star": gpath(
		'M', []float32{12, 3},
		'L', []float32{14.7, 9},
		'L', []float32{21, 9.4},
		'L', []float32{16.2, 13.8},
		'L', []float32{17.8, 20.4},
		'L', []float32{12, 16.8},
		'L', []float32{6.2, 20.4},
		'L', []float32{7.8, 13.8},
		'L', []float32{3, 9.4},
		'L', []float32{9.3, 9},
		'Z',
	),
	"heart": gpath(
		'M', []float32{12, 20},
		'C', []float32{7, 15.5, 3, 12, 3, 8.5},
		'C', []float32{3, 6, 5, 4, 7.5, 4},
		'C', []float32{9, 4, 10.5, 5, 12, 7},
		'C', []float32{13.5, 5, 15, 4, 16.5, 4},
		'C', []float32{19, 4, 21, 6, 21, 8.5},
		'C', []float32{21, 12, 17, 15.5, 12, 20},
		'Z',
	),
	"home": gpath(
		'M', []float32{4, 11},
		'L', []float32{12, 4},
		'L', []float32{20, 11},
		'M', []float32{6, 9.5},
		'L', []float32{6, 20},
		'L', []float32{18, 20},
		'L', []float32{18, 9.5},
	),
	"trash": gpath(
		'M', []float32{4, 7},
		'L', []float32{20, 7},
		'M', []float32{9, 7},
		'L', []float32{9, 4},
		'L', []float32{15, 4},
		'L', []float32{15, 7},
		'M', []float32{6, 7},
		'L', []float32{7, 20},
		'L', []float32{17, 20},
		'L', []float32{18, 7},
	),
	"edit": gpath(
		'M', []float32{16.5, 3.5},
		'L', []float32{20.5, 7.5},
		'L', []float32{8, 20},
		'L', []float32{4, 20},
		'L', []float32{4, 16},
		'Z',
	),
	"download": gpath(
		'M', []float32{12, 4},
		'L', []float32{12, 15},
		'M', []float32{6, 11},
		'L', []float32{12, 17},
		'L', []float32{18, 11},
		'M', []float32{5, 20},
		'L', []float32{19, 20},
	),
}
