package main

// editor.go: the editing session — canvas viewport, tools, selection,
// drag/move/resize gestures, snapping and keyboard shortcuts. All
// mutations flow through Workspace transactions (undo/redo).

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type toolKind int

const (
	toolSelect toolKind = iota
	toolHand
	toolFrame
	toolRect
	toolEllipse
	toolText
	toolNote
	toolLine
	toolPen
	toolPolygon
	toolIcon
)

var toolOrder = []struct {
	kind  toolKind
	label string
	key   ui.Key
}{
	{toolSelect, "Select", ui.KeyV},
	{toolHand, "Pan", ui.KeyH},
	{toolFrame, "Frame", ui.KeyF},
	{toolRect, "Rectangle", ui.KeyR},
	{toolEllipse, "Ellipse", ui.KeyO},
	{toolText, "Text", ui.KeyT},
	{toolNote, "Note", ui.KeyN},
	{toolLine, "Line", ui.KeyL},
	{toolPen, "Pen", ui.KeyP},
	{toolPolygon, "Polygon", ui.KeyY},
	{toolIcon, "Icon", ui.KeyI},
}

// session is the per-document editing state.
type session struct {
	ws        *Workspace
	doc       *Document
	images    *ImageCache
	changedFn func()

	sel    []string // expanded paths, paint order
	enter  string   // expanded path of container whose interior is selectable
	tool   toolKind
	snapOn bool

	zoom float64
	panX float64
	panY float64
	viewW float64
	viewH float64

	drag   *gesture
	status string

	spaceDown bool              // Space held: canvas pans whatever the tool
	collapsed map[string]bool   // collapsed layer rows
	renaming  string            // expanded path being renamed, "" none
	renameBuf string            // rename field text
	showLayers    bool
	showInspector bool

	// pen tool in-progress path
	penPts    []penPoint
	penClosed bool
	// node-edit mode (double-click a path): point/handle editing
	pathEdit   string
	editPts    []penPoint
	editClosed bool
	editSel    int
	// in-canvas text editing
	textEdit string // expanded path being edited, "" none
	textBuf  string

	// open live-browser windows keyed by node ID (IO-07)
	browserWins map[string]*mygo.Window

	// presentIdx: slide being presented, -1 when not presenting (SLIDE-01)
	presentIdx int

	// per-frame expanded tree for hit tests and panels
	roots  []*expanded
	boxes  map[*expanded]Rect
	byPath map[string]*expanded
}

type gesture struct {
	kind    string // "pan" "move" "resize" "marquee" "draw" "press" "rotate"
	start   P      // document-space press point
	last    P
	screen  P // last screen point (pan)
	handle  int
	moved   bool
	additive bool
	deep    bool // ⌘ held at gesture start: deep select
	basePos map[string]P
	baseBox map[string]Rect
	drawR   Rect
	guides  []guide
	// rotate gesture state
	rotCenter P
	rotStart  map[string]float64 // per-node base rotation
	rotPos    map[string]P       // per-node base x/y
}

type guide struct {
	vertical bool
	at       float64
	from, to float64
}

type P struct{ X, Y float64 }

func newSession(doc *Document) *session {
	return &session{
		ws: NewWorkspace(doc), doc: doc, images: NewImageCache(),
		zoom: 1, panX: 80, panY: 80, snapOn: true, tool: toolSelect,
		collapsed: map[string]bool{}, showLayers: true, showInspector: true,
		presentIdx: -1,
	}
}

// ---------- coordinates ----------

func (s *session) toDoc(p P) P { return P{(p.X - s.panX) / s.zoom, (p.Y - s.panY) / s.zoom} }

func (s *session) scrRect(r Rect) ui.Rect {
	return ui.Rect{
		X: float32(r.X*s.zoom + s.panX), Y: float32(r.Y*s.zoom + s.panY),
		W: float32(r.W * s.zoom), H: float32(r.H * s.zoom),
	}
}

// evPt converts an input event's screen position to P.
func evPt(ev ui.InputEvent) P { return P{float64(ev.X), float64(ev.Y)} }

// ---------- tree / selection ----------

// refresh recomputes the expanded tree, layout boxes and the path index.
func (s *session) refresh() {
	s.boxes, s.roots = s.doc.Layout(TextMeasure)
	s.byPath = map[string]*expanded{}
	var walk func(e *expanded, prefix string)
	walk = func(e *expanded, prefix string) {
		path := prefix + e.node.ID
		s.byPath[path] = e
		for _, k := range e.kids {
			walk(k, path+"/")
		}
	}
	for _, r := range s.roots {
		walk(r, "")
	}
	// drop dead selections
	var keep []string
	for _, id := range s.sel {
		if s.byPath[id] != nil {
			keep = append(keep, id)
		}
	}
	s.sel = keep
	if s.enter != "" && s.byPath[s.enter] == nil {
		s.enter = ""
	}
}

// pathOf returns the slash-joined expanded address of e.
func (s *session) pathOf(e *expanded) string {
	for p, ex := range s.byPath {
		if ex == e {
			return p
		}
	}
	return ""
}

func (s *session) findPath(path string) *expanded { return s.byPath[path] }

// exParent returns the expanded parent via the node chain.
func (s *session) exParent(e *expanded) *expanded { return e.owner }

// selectionNodes resolves selected paths to expanded nodes.
func (s *session) selectionNodes() []*expanded {
	var out []*expanded
	for _, id := range s.sel {
		if e := s.byPath[id]; e != nil {
			out = append(out, e)
		}
	}
	return out
}

// selectable maps a hit node to what the click selects: outside an
// entered container a hit inside an instance lands on the instance.
func (s *session) selectable(e *expanded) *expanded {
	if s.enter == "" {
		cur := e
		for cur.owner != nil {
			cur = cur.owner
		}
		return cur
	}
	// entered: hits must stay inside the entered container
	for cur := e; cur != nil; cur = cur.owner {
		path := s.pathOf(cur)
		if path == s.enter {
			return e
		}
	}
	return nil
}

