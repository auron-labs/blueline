package editor

// editor.go: the canvas, which adds a window's viewport, tools,
// drag/move/resize gestures, snapping and keyboard shortcuts to a
// session.Session. All mutations flow through Workspace transactions
// (undo/redo).

import (
	"blueline/internal/ble"
	"blueline/internal/render"
	"blueline/internal/session"
	"encoding/json"
	"errors"
	"maps"
	"math"
	"slices"
	"strings"

	"github.com/auron-labs/mygo"
	"github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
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
	{session.ToolSection, "Section", ui.KeyS},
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
	// sh is the app the canvas is open in.
	sh *shell
	// path is the file the canvas edits, "" while it has none.
	path      func() string
	artboards artboardWatch

	snapOn      bool
	shape       session.Tool // the shape tool the tool strip last showed
	fillFocus   listFocus    // the fill the inspector edits
	effectFocus listFocus    // the effect the inspector edits

	drag *gesture

	hoverPt   ble.Point // last pointer position, screen space
	altHeld   bool      // Alt was down at the last pointer or key event
	deepHeld  bool      // ⌘ was down at the last pointer or key event
	selColors selectionColorsCache
	labels    labelFits // canvas labels as measured and shortened
	titles    titleCache
	members   memberSections
	outlines  screenOutlines
	// deps are the files the design loads, listed for layout generation
	// depsGen once depsSet.
	deps    []dependency
	depsGen uint64
	depsSet bool
	// hover is what a click at the pointer would select, layerHover the row
	// under the pointer in the Layers panel; expanded paths, "" none.
	// hoverCopy is the breakpoint of the copy hover is in, of a screen shown at
	// all its sizes.
	hover      string
	hoverCopy  string
	hoverGen   uint64 // layoutGen hover was last checked against
	spacingSig int    // which spacing handles are revealed and hot; see spacingSignature
	// pointed is the screen under the pointer, whose breakpoint switcher shows.
	pointed    string
	layerHover string
	cursor     style.CursorShape
	pointerOff bool // the pointer is not over the canvas
	// reveal is a layer selected on the canvas that the Layers panel has yet
	// to scroll to.
	reveal string

	spaceDown     bool            // Space held: canvas pans whatever the tool
	zoomDown      bool            // Z held: click or drag zooms whatever the tool
	collapsed     map[string]bool // collapsed layer rows
	renaming      string          // expanded path being renamed, "" none
	renameBuf     string          // rename field text
	titleEdit     string          // section whose title is edited on the canvas, "" none
	titleBuf      string          // title field text
	showLayers    bool
	showInspector bool

	// The canvas modes. Their state is independent: more than one can hold
	// state at once (see canvas_modes.go).
	pen      penMode
	pathEdit pathEditMode
	textEdit textEditMode
	crop     cropMode
	present  presentMode
	compare  compareMode
	find     findState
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
	// canvas size is unknown until then. A design drawn empty keeps asking
	// until it has content (shownEmpty).
	fitPending bool
	shownEmpty bool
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
	mode   mode      // the mode that started the gesture and continues it, nil for none
	start  ble.Point // document-space press point
	last   ble.Point
	screen ble.Point // last screen point (pan)
	// pressScreen is where a pan began; secondary marks one made with the
	// right button, which is a click, not a pan, while it has not moved.
	pressScreen ble.Point
	secondary   bool
	handle      int
	moved       bool
	additive    bool
	deep        bool   // ⌘ held at gesture start: deep select
	drill       string // press on a selection's content: selected on release if no drag follows
	section     string // the section a press took hold of, moved with its members
	pinned      bool   // the status message explains the gesture and outlives it
	basePos     map[string]ble.Point
	baseBox     map[string]ble.Rect
	drawR       ble.Rect
	guides      []guide
	spacing     []spacingMark // equal-gap indicators shown while moving
	snap        *snapTargets  // what a move snaps to, kept between its steps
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
	rotCenter ble.Point
	rotStart  map[string]float64   // per-node base rotation
	rotPos    map[string]ble.Point // per-node base x/y
	// scale gesture state: the nodes as they were when the drag began
	scaleIDs  []string
	scaleBase []*ble.Node
	scaleBox  ble.Rect // selection bounds when the drag began
	// path-edit gesture: the point as it was when the drag began, and which of
	// its handles a handle drag moves (1 incoming, 2 outgoing)
	pointBase  penPoint
	handleSide int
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

func canvasOn(sh *shell, s *session.Session) *canvas {
	return &canvas{
		sh: sh, Session: s,
		zoom: 1, panX: 80, panY: 80, fitPending: true,
		snapOn: true, collapsed: map[string]bool{},
		showLayers: true, showInspector: true, present: presentMode{idx: -1},
		runOnMain: func(f func()) { f() },
	}
}

// showError puts a failed edit's error in the status bar.
func (cv *canvas) showError(err error) {
	if err != nil {
		cv.Status = err.Error()
	}
}

func (v *viewport) toDoc(p ble.Point) ble.Point {
	return ble.Point{X: (p.X - v.panX) / v.zoom, Y: (p.Y - v.panY) / v.zoom}
}

func (v *viewport) toScreen(p ble.Point) ble.Point {
	return ble.Point{X: p.X*v.zoom + v.panX, Y: p.Y*v.zoom + v.panY}
}

// screenRect is the document rect r in screen space.
func (v *viewport) screenRect(r ble.Rect) ble.Rect {
	return ble.Rect{X: r.X*v.zoom + v.panX, Y: r.Y*v.zoom + v.panY, W: r.W * v.zoom, H: r.H * v.zoom}
}

// scrRect is the document rect r in screen space, for the painter.
func (v *viewport) scrRect(r ble.Rect) ui.Rect { return uiRect(v.screenRect(r)) }

// uiRect is r for the painter, which measures in float32.
func uiRect(r ble.Rect) ui.Rect {
	return ui.Rect{X: float32(r.X), Y: float32(r.Y), W: float32(r.W), H: float32(r.H)}
}

// bleRect is the painter's r for the geometry of ble.Rect.
func bleRect(r ui.Rect) ble.Rect {
	return ble.Rect{X: float64(r.X), Y: float64(r.Y), W: float64(r.W), H: float64(r.H)}
}

func (v *viewport) zoomAt(pt ble.Point, factor float64) {
	z := clampZoom(v.zoom * factor)
	v.panX = pt.X - (pt.X-v.panX)*z/v.zoom
	v.panY = pt.Y - (pt.Y-v.panY)*z/v.zoom
	v.zoom = z
}

func (v *viewport) zoomCentre(factor float64) {
	v.zoomAt(ble.Point{X: v.viewW / 2, Y: v.viewH / 2}, factor)
}

func clampZoom(z float64) float64 { return min(64, max(0.05, z)) }

// fitRect zooms and pans to centre u in a view of the given size, or in
// 800x600 when the size is not yet known.
func (v *viewport) fitRect(u ble.Rect, viewW, viewH float64) {
	const pad = 60
	if viewW <= 0 || viewH <= 0 {
		viewW, viewH = 800, 600
	}
	view := ble.Rect{X: pad, Y: pad, W: viewW - pad*2, H: viewH - pad*2}
	v.zoom = clampZoom(view.ScaleToFit(u))
	origin := view.CentredOrigin(u, v.zoom)
	v.panX, v.panY = origin.X, origin.Y
}

func evPt(ev ui.InputEvent) ble.Point { return ble.Point{X: float64(ev.X), Y: float64(ev.Y)} }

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
func (cv *canvas) selectable(e *ble.Expanded) *ble.Expanded {
	if cv.Enter != "" {
		if within(e, cv.Enter) {
			return e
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
		if (i == 0 || isInstanceRoot(cur)) && !cv.selectionWithin(cur) {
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

func (cv *canvas) selectionWithin(e *ble.Expanded) bool {
	path := e.Path()
	for _, id := range cv.Sel {
		if id == path || strings.HasPrefix(id, path+"/") {
			return true
		}
	}
	return false
}

func (cv *canvas) insideSelection(e *ble.Expanded) bool {
	return slices.ContainsFunc(cv.Sel, func(id string) bool { return within(e.Parent, id) })
}

// within reports whether e is the layer at path or inside it.
func within(e *ble.Expanded, path string) bool {
	for cur := e; cur != nil; cur = cur.Parent {
		if cur.Path() == path {
			return true
		}
	}
	return false
}

// hit returns the expanded node a click selects at a document point:
// normally the outermost level, the deepest with ⌘.
func (cv *canvas) hit(p ble.Point) *ble.Expanded {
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
func (cv *canvas) hitRaw(p ble.Point) *ble.Expanded {
	roots := cv.layout().Shown()
	for _, root := range slices.Backward(roots) {
		if e := cv.hitIn(root, p, cv.Enter); e != nil {
			return e
		}
	}
	return nil
}

// hitIn is hitRaw in one top-level layer. A non-empty enter is the path of
// the container the hit must be in.
func (cv *canvas) hitIn(root *ble.Expanded, p ble.Point, enter string) *ble.Expanded {
	var best *ble.Expanded
	var visit func(e *ble.Expanded, q ble.Point)
	visit = func(e *ble.Expanded, q ble.Point) {
		b, ok := cv.layout().Boxes.Get(e)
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
		q = cv.Doc.NodeTransform(e, b, t).Invert(q)
		if !b.Contains(q) {
			return
		}
		if enter != "" && !within(e, enter) {
			return
		}
		// Layers are hit by their boxes, and so are masks: what a mask holds
		// is not hit outside the mask's.
		type masked struct{ layer, mask *ble.Expanded }
		children := make([]masked, 0, len(e.Children))
		for child, mask := range cv.Doc.MaskedChildren(e) {
			children = append(children, masked{child, mask})
		}
		for _, v := range slices.Backward(children) {
			if v.mask != nil && !cv.boxHolds(v.mask, q) {
				continue
			}
			visit(v.layer, q)
		}
		if best == nil {
			best = e
		}
	}
	visit(root, p)
	return best
}

// boxHolds reports whether e's box, turned and flipped as it is drawn, holds q,
// a point in its parent's layout frame.
func (cv *canvas) boxHolds(e *ble.Expanded, q ble.Point) bool {
	box, ok := cv.layout().Boxes.Get(e)
	return ok && box.Contains(cv.Doc.NodeTransform(e, box, cv.Doc.ThemeAt(e)).Invert(q))
}

// setProp writes a property on the document node backing e, going
// through the ref's descendants map when e is inside an instance. While e's
// screen is previewed at a breakpoint, a property breakpoints can override is
// written as an override instead.
func (cv *canvas) setProp(e *ble.Expanded, key string, v any) {
	if ble.Overridable(key) && cv.previewed(e) && cv.setPreviewed(e, key, v) {
		return
	}
	if ref, path := e.InstanceOwner(); ref != nil {
		if path == "" {
			ref.Set(key, v)
		} else {
			cv.setDescendant(ref, path, key, v)
		}
		return
	}
	e.Writable().Set(key, v)
}

// editProps runs fn, which writes only what setProp writes for e, as one undo
// step.
func (cv *canvas) editProps(label string, fn func()) error {
	return cv.WS.EditSimple(label, func(*ble.Document) { fn() })
}

func (cv *canvas) setDescendant(ref *ble.Node, path, key string, v any) {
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

func (cv *canvas) press(pt ble.Point, ev ui.InputEvent) {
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
	cv.commitSectionTitle()
	cv.releaseRows()
	if screen, segment, ok := cv.switcherAt(pt); ok {
		if segment.all {
			cv.showAllSizes(screen)
		} else {
			cv.showSize(screen, segment.breakpoint)
		}
		return
	}
	// A press in another copy of a screen acts on that size. The handles and
	// comment pins are on the one already edited.
	if cv.Tool != session.ToolHand && cv.handleAt(pt) < 0 && cv.pinAt(pt) == "" {
		cv.actAt(dp)
	}
	if cv.pressComments(pt) {
		return
	}
	switch cv.Tool { //nolint:exhaustive // every drawing tool starts a draw gesture in default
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
			g := &gesture{kind: gestResize, handle: h, start: dp, baseBox: map[string]ble.Rect{}, basePos: map[string]ble.Point{}}
			for _, e := range cv.SelectionNodes() {
				if b, ok := cv.layout().Boxes.Get(e); ok {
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
		// A section's title is drawn over the layers, so it takes the press.
		if cv.Enter == "" && cv.Tool == session.ToolSelect && (e == nil || cv.titleAt(pt) != nil) && cv.pressSection(pt, dp, ev) {
			return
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
				basePos: map[string]ble.Point{}, baseBox: map[string]ble.Rect{},
			}
			for _, e2 := range cv.SelectionNodes() {
				b, ok := cv.layout().Boxes.Get(e2)
				if !ok {
					continue
				}
				id := e2.Path()
				g.baseBox[id] = b
				g.basePos[id] = ble.Point{X: b.X, Y: b.Y}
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
		cv.dropSectionSelection()
		if i := slices.Index(cv.Sel, id); i >= 0 {
			cv.Sel = slices.Delete(cv.Sel, i, i+1)
			return
		}
		cv.Sel = append(cv.Sel, id)
		return
	}
	if len(cv.Sel) != 1 || cv.Sel[0] != id {
		cv.Sel = []string{id}
	}
}

func (cv *canvas) enterNode(e *ble.Expanded) {
	if len(e.Children) == 0 {
		cv.Sel = []string{e.Path()}
		return
	}
	cv.Enter = e.Path()
	cv.Sel = []string{cv.Enter}
	cv.Status = "Entered " + e.Node.Name() + " — Esc to exit"
}

func (cv *canvas) exitEnter() {
	if cv.Enter == "" {
		return
	}
	cv.Sel = []string{cv.Enter}
	cv.Enter = ""
}

// orientedSelection is the lone selected node, when the select tool shows
// it with handles that follow its drawn shape because rotation or flips
// (its own or an ancestor's) move it away from its layout box.
func (cv *canvas) orientedSelection() (*ble.Expanded, ble.Chain, bool) {
	nodes := cv.SelectionNodes()
	if cv.Tool != session.ToolSelect || len(nodes) != 1 {
		return nil, nil, false
	}
	c := cv.chainOf(nodes[0])
	return nodes[0], c, !c.Identity()
}

// handlePoints are the eight handle positions in screen space, clockwise
// from the top-left corner: on the drawn shape of a lone rotated node,
// otherwise on the union box. Drawing and hit testing both read them.
func (cv *canvas) handlePoints() ([8]ble.Point, bool) {
	if e, c, ok := cv.orientedSelection(); ok {
		h := quadHandles(drawnQuad(c, cv.layout().Boxes.At(e)))
		for i := range h {
			h[i] = cv.toScreen(h[i])
		}
		return h, true
	}
	b, ok := cv.SelBox()
	if !ok {
		return [8]ble.Point{}, false
	}
	var h [8]ble.Point
	for i := range h {
		h[i] = cv.toScreen(boxHandle(b, i))
	}
	return h, true
}

func (cv *canvas) handleAt(pt ble.Point) int {
	handles, ok := cv.handlePoints()
	if !ok {
		return -1
	}
	heightOnly := cv.heightOnly()
	for i, h := range handles {
		if heightOnly && i != 1 && i != 5 {
			continue
		}
		if math.Abs(pt.X-h.X) <= 6 && math.Abs(pt.Y-h.Y) <= 6 {
			return i
		}
	}
	if heightOnly {
		return -1
	}
	// rotate zones: just outside the four corners (handles 8–11).
	corners := [4]ble.Point{handles[0], handles[2], handles[4], handles[6]}
	for i, h := range corners {
		d := pt.Dist(h)
		if d > 6 && d <= 15 {
			return 8 + i
		}
	}
	return -1
}

func (cv *canvas) dragMove(pt ble.Point, ev ui.InputEvent) {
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
	switch g.kind { //nolint:exhaustive // pen and point drags are handled by their modes
	case gestPan:
		if pt.Dist(g.pressScreen) > secondaryClickTolerance {
			g.moved = true
		}
		cv.panX += pt.X - g.screen.X
		cv.panY += pt.Y - g.screen.Y
		g.screen = pt
	case gestPress:
		dx, dy := dp.X-g.start.X, dp.Y-g.start.Y
		if !g.moved && dp.Dist(g.start)*cv.zoom > 3 {
			g.drill = "" // a drag, not a click
			if cv.startReorder(g) {
				g.moved = true
				cv.updateReorder(g, dp)
				break
			}
			if g.section == "" && cv.dropFlowChildren(g) {
				g.moved, g.pinned = true, true
				break
			}
			g.moved = true
			g.kind = gestMove
			cv.Doc.HoldRows(cv.layout())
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
		g.drawR = ble.BoundsOf(g.start, g.last)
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
	if cv.snapOn && g.section == "" && len(g.baseBox) == 1 {
		dx, dy = cv.snapDelta(g, dx, dy)
	}
	moved := make(map[*ble.Expanded]ble.Point, len(g.basePos))
	for id, base := range g.basePos {
		if e := cv.FindPath(id); e != nil {
			moved[e] = base
		}
	}
	// Only the moved layers are serialized and validated again, so a move
	// stays cheap on a large design.
	cv.showError(cv.WS.Edit("Move", func(*ble.Document) error {
		for e, base := range moved {
			cv.setPosition(e, cv.sh.prefs.pixelRound(base.X+dx), cv.sh.prefs.pixelRound(base.Y+dy))
		}
		cv.moveSection(g, dx, dy)
		return nil
	}))
}

// inFlow reports whether e is placed by its parent's auto layout, where x and
// y have no effect.
func (cv *canvas) inFlow(e *ble.Expanded) bool {
	if e.Parent == nil || e.Parent.Node.Type != "frame" {
		return false
	}
	lay, _ := cv.Doc.EvalStr(e.Parent.Node, "layout", cv.Doc.ThemeAt(e.Parent))
	if lay == "none" {
		return false
	}
	pos, _ := cv.Doc.EvalStr(e.Node, "layoutPosition", cv.Doc.ThemeAt(e))
	return pos != "absolute"
}

func (cv *canvas) startReorder(g *gesture) bool {
	sel := cv.SelectionNodes()
	if len(sel) != 1 || !cv.inFlow(sel[0]) || cv.DocNode(sel[0]) == nil {
		return false
	}
	g.kind, g.flowPath = gestReorder, sel[0].Path()
	return true
}

// updateReorder finds where the dragged layer would land among its in-flow
// siblings by comparing the pointer with their midpoints along the parent's
// main axis, and places the insertion line in that gap.
func (cv *canvas) updateReorder(g *gesture, dp ble.Point) {
	e := cv.FindPath(g.flowPath)
	if e == nil {
		return
	}
	parent := e.Parent
	lay, _ := cv.Doc.EvalStr(parent.Node, "layout", cv.Doc.ThemeAt(parent))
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
	own := cv.siblingIndex(e)
	gap, _ := axis(cv.layout().Boxes.At(e))
	// Land after the previous in-flow sibling, so hidden and absolute layers
	// between neighbours do not make an unchanged position look like a move.
	slot, prevEnd, found, placed := own, 0.0, false, false
	for _, sib := range parent.Children {
		b, ok := cv.layout().Boxes.Get(sib)
		if sib == e || !ok || !cv.inFlow(sib) {
			continue
		}
		if on, ok := cv.Doc.EvalBool(sib.Node, "enabled", cv.Doc.ThemeAt(sib)); ok && !on {
			continue
		}
		lo, hi := axis(b)
		idx := cv.siblingIndex(sib)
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
	pb := cv.layout().Boxes.At(parent)
	g.flowLine = ble.Rect{X: pb.X, Y: gap, W: pb.W}
	if !g.flowVert {
		g.flowLine = ble.Rect{X: gap, Y: pb.Y, H: pb.H}
	}
}

func (cv *canvas) finishReorder(g *gesture) {
	e := cv.FindPath(g.flowPath)
	if e == nil {
		return
	}
	if g.flowTo == cv.siblingIndex(e) {
		return
	}
	if bp, ok := cv.breakpointOf(e); ok {
		cv.showError(cv.editProps("Reorder", func() {
			cv.orderAtBreakpoint(e.Parent, bp, moveChild(shownChildIDs(e.Parent), cv.siblingIndex(e), g.flowTo))
		}))
		return
	}
	n := cv.DocNode(e)
	if err := cv.WS.MoveNode(n, n.Parent(), g.flowTo, "Reorder"); err != nil {
		cv.Status = err.Error()
	}
}

// dropFlowChildren takes layers that auto layout places out of a starting
// move, and reports whether none are left to move.
func (cv *canvas) dropFlowChildren(g *gesture) bool {
	for id := range g.basePos {
		if e := cv.FindPath(id); e != nil && cv.inFlow(e) {
			delete(g.basePos, id)
			delete(g.baseBox, id)
			cv.Status = "Auto layout places this layer. Turn on Absolute position to move it freely."
		}
	}
	return len(g.basePos) == 0
}

// placeAt moves e to a document-space point, for callers inside an edit.
func (cv *canvas) placeAt(e *ble.Expanded, x, y float64) {
	if cv.sh.prefs.SnapPixel {
		x, y = math.Round(x), math.Round(y)
	}
	cv.setPosition(e, x, y)
}

// setPosition writes a document-space point as e's x and y, which the format
// holds relative to the parent.
func (cv *canvas) setPosition(e *ble.Expanded, x, y float64) {
	o := cv.parentOrigin(e)
	cv.setProp(e, "x", x-o.X)
	cv.setProp(e, "y", y-o.Y)
}

// parentOrigin is the canvas point e's x and y are relative to.
func (cv *canvas) parentOrigin(e *ble.Expanded) ble.Point {
	if e.Parent == nil {
		return e.Shift()
	}
	if b, ok := cv.layout().Boxes.Get(e.Parent); ok {
		return ble.Point{X: b.X, Y: b.Y}
	}
	return ble.Point{}
}

// drawOrigin is the document-space point new layers' x and y are relative
// to: the entered container's box, or the canvas origin.
func (cv *canvas) drawOrigin() ble.Point {
	if cv.DrawParent() == nil {
		return ble.Point{}
	}
	b := cv.layout().Boxes.At(cv.FindPath(cv.Enter))
	return ble.Point{X: b.X, Y: b.Y}
}

func (cv *canvas) applyResize(g *gesture, dp ble.Point, constrain bool) {
	if g.oriented != nil {
		cv.applyOrientedResize(g, dp, constrain)
		return
	}
	b, ok := ble.UnionAll(slices.Collect(maps.Values(g.baseBox))...)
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
	cv.showError(cv.WS.EditSimple("Resize", func(_ *ble.Document) {
		for id, bb := range g.baseBox {
			e := cv.FindPath(id)
			if e == nil {
				continue
			}
			nx, ny := cv.sh.prefs.pixelRound(nb.X+(bb.X-b.X)*sx), cv.sh.prefs.pixelRound(nb.Y+(bb.Y-b.Y)*sy)
			nw, nh := cv.sh.prefs.pixelRound(bb.W*sx), cv.sh.prefs.pixelRound(bb.H*sy)
			if cv.previewed(e) {
				cv.resizePreviewed(e, g.handle, ble.Rect{X: nx, Y: ny, W: nw, H: nh})
				continue
			}
			if !cv.inFlow(e) {
				cv.setPosition(e, nx, ny)
			}
			cv.setProp(e, "width", nw)
			cv.setProp(e, "height", nh)
		}
	}))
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

func (cv *canvas) applyMarquee(g *gesture) {
	mr := ble.BoundsOf(g.start, g.last)
	if mr.W < 2 && mr.H < 2 {
		return
	}
	cv.actInMarquee(mr)
	list := screensIn(cv.layout().Roots)
	if cv.Enter != "" {
		if e := cv.FindPath(cv.Enter); e != nil {
			list = e.Children
		} else {
			list = nil
		}
	}
	seen := map[string]bool{}
	var sel []string
	if g.additive {
		cv.dropSectionSelection()
		sel = append(sel, cv.Sel...)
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
				if cv.drawnOverlaps(e, mr) {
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
		cv.Sel = sel
		return
	}
	for _, c := range list {
		if !cv.drawnOverlaps(c, mr) {
			continue
		}
		if id := c.Path(); !seen[id] {
			seen[id] = true
			sel = append(sel, id)
		}
	}
	cv.Sel = sel
}

// drawnOverlaps reports whether e as drawn, rotation included, overlaps r.
// Marquee selection takes any node the marquee touches, so a rotated node
// is tested by its rotated outline rather than its layout box.
func (cv *canvas) drawnOverlaps(e *ble.Expanded, r ble.Rect) bool {
	q, ok := cv.quadOf(e)
	return ok && quadOverlapsRect(q, r)
}

func (cv *canvas) snapDelta(g *gesture, dx, dy float64) (float64, float64) {
	var moving ble.Rect
	var id string
	for path, b := range g.baseBox {
		id, moving = path, b
	}
	moving.X += dx
	moving.Y += dy
	cx := &snapAxis{tol: 6 / cv.zoom}
	cy := &snapAxis{tol: 6 / cv.zoom}
	laid := cv.layout()
	mx := [3]float64{moving.X, moving.X + moving.W/2, moving.X + moving.W}
	my := [3]float64{moving.Y, moving.Y + moving.H/2, moving.Y + moving.H}
	cv.snapTargetsFor(g, laid, id).snap(mx, my, cx, cy)
	sibs := cv.siblingBoxes(g)
	spX := equalSpacingSnap(moving, sibs, true, cx.tol)
	spY := equalSpacingSnap(moving, sibs, false, cy.tol)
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

func (cv *canvas) siblingBoxes(g *gesture) []ble.Rect {
	var id string
	for k := range g.baseBox {
		id = k
		break
	}
	e := cv.FindPath(id)
	if e == nil {
		return nil
	}
	list := cv.layout().Placed()
	if e.Parent != nil {
		list = e.Parent.Children
	}
	var out []ble.Rect
	for _, sib := range list {
		if sib.Path() == e.Path() {
			continue
		}
		if b, ok := cv.layout().Boxes.Get(sib); ok {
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

func (cv *canvas) drop(pt ble.Point, ev ui.InputEvent) {
	g := cv.drag
	cv.drag = nil
	if g == nil {
		return
	}
	// Why a drag changed nothing stays up after it ends.
	if !g.pinned && cv.Status != instanceSizesStatus && cv.Status != copyWidthStatus {
		cv.Status = ""
	}
	if g.mode != nil {
		g.mode.release(cv, g)
		g.guides = nil
		g.spacing = nil
		return
	}
	switch g.kind { //nolint:exhaustive // pan, marquee and pen drags already ended or never began a gesture
	case gestMove, gestResize, gestRotate, gestScale, gestFill, gestSpacing:
		if g.kind == gestMove {
			cv.rejoinSections(g)
		}
		cv.WS.EndGesture()
		cv.releaseRows()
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
func (cv *canvas) finishZoom(g *gesture, pt ble.Point, out bool) {
	r := ble.BoundsOf(g.start, g.last)
	switch {
	case out:
		cv.zoomAt(pt, 0.5)
	case r.W*cv.zoom < 4 || r.H*cv.zoom < 4:
		cv.zoomAt(pt, 2)
	default:
		cv.fitRect(r, cv.viewW, cv.viewH)
	}
}

func (cv *canvas) finishDraw(g *gesture) {
	r := g.drawR
	clicked := r.W < 4 && r.H < 4
	if cv.Tool == session.ToolSection {
		cv.drawSection(g.start, r, clicked)
		return
	}
	if clicked && cv.Tool != session.ToolText && cv.Tool != session.ToolNote {
		cv.Tool = session.ToolSelect
		return
	}
	parent := cv.DrawParent()
	o := cv.drawOrigin()
	r.X, r.Y = r.X-o.X, r.Y-o.Y
	var created *ble.Node
	err := cv.WS.Edit("Draw", func(d *ble.Document) error {
		n := cv.newShape(d, r, clicked)
		if n == nil {
			return errors.New("no shape for tool")
		}
		d.AddChild(parent, n)
		created = n
		return nil
	})
	if err != nil {
		cv.Status = err.Error()
	} else {
		cv.sharedAcrossSizes("Added at every size", created)
	}
	cv.Tool = session.ToolSelect
	if created != nil {
		cv.showError(cv.SelectByID([]string{created.ID}))
	}
}

// newInk and newStrokeWidth are what new text, icons, lines and pen paths are
// drawn in.
const newInk, newStrokeWidth = "#202430", 2.0

func (cv *canvas) newShape(d *ble.Document, r ble.Rect, clicked bool) *ble.Node {
	x, y := r.X, r.Y
	w, h := r.W, r.H
	switch cv.Tool { //nolint:exhaustive // non-shape tools keep the dragged size
	case session.ToolFrame:
		if clicked {
			w, h = 100, 100
		}
		return ble.NewNode(d.NewID("frame"), "frame", map[string]any{"x": x, "y": y, "width": w, "height": h, "fill": "#FFFFFF", "clip": true})
	case session.ToolRect:
		if clicked {
			w, h = 100, 100
		}
		return ble.NewNode(d.NewID("rectangle"), "rectangle", map[string]any{"x": x, "y": y, "width": w, "height": h, "fill": ble.DefaultFillColor})
	case session.ToolEllipse:
		if clicked {
			w, h = 100, 100
		}
		return ble.NewNode(d.NewID("ellipse"), "ellipse", map[string]any{"x": x, "y": y, "width": w, "height": h, "fill": ble.DefaultFillColor})
	case session.ToolText:
		return ble.NewNode(d.NewID("text"), "text", map[string]any{"x": x, "y": y, "width": "fit_content", "height": "fit_content", "content": "Text", "fontSize": ble.DefaultFontSize, "fill": newInk})
	case session.ToolNote:
		return ble.NewNode(d.NewID("note"), "note", map[string]any{"x": x, "y": y, "width": 160.0, "height": 120.0, "content": "Note"})
	case session.ToolLine:
		n := ble.NewNode(d.NewID("path"), "path", map[string]any{
			"x": x, "y": y, "width": w, "height": h,
			"geometry": render.SVGPathData(func(b render.PathBuilder) {
				b.MoveTo(0, 0)
				b.LineTo(r.W, r.H)
			}),
			"stroke":      newInk,
			"strokeWidth": newStrokeWidth,
		})
		return n
	case session.ToolPolygon:
		if clicked {
			w, h = 100, 100
		}
		return ble.NewNode(d.NewID("polygon"), "polygon", map[string]any{"x": x, "y": y, "width": w, "height": h, "fill": ble.DefaultFillColor, "polygonCount": 5.0})
	case session.ToolIcon:
		if clicked {
			w, h = 24, 24
		}
		return ble.NewNode(d.NewID("icon"), "icon", map[string]any{"x": x, "y": y, "width": w, "height": h, "icon": "star", "fill": newInk})
	}
	return nil
}

func (cv *canvas) key(ev ui.InputEvent) bool {
	shift := ev.Mods&ui.Shift != 0
	// Presentation owns every key.
	if cv.present.active() {
		return cv.present.key(cv, ev)
	}
	if found := cv.sh.prefs.keyCommand(ev); found != nil && found.do(cv) {
		return true
	}
	for _, m := range cv.keyModes(ev.Key) {
		if m.active() && m.key(cv, ev) {
			return true
		}
	}
	switch ev.Key { //nolint:exhaustive // only the editing keys are handled here
	case ui.KeyEscape:
		cv.clearOutlines()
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
		d := cv.sh.prefs.NudgeSmall
		if shift {
			d = cv.sh.prefs.NudgeBig
		}
		var dx, dy float64
		switch ev.Key { //nolint:exhaustive // only the arrow keys move the selection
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
func (cv *canvas) reorderInFlow(dx, dy float64) bool {
	sel := cv.SelectionNodes()
	if len(sel) != 1 || !cv.inFlow(sel[0]) {
		return false
	}
	lay, _ := cv.Doc.EvalStr(sel[0].Parent.Node, "layout", cv.Doc.ThemeAt(sel[0].Parent))
	d := dx
	if lay == "vertical" {
		d = dy
	}
	switch {
	case d > 0:
		cv.reorder(1)
	case d < 0:
		cv.reorder(-1)
	}
	return true
}

func (cv *canvas) nudge(dx, dy float64) {
	sel := cv.SelectionNodes()
	if len(sel) == 0 {
		return
	}
	cv.showError(cv.WS.EditSimple("Nudge", func(_ *ble.Document) {
		for _, e := range sel {
			b, ok := cv.layout().Boxes.Get(e)
			if !ok || cv.inFlow(e) {
				continue
			}
			cv.placeAt(e, b.X+dx, b.Y+dy)
		}
	}))
}

func (cv *canvas) deleteSelection() {
	var nodes []*ble.Node
	for _, e := range cv.SelectionNodes() {
		if n := cv.DocNode(e); n != nil {
			nodes = append(nodes, n)
		} else {
			cv.Status = "Instance contents can't be deleted; detach or override"
		}
	}
	if n := cv.SelectedSection(); n != nil {
		nodes = append(nodes, n) // its members stay
	}
	if len(nodes) == 0 {
		return
	}
	// A deleted layer no longer says which screen it was in.
	cv.sharedAcrossSizes("Deleted at every size", slices.DeleteFunc(slices.Clone(nodes), func(n *ble.Node) bool { return n.Parent() == nil })...)
	if err := cv.WS.Delete(nodes...); err != nil {
		cv.Status = err.Error()
	}
	cv.Sel = nil
}

// duplicateOffset and pasteOffset are how far a duplicate and a pasted copy
// sit from the layer they copy, so that both show.
const duplicateOffset, pasteOffset = 12, 16

// shiftFrom places n at from's position moved by d on each axis it has.
func shiftFrom(n, from *ble.Node, d float64) {
	for _, axis := range []string{"x", "y"} {
		if v, ok := from.Num(axis); ok {
			n.Set(axis, v+d)
		}
	}
}

func (cv *canvas) duplicate() {
	docNodes := cv.SelectedDocNodes()
	if len(docNodes) == 0 {
		return
	}
	var created []*ble.Node
	cv.showError(cv.WS.EditSimple("Duplicate", func(d *ble.Document) {
		for _, n := range docNodes {
			parent := n.Parent()
			idx := n.Index() + 1
			var cp *ble.Node
			var screen *ble.ResponsiveScreen
			if n.Reusable() {
				// duplicating an origin creates an instance, not a copy
				// of the component.
				cp = ble.NewNode("", "ref", map[string]any{"ref": n.ID})
				shiftFrom(cp, n, duplicateOffset)
				cp.ID = d.NewID("ref")
			} else {
				cp = n.Clone()
				if parent == nil {
					screen = d.Responsive(n.ID)
				}
				screen = ble.ReIDScreen(cp, d.IDAllocator(), screen)
				shiftFrom(cp, cp, duplicateOffset)
			}
			d.Insert(parent, idx, cp)
			if screen != nil {
				d.SetResponsive(cp.ID, screen)
			}
			created = append(created, cp)
		}
	}))
	if len(created) > 0 {
		cv.showError(cv.SelectByID(nodeIDs(created)))
		cv.sharedAcrossSizes("Added at every size", slices.DeleteFunc(slices.Clone(docNodes), func(n *ble.Node) bool { return n.Parent() == nil })...)
	}
}

func nodeIDs(nodes []*ble.Node) []string {
	ids := make([]string, len(nodes))
	for i, n := range nodes {
		ids[i] = n.ID
	}
	return ids
}

func (cv *canvas) groupSelection() {
	nodes := cv.SelectedDocNodes()
	g, err := cv.WS.Group(nodes, "Group")
	if err != nil {
		cv.Status = err.Error()
		return
	}
	cv.showError(cv.SelectByID([]string{g.ID}))
	cv.sharedAcrossSizes(everySizeStatus, g)
}

func (cv *canvas) ungroup() {
	nodes := cv.SelectedDocNodes()
	parents := make([]*ble.Node, 0, len(nodes))
	for _, n := range nodes {
		parents = append(parents, n.Parent())
	}
	if err := cv.WS.Ungroup(nodes...); err != nil {
		cv.Status = err.Error()
		return
	}
	cv.sharedAcrossSizes(everySizeStatus, parents...)
}

// reorder moves each selected layer one step forward (dir 1) or back (dir -1)
// among its siblings. Layers nearest the destination move first and a layer
// stops behind a selected neighbour, so adjacent selected layers move together.
func (cv *canvas) reorder(dir int) {
	var nodes []*ble.Node
	// The layers of each parent whose order is its breakpoint's own.
	previewed := map[*ble.Expanded]map[string]bool{}
	for _, e := range cv.SelectionNodes() {
		n := cv.DocNode(e)
		if n == nil {
			continue
		}
		if _, ok := cv.breakpointOf(e); ok && e.Parent != nil {
			if previewed[e.Parent] == nil {
				previewed[e.Parent] = map[string]bool{}
			}
			previewed[e.Parent][e.Node.ID] = true
			continue
		}
		nodes = append(nodes, n)
	}
	selected := map[*ble.Node]bool{}
	for _, n := range nodes {
		selected[n] = true
	}
	if len(nodes) == 0 && len(previewed) == 0 {
		return
	}
	slices.SortFunc(nodes, func(a, b *ble.Node) int { return dir * (b.Index() - a.Index()) })
	cv.showError(cv.WS.EditSimple("Reorder", func(d *ble.Document) {
		for parent, moving := range previewed {
			bp, _ := cv.breakpointOf(parent)
			cv.orderAtBreakpoint(parent, bp, stepChildren(shownChildIDs(parent), moving, dir))
		}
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
	}))
}

func (cv *canvas) createComponent() {
	nodes := cv.SelectedDocNodes()
	if len(nodes) == 0 {
		cv.Status = "Select layers to make a component"
		return
	}
	var target *ble.Node
	if len(nodes) == 1 {
		target = nodes[0]
		cv.showError(cv.WS.EditSimple("Create component", func(_ *ble.Document) {
			target.Set("reusable", true)
		}))
		return
	}
	cv.WS.BeginGesture()
	defer cv.WS.EndGesture()
	g, err := cv.WS.Group(nodes, "Create component")
	if err != nil {
		cv.Status = err.Error()
		return
	}
	cv.showError(cv.WS.EditSimple("Create component", func(_ *ble.Document) {
		g.Set("reusable", true)
	}))
	cv.showError(cv.SelectByID([]string{g.ID}))
	cv.sharedAcrossSizes(everySizeStatus, g)
}

// insertInstanceID places a ref by id, including library aliases
// ("alias:id").
func (cv *canvas) insertInstanceID(id string, at ble.Point) {
	parent := cv.DrawParent()
	n, err := cv.WS.Instantiate(id, parent, at.X, at.Y)
	if err != nil {
		cv.Status = err.Error()
		return
	}
	cv.showError(cv.SelectByID([]string{n.ID}))
	cv.sharedAcrossSizes("Added at every size", parent)
}

func (cv *canvas) detachInstance() {
	sel := cv.SelectionNodes()
	var done []string
	for _, e := range sel {
		n := cv.DocNode(e)
		if n == nil || n.Type != "ref" {
			continue
		}
		if err := cv.WS.Detach(n); err != nil {
			cv.Status = err.Error()
			continue
		}
		done = append(done, n.ID)
		cv.sharedAcrossSizes(everySizeStatus, n.Parent())
	}
	cv.showError(cv.SelectByID(done))
}

// goToComponent selects the selected instance's origin on the canvas.
func (cv *canvas) goToComponent() {
	for _, e := range cv.SelectionNodes() {
		ref, _ := e.InstanceOwner()
		if ref == nil {
			continue
		}
		origin := cv.Doc.Reusable(ref.RefID())
		if origin == nil {
			cv.Status = "Component lives in a library: " + ref.RefID()
			return
		}
		if target := cv.layout().Find(origin.ID); target != nil {
			cv.Sel = []string{target.Path()}
		} else {
			cv.Status = "Component has no canvas origin to focus"
		}
		return
	}
}

// slotTarget reports whether e is an empty container inside an
// instance — a slot — and returns the owning ref + descendant path.
// Eligible empty origin frames become drop targets.
func (cv *canvas) slotTarget(e *ble.Expanded) (*ble.Node, string, bool) {
	if e == nil || len(e.Children) > 0 {
		return nil, "", false
	}
	if e.Node.Type != "frame" && e.Node.Type != "group" {
		return nil, "", false
	}
	ref, path := e.InstanceOwner()
	if ref == nil || path == "" {
		return nil, "", false
	}
	return ref, path, true
}

// insertIntoSlot puts an instance of the component with the given id, which
// may be library-qualified, into the selected slot via a children-list
// replacement on the owning ref.
func (cv *canvas) insertIntoSlot(compID string) {
	for _, e := range cv.SelectionNodes() {
		ref, path, ok := cv.slotTarget(e)
		if !ok {
			continue
		}
		cv.showError(cv.WS.EditSimple("Insert into slot", func(d *ble.Document) {
			cv.setDescendant(ref, path, "children", []any{map[string]any{
				"type": "ref", "ref": compID,
				"id": d.NewID("ref"),
				"x":  0.0, "y": 0.0,
				"width": "fill", "height": "fill",
			}})
		}))
	}
}

// pasteIntoSlot writes clipboard nodes into the selected slot as a
// children-list replacement.
func (cv *canvas) pasteIntoSlot(raw string) {
	p, ok := decodeClip(raw)
	if !ok {
		cv.Status = "Nothing to paste"
		return
	}
	sel := cv.SelectionNodes()
	if len(sel) != 1 {
		return
	}
	ref, path, ok := cv.slotTarget(sel[0])
	if !ok {
		return
	}
	err := cv.WS.Edit("Paste into slot", func(d *ble.Document) error {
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
			_ = json.Unmarshal(raw, &m)
			kids = append(kids, m)
		}
		cv.setDescendant(ref, path, "children", kids)
		return nil
	})
	if err != nil {
		cv.Status = err.Error()
	}
}

// replaceInsideInstance swaps the selected instance descendant for the
// first layer on the clipboard (⌥⇧R), as an undoable descendant replacement.
func (cv *canvas) replaceInsideInstance(raw string) {
	sel := cv.SelectionNodes()
	var ref *ble.Node
	var path string
	if len(sel) == 1 {
		ref, path = sel[0].InstanceOwner()
	}
	if ref == nil || path == "" {
		cv.Status = "Select a layer inside an instance to replace"
		return
	}
	p, ok := decodeClip(raw)
	if !ok {
		cv.Status = "Nothing to paste"
		return
	}
	repl, err := ble.ParseNode(p.Nodes[0])
	if err != nil {
		cv.Status = err.Error()
		return
	}
	err = cv.WS.Edit("Replace inside instance", func(d *ble.Document) error {
		return d.ReplaceDescendant(ref, path, repl)
	})
	if err != nil {
		cv.Status = err.Error()
	}
}

func (cv *canvas) zoomFitAll() {
	if u, ok := cv.CanvasBounds(); ok {
		cv.fitRect(u, cv.viewW, cv.viewH)
	}
}

func (cv *canvas) zoomFitSel() {
	u, ok := cv.SelBox()
	if n := cv.SelectedSection(); n != nil {
		u, ok = n.SectionBox(), true
	}
	if !ok {
		cv.zoomFitAll()
		return
	}
	cv.fitRect(u, cv.viewW, cv.viewH)
}
