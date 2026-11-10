package editor

// editor.go: the editing session — canvas viewport, tools, selection,
// drag/move/resize gestures, snapping and keyboard shortcuts. All
// mutations flow through Workspace transactions (undo/redo).

import (
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"sort"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"penpoc/internal/errreport"
	"penpoc/internal/pen"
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
	toolScale
	toolComment
)

var toolOrder = []struct {
	kind  toolKind
	label string
	key   ui.Key
}{
	{toolSelect, "Select", ui.KeyV},
	{toolHand, "Pan", ui.KeyH},
	{toolScale, "Scale", ui.KeyK},
	{toolFrame, "Frame", ui.KeyF},
	{toolRect, "Rectangle", ui.KeyR},
	{toolEllipse, "Ellipse", ui.KeyO},
	{toolText, "Text", ui.KeyT},
	{toolNote, "Note", ui.KeyN},
	{toolLine, "Line", ui.KeyL},
	{toolPen, "Pen", ui.KeyP},
	{toolPolygon, "Polygon", ui.KeyY},
	{toolIcon, "Icon", ui.KeyI},
	{toolComment, "Comment", ui.KeyC},
}

// session is the per-document editing state.
type session struct {
	ws               *pen.Workspace
	doc              *pen.Document
	images           *ImageCache
	changedFn        func()
	save             func() error // writes the document to its file; nil when it has none
	invalidateFn     func()
	runOnMain        func(func()) // runs a function on the window's thread; nil without a window
	libraryError     string
	systemSavedPath  string
	systemSavedBytes []byte
	missingFonts     []missingFontUse  // refreshed with the layout
	fontFamilies     map[string]string // family of each loaded font file, by its path in the document
	fillFocus        fillFocus         // the fill the inspector edits
	effectFocus      effectFocus       // the effect the inspector edits

	sel    []string // expanded paths, paint order
	enter  string   // expanded path of container whose interior is selectable
	tool   toolKind
	snapOn bool

	zoom  float64
	panX  float64
	panY  float64
	viewW float64
	viewH float64
	// fitPending asks for the first drawn frame to fit the content, since the
	// canvas size is unknown until then.
	fitPending bool

	drag   *gesture
	status string
	// htmlFiles exports HTML images into an assets folder instead of embedding them.
	htmlFiles bool

	hoverPt  P    // last pointer position, screen space
	altHeld  bool // Alt was down at the last pointer or key event
	deepHeld bool // ⌘ was down at the last pointer or key event
	// hover is what a click at the pointer would select, layerHover the row
	// under the pointer in the Layers panel; expanded paths, "" none.
	hover      string
	spacingSig int // which spacing handles are revealed and hot; see spacingSignature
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

	// browser is the window's browser pane, which the browser tool drives;
	// nil for a session without an editor window.
	browser browserSurface
	// open live-browser windows keyed by node ID (IO-07)
	browserWins map[string]*mygo.Window

	// presentIdx: slide being presented, -1 when not presenting (SLIDE-01)
	presentIdx int

	// per-frame expanded tree for hit tests and panels
	roots   []*pen.Expanded
	boxes   map[*pen.Expanded]pen.Rect
	byPath  map[string]*pen.Expanded
	derived documentChecks
	// canvasLaidOut and layoutRev say the canvas has laid the document out
	// with its own text measurer, at that pen.Revision.
	canvasLaidOut bool
	layoutRev     uint64
	pathIdx       map[*pen.Expanded]string
	// layoutGen counts refreshes; the painted scene is valid for one value.
	layoutGen uint64

	// agentMarks are layers an agent tool call just read or changed; see
	// agent_presence.go. agentResolved caches their layers for agentResolvedGen.
	agentMarks       []agentMark
	agentResolved    []*pen.Expanded
	agentResolvedGen uint64
	scene            sceneCache
	// comments is the review state drawn as canvas pins; see comments.go.
	comments commentState
	// components and slots (empty slot frames) are the nodes the canvas marks, gathered with the
	// layout so painting does not walk the whole tree.
	components []*pen.Expanded
	slots      []*pen.Expanded
	// hitThemes memoises themes for hit testing between refreshes.
	hitThemes      *pen.ThemeCache
	layersCollapse bool // default collapse of deep layers has been applied
}