// hit returns the expanded node a click selects at a document point:
// normally the outermost level, the deepest with ⌘.
func (s *session) hit(p P) *expanded {
	best := s.hitRaw(p)
	if best == nil {
		return nil
	}
	return s.selectable(best)
}

// hitRaw returns the deepest expanded node at a document point.
func (s *session) hitRaw(p P) *expanded {
	var best *expanded
	var visit func(e *expanded)
	visit = func(e *expanded) {
		b, ok := s.boxes[e]
		if !ok || !(p.X >= b.X && p.X <= b.X+b.W && p.Y >= b.Y && p.Y <= b.Y+b.H) {
			return
		}
		if s.enter != "" {
			inside := false
			for cur := e; cur != nil; cur = cur.owner {
				if s.pathOf(cur) == s.enter {
					inside = true
					break
				}
			}
			if !inside {
				return
			}
		}
		for i := len(e.kids) - 1; i >= 0; i-- {
			visit(e.kids[i])
		}
		if best == nil {
			best = e
		}
	}
	for i := len(s.roots) - 1; i >= 0; i-- {
		visit(s.roots[i])
	}
	return best
}

// selBox unions selected boxes (document space).
func (s *session) selBox() (Rect, bool) {
	var u Rect
	first := true
	for _, e := range s.selectionNodes() {
		b, ok := s.boxes[e]
		if !ok {
			continue
		}
		if first {
			u, first = b, false
		} else {
			u = union(u, b)
		}
	}
	return u, !first
}

func union(a, b Rect) Rect {
	x0, y0 := min(a.X, b.X), min(a.Y, b.Y)
	x1, y1 := max(a.X+a.W, b.X+b.W), max(a.Y+b.H, b.Y+b.H)
	return Rect{X: x0, Y: y0, W: x1 - x0, H: y1 - y0}
}

// ---------- mutation helpers ----------

// refOwner finds the document ref node whose subtree contains e, and
// the descendant path below it; nil when e is plain document content.
func (s *session) refOwner(e *expanded) (*Node, string) {
	// the innermost expanded ancestor that is itself an instance root
	var root *expanded
	for cur := e; cur != nil; cur = cur.owner {
		if cur.ref != nil && cur.node.ID == cur.ref.ID {
			root = cur
		}
	}
	if root == nil {
		return nil, ""
	}
	if root == e {
		return e.ref, ""
	}
	var segs []string
	var chain []*expanded
	for cur := e; cur != nil && cur != root; cur = cur.owner {
		chain = append(chain, cur)
	}
	for i := len(chain) - 1; i >= 0; i-- {
		segs = append(segs, chain[i].source.ID)
	}
	return root.ref, strings.Join(segs, "/")
}

// setProp writes a property on the document node backing e, going
// through the ref's descendants map when e is inside an instance.
func (s *session) setProp(e *expanded, key string, v any) {
	if ref, path := s.refOwner(e); ref != nil {
		if path == "" {
			ref.Set(key, v)
		} else {
			s.setDescendant(ref, path, key, v)
		}
		return
	}
	e.node.Set(key, v)
}

// setDescendant merges key:v into ref's descendants[path] spec.
func (s *session) setDescendant(ref *Node, path, key string, v any) {
	desc, _ := ref.get("descendants")
	m, _ := desc.(map[string]any)
	if m == nil {
		m = map[string]any{}
	}
	spec, _ := m[path].(map[string]any)
	if spec == nil {
		spec = map[string]any{}
	}
	spec[key] = v
	m[path] = spec
	ref.Set("descendants", m)
}

// docNode returns the document node for e when it is one (no instance
// in between).
func (s *session) docNode(e *expanded) *Node {
	if ref, _ := s.refOwner(e); ref != nil {
		return nil
	}
	return e.node
}

// ---------- gestures ----------

func (s *session) press(pt P, ev ui.InputEvent) {
	dp := s.toDoc(pt)
	if s.spaceDown {
		s.drag = &gesture{kind: "pan", screen: pt}
		return
	}
	if s.textEdit != "" {
		// clicking away commits the text edit
		s.commitTextEdit()
	}
	if s.tool == toolPen {
		s.penPress(dp)
		return
	}
	if s.pathEdit != "" {
		if s.pathEditPress(dp, mods{dbl: ev.Clicks >= 2, alt: ev.Mods&ui.Alt != 0}) {
			return
		}
		s.exitPathEdit()
	}
	switch s.tool {
	case toolHand:
		s.drag = &gesture{kind: "pan", screen: pt}
		return
	case toolSelect:
		if h := s.handleAt(pt); h >= 8 {
			s.beginRotate(pt)
			return
		}
		if h := s.handleAt(pt); h >= 0 {
			g := &gesture{kind: "resize", handle: h, start: dp, baseBox: map[string]Rect{}, basePos: map[string]P{}}
			for _, e := range s.selectionNodes() {
				if b, ok := s.boxes[e]; ok {
					g.baseBox[s.pathOf(e)] = b
				}
			}
			s.ws.BeginGesture()
			s.drag = g
			return
		}
		e := s.hit(dp)
		if ev.Mods&ui.Cmd != 0 {
			// ⌘+click selects the deepest node directly (deep select).
			e = s.hitRaw(dp)
		}
		if e != nil {
			if ev.Clicks >= 2 {
				switch {
				case e.node.Type == "text" || e.node.Type == "note":
					s.startTextEdit(e)
				case e.node.Type == "path":
					s.enterPathEdit(e)
				default:
					s.enterNode(e)
				}
				return
			}
			s.clickSelect(e, ev.Mods&ui.Shift != 0)
			if ev.Mods&ui.Alt != 0 {
				// ⌥+drag drags off a duplicate.
				s.duplicate()
			}
			g := &gesture{kind: "press", start: dp, additive: ev.Mods&ui.Shift != 0,
				basePos: map[string]P{}, baseBox: map[string]Rect{}}
			for _, e2 := range s.selectionNodes() {
				b, ok := s.boxes[e2]
				if !ok {
					continue
				}
				id := s.pathOf(e2)
				g.baseBox[id] = b
				g.basePos[id] = P{b.X, b.Y}
			}
			s.drag = g
			return
		}
		s.drag = &gesture{kind: "marquee", start: dp, last: dp,
			additive: ev.Mods&ui.Shift != 0, deep: ev.Mods&ui.Cmd != 0}
		if !s.drag.additive {
			s.sel = nil
		}
		return
	default:
		s.drag = &gesture{kind: "draw", start: dp, last: dp}
	}
}

