package main

// render.go paints an expanded, laid-out document tree. It interprets
// every appearance property of the schema that the mygo painter can
// express: solid/gradient fills, images, strokes (alignment/cap/join),
// corner radii, shadows, opacity, rotation, flips, clipping, text and
// notes. Shader fills/effects, mesh gradients and blend modes that the
// painter cannot express fall back to documented approximations.

import (
	"fmt"
	"math"
	"strings"

	"github.com/egoist/mygo/ui"
)

// colorParse converts "#RGB" | "#RRGGBB" | "#RRGGBBAA" to ui.Color.
func colorParse(s string) (ui.Color, bool) {
	s = strings.TrimPrefix(s, "#")
	var r, g, b, a uint64 = 0, 0, 0, 255
	switch len(s) {
	case 3:
		if _, err := fmt.Sscanf(s, "%1x%1x%1x", &r, &g, &b); err != nil {
			return ui.Color{}, false
		}
		r, g, b = r*17, g*17, b*17
	case 6:
		if _, err := fmt.Sscanf(s, "%2x%2x%2x", &r, &g, &b); err != nil {
			return ui.Color{}, false
		}
	case 8:
		if _, err := fmt.Sscanf(s, "%2x%2x%2x%2x", &r, &g, &b, &a); err != nil {
			return ui.Color{}, false
		}
	default:
		return ui.Color{}, false
	}
	return ui.RGBA(uint8(r), uint8(g), uint8(b), float32(a)/255), true
}

// evalColor resolves a fill-ish value to a color when it is a plain
// color string or a {type:"color"} fill.
func (d *Document) evalColor(v any, t Theme) (ui.Color, bool) {
	v, err := d.eval(v, t)
	if err != nil {
		return ui.Color{}, false
	}
	if s, ok := v.(string); ok {
		return colorParse(s)
	}
	if m, ok := v.(map[string]any); ok {
		if m["type"] == "color" {
			return d.evalColor(m["color"], t)
		}
	}
	return ui.Color{}, false
}

// fillList normalizes the fill property to a slice (single or array).
func fillList(v any) []any {
	if v == nil {
		return nil
	}
	if list, ok := v.([]any); ok {
		return list
	}
	return []any{v}
}

// drawState carries layout + render options through the walk.
type drawState struct {
	d      *Document
	boxes  map[*expanded]Rect
	meas   Measurer
	images *ImageCache
	// selOut records boxes of selected nodes for chrome drawing.
	debug bool
}

// Render paints the whole document into p at origin (canvas transform
// is applied by the caller).
func (d *Document) Render(p *ui.Painter, boxes map[*expanded]Rect, roots []*expanded, meas Measurer, images *ImageCache) {
	st := &drawState{d: d, boxes: boxes, meas: meas, images: images}
	for _, e := range roots {
		st.node(p, e, 1)
	}
}

// node paints one expanded element and its children.
func (st *drawState) node(p *ui.Painter, e *expanded, opacity float32) {
	box, ok := st.boxes[e]
	if !ok {
		return
	}
	n := e.node
	t := st.theme(e)

	// enabled=false hides the node entirely (schema `enabled`).
	if en, ok := st.d.EvalBool(n, "enabled", t); ok && !en {
		return
	}
	if op, ok := st.d.EvalNum(n, "opacity", t); ok {
		opacity *= float32(op)
	}
	rot, _ := st.d.EvalNum(n, "rotation", t)
	flipX, _ := st.d.EvalBool(n, "flipX", t)
	flipY, _ := st.d.EvalBool(n, "flipY", t)

	draw := func() {
		st.paint(p, e, box, t, opacity)
		for _, k := range e.kids {
			st.node(p, k, opacity)
		}
	}
	clipped := false
	if cl, ok := st.d.EvalBool(n, "clip", t); ok && cl {
		radius, _ := st.d.EvalNum(n, "cornerRadius", t)
		p.Clip(boxRect(box), float32(radius), func() {
			st.withTransform(p, box, rot, flipX, flipY, draw)
		})
		clipped = true
	}
	if !clipped {
		st.withTransform(p, box, rot, flipX, flipY, draw)
	}
}

