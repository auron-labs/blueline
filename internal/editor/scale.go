package editor

// scale.go: the scale tool (K). Dragging a selection handle scales the
// selection uniformly about the opposite handle (⌥: about the centre),
// including strokes, effects, radii, type and spacing (ble.ScaleNodes).

import (
	"blueline/internal/ble"
	"blueline/internal/textfmt"
	"math"
)

// minScale keeps a drag through the anchor from collapsing the selection.
const minScale = 0.01

// beginScale starts a scale drag from handle h (0–7, clockwise from the
// top-left corner) over the current selection.
func (cv *canvas) beginScale(h int) {
	box, ok := cv.SelBox()
	if !ok || cv.desktopOnly("scale layers", cv.SelectionNodes()...) {
		return
	}
	g := &gesture{kind: gestScale, handle: h, scaleBox: box}
	for _, e := range cv.SelectionNodes() {
		n := cv.DocNode(e)
		if n == nil {
			cv.Status = "Select the whole instance to scale it"
			return
		}
		g.scaleIDs = append(g.scaleIDs, n.ID)
		g.scaleBase = append(g.scaleBase, n.Clone())
	}
	cv.WS.BeginGesture()
	cv.drag = g
}

func boxHandle(b ble.Rect, i int) ble.Point {
	x := [8]float64{b.X, b.X + b.W/2, b.X + b.W, b.X + b.W, b.X + b.W, b.X + b.W/2, b.X, b.X}
	y := [8]float64{b.Y, b.Y, b.Y, b.Y + b.H/2, b.Y + b.H, b.Y + b.H, b.Y + b.H, b.Y + b.H/2}
	return ble.Point{X: x[i], Y: y[i]}
}

// scaleFactor is the uniform factor a handle dragged to dp implies: the
// axis the pointer has moved furthest along decides. An edge handle has
// no span on its other axis, which therefore never counts.
func scaleFactor(grab, anchor, dp ble.Point) float64 {
	factor := 1.0
	for _, axis := range [][3]float64{{grab.X, anchor.X, dp.X}, {grab.Y, anchor.Y, dp.Y}} {
		span := axis[0] - axis[1]
		if math.Abs(span) < 1e-9 {
			continue
		}
		if f := (axis[2] - axis[1]) / span; math.Abs(f-1) > math.Abs(factor-1) {
			factor = f
		}
	}
	return max(factor, minScale)
}

func (cv *canvas) applyScale(g *gesture, dp ble.Point, fromCentre bool) {
	b := g.scaleBox
	grab := boxHandle(b, g.handle)
	anchor := boxHandle(b, (g.handle+4)%8)
	if fromCentre {
		anchor = b.Centre()
	}
	factor := scaleFactor(grab, anchor, dp)

	err := cv.WS.Edit("Scale", func(d *ble.Document) error {
		for _, base := range g.scaleBase {
			if err := d.RestoreNode(base); err != nil {
				return err
			}
		}
		return d.ScaleNodes(g.scaleIDs, factor, ble.Point{X: anchor.X, Y: anchor.Y}, cv.Measurer())
	})
	if err != nil {
		cv.Status = err.Error()
		return
	}
	cv.Status = "Scale " + textfmt.Percent(factor)
}
