package editor

// render_blend.go composites fills and strokes that have a blend mode other
// than normal. The painter only paints source-over, so the paint is drawn to
// an offscreen layer and a shader that reads what is already painted beneath
// combines the two with the W3C compositing formulas.

import (
	"math"
	"slices"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"

	"penpoc/internal/pen"
)

// Stages of a node's blend layers, apart from those of its blur and text
// fills: each blended paint has a layer of its own because every layer must
// keep its pixels until the frame is drawn.
const blendStage = textResultStage + 1

// blendPass writes the source with its colour replaced by the blend of the
// source and the backdrop. Painted over that backdrop the shader's output
// gives the compositing formula's result: alpha is the source's, and the
// colour (1-ab)*Cs + ab*B(Cb,Cs) is weighted by it.
var blendPass = shader.MustCompile(`package main

var Mode int

func lum(c vec3) float {
	return 0.3*c.r + 0.59*c.g + 0.11*c.b
}

func clipColor(c vec3) vec3 {
	l := lum(c)
	n := min(c.r, min(c.g, c.b))
	x := max(c.r, max(c.g, c.b))
	if n < 0.0 {
		c = l + (c-l)*l/(l-n)
	}
	if x > 1.0 {
		c = l + (c-l)*(1.0-l)/(x-l)
	}
	return c
}

func setLum(c vec3, l float) vec3 {
	return clipColor(c + (l - lum(c)))
}

func sat(c vec3) float {
	return max(c.r, max(c.g, c.b)) - min(c.r, min(c.g, c.b))
}

func setSat(c vec3, s float) vec3 {
	n := min(c.r, min(c.g, c.b))
	x := max(c.r, max(c.g, c.b))
	if x > n {
		return (c - n) * s / (x - n)
	}
	return vec3(0)
}

func colorDodge(cb float, cs float) float {
	if cb == 0.0 {
		return 0.0
	}
	if cs >= 1.0 {
		return 1.0
	}
	return min(1.0, cb/(1.0-cs))
}

func colorBurn(cb float, cs float) float {
	if cb >= 1.0 {
		return 1.0
	}
	if cs <= 0.0 {
		return 0.0
	}
	return 1.0 - min(1.0, (1.0-cb)/cs)
}

func hardLight(cb float, cs float) float {
	if cs <= 0.5 {
		return cb * 2.0 * cs
	}
	s := 2.0*cs - 1.0
	return cb + s - cb*s
}

func softLight(cb float, cs float) float {
	if cs <= 0.5 {
		return cb - (1.0-2.0*cs)*cb*(1.0-cb)
	}
	d := sqrt(cb)
	if cb <= 0.25 {
		d = ((16.0*cb-12.0)*cb + 4.0) * cb
	}
	return cb + (2.0*cs-1.0)*(d-cb)
}

func blend(cb vec3, cs vec3) vec3 {
	if Mode == 1 {
		return min(cb, cs)
	}
	if Mode == 2 {
		return cb * cs
	}
	if Mode == 3 {
		return max(cb+cs-1.0, vec3(0))
	}
	if Mode == 4 {
		return vec3(colorBurn(cb.r, cs.r), colorBurn(cb.g, cs.g), colorBurn(cb.b, cs.b))
	}
	if Mode == 5 {
		return max(cb, cs)
	}
	if Mode == 6 {
		return cb + cs - cb*cs
	}
	if Mode == 7 {
		return min(cb+cs, vec3(1))
	}
	if Mode == 8 {
		return vec3(colorDodge(cb.r, cs.r), colorDodge(cb.g, cs.g), colorDodge(cb.b, cs.b))
	}
	if Mode == 9 {
		return vec3(hardLight(cs.r, cb.r), hardLight(cs.g, cb.g), hardLight(cs.b, cb.b))
	}
	if Mode == 10 {
		return vec3(softLight(cb.r, cs.r), softLight(cb.g, cs.g), softLight(cb.b, cs.b))
	}
	if Mode == 11 {
		return vec3(hardLight(cb.r, cs.r), hardLight(cb.g, cs.g), hardLight(cb.b, cs.b))
	}
	if Mode == 12 {
		return abs(cb - cs)
	}
	if Mode == 13 {
		return cb + cs - 2.0*cb*cs
	}
	if Mode == 14 {
		return setLum(setSat(cs, sat(cb)), lum(cb))
	}
	if Mode == 15 {
		return setLum(setSat(cb, sat(cs)), lum(cb))
	}
	if Mode == 16 {
		return setLum(cs, lum(cb))
	}
	if Mode == 17 {
		return setLum(cb, lum(cs))
	}
	return cs
}

func Fragment(dst vec4, pos vec2) vec4 {
	size := image0Size()
	s := image0Sample(clamp(pos/rectSize()*size, vec2(0.5), size-vec2(0.5)))
	if s.a <= 0.0 {
		return vec4(0)
	}
	cs := s.rgb / s.a
	b := backdropAt(pos)
	cb := vec3(0)
	if b.a > 0.0 {
		cb = clamp(b.rgb/b.a, vec3(0), vec3(1))
	}
	mixed := (1.0-b.a)*cs + b.a*clamp(blend(cb, cs), vec3(0), vec3(1))
	return vec4(mixed*s.a, s.a)
}
`)

