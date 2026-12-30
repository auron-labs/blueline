package svgimport

// shapes.go converts the basic shapes, paths and text.

import (
	"blueline/internal/ble"
	"blueline/internal/render"
	"fmt"
	"maps"
	"math"
	"strconv"
	"strings"

	"github.com/auron-labs/mygo/ui"
)

// pathData is the outline of a shape element as SVG path data, "" for one
// that draws nothing.
func (c *converter) pathData(e *element) string {
	num := func(name string, whole float64) float64 {
		v, _ := length(e.attrs[name], whole)
		return v
	}
	x, y := func(name string) float64 { return num(name, c.viewport.W) }, func(name string) float64 { return num(name, c.viewport.H) }
	switch e.name {
	case "path":
		return e.attrs["d"]
	case "rect":
		r := c.rect(e)
		if r.box.W <= 0 || r.box.H <= 0 {
			return ""
		}
		b, rx, ry := r.box, r.rx, r.ry
		if rx <= 0 || ry <= 0 {
			return fmt.Sprintf("M%g %gH%gV%gH%gZ", b.X, b.Y, b.X+b.W, b.Y+b.H, b.X)
		}
		return fmt.Sprintf("M%[1]g %[2]gH%[3]gA%[9]g %[10]g 0 0 1 %[4]g %[5]gV%[6]gA%[9]g %[10]g 0 0 1 %[3]g %[7]gH%[1]gA%[9]g %[10]g 0 0 1 %[8]g %[6]gV%[5]gA%[9]g %[10]g 0 0 1 %[1]g %[2]gZ",
			b.X+rx, b.Y, b.X+b.W-rx, b.X+b.W, b.Y+ry, b.Y+b.H-ry, b.Y+b.H, b.X, rx, ry)
	case "circle", "ellipse":
		cx, cy := x("cx"), y("cy")
		rx, ry := c.radii(e)
		if rx <= 0 || ry <= 0 {
			return ""
		}
		return fmt.Sprintf("M%[1]g %[2]gA%[3]g %[4]g 0 1 1 %[5]g %[2]gA%[3]g %[4]g 0 1 1 %[1]g %[2]gZ", cx+rx, cy, rx, ry, cx-rx)
	case "line":
		return fmt.Sprintf("M%g %gL%g %g", x("x1"), y("y1"), x("x2"), y("y2"))
	case "polyline", "polygon":
		v := numbers(e.attrs["points"])
		if len(v) < 4 {
			return ""
		}
		var b strings.Builder
		op := "M"
		for i := 0; i+1 < len(v); i += 2 {
			fmt.Fprintf(&b, "%s%g %g", op, v[i], v[i+1])
			op = "L"
		}
		if e.name == "polygon" {
			b.WriteByte('Z')
		}
		return b.String()
	}
	return ""
}

type svgRect struct {
	box    ble.Rect
	rx, ry float64
}

func (c *converter) rect(e *element) svgRect {
	num := func(name string, whole float64) (float64, bool) { return length(e.attrs[name], whole) }
	var r svgRect
	r.box.X, _ = num("x", c.viewport.W)
	r.box.Y, _ = num("y", c.viewport.H)
	r.box.W, _ = num("width", c.viewport.W)
	r.box.H, _ = num("height", c.viewport.H)
	rx, hasX := num("rx", c.viewport.W)
	ry, hasY := num("ry", c.viewport.H)
	if !hasX {
		rx = ry
	}
	if !hasY {
		ry = rx
	}
	r.rx, r.ry = max(0, min(rx, r.box.W/2)), max(0, min(ry, r.box.H/2))
	return r
}

func (c *converter) radii(e *element) (rx, ry float64) {
	if e.name == "circle" {
		r, _ := length(e.attrs["r"], math.Hypot(c.viewport.W, c.viewport.H)/math.Sqrt2)
		return r, r
	}
	rx, hasX := length(e.attrs["rx"], c.viewport.W)
	ry, hasY := length(e.attrs["ry"], c.viewport.H)
	if !hasX {
		rx = ry
	}
	if !hasY {
		ry = rx
	}
	return rx, ry
}