func (s *session) clickSelect(e *expanded, additive bool) {
	id := s.pathOf(e)
	if additive {
		for i, x := range s.sel {
			if x == id {
				s.sel = append(s.sel[:i], s.sel[i+1:]...)
				return
			}
		}
		s.sel = append(s.sel, id)
		return
	}
	if len(s.sel) != 1 || s.sel[0] != id {
		s.sel = []string{id}
	}
}

func (s *session) enterNode(e *expanded) {
	if len(e.kids) == 0 {
		s.sel = []string{s.pathOf(e)}
		return
	}
	s.enter = s.pathOf(e)
	s.sel = []string{s.enter}
	s.status = "Entered " + nodeLabel(e.node) + " — Esc to exit"
}

func (s *session) exitEnter() {
	if s.enter == "" {
		return
	}
	s.sel = []string{s.enter}
	s.enter = ""
}

func (s *session) handleAt(pt P) int {
	b, ok := s.selBox()
	if !ok {
		return -1
	}
	r := s.scrRect(b)
	f := func(x float32) float64 { return float64(x) }
	handles := [8]P{
		{f(r.X), f(r.Y)}, {f(r.X + r.W/2), f(r.Y)}, {f(r.X + r.W), f(r.Y)}, {f(r.X + r.W), f(r.Y + r.H/2)},
		{f(r.X + r.W), f(r.Y + r.H)}, {f(r.X + r.W/2), f(r.Y + r.H)}, {f(r.X), f(r.Y + r.H)}, {f(r.X), f(r.Y + r.H/2)},
	}
	for i, h := range handles {
		if math.Abs(pt.X-h.X) <= 6 && math.Abs(pt.Y-h.Y) <= 6 {
			return i
		}
	}
	// rotate zones: just outside the four corners (handles 8–11).
	corners := [4]P{handles[0], handles[2], handles[4], handles[6]}
	for i, h := range corners {
		d := math.Hypot(pt.X-h.X, pt.Y-h.Y)
		if d > 6 && d <= 15 {
			return 8 + i
		}
	}
	return -1
}

// dragMove advances the gesture; pt is screen space.
func (s *session) dragMove(pt P, ev ui.InputEvent) {
	g := s.drag
	if g == nil {
		return
	}
	dp := s.toDoc(pt)
	g.guides = nil
	switch g.kind {
	case "pan":
		s.panX += pt.X - g.screen.X
		s.panY += pt.Y - g.screen.Y
		g.screen = pt
	case "press":
		dx, dy := dp.X-g.start.X, dp.Y-g.start.Y
		if !g.moved && math.Hypot(dx*s.zoom, dy*s.zoom) > 3 {
			g.moved = true
			g.kind = "move"
			s.ws.BeginGesture()
		}
		if g.moved {
			s.applyMove(g, dx, dy, ev.Mods&ui.Shift != 0)
		}
	case "move":
		dx, dy := dp.X-g.start.X, dp.Y-g.start.Y
		s.applyMove(g, dx, dy, ev.Mods&ui.Shift != 0)
	case "resize":
		g.moved = true
		s.applyResize(g, dp, ev.Mods&ui.Shift != 0)
	case "rotate":
		g.moved = true
		s.applyRotate(g, dp, ev.Mods&ui.Shift != 0)
	case "marquee":
		g.last = dp
		s.applyMarquee(g)
	case "draw":
		g.last = dp
		g.drawR = Rect{
			X: min(g.start.X, g.last.X), Y: min(g.start.Y, g.last.Y),
			W: math.Abs(g.last.X - g.start.X),
			H: math.Abs(g.last.Y - g.start.Y),
		}
	case "penpoint":
		s.penDragPull(dp)
	case "ptmove":
		s.ptMove(g.handle, dp)
	case "hmove":
		s.hMove(g.handle, g.rotPos["which"].X, dp, ev.Mods&ui.Alt != 0)
	}
}

func (s *session) applyMove(g *gesture, dx, dy float64, axisLock bool) {
	if axisLock {
		if math.Abs(dx) > math.Abs(dy) {
			dy = 0
		} else {
			dx = 0
		}
	}
	if s.snapOn && len(g.baseBox) == 1 {
		dx, dy = s.snapDelta(g, dx, dy)
	}
	for id, base := range g.basePos {
		e := s.findPath(id)
		if e == nil {
			continue
		}
		b := g.baseBox[id]
		s.moveTo(e, base.X+dx, base.Y+dy, b)
	}
}

// moveTo writes x/y on e; children dragged inside a running flex layout
// become absolutely positioned at their visual spot.
func (s *session) moveTo(e *expanded, x, y float64, baseBox Rect) {
	s.ws.EditSimple("Move", func(d *Document) {
		if e.owner != nil {
			t := s.themeOf(e.owner)
			if lay, _ := d.EvalStr(e.owner.node, "layout", t); lay != "none" && lay != "" {
				if pos, _ := d.EvalStr(e.node, "position", s.themeOf(e)); pos != "absolute" {
					s.setProp(e, "position", "absolute")
				}
			}
		}
		if appPrefs.SnapPixel {
			x, y = math.Round(x), math.Round(y)
		}
		s.setProp(e, "x", float64(x))
		s.setProp(e, "y", float64(y))
	})
}

