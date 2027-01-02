package render

// part.go: painting a layout in shares and in stretches. While one layer of a
// large drawing is dragged or edited, the rest stays as it is: painted once
// as what lies below the layer and what lies above it, the two are shown
// again for every step, with the layer alone painted anew between them. And a
// drawing that takes several frames to paint is painted a stretch a frame, in
// the order it is painted, each stretch over the ones before.

import (
	"blueline/internal/ble"

	"github.com/auron-labs/mygo/ui"
)

// Share is the part of a layout a paint is of, about one of its layers.
type Share int

const (
	// Whole is all of it.
	Whole Share = iota
	// Below is what is painted before the layer: the layers before it, and
	// what the layers it is in paint themselves.
	Below
	// Apart is the layer itself, where the layers it is in let it show.
	Apart
	// Above is what is painted after the layer.
	Above
	// Alone is the layer itself as Apart paints it, but all of it: not held to
	// the layers it is in or to a mask.
	Alone
)

// Part says which share of a layout to paint.
type Part struct {
	Share Share
	// Layer is the layer the share is about. Painted in shares, none of the
	// layers it is in may hold theirs together (Extents.Changes).
	Layer *ble.Expanded
	// Instead, when set, draws Layer in the Apart share in place of painting
	// it, as a picture kept of it: at is its box in the painter's units.
	Instead func(p *ui.Painter, at ui.Rect)

	// From and Work hold the paint to a stretch of its share, in the order
	// it is painted: the paint leaves out what the places before From paint,
	// and stops once it has painted Work worth (Painted.Work), for another
	// paint to go on from Painted.Next over what this one painted. Work 0
	// paints all that is left. The stretches of one layout and one view,
	// painted over each other, are the pixels of one paint. Order, when set,
	// keeps the places for the stretches after the first.
	From, Work int
	Order      *Order

	// next is, for each layer Layer is in, the layer in it that Layer is or
	// is in, and top the top-level one.
	next map[*ble.Expanded]*ble.Expanded
	top  *ble.Expanded
}

// Order is the order a layout is painted in, for one view of it: the first
// stretch of a paint finds it, and the ones after go by it.
type Order struct {
	// places are the places in the order of what each layer paints, itself
	// and what it holds: from the first up to the second.
	places map[*ble.Expanded][2]int
}

// stretch reports whether the part is a stretch of its share.
func (pt *Part) stretch() bool {
	return pt != nil && (pt.From > 0 || pt.Work > 0)
}

// stretching reports whether the paint is of a stretch.
func (st *drawState) stretching() bool { return st.places != nil }

// left reports whether anything e paints, itself or what it holds, is left
// for the stretch to paint.
func (st *drawState) left(e *ble.Expanded) bool {
	at := st.places[e]
	return !st.stopped && at[1] > at[0] && at[1] > st.part.From
}

// owes reports whether the paint is to paint what has place i in the order.
func (st *drawState) owes(i int) bool {
	return !st.stretching() || !st.stopped && i >= st.part.From
}

// painted notes that place i is painted, which ends a stretch that has
// painted its fill.
func (st *drawState) painted(i int) {
	if st.stretching() && st.part.Work > 0 && st.found.Work >= st.part.Work && !st.stopped {
		st.stopped = true
		st.found.Next = i + 1
	}
}

// place gives e and what it holds their places in the order of painting,
// from at, and returns the place after them. It goes through the layers as
// node does, so that every stretch counts the same.
func (st *drawState) place(e *ble.Expanded, at int) int {
	first := at
	defer func() { st.places[e] = [2]int{first, at} }()
	box, ok := st.boxes.Get(e)
	if !ok || st.culled(e) || st.tooSmall(e, box) {
		return at
	}
	s := st.style(e)
	if s.hidden {
		return at
	}
	at++
	// A blurred layer is painted as one picture, with what it holds.
	if s.blur > 0 {
		return at
	}
	if x := (ble.Transform{Rot: s.rot, FlipX: s.flipX, FlipY: s.flipY}); !x.Identity() {
		st.transformed++
		defer func() { st.transformed-- }()
	}
	for _, k := range e.Children {
		at = st.place(k, at)
	}
	// The effects a layer paints over what it holds come after it (body).
	if s.effects && s.shaped && (e.Node.Type == "group" || e.Node.Type == "frame") {
		at++
	}
	return at
}

// chain finds the layers Layer is in.
func (pt *Part) chain() {
	if pt == nil || pt.Share == Whole || pt.next != nil {
		return
	}
	pt.next = map[*ble.Expanded]*ble.Expanded{}
	pt.top = pt.Layer
	for e := pt.Layer; e.Parent != nil; e = e.Parent {
		pt.next[e.Parent] = e
		pt.top = e.Parent
	}
}

// holds reports whether e is a layer the part's layer is in.
func (st *drawState) holds(e *ble.Expanded) bool {
	return st.part != nil && st.part.next[e] != nil
}

// shows reports whether the paint is of child, one of the layers of e, which
// holds the part's layer, or of something in it. passed says the layers of e
// up to the one holding the part's layer have been gone through, and is set
// when child is that one.
func (st *drawState) shows(e, child *ble.Expanded, passed *bool) bool {
	pt := st.part
	var next *ble.Expanded
	if e == nil {
		next = pt.top
	} else {
		next = pt.next[e]
	}
	switch {
	case child == next:
		*passed = true
		// The layer itself is painted apart; the ones it is in have a share
		// in each part.
		return child != pt.Layer || pt.Share == Apart || pt.Share == Alone
	case !*passed:
		return pt.Share == Below
	default:
		return pt.Share == Above
	}
}

// Painted is what a paint found out of what it painted.
type Painted struct {
	// Work is about how much there was to paint: the points of the outlines
	// drawn, and some for each layer.
	Work int
	// Beneath says something painted read what was painted beneath it, as a
	// blended fill does: painted in shares, it would read its own share only.
	Beneath bool
	// Next is where a stretch (Part.Work) stopped: the place for the next to
	// go on from, and 0 when nothing is left to paint.
	Next int
}

// layerWork is what a layer counts for in Painted.Work beside its outline.
const layerWork = 32
