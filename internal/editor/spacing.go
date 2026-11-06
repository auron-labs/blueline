package editor

import (
	"cmp"
	"math"
	"slices"
	"strconv"

	"penpoc/internal/pen"
)

// spacingMark is one measured gap: a segment from From to To along an axis,
// drawn at At on the other axis. Horizontal marks run along X.
type spacingMark struct {
	Horizontal bool
	From, To   float64
	At         float64
}

// Value is the gap length.
func (m spacingMark) Value() float64 { return m.To - m.From }

// formatDistance renders a measurement without trailing zeros: 12, 12.5.
func formatDistance(v float64) string {
	return strconv.FormatFloat(math.Round(v*100)/100, 'f', -1, 64)
}

// roundHalf rounds to the nearest half pixel.
func roundHalf(v float64) float64 { return math.Round(v*2) / 2 }

// spacingSnap is the result of snapping a moving rect to an equal gap.
type spacingSnap struct {
	Delta float64       // movement along the axis that makes the gaps equal
	OK    bool          // a gap equal to another was found within tolerance
	Marks []spacingMark // every gap now equal to the snapped one
}

const equalGapEpsilon = 0.01

// equalSpacingSnap finds the smallest move of moving along one axis, within
// tol, that makes the gap to its neighbour among sibs equal to a gap that
// already exists between two other siblings of the same row (or column when
// horizontal is false). Sitting between two siblings also snaps to equal gaps
// on both sides.
func equalSpacingSnap(moving pen.Rect, sibs []pen.Rect, horizontal bool, tol float64) spacingSnap {
	if !horizontal {
		moving = transpose(moving)
		sibs = slices.Clone(sibs)
		for i := range sibs {
			sibs[i] = transpose(sibs[i])
		}
	}
	res := equalSpacingSnapRow(moving, sibs, tol)
	if !horizontal {
		for i := range res.Marks {
			res.Marks[i].Horizontal = false
		}
	}
	return res
}

func transpose(r pen.Rect) pen.Rect { return pen.Rect{X: r.Y, Y: r.X, W: r.H, H: r.W} }

type gapCandidate struct {
	delta float64
	gap   float64 // the gap the snapped placement shares with the row
}

func equalSpacingSnapRow(moving pen.Rect, sibs []pen.Rect, tol float64) spacingSnap {
	var row []pen.Rect
	for _, s := range sibs {
		if overlap(moving.Y, moving.Y+moving.H, s.Y, s.Y+s.H) > 0 {
			row = append(row, s)
		}
	}
	slices.SortFunc(row, func(a, b pen.Rect) int { return cmp.Compare(a.X, b.X) })

	// gaps between consecutive siblings of the row
	var existing []spacingMark
	for i := 0; i+1 < len(row); i++ {
		a, b := row[i], row[i+1]
		if g := b.X - (a.X + a.W); g > equalGapEpsilon {
			existing = append(existing, spacingMark{Horizontal: true, From: a.X + a.W, To: b.X, At: overlapMid(a, b)})
		}
	}

	// nearest sibling on each side of the moving rect
	var left, right *pen.Rect
	for i := range row {
		s := &row[i]
		if s.X+s.W <= moving.X+moving.W/2 {
			if left == nil || s.X+s.W > left.X+left.W {
				left = s
			}
		} else if right == nil || s.X < right.X {
			right = s
		}
	}

	var best *gapCandidate
	consider := func(delta, gap float64) {
		if math.Abs(delta) <= tol && (best == nil || math.Abs(delta) < math.Abs(best.delta)) {
			best = &gapCandidate{delta, gap}
		}
	}
	for _, e := range existing {
		g := e.Value()
		if left != nil {
			consider(left.X+left.W+g-moving.X, g)
		}
		if right != nil {
			consider(right.X-g-moving.W-moving.X, g)
		}
	}
	if left != nil && right != nil {
		if g := (right.X - (left.X + left.W) - moving.W) / 2; g > 0 {
			consider(left.X+left.W+g-moving.X, g)
		}
	}
	if best == nil {
		return spacingSnap{}
	}

	snapped := moving
	snapped.X += best.delta
	res := spacingSnap{Delta: best.delta, OK: true}
	for _, e := range existing {
		if math.Abs(e.Value()-best.gap) <= equalGapEpsilon {
			res.Marks = append(res.Marks, e)
		}
	}
	// the new gaps to the neighbours, when they match
	if left != nil && math.Abs(snapped.X-(left.X+left.W)-best.gap) <= equalGapEpsilon {
		res.Marks = append(res.Marks, spacingMark{Horizontal: true, From: left.X + left.W, To: snapped.X, At: overlapMid(*left, snapped)})
	}
	if right != nil && math.Abs(right.X-(snapped.X+snapped.W)-best.gap) <= equalGapEpsilon {
		res.Marks = append(res.Marks, spacingMark{Horizontal: true, From: snapped.X + snapped.W, To: right.X, At: overlapMid(snapped, *right)})
	}
	return res
}

func overlap(a0, a1, b0, b1 float64) float64 { return min(a1, b1) - max(a0, b0) }

// overlapMid is the middle of the vertical overlap of a and b.
func overlapMid(a, b pen.Rect) float64 {
	return (max(a.Y, b.Y) + min(a.Y+a.H, b.Y+b.H)) / 2
}

// hoverDistances measures from the selection's edges to the hovered rect: the
// gap between facing edges when they are apart on an axis, otherwise the
// offsets between their matching edges (the paddings, when one contains the
// other).
func hoverDistances(sel, target pen.Rect) []spacingMark {
	marks := axisDistances(sel, target)
	for _, m := range axisDistances(transpose(sel), transpose(target)) {
		m.Horizontal = false
		marks = append(marks, m)
	}
	return marks
}

// axisDistances measures along X. Each mark sits at the middle of the
// selection's Y range, or of the overlap when the two share one.
func axisDistances(sel, target pen.Rect) []spacingMark {
	at := (sel.Y + sel.Y + sel.H) / 2
	if overlap(sel.Y, sel.Y+sel.H, target.Y, target.Y+target.H) > 0 {
		at = overlapMid(sel, target)
	}
	sl, sr, tl, tr := sel.X, sel.X+sel.W, target.X, target.X+target.W
	var marks []spacingMark
	add := func(from, to float64) {
		if to-from > equalGapEpsilon {
			marks = append(marks, spacingMark{Horizontal: true, From: from, To: to, At: at})
		}
	}
	switch {
	case sr <= tl:
		add(sr, tl)
	case tr <= sl:
		add(tr, sl)
	default:
		add(min(sl, tl), max(sl, tl))
		add(min(sr, tr), max(sr, tr))
	}
	return marks
}