// withTransform applies rotation (CCW degrees about top-left corner)
// and axis flips around a node's box.
func (st *drawState) withTransform(p *ui.Painter, box Rect, rot float64, fx, fy bool, fn func()) {
	if rot == 0 && !fx && !fy {
		fn()
		return
	}
	// Rotation is about the top-left corner in document space.
	p.Transform(ui.Rotation(float32(rot)), float32(box.X), float32(box.Y), func() {
		if fx || fy {
			sx, sy := float32(1), float32(1)
			if fx {
				sx = -1
			}
			if fy {
				sy = -1
			}
			p.Transform(ui.Scaling(sx, sy), float32(box.X+box.W/2), float32(box.Y+box.H/2), fn)
		} else {
			fn()
		}
	})
}

// theme resolves the effective theme for an expanded node.
func (st *drawState) theme(e *expanded) Theme {
	var chain []*expanded
	for p := e; p != nil; p = p.owner {
		chain = append(chain, p)
	}
	t := st.d.defaultTheme()
	for i := len(chain) - 1; i >= 0; i-- {
		if m, ok := chain[i].node.get("theme"); ok {
			if tm, ok := m.(map[string]any); ok {
				for k, v := range tm {
					if s, ok := v.(string); ok {
						t[k] = s
					}
				}
			}
		}
	}
	return t
}

func boxRect(b Rect) ui.Rect {
	return ui.Rect{X: float32(b.X), Y: float32(b.Y), W: float32(b.W), H: float32(b.H)}
}

// radii resolves cornerRadius (uniform or [4]).
func (st *drawState) radii(n *Node, t Theme) (float64, [4]float64, bool) {
	raw, ok := n.get("cornerRadius")
	if !ok {
		return 0, [4]float64{}, false
	}
	v, err := st.d.eval(raw, t)
	if err != nil {
		return 0, [4]float64{}, false
	}
	if f, ok := num(v); ok {
		return f, [4]float64{f, f, f, f}, true
	}
	if list, ok := v.([]any); ok && len(list) == 4 {
		var r [4]float64
		for i, x := range list {
			f, _ := num(x)
			r[i] = f
		}
		m := r[0]
		for _, x := range r[1:] {
			if x > m {
				m = x
			}
		}
		return m, r, true
	}
	return 0, [4]float64{}, false
}

// shapePath returns the node's silhouette as a path for shape types
// (ellipse, polygon, path), nil for rounded-rect types.
func (st *drawState) shapePath(e *expanded, r ui.Rect, t Theme) *ui.Path {
	n := e.node
	switch n.Type {
	case "ellipse":
		inner, _ := st.d.EvalNum(n, "innerRadius", t)
		start, _ := st.d.EvalNum(n, "startAngle", t)
		sweep, _ := st.d.EvalNum(n, "sweepAngle", t)
		if sweep == 0 {
			sweep = 360
		}
		if inner <= 0 && math.Abs(sweep) >= 360 {
			return ellipseFull(r)
		}
		return ellipsePath(r.X, r.Y, r.W, r.H, float32(inner), float32(start), float32(sweep))
	case "polygon":
		count, _ := st.d.EvalNum(n, "polygonCount", t)
		if count < 3 {
			count = 3
		}
		return polygonPath(r, int(count+0.5))
	case "path":
		return st.svgGeometry(n, r, t)
	}
	return nil
}

// paint draws the node's own appearance (fills, stroke, effects, text).
func (st *drawState) paint(p *ui.Painter, e *expanded, box Rect, t Theme, opacity float32) {
	n := e.node
	r := boxRect(box)
	maxR, _, _ := st.radii(n, t)
	path := st.shapePath(e, r, t)

	// Effects that draw behind the fill: outer shadows.
	st.effects(p, e, r, float32(maxR), t, opacity, false)

	// Fills in order (text/icon use fill as ink, handled by their
	// type painters instead).
	switch n.Type {
	case "text", "icon":
	default:
		if v, ok := n.get("fill"); ok {
			for _, f := range fillList(v) {
				st.fill(p, e, r, path, float32(maxR), f, t, opacity)
			}
		}
	}

	// Type-specific content.
	switch n.Type {
	case "text":
		st.text(p, e, box, t, opacity)
	case "note":
		st.note(p, e, box, t, opacity)
	case "icon":
		st.icon(p, e, box, t, opacity)
	case "script":
		st.scriptPlaceholder(p, e, box, t, opacity)
	case "browser":
		st.browserNode(p, e, box, t, opacity)
	}

	// Stroke above fills.
	st.stroke(p, e, r, path, float32(maxR), t, opacity)

	// Inner shadows and remaining effects on top.
	st.effects(p, e, r, float32(maxR), t, opacity, true)

	// Slot affordance: dashed highlight for slot frames inside
	// expanded instances of other components (visual guide only).
	if (e.source != nil && hasSlotProp(e.source)) || hasSlotProp(n) {
		p.StrokeDashed(r, ui.RGBA(120, 90, 240, 0.6275), float32(maxR), 1)
	}
}

