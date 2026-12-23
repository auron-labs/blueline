package ble

// style_stats.go counts what a laid-out design looks like: its page fills,
// colours, type sizes, radii and borders. The eval command compares these
// across agent runs.

import (
	"math"
	"slices"
)

// StyleStats is a census of a laid-out design, instances included.
type StyleStats struct {
	PageFills []string // each top-level frame's solid fill as #RRGGBB, "" when it has none; components are not pages
	// ColourUses counts the nodes (shapes, text, icons) whose fill is each
	// solid colour; ColourArea adds up the box area of the non-text ones.
	// Overlapping boxes are counted once each.
	ColourUses  map[string]int
	ColourArea  map[string]float64
	FontSizes   []float64 // distinct, ascending
	CornerRadii []float64 // distinct non-zero largest radii of frames and rectangles, ascending
	// Frames excludes top-level screens; StrokedFrames have a visible stroke
	// and NestedStrokedFrames are stroked frames inside another stroked frame.
	Frames, StrokedFrames, NestedStrokedFrames int
}

// StyleStats takes the census of every top-level layer.
func (l *LaidOut) StyleStats() StyleStats {
	d := l.doc
	st := StyleStats{ColourUses: map[string]int{}, ColourArea: map[string]float64{}}
	var walk func(e *Expanded, top, inStroked bool)
	walk = func(e *Expanded, top, inStroked bool) {
		n, theme := e.Node, d.ThemeAt(e)
		hex := ""
		if c, ok := d.solidFill(n, theme); ok {
			hex = c.Opaque().Hex()
			st.ColourUses[hex]++
			if b := l.Boxes[e]; n.Type != "text" {
				st.ColourArea[hex] += b.W * b.H
			}
		}
		switch n.Type {
		case "text":
			size, ok := d.EvalNum(n, "fontSize", theme)
			if !ok || size == 0 {
				size = DefaultFontSize
			}
			st.FontSizes = append(st.FontSizes, size)
		case "frame", "rectangle":
			if r, _, ok := d.CornerRadii(n, theme); ok && r > 0 {
				st.CornerRadii = append(st.CornerRadii, r)
			}
		}
		stroked := false
		if n.Type == "frame" {
			// A component origin at the top level is not a screen.
			if top && !n.Reusable() {
				st.PageFills = append(st.PageFills, hex)
			} else {
				st.Frames++
				if _, has := n.get("stroke"); has && d.StrokeWidth(n, theme) > 0 {
					stroked = true
					st.StrokedFrames++
					if inStroked {
						st.NestedStrokedFrames++
					}
				}
			}
		}
		for _, child := range e.Children {
			walk(child, false, inStroked || stroked)
		}
	}
	for _, root := range l.Roots {
		walk(root, true, false)
	}
	st.FontSizes = distinctSorted(st.FontSizes)
	st.CornerRadii = distinctSorted(st.CornerRadii)
	return st
}

func distinctSorted(values []float64) []float64 {
	for i, v := range values {
		values[i] = math.Round(v*100) / 100
	}
	slices.Sort(values)
	return slices.Compact(values)
}