func (s *session) themeOf(e *expanded) Theme {
	lc := &layoutCtx{d: s.doc}
	return lc.themeAt(e)
}

func (s *session) applyResize(g *gesture, dp P, constrain bool) {
	b, ok := unionAll(g.baseBox)
	if !ok {
		return
	}
	dx, dy := dp.X-g.start.X, dp.Y-g.start.Y
	nb := resizeRect(b, g.handle, dx, dy)
	sx, sy := float64(1), float64(1)
	if b.W > 0 {
		sx = nb.W / b.W
	}
	if b.H > 0 {
		sy = nb.H / b.H
	}
	// Shift on a corner handle constrains the aspect ratio.
	if constrain && g.handle%2 == 0 {
		s := sx
		if math.Abs(sy-1) > math.Abs(sx-1) {
			s = sy
		}
		sx, sy = s, s
		nb.W, nb.H = b.W*s, b.H*s
	}
	s.ws.EditSimple("Resize", func(d *Document) {
		for id, bb := range g.baseBox {
			e := s.findPath(id)
			if e == nil {
				continue
			}
			nx := nb.X + (bb.X-b.X)*sx
			ny := nb.Y + (bb.Y-b.Y)*sy
			nw, nh := bb.W*sx, bb.H*sy
			if appPrefs.SnapPixel {
				nx, ny = math.Round(nx), math.Round(ny)
				nw, nh = math.Round(nw), math.Round(nh)
			}
			s.setProp(e, "x", nx)
			s.setProp(e, "y", ny)
			s.setProp(e, "width", nw)
			s.setProp(e, "height", nh)
		}
	})
}

func unionAll(m map[string]Rect) (Rect, bool) {
	var u Rect
	first := true
	for _, b := range m {
		if first {
			u, first = b, false
		} else {
			u = union(u, b)
		}
	}
	return u, !first
}

func resizeRect(b Rect, h int, dx, dy float64) Rect {
	x0, y0, x1, y1 := b.X, b.Y, b.X+b.W, b.Y+b.H
	switch h {
	case 0:
		x0, y0 = x0+dx, y0+dy
	case 1:
		y0 += dy
	case 2:
		x1, y0 = x1+dx, y0+dy
	case 3:
		x1 += dx
	case 4:
		x1, y1 = x1+dx, y1+dy
	case 5:
		y1 += dy
	case 6:
		x0, y1 = x0+dx, y1+dy
	case 7:
		x0 += dx
	}
	if x1 < x0 {
		x0, x1 = x1, x0
	}
	if y1 < y0 {
		y0, y1 = y1, y0
	}
	return Rect{X: x0, Y: y0, W: max(1, x1-x0), H: max(1, y1-y0)}
}

func (s *session) applyMarquee(g *gesture) {
	mr := Rect{
		X: min(g.start.X, g.last.X), Y: min(g.start.Y, g.last.Y),
		W: math.Abs(g.last.X - g.start.X),
		H: math.Abs(g.last.Y - g.start.Y),
	}
	if mr.W < 2 && mr.H < 2 {
		return
	}
	list := s.roots
	if s.enter != "" {
		if e := s.findPath(s.enter); e != nil {
			list = e.kids
		} else {
			list = nil
		}
	}
	seen := map[string]bool{}
	var sel []string
	if g.additive {
		sel = append(sel, s.sel...)
		for _, id := range sel {
			seen[id] = true
		}
	}
	if g.deep {
		// ⌘+drag selects the deepest nodes the box covers: collect
		// every intersected node, then drop ancestors of other hits.
		var hits []*expanded
		var walk func(list []*expanded)
		walk = func(list []*expanded) {
			for _, e := range list {
				if b, ok := s.boxes[e]; ok && intersects(mr, b) {
					hits = append(hits, e)
				}
				walk(e.kids)
			}
		}
		walk(list)
		paths := map[string]bool{}
		for _, e := range hits {
			paths[s.pathOf(e)] = true
		}
		for _, e := range hits {
			p := s.pathOf(e)
			ancestor := false
			for cur := e.owner; cur != nil; cur = cur.owner {
				if paths[s.pathOf(cur)] {
					ancestor = true
					break
				}
			}
			if !ancestor && !seen[p] {
				seen[p] = true
				sel = append(sel, p)
			}
		}
		s.sel = sel
		return
	}
	for _, c := range list {
		b, ok := s.boxes[c]
		if !ok || !intersects(mr, b) {
			continue
		}
		if id := s.pathOf(c); !seen[id] {
			seen[id] = true
			sel = append(sel, id)
		}
	}
	s.sel = sel
}

func intersects(a, b Rect) bool {
	return a.X < b.X+b.W && b.X < a.X+a.W && a.Y < b.Y+b.H && b.Y < a.Y+a.H
}

// ---------- snapping ----------

