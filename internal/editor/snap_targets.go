package editor

import (
	"blueline/internal/ble"
	"cmp"
	"math"
	"slices"
	"strings"
)

// snapTargets are the edges a move snaps to, kept for the length of the
// gesture: every layer but the moving ones and their descendants, by
// top-level layer. A layer that the next layout keeps keeps its boxes, so only
// the layers laid out anew, such as the one holding what moves, are gathered
// again on each step.
type snapTargets struct {
	moving string // the path of the moving layer they leave out
	// layers are the top-level layers snapped to, in order.
	layers []*ble.Expanded
	roots  map[*ble.Expanded]*rootSnapEdges
}

// rootSnapEdges are the snapping edges of one top-level layer's subtree,
// sorted by position on each axis.
type rootSnapEdges struct {
	xs, ys []snapEdge
}

// snapEdge is a layer's start, centre or end on one axis. order is its place
// in a walk of the top-level layer, three to a layer, which breaks ties as
// considering the layers in that walk would.
type snapEdge struct {
	at    float64
	order int
}

// snapTargetsFor is the gesture's targets for the layout laid, gathered again
// for the top-level layers laid out since the last step.
func (cv *canvas) snapTargetsFor(g *gesture, laid *ble.LaidOut, moving string) *snapTargets {
	t := g.snap
	if t == nil || t.moving != moving {
		t = &snapTargets{moving: moving}
	}
	// A screen being arranged snaps to where the others are, not to whichever
	// copy of theirs is edited.
	t.layers = laid.Roots
	if !strings.Contains(moving, "/") {
		t.layers = laid.Placed()
	}
	roots := make(map[*ble.Expanded]*rootSnapEdges, len(t.layers))
	for _, root := range t.layers {
		if edges, ok := t.roots[root]; ok {
			roots[root] = edges
		} else {
			roots[root] = gatherSnapEdges(laid, root, g.baseBox)
		}
	}
	t.roots = roots
	g.snap = t
	return t
}

// gatherSnapEdges walks root in the order snapping considers layers, leaving
// out the moving layers and their descendants.
func gatherSnapEdges(laid *ble.LaidOut, root *ble.Expanded, moving map[string]ble.Rect) *rootSnapEdges {
	r := &rootSnapEdges{}
	order := 0
	var visit func(e *ble.Expanded)
	visit = func(e *ble.Expanded) {
		if _, ok := moving[e.Path()]; ok {
			return
		}
		if b, ok := laid.Boxes.Get(e); ok {
			for i, at := range [3]float64{b.X, b.X + b.W/2, b.X + b.W} {
				r.xs = append(r.xs, snapEdge{at, order + i})
			}
			for i, at := range [3]float64{b.Y, b.Y + b.H/2, b.Y + b.H} {
				r.ys = append(r.ys, snapEdge{at, order + i})
			}
			order += 3
		}
		for _, k := range e.Children {
			visit(k)
		}
	}
	visit(root)
	byAt := func(a, b snapEdge) int { return cmp.Compare(a.at, b.at) }
	slices.SortFunc(r.xs, byAt)
	slices.SortFunc(r.ys, byAt)
	return r
}

// snap finds on each axis the closest edge within tolerance of one of the
// moving box's start, centre and end, as considering every target in turn
// would: the nearest wins, and of equally near ones, the first considered.
func (t *snapTargets) snap(mx, my [3]float64, cx, cy *snapAxis) {
	type best struct {
		ok          bool
		dist        float64
		root, order int
		from        int
		delta, at   float64
	}
	find := func(axis func(*rootSnapEdges) []snapEdge, ms [3]float64, s *snapAxis) {
		var b best
		for ri, root := range t.layers {
			edges := axis(t.roots[root])
			for fi, m := range ms {
				// A wide window, so that rounding cannot hide an edge the exact
				// test below takes.
				lo, _ := slices.BinarySearchFunc(edges, m-2*s.tol, func(e snapEdge, at float64) int { return cmp.Compare(e.at, at) })
				for _, e := range edges[lo:] {
					if e.at > m+2*s.tol {
						break
					}
					d := e.at - m
					dist := math.Abs(d)
					if dist > s.tol {
						continue
					}
					if !b.ok || dist < b.dist || dist == b.dist && (ri < b.root || ri == b.root && (e.order < b.order || e.order == b.order && fi < b.from)) {
						b = best{true, dist, ri, e.order, fi, d, e.at}
					}
				}
			}
		}
		if b.ok {
			s.ok, s.delta, s.at = true, b.delta, b.at
		}
	}
	find(func(r *rootSnapEdges) []snapEdge { return r.xs }, mx, cx)
	find(func(r *rootSnapEdges) []snapEdge { return r.ys }, my, cy)
}
