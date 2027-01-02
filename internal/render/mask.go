package render

// mask.go clips layers to the outline of the sibling that masks them
// (ble.MaskedChildren).

import (
	"blueline/internal/ble"
	"slices"

	"github.com/auron-labs/mygo/ui"
)

// mappedBuilder writes a path carried through m.
type mappedBuilder struct {
	to PathBuilder
	m  ble.Affine
}

func (b mappedBuilder) at(x, y float64) (mx, my float64) {
	p := b.m.Apply(ble.Point{X: x, Y: y})
	return p.X, p.Y
}

func (b mappedBuilder) MoveTo(x, y float64) { b.to.MoveTo(b.at(x, y)) }
func (b mappedBuilder) LineTo(x, y float64) { b.to.LineTo(b.at(x, y)) }
func (b mappedBuilder) QuadTo(cx, cy, x, y float64) {
	cx, cy = b.at(cx, cy)
	x, y = b.at(x, y)
	b.to.QuadTo(cx, cy, x, y)
}

func (b mappedBuilder) CubeTo(c1x, c1y, c2x, c2y, x, y float64) {
	c1x, c1y = b.at(c1x, c1y)
	c2x, c2y = b.at(c2x, c2y)
	x, y = b.at(x, y)
	b.to.CubeTo(c1x, c1y, c2x, c2y, x, y)
}
func (b mappedBuilder) Close() { b.to.Close() }

// MaskOutline writes the outline of the mask e, whose box is box, to b: in the
// frame of e's parent, after e's own rotation and flips, and carried through m.
func MaskOutline(b PathBuilder, d *ble.Document, e *ble.Expanded, box ble.Rect, m ble.Affine) error {
	t := d.ThemeAt(e)
	return Outline(mappedBuilder{b, d.NodeTransform(e, box, t).Matrix().Then(m)}, d, e.Node, t, box)
}

// maskPath is the outline of the mask e with its lengths multiplied by scale,
// nil when it has none.
func (st *drawState) maskPath(e *ble.Expanded, box ble.Rect, scale float64) *ui.Path {
	path := &ui.Path{}
	if MaskOutline(uiBuilder{path}, st.d, e, box, ble.Scaling(scale, scale, ble.Point{})) != nil {
		return nil
	}
	if EvenOdd(st.d, e.Node, st.themeAt(e)) {
		path.FillRule(ui.EvenOdd)
	}
	return path
}

// children paints what e holds, layers with a mask within its outline.
func (st *drawState) children(p *ui.Painter, e *ble.Expanded, opacity float32) {
	var mask *ble.Expanded
	var held []*ble.Expanded
	// Of a layer that holds the one painted apart, only the layers of this
	// paint's share.
	holds, passed := st.holds(e), false
	alone := holds && st.part.Share == Alone
	flush := func() {
		// A stretch with nothing left to paint of what the mask holds does
		// not draw the mask either.
		if st.stretching() && !slices.ContainsFunc(held, st.left) {
			held = held[:0]
		}
		// Nor does a paint of a region none of them shows in: a pan paints
		// a strip, and the painter makes a mask anew wherever it is drawn.
		if st.visible != nil && !slices.ContainsFunc(held, func(e *ble.Expanded) bool { return !st.culled(e) }) {
			held = held[:0]
		}
		if len(held) == 0 {
			return
		}
		paint := func() {
			for _, child := range held {
				st.node(p, child, opacity)
			}
		}
		var path *ui.Path
		if box, ok := st.boxes.Get(mask); ok && !alone {
			path = st.maskPath(mask, box, float64(st.px(1)))
		}
		// A mask without a usable outline holds nothing, so its layers show.
		if path == nil {
			paint()
		} else {
			p.ClipPath(path, paint)
		}
		held = held[:0]
	}
	for child, by := range st.d.MaskedChildren(e) {
		if holds && !st.shows(e, child, &passed) {
			continue
		}
		if by != mask {
			flush()
			mask = by
		}
		if by == nil {
			st.node(p, child, opacity)
			continue
		}
		held = append(held, child)
	}
	flush()
}

// HeldBounds is b held to what mask, which may be nil, shows; false when it
// shows none of b.
func HeldBounds(d *ble.Document, boxes ble.Boxes, b ble.Rect, mask *ble.Expanded) (ble.Rect, bool) {
	if mask == nil {
		return b, true
	}
	shown, ok := MaskBounds(d, boxes, mask)
	if !ok {
		return b, true
	}
	b = b.Intersect(shown)
	return b, !b.Empty()
}

// MaskBounds is the box around the outline of mask in its parent's frame, false
// when it has none.
func MaskBounds(d *ble.Document, boxes ble.Boxes, mask *ble.Expanded) (ble.Rect, bool) {
	box, ok := boxes.Get(mask)
	if !ok {
		return ble.Rect{}, false
	}
	path := (&drawState{d: d}).maskPath(mask, box, 1)
	if path == nil {
		return ble.Rect{}, false
	}
	b := path.Bounds()
	return ble.Rect{X: float64(b.X), Y: float64(b.Y), W: float64(b.W), H: float64(b.H)}, true
}