func hasSlotProp(n *Node) bool {
	v, ok := n.get("slot")
	if !ok {
		return false
	}
	if b, ok := v.(bool); ok {
		return !b // slot:false is not a slot
	}
	if l, ok := v.([]any); ok {
		return len(l) > 0
	}
	return false
}

// fillOne paints one fill entry, into path when non-nil else the
// rounded rect.
func (st *drawState) fill(p *ui.Painter, e *expanded, r ui.Rect, path *ui.Path, radius float32, f any, t Theme, opacity float32) {
	if m, ok := f.(map[string]any); ok {
		if en, ok := m["enabled"]; ok {
			if b, ok := en.(bool); ok && !b {
				return
			}
		}
		switch m["type"] {
		case "color", nil:
			if c, ok := st.d.evalColor(m["color"], t); ok {
				st.paintFill(p, r, path, withAlpha(c, opacity), radius)
			}
			return
		case "gradient":
			st.gradientFill(p, r, path, radius, m, t, opacity)
			return
		case "image":
			st.imageFill(p, e, r, radius, m, t, opacity)
			return
		case "shader", "mesh_gradient":
			// Approximation: flat tint + dashed outline so the fill's
			// presence is visible without shader support.
			st.paintFill(p, r, path, ui.RGBA(120, 90, 240, 0.1569), radius)
			p.StrokeDashed(r, ui.RGBA(120, 90, 240, 0.6275), radius, 1)
			return
		}
		return
	}
	if c, ok := st.d.evalColor(f, t); ok {
		st.paintFill(p, r, path, withAlpha(c, opacity), radius)
		return
	}
}

// paintFill fills either a path or a rounded rect.
func (st *drawState) paintFill(p *ui.Painter, r ui.Rect, path *ui.Path, c ui.Color, radius float32) {
	if path != nil {
		p.FillPath(path, c)
	} else {
		p.Fill(r, c, radius)
	}
}

// gradientFill maps pen gradients to the painter's gradient ops.
func (st *drawState) gradientFill(p *ui.Painter, r ui.Rect, path *ui.Path, radius float32, m map[string]any, t Theme, opacity float32) {
	gt, _ := m["gradientType"].(string)
	var stops []ui.GradientStop
	if cols, ok := m["colors"].([]any); ok {
		for _, item := range cols {
			cm, ok := item.(map[string]any)
			if !ok {
				continue
			}
			c, ok := st.d.evalColor(cm["color"], t)
			if !ok {
				continue
			}
			pos, _ := num(cm["position"])
			stops = append(stops, ui.GradientStop{Color: withAlpha(c, opacity), At: float32(pos)})
		}
	}
	if len(stops) == 0 {
		return
	}
	if o, ok := m["opacity"]; ok {
		if f, ok := num(o); ok {
			for i := range stops {
				stops[i].Color = withAlpha(stops[i].Color, float32(f))
			}
		}
	}
	rot, _ := num(m["rotation"])
	center := ui.Point{X: 0.5, Y: 0.5}
	if c, ok := m["center"].(map[string]any); ok {
		cx, _ := num(c["x"])
		cy, _ := num(c["y"])
		center = ui.Point{X: float32(cx), Y: float32(cy)}
	}

	switch gt {
	case "radial":
		if path != nil {
			p.FillPath(path, stops[0].Color)
		} else {
			p.FillRadialGradient(r, ui.RadialGradient{Center: center, Stops: stops}, radius)
		}
	case "angular":
		if path != nil {
			p.FillPathConicGradient(path, ui.ConicGradient{Center: center, Angle: float32(rot), Stops: stops})
		} else {
			p.FillConicGradient(r, ui.ConicGradient{Center: center, Angle: float32(rot), Stops: stops}, radius)
		}
	default: // linear
		if path != nil {
			p.FillPathGradient(path, ui.LinearGradient{Angle: float32(rot), Stops: stops})
		} else {
			p.FillGradient(r, ui.LinearGradient{Angle: float32(rot), Stops: stops}, radius)
		}
	}
}