// stroke is a shape's stroke as node properties, empty without one.
func (c *converter) stroke(props properties, frame shapeFrame) map[string]any {
	value := props["stroke"]
	if value == "" || value == "none" {
		return nil
	}
	width := 1.0
	if v, ok := length(props["stroke-width"], c.viewport.W); ok {
		width = v
	}
	scale, uniform := strokeScale(frame.toRoot)
	width *= scale
	paint := c.paint(value, props, opacity(props["stroke-opacity"]), frame)
	colour, ok := firstColour(paint)
	if !ok || width <= 0 {
		return nil
	}
	if _, gradient := paint.(map[string]any); gradient {
		c.unsupported("gradient stroke, drawn in its first colour")
	}
	if !uniform {
		c.unsupported("stroke stretched unevenly, drawn at one width")
	}
	if v := props["stroke-dasharray"]; v != "" && v != "none" {
		c.unsupported("dashed stroke")
	}
	out := map[string]any{"stroke": colour, "strokeWidth": round(width)}
	if v := props["stroke-linecap"]; v == "round" || v == "square" {
		out["strokeLinecap"] = v
	}
	if v := props["stroke-linejoin"]; v == "round" || v == "bevel" {
		out["strokeLinejoin"] = v
	}
	return out
}

// shape converts a shape element: an upright rectangle or ellipse stays one,
// and anything else is a path.
func (c *converter) shape(e *element, ctx context) (layer, bool) {
	data := c.pathData(e)
	if data == "" {
		return layer{}, false
	}
	geometry, err := render.ParseSVGPath(data)
	if err != nil {
		c.unsupported("invalid path data")
		return layer{}, false
	}
	path := outline{geometry.Cmds}
	local, ok := path.bounds(ble.IdentityAffine)
	if !ok || len(path.cmds) == 0 {
		return layer{}, false
	}
	box, ok := path.bounds(ctx.toRoot)
	if !ok {
		return layer{}, false
	}
	frame := shapeFrame{local: local, toRoot: ctx.toRoot, box: box}
	props := map[string]any{"x": round(box.X), "y": round(box.Y), "width": round(box.W), "height": round(box.H)}

	fill := ctx.props["fill"]
	if fill == "" {
		fill = "black"
	}
	// A line encloses nothing to fill.
	if e.name != "line" {
		if paint := c.paint(fill, ctx.props, opacity(ctx.props["fill-opacity"]), frame); paint != nil {
			props["fill"] = paint
		}
	}
	stroke := c.stroke(ctx.props, frame)
	for k, v := range stroke {
		props[k] = v
	}
	if props["fill"] == nil && len(stroke) == 0 {
		return layer{}, false
	}

	typ := c.plainShape(e, ctx.toRoot, len(stroke) > 0, props)
	if typ == "" {
		typ = "path"
		maps.Copy(props, c.pathProps(path, ctx.toRoot, box))
		if ctx.props["fill-rule"] == "evenodd" {
			props["fillRule"] = "evenodd"
		}
	}
	return layer{node: ble.NewNode(c.newID(typ), typ, props), box: box}, true
}

// pathProps are the box and geometry of a path node drawing path, carried
// through toRoot to box.
func (c *converter) pathProps(path outline, toRoot ble.Affine, box ble.Rect) map[string]any {
	return map[string]any{
		"x": round(box.X), "y": round(box.Y), "width": round(box.W), "height": round(box.H),
		"geometry": render.SVGPathData(func(b render.PathBuilder) {
			path.draw(b, toRoot, ble.Point{X: box.X, Y: box.Y})
		}),
		// The view box keeps the geometry at its own size; without one the
		// painter would fit the curves' control points to the box.
		"viewBox": []any{0.0, 0.0, round(box.W), round(box.H)},
	}
}

// plainShape is the node type that draws e as it is, adding its corner radius,
// or "" when it takes a path.
func (c *converter) plainShape(e *element, toRoot ble.Affine, stroked bool, props map[string]any) string {
	if !axisAligned(toRoot) {
		return ""
	}
	switch e.name {
	case "circle", "ellipse":
		return "ellipse"
	case "rect":
		// The painter draws a rectangle's stroke inside its box, where SVG
		// centres it on the edge.
		if stroked {
			return ""
		}
		r := c.rect(e)
		if r.rx > 0 && r.ry > 0 {
			sx, sy := math.Abs(toRoot[0]), math.Abs(toRoot[3])
			if math.Abs(r.rx*sx-r.ry*sy) > 0.01 {
				return ""
			}
			props["cornerRadius"] = round(r.rx * sx)
		}
		return "rectangle"
	}
	return ""
}

// run is a stretch of text placed by one x and y.
type run struct {
	x, y  float64
	text  []string
	props properties
}