func (s *session) snapDelta(g *gesture, dx, dy float64) (float64, float64) {
	var moving Rect
	for _, b := range g.baseBox {
		moving = b
	}
	moving.X += dx
	moving.Y += dy
	cx := &snapAxis{tol: 6 / s.zoom}
	cy := &snapAxis{tol: 6 / s.zoom}
	var all []*expanded
	var gather func(list []*expanded)
	gather = func(list []*expanded) {
		for _, e := range list {
			all = append(all, e)
			gather(e.kids)
		}
	}
	gather(s.roots)
	for _, e := range all {
		if _, skip := g.baseBox[s.pathOf(e)]; skip {
			continue
		}
		// skip descendants of a moving node
		skip := false
		for cur := e; cur != nil; cur = cur.owner {
			if _, ok := g.baseBox[s.pathOf(cur)]; ok {
				skip = true
			}
		}
		if skip {
			continue
		}
		b, ok := s.boxes[e]
		if !ok {
			continue
		}
		for _, edge := range [3]float64{b.X, b.X + b.W/2, b.X + b.W} {
			for _, m := range [3]float64{moving.X, moving.X + moving.W/2, moving.X + moving.W} {
				cx.consider(m, edge)
			}
		}
		for _, edge := range [3]float64{b.Y, b.Y + b.H/2, b.Y + b.H} {
			for _, m := range [3]float64{moving.Y, moving.Y + moving.H/2, moving.Y + moving.H} {
				cy.consider(m, edge)
			}
		}
	}
	if cx.ok {
		dx += cx.delta
		g.guides = append(g.guides, guide{vertical: true, at: cx.at, from: moving.Y - 40, to: moving.Y + moving.H + 40})
	}
	if cy.ok {
		dy += cy.delta
		g.guides = append(g.guides, guide{vertical: false, at: cy.at, from: moving.X - 40, to: moving.X + moving.W + 40})
	}
	return dx, dy
}

type snapAxis struct {
	tol   float64
	delta float64
	at    float64
	ok    bool
}

func (s *snapAxis) consider(from, to float64) {
	d := to - from
	if math.Abs(d) <= s.tol && (!s.ok || math.Abs(d) < math.Abs(s.delta)) {
		s.ok, s.delta, s.at = true, d, to
	}
}

// ---------- drop ----------

func (s *session) drop(pt P, ev ui.InputEvent) {
	g := s.drag
	s.drag = nil
	if g == nil {
		return
	}
	s.status = ""
	switch g.kind {
	case "move", "resize", "rotate":
		s.ws.EndGesture()
	case "ptmove", "hmove":
		s.ws.EndGesture()
		s.writeBackPoints("Edit path")
	case "press":
		if !g.moved {
			// plain click: selection already applied on press
		}
	case "draw":
		s.finishDraw(g)
	}
	g.guides = nil
}

// finishDraw creates the drawn node as one transaction.
func (s *session) finishDraw(g *gesture) {
	r := g.drawR
	clicked := r.W < 4 && r.H < 4
	if clicked && s.tool != toolText && s.tool != toolNote {
		s.tool = toolSelect
		return
	}
	parent := s.drawParent()
	var created *Node
	err := s.ws.Edit("Draw", func(d *Document) error {
		n := s.newShape(d, r, clicked)
		if n == nil {
			return fmt.Errorf("no shape for tool")
		}
		d.AddChild(parent, n)
		created = n
		return nil
	})
	if err != nil {
		s.status = err.Error()
	}
	s.tool = toolSelect
	if created != nil {
		s.refresh()
		if e := s.findPath(created.ID); e != nil {
			s.sel = []string{s.pathOf(e)}
		}
	}
}

// drawParent is the container a drawn node lands in (the entered
// container, else the canvas root).
func (s *session) drawParent() *Node {
	if s.enter != "" {
		if e := s.findPath(s.enter); e != nil && isContainer(e.node) {
			return e.node
		}
	}
	return nil
}

// isContainer reports whether the node type holds children.
func isContainer(n *Node) bool {
	return n.Type == "frame" || n.Type == "group" || n.Type == "ref"
}

// nodeLabel is a short display name for the layers tree and status bar.
func nodeLabel(n *Node) string {
	if name := n.Name(); name != "" {
		return name
	}
	return n.Type + " " + n.ID
}

func (s *session) newShape(d *Document, r Rect, clicked bool) *Node {
	mk := func(t string, props map[string]any) *Node {
		n := &Node{Type: t, ID: d.newID(t), Props: props}
		return n
	}
	x, y := r.X, r.Y
	w, h := r.W, r.H
	switch s.tool {
	case toolFrame:
		if clicked {
			w, h = 100, 100
		}
		return mk("frame", map[string]any{"x": x, "y": y, "width": w, "height": h, "fill": "#FFFFFF", "clip": true})
	case toolRect:
		if clicked {
			w, h = 100, 100
		}
		return mk("rectangle", map[string]any{"x": x, "y": y, "width": w, "height": h, "fill": "#D9D9D9"})
	case toolEllipse:
		if clicked {
			w, h = 100, 100
		}
		return mk("ellipse", map[string]any{"x": x, "y": y, "width": w, "height": h, "fill": "#D9D9D9"})
	case toolText:
		return mk("text", map[string]any{"x": x, "y": y, "width": "fit", "height": "fit", "content": "Text", "fontSize": 16.0, "fill": "#202430"})
	case toolNote:
		return mk("note", map[string]any{"x": x, "y": y, "width": 160.0, "height": 120.0, "content": "Note"})
	case toolLine:
		n := mk("path", map[string]any{
			"x": x, "y": y, "width": w, "height": h,
			"geometry":    fmt.Sprintf("M0 0 L%g %g", r.W, r.H),
			"stroke":      "#202430",
			"strokeWidth": 2.0,
		})
		return n
	case toolPolygon:
		if clicked {
			w, h = 100, 100
		}
		return mk("polygon", map[string]any{"x": x, "y": y, "width": w, "height": h, "fill": "#D9D9D9", "polygonCount": 5.0})
	case toolIcon:
		if clicked {
			w, h = 24, 24
		}
		return mk("icon", map[string]any{"x": x, "y": y, "width": w, "height": h, "icon": "star", "fill": "#202430"})
	}
	return nil
}

// ---------- keyboard ----------

