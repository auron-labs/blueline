// Package svgimport turns SVG markup into Blueline layers: a frame the size of
// the artwork's viewport that clips to it, holding a layer for each shape,
// path and text, and a group for each <g>, named by their ids.
//
// What Blueline cannot represent is left out and listed, never a reason to
// fail. Nothing in the markup is run or fetched.
package svgimport

import (
	"blueline/internal/ble"
	"blueline/internal/render"
	"cmp"
	"fmt"
	"math"
	"slices"
	"strings"

	vec "github.com/tdewolff/canvas"
)

// Result is an import: the root frame, at (0, 0) and not yet in a document,
// and what the markup asked for that the layers do not show.
type Result struct {
	Root        *ble.Node
	Unsupported []string
}

type converter struct {
	newID  func(string) string
	ids    map[string]*element
	styles stylesheet
	// viewport is the root's user coordinate system, which percentages are of.
	viewport ble.Rect
	missing  []string
	// drawn counts the elements converted and read the bytes of them.
	drawn, read int
	// measured is the bytes of text measured.
	measured int
	// using holds the elements a <use> is inside, which must not use them
	// again.
	using map[*element]bool
}

// context is what an element is drawn in.
type context struct {
	// toRoot maps the element's coordinates to the root frame.
	toRoot ble.Affine
	props  properties
	uses   int
}

// layer is a node with its box in the root frame.
type layer struct {
	node *ble.Node
	box  ble.Rect
}

// Import reads markup into layers named after name, with ids from newID, such
// as ble.Document.IDAllocator.
func Import(markup []byte, name string, newID func(typ string) string) (Result, error) {
	root, err := readTree(markup)
	if err != nil {
		return Result{}, err
	}
	c := &converter{newID: newID, ids: map[string]*element{}, using: map[*element]bool{}}
	c.index(root)
	styles, skipped := sheet(root)
	c.styles = styles
	if skipped {
		c.unsupported("CSS rules other than element, class and id selectors")
	}

	width, height, place := c.size(root)
	props := c.cascade(nil, root)
	layers, err := c.children(root, context{toRoot: place, props: props})
	if err != nil {
		return Result{}, err
	}
	if len(layers) == 0 {
		return Result{}, fmt.Errorf("svg import: no drawable elements in %s", name)
	}
	// Artwork without a size of its own takes the size of what it draws.
	var origin ble.Point
	if width <= 0 || height <= 0 {
		all := boundsOf(layers)
		origin, width, height = ble.Point{X: all.X, Y: all.Y}, all.W, all.H
	}
	frame := ble.NewNode(c.newID("svg"), "frame", map[string]any{
		"name": name, "x": 0.0, "y": 0.0, "width": round(width), "height": round(height),
		"layout": "none", "clip": true,
	})
	if o := opacity(props["opacity"]); o < 1 {
		frame.Set("opacity", o)
		c.groupOpacity(layers)
	}
	adopt(frame, layers, origin)
	return Result{Root: frame, Unsupported: c.missing}, nil
}

// count adds what converting e reads to the total, and reports whether it is
// still within bounds. Each attribute and part costs at least one, so an
// element that <use> repeats is paid for by what is looped over.
func (c *converter) count(e *element) bool {
	if c.read > maxRead {
		return false
	}
	for _, v := range e.attrs {
		c.read += len(v) + 1
	}
	for _, p := range e.parts {
		c.read += len(p.text) + 1
	}
	return c.read <= maxRead
}

func (c *converter) unsupported(what string) {
	if !slices.Contains(c.missing, what) && len(c.missing) < 50 {
		c.missing = append(c.missing, what)
	}
}

func (c *converter) index(e *element) {
	if id := e.attrs["id"]; id != "" && c.ids[id] == nil {
		c.ids[id] = e
	}
	for name := range e.attrs {
		if strings.HasPrefix(name, "on") {
			c.unsupported("script")
		}
	}
	for _, child := range e.children {
		c.index(child)
	}
}