// runs splits a <text> where a <tspan> places itself.
func (c *converter) runs(e *element, props properties, x, y float64) ([]run, error) {
	var tooMany error
	out := []run{{x: x, y: y, props: props}}
	var walk func(e *element, props properties)
	walk = func(e *element, props properties) {
		for _, p := range e.parts {
			child := p.child
			// A <tspan> is drawn as much as a shape is, and <use> repeats it.
			if child != nil && (child.name == "tspan" || child.name == "a" || child.name == "textPath") {
				c.drawn++
				if c.drawn > maxElements || !c.count(child) {
					tooMany = errTooComplex
				}
			}
			switch {
			case tooMany != nil:
				return
			case child == nil:
				out[len(out)-1].text = append(out[len(out)-1].text, p.text)
			case child.name == "tspan" || child.name == "a":
				own := c.cascade(props, child)
				last := out[len(out)-1]
				nx, hasX := length(child.attrs["x"], c.viewport.W)
				ny, hasY := length(child.attrs["y"], c.viewport.H)
				dy, hasDY := length(child.attrs["dy"], c.viewport.H)
				if hasX || hasY || hasDY && dy != 0 {
					if !hasX {
						nx = last.x
					}
					if !hasY {
						ny = last.y
					}
					out = append(out, run{x: nx, y: ny + dy, props: own})
				} else if own["fill"] != props["fill"] || own["font-weight"] != props["font-weight"] || own["font-size"] != props["font-size"] {
					c.unsupported("mixed styles within a line of text")
				}
				walk(child, own)
			case child.name == "textPath":
				c.unsupported("text on a path")
				walk(child, props)
			}
		}
	}
	walk(e, props)
	return out, tooMany
}

func (c *converter) text(e *element, ctx context) ([]layer, error) {
	x, _ := length(e.attrs["x"], c.viewport.W)
	y, _ := length(e.attrs["y"], c.viewport.H)
	m := ctx.toRoot
	scale, uniform := strokeScale(m)
	if !uniform || m[0]*m[3]-m[1]*m[2] < 0 {
		c.unsupported("skewed, stretched or mirrored text")
	}
	turn := math.Atan2(m[1], m[0]) * 180 / math.Pi
	if v := ctx.props["stroke"]; v != "" && v != "none" {
		c.unsupported("text stroke")
	}

	runs, err := c.runs(e, ctx.props, x, y)
	if err != nil {
		return nil, err
	}
	var out []layer
	for _, r := range runs {
		content := strings.Join(strings.Fields(strings.Join(r.text, "")), " ")
		if content == "" {
			continue
		}
		if c.measured += len(content); c.measured > maxText {
			return nil, errTooComplex
		}
		size := 16.0
		if v, ok := length(r.props["font-size"], 16); ok && v > 0 {
			size = v
		}
		size *= scale
		spacing, _ := length(r.props["letter-spacing"], size)
		spacing *= scale
		weight, ok := ble.ParseFontWeight(r.props["font-weight"])
		if !ok {
			weight = 400
		}
		italic := r.props["font-style"] == "italic" || r.props["font-style"] == "oblique"
		font := ui.Font{Family: r.props["font-family"], Size: float32(size), Weight: int(weight), Italic: italic}
		width := 0.0
		for _, g := range ui.Shape(content, font) {
			width = max(width, float64(g.X+g.Advance))
		}
		width += spacing * float64(len([]rune(content)))
		metrics := font.Metrics()
		// SVG places the baseline; a layer is placed by its top left, which
		// it also turns about.
		left := 0.0
		switch r.props["text-anchor"] {
		case "middle":
			left = -width / 2
		case "end":
			left = -width
		}
		at := m.Apply(ble.Point{X: r.x, Y: r.y})
		up := ble.Rotate(ble.Point{X: left, Y: -float64(metrics.Ascent)}, turn)
		top := ble.Point{X: at.X + up.X, Y: at.Y + up.Y}
		box := ble.Rect{X: top.X, Y: top.Y, W: width, H: float64(metrics.Ascent + metrics.Descent)}

		props := map[string]any{
			"x": round(top.X), "y": round(top.Y), "width": "fit_content", "height": "fit_content",
			"content": content, "fontSize": round(size),
		}
		if family := r.props["font-family"]; family != "" {
			props["fontFamily"] = strings.Trim(family, `"'`)
		}
		if weight != 400 {
			props["fontWeight"] = strconv.Itoa(int(weight))
		}
		if italic {
			props["fontStyle"] = "italic"
		}
		if spacing != 0 {
			props["letterSpacing"] = round(spacing)
		}
		if turn != 0 {
			props["rotation"] = round(turn)
		}
		fill := r.props["fill"]
		if fill == "" {
			fill = "black"
		}
		frame := shapeFrame{local: ble.Rect{X: r.x + left/scale, Y: r.y - box.H/scale, W: box.W / scale, H: box.H / scale}, toRoot: m, box: box}
		if paint := c.paint(fill, r.props, opacity(r.props["fill-opacity"]), frame); paint != nil {
			props["fill"] = paint
		} else {
			continue
		}
		out = append(out, layer{node: ble.NewNode(c.newID("text"), "text", props), box: box})
	}
	return out, nil
}
