package editor

// mosaic.go: the header's Tidy canvas action, which packs the top-level
// designs into rows.

import (
	"blueline/internal/ble"
	"cmp"
	"math"
	"slices"
)

// mosaicGap is the space between designs, matching Session.FreeSpot.
const mosaicGap = 80

// canMosaic reports whether the canvas has several top-level designs to
// arrange.
func (cv *canvas) canMosaic() bool {
	return cv.DrawParent() == nil && len(cv.Layout().Roots) > 1
}

// mosaic arranges the top-level designs in rows, keeping each one's size and
// reading order, as a single undo step, then fits them in view.
func (cv *canvas) mosaic() {
	if !cv.canMosaic() {
		return
	}
	roots := slices.Clone(cv.Layout().Roots)
	boxes := cv.Layout().Boxes
	slices.SortStableFunc(roots, func(a, b *ble.Expanded) int {
		return cmp.Or(cmp.Compare(boxes[a].Y, boxes[b].Y), cmp.Compare(boxes[a].X, boxes[b].X))
	})
	sizes := make([]ble.Rect, len(roots))
	for i, root := range roots {
		sizes[i] = boxes[root]
	}
	origin, _ := cv.Layout().Bounds()
	spots := mosaicSpots(sizes, origin.X, origin.Y)
	nodes := make([]*ble.Node, len(roots))
	for i, root := range roots {
		nodes[i] = root.Node
	}
	err := cv.WS.EditLayers("Tidy canvas", nodes, func(*ble.Document) error {
		for i, root := range roots {
			cv.setPosition(root, spots[i].X, spots[i].Y)
		}
		return nil
	})
	if err != nil {
		cv.Status = err.Error()
		return
	}
	cv.zoomFitAll()
}

// mosaicSpots places boxes, in order, from (x, y) in rows that wrap near the
// width of a square holding all of them.
func mosaicSpots(boxes []ble.Rect, x, y float64) []P {
	area := 0.0
	for _, b := range boxes {
		area += (b.W + mosaicGap) * (b.H + mosaicGap)
	}
	rowWidth := math.Sqrt(area)
	spots := make([]P, len(boxes))
	cx, cy, rowH := x, y, 0.0
	for i, b := range boxes {
		if cx > x && cx+b.W-x > rowWidth {
			cx, cy, rowH = x, cy+rowH+mosaicGap, 0
		}
		spots[i] = P{cx, cy}
		cx += b.W + mosaicGap
		rowH = math.Max(rowH, b.H)
	}
	return spots
}
