package ble

// paint.go: a fill or stroke value resolved for one theme into the paints a
// renderer or exporter draws.

import (
	"cmp"
	"slices"
)

// Color is an RGBA colour with 8-bit channels.
type Color struct{ R, G, B, A uint8 }

// EvalColor resolves a colour value: a hex string, a variable reference, or a
// {type: "color"} paint holding either.
func EvalColor(d *Document, v any, t Theme) (Color, bool) {
	v, err := d.Eval(v, t)
	if err != nil {
		return Color{}, false
	}
	switch v := v.(type) {
	case string:
		r, g, b, a, ok := ParseHexColor(v)
		return Color{r, g, b, a}, ok
	case map[string]any:
		if v["type"] == PaintColorType {
			return EvalColor(d, v["color"], t)
		}
	}
	return Color{}, false
}

// PaintKind identifies which kind of paint a Paint holds.
type PaintKind uint8

// Paint kind values.
const (
	SolidPaint PaintKind = iota + 1
	GradientPaint
	ImagePaint
	MeshPaint
	ShaderPaint
)

// GradientStop is one colour stop of a gradient.
type GradientStop struct {
	Color Color
	At    float64
}

// Paint is a fill or stroke entry resolved for one theme.
type Paint struct {
	Kind PaintKind
	// Index is the entry's position in the fill value, counting disabled ones.
	Index int
	// Raw is the entry as stored: a bare colour or a paint object.
	Raw any
	// Blend is the paint's blend mode; BlendModes[0] when it has none.
	Blend string
	// Opacity is the paint's own opacity, 1 when it has none.
	Opacity float64

	// Color is a solid paint's colour. For a gradient it is the first stop as
	// listed, which is what strokes and text use in its place. HasColor is
	// false when there is none or it does not resolve.
	Color    Color
	HasColor bool

	Gradient GradientSpec
	Stops    []GradientStop // evaluated, in position order

	Mesh       MeshSpec
	MeshColors []Color // evaluated, row-major; set when the grid is valid
}

// Object returns the paint as an object: a bare colour becomes
// {"type":"color"}. The result is shared with the document; do not edit it.
func (p *Paint) Object() map[string]any {
	if m, ok := p.Raw.(map[string]any); ok {
		return m
	}
	return map[string]any{"type": PaintColorType, "color": p.Raw}
}

// ResolvePaints appends the enabled paints of a fill or stroke value to dst in
// painting order, bottom first, with colours evaluated for t. Entries of an
// unknown type are left out.
func ResolvePaints(dst []Paint, d *Document, value any, t Theme) []Paint {
	switch value := value.(type) {
	case nil:
	case []any:
		for i, entry := range value {
			dst = appendPaint(dst, d, i, entry, t)
		}
	default:
		dst = appendPaint(dst, d, 0, value, t)
	}
	return dst
}

func appendPaint(dst []Paint, d *Document, index int, entry any, t Theme) []Paint {
	if !PaintEnabled(entry) {
		return dst
	}
	p := Paint{Index: index, Raw: entry, Blend: PaintBlendMode(entry), Opacity: 1}
	m, isObject := entry.(map[string]any)
	if isObject {
		p.Opacity = numberOr(m["opacity"], 1)
	}
	switch PaintType(entry) {
	case PaintColorType:
		p.Kind = SolidPaint
		if isObject {
			p.Color, p.HasColor = EvalColor(d, m["color"], t)
		} else {
			p.Color, p.HasColor = EvalColor(d, entry, t)
		}
	case PaintGradientType:
		p.Kind = GradientPaint
		p.Gradient = ReadGradient(m)
		p.resolveStops(d, m, t)
	case PaintImageType:
		p.Kind = ImagePaint
	case PaintMeshGradientType:
		p.Kind = MeshPaint
		p.Mesh = ReadMesh(m)
		if p.Mesh.Valid() {
			raw := MeshColors(m, p.Mesh)
			p.MeshColors = make([]Color, len(raw))
			for i, c := range raw {
				p.MeshColors[i], _ = EvalColor(d, c, t)
			}
		}
	case "shader":
		p.Kind = ShaderPaint
	default:
		return dst
	}
	return append(dst, p)
}

func (p *Paint) resolveStops(d *Document, m map[string]any, t Theme) {
	items, _ := m["colors"].([]any)
	p.Stops = make([]GradientStop, 0, len(items))
	for i, item := range items {
		stop, ok := item.(map[string]any)
		if !ok {
			continue
		}
		c, ok := EvalColor(d, stop["color"], t)
		if i == 0 {
			p.Color, p.HasColor = c, ok
		}
		if ok {
			p.Stops = append(p.Stops, GradientStop{c, numberOr(stop["position"], 0)})
		}
	}
	slices.SortStableFunc(p.Stops, func(a, b GradientStop) int { return cmp.Compare(a.At, b.At) })
}
