package session

// tidy.go: packing the top-level designs and sections into rows by size, and
// each section's members within it.

import (
	"blueline/internal/ble"
	"cmp"
	"math"
	"slices"
)

const (
	// tidyGap is the space between screens, and between what is on the
	// canvas and what is added beside it (TopLevelFreeSpot).
	tidyGap = 80
	// tidySectionGap is the space between blocks on a canvas with sections.
	tidySectionGap = 240
	// tidyStripGap is the space within a section's strip of small layers.
	tidyStripGap = 40
	// tidyOverrun is how far past its target width a row may run.
	tidyOverrun = 1.15
	// tidyScreenShare is the least part of its section's largest member's
	// area a layer covers to be packed with the screens.
	tidyScreenShare = 0.2
)

// CanTidy reports whether there are several top-level designs or sections to
// arrange.
func (s *Session) CanTidy() bool {
	return len(s.Layout().Roots)+len(s.Doc.Sections()) > 1
}

// tidyUnit is what Tidy packs: a loose design, or a section with the designs
// in it.
type tidyUnit struct {
	at      ble.Rect // where it is now
	size    ble.Rect // how big it will be
	design  *ble.Expanded
	section *ble.Node
	members []*ble.Expanded
	places  []ble.Point // the members', from the section's corner
}

// Tidy arranges the top-level designs and sections tallest first, in rows that
// give the whole the given width to height ratio and keeping each design's
// size, as a single undo step. A section's members are arranged inside it.
func (s *Session) Tidy(aspect float64) error {
	if !s.CanTidy() {
		return nil
	}
	defer s.SetAsidePreviews()()
	units := s.tidyUnits(aspect)
	slices.SortStableFunc(units, func(a, b tidyUnit) int { return ReadingOrder(a.at, b.at) })
	sizes := make([]ble.Rect, len(units))
	origin := units[0].at
	for i, u := range units {
		sizes[i] = u.size
		origin = origin.Union(u.at)
	}
	gap := float64(tidyGap)
	if len(s.Doc.Sections()) > 0 {
		gap = tidySectionGap
	}
	spots := tidySpots(sizes, origin.X, origin.Y, gap, aspect)
	move := func(e *ble.Expanded, x, y float64) {
		n := s.DocNode(e)
		n.Set("x", x)
		n.Set("y", y)
	}
	return s.WS.Edit("Tidy canvas", func(*ble.Document) error {
		for i, u := range units {
			spot := spots[i]
			if u.section == nil {
				move(u.design, spot.X, spot.Y)
				continue
			}
			u.section.Set("x", spot.X)
			u.section.Set("y", spot.Y)
			for j, member := range u.members {
				move(member, spot.X+u.places[j].X, spot.Y+u.places[j].Y)
			}
		}
		return nil
	})
}

// ReadingOrder compares two boxes top to bottom, then left to right.
func ReadingOrder(a, b ble.Rect) int {
	return cmp.Or(cmp.Compare(a.Y, b.Y), cmp.Compare(a.X, b.X))
}

func (s *Session) tidyUnits(aspect float64) []tidyUnit {
	laid := s.Layout()
	var units []tidyUnit
	grouped := map[string]bool{}
	for _, n := range s.Doc.Sections() {
		u := tidyUnit{at: n.SectionBox(), section: n}
		u.size = u.at
		for _, id := range n.SectionMembers() {
			if e := laid.ByPath(id); e != nil {
				u.members, grouped[id] = append(u.members, e), true
			}
		}
		if len(u.members) > 0 {
			slices.SortStableFunc(u.members, func(a, b *ble.Expanded) int { return ReadingOrder(laid.Boxes.At(a), laid.Boxes.At(b)) })
			inner := make([]ble.Rect, len(u.members))
			notes := make([]bool, len(u.members))
			for i, e := range u.members {
				inner[i], notes[i] = laid.Boxes.At(e), e.Node.Type == "note"
			}
			u.places, u.size = tidySection(inner, notes, aspect)
		}
		units = append(units, u)
	}
	for _, e := range laid.Roots {
		if !grouped[e.Path()] {
			units = append(units, tidyUnit{at: laid.Boxes.At(e), size: laid.Boxes.At(e), design: e})
		}
	}
	return units
}

// tidySection places a section's members from its corner, and returns the
// size the section takes. Screens are packed like the canvas; notes and layers
// much smaller than the largest, such as components, gather in a strip below.
func tidySection(boxes []ble.Rect, notes []bool, aspect float64) ([]ble.Point, ble.Rect) {
	largest := 0.0
	for _, b := range boxes {
		largest = max(largest, b.W*b.H)
	}
	var screens, strip []int
	for i, b := range boxes {
		if notes[i] || b.W*b.H < largest*tidyScreenShare {
			strip = append(strip, i)
		} else {
			screens = append(screens, i)
		}
	}
	if len(screens) == 0 {
		screens, strip = strip, nil
	}

	places := make([]ble.Point, len(boxes))
	right, bottom := 0.0, 0.0
	put := func(i int, p ble.Point) {
		places[i] = p
		right, bottom = max(right, p.X+boxes[i].W), max(bottom, p.Y+boxes[i].H)
	}
	inner := make([]ble.Rect, len(screens))
	for j, i := range screens {
		inner[j] = boxes[i]
	}
	for j, p := range tidySpots(inner, ble.SectionPadding, ble.SectionPadding, tidyGap, aspect) {
		put(screens[j], p)
	}

	// The strip wraps at the screens' width.
	edge := right
	slices.SortStableFunc(strip, func(a, b int) int { return cmp.Compare(boxes[b].H, boxes[a].H) })
	x, y, rowH := ble.SectionPadding, bottom+tidyGap, 0.0
	for _, i := range strip {
		if x > ble.SectionPadding && x+boxes[i].W > edge {
			x, y, rowH = ble.SectionPadding, y+rowH+tidyStripGap, 0
		}
		put(i, ble.Point{X: x, Y: y})
		x += boxes[i].W + tidyStripGap
		rowH = max(rowH, boxes[i].H)
	}
	return places, ble.Rect{W: right + ble.SectionPadding, H: bottom + ble.SectionPadding}
}

// tidySpots places boxes from (x, y), tallest first, in rows whose width gives
// the whole the given width to height ratio. A box narrow and short enough
// stacks under an earlier one in the current row. The input order breaks ties,
// and spots are returned in it.
func tidySpots(boxes []ble.Rect, x, y, gap, aspect float64) []ble.Point {
	area := 0.0
	for _, b := range boxes {
		area += (b.W + gap) * (b.H + gap)
	}
	edge := x + math.Sqrt(area*aspect)*tidyOverrun

	order := make([]int, len(boxes))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int { return cmp.Compare(boxes[b].H, boxes[a].H) })

	// A column is a box in the current row with those stacked under it.
	type column struct{ x, w, h float64 }
	var row []column
	spots := make([]ble.Point, len(boxes))
	cx, cy, rowH := x, y, 0.0
	for _, i := range order {
		b := boxes[i]
		if c := slices.IndexFunc(row, func(c column) bool { return b.W <= c.w && c.h+gap+b.H <= rowH }); c >= 0 {
			spots[i] = ble.Point{X: row[c].x, Y: cy + row[c].h + gap}
			row[c].h += gap + b.H
			continue
		}
		if cx > x && cx+b.W > edge {
			cx, cy, rowH, row = x, cy+rowH+gap, 0, row[:0]
		}
		spots[i] = ble.Point{X: cx, Y: cy}
		row = append(row, column{cx, b.W, b.H})
		cx += b.W + gap
		rowH = max(rowH, b.H)
	}
	return spots
}