// size is the root's size in pixels, zero when it has none, and the map from
// its user coordinates to that.
func (c *converter) size(root *element) (width, height float64, place ble.Affine) {
	vb, boxed := viewBox(root.attrs["viewBox"])
	// A percentage is of a viewport the file does not have.
	side := func(name string) float64 {
		if strings.HasSuffix(root.attrs[name], "%") {
			return 0
		}
		v, _ := length(root.attrs[name], 0)
		return max(0, v)
	}
	width, height = side("width"), side("height")
	if !boxed {
		// Percentages of a side the file leaves out are of CSS's default size.
		c.viewport = ble.Rect{W: cmp.Or(width, 300), H: cmp.Or(height, 150)}
		return width, height, ble.IdentityAffine
	}
	c.viewport = vb
	switch {
	case width == 0 && height == 0:
		width, height = vb.W, vb.H
	case width == 0:
		width = height * vb.W / vb.H
	case height == 0:
		height = width * vb.H / vb.W
	}
	return width, height, viewBoxTransform(vb, width, height, root.attrs["preserveAspectRatio"])
}

// children converts e's children in the context inside e.
func (c *converter) children(e *element, ctx context) ([]layer, error) {
	var out []layer
	for _, child := range e.children {
		layers, err := c.element(child, ctx)
		if err != nil {
			return nil, err
		}
		out = append(out, layers...)
	}
	return out, nil
}

// element converts one element in the context around it.
func (c *converter) element(e *element, ctx context) ([]layer, error) {
	switch e.name {
	case "defs", "title", "desc", "metadata", "style", "symbol", "clipPath", "linearGradient", "radialGradient", "stop", "marker":
		return nil, nil
	case "script":
		c.unsupported("script")
		return nil, nil
	case "animate", "animateMotion", "animateTransform", "animateColor", "set":
		c.unsupported("animation")
		return nil, nil
	case "mask", "filter", "pattern":
		return nil, nil
	}
	c.drawn++
	if c.drawn > maxElements || !c.count(e) {
		return nil, errTooComplex
	}
	for _, child := range e.children {
		if strings.HasPrefix(child.name, "animate") || child.name == "set" {
			c.unsupported("animation")
		}
	}
	props := c.cascade(ctx.props, e)
	if props["display"] == "none" {
		return nil, nil
	}
	for _, name := range []string{"mask", "filter"} {
		if v := props[name]; v != "" && v != "none" {
			c.unsupported(name)
		}
	}
	for _, name := range []string{"marker", "marker-start", "marker-mid", "marker-end"} {
		if v := props[name]; v != "" && v != "none" {
			c.unsupported("marker")
		}
	}
	inner := context{toRoot: parseTransform(e.attrs["transform"]).Then(ctx.toRoot), props: props, uses: ctx.uses}
	layers, group, err := c.draw(e, inner)
	if err != nil || len(layers) == 0 {
		return nil, err
	}
	// A group, or an element drawn as several layers or with a clip, is one
	// thing: it takes the element's name and opacity.
	clip, clipped := c.clip(props["clip-path"], inner.toRoot, layers)
	if clip.mask != nil {
		// A clip of another shape is a mask before what it holds.
		layers = append([]layer{*clip.mask}, layers...)
	}
	o := opacity(props["opacity"])
	var whole layer
	switch {
	case clip.mask != nil:
		whole = c.wrap("group", clip.mask.box, layers)
	case clipped:
		whole = c.wrap("frame", clip.box, layers)
		whole.node.Set("layout", "none")
		whole.node.Set("clip", true)
		if clip.radius > 0 {
			whole.node.Set("cornerRadius", round(clip.radius))
		}
	case group || len(layers) > 1:
		whole = c.wrap("group", boundsOf(layers), layers)
	default:
		whole = layers[0]
	}
	if id := e.attrs["id"]; id != "" {
		whole.node.Set("name", id)
	}
	if o < 1 {
		whole.node.Set("opacity", ble.RoundTo(o, 4))
		if clip.mask != nil {
			layers = layers[1:]
		}
		c.groupOpacity(layers)
	}
	if v := props["mix-blend-mode"]; v != "" && v != "normal" {
		c.unsupported("blend mode")
	}
	return []layer{whole}, nil
}

// groupOpacity reports opacity over several shapes: SVG fades them as one
// picture, so where they overlap the layers look different.
func (c *converter) groupOpacity(layers []layer) {
	if len(layers) > 1 || len(layers) == 1 && len(layers[0].node.Children()) > 1 {
		c.unsupported("group opacity over several shapes")
	}
}

