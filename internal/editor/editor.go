package editor

// editor.go: the canvas, which adds a window's viewport, tools,
// drag/move/resize gestures, snapping and keyboard shortcuts to a
// session.Session. All mutations flow through Workspace transactions
// (undo/redo).

import (
	"blueline/internal/ble"
	"blueline/internal/session"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

var toolOrder = []struct {
	kind  session.Tool
	label string
	key   ui.Key
}{
	{session.ToolSelect, "Select", ui.KeyV},
	{session.ToolHand, "Pan", ui.KeyH},
	{session.ToolScale, "Scale", ui.KeyK},
	{session.ToolFrame, "Frame", ui.KeyF},
	{session.ToolRect, "Rectangle", ui.KeyR},
	{session.ToolEllipse, "Ellipse", ui.KeyO},
	{session.ToolText, "Text", ui.KeyT},
	{session.ToolNote, "Note", ui.KeyN},
	{session.ToolLine, "Line", ui.KeyL},
	{session.ToolPen, "Pen", ui.KeyP},
	{session.ToolPolygon, "Polygon", ui.KeyY},
	{session.ToolIcon, "Icon", ui.KeyI},
	{session.ToolComment, "Comment", ui.KeyC},
}

// canvas is a design's editing window: its session plus the viewport,
// pointer, modes and panels that only a window has.
type canvas struct {
	*session.Session
	viewport

	snapOn      bool
	shape       session.Tool // the shape tool the tool strip last showed
	fillFocus   fillFocus    // the fill the inspector edits
	effectFocus effectFocus  // the effect the inspector edits

	drag *gesture

	hoverPt  P    // last pointer position, screen space
	altHeld  bool // Alt was down at the last pointer or key event
	deepHeld bool // ⌘ was down at the last pointer or key event
	// hover is what a click at the pointer would select, layerHover the row
	// under the pointer in the Layers panel; expanded paths, "" none.
	hover      string
	hoverGen   uint64 // layoutGen hover was last checked against
	spacingSig int    // which spacing handles are revealed and hot; see spacingSignature
	layerHover string
	cursor     ui.Cursor
	pointerOff bool // the pointer is not over the canvas
	// reveal is a layer selected on the canvas that the Layers panel has yet
	// to scroll to.
	reveal string

	spaceDown     bool            // Space held: canvas pans whatever the tool
	zoomDown      bool            // Z held: click or drag zooms whatever the tool
	collapsed     map[string]bool // collapsed layer rows
	renaming      string          // expanded path being renamed, "" none
	renameBuf     string          // rename field text
	showLayers    bool
	showInspector bool

	// The canvas modes. Their state is independent: more than one can hold
	// state at once (see modes.go).
	pen      penMode
	pathEdit pathEditMode
	textEdit textEditMode
	crop     cropMode
	present  presentMode
	compare  compareMode
	// savedVersion is the state comparisons reach after the undo history: the
	// newest kept version that differs from the design as it opened.
	savedVersion *savedVersion

	// open live-browser windows keyed by node ID
	browserWins map[string]*mygo.Window

	runOnMain func(func())

	scene sceneCache
	// hitThemes memoises themes for hit testing until the layout changes.
	hitThemes      *ble.ThemeCache
	hitThemesGen   uint64
	layersCollapse bool // default collapse of deep layers has been applied

	comments commentState
	// systemSavedPath and systemSavedBytes are the design system file last seen
	// saved and its content; see refreshSavedSystem.
	systemSavedPath  string
	systemSavedBytes []byte
}

// viewport maps between document and screen space.
type viewport struct {
	zoom  float64
	panX  float64
	panY  float64
	viewW float64
	viewH float64
	// fitPending asks for the first drawn frame to fit the content, since the
	// canvas size is unknown until then.
	fitPending bool
}

type gestureKind int

const (
	gestPan gestureKind = iota + 1
	gestZoom
	gestPress // a press that becomes gestMove or gestReorder once it drags
	gestMove
	gestReorder
	gestResize
	gestRotate
	gestScale
	gestFill
	gestSpacing
	gestMarquee
	gestDraw
	gestPenPoint
	gestPointMove
	gestHandleMove
)

type gesture struct {
	kind   gestureKind
	mode   mode // the mode that started the gesture and continues it, nil for none
	start  P    // document-space press point
	last   P
	screen P // last screen point (pan)
	// pressScreen is where a pan began; secondary marks one made with the
	// right button, which is a click, not a pan, while it has not moved.
	pressScreen P
	secondary   bool
	handle      int
	moved       bool
	additive    bool
	deep        bool   // ⌘ held at gesture start: deep select
	drill       string // press on a selection's content: selected on release if no drag follows
	pinned      bool   // the status message explains the gesture and outlives it
	basePos     map[string]P
	baseBox     map[string]ble.Rect
	drawR       ble.Rect
	guides      []guide
	spacing     []spacingMark // equal-gap indicators shown while moving
	// reorder gesture: the path of the dragged auto-layout child, the index
	// MoveNode takes, and the insertion line (document space, zero thickness
	// along the parent's main axis)
	flowPath string
	flowTo   int
	flowLine ble.Rect
	flowVert bool
	// resize of a lone rotated node: its transform and its ancestors'
	oriented *orientedResize
	// rotate gesture state
	rotCenter P
	rotStart  map[string]float64 // per-node base rotation
	rotPos    map[string]P       // per-node base x/y
	// scale gesture state: the nodes as they were when the drag began
	scaleIDs  []string
	scaleBase []*ble.Node
	scaleBox  ble.Rect // selection bounds when the drag began
	// fill gesture: a gradient handle or the cropped image being dragged
	fill *fillDrag
	// spacing gesture: a padding or gap handle being dragged
	space *spaceDrag
}

type guide struct {
	vertical bool
	at       float64
	from, to float64
}

type P struct{ X, Y float64 }

func newCanvas(doc *ble.Document) *canvas { return canvasOn(session.New(doc)) }

func canvasOn(s *session.Session) *canvas {
	return &canvas{
		Session:  s,
		viewport: viewport{zoom: 1, panX: 80, panY: 80, fitPending: true},
		snapOn:   true, collapsed: map[string]bool{},
		showLayers: true, showInspector: true, present: presentMode{idx: -1},
		runOnMain: func(f func()) { f() },
	}
}

func (v *viewport) toDoc(p P) P { return P{(p.X - v.panX) / v.zoom, (p.Y - v.panY) / v.zoom} }

func (v *viewport) toScreen(p P) P { return P{p.X*v.zoom + v.panX, p.Y*v.zoom + v.panY} }

func (v *viewport) scrRect(r ble.Rect) ui.Rect {
	return ui.Rect{
		X: float32(r.X*v.zoom + v.panX), Y: float32(r.Y*v.zoom + v.panY),
		W: float32(r.W * v.zoom), H: float32(r.H * v.zoom),
	}
}

func (v *viewport) zoomAt(pt P, factor float64) {
	z := math.Max(0.05, math.Min(64, v.zoom*factor))
	v.panX = pt.X - (pt.X-v.panX)*z/v.zoom
	v.panY = pt.Y - (pt.Y-v.panY)*z/v.zoom
	v.zoom = z
}

func (v *viewport) zoomCentre(factor float64) { v.zoomAt(P{v.viewW / 2, v.viewH / 2}, factor) }

// fitRect zooms and pans to centre u in a view of the given size, or in
// 800x600 when the size is not yet known.
func (v *viewport) fitRect(u ble.Rect, viewW, viewH float64) {
	pad := float64(60)
	if viewW <= 0 || viewH <= 0 {
		viewW, viewH = 800, 600
	}
	z := min((viewW-pad*2)/u.W, (viewH-pad*2)/u.H)
	z = math.Max(0.05, math.Min(64, z))
	v.zoom = z
	v.panX = pad + (viewW-pad*2-u.W*z)/2 - u.X*z
	v.panY = pad + (viewH-pad*2-u.H*z)/2 - u.Y*z
}

func evPt(ev ui.InputEvent) P { return P{float64(ev.X), float64(ev.Y)} }

// layout is the session's layout, with the hover dropped if its layer is gone
// and the Layers panel folded when a design first has layers.
func (cv *canvas) layout() *ble.LaidOut {
	laid := cv.Layout()
	if cv.hoverGen != cv.LayoutGen() {
		cv.hoverGen = cv.LayoutGen()
		if laid.ByPath(cv.hover) == nil {
			cv.hover = ""
		}
		cv.collapseDeepLayers(laid)
	}
	return laid
}

// collapseDeepLayers starts a document with its containers below the first
// two levels folded, once, so the Layers panel opens on the screens and not
// on thousands of rows.
func (cv *canvas) collapseDeepLayers(laid *ble.LaidOut) {
	roots := laid.Roots
	if cv.layersCollapse || len(roots) == 0 {
		return
	}
	cv.layersCollapse = true
	var walk func(list []*ble.Expanded, depth int)
	walk = func(list []*ble.Expanded, depth int) {
		for _, e := range list {
			if len(e.Children) == 0 {
				continue
			}
			if depth >= 2 {
				cv.collapsed[e.Path()] = true
			}
			walk(e.Children, depth+1)
		}
	}
	walk(roots, 0)
}

// selectable maps the deepest node under the pointer to what a click selects:
// the outermost screen or component instance that the selection is not already
// inside, else the node itself. So the first click takes a whole screen and
// later clicks reach what is inside it. Inside an entered container a hit
// selects directly, and hits outside it are nil.
func (s *canvas) selectable(e *ble.Expanded) *ble.Expanded {
	if s.Enter != "" {
		for cur := e; cur != nil; cur = cur.Parent {
			if cur.Path() == s.Enter {
				return e
			}
		}
		return nil
	}
	var chain []*ble.Expanded
	for cur := e; cur != nil; cur = cur.Parent {
		chain = append(chain, cur)
	}
	slices.Reverse(chain)
	top := 0
	for i, cur := range chain {
		if isScreen(cur) {
			top = i
			break
		}
	}
	for i, cur := range chain[top:] {
		if (i == 0 || isInstanceRoot(cur)) && !s.selectionWithin(cur) {
			return cur
		}
	}
	return e
}

// isScreen reports whether e is a designed surface: a frame of a fixed size.
// Frames that hug their contents, as the boards and rows that lay screens out
// on the canvas, are arrangement and a click passes through them.
func isScreen(e *ble.Expanded) bool {
	if e.Node.Type != "frame" || len(e.Children) == 0 {
		return false
	}
	_, hasW := e.Node.Num("width")
	_, hasH := e.Node.Num("height")
	return hasW && hasH
}

// screensIn replaces the arrangement frames of list with the screens they hold.
func screensIn(list []*ble.Expanded) []*ble.Expanded {
	var out []*ble.Expanded
	for _, e := range list {
		if !isScreen(e) && holdsScreen(e) {
			out = append(out, screensIn(e.Children)...)
		} else {
			out = append(out, e)
		}
	}
	return out
}

func holdsScreen(e *ble.Expanded) bool {
	return slices.ContainsFunc(e.Children, func(k *ble.Expanded) bool { return isScreen(k) || holdsScreen(k) })
}

func isInstanceRoot(e *ble.Expanded) bool {
	return e.Ref != nil && e.Node.ID == e.Ref.ID
}

func (s *canvas) selectionWithin(e *ble.Expanded) bool {
	path := e.Path()
	for _, id := range s.Sel {
		if id == path || strings.HasPrefix(id, path+"/") {
			return true
		}
	}
	return false
}

func (s *canvas) insideSelection(e *ble.Expanded) bool {
	for cur := e.Parent; cur != nil; cur = cur.Parent {
		if slices.Contains(s.Sel, cur.Path()) {
			return true
		}
	}
	return false
}

// hit returns the expanded node a click selects at a document point:
// normally the outermost level, the deepest with ⌘.
func (cv *canvas) hit(p P) *ble.Expanded {
	best := cv.hitRaw(p)
	if best == nil {
		return nil
	}
	return cv.selectable(best)
}

// hitRaw returns the deepest expanded node at a document point. A rotated
// or flipped node is hit where it is drawn: the point is carried into each
// node's layout frame through the inverse of its ancestors' transforms and
// its own, so the empty corners of a rotated node's bounds fall through.
func (cv *canvas) hitRaw(p P) *ble.Expanded {
	var best *ble.Expanded
	var visit func(e *ble.Expanded, q P)
	visit = func(e *ble.Expanded, q P) {
		b, ok := cv.layout().Boxes[e]
		if !ok {
			return
		}
		if cv.hitThemes == nil || cv.hitThemesGen != cv.LayoutGen() {
			cv.hitThemes, cv.hitThemesGen = cv.Doc.NewThemeCache(), cv.LayoutGen()
		}
		t := cv.hitThemes.At(e)
		if enabled, ok := cv.Doc.EvalBool(e.Node, "enabled", t); ok && !enabled {
			return
		}
		q = P(cv.Doc.NodeTransform(e, b, t).Invert(ble.Point(q)))
		if !(q.X >= b.X && q.X <= b.X+b.W && q.Y >= b.Y && q.Y <= b.Y+b.H) {
			return
		}
		if cv.Enter != "" {
			inside := false
			for cur := e; cur != nil; cur = cur.Parent {
				if cur.Path() == cv.Enter {
					inside = true
					break
				}
			}
			if !inside {
				return
			}
		}
		for i := len(e.Children) - 1; i >= 0; i-- {
			visit(e.Children[i], q)
		}
		if best == nil {
			best = e
		}
	}
	for i := len(cv.layout().Roots) - 1; i >= 0; i-- {
		visit(cv.layout().Roots[i], p)
	}
	return best
}

// setProp writes a property on the document node backing e, going
// through the ref's descendants map when e is inside an instance.
func (s *canvas) setProp(e *ble.Expanded, key string, v any) {
	if ref, path := s.RefOwner(e); ref != nil {
		if path == "" {
			ref.Set(key, v)
		} else {
			s.setDescendant(ref, path, key, v)
		}
		return
	}
	e.Node.Set(key, v)
}

// editProps runs fn, which writes only what setProp writes for e, as one undo
// step.
func (cv *canvas) editProps(label string, e *ble.Expanded, fn func()) error {
	return cv.WS.EditSimple(label, func(*ble.Document) { fn() })
}

func (s *canvas) setDescendant(ref *ble.Node, path, key string, v any) {
	desc, _ := ref.Get("descendants")
	m, _ := ble.CloneValue(desc).(map[string]any)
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

func (cv *canvas) press(pt P, ev ui.InputEvent) {
	dp := cv.toDoc(pt)
	if cv.spaceDown {
		cv.drag = &gesture{kind: gestPan, screen: pt}
		return
	}
	if cv.zoomDown {
		cv.drag = &gesture{kind: gestZoom, start: dp, last: dp}
		return
	}
	for _, m := range cv.pressModes() {
		if m.press(cv, dp, ev) {
			return
		}
	}
	if cv.pressComments(pt) {
		return
	}
	switch cv.Tool {
	case session.ToolHand:
		cv.drag = &gesture{kind: gestPan, screen: pt}
		return
	case session.ToolSelect, session.ToolScale:
		if cv.beginFillDrag(pt) {
			return
		}
		h := cv.handleAt(pt)
		if h >= 8 && cv.Tool == session.ToolSelect {
			cv.beginRotate(pt)
			return
		}
		if h >= 0 && h < 8 && cv.Tool == session.ToolScale {
			cv.beginScale(h)
			return
		}
		if h >= 0 && cv.Tool == session.ToolSelect {
			g := &gesture{kind: gestResize, handle: h, start: dp, baseBox: map[string]ble.Rect{}, basePos: map[string]P{}}
			for _, e := range cv.SelectionNodes() {
				if b, ok := cv.layout().Boxes[e]; ok {
					g.baseBox[e.Path()] = b
				}
			}
			if e, c, ok := cv.orientedSelection(); ok {
				g.oriented = &orientedResize{id: e.Path(), ancestors: c[:len(c)-1], own: c[len(c)-1]}
			}
			cv.WS.BeginGesture()
			cv.drag = g
			return
		}
		if cv.Tool == session.ToolSelect && cv.beginSpacingDrag(pt) {
			return
		}
		e := cv.hit(dp)
		if ev.Mods&ui.Cmd != 0 {
			// ⌘+click selects the deepest node directly (deep select).
			e = cv.hitRaw(dp)
		}
		if e != nil {
			if ev.Clicks >= 2 {
				switch e.Node.Type {
				case "text", "note":
					cv.startTextEdit(e)
				case "path":
					cv.enterPathEdit(e)
				default:
					cv.enterNode(e)
				}
				return
			}
			// A press on the content of a selected container may still drag
			// the container; the content is selected on release instead.
			drill := ""
			// A press on a member of a multi-selection drags the whole group;
			// it narrows to that member on release.
			plain := ev.Mods&(ui.Shift|ui.Alt|ui.Cmd) == 0
			if plain && (cv.insideSelection(e) || len(cv.Sel) > 1 && slices.Contains(cv.Sel, e.Path())) {
				drill = e.Path()
			} else {
				cv.clickSelect(e, ev.Mods&ui.Shift != 0)
			}
			if ev.Mods&ui.Alt != 0 {
				// ⌥+drag drags off a duplicate.
				cv.duplicate()
			}
			g := &gesture{
				kind: gestPress, start: dp, additive: ev.Mods&ui.Shift != 0, drill: drill,
				basePos: map[string]P{}, baseBox: map[string]ble.Rect{},
			}
			for _, e2 := range cv.SelectionNodes() {
				b, ok := cv.layout().Boxes[e2]
				if !ok {
					continue
				}
				id := e2.Path()
				g.baseBox[id] = b
				g.basePos[id] = P{b.X, b.Y}
			}
			cv.drag = g
			return
		}
		// A press outside the entered container leaves it.
		cv.Enter = ""
		cv.drag = &gesture{
			kind: gestMarquee, start: dp, last: dp,
			additive: ev.Mods&ui.Shift != 0, deep: ev.Mods&ui.Cmd != 0,
		}
		if !cv.drag.additive {
			cv.Sel = nil
		}
		return
	default:
		cv.drag = &gesture{kind: gestDraw, start: dp, last: dp}
	}
}

func (cv *canvas) clickSelect(e *ble.Expanded, additive bool) {
	id := e.Path()
	cv.reveal = id
	if additive {
		for i, x := range cv.Sel {
			if x == id {
				cv.Sel = append(cv.Sel[:i], cv.Sel[i+1:]...)
				return
			}
		}
		cv.Sel = append(cv.Sel, id)
		return
	}
	if len(cv.Sel) != 1 || cv.Sel[0] != id {
		cv.Sel = []string{id}
	}
}

func (s *canvas) enterNode(e *ble.Expanded) {
	if len(e.Children) == 0 {
		s.Sel = []string{e.Path()}
		return
	}
	s.Enter = e.Path()
	s.Sel = []string{s.Enter}
	s.Status = "Entered " + e.Node.Label() + " — Esc to exit"
}

func (s *canvas) exitEnter() {
	if s.Enter == "" {
		return
	}
	s.Sel = []string{s.Enter}
	s.Enter = ""
}

// orientedSelection is the lone selected node, when the select tool shows
// it with handles that follow its drawn shape because rotation or flips
// (its own or an ancestor's) move it away from its layout box.
func (s *canvas) orientedSelection() (*ble.Expanded, xchain, bool) {
	nodes := s.SelectionNodes()
	if s.Tool != session.ToolSelect || len(nodes) != 1 {
		return nil, nil, false
	}
	c := s.xchainOf(nodes[0])
	return nodes[0], c, !c.identity()
}

// handlePoints are the eight handle positions in screen space, clockwise
// from the top-left corner: on the drawn shape of a lone rotated node,
// otherwise on the union box. Drawing and hit testing both read them.
func (cv *canvas) handlePoints() ([8]P, bool) {
	if e, c, ok := cv.orientedSelection(); ok {
		h := quadHandles(c.quad(cv.layout().Boxes[e]))
		for i := range h {
			h[i] = cv.toScreen(h[i])
		}
		return h, true
	}
	b, ok := cv.SelBox()
	if !ok {
		return [8]P{}, false
	}
	var h [8]P
	for i := range h {
		h[i] = cv.toScreen(boxHandle(b, i))
	}
	return h, true
}

func (cv *canvas) handleAt(pt P) int {
	handles, ok := cv.handlePoints()
	if !ok {
		return -1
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

func (cv *canvas) dragMove(pt P, ev ui.InputEvent) {
	g := cv.drag
	if g == nil {
		return
	}
	dp := cv.toDoc(pt)
	g.guides = nil
	g.spacing = nil
	if g.mode != nil {
		g.mode.drag(cv, g, dp, ev)
		return
	}
	switch g.kind {
	case gestPan:
		if dragDistance(pt, g.pressScreen) > secondaryClickTolerance {
			g.moved = true
		}
		cv.panX += pt.X - g.screen.X
		cv.panY += pt.Y - g.screen.Y
		g.screen = pt
	case gestPress:
		dx, dy := dp.X-g.start.X, dp.Y-g.start.Y
		if !g.moved && math.Hypot(dx*cv.zoom, dy*cv.zoom) > 3 {
			g.drill = "" // a drag, not a click
			if cv.startReorder(g) {
				g.moved = true
				cv.updateReorder(g, dp)
				break
			}
			if cv.dropFlowChildren(g) {
				g.moved, g.pinned = true, true
				break
			}
			g.moved = true
			g.kind = gestMove
			cv.WS.BeginGesture()
		}
		if g.moved && !g.pinned {
			cv.applyMove(g, dx, dy, ev.Mods&ui.Shift != 0)
		}
	case gestMove:
		dx, dy := dp.X-g.start.X, dp.Y-g.start.Y
		cv.applyMove(g, dx, dy, ev.Mods&ui.Shift != 0)
	case gestReorder:
		cv.updateReorder(g, dp)
	case gestResize:
		g.moved = true
		cv.applyResize(g, dp, ev.Mods&ui.Shift != 0)
	case gestRotate:
		g.moved = true
		cv.applyRotate(g, dp, ev.Mods&ui.Shift != 0)
	case gestScale:
		g.moved = true
		cv.applyScale(g, dp, ev.Mods&ui.Alt != 0)
	case gestFill:
		g.moved = true
		cv.applyFillDrag(g.fill, pt)
	case gestSpacing:
		g.moved = true
		cv.applySpacingDrag(g, dp, ev.Mods)
	case gestMarquee:
		g.last = dp
		cv.applyMarquee(g)
	case gestZoom:
		g.last = dp
	case gestDraw:
		g.last = dp
		g.drawR = ble.Rect{
			X: min(g.start.X, g.last.X), Y: min(g.start.Y, g.last.Y),
			W: math.Abs(g.last.X - g.start.X),
			H: math.Abs(g.last.Y - g.start.Y),
		}
	}
}

func (cv *canvas) applyMove(g *gesture, dx, dy float64, axisLock bool) {
	if axisLock {
		if math.Abs(dx) > math.Abs(dy) {
			dy = 0
		} else {
			dx = 0
		}
	}
	if cv.snapOn && len(g.baseBox) == 1 {
		dx, dy = cv.snapDelta(g, dx, dy)
	}
	moved := make(map[*ble.Expanded]P, len(g.basePos))
	for id, base := range g.basePos {
		if e := cv.FindPath(id); e != nil {
			moved[e] = base
		}
	}
	// Only the moved layers are serialized and validated again, so a move
	// stays cheap on a large design.
	_ = cv.WS.Edit("Move", func(*ble.Document) error {
		for e, base := range moved {
			x, y := base.X+dx, base.Y+dy
			if !appPrefs.SnapPixel {
				x, y = roundHalf(x), roundHalf(y)
			}
			cv.placeAt(e, x, y)
		}
		return nil
	})
}

// inFlow reports whether e is placed by its parent's auto layout, where x and
// y have no effect.
func (s *canvas) inFlow(e *ble.Expanded) bool {
	if e.Parent == nil || e.Parent.Node.Type != "frame" {
		return false
	}
	lay, _ := s.Doc.EvalStr(e.Parent.Node, "layout", s.Doc.ThemeAt(e.Parent))
	if lay == "none" {
		return false
	}
	pos, _ := s.Doc.EvalStr(e.Node, "layoutPosition", s.Doc.ThemeAt(e))
	return pos != "absolute"
}

func (s *canvas) startReorder(g *gesture) bool {
	sel := s.SelectionNodes()
	if len(sel) != 1 || !s.inFlow(sel[0]) || s.DocNode(sel[0]) == nil {
		return false
	}
	g.kind, g.flowPath = gestReorder, sel[0].Path()
	return true
}

// updateReorder finds where the dragged layer would land among its in-flow
// siblings by comparing the pointer with their midpoints along the parent's
// main axis, and places the insertion line in that gap.
func (s *canvas) updateReorder(g *gesture, dp P) {
	e := s.FindPath(g.flowPath)
	if e == nil {
		return
	}
	parent := e.Parent
	lay, _ := s.Doc.EvalStr(parent.Node, "layout", s.Doc.ThemeAt(parent))
	g.flowVert = lay == "vertical"
	axis := func(r ble.Rect) (lo, hi float64) {
		if g.flowVert {
			return r.Y, r.Y + r.H
		}
		return r.X, r.X + r.W
	}
	ptr := dp.X
	if g.flowVert {
		ptr = dp.Y
	}
	own := s.DocNode(e).Index()
	gap, _ := axis(s.layout().Boxes[e])
	// Land after the previous in-flow sibling, so hidden and absolute layers
	// between neighbours do not make an unchanged position look like a move.
	slot, prevEnd, found, placed := own, 0.0, false, false
	for _, sib := range parent.Children {
		b, ok := s.layout().Boxes[sib]
		if sib == e || !ok || !s.inFlow(sib) {
			continue
		}
		if on, ok := s.Doc.EvalBool(sib.Node, "enabled", s.Doc.ThemeAt(sib)); ok && !on {
			continue
		}
		lo, hi := axis(b)
		idx := s.DocNode(sib).Index()
		if !placed && ptr < (lo+hi)/2 {
			placed, gap = true, lo
			if found {
				gap = (prevEnd + lo) / 2
			} else {
				slot = idx
			}
		}
		if !placed {
			slot, gap = idx+1, hi
		}
		prevEnd, found = hi, true
	}
	if slot > own {
		slot-- // MoveNode counts after the layer has left its place
	}
	g.flowTo = slot
	pb := s.layout().Boxes[parent]
	g.flowLine = ble.Rect{X: pb.X, Y: gap, W: pb.W}
	if !g.flowVert {
		g.flowLine = ble.Rect{X: gap, Y: pb.Y, H: pb.H}
	}
}

func (s *canvas) finishReorder(g *gesture) {
	e := s.FindPath(g.flowPath)
	if e == nil {
		return
	}
	n := s.DocNode(e)
	if g.flowTo == n.Index() {
		return
	}
	if err := s.WS.MoveNode(n, n.Parent(), g.flowTo, "Reorder"); err != nil {
		s.Status = err.Error()
	}
}

// dropFlowChildren takes layers that auto layout places out of a starting
// move, and reports whether none are left to move.
func (s *canvas) dropFlowChildren(g *gesture) bool {
	for id := range g.basePos {
		if e := s.FindPath(id); e != nil && s.inFlow(e) {
			delete(g.basePos, id)
			delete(g.baseBox, id)
			s.Status = "Auto layout places this layer. Turn on Absolute position to move it freely."
		}
	}
	return len(g.basePos) == 0
}

// placeAt moves e to a document-space point, for callers inside an edit.
func (s *canvas) placeAt(e *ble.Expanded, x, y float64) {
	if appPrefs.SnapPixel {
		x, y = math.Round(x), math.Round(y)
	}
	s.setPosition(e, x, y)
}

// setPosition writes a document-space point as e's x and y, which the format
// holds relative to the parent.
func (s *canvas) setPosition(e *ble.Expanded, x, y float64) {
	o := s.parentOrigin(e)
	s.setProp(e, "x", x-o.X)
	s.setProp(e, "y", y-o.Y)
}

// parentOrigin is the document-space point e's x and y are relative to.
func (s *canvas) parentOrigin(e *ble.Expanded) P {
	if e.Parent != nil {
		if b, ok := s.layout().Boxes[e.Parent]; ok {
			return P{b.X, b.Y}
		}
	}
	return P{}
}

// drawOrigin is the document-space point new layers' x and y are relative
// to: the entered container's box, or the canvas origin.
func (s *canvas) drawOrigin() P {
	if s.DrawParent() == nil {
		return P{}
	}
	b := s.layout().Boxes[s.FindPath(s.Enter)]
	return P{b.X, b.Y}
}

func (s *canvas) applyResize(g *gesture, dp P, constrain bool) {
	if g.oriented != nil {
		s.applyOrientedResize(g, dp, constrain)
		return
	}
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
	s.WS.EditSimple("Resize", func(d *ble.Document) {
		for id, bb := range g.baseBox {
			e := s.FindPath(id)
			if e == nil {
				continue
			}
			nx := nb.X + (bb.X-b.X)*sx
			ny := nb.Y + (bb.Y-b.Y)*sy
			nw, nh := bb.W*sx, bb.H*sy
			if appPrefs.SnapPixel {
				nx, ny = math.Round(nx), math.Round(ny)
				nw, nh = math.Round(nw), math.Round(nh)
			} else {
				nx, ny = roundHalf(nx), roundHalf(ny)
				nw, nh = roundHalf(nw), roundHalf(nh)
			}
			if !s.inFlow(e) {
				s.setPosition(e, nx, ny)
			}
			s.setProp(e, "width", nw)
			s.setProp(e, "height", nh)
		}
	})
}

func unionAll(m map[string]ble.Rect) (ble.Rect, bool) {
	var u ble.Rect
	first := true
	for _, b := range m {
		if first {
			u, first = b, false
		} else {
			u = u.Union(b)
		}
	}
	return u, !first
}

func resizeRect(b ble.Rect, h int, dx, dy float64) ble.Rect {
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
	return ble.Rect{X: x0, Y: y0, W: max(1, x1-x0), H: max(1, y1-y0)}
}

func (s *canvas) applyMarquee(g *gesture) {
	mr := ble.Rect{
		X: min(g.start.X, g.last.X), Y: min(g.start.Y, g.last.Y),
		W: math.Abs(g.last.X - g.start.X),
		H: math.Abs(g.last.Y - g.start.Y),
	}
	if mr.W < 2 && mr.H < 2 {
		return
	}
	list := screensIn(s.layout().Roots)
	if s.Enter != "" {
		if e := s.FindPath(s.Enter); e != nil {
			list = e.Children
		} else {
			list = nil
		}
	}
	seen := map[string]bool{}
	var sel []string
	if g.additive {
		sel = append(sel, s.Sel...)
		for _, id := range sel {
			seen[id] = true
		}
	}
	if g.deep {
		// ⌘+drag selects the deepest nodes the box covers: collect
		// every intersected node, then drop ancestors of other hits.
		var hits []*ble.Expanded
		var walk func(list []*ble.Expanded)
		walk = func(list []*ble.Expanded) {
			for _, e := range list {
				if s.drawnOverlaps(e, mr) {
					hits = append(hits, e)
				}
				walk(e.Children)
			}
		}
		walk(list)
		paths := map[string]bool{}
		for _, e := range hits {
			paths[e.Path()] = true
		}
		for _, e := range hits {
			p := e.Path()
			ancestor := false
			for cur := e.Parent; cur != nil; cur = cur.Parent {
				if paths[cur.Path()] {
					ancestor = true
					break
				}
			}
			if !ancestor && !seen[p] {
				seen[p] = true
				sel = append(sel, p)
			}
		}
		s.Sel = sel
		return
	}
	for _, c := range list {
		if !s.drawnOverlaps(c, mr) {
			continue
		}
		if id := c.Path(); !seen[id] {
			seen[id] = true
			sel = append(sel, id)
		}
	}
	s.Sel = sel
}

// drawnOverlaps reports whether e as drawn, rotation included, overlaps r.
// Marquee selection takes any node the marquee touches, so a rotated node
// is tested by its rotated outline rather than its layout box.
func (s *canvas) drawnOverlaps(e *ble.Expanded, r ble.Rect) bool {
	q, ok := s.quadOf(e)
	return ok && quadOverlapsRect(q, r)
}

func (cv *canvas) snapDelta(g *gesture, dx, dy float64) (float64, float64) {
	var moving ble.Rect
	for _, b := range g.baseBox {
		moving = b
	}
	moving.X += dx
	moving.Y += dy
	cx := &snapAxis{tol: 6 / cv.zoom}
	cy := &snapAxis{tol: 6 / cv.zoom}
	var all []*ble.Expanded
	var gather func(list []*ble.Expanded)
	gather = func(list []*ble.Expanded) {
		for _, e := range list {
			all = append(all, e)
			gather(e.Children)
		}
	}
	gather(cv.layout().Roots)
	for _, e := range all {
		if _, skip := g.baseBox[e.Path()]; skip {
			continue
		}
		// skip descendants of a moving node
		skip := false
		for cur := e; cur != nil; cur = cur.Parent {
			if _, ok := g.baseBox[cur.Path()]; ok {
				skip = true
			}
		}
		if skip {
			continue
		}
		b, ok := cv.layout().Boxes[e]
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
	sibs := cv.siblingBoxes(g)
	spX := equalSpacingSnap(moving, sibs, true, cx.tol)
	spY := equalSpacingSnap(moving, sibs, false, cx.tol)
	// the closest snap wins; an equal-spacing snap replaces the edge guide
	if spX.OK && (!cx.ok || math.Abs(spX.Delta) < math.Abs(cx.delta)) {
		cx.ok = false
		dx += spX.Delta
		g.spacing = append(g.spacing, spX.Marks...)
	}
	if spY.OK && (!cy.ok || math.Abs(spY.Delta) < math.Abs(cy.delta)) {
		cy.ok = false
		dy += spY.Delta
		g.spacing = append(g.spacing, spY.Marks...)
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

func (s *canvas) siblingBoxes(g *gesture) []ble.Rect {
	var id string
	for id = range g.baseBox {
	}
	e := s.FindPath(id)
	if e == nil {
		return nil
	}
	list := s.layout().Roots
	if e.Parent != nil {
		list = e.Parent.Children
	}
	var out []ble.Rect
	for _, sib := range list {
		if sib == e {
			continue
		}
		if b, ok := s.layout().Boxes[sib]; ok {
			out = append(out, b)
		}
	}
	return out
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

func (cv *canvas) drop(pt P, ev ui.InputEvent) {
	g := cv.drag
	cv.drag = nil
	if g == nil {
		return
	}
	if !g.pinned {
		cv.Status = ""
	}
	if g.mode != nil {
		g.mode.release(cv, g)
		g.guides = nil
		g.spacing = nil
		return
	}
	switch g.kind {
	case gestMove, gestResize, gestRotate, gestScale, gestFill, gestSpacing:
		cv.WS.EndGesture()
	case gestReorder:
		cv.finishReorder(g)
	case gestPress:
		if !g.moved && g.drill != "" {
			cv.Sel = []string{g.drill}
			cv.reveal = g.drill
		}
	case gestDraw:
		cv.finishDraw(g)
	case gestZoom:
		cv.finishZoom(g, pt, ev.Mods&ui.Alt != 0)
	}
	g.guides = nil
	g.spacing = nil
}

// finishZoom zooms in or out at pt for a click, or fits the dragged region
// to the view. A drag under 4 screen px on either axis counts as a click.
func (cv *canvas) finishZoom(g *gesture, pt P, out bool) {
	r := ble.Rect{
		X: min(g.start.X, g.last.X), Y: min(g.start.Y, g.last.Y),
		W: math.Abs(g.last.X - g.start.X), H: math.Abs(g.last.Y - g.start.Y),
	}
	switch {
	case out:
		cv.zoomAt(pt, 0.5)
	case r.W*cv.zoom < 4 || r.H*cv.zoom < 4:
		cv.zoomAt(pt, 2)
	default:
		cv.fitRect(r, cv.viewW, cv.viewH)
	}
}

func (s *canvas) finishDraw(g *gesture) {
	r := g.drawR
	clicked := r.W < 4 && r.H < 4
	if clicked && s.Tool != session.ToolText && s.Tool != session.ToolNote {
		s.Tool = session.ToolSelect
		return
	}
	parent := s.DrawParent()
	o := s.drawOrigin()
	r.X, r.Y = r.X-o.X, r.Y-o.Y
	var created *ble.Node
	err := s.WS.Edit("Draw", func(d *ble.Document) error {
		n := s.newShape(d, r, clicked)
		if n == nil {
			return errors.New("no shape for tool")
		}
		d.AddChild(parent, n)
		created = n
		return nil
	})
	if err != nil {
		s.Status = err.Error()
	}
	s.Tool = session.ToolSelect
	if created != nil {
		_ = s.SelectByID([]string{created.ID})
	}
}

func (s *canvas) newShape(d *ble.Document, r ble.Rect, clicked bool) *ble.Node {
	mk := func(t string, props map[string]any) *ble.Node {
		n := ble.NewNode(d.NewID(t), t, props)
		return n
	}
	x, y := r.X, r.Y
	w, h := r.W, r.H
	switch s.Tool {
	case session.ToolFrame:
		if clicked {
			w, h = 100, 100
		}
		return mk("frame", map[string]any{"x": x, "y": y, "width": w, "height": h, "fill": "#FFFFFF", "clip": true})
	case session.ToolRect:
		if clicked {
			w, h = 100, 100
		}
		return mk("rectangle", map[string]any{"x": x, "y": y, "width": w, "height": h, "fill": "#D9D9D9"})
	case session.ToolEllipse:
		if clicked {
			w, h = 100, 100
		}
		return mk("ellipse", map[string]any{"x": x, "y": y, "width": w, "height": h, "fill": "#D9D9D9"})
	case session.ToolText:
		return mk("text", map[string]any{"x": x, "y": y, "width": "fit_content", "height": "fit_content", "content": "Text", "fontSize": 16.0, "fill": "#202430"})
	case session.ToolNote:
		return mk("note", map[string]any{"x": x, "y": y, "width": 160.0, "height": 120.0, "content": "Note"})
	case session.ToolLine:
		n := mk("path", map[string]any{
			"x": x, "y": y, "width": w, "height": h,
			"geometry":    fmt.Sprintf("M0 0 L%g %g", r.W, r.H),
			"stroke":      "#202430",
			"strokeWidth": 2.0,
		})
		return n
	case session.ToolPolygon:
		if clicked {
			w, h = 100, 100
		}
		return mk("polygon", map[string]any{"x": x, "y": y, "width": w, "height": h, "fill": "#D9D9D9", "polygonCount": 5.0})
	case session.ToolIcon:
		if clicked {
			w, h = 24, 24
		}
		return mk("icon", map[string]any{"x": x, "y": y, "width": w, "height": h, "icon": "star", "fill": "#202430"})
	}
	return nil
}

func (cv *canvas) key(c *ui.Context, ev ui.InputEvent) bool {
	cmd := ev.Mods&ui.Cmd != 0
	shift := ev.Mods&ui.Shift != 0
	// Presentation owns every key.
	if cv.present.active() {
		return cv.present.key(cv, ev)
	}
	if cv.textHotkey(ev) {
		return true
	}
	if found := keyCommand(ev); found != nil {
		found.run(cv, c)
		return true
	}
	for _, m := range cv.keyModes(ev.Key) {
		if m.active() && m.key(cv, ev) {
			return true
		}
	}
	switch ev.Key {
	case ui.KeyEscape:
		if cv.Enter != "" {
			cv.exitEnter()
		} else {
			cv.Sel = nil
		}
		return true
	case ui.KeyEnter:
		if shift {
			return cv.selectParents()
		}
		return cv.selectChildren()
	case ui.KeyDelete, ui.KeyBackspace:
		cv.deleteSelection()
		return true
	case ui.KeyLeft, ui.KeyRight, ui.KeyUp, ui.KeyDown:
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
		if !cv.reorderInFlow(dx, dy) {
			cv.nudge(dx, dy)
		}
		return true
	}
	if !cmd && !shift && ev.Mods&ui.Alt == 0 {
		for _, t := range toolOrder {
			if ev.Key == t.key {
				if cv.pen.active() {
					cv.commitPen()
				}
				cv.Tool = t.kind
				return true
			}
		}
	}
	return false
}

// selectChildren is Enter: edit a lone text or path, else select the children
// of the selected containers.
func (cv *canvas) selectChildren() bool {
	sel := cv.SelectionNodes()
	if len(sel) == 1 {
		switch sel[0].Node.Type {
		case "text", "note":
			cv.startTextEdit(sel[0])
			return true
		case "path":
			cv.enterPathEdit(sel[0])
			return true
		}
	}
	var kids []string
	for _, e := range sel {
		for _, k := range e.Children {
			kids = append(kids, k.Path())
		}
	}
	if len(kids) == 0 {
		return false
	}
	cv.Sel = kids
	cv.reveal = kids[0]
	return true
}

func (cv *canvas) selectParents() bool {
	var parents []string
	for _, e := range cv.SelectionNodes() {
		if e.Parent == nil {
			return false
		}
		if id := e.Parent.Path(); !slices.Contains(parents, id) {
			parents = append(parents, id)
		}
	}
	if len(parents) == 0 {
		return false
	}
	cv.Sel = parents
	cv.reveal = parents[0]
	return true
}

// reorderInFlow turns an arrow key on a lone auto-layout child into a swap
// with its neighbour along the layout's axis, and reports whether it did.
func (s *canvas) reorderInFlow(dx, dy float64) bool {
	sel := s.SelectionNodes()
	if len(sel) != 1 || !s.inFlow(sel[0]) {
		return false
	}
	lay, _ := s.Doc.EvalStr(sel[0].Parent.Node, "layout", s.Doc.ThemeAt(sel[0].Parent))
	d := dx
	if lay == "vertical" {
		d = dy
	}
	switch {
	case d > 0:
		s.reorder(1)
	case d < 0:
		s.reorder(-1)
	}
	return true
}

func (s *canvas) nudge(dx, dy float64) {
	sel := s.SelectionNodes()
	if len(sel) == 0 {
		return
	}
	s.WS.EditSimple("Nudge", func(d *ble.Document) {
		for _, e := range sel {
			b, ok := s.layout().Boxes[e]
			if !ok || s.inFlow(e) {
				continue
			}
			s.placeAt(e, b.X+dx, b.Y+dy)
		}
	})
}

func (s *canvas) deleteSelection() {
	var nodes []*ble.Node
	for _, e := range s.SelectionNodes() {
		if n := s.DocNode(e); n != nil {
			nodes = append(nodes, n)
		} else {
			s.Status = "Instance contents can't be deleted; detach or override"
		}
	}
	if len(nodes) == 0 {
		return
	}
	if err := s.WS.Delete(nodes...); err != nil {
		s.Status = err.Error()
	}
	s.Sel = nil
}

func (s *canvas) duplicate() {
	sel := s.SelectionNodes()
	var docNodes []*ble.Node
	for _, e := range sel {
		if n := s.DocNode(e); n != nil {
			docNodes = append(docNodes, n)
		}
	}
	if len(docNodes) == 0 {
		return
	}
	var created []*ble.Node
	s.WS.EditSimple("Duplicate", func(d *ble.Document) {
		for _, n := range docNodes {
			parent := n.Parent()
			idx := n.Index() + 1
			var cp *ble.Node
			if n.Reusable() {
				// duplicating an origin creates an instance, not a copy
				// of the component.
				cp = ble.NewNode("", "ref", map[string]any{"ref": n.ID})
				if x, ok := n.Num("x"); ok {
					cp.Set("x", x+12)
				}
				if y, ok := n.Num("y"); ok {
					cp.Set("y", y+12)
				}
				cp.ID = d.NewID("ref")
			} else {
				cp = n.Clone()
				cp.ReID(d.IDAllocator())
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
		_ = s.SelectByID(nodeIDs(created))
	}
}

func nodeIDs(nodes []*ble.Node) []string {
	ids := make([]string, len(nodes))
	for i, n := range nodes {
		ids[i] = n.ID
	}
	return ids
}

func (s *canvas) groupSelection() {
	sel := s.SelectionNodes()
	var nodes []*ble.Node
	for _, e := range sel {
		if n := s.DocNode(e); n != nil {
			nodes = append(nodes, n)
		}
	}
	g, err := s.WS.Group(nodes, "Group")
	if err != nil {
		s.Status = err.Error()
		return
	}
	_ = s.SelectByID([]string{g.ID})
}

func (s *canvas) ungroup() {
	sel := s.SelectionNodes()
	var nodes []*ble.Node
	for _, e := range sel {
		if n := s.DocNode(e); n != nil {
			nodes = append(nodes, n)
		}
	}
	if err := s.WS.Ungroup(nodes...); err != nil {
		s.Status = err.Error()
	}
}

// reorder moves each selected layer one step forward (dir 1) or back (dir -1)
// among its siblings. Layers nearest the destination move first and a layer
// stops behind a selected neighbour, so adjacent selected layers move together.
func (s *canvas) reorder(dir int) {
	var nodes []*ble.Node
	selected := map[*ble.Node]bool{}
	for _, e := range s.SelectionNodes() {
		if n := s.DocNode(e); n != nil {
			nodes = append(nodes, n)
			selected[n] = true
		}
	}
	if len(nodes) == 0 {
		return
	}
	slices.SortFunc(nodes, func(a, b *ble.Node) int { return dir * (b.Index() - a.Index()) })
	s.WS.EditSimple("Reorder", func(d *ble.Document) {
		for _, n := range nodes {
			p := n.Parent()
			sibs := d.Children
			if p != nil {
				sibs = p.Children()
			}
			to := n.Index() + dir
			if to < 0 || to >= len(sibs) || selected[sibs[to]] {
				continue
			}
			d.Move(n, p, to)
		}
	})
}

// canCreateComponent reports whether e is a plain layer that can become
// a component: not already reusable and not part of an instance.
func (s *canvas) canCreateComponent(e *ble.Expanded) bool {
	n := s.DocNode(e)
	if n == nil || n.Reusable() {
		return false
	}
	ref, _ := s.RefOwner(e)
	return ref == nil
}

func (s *canvas) createComponent() {
	sel := s.SelectionNodes()
	var nodes []*ble.Node
	for _, e := range sel {
		if n := s.DocNode(e); n != nil {
			nodes = append(nodes, n)
		}
	}
	if len(nodes) == 0 {
		s.Status = "Select layers to make a component"
		return
	}
	var target *ble.Node
	if len(nodes) == 1 {
		target = nodes[0]
		s.WS.EditSimple("Create component", func(d *ble.Document) {
			target.Set("reusable", true)
		})
		return
	}
	s.WS.BeginGesture()
	defer s.WS.EndGesture()
	g, err := s.WS.Group(nodes, "Create component")
	if err != nil {
		s.Status = err.Error()
		return
	}
	s.WS.EditSimple("Create component", func(d *ble.Document) {
		g.Set("reusable", true)
	})
	_ = s.SelectByID([]string{g.ID})
}

func (s *canvas) insertInstance(comp *ble.Node, at P) {
	s.insertInstanceID(comp.ID, at)
}

// insertInstanceID places a ref by id, including library aliases
// ("alias:id").
func (s *canvas) insertInstanceID(id string, at P) {
	parent := s.DrawParent()
	n, err := s.WS.Instantiate(id, parent, at.X, at.Y)
	if err != nil {
		s.Status = err.Error()
		return
	}
	_ = s.SelectByID([]string{n.ID})
}

func (s *canvas) detachInstance() {
	sel := s.SelectionNodes()
	var done []string
	for _, e := range sel {
		n := s.DocNode(e)
		if n == nil || n.Type != "ref" {
			continue
		}
		if err := s.WS.Detach(n); err != nil {
			s.Status = err.Error()
			continue
		}
		done = append(done, n.ID)
	}
	_ = s.SelectByID(done)
}

// goToComponent selects the selected instance's origin on the canvas.
func (s *canvas) goToComponent() {
	for _, e := range s.SelectionNodes() {
		ref, _ := s.RefOwner(e)
		if ref == nil {
			continue
		}
		origin := s.Doc.Reusable(ref.RefID())
		if origin == nil {
			s.Status = "Component lives in a library: " + ref.RefID()
			return
		}
		var target *ble.Expanded
		var visit func(list []*ble.Expanded)
		visit = func(list []*ble.Expanded) {
			for _, x := range list {
				if x.Source == origin {
					target = x
					return
				}
				visit(x.Children)
			}
		}
		visit(s.layout().Roots)
		if target != nil {
			s.Sel = []string{target.Path()}
		} else {
			s.Status = "Component has no canvas origin to focus"
		}
		return
	}
}

// slotTarget reports whether e is an empty container inside an
// instance — a slot — and returns the owning ref + descendant path.
// Eligible empty origin frames become drop targets.
func (s *canvas) slotTarget(e *ble.Expanded) (*ble.Node, string, bool) {
	if e == nil || len(e.Children) > 0 {
		return nil, "", false
	}
	if e.Node.Type != "frame" && e.Node.Type != "group" {
		return nil, "", false
	}
	ref, path := s.RefOwner(e)
	if ref == nil || path == "" {
		return nil, "", false
	}
	return ref, path, true
}

// insertIntoSlot puts an instance of the component with the given id, which
// may be library-qualified, into the selected slot via a children-list
// replacement on the owning ref.
func (s *canvas) insertIntoSlot(compID string) {
	for _, e := range s.SelectionNodes() {
		ref, path, ok := s.slotTarget(e)
		if !ok {
			continue
		}
		s.WS.EditSimple("Insert into slot", func(d *ble.Document) {
			s.setDescendant(ref, path, "children", []any{map[string]any{
				"type": "ref", "ref": compID,
				"id": d.NewID("ref"),
				"x":  0.0, "y": 0.0,
				"width": "fill", "height": "fill",
			}})
		})
	}
}

// pasteIntoSlot writes clipboard nodes into the selected slot as a
// children-list replacement.
func (s *canvas) pasteIntoSlot(raw string) {
	var p clipPayload
	if json.Unmarshal([]byte(raw), &p) != nil || p.Type != clipType || len(p.Nodes) == 0 {
		s.Status = "Nothing to paste"
		return
	}
	sel := s.SelectionNodes()
	if len(sel) != 1 {
		return
	}
	ref, path, ok := s.slotTarget(sel[0])
	if !ok {
		return
	}
	err := s.WS.Edit("Paste into slot", func(d *ble.Document) error {
		var kids []any
		newID := d.IDAllocator()
		for _, rawN := range p.Nodes {
			n, err := ble.ParseNode(rawN)
			if err != nil {
				return err
			}
			n.ReID(newID)
			raw, _ := json.Marshal(n)
			var m map[string]any
			json.Unmarshal(raw, &m)
			kids = append(kids, m)
		}
		s.setDescendant(ref, path, "children", kids)
		return nil
	})
	if err != nil {
		s.Status = err.Error()
	}
}

// replaceInsideInstance swaps the selected instance descendant for the
// first layer on the clipboard (⌥⇧R), as an undoable descendant replacement.
func (s *canvas) replaceInsideInstance(raw string) {
	sel := s.SelectionNodes()
	var ref *ble.Node
	var path string
	if len(sel) == 1 {
		ref, path = s.RefOwner(sel[0])
	}
	if ref == nil || path == "" {
		s.Status = "Select a layer inside an instance to replace"
		return
	}
	var p clipPayload
	if json.Unmarshal([]byte(raw), &p) != nil || p.Type != clipType || len(p.Nodes) == 0 {
		s.Status = "Nothing to paste"
		return
	}
	repl, err := ble.ParseNode(p.Nodes[0])
	if err != nil {
		s.Status = err.Error()
		return
	}
	err = s.WS.Edit("Replace inside instance", func(d *ble.Document) error {
		return d.ReplaceDescendant(ref, path, repl)
	})
	if err != nil {
		s.Status = err.Error()
	}
}

func (cv *canvas) zoomFit(viewW, viewH float64) {
	if u, ok := cv.layout().Bounds(); ok {
		cv.fitRect(u, viewW, viewH)
	}
}

func (cv *canvas) zoomFitAll() { cv.zoomFit(cv.viewW, cv.viewH) }

func (cv *canvas) zoomFitSel() {
	u, ok := cv.SelBox()
	if !ok {
		cv.zoomFitAll()
		return
	}
	cv.fitRect(u, cv.viewW, cv.viewH)
}
