package editor

// scale.go: the scale tool (K). Dragging a selection handle scales the
// selection uniformly about the opposite handle (⌥: about the centre),
// including strokes, effects, radii, type and spacing (pen.ScaleNodes).

import (
	"fmt"
	"math"

	"penpoc/internal/pen"
)

// minScale keeps a drag through the anchor from collapsing the selection.
const minScale = 0.01

// beginScale starts a scale drag from handle h (0–7, clockwise from the
// top-left corner) over the current selection.
func (s *session) beginScale(h int) {
	box, ok := s.selBox()
	if !ok {
		return
	}
	g := &gesture{kind: "scale", handle: h, scaleBox: box}
	for _, e := range s.selectionNodes() {
		n := s.docNode(e)
		if n == nil {
			s.status = "Select the whole instance to scale it"
			return
		}
		g.scaleIDs = append(g.scaleIDs, n.ID)
		g.scaleBase = append(g.scaleBase, n.Clone())
	}
	s.ws.BeginGesture()
	s.drag = g
}

// boxHandle is the position of handle i on b.
func boxHandle(b pen.Rect, i int) P {
	x := [8]float64{b.X, b.X + b.W/2, b.X + b.W, b.X + b.W, b.X + b.W, b.X + b.W/2, b.X, b.X}
	y := [8]float64{b.Y, b.Y, b.Y, b.Y + b.H/2, b.Y + b.H, b.Y + b.H, b.Y + b.H, b.Y + b.H/2}
	return P{x[i], y[i]}
}

// scaleFactor is the uniform factor a handle dragged to dp implies: the
// axis the pointer has moved furthest along decides. An edge handle has
// no span on its other axis, which therefore never counts.
func scaleFactor(grab, anchor, dp P) float64 {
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

func (s *session) applyScale(g *gesture, dp P, fromCentre bool) {
	b := g.scaleBox
	grab := boxHandle(b, g.handle)
	anchor := boxHandle(b, (g.handle+4)%8)
	if fromCentre {
		anchor = P{b.X + b.W/2, b.Y + b.H/2}
	}
	factor := scaleFactor(grab, anchor, dp)

	err := s.ws.Edit("Scale", func(d *pen.Document) error {
		for _, base := range g.scaleBase {
			if err := d.RestoreNode(base); err != nil {
				return err
			}
		}
		return d.ScaleNodes(g.scaleIDs, factor, pen.Point{X: anchor.X, Y: anchor.Y})
	})
	if err != nil {
		s.status = err.Error()
		return
	}
	s.status = fmt.Sprintf("Scale %.0f%%", factor*100)
}