// draw converts what e itself draws; group reports that it is a container.
func (c *converter) draw(e *element, ctx context) (layers []layer, group bool, err error) {
	switch e.name {
	case "g", "a", "switch":
		layers, err = c.children(e, ctx)
		return layers, true, err
	case "svg":
		layers, err = c.viewportChildren(e, e, ctx)
		return layers, true, err
	case "use":
		layers, err = c.use(e, ctx)
		return layers, true, err
	}
	if ctx.props["visibility"] == "hidden" || ctx.props["visibility"] == "collapse" {
		return nil, false, nil
	}
	switch e.name {
	case "rect", "circle", "ellipse", "line", "polyline", "polygon", "path":
		l, ok := c.shape(e, ctx)
		if !ok {
			return nil, false, nil
		}
		return []layer{l}, false, nil
	case "text":
		layers, err = c.text(e, ctx)
		return layers, false, err
	}
	c.unsupported(e.name + " element")
	return nil, false, nil
}

// viewportChildren draws the children of content inside the viewport that
// placed gives: the x, y, width and height of a nested <svg>, or of a <use> of
// a <symbol>.
func (c *converter) viewportChildren(content, placed *element, ctx context) ([]layer, error) {
	x, _ := length(placed.attrs["x"], c.viewport.W)
	y, _ := length(placed.attrs["y"], c.viewport.H)
	if content == placed {
		ctx.toRoot = ble.Affine{1, 0, 0, 1, x, y}.Then(ctx.toRoot)
	}
	if vb, ok := viewBox(content.attrs["viewBox"]); ok {
		side := func(name string, otherwise float64) float64 {
			for _, e := range []*element{placed, content} {
				if v, ok := length(e.attrs[name], otherwise); ok && v > 0 {
					return v
				}
			}
			return otherwise
		}
		w, h := side("width", vb.W), side("height", vb.H)
		ctx.toRoot = viewBoxTransform(vb, w, h, content.attrs["preserveAspectRatio"]).Then(ctx.toRoot)
	}
	return c.children(content, ctx)
}

func (c *converter) use(e *element, ctx context) ([]layer, error) {
	id, local := strings.CutPrefix(strings.TrimSpace(e.attrs["href"]), "#")
	if !local {
		c.unsupported("external reference")
		return nil, nil
	}
	target := c.ids[id]
	if target == nil {
		c.unsupported("missing reference")
		return nil, nil
	}
	if c.using[target] || ctx.uses >= maxUseDepth {
		c.unsupported("recursive <use>")
		return nil, nil
	}
	c.using[target] = true
	defer delete(c.using, target)
	ctx.uses++
	x, _ := length(e.attrs["x"], c.viewport.W)
	y, _ := length(e.attrs["y"], c.viewport.H)
	ctx.toRoot = ble.Affine{1, 0, 0, 1, x, y}.Then(ctx.toRoot)
	if target.name == "symbol" || target.name == "svg" {
		// The <use> sizes the symbol; its x and y are applied above.
		placed := &element{attrs: map[string]string{"width": e.attrs["width"], "height": e.attrs["height"]}}
		if !c.count(target) {
			return nil, errTooComplex
		}
		ctx.props = c.cascade(ctx.props, target)
		return c.viewportChildren(target, placed, ctx)
	}
	return c.element(target, ctx)
}

// wrap gathers layers into a container of the given type and box.
func (c *converter) wrap(typ string, box ble.Rect, layers []layer) layer {
	n := ble.NewNode(c.newID(typ), typ, map[string]any{
		"x": round(box.X), "y": round(box.Y), "width": round(box.W), "height": round(box.H),
	})
	adopt(n, layers, ble.Point{X: box.X, Y: box.Y})
	return layer{node: n, box: box}
}

// adopt makes layers the children of parent, whose top left is at origin.
func adopt(parent *ble.Node, layers []layer, origin ble.Point) {
	for _, l := range layers {
		x, _ := l.node.Num("x")
		y, _ := l.node.Num("y")
		l.node.Set("x", round(x-origin.X))
		l.node.Set("y", round(y-origin.Y))
		parent.AppendChild(l.node)
	}
}

func boundsOf(layers []layer) ble.Rect {
	boxes := make([]ble.Rect, len(layers))
	for i, l := range layers {
		boxes[i] = l.box
	}
	all, _ := ble.UnionAll(boxes...)
	return all
}

func round(v float64) float64 { return ble.RoundTo(v, 3) }

// clipRect is what a clip-path cuts to: an upright rectangle, or the outline of
// mask when that is set.
type clipRect struct {
	box    ble.Rect
	radius float64
	mask   *layer
}

