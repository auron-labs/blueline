package benchdoc

import (
	"blueline/internal/rgba"
	"fmt"
	"math"
	"path/filepath"
	"strings"
)

// Artwork metrics: ArtPlacements instances of Artboards illustrations, each
// of ShapesPerArtboard vector layers.
const (
	Artboards         = 6
	ShapesPerArtboard = 60
	ArtPlacements     = 24

	artSide      = 512
	artShown     = 320
	artGap       = 40
	artColumns   = 6
	pathSegments = 24
)

// Artwork writes an art file of illustrations drawn with paths, ellipses,
// gradients and strokes, and a design that places them scaled.
func Artwork(dir string) (Paths, error) { return artwork(dir, false) }

// ShadedArtwork is Artwork with shadows and grain on some of its layers.
func ShadedArtwork(dir string) (Paths, error) { return artwork(dir, true) }

func artwork(dir string, shaded bool) (Paths, error) {
	p := Paths{Design: filepath.Join(dir, "gallery.ble"), Library: filepath.Join(dir, "drawings.art.ble")}
	boards := make([]any, Artboards)
	for i := range boards {
		boards[i] = artboard(i, shaded)
	}
	if err := writeJSON(p.Library, map[string]any{
		"version": "1", "blueline": map[string]any{"schemaVersion": 1, "art": map[string]any{}}, "children": boards,
	}); err != nil {
		return p, err
	}
	placed := make([]any, ArtPlacements)
	for i := range placed {
		placed[i] = map[string]any{
			"id": fmt.Sprintf("p%d", i), "type": "ref", "ref": fmt.Sprintf("art:board%d", i%Artboards),
			"x": float64(i%artColumns) * (artShown + artGap), "y": float64(i/artColumns) * (artShown + artGap), "width": artShown,
		}
	}
	return p, writeJSON(p.Design, map[string]any{
		"version": "1", "imports": map[string]any{"art": "drawings.art.ble"}, "children": placed,
	})
}

func artboard(i int, shaded bool) map[string]any {
	shapes := make([]any, ShapesPerArtboard)
	for n := range shapes {
		shapes[n] = artShape(fmt.Sprintf("b%d-s%d", i, n), i, n, shaded)
	}
	return map[string]any{
		"id": fmt.Sprintf("board%d", i), "type": "frame", "name": fmt.Sprintf("Drawing %d", i),
		"x": float64(i) * (artSide + artGap), "y": 0, "width": artSide, "height": artSide,
		"layout": "none", "clip": true, "fill": "#FBF3E4", "children": shapes,
	}
}

func artShape(id string, board, n int, shaded bool) map[string]any {
	colour := rgba.Color{R: channel(40 + n*37), G: channel(90 + n*59 + board*31), B: channel(150 + n*83), A: 255}.Hex()
	side := float64(60 + n*29%140)
	shape := map[string]any{
		"id": id, "type": "path", "width": side, "height": side,
		"x": float64(n * 71 % (artSide - 60)), "y": float64(n * 113 % (artSide - 60)),
		"geometry": blob(board*ShapesPerArtboard + n), "fill": colour,
	}
	switch n % 6 {
	case 1:
		shape["fill"] = map[string]any{"type": "gradient", "gradientType": "linear", "rotation": float64(n * 17 % 360), "colors": []any{
			map[string]any{"color": colour, "position": 0}, map[string]any{"color": "#FFFFFF", "position": 1},
		}}
	case 2:
		shape["fillRule"] = "evenodd"
	case 3:
		shape["stroke"], shape["strokeWidth"] = "#2B2B33", 3
	case 4:
		shape["type"] = "ellipse"
		delete(shape, "geometry")
	}
	if shaded {
		switch n % 12 {
		case 0:
			shape["effect"] = map[string]any{"type": "shadow", "shadowType": "outer", "offset": map[string]any{"x": 4, "y": 8}, "blur": 12, "color": "#00000066"}
		case 3:
			shape["effect"] = map[string]any{"type": "shadow", "shadowType": "outer", "offset": map[string]any{"x": 6, "y": 6}, "blur": 0, "color": "#5A3A2E"}
		case 8:
			shape["effect"] = map[string]any{"type": "shadow", "shadowType": "inner", "offset": map[string]any{"x": 0, "y": 6}, "blur": 8, "color": "#00000066"}
		case 10:
			shape["effect"] = map[string]any{"type": "noise", "size": 2, "color": "#00000040"}
		}
	}
	return shape
}

func channel(v int) uint8 { return uint8(v % 256) } //nolint:gosec // G115: the modulo keeps it in byte range

// blob is the path data of a wavy closed outline, as a drawing traced to
// curves has: seed sets how it waves.
func blob(seed int) string {
	at := func(step float64) (x, y float64) {
		angle := step / pathSegments * 2 * math.Pi
		r := 40 + 9*math.Sin(angle*float64(3+seed%5)+float64(seed))
		return 50 + r*math.Cos(angle), 50 + r*math.Sin(angle)
	}
	var out strings.Builder
	x, y := at(0)
	fmt.Fprintf(&out, "M%.2f %.2f", x, y)
	for i := range pathSegments {
		x1, y1 := at(float64(i) + 0.33)
		x2, y2 := at(float64(i) + 0.67)
		x3, y3 := at(float64(i) + 1)
		fmt.Fprintf(&out, "C%.2f %.2f %.2f %.2f %.2f %.2f", x1, y1, x2, y2, x3, y3)
	}
	out.WriteString("Z")
	return out.String()
}