// blendIndex is the number the shader knows a mode by; unknown modes are 0.
func blendIndex(mode string) int {
	return max(0, slices.Index(pen.BlendModes, mode))
}

// blendedPaint draws area of the paint that draw paints, composited with what
// is beneath it in the given blend mode. area is in the painter's units and
// must cover everything draw paints. Only that area is read and rewritten.
func (st *drawState) blendedPaint(p *ui.Painter, e *pen.Expanded, stage int, area ui.Rect, mode string, draw func(cp *ui.Painter)) {
	area = visibleArea(area, p.Visible())
	if area.W <= 0 || area.H <= 0 {
		return
	}
	// Layer pixels per painter unit.
	q := st.zoom * float64(p.Scale()) / float64(st.px(1))
	q = min(q, maxLayerSide/float64(area.W), maxLayerSide/float64(area.H))
	w, h := max(1, int(math.Ceil(float64(area.W)*q))), max(1, int(math.Ceil(float64(area.H)*q)))
	layer := st.layerCanvas(e, stage, w, h)
	layer.Draw(p, func(cp *ui.Painter) {
		to := ui.Scaling(float32(q), float32(q)).Then(ui.Translation(-area.X*float32(q), -area.Y*float32(q)))
		cp.Transform(to, 0, 0, func() { draw(cp) })
	})
	shown := ui.Rect{X: area.X, Y: area.Y, W: float32(float64(w) / q), H: float32(float64(h) / q)}
	blendPass.Draw(p, shown, shader.Options{
		Images:   [4]*ui.Bitmap{layer.Bitmap()},
		Uniforms: map[string]any{"Mode": blendIndex(mode)},
	})
}

// visibleArea is the part of area inside vis.
func visibleArea(area, vis ui.Rect) ui.Rect {
	x0, y0 := max(area.X, vis.X), max(area.Y, vis.Y)
	x1, y1 := min(area.X+area.W, vis.X+vis.W), min(area.Y+area.H, vis.Y+vis.H)
	return ui.Rect{X: x0, Y: y0, W: x1 - x0, H: y1 - y0}
}

// paintFills paints fills in order, compositing those with a blend mode with
// everything painted beneath them, the earlier fills included.
func (st *drawState) paintFills(p *ui.Painter, e *pen.Expanded, r ui.Rect, path *ui.Path, radius float32, fills []any, t pen.Theme, opacity float32) {
	for i, f := range fills {
		mode := pen.PaintBlendMode(f)
		if mode == pen.BlendModes[0] || !pen.PaintEnabled(f) {
			st.fill(p, e, r, path, radius, f, t, opacity)
			continue
		}
		area := r
		if path != nil {
			area = path.Bounds()
		}
		st.blendedPaint(p, e, blendStage+2*i, inflateRect(area, 1), mode, func(cp *ui.Painter) {
			st.fill(cp, e, r, path, radius, f, t, opacity)
		})
	}
}

func inflateRect(r ui.Rect, d float32) ui.Rect {
	return ui.Rect{X: r.X - d, Y: r.Y - d, W: r.W + 2*d, H: r.H + 2*d}
}