// clip reads a clip-path that is one shape, in the root frame. ok is false when
// there is none, or it is one Blueline cannot cut.
func (c *converter) clip(value string, toRoot ble.Affine, layers []layer) (clipRect, bool) {
	if value == "" || value == "none" {
		return clipRect{}, false
	}
	id, _, isRef := urlRef(value)
	target := c.ids[id]
	if !isRef || target == nil || target.name != "clipPath" {
		c.unsupported("clip path that is not one shape")
		return clipRect{}, false
	}
	// Every element clipped by it reads it again.
	if !c.count(target) {
		return clipRect{}, false
	}
	var shapes []*element
	for _, child := range target.children {
		if child.name != "title" && child.name != "desc" {
			shapes = append(shapes, child)
		}
	}
	if len(shapes) != 1 {
		c.unsupported("clip path that is not one shape")
		return clipRect{}, false
	}
	rect := shapes[0]
	if !c.count(rect) {
		return clipRect{}, false
	}
	m := parseTransform(rect.attrs["transform"]).Then(parseTransform(target.attrs["transform"]))
	wholeW, wholeH := c.viewport.W, c.viewport.H
	if target.attrs["clipPathUnits"] == "objectBoundingBox" {
		// The box of what is clipped, taken in the root frame.
		b := boundsOf(layers)
		m = m.Then(ble.Affine{b.W, 0, 0, b.H, b.X, b.Y})
		wholeW, wholeH = 1, 1
	} else {
		m = m.Then(toRoot)
	}
	if rect.name != "rect" || !axisAligned(m) {
		mask := c.mask(rect, m)
		if mask == nil {
			c.unsupported("clip path that is not one shape")
			return clipRect{}, false
		}
		return clipRect{mask: mask}, true
	}
	x, _ := length(rect.attrs["x"], wholeW)
	y, _ := length(rect.attrs["y"], wholeH)
	w, _ := length(rect.attrs["width"], wholeW)
	h, _ := length(rect.attrs["height"], wholeH)
	rx, ok := length(rect.attrs["rx"], wholeW)
	if !ok {
		rx, _ = length(rect.attrs["ry"], wholeH)
	}
	box := m.MapRect(ble.Rect{X: x, Y: y, W: max(0, w), H: max(0, h)})
	return clipRect{box: box, radius: rx * math.Abs(m[0])}, true
}

// mask is the shape e, carried through toRoot, as a layer that masks those after
// it and paints nothing, nil when it has no outline.
func (c *converter) mask(e *element, toRoot ble.Affine) *layer {
	data := c.pathData(e)
	if data == "" {
		return nil
	}
	geometry, err := render.ParseSVGPath(data)
	if err != nil {
		return nil
	}
	path := outline{geometry.Cmds}
	box, ok := path.bounds(toRoot)
	if !ok || len(path.cmds) == 0 {
		return nil
	}
	props := c.pathProps(path, toRoot, box)
	props["name"], props["mask"] = "Mask", true
	if c.cascade(nil, e)["clip-rule"] == "evenodd" {
		props["fillRule"] = "evenodd"
	}
	return &layer{node: ble.NewNode(c.newID("path"), "path", props), box: box}
}

// outline is path data as commands.
type outline struct{ cmds []render.Cmd }

// draw writes the outline carried through m and moved by -origin.
func (o outline) draw(b render.PathBuilder, m ble.Affine, origin ble.Point) {
	for _, cmd := range o.cmds {
		at := func(i int) (float64, float64) {
			p := m.Apply(ble.Point{X: float64(cmd.Pts[i]), Y: float64(cmd.Pts[i+1])}).Sub(origin)
			return p.X, p.Y
		}
		switch cmd.Op {
		case 'M':
			b.MoveTo(at(0))
		case 'L':
			b.LineTo(at(0))
		case 'Q':
			cx, cy := at(0)
			x, y := at(2)
			b.QuadTo(cx, cy, x, y)
		case 'C':
			ax, ay := at(0)
			bx, by := at(2)
			x, y := at(4)
			b.CubeTo(ax, ay, bx, by, x, y)
		case 'Z':
			b.Close()
		}
	}
}

// bounds is the box of the outline carried through m; curves count where they
// reach, not where their control points do.
func (o outline) bounds(m ble.Affine) (ble.Rect, bool) {
	p := &vec.Path{}
	o.draw(p, m, ble.Point{})
	r := p.Bounds()
	box := ble.Rect{X: r.X0, Y: r.Y0, W: r.X1 - r.X0, H: r.Y1 - r.Y0}
	return box, finite(box.X) && finite(box.Y) && finite(box.W) && finite(box.H)
}