func (s *session) key(c *ui.Context, ev ui.InputEvent) bool {
	cmd := ev.Mods&ui.Cmd != 0
	shift := ev.Mods&ui.Shift != 0
	alt := ev.Mods&ui.Alt != 0
	// SLIDE-01: presentation mode keys take precedence.
	if s.presenting() {
		switch ev.Key {
		case ui.KeyEscape:
			s.presentIdx = -1
		case ui.KeyRight, ui.KeyDown, ui.KeySpace, ui.KeyEnter:
			s.presentNav(1)
		case ui.KeyLeft, ui.KeyUp:
			s.presentNav(-1)
		}
		return true
	}
	switch {
	case ev.Key == ui.KeyF5:
		s.startPresent()
		return true
	case cmd && ev.Key == ui.KeyZ && !shift:
		s.ws.Undo()
		return true
	case cmd && (ev.Key == ui.KeyY || (ev.Key == ui.KeyZ && shift)):
		s.ws.Redo()
		return true
	case cmd && ev.Key == ui.KeyA && !alt:
		s.selectAll()
		return true
	case cmd && ev.Key == ui.KeyC && !alt:
		s.copySelection(c, false)
		return true
	case cmd && ev.Key == ui.KeyX && !alt:
		s.copySelection(c, true)
		return true
	case cmd && ev.Key == ui.KeyV && !alt && !shift:
		if sel := s.selectionNodes(); len(sel) == 1 {
			if _, _, ok := s.slotTarget(sel[0]); ok {
				s.pasteIntoSlot(c.ReadClipboard())
				return true
			}
		}
		s.paste(c, false)
		return true
	case cmd && ev.Key == ui.KeyR && shift:
		s.paste(c, true)
		return true
	case cmd && ev.Key == ui.KeyD && !alt:
		s.duplicate()
		return true
	case cmd && ev.Key == ui.KeyG && alt:
		s.wrapFrame()
		return true
	case cmd && ev.Key == ui.KeyG && !shift:
		s.groupSelection()
		return true
	case cmd && ev.Key == ui.KeyG && shift:
		s.ungroup()
		return true
	case cmd && ev.Key == ui.KeyK && alt:
		s.createComponent()
		return true
	case cmd && ev.Key == ui.KeyX && alt:
		s.detachInstance()
		return true
	case cmd && ev.Key == ui.KeyBracketRight:
		s.reorder(1)
		return true
	case cmd && ev.Key == ui.KeyBracketLeft:
		s.reorder(-1)
		return true
	case ev.Key == ui.KeyBracketRight && !cmd:
		s.reorder(1)
		return true
	case ev.Key == ui.KeyBracketLeft && !cmd:
		s.reorder(-1)
		return true
	case ev.Key == ui.KeyA && shift && !cmd && !alt:
		s.setFlex(true)
		return true
	case ev.Key == ui.KeyA && shift && alt:
		s.setFlex(false)
		return true
	case ev.Key == ui.KeyH && shift && !cmd:
		s.flip(true)
		return true
	case ev.Key == ui.KeyV && shift && !cmd:
		s.flip(false)
		return true
	case ev.Key == ui.KeyW && alt && !cmd:
		s.alignSelection("top")
		return true
	case ev.Key == ui.KeyA && alt && !cmd:
		s.alignSelection("left")
		return true
	case ev.Key == ui.KeyS && alt && !cmd:
		s.alignSelection("bottom")
		return true
	case ev.Key == ui.KeyD && alt && !cmd:
		s.alignSelection("right")
		return true
	case ev.Key == ui.KeyH && alt && !cmd:
		s.alignSelection("hcenter")
		return true
	case ev.Key == ui.KeyV && alt && !cmd:
		s.alignSelection("vcenter")
		return true
	case ev.Key == ui.Key1 && shift:
		s.zoomFitAll()
		return true
	case ev.Key == ui.Key2 && shift:
		s.zoomFitSel()
		return true
	case cmd && ev.Key == ui.Key0:
		s.zoomAt(P{s.viewW / 2, s.viewH / 2}, 1/s.zoom)
		return true
	case cmd && (ev.Key == ui.KeyEqual || ev.Key == ui.KeyMinus):
		f := math.Exp(0.2)
		if ev.Key == ui.KeyMinus {
			f = 1 / f
		}
		s.zoomAt(P{s.viewW / 2, s.viewH / 2}, f)
		return true
	case cmd && ev.Key == ui.KeyQuote && !shift:
		appPrefs.PixelGrid = !appPrefs.PixelGrid
		appPrefs.save()
		return true
	case cmd && ev.Key == ui.KeyQuote && shift:
		appPrefs.SnapPixel = !appPrefs.SnapPixel
		appPrefs.save()
		s.status = map[bool]string{true: "Snap to pixel on", false: "Snap to pixel off"}[appPrefs.SnapPixel]
		return true
	case ev.Key == ui.KeyEscape:
		switch {
		case s.pathEdit != "":
			s.exitPathEdit()
		case len(s.penPts) > 0:
			s.commitPen()
			s.tool = toolSelect
		case s.textEdit != "":
			s.commitTextEdit()
		case s.enter != "":
			s.exitEnter()
		default:
			s.sel = nil
		}
		return true
	case ev.Key == ui.KeyEnter:
		if len(s.penPts) > 0 {
			s.commitPen()
			s.tool = toolSelect
			return true
		}
		if s.pathEdit != "" {
			s.exitPathEdit()
			return true
		}
		return false
	case ev.Key == ui.KeyDelete || ev.Key == ui.KeyBackspace:
		if s.pathEdit != "" {
			s.deletePoint()
			return true
		}
		s.deleteSelection()
		return true
	case ev.Key == ui.KeyX && s.pathEdit != "" && !cmd:
		s.splitAtPoint()
		return true
	case ev.Key == ui.KeyLeft, ev.Key == ui.KeyRight, ev.Key == ui.KeyUp, ev.Key == ui.KeyDown:
		d := appPrefs.NudgeSmall
		if shift {
			d = appPrefs.NudgeBig
		}
		var dx, dy float64
		switch ev.Key {
		case ui.KeyLeft:
			dx = -d
		case ui.KeyRight:
			dx = d
		case ui.KeyUp:
			dy = -d
		case ui.KeyDown:
			dy = d
		}
		s.nudge(dx, dy)
		return true
	}
	if !cmd && !shift && ev.Mods&ui.Alt == 0 {
		for _, t := range toolOrder {
			if ev.Key == t.key {
				if len(s.penPts) > 0 {
					s.commitPen()
				}
				s.tool = t.kind
				return true
			}
		}
	}
	return false
}