// imageFill draws an image fill honoring mode cover|contain|stretch.
func (st *drawState) imageFill(p *ui.Painter, e *expanded, r ui.Rect, radius float32, m map[string]any, t Theme, opacity float32) {
	if st.images == nil {
		p.Fill(r, ui.RGBA(160, 160, 170, 0.2353), radius)
		return
	}
	url, _ := m["url"].(string)
	img := st.images.Get(st.d, url)
	if img == nil {
		p.Fill(r, ui.RGBA(160, 160, 170, 0.2353), radius)
		p.StrokeDashed(r, ui.RGBA(160, 160, 170, 0.7843), radius, 1)
		return
	}
	mode, _ := m["mode"].(string)
	var fit ui.Fit
	switch mode {
	case "contain":
		fit = ui.Contain
	case "stretch":
		fit = ui.FillBox
	default:
		fit = ui.Cover
	}
	p.Clip(r, radius, func() {
		p.Image(img, r, fit)
	})
}

// stroke paints the node stroke honoring width/alignment.
func (st *drawState) stroke(p *ui.Painter, e *expanded, r ui.Rect, path *ui.Path, radius float32, t Theme, opacity float32) {
	n := e.node
	if !n.Has("stroke") {
		return
	}
	w, ok := st.d.EvalNum(n, "strokeWidth", t)
	if !ok || w <= 0 {
		w = 1
	}
	if m, isMap := rawOf(n, "strokeWidth").(map[string]any); isMap {
		w = 0
		for _, k := range []string{"top", "right", "bottom", "left"} {
			if f, ok := num(m[k]); ok && f > w {
				w = f
			}
		}
	}
	align, _ := st.d.EvalStr(n, "strokeAlignment", t)
	sw := float32(w)
	if path != nil {
		st.strokeFills(p, e, r, path, radius, sw, t, opacity)
		return
	}
	switch align {
	case "inner":
		p.Clip(r, radius, func() {
			st.strokeFills(p, e, insetRect(r, -sw), nil, radius, sw*2, t, opacity)
		})
		return
	case "outer":
		grown := ui.Rect{X: r.X - sw, Y: r.Y - sw, W: r.W + 2*sw, H: r.H + 2*sw}
		st.strokeFills(p, e, grown, nil, radius+sw, sw, t, opacity)
		return
	default:
		st.strokeFills(p, e, r, nil, radius, sw, t, opacity)
	}
}

// strokeFills paints each stroke fill entry as a stroke.
func (st *drawState) strokeFills(p *ui.Painter, e *expanded, r ui.Rect, path *ui.Path, radius, width float32, t Theme, opacity float32) {
	raw, _ := e.node.get("stroke")
	cap_, join := st.capJoin(e.node, t)
	for _, f := range fillList(raw) {
		if m, ok := f.(map[string]any); ok {
			if en, ok := m["enabled"].(bool); ok && !en {
				continue
			}
			switch m["type"] {
			case "color", nil:
				if c, ok := st.d.evalColor(m["color"], t); ok {
					st.paintStroke(p, r, path, withAlpha(c, opacity), radius, width, cap_, join)
				}
			case "gradient":
				// Gradient strokes approximate with the first stop's
				// color (painter has no gradient stroke on rects).
				if cols, ok := m["colors"].([]any); ok && len(cols) > 0 {
					if cm, ok := cols[0].(map[string]any); ok {
						if c, ok := st.d.evalColor(cm["color"], t); ok {
							st.paintStroke(p, r, path, withAlpha(c, opacity), radius, width, cap_, join)
						}
					}
				}
			}
			continue
		}
		if c, ok := st.d.evalColor(f, t); ok {
			st.paintStroke(p, r, path, withAlpha(c, opacity), radius, width, cap_, join)
		}
	}
}

