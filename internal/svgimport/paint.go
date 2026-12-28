package svgimport

// paint.go turns fills and strokes into Blueline paints, fitting each
// gradient to the box of the layer it fills.

import (
	"blueline/internal/ble"
	"blueline/internal/rgba"
	"math"
	"strings"
)

// maxStops is the most colour stops the painter draws.
const maxStops = 32

// opacity reads a number or percentage limited to 0 to 1; unset is opaque.
func opacity(s string) float64 {
	v, ok := length(s, 1)
	if !ok {
		return 1
	}
	return max(0, min(1, v))
}

// colour reads a CSS colour, with currentColor taken from the color property.
func colour(value string, props properties) (rgba.Color, bool) {
	value = strings.TrimSpace(value)
	if strings.EqualFold(value, "currentColor") {
		value = props["color"]
		if value == "" || strings.EqualFold(value, "currentColor") {
			value = "black"
		}
	}
	return rgba.ParseStylesheet(value)
}

func withAlpha(c rgba.Color, k float64) rgba.Color { return c.WithAlpha(float64(c.A) / 255 * k) }

// shapeFrame is where a layer's shape sits, which gradients are fitted to.
type shapeFrame struct {
	// local is the shape's box in its own coordinates, and toRoot maps
	// those to the root frame.
	local  ble.Rect
	toRoot ble.Affine
	// box is the layer's box in the root frame.
	box ble.Rect
}

// paint is a fill or stroke value as a Blueline fill: a hex colour or a
// gradient object. It is nil for no paint.
func (c *converter) paint(value string, props properties, alpha float64, frame shapeFrame) any {
	value = strings.TrimSpace(value)
	if value == "none" || value == "transparent" {
		return nil
	}
	if ref, rest, ok := urlRef(value); ok {
		switch target := c.ids[ref]; {
		case target != nil && (target.name == "linearGradient" || target.name == "radialGradient"):
			return c.gradient(target, props, alpha, frame)
		case target != nil:
			c.unsupported(target.name + " fill")
		default:
			c.unsupported("external or missing paint reference")
		}
		if rest == "" {
			return nil
		}
		return c.paint(rest, props, alpha, frame)
	}
	col, ok := colour(value, props)
	if !ok {
		c.unsupported("colour " + value)
		return nil
	}
	return withAlpha(col, alpha).Hex()
}

// urlRef splits url(#id) from the fallback written after it. The id is empty
// for a reference out of the document.
func urlRef(value string) (id, fallback string, ok bool) {
	inner, ok := strings.CutPrefix(value, "url(")
	if !ok {
		return "", "", false
	}
	inner, fallback, ok = strings.Cut(inner, ")")
	if !ok {
		return "", "", false
	}
	id, local := strings.CutPrefix(strings.Trim(strings.TrimSpace(inner), `"'`), "#")
	if !local {
		id = ""
	}
	return id, strings.TrimSpace(fallback), true
}

// gradientDef is a gradient with what it takes from the gradients it refers
// to.
type gradientDef struct {
	attrs map[string]string
	stops []*element
}

func (c *converter) gradientDef(e *element) gradientDef {
	def := gradientDef{attrs: map[string]string{}}
	seen := map[*element]bool{}
	for e != nil && !seen[e] && len(seen) < maxHrefs {
		if !c.count(e) {
			break
		}
		seen[e] = true
		for k, v := range e.attrs {
			if _, ok := def.attrs[k]; !ok {
				def.attrs[k] = v
			}
		}
		if len(def.stops) == 0 {
			for _, child := range e.children {
				if child.name == "stop" {
					def.stops = append(def.stops, child)
				}
			}
		}
		href := e.attrs["href"]
		if href == "" {
			break
		}
		id, ok := strings.CutPrefix(href, "#")
		if !ok {
			c.unsupported("external reference")
		}
		e = c.ids[id]
	}
	return def
}

func (c *converter) stops(def gradientDef, props properties, alpha float64) []any {
	var out []any
	last := 0.0
	for _, s := range def.stops[:min(len(def.stops), maxStops)] {
		if !c.count(s) {
			break
		}
		own := c.cascade(props, s)
		value := own["stop-color"]
		if value == "" {
			value = "black"
		}
		col, ok := colour(value, own)
		if !ok {
			c.unsupported("colour " + value)
			continue
		}
		at, _ := length(s.attrs["offset"], 1)
		last = max(last, min(1, at))
		out = append(out, map[string]any{
			"color":    withAlpha(col, alpha*opacity(own["stop-opacity"])).Hex(),
			"position": ble.RoundTo(last, 4),
		})
	}
	return out
}