func (s *session) nudge(dx, dy float64) {
	sel := s.selectionNodes()
	if len(sel) == 0 {
		return
	}
	s.ws.EditSimple("Nudge", func(d *Document) {
		for _, e := range sel {
			b, ok := s.boxes[e]
			if !ok {
				continue
			}
			s.moveTo(e, b.X+dx, b.Y+dy, b)
		}
	})
}

func (s *session) deleteSelection() {
	var nodes []*Node
	for _, e := range s.selectionNodes() {
		if n := s.docNode(e); n != nil {
			nodes = append(nodes, n)
		} else {
			s.status = "Instance contents can't be deleted; detach or override"
		}
	}
	if len(nodes) == 0 {
		return
	}
	if err := s.ws.Delete(nodes...); err != nil {
		s.status = err.Error()
	}
	s.sel = nil
}

func (s *session) duplicate() {
	sel := s.selectionNodes()
	var docNodes []*Node
	for _, e := range sel {
		if n := s.docNode(e); n != nil {
			docNodes = append(docNodes, n)
		}
	}
	if len(docNodes) == 0 {
		return
	}
	var created []*Node
	s.ws.EditSimple("Duplicate", func(d *Document) {
		for _, n := range docNodes {
			parent := n.Parent()
			idx := n.Index() + 1
			var cp *Node
			if n.Reusable() {
				// duplicating an origin creates an instance, not a copy
				// of the component (COMP-01).
				cp = &Node{Type: "ref", Props: map[string]any{"ref": n.ID}}
				if x, ok := n.Num("x"); ok {
					cp.Set("x", x+12)
				}
				if y, ok := n.Num("y"); ok {
					cp.Set("y", y+12)
				}
				cp.ID = d.newID("ref")
			} else {
				cp = n.Clone()
				reID(d, cp)
				if x, ok := cp.Num("x"); ok {
					cp.Set("x", x+12)
				}
				if y, ok := cp.Num("y"); ok {
					cp.Set("y", y+12)
				}
			}
			d.Insert(parent, idx, cp)
			created = append(created, cp)
		}
	})
	if len(created) > 0 {
		s.refresh()
		s.sel = nil
		for _, n := range created {
			if e := s.findPath(n.ID); e != nil {
				s.sel = append(s.sel, s.pathOf(e))
			}
		}
	}
}

// reID assigns fresh IDs through a cloned subtree.
func reID(d *Document, n *Node) {
	used := map[string]bool{}
	d.EachNode(func(x *Node) bool { used[x.ID] = true; return true })
	var walk func(c *Node)
	i := 1
	walk = func(c *Node) {
		for used[fmt.Sprintf("%s-%d", c.Type, i)] {
			i++
		}
		c.ID = fmt.Sprintf("%s-%d", c.Type, i)
		used[c.ID] = true
		i++
		for _, k := range c.Children {
			walk(k)
		}
	}
	walk(n)
}

func (s *session) groupSelection() {
	sel := s.selectionNodes()
	var nodes []*Node
	for _, e := range sel {
		if n := s.docNode(e); n != nil {
			nodes = append(nodes, n)
		}
	}
	g, err := s.ws.Group(nodes, "Group")
	if err != nil {
		s.status = err.Error()
		return
	}
	s.refresh()
	if e := s.findPath(g.ID); e != nil {
		s.sel = []string{s.pathOf(e)}
	}
}

func (s *session) ungroup() {
	sel := s.selectionNodes()
	var nodes []*Node
	for _, e := range sel {
		if n := s.docNode(e); n != nil {
			nodes = append(nodes, n)
		}
	}
	if err := s.ws.Ungroup(nodes...); err != nil {
		s.status = err.Error()
	}
	s.refresh()
}

func (s *session) reorder(dir int) {
	sel := s.selectionNodes()
	if len(sel) == 0 {
		return
	}
	s.ws.EditSimple("Reorder", func(d *Document) {
		for _, e := range sel {
			n := s.docNode(e)
			if n == nil {
				continue
			}
			i := n.Index()
			p := n.Parent()
			var max int
			if p == nil {
				max = len(d.Children)
			} else {
				max = len(p.Children)
			}
			to := i + dir
			if dir > 0 {
				to = i + 1
			}
			if to < 0 {
				to = 0
			}
			if to > max {
				to = max
			}
			n.Remove()
			d.Insert(p, to, n)
		}
	})
}

// ---------- component actions ----------

func (s *session) createComponent() {
	sel := s.selectionNodes()
	var nodes []*Node
	for _, e := range sel {
		if n := s.docNode(e); n != nil {
			nodes = append(nodes, n)
		}
	}
	if len(nodes) == 0 {
		s.status = "Select layers to make a component"
		return
	}
	var target *Node
	if len(nodes) == 1 {
		target = nodes[0]
		s.ws.EditSimple("Create component", func(d *Document) {
			target.Set("reusable", true)
		})
		return
	}
	g, err := s.ws.Group(nodes, "Create component")
	if err != nil {
		s.status = err.Error()
		return
	}
	s.ws.EditSimple("Create component", func(d *Document) {
		g.Set("reusable", true)
	})
	s.refresh()
	if e := s.findPath(g.ID); e != nil {
		s.sel = []string{s.pathOf(e)}
	}
}

// insertInstance places a ref to a component.
func (s *session) insertInstance(comp *Node, at P) {
	s.insertInstanceID(comp.ID, at)
}

