package editor

// mosaic.go: the header's Tidy canvas action, which packs the top-level
// designs and sections into rows by size, and each section's members within it.

import (
	"blueline/internal/ble"
	"cmp"
	"math"
	"slices"
)

const (
	// mosaicGap is the space between screens, matching Session.FreeSpot.
	mosaicGap = 80
	// mosaicSectionGap is the space between blocks on a canvas with sections.
	mosaicSectionGap = 240
	// mosaicStripGap is the space within a section's strip of small layers.
	mosaicStripGap = 40
	// mosaicOverrun is how far past its target width a row may run.
	mosaicOverrun = 1.15
	// mosaicScreenShare is the least part of its section's largest member's
	// area a layer covers to be packed with the screens.
	mosaicScreenShare = 0.2
)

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

// mosaic arranges the top-level designs and sections tallest first, in rows
// shaped like the view and keeping each design's size, as a single undo step,
// then fits them in view. A section's members are arranged inside it.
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
	gap := float64(mosaicGap)
	if len(cv.Doc.Sections()) > 0 {
		gap = mosaicSectionGap
	}
	spots := mosaicSpots(sizes, origin.X, origin.Y, gap, cv.viewW/cv.viewH)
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
			notes := make([]bool, len(u.members))
			for i, e := range u.members {
				inner[i], notes[i] = laid.Boxes[e], e.Node.Type == "note"
			}
			u.places, u.size = mosaicSection(inner, notes, cv.viewW/cv.viewH)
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

// mosaicSection places a section's members from its corner, and returns the
// size the section takes. Screens are packed like the canvas; notes and layers
// much smaller than the largest, such as components, gather in a strip below.
func mosaicSection(boxes []ble.Rect, notes []bool, aspect float64) ([]P, ble.Rect) {
	largest := 0.0
	for _, b := range boxes {
		largest = max(largest, b.W*b.H)
	}
	var screens, strip []int
	for i, b := range boxes {
		if notes[i] || b.W*b.H < largest*mosaicScreenShare {
			strip = append(strip, i)
		} else {
			screens = append(screens, i)
		}
	}
	if len(screens) == 0 {
		screens, strip = strip, nil
	}

	places := make([]P, len(boxes))
	right, bottom := 0.0, 0.0
	put := func(i int, p P) {
		places[i] = p
		right, bottom = max(right, p.X+boxes[i].W), max(bottom, p.Y+boxes[i].H)
	}
	inner := make([]ble.Rect, len(screens))
	for j, i := range screens {
		inner[j] = boxes[i]
	}
	for j, p := range mosaicSpots(inner, ble.SectionPadding, ble.SectionPadding, mosaicGap, aspect) {
		put(screens[j], p)
	}

	// The strip wraps at the screens' width.
	edge := right
	slices.SortStableFunc(strip, func(a, b int) int { return cmp.Compare(boxes[b].H, boxes[a].H) })
	x, y, rowH := ble.SectionPadding, bottom+mosaicGap, 0.0
	for _, i := range strip {
		if x > ble.SectionPadding && x+boxes[i].W > edge {
			x, y, rowH = ble.SectionPadding, y+rowH+mosaicStripGap, 0
		}
		put(i, P{x, y})
		x += boxes[i].W + mosaicStripGap
		rowH = max(rowH, boxes[i].H)
	}
	return places, ble.Rect{W: right + ble.SectionPadding, H: bottom + ble.SectionPadding}
}

// mosaicSpots places boxes from (x, y), tallest first, in rows whose width
// gives the whole the given width to height ratio. A box narrow and short
// enough stacks under an earlier one in the current row. The input order breaks
// ties, and spots are returned in it.
func mosaicSpots(boxes []ble.Rect, x, y, gap, aspect float64) []P {
	area := 0.0
	for _, b := range boxes {
		area += (b.W + gap) * (b.H + gap)
	}
	edge := x + math.Sqrt(area*aspect)*mosaicOverrun

	order := make([]int, len(boxes))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int { return cmp.Compare(boxes[b].H, boxes[a].H) })

	// A column is a box in the current row with those stacked under it.
	type column struct{ x, w, h float64 }
	var row []column
	spots := make([]P, len(boxes))
	cx, cy, rowH := x, y, 0.0
	for _, i := range order {
		b := boxes[i]
		if c := slices.IndexFunc(row, func(c column) bool { return b.W <= c.w && c.h+gap+b.H <= rowH }); c >= 0 {
			spots[i] = P{row[c].x, cy + row[c].h + gap}
			row[c].h += gap + b.H
			continue
		}
		if cx > x && cx+b.W > edge {
			cx, cy, rowH, row = x, cy+rowH+gap, 0, row[:0]
		}
		spots[i] = P{cx, cy}
		row = append(row, column{cx, b.W, b.H})
		cx += b.W + gap
		rowH = max(rowH, b.H)
	}
	return spots
}