// gradient fits the gradient element e to the layer in frame.
func (c *converter) gradient(e *element, props properties, alpha float64, frame shapeFrame) any {
	def := c.gradientDef(e)
	stops := c.stops(def, props, alpha)
	if len(stops) == 0 {
		return nil
	}
	solid := stops[len(stops)-1].(map[string]any)["color"]
	if len(stops) == 1 || frame.box.W <= 0 || frame.box.H <= 0 {
		return solid
	}
	if s := def.attrs["spreadMethod"]; s != "" && s != "pad" {
		c.unsupported("gradient spread " + s)
	}

	// m maps the gradient's coordinates to the root frame.
	m := parseTransform(def.attrs["gradientTransform"])
	wholeW, wholeH := c.viewport.W, c.viewport.H
	if def.attrs["gradientUnits"] != "userSpaceOnUse" {
		if frame.local.W <= 0 || frame.local.H <= 0 {
			return solid
		}
		m = m.Then(ble.Affine{frame.local.W, 0, 0, frame.local.H, frame.local.X, frame.local.Y})
		wholeW, wholeH = 1, 1
	}
	m = m.Then(frame.toRoot)
	if math.Abs(m[0]*m[3]-m[1]*m[2]) < 1e-12 {
		return solid
	}
	at := func(name, otherwise string, whole float64) float64 {
		if v, ok := length(def.attrs[name], whole); ok {
			return v
		}
		v, _ := length(otherwise, whole)
		return v
	}
	origin := ble.Point{X: frame.box.X, Y: frame.box.Y}
	paint := map[string]any{"type": "gradient", "colors": stops}
	spec := ble.GradientSpec{Type: "linear", SizeW: 1, SizeH: 1}
	var ok bool
	if e.name == "radialGradient" {
		cx, cy := at("cx", "50%", wholeW), at("cy", "50%", wholeH)
		diagonal := math.Hypot(wholeW, wholeH) / math.Sqrt2
		r := at("r", "50%", diagonal)
		if _, set := def.attrs["fx"]; set && at("fx", "50%", wholeW) != cx {
			c.unsupported("gradient focal point")
		}
		if _, set := def.attrs["fy"]; set && at("fy", "50%", wholeH) != cy {
			c.unsupported("gradient focal point")
		}
		spec, ok = radialSpec(m, ble.Point{X: cx, Y: cy}, r, origin, frame.box.W, frame.box.H)
		paint["gradientType"] = "radial"
	} else {
		from := ble.Point{X: at("x1", "0%", wholeW), Y: at("y1", "0%", wholeH)}
		to := ble.Point{X: at("x2", "100%", wholeW), Y: at("y2", "0%", wholeH)}
		spec, ok = linearSpec(spec, m, from, to, origin, frame.box.W, frame.box.H)
		paint["gradientType"] = "linear"
	}
	if !ok {
		return solid
	}
	ble.WriteGradient(paint, spec)
	return paint
}

// linearSpec places a linear gradient in a box of w by h. Under m the lines of
// one colour need not stay square to the line from..to, so the line is found
// from how fast the colour changes across the frame.
func linearSpec(spec ble.GradientSpec, m ble.Affine, from, to, origin ble.Point, w, h float64) (ble.GradientSpec, bool) {
	v := to.Sub(from)
	square := v.X*v.X + v.Y*v.Y
	if square < 1e-12 {
		return spec, false
	}
	inv := m.Linear().Invert()
	gx := (inv[0]*v.X + inv[1]*v.Y) / square
	gy := (inv[2]*v.X + inv[3]*v.Y) / square
	steep := gx*gx + gy*gy
	if steep < 1e-18 {
		return spec, false
	}
	start := m.Apply(from).Sub(origin)
	dx, dy := gx/steep, gy/steep
	spec.Rotation = math.Atan2(-dx, -dy) * 180 / math.Pi
	spec.CenterX, spec.CenterY = (start.X+dx/2)/w, (start.Y+dy/2)/h
	sin, cos := math.Sincos(spec.Rotation * math.Pi / 180)
	spec.SizeH = math.Hypot(dx, dy) / (math.Abs(w*sin) + math.Abs(h*cos))
	return spec, true
}

// radialSpec places the circle of radius r about centre, carried through m,
// which makes an ellipse of it.
func radialSpec(m ble.Affine, centre ble.Point, r float64, origin ble.Point, w, h float64) (ble.GradientSpec, bool) {
	if r <= 0 {
		return ble.GradientSpec{}, false
	}
	// The singular values and angle of m's linear part are the ellipse's
	// radii and turn.
	e, f := (m[0]+m[3])/2, (m[0]-m[3])/2
	g, k := (m[1]+m[2])/2, (m[1]-m[2])/2
	q, p := math.Hypot(e, k), math.Hypot(f, g)
	turn := (math.Atan2(k, e) + math.Atan2(g, f)) / 2
	at := m.Apply(centre).Sub(origin)
	return ble.GradientSpec{
		Type:    "radial",
		CenterX: at.X / w, CenterY: at.Y / h,
		SizeW: 2 * r * (q + p) / w, SizeH: 2 * r * math.Abs(q-p) / h,
		Rotation: -turn * 180 / math.Pi,
	}, true
}

// firstColour is the colour a stroke of paint takes: the painter strokes a
// gradient in its first.
func firstColour(paint any) (string, bool) {
	switch p := paint.(type) {
	case string:
		return p, true
	case map[string]any:
		if stops, ok := p["colors"].([]any); ok && len(stops) > 0 {
			s, _ := stops[0].(map[string]any)
			c, ok := s["color"].(string)
			return c, ok
		}
	}
	return "", false
}