// insertInstanceID places a ref by id, including library aliases
// ("alias:id") — LIB-01.
func (s *session) insertInstanceID(id string, at P) {
	parent := s.drawParent()
	n, err := s.ws.Instantiate(id, parent, at.X, at.Y)
	if err != nil {
		s.status = err.Error()
		return
	}
	s.refresh()
	if e := s.findPath(n.ID); e != nil {
		s.sel = []string{s.pathOf(e)}
	}
}

// detachInstance expands a ref into an editable subtree copy.
func (s *session) detachInstance() {
	sel := s.selectionNodes()
	var done []string
	for _, e := range sel {
		n := s.docNode(e)
		if n == nil || n.Type != "ref" {
			continue
		}
		if err := s.ws.Detach(n); err != nil {
			s.status = err.Error()
			continue
		}
		done = append(done, n.ID)
	}
	s.refresh()
	s.sel = done
}

// goToComponent selects the selected instance's origin on the canvas
// (COMP-04).
func (s *session) goToComponent() {
	for _, e := range s.selectionNodes() {
		ref, _ := s.refOwner(e)
		if ref == nil {
			continue
		}
		origin := s.doc.Reusable(ref.RefID())
		if origin == nil {
			s.status = "Component lives in a library: " + ref.RefID()
			return
		}
		s.refresh()
		var target *expanded
		var visit func(list []*expanded)
		visit = func(list []*expanded) {
			for _, x := range list {
				if x.source == origin {
					target = x
					return
				}
				visit(x.kids)
			}
		}
		visit(s.roots)
		if target != nil {
			s.sel = []string{s.pathOf(target)}
		} else {
			s.status = "Component has no canvas origin to focus"
		}
		return
	}
}

// slotTarget reports whether e is an empty container inside an
// instance — a slot — and returns the owning ref + descendant path.
// Eligible empty origin frames become drop targets (COMP-06).
func (s *session) slotTarget(e *expanded) (*Node, string, bool) {
	if e == nil || len(e.kids) > 0 {
		return nil, "", false
	}
	if e.node.Type != "frame" && e.node.Type != "group" {
		return nil, "", false
	}
	ref, path := s.refOwner(e)
	if ref == nil || path == "" {
		return nil, "", false
	}
	return ref, path, true
}

// insertIntoSlot puts a component instance into the selected slot via a
// children-list replacement on the owning ref (COMP-06).
func (s *session) insertIntoSlot(comp *Node) {
	for _, e := range s.selectionNodes() {
		ref, path, ok := s.slotTarget(e)
		if !ok {
			continue
		}
		s.ws.EditSimple("Insert into slot", func(d *Document) {
			s.setDescendant(ref, path, "children", []any{map[string]any{
				"type": "ref", "ref": comp.ID,
				"id":   d.newID("ref"),
				"x":    0.0, "y": 0.0,
				"width": "fill", "height": "fill",
			}})
		})
		s.refresh()
	}
}

// pasteIntoSlot writes clipboard nodes into the selected slot as a
// children-list replacement.
func (s *session) pasteIntoSlot(raw string) {
	var p clipPayload
	if json.Unmarshal([]byte(raw), &p) != nil || p.Type != clipType || len(p.Nodes) == 0 {
		s.status = "Nothing to paste"
		return
	}
	sel := s.selectionNodes()
	if len(sel) != 1 {
		return
	}
	ref, path, ok := s.slotTarget(sel[0])
	if !ok {
		return
	}
	err := s.ws.Edit("Paste into slot", func(d *Document) error {
		var kids []any
		for _, rawN := range p.Nodes {
			n, err := nodeFromRaw(rawN)
			if err != nil {
				return err
			}
			reID(d, n)
			raw, _ := json.Marshal(n)
			var m map[string]any
			json.Unmarshal(raw, &m)
			kids = append(kids, m)
		}
		s.setDescendant(ref, path, "children", kids)
		return nil
	})
	if err != nil {
		s.status = err.Error()
	}
	s.refresh()
}

// ---------- viewport ----------

func (s *session) zoomAt(pt P, factor float64) {
	z := math.Max(0.05, math.Min(64, s.zoom*factor))
	s.panX = pt.X - (pt.X-s.panX)*z/s.zoom
	s.panY = pt.Y - (pt.Y-s.panY)*z/s.zoom
	s.zoom = z
}

func (s *session) zoomFit(viewW, viewH float64) {
	var u Rect
	first := true
	for _, e := range s.roots {
		if b, ok := s.boxes[e]; ok {
			if first {
				u, first = b, false
			} else {
				u = union(u, b)
			}
		}
	}
	if first {
		return
	}
	s.fitRect(u, viewW, viewH)
}

// zoomFitAll fits the whole document (⇧1).
func (s *session) zoomFitAll() { s.zoomFit(s.viewW, s.viewH) }

// zoomFitSel fits the current selection (⇧2).
func (s *session) zoomFitSel() {
	u, ok := s.selBox()
	if !ok {
		s.zoomFitAll()
		return
	}
	s.fitRect(u, s.viewW, s.viewH)
}

func (s *session) fitRect(u Rect, viewW, viewH float64) {
	pad := float64(60)
	if viewW <= 0 || viewH <= 0 {
		viewW, viewH = 800, 600
	}
	z := min((viewW-pad*2)/u.W, (viewH-pad*2)/u.H)
	z = math.Max(0.05, math.Min(64, z))
	s.zoom = z
	s.panX = pad + (viewW-pad*2-u.W*z)/2 - u.X*z
	s.panY = pad + (viewH-pad*2-u.H*z)/2 - u.Y*z
}

func (s *session) sortSel() {
	order := map[string]int{}
	var all []string
	var walk func(list []*expanded)
	walk = func(list []*expanded) {
		for _, e := range list {
			p := s.pathOf(e)
			all = append(all, p)
			walk(e.kids)
		}
	}
	walk(s.roots)
	for i, p := range all {
		order[p] = i
	}
	sort.Slice(s.sel, func(i, j int) bool { return order[s.sel[i]] < order[s.sel[j]] })
}