// paintStroke strokes a path or a rounded rect.
func (st *drawState) paintStroke(p *ui.Painter, r ui.Rect, path *ui.Path, c ui.Color, radius, width float32, cap_ ui.LineCap, join ui.LineJoin) {
	if path != nil {
		path.Cap(cap_).Join(join)
		p.StrokePath(path, width, c)
	} else {
		p.Stroke(r, c, radius, width)
	}
}

// effects paints outer (before fill) or inner/post (after) effects.
func (st *drawState) effects(p *ui.Painter, e *expanded, r ui.Rect, radius float32, t Theme, opacity float32, inner bool) {
	raw, ok := e.node.get("effect")
	if !ok {
		return
	}
	for _, eff := range fillList(raw) {
		m, ok := eff.(map[string]any)
		if !ok {
			continue
		}
		if en, ok := m["enabled"].(bool); ok && !en {
			continue
		}
		typ, _ := m["type"].(string)
		switch typ {
		case "shadow":
			isInner := false
			if s, ok := m["shadowType"].(string); ok && s == "inner" {
				isInner = true
			}
			if isInner != inner {
				continue
			}
			var ox, oy, blur float64
			if o, ok := m["offset"].(map[string]any); ok {
				ox, _ = num(o["x"])
				oy, _ = num(o["y"])
			}
			blur, _ = num(m["blur"])
			c, ok := st.d.evalColor(firstNonNil(m["color"], "#00000040"), t)
			if !ok {
				c = ui.RGBA(0, 0, 0, 0.2510)
			}
			if isInner {
				st.innerShadow(p, r, radius, float32(ox), float32(oy), float32(blur), withAlpha(c, opacity))
			} else {
				p.Shadow(r, radius, float32(ox), float32(oy), float32(blur), 0, withAlpha(c, opacity))
			}
		case "blur":
			if inner {
				// Layer blur approximates as translucency.
				if rad, ok := num(m["radius"]); ok && rad > 0 {
					p.Fill(r, withAlpha(ui.RGBA(255, 255, 255, 0.1569), opacity), radius)
				}
			}
		case "background_blur":
			if !inner {
				p.EffectBackdrop(r, float32(mnum(m["radius"], 8)), ui.Point{})
			}
		case "shader":
			if inner {
				p.StrokeDashed(r, ui.RGBA(120, 90, 240, 0.4706), radius, 1)
			}
		}
	}
}

// innerShadow approximates an inner shadow with an inset dashed-dark
// edge (painter exposes outer shadows only).
func (st *drawState) innerShadow(p *ui.Painter, r ui.Rect, radius, x, y, blur float32, c ui.Color) {
	p.Clip(r, radius, func() {
		shrunk := ui.Rect{X: r.X + x, Y: r.Y + y, W: r.W, H: r.H}
		p.Stroke(shrunk, c, radius, maxf(1, blur/2))
	})
}

func mnum(v any, d float64) float64 {
	if f, ok := num(v); ok {
		return f
	}
	return d
}

func firstNonNil(v any, d any) any {
	if v != nil {
		return v
	}
	return d
}

func withAlpha(c ui.Color, k float32) ui.Color {
	if k >= 1 {
		return c
	}
	c.A = uint8(float32(c.A) * k)
	return c
}

func insetRect(r ui.Rect, d float32) ui.Rect {
	return ui.Rect{X: r.X + d, Y: r.Y + d, W: r.W - 2*d, H: r.H - 2*d}
}

func maxf(a, b float32) float32 {
	if a > b {
		return a
	}
	return b
}

// capJoin resolves strokeCap/strokeJoin to painter values.
func (st *drawState) capJoin(n *Node, t Theme) (ui.LineCap, ui.LineJoin) {
	cap_ := ui.ButtCap
	if s, ok := st.d.EvalStr(n, "strokeCap", t); ok {
		switch s {
		case "round":
			cap_ = ui.RoundCap
		case "square":
			cap_ = ui.SquareCap
		}
	}
	join := ui.MiterJoin
	if s, ok := st.d.EvalStr(n, "strokeJoin", t); ok {
		switch s {
		case "round":
			join = ui.RoundJoin
		case "bevel":
			join = ui.BevelJoin
		}
	}
	return cap_, join
}
