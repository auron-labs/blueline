package editor

// mosaic.go: the header's Tidy canvas action, which packs the top-level
// designs and sections into rows, and each section's members within it.

import (
	"blueline/internal/ble"
	"cmp"
	"math"
	"slices"
)

// mosaicGap is the space between designs, matching Session.FreeSpot.
const mosaicGap = 80

// canMosaic reports whether the canvas has several top-level designs or
// sections to arrange.
func (cv *canvas) canMosaic() bool {
	return cv.DrawParent() == nil && len(cv.Layout().Roots)+len(cv.Doc.Sections()) > 1
}

// mosaicUnit is what Tidy canvas packs: a loose design, or a section with the
// designs in it.
type mosaicUnit struct {
	at      ble.Rect // where it is now
	size    ble.Rect // how big it will be
	design  *ble.Expanded
	section *ble.Node
	members []*ble.Expanded
	places  []P // the members', from the section's corner
}

// mosaic arranges the top-level designs and sections in rows, keeping each
// design's size and grouping similar heights, as a single undo step, then fits
// them in view. A section's members are arranged the same way inside it.
func (cv *canvas) mosaic() {
	if !cv.canMosaic() {
		return
	}
	units := cv.mosaicUnits()
	slices.SortStableFunc(units, func(a, b mosaicUnit) int { return readingOrder(a.at, b.at) })
	sizes := make([]ble.Rect, len(units))
	origin := units[0].at
	for i, u := range units {
		sizes[i] = u.size
		origin = origin.Union(u.at)
	}
	spots := mosaicSpots(sizes, origin.X, origin.Y)
	err := cv.WS.Edit("Tidy canvas", func(*ble.Document) error {
		for i, u := range units {
			spot := spots[i]
			if u.section == nil {
				cv.setPosition(u.design, spot.X, spot.Y)
				continue
			}
			u.section.Set("x", spot.X)
			u.section.Set("y", spot.Y)
			for j, member := range u.members {
				cv.setPosition(member, spot.X+u.places[j].X, spot.Y+u.places[j].Y)
			}
		}
		return nil
	})
	if err != nil {
		cv.Status = err.Error()
		return
	}
	cv.zoomFitAll()
}

func readingOrder(a, b ble.Rect) int {
	return cmp.Or(cmp.Compare(a.Y, b.Y), cmp.Compare(a.X, b.X))
}

func (cv *canvas) mosaicUnits() []mosaicUnit {
	laid := cv.Layout()
	var units []mosaicUnit
	grouped := map[string]bool{}
	for _, n := range cv.Doc.Sections() {
		u := mosaicUnit{at: n.SectionBox(), section: n}
		u.size = u.at
		for _, id := range n.SectionMembers() {
			if e := laid.ByPath(id); e != nil {
				u.members, grouped[id] = append(u.members, e), true
			}
		}
		if len(u.members) > 0 {
			slices.SortStableFunc(u.members, func(a, b *ble.Expanded) int { return readingOrder(laid.Boxes[a], laid.Boxes[b]) })
			inner := make([]ble.Rect, len(u.members))
			for i, e := range u.members {
				inner[i] = laid.Boxes[e]
			}
			u.places = mosaicSpots(inner, ble.SectionPadding, ble.SectionPadding+ble.SectionTitleHeight)
			u.size = ble.Rect{}
			for i, p := range u.places {
				u.size.W = max(u.size.W, p.X+inner[i].W+ble.SectionPadding)
				u.size.H = max(u.size.H, p.Y+inner[i].H+ble.SectionPadding)
			}
		}
		units = append(units, u)
	}
	for _, e := range laid.Roots {
		if !grouped[e.Path()] {
			units = append(units, mosaicUnit{at: laid.Boxes[e], size: laid.Boxes[e], design: e})
		}
	}
	return units
}

// mosaicHeightTolerance is how much shorter than the tallest design in its
// row a design may be and still share that row.
const mosaicHeightTolerance = 0.8

// mosaicSpots places boxes from (x, y) in rows that wrap near the width of a
// square holding all of them. Designs of similar height share a row, tallest
// rows first; the input order breaks ties. Spots are returned in input order.
func mosaicSpots(boxes []ble.Rect, x, y float64) []P {
	area := 0.0
	for _, b := range boxes {
		area += (b.W + mosaicGap) * (b.H + mosaicGap)
	}
	rowWidth := math.Sqrt(area)

	order := make([]int, len(boxes))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int { return cmp.Compare(boxes[b].H, boxes[a].H) })

	spots := make([]P, len(boxes))
	cx, cy, rowH, tallest := x, y, 0.0, 0.0
	for _, i := range order {
		b := boxes[i]
		newTier := b.H < tallest*mosaicHeightTolerance
		if newTier || tallest == 0 {
			tallest = b.H
		}
		if cx > x && (newTier || cx+b.W-x > rowWidth) {
			cx, cy, rowH = x, cy+rowH+mosaicGap, 0
		}
		spots[i] = P{cx, cy}
		cx += b.W + mosaicGap
		rowH = math.Max(rowH, b.H)
	}
	return spots
}