type gesture struct {
	kind     string // "pan" "move" "resize" "marquee" "zoom" "draw" "press" "rotate"
	start    P      // document-space press point
	last     P
	screen   P // last screen point (pan)
	handle   int
	moved    bool
	additive bool
	deep     bool   // ⌘ held at gesture start: deep select
	drill    string // press on a selection's content: selected on release if no drag follows
	pinned   bool   // the status message explains the gesture and outlives it
	basePos  map[string]P
	baseBox  map[string]pen.Rect
	drawR    pen.Rect
	guides   []guide
	spacing  []spacingMark // equal-gap indicators shown while moving
	// reorder gesture: the dragged auto-layout child, the index MoveNode
	// takes, and the insertion line (document space, zero thickness along
	// the parent's main axis)
	flow     *pen.Expanded
	flowTo   int
	flowLine pen.Rect
	flowVert bool
	// resize of a lone rotated node: its transform and its ancestors'
	oriented *orientedResize
	// rotate gesture state
	rotCenter P
	rotStart  map[string]float64 // per-node base rotation
	rotPos    map[string]P       // per-node base x/y
	// scale gesture state: the nodes as they were when the drag began
	scaleIDs  []string
	scaleBase []*pen.Node
	scaleBox  pen.Rect // selection bounds when the drag began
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

func newSession(doc *pen.Document) *session {
	s := &session{
		ws: pen.NewWorkspace(doc), doc: doc, images: NewImageCache(),
		zoom: 1, panX: 80, panY: 80, snapOn: true, tool: toolSelect,
		collapsed: map[string]bool{}, showLayers: true, showInspector: true,
		presentIdx: -1, fitPending: true,
	}
	s.loadDocumentFonts()
	s.ws.OnHistoryError = func(err error) {
		errreport.Capture(err)
		s.status = err.Error()
	}
	return s
}

// ---------- coordinates ----------

func (s *session) toDoc(p P) P { return P{(p.X - s.panX) / s.zoom, (p.Y - s.panY) / s.zoom} }

func (s *session) toScreen(p P) P { return P{p.X*s.zoom + s.panX, p.Y*s.zoom + s.panY} }

func (s *session) scrRect(r pen.Rect) ui.Rect {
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
	s.derived = documentChecks{}
	s.canvasLaidOut = false
	s.layoutGen++
	s.hitThemes = nil
	s.components, s.slots = s.components[:0], s.slots[:0]
	s.boxes, s.roots = s.doc.Layout(pen.TextMeasure)
	s.missingFonts = missingFontsIn(s.doc.FontUses())
	s.byPath = map[string]*pen.Expanded{}
	s.pathIdx = map[*pen.Expanded]string{}
	var walk func(e *pen.Expanded, prefix string)
	walk = func(e *pen.Expanded, prefix string) {
		path := prefix + e.Node.ID
		s.byPath[path] = e
		s.pathIdx[e] = path
		if e.Node.Reusable() {
			s.components = append(s.components, e)
		}
		if _, ok := slotSuggestions(e); ok && len(e.Children) == 0 {
			s.slots = append(s.slots, e)
		}
		for _, k := range e.Children {
			walk(k, path+"/")
		}
	}
	for _, r := range s.roots {
		walk(r, "")
	}
	s.collapseDeepLayers()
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
	if s.byPath[s.hover] == nil {
		s.hover = ""
	}
}

// collapseDeepLayers starts a document with its containers below the first
// two levels folded, once, so the Layers panel opens on the screens and not
// on thousands of rows.
func (s *session) collapseDeepLayers() {
	if s.layersCollapse || len(s.roots) == 0 {
		return
	}
	s.layersCollapse = true
	var walk func(list []*pen.Expanded, depth int)
	walk = func(list []*pen.Expanded, depth int) {
		for _, e := range list {
			if len(e.Children) == 0 {
				continue
			}
			if depth >= 2 {
				s.collapsed[s.pathOf(e)] = true
			}
			walk(e.Children, depth+1)
		}
	}
	walk(s.roots, 0)
}

// documentChecks holds whole-document results the panels read every frame.
// refresh clears them, so they are recomputed once per document change
// instead of once per frame.
type documentChecks struct {
	findings    []pen.BindingFinding
	findingsSet bool
	errors      []string
	errorsSet   bool
}

// bindingErrors is the document's unresolved variable references.
func (s *session) bindingErrors() []string {
	if !s.derived.errorsSet {
		s.derived.errors, s.derived.errorsSet = s.doc.BindingErrors(s.roots), true
	}
	return s.derived.errors
}

// refreshForCanvas lays the document out with the canvas's text measurer,
// and does it again only when the document may have changed since.
func (s *session) refreshForCanvas() {
	if s.canvasLaidOut && s.layoutRev == pen.Revision() {
		return
	}
	s.refresh()
	s.canvasLaidOut, s.layoutRev = true, pen.Revision()
}

// pathOf returns the slash-joined expanded address of e.
func (s *session) pathOf(e *pen.Expanded) string {
	return s.pathIdx[e]
}

func (s *session) findPath(path string) *pen.Expanded { return s.byPath[path] }

// exParent returns the expanded parent via the node chain.
func (s *session) exParent(e *pen.Expanded) *pen.Expanded { return e.Parent }

// selectionNodes resolves selected paths to expanded nodes.
func (s *session) selectionNodes() []*pen.Expanded {
	var out []*pen.Expanded
	for _, id := range s.sel {
		if e := s.byPath[id]; e != nil {
			out = append(out, e)
		}
	}
	return out
}

// selectable maps the deepest node under the pointer to what a click selects:
// the outermost screen or component instance that the selection is not already
// inside, else the node itself. So the first click takes a whole screen and
// later clicks reach what is inside it. Inside an entered container a hit
// selects directly, and hits outside it are nil.
func (s *session) selectable(e *pen.Expanded) *pen.Expanded {
	if s.enter != "" {
		for cur := e; cur != nil; cur = cur.Parent {
			if s.pathOf(cur) == s.enter {
				return e
			}
		}
		return nil
	}
	var chain []*pen.Expanded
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
func isScreen(e *pen.Expanded) bool {
	if e.Node.Type != "frame" || len(e.Children) == 0 {
		return false
	}
	_, hasW := e.Node.Num("width")
	_, hasH := e.Node.Num("height")
	return hasW && hasH
}

// screensIn replaces the arrangement frames of list with the screens they hold.
func screensIn(list []*pen.Expanded) []*pen.Expanded {
	var out []*pen.Expanded
	for _, e := range list {
		if !isScreen(e) && holdsScreen(e) {
			out = append(out, screensIn(e.Children)...)
		} else {
			out = append(out, e)
		}
	}
	return out
}

func holdsScreen(e *pen.Expanded) bool {
	return slices.ContainsFunc(e.Children, func(k *pen.Expanded) bool { return isScreen(k) || holdsScreen(k) })
}

func isInstanceRoot(e *pen.Expanded) bool {
	return e.Ref != nil && e.Node.ID == e.Ref.ID
}

// selectionWithin reports whether e or anything inside it is selected.
func (s *session) selectionWithin(e *pen.Expanded) bool {
	path := s.pathOf(e)
	for _, id := range s.sel {
		if id == path || strings.HasPrefix(id, path+"/") {
			return true
		}
	}
	return false
}

// insideSelection reports whether a strict ancestor of e is selected.
func (s *session) insideSelection(e *pen.Expanded) bool {
	for cur := e.Parent; cur != nil; cur = cur.Parent {
		if slices.Contains(s.sel, s.pathOf(cur)) {
			return true
		}
	}
	return false
}

// hit returns the expanded node a click selects at a document point:
// normally the outermost level, the deepest with ⌘.
func (s *session) hit(p P) *pen.Expanded {
	best := s.hitRaw(p)
	if best == nil {
		return nil
	}
	return s.selectable(best)
}

// hitRaw returns the deepest expanded node at a document point. A rotated
// or flipped node is hit where it is drawn: the point is carried into each
// node's layout frame through the inverse of its ancestors' transforms and
// its own, so the empty corners of a rotated node's bounds fall through.
func (s *session) hitRaw(p P) *pen.Expanded {
	var best *pen.Expanded
	var visit func(e *pen.Expanded, q P)
	visit = func(e *pen.Expanded, q P) {
		b, ok := s.boxes[e]
		if !ok {
			return
		}
		if s.hitThemes == nil {
			s.hitThemes = s.doc.NewThemeCache()
		}
		t := s.hitThemes.At(e)
		if enabled, ok := s.doc.EvalBool(e.Node, "enabled", t); ok && !enabled {
			return
		}
		q = nodeXform(s.doc, e, b, t).invert(q)
		if !(q.X >= b.X && q.X <= b.X+b.W && q.Y >= b.Y && q.Y <= b.Y+b.H) {
			return
		}
		if s.enter != "" {
			inside := false
			for cur := e; cur != nil; cur = cur.Parent {
				if s.pathOf(cur) == s.enter {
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
	for i := len(s.roots) - 1; i >= 0; i-- {
		visit(s.roots[i], p)
	}
	return best
}

// selBox unions selected boxes (document space).
func (s *session) selBox() (pen.Rect, bool) {
	var u pen.Rect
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

func union(a, b pen.Rect) pen.Rect {
	x0, y0 := min(a.X, b.X), min(a.Y, b.Y)
	x1, y1 := max(a.X+a.W, b.X+b.W), max(a.Y+a.H, b.Y+b.H)
	return pen.Rect{X: x0, Y: y0, W: x1 - x0, H: y1 - y0}
}

// ---------- mutation helpers ----------

// refOwner finds the document ref node whose subtree contains e, and
// the descendant path below it; nil when e is plain document content.
func (s *session) refOwner(e *pen.Expanded) (*pen.Node, string) {
	// the innermost expanded ancestor that is itself an instance root
	var root *pen.Expanded
	for cur := e; cur != nil; cur = cur.Parent {
		if cur.Ref != nil && cur.Node.ID == cur.Ref.ID {
			root = cur
		}
	}
	if root == nil {
		return nil, ""
	}
	if root == e {
		return e.Ref, ""
	}
	var segs []string
	var chain []*pen.Expanded
	for cur := e; cur != nil && cur != root; cur = cur.Parent {
		chain = append(chain, cur)
	}
	for i := len(chain) - 1; i >= 0; i-- {
		segs = append(segs, chain[i].Source.ID)
	}
	return root.Ref, strings.Join(segs, "/")
}

// setProp writes a property on the document node backing e, going
// through the ref's descendants map when e is inside an instance.
func (s *session) setProp(e *pen.Expanded, key string, v any) {
	if ref, path := s.refOwner(e); ref != nil {
		if path == "" {
			ref.Set(key, v)
		} else {
			s.setDescendant(ref, path, key, v)
		}
		return
	}
	e.Node.Set(key, v)
}

// setDescendant merges key:v into ref's descendants[path] spec.
func (s *session) setDescendant(ref *pen.Node, path, key string, v any) {
	desc, _ := ref.Props["descendants"]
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
func (s *session) docNode(e *pen.Expanded) *pen.Node {
	if ref, path := s.refOwner(e); ref != nil {
		if path == "" {
			return ref
		}
		return nil
	}
	return e.Node
}

// ---------- gestures ----------

func (s *session) press(pt P, ev ui.InputEvent) {
	dp := s.toDoc(pt)
	if s.spaceDown {
		s.drag = &gesture{kind: "pan", screen: pt}
		return
	}
	if s.zoomDown {
		s.drag = &gesture{kind: "zoom", start: dp, last: dp}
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
	if s.pressComments(pt) {
		return
	}
	switch s.tool {
	case toolHand:
		s.drag = &gesture{kind: "pan", screen: pt}
		return
	case toolSelect, toolScale:
		if s.beginFillDrag(pt) {
			return
		}
		h := s.handleAt(pt)
		if h >= 8 && s.tool == toolSelect {
			s.beginRotate(pt)
			return
		}
		if h >= 0 && h < 8 && s.tool == toolScale {
			s.beginScale(h)
			return
		}
		if h >= 0 && s.tool == toolSelect {
			g := &gesture{kind: "resize", handle: h, start: dp, baseBox: map[string]pen.Rect{}, basePos: map[string]P{}}
			for _, e := range s.selectionNodes() {
				if b, ok := s.boxes[e]; ok {
					g.baseBox[s.pathOf(e)] = b
				}
			}
			if e, c, ok := s.orientedSelection(); ok {
				g.oriented = &orientedResize{id: s.pathOf(e), ancestors: c[:len(c)-1], own: c[len(c)-1]}
			}
			s.ws.BeginGesture()
			s.drag = g
			return
		}
		if s.tool == toolSelect && s.beginSpacingDrag(pt) {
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
				case e.Node.Type == "text" || e.Node.Type == "note":
					s.startTextEdit(e)
				case e.Node.Type == "path":
					s.enterPathEdit(e)
				default:
					s.enterNode(e)
				}
				return
			}
			// A press on the content of a selected container may still drag
			// the container; the content is selected on release instead.
			drill := ""
			// A press on a member of a multi-selection drags the whole group;
			// it narrows to that member on release.
			plain := ev.Mods&(ui.Shift|ui.Alt|ui.Cmd) == 0
			if plain && (s.insideSelection(e) || len(s.sel) > 1 && slices.Contains(s.sel, s.pathOf(e))) {
				drill = s.pathOf(e)
			} else {
				s.clickSelect(e, ev.Mods&ui.Shift != 0)
			}
			if ev.Mods&ui.Alt != 0 {
				// ⌥+drag drags off a duplicate.
				s.duplicate()
			}
			g := &gesture{kind: "press", start: dp, additive: ev.Mods&ui.Shift != 0, drill: drill,
				basePos: map[string]P{}, baseBox: map[string]pen.Rect{}}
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
		// A press outside the entered container leaves it.
		s.enter = ""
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

func (s *session) clickSelect(e *pen.Expanded, additive bool) {
	id := s.pathOf(e)
	s.reveal = id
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

func (s *session) enterNode(e *pen.Expanded) {
	if len(e.Children) == 0 {
		s.sel = []string{s.pathOf(e)}
		return
	}
	s.enter = s.pathOf(e)
	s.sel = []string{s.enter}
	s.status = "Entered " + e.Node.Label() + " — Esc to exit"
}

func (s *session) exitEnter() {
	if s.enter == "" {
		return
	}
	s.sel = []string{s.enter}
	s.enter = ""
}

// orientedSelection is the lone selected node, when the select tool shows
// it with handles that follow its drawn shape because rotation or flips
// (its own or an ancestor's) move it away from its layout box.
func (s *session) orientedSelection() (*pen.Expanded, xchain, bool) {
	nodes := s.selectionNodes()
	if s.tool != toolSelect || len(nodes) != 1 {
		return nil, nil, false
	}
	c := s.xchainOf(nodes[0])
	return nodes[0], c, !c.identity()
}

// handlePoints are the eight handle positions in screen space, clockwise
// from the top-left corner: on the drawn shape of a lone rotated node,
// otherwise on the union box. Drawing and hit testing both read them.
func (s *session) handlePoints() ([8]P, bool) {
	if e, c, ok := s.orientedSelection(); ok {
		h := quadHandles(c.quad(s.boxes[e]))
		for i := range h {
			h[i] = s.toScreen(h[i])
		}
		return h, true
	}
	b, ok := s.selBox()
	if !ok {
		return [8]P{}, false
	}
	var h [8]P
	for i := range h {
		h[i] = s.toScreen(boxHandle(b, i))
	}
	return h, true
}

func (s *session) handleAt(pt P) int {
	handles, ok := s.handlePoints()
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

// dragMove advances the gesture; pt is screen space.
func (s *session) dragMove(pt P, ev ui.InputEvent) {
	g := s.drag
	if g == nil {
		return
	}
	dp := s.toDoc(pt)
	g.guides = nil
	g.spacing = nil
	switch g.kind {
	case "pan":
		s.panX += pt.X - g.screen.X
		s.panY += pt.Y - g.screen.Y
		g.screen = pt
	case "press":
		dx, dy := dp.X-g.start.X, dp.Y-g.start.Y
		if !g.moved && math.Hypot(dx*s.zoom, dy*s.zoom) > 3 {
			g.drill = "" // a drag, not a click
			if s.startReorder(g) {
				g.moved = true
				s.updateReorder(g, dp)
				break
			}
			if s.dropFlowChildren(g) {
				g.moved, g.pinned = true, true
				break
			}
			g.moved = true
			g.kind = "move"
			s.ws.BeginGesture()
		}
		if g.moved && !g.pinned {
			s.applyMove(g, dx, dy, ev.Mods&ui.Shift != 0)
		}
	case "move":
		dx, dy := dp.X-g.start.X, dp.Y-g.start.Y
		s.applyMove(g, dx, dy, ev.Mods&ui.Shift != 0)
	case "reorder":
		s.updateReorder(g, dp)
	case "resize":
		g.moved = true
		s.applyResize(g, dp, ev.Mods&ui.Shift != 0)
	case "rotate":
		g.moved = true
		s.applyRotate(g, dp, ev.Mods&ui.Shift != 0)
	case "scale":
		g.moved = true
		s.applyScale(g, dp, ev.Mods&ui.Alt != 0)
	case "fill":
		g.moved = true
		s.applyFillDrag(g.fill, pt)
	case "spacing":
		g.moved = true
		s.applySpacingDrag(g, dp, ev.Mods)
	case "marquee":
		g.last = dp
		s.applyMarquee(g)
	case "zoom":
		g.last = dp
	case "draw":
		g.last = dp
		g.drawR = pen.Rect{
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
		x, y := base.X+dx, base.Y+dy
		if !appPrefs.SnapPixel {
			x, y = roundHalf(x), roundHalf(y)
		}
		s.moveTo(e, x, y, b)
	}
}

// inFlow reports whether e is placed by its parent's auto layout, where x and
// y have no effect.
func (s *session) inFlow(e *pen.Expanded) bool {
	if e.Parent == nil || e.Parent.Node.Type != "frame" {
		return false
	}
	lay, _ := s.doc.EvalStr(e.Parent.Node, "layout", s.themeOf(e.Parent))
	if lay == "none" {
		return false
	}
	pos, _ := s.doc.EvalStr(e.Node, "layoutPosition", s.themeOf(e))
	return pos != "absolute"
}

// startReorder turns a press on a lone auto-layout child into a reorder drag.
func (s *session) startReorder(g *gesture) bool {
	sel := s.selectionNodes()
	if len(sel) != 1 || !s.inFlow(sel[0]) || s.docNode(sel[0]) == nil {
		return false
	}
	g.kind, g.flow = "reorder", sel[0]
	return true
}

// updateReorder finds where the dragged layer would land among its in-flow
// siblings by comparing the pointer with their midpoints along the parent's
// main axis, and places the insertion line in that gap.
func (s *session) updateReorder(g *gesture, dp P) {
	e, parent := g.flow, g.flow.Parent
	lay, _ := s.doc.EvalStr(parent.Node, "layout", s.themeOf(parent))
	g.flowVert = lay == "vertical"
	axis := func(r pen.Rect) (lo, hi float64) {
		if g.flowVert {
			return r.Y, r.Y + r.H
		}
		return r.X, r.X + r.W
	}
	ptr := dp.X
	if g.flowVert {
		ptr = dp.Y
	}
	own := s.docNode(e).Index()
	gap, _ := axis(s.boxes[e])
	// Land after the previous in-flow sibling, so hidden and absolute layers
	// between neighbours do not make an unchanged position look like a move.
	slot, prevEnd, found, placed := own, 0.0, false, false
	for _, sib := range parent.Children {
		b, ok := s.boxes[sib]
		if sib == e || !ok || !s.inFlow(sib) {
			continue
		}
		if on, ok := s.doc.EvalBool(sib.Node, "enabled", s.themeOf(sib)); ok && !on {
			continue
		}
		lo, hi := axis(b)
		idx := s.docNode(sib).Index()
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
	pb := s.boxes[parent]
	g.flowLine = pen.Rect{X: pb.X, Y: gap, W: pb.W}
	if !g.flowVert {
		g.flowLine = pen.Rect{X: gap, Y: pb.Y, H: pb.H}
	}
}

func (s *session) finishReorder(g *gesture) {
	n := s.docNode(g.flow)
	if g.flowTo == n.Index() {
		return
	}
	if err := s.ws.MoveNode(n, n.Parent(), g.flowTo, "Reorder"); err != nil {
		s.status = err.Error()
	}
}

// dropFlowChildren takes layers that auto layout places out of a starting
// move, and reports whether none are left to move.
func (s *session) dropFlowChildren(g *gesture) bool {
	for id := range g.basePos {
		if e := s.findPath(id); e != nil && s.inFlow(e) {
			delete(g.basePos, id)
			delete(g.baseBox, id)
			s.status = "Auto layout places this layer. Turn on Absolute position to move it freely."
		}
	}
	return len(g.basePos) == 0
}

// moveTo moves e so its box starts at the document-space point x, y.
func (s *session) moveTo(e *pen.Expanded, x, y float64, baseBox pen.Rect) {
	s.ws.EditSimple("Move", func(d *pen.Document) { s.placeAt(e, x, y) })
}

// placeAt is moveTo's write, for callers already inside an edit.
func (s *session) placeAt(e *pen.Expanded, x, y float64) {
	if appPrefs.SnapPixel {
		x, y = math.Round(x), math.Round(y)
	}
	s.setPosition(e, x, y)
}

// setPosition writes a document-space point as e's x and y, which the format
// holds relative to the parent.
func (s *session) setPosition(e *pen.Expanded, x, y float64) {
	if e.Parent != nil {
		if b, ok := s.boxes[e.Parent]; ok {
			x, y = x-b.X, y-b.Y
		}
	}
	s.setProp(e, "x", x)
	s.setProp(e, "y", y)
}

func (s *session) themeOf(e *pen.Expanded) pen.Theme {
	return s.doc.ThemeAt(e)
}

func (s *session) applyResize(g *gesture, dp P, constrain bool) {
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
	s.ws.EditSimple("Resize", func(d *pen.Document) {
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

func unionAll(m map[string]pen.Rect) (pen.Rect, bool) {
	var u pen.Rect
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

func resizeRect(b pen.Rect, h int, dx, dy float64) pen.Rect {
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
	return pen.Rect{X: x0, Y: y0, W: max(1, x1-x0), H: max(1, y1-y0)}
}

func (s *session) applyMarquee(g *gesture) {
	mr := pen.Rect{
		X: min(g.start.X, g.last.X), Y: min(g.start.Y, g.last.Y),
		W: math.Abs(g.last.X - g.start.X),
		H: math.Abs(g.last.Y - g.start.Y),
	}
	if mr.W < 2 && mr.H < 2 {
		return
	}
	list := screensIn(s.roots)
	if s.enter != "" {
		if e := s.findPath(s.enter); e != nil {
			list = e.Children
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
		var hits []*pen.Expanded
		var walk func(list []*pen.Expanded)
		walk = func(list []*pen.Expanded) {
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
			paths[s.pathOf(e)] = true
		}
		for _, e := range hits {
			p := s.pathOf(e)
			ancestor := false
			for cur := e.Parent; cur != nil; cur = cur.Parent {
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
		if !s.drawnOverlaps(c, mr) {
			continue
		}
		if id := s.pathOf(c); !seen[id] {
			seen[id] = true
			sel = append(sel, id)
		}
	}
	s.sel = sel
}

// drawnOverlaps reports whether e as drawn, rotation included, overlaps r.
// Marquee selection takes any node the marquee touches, so a rotated node
// is tested by its rotated outline rather than its layout box.
func (s *session) drawnOverlaps(e *pen.Expanded, r pen.Rect) bool {
	q, ok := s.quadOf(e)
	return ok && quadOverlapsRect(q, r)
}

// ---------- snapping ----------

func (s *session) snapDelta(g *gesture, dx, dy float64) (float64, float64) {
	var moving pen.Rect
	for _, b := range g.baseBox {
		moving = b
	}
	moving.X += dx
	moving.Y += dy
	cx := &snapAxis{tol: 6 / s.zoom}
	cy := &snapAxis{tol: 6 / s.zoom}
	var all []*pen.Expanded
	var gather func(list []*pen.Expanded)
	gather = func(list []*pen.Expanded) {
		for _, e := range list {
			all = append(all, e)
			gather(e.Children)
		}
	}
	gather(s.roots)
	for _, e := range all {
		if _, skip := g.baseBox[s.pathOf(e)]; skip {
			continue
		}
		// skip descendants of a moving node
		skip := false
		for cur := e; cur != nil; cur = cur.Parent {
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
	sibs := s.siblingBoxes(g)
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

// siblingBoxes returns the boxes of the moving node's siblings.
func (s *session) siblingBoxes(g *gesture) []pen.Rect {
	var id string
	for id = range g.baseBox {
	}
	e := s.findPath(id)
	if e == nil {
		return nil
	}
	list := s.roots
	if e.Parent != nil {
		list = e.Parent.Children
	}
	var out []pen.Rect
	for _, sib := range list {
		if sib == e {
			continue
		}
		if b, ok := s.boxes[sib]; ok {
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

// ---------- drop ----------

func (s *session) drop(pt P, ev ui.InputEvent) {
	g := s.drag
	s.drag = nil
	if g == nil {
		return
	}
	if !g.pinned {
		s.status = ""
	}
	switch g.kind {
	case "move", "resize", "rotate", "scale", "fill", "spacing":
		s.ws.EndGesture()
	case "ptmove", "hmove":
		s.ws.EndGesture()
		s.writeBackPoints("Edit path")
	case "reorder":
		s.finishReorder(g)
	case "press":
		if !g.moved && g.drill != "" {
			s.sel = []string{g.drill}
			s.reveal = g.drill
		}
	case "draw":
		s.finishDraw(g)
	case "zoom":
		s.finishZoom(g, pt, ev.Mods&ui.Alt != 0)
	}
	g.guides = nil
	g.spacing = nil
}

// finishZoom zooms in or out at pt for a click, or fits the dragged region
// to the view. A drag under 4 screen px on either axis counts as a click.
func (s *session) finishZoom(g *gesture, pt P, out bool) {
	r := pen.Rect{
		X: min(g.start.X, g.last.X), Y: min(g.start.Y, g.last.Y),
		W: math.Abs(g.last.X - g.start.X), H: math.Abs(g.last.Y - g.start.Y),
	}
	switch {
	case out:
		s.zoomAt(pt, 0.5)
	case r.W*s.zoom < 4 || r.H*s.zoom < 4:
		s.zoomAt(pt, 2)
	default:
		s.fitRect(r, s.viewW, s.viewH)
	}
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
	var created *pen.Node
	err := s.ws.Edit("Draw", func(d *pen.Document) error {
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
func (s *session) drawParent() *pen.Node {
	if s.enter != "" {
		if e := s.findPath(s.enter); e != nil && isContainer(e.Node) {
			return e.Node
		}
	}
	return nil
}

// isContainer reports whether the node type holds children.
func isContainer(n *pen.Node) bool {
	return n.Type == "frame" || n.Type == "group" || n.Type == "ref"
}

func (s *session) newShape(d *pen.Document, r pen.Rect, clicked bool) *pen.Node {
	mk := func(t string, props map[string]any) *pen.Node {
		n := &pen.Node{Type: t, ID: d.NewID(t), Props: props}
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
	if s.textHotkey(ev) {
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
	case cmd && ev.Key == ui.KeyC && shift && !alt:
		s.copyAsPNG()
		return true
	case cmd && ev.Key == ui.KeyC && alt && !shift:
		s.copyAsHTML()
		return true
	case !cmd && alt && !shift && ev.Key == ui.KeyR:
		s.copyAsReact(htmlReact)
		return true
	case !cmd && alt && !shift && ev.Key == ui.KeyT:
		s.copyAsReact(htmlReactTailwind)
		return true
	case cmd && ev.Key == ui.KeyC && !alt && !shift:
		s.copySelection(false)
		return true
	case cmd && ev.Key == ui.KeyX && !alt:
		s.copySelection(true)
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
		case s.fillFocus.crop:
			s.fillFocus.crop = false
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
		if s.fillFocus.crop {
			s.fillFocus.crop = false
			return true
		}
		if len(s.penPts) > 0 {
			s.commitPen()
			s.tool = toolSelect
			return true
		}
		if s.pathEdit != "" {
			s.exitPathEdit()
			return true
		}
		if shift {
			return s.selectParents()
		}
		return s.selectChildren()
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
		if !s.reorderInFlow(dx, dy) {
			s.nudge(dx, dy)
		}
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

// selectChildren is Enter: edit a lone text or path, else select the children
// of the selected containers.
func (s *session) selectChildren() bool {
	sel := s.selectionNodes()
	if len(sel) == 1 {
		switch sel[0].Node.Type {
		case "text", "note":
			s.startTextEdit(sel[0])
			return true
		case "path":
			s.enterPathEdit(sel[0])
			return true
		}
	}
	var kids []string
	for _, e := range sel {
		for _, k := range e.Children {
			kids = append(kids, s.pathOf(k))
		}
	}
	if len(kids) == 0 {
		return false
	}
	s.sel = kids
	s.reveal = kids[0]
	return true
}

// selectParents is Shift+Enter: select the parents of the selected layers.
func (s *session) selectParents() bool {
	var parents []string
	for _, e := range s.selectionNodes() {
		if e.Parent == nil {
			return false
		}
		if id := s.pathOf(e.Parent); !slices.Contains(parents, id) {
			parents = append(parents, id)
		}
	}
	if len(parents) == 0 {
		return false
	}
	s.sel = parents
	s.reveal = parents[0]
	return true
}

// reorderInFlow turns an arrow key on a lone auto-layout child into a swap
// with its neighbour along the layout's axis, and reports whether it did.
func (s *session) reorderInFlow(dx, dy float64) bool {
	sel := s.selectionNodes()
	if len(sel) != 1 || !s.inFlow(sel[0]) {
		return false
	}
	lay, _ := s.doc.EvalStr(sel[0].Parent.Node, "layout", s.themeOf(sel[0].Parent))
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

func (s *session) nudge(dx, dy float64) {
	sel := s.selectionNodes()
	if len(sel) == 0 {
		return
	}
	s.ws.EditSimple("Nudge", func(d *pen.Document) {
		for _, e := range sel {
			b, ok := s.boxes[e]
			if !ok || s.inFlow(e) {
				continue
			}
			s.placeAt(e, b.X+dx, b.Y+dy)
		}
	})
}

func (s *session) deleteSelection() {
	var nodes []*pen.Node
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
	var docNodes []*pen.Node
	for _, e := range sel {
		if n := s.docNode(e); n != nil {
			docNodes = append(docNodes, n)
		}
	}
	if len(docNodes) == 0 {
		return
	}
	var created []*pen.Node
	s.ws.EditSimple("Duplicate", func(d *pen.Document) {
		for _, n := range docNodes {
			parent := n.Parent()
			idx := n.Index() + 1
			var cp *pen.Node
			if n.Reusable() {
				// duplicating an origin creates an instance, not a copy
				// of the component (COMP-01).
				cp = &pen.Node{Type: "ref", Props: map[string]any{"ref": n.ID}}
				if x, ok := n.Num("x"); ok {
					cp.Set("x", x+12)
				}
				if y, ok := n.Num("y"); ok {
					cp.Set("y", y+12)
				}
				cp.ID = d.NewID("ref")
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
func reID(d *pen.Document, n *pen.Node) {
	used := map[string]bool{}
	d.EachNode(func(x *pen.Node) bool { used[x.ID] = true; return true })
	var walk func(c *pen.Node)
	i := 1
	walk = func(c *pen.Node) {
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
	var nodes []*pen.Node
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
	var nodes []*pen.Node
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
	s.ws.EditSimple("Reorder", func(d *pen.Document) {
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
	var nodes []*pen.Node
	for _, e := range sel {
		if n := s.docNode(e); n != nil {
			nodes = append(nodes, n)
		}
	}
	if len(nodes) == 0 {
		s.status = "Select layers to make a component"
		return
	}
	var target *pen.Node
	if len(nodes) == 1 {
		target = nodes[0]
		s.ws.EditSimple("Create component", func(d *pen.Document) {
			target.Set("reusable", true)
		})
		return
	}
	g, err := s.ws.Group(nodes, "Create component")
	if err != nil {
		s.status = err.Error()
		return
	}
	s.ws.EditSimple("Create component", func(d *pen.Document) {
		g.Set("reusable", true)
	})
	s.refresh()
	if e := s.findPath(g.ID); e != nil {
		s.sel = []string{s.pathOf(e)}
	}
}

// insertInstance places a ref to a component.
func (s *session) insertInstance(comp *pen.Node, at P) {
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
		var target *pen.Expanded
		var visit func(list []*pen.Expanded)
		visit = func(list []*pen.Expanded) {
			for _, x := range list {
				if x.Source == origin {
					target = x
					return
				}
				visit(x.Children)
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
func (s *session) slotTarget(e *pen.Expanded) (*pen.Node, string, bool) {
	if e == nil || len(e.Children) > 0 {
		return nil, "", false
	}
	if e.Node.Type != "frame" && e.Node.Type != "group" {
		return nil, "", false
	}
	ref, path := s.refOwner(e)
	if ref == nil || path == "" {
		return nil, "", false
	}
	return ref, path, true
}

// insertIntoSlot puts an instance of the component with the given id, which
// may be library-qualified, into the selected slot via a children-list
// replacement on the owning ref.
func (s *session) insertIntoSlot(compID string) {
	for _, e := range s.selectionNodes() {
		ref, path, ok := s.slotTarget(e)
		if !ok {
			continue
		}
		s.ws.EditSimple("Insert into slot", func(d *pen.Document) {
			s.setDescendant(ref, path, "children", []any{map[string]any{
				"type": "ref", "ref": compID,
				"id": d.NewID("ref"),
				"x":  0.0, "y": 0.0,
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
	err := s.ws.Edit("Paste into slot", func(d *pen.Document) error {
		var kids []any
		for _, rawN := range p.Nodes {
			n, err := pen.ParseNode(rawN)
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
	var u pen.Rect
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

func (s *session) fitRect(u pen.Rect, viewW, viewH float64) {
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
	var walk func(list []*pen.Expanded)
	walk = func(list []*pen.Expanded) {
		for _, e := range list {
			p := s.pathOf(e)
			all = append(all, p)
			walk(e.Children)
		}
	}
	walk(s.roots)
	for i, p := range all {
		order[p] = i
	}
	sort.Slice(s.sel, func(i, j int) bool { return order[s.sel[i]] < order[s.sel[j]] })
}
