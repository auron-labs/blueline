// Package session is the state of one open design and the operations on it
// that need no window: layout, selection, images, fonts, comments, agent
// marks, path operations, imports and exports. A tool call, the command line
// and a window's canvas all work through it.
package session

import (
	"blueline/internal/ble"
	"blueline/internal/icons"
	"blueline/internal/render"
	"errors"
	"fmt"
	"runtime"
	"slices"
	"strings"

	"github.com/auron-labs/mygo/framework/errorreport"
	"golang.org/x/sync/errgroup"
)

// Tool is the canvas tool in use. A headless session always has ToolSelect.
type Tool int

// Session is the state of one open design that a tool call needs: the
// document, its layout, the selection and what the agent has touched. It has
// no window; the editor's canvas adds one.
type Session struct {
	WS           *ble.Workspace
	Doc          *ble.Document
	images       *render.ImageCache
	extents      *render.Extents  // for renders of the whole layout
	Save         func() error     // writes the document to its file; ErrNoFile without one
	Redraw       func()           // asks for a redraw; does nothing without a window
	AfterEdit    func()           // runs after every committed edit, once the layout is invalidated
	AfterReload  func()           // runs after the libraries are read again
	LibraryError string           // why the last library reload failed, "" if it did not
	missingFonts []MissingFontUse // gathered with the layout
	fontUses     []ble.FontUse
	iconifyIcons []string          // canonical Iconify names gathered with the layout
	fontFiles    map[string]string // family of each font file tried, by path; "" if it failed

	Sel   []string // expanded paths, paint order
	Enter string   // expanded path of container whose interior is selectable
	Tool  Tool

	Status string
	// RevealSelection asks the window to bring the selection into view; it
	// clears the flag when it has. Set by edits that add content away from
	// the current view.
	RevealSelection bool
	// HTMLFiles exports HTML images into an assets folder instead of embedding them.
	HTMLFiles bool

	// meas sizes text in layouts: an estimate until the window paints, then
	// the canvas's own. laid is the document laid out with it, nil once
	// stale; read it through layout.
	meas    ble.Measurer
	laid    *ble.LaidOut
	laidRev uint64
	// reuse is the layout before the edits since, and edited the top-level
	// layers they touched: the next layout lays out only those again. reuse
	// is nil when anything else may have changed.
	reuse   *ble.LaidOut
	edited  map[*ble.Node]bool
	derived documentChecks
	// findings is the memory of the last derived.findings, for the next.
	findings []ble.Finding
	// layerChecks holds each top-level layer's own share of derived, kept
	// while edits leave the layer alone.
	layerChecks map[*ble.Node]*layerChecks
	// marks is what the last layout gathered from each top-level layer; a
	// layer the next layout keeps keeps its Expanded and so its marks.
	marks map[*ble.Expanded]*layerMarks
	// layoutGen counts invalidations; the painted scene is valid for one value.
	// relaidGen counts those that lay everything out anew (InvalidateLayout).
	layoutGen uint64
	relaidGen uint64
	// touched is how the edits since the last of those changed each node they
	// changed, and wholeGen the generation of the last edit that did more
	// than change properties (TouchedSince).
	touched  map[*ble.Node]touchGens
	wholeGen uint64

	// pruned holds stored images deleted from disk, by file name, until an
	// undo or redo needs them again.
	pruned map[string][]byte

	// agentMarks are layers an agent tool call just read or changed; see
	// agent_marks.go. agentResolved caches their layers for agentResolvedGen.
	agentMarks       []AgentMark
	agentResolved    []*ble.Expanded
	agentResolvedGen uint64
	agentWrites      []string // layers agents changed since TakeAgentWrites
	commentIndex     commentIndex
	// components and slots (empty slot frames) are the nodes the canvas marks, gathered with the
	// layout so painting does not walk the whole tree.
	components []*ble.Expanded
	slots      []*ble.Expanded
}

// ErrNoFile is the Save result of a session whose document was never read
// from or written to a file.
var ErrNoFile = errors.New("the design has no file")

// New returns a session over doc, laid out but not yet measured.
func New(doc *ble.Document) *Session {
	s := &Session{
		WS: ble.NewWorkspace(doc), Doc: doc, images: render.NewImageCache(), extents: render.NewExtents(),
		Tool: ToolSelect, meas: ble.EstimateMeasurer{},
		Save: func() error { return ErrNoFile }, Redraw: func() {}, AfterEdit: func() {}, AfterReload: func() {},
		fontFiles: map[string]string{},
	}
	s.InvalidateLayout()
	s.WS.OnChange = func() {
		s.invalidateEdited()
		s.DropStaleViews()
		s.AfterEdit()
	}
	// An edit that changed nothing leaves the layout as good as it was: the
	// revision it moved on is not a change to lay out for.
	s.WS.OnUnchanged = func(before uint64) {
		if s.laidRev == before {
			s.laidRev = s.Doc.Revision()
		}
	}
	s.WS.OnRestore = func() {
		s.InvalidateLayout()
		s.DropStaleViews()
	}
	s.WS.OnHistoryStep = s.restorePruned
	s.LoadDocumentFonts()
	s.WS.OnHistoryError = func(err error) {
		errorreport.Capture(err, "New", "session")
		s.Status = err.Error()
	}
	return s
}

// InvalidateLayout marks the layout stale: the next layout call recomputes
// it. Workspace changes do this themselves; call it after any other change
// that affects layout, such as the theme override or reloaded libraries.
func (s *Session) InvalidateLayout() {
	s.laid, s.reuse, s.edited = nil, nil, nil
	s.derived = documentChecks{}
	clear(s.layerChecks)
	clear(s.touched)
	s.layoutGen++
	s.relaidGen++
}

// touchGens are the layout generations of the last edits that moved a node
// and that changed it otherwise, 0 for none.
type touchGens struct{ moved, changed uint64 }

// TouchedSince is how the edits since the layout of generation gen changed
// the properties of each node they changed. It reports false when one of them
// did more than that, so that what changed cannot be told node by node: nodes
// came, went or changed places. It holds between two layouts with one
// RelaidGen.
func (s *Session) TouchedSince(gen uint64) (map[*ble.Node]ble.Touch, bool) {
	if s.wholeGen > gen {
		return nil, false
	}
	nodes := map[*ble.Node]ble.Touch{}
	for n, at := range s.touched {
		var how ble.Touch
		if at.moved > gen {
			how |= ble.TouchMoved
		}
		if at.changed > gen {
			how |= ble.TouchChanged
		}
		if how != 0 {
			nodes[n] = how
		}
	}
	return nodes, true
}

// DropStaleViews forgets the previews of screens that have no breakpoints left.
func (s *Session) DropStaleViews() {
	for id := range s.Doc.FrameViewports {
		if len(s.Doc.Breakpoints(id)) == 0 {
			delete(s.Doc.FrameViewports, id)
			s.InvalidateLayout()
		}
	}
}

// SetAsidePreviews lays the screens out as the document saves them, without the
// breakpoints being previewed, until restore is called.
func (s *Session) SetAsidePreviews() (restore func()) {
	shown := s.Doc.FrameViewports
	if len(shown) == 0 {
		return func() {}
	}
	s.Doc.FrameViewports = nil
	s.InvalidateLayout()
	return func() {
		s.Doc.FrameViewports = shown
		s.InvalidateLayout()
		s.DropStaleViews()
	}
}

// invalidateEdited marks stale what the workspace's last change touched, so
// that an edit to one screen does not lay out and check every other again.
func (s *Session) invalidateEdited() {
	layers, all := s.WS.EditedLayers()
	if all || (s.laid == nil && s.reuse == nil) {
		s.InvalidateLayout()
		return
	}
	if s.laid != nil {
		s.reuse, s.edited = s.laid, map[*ble.Node]bool{}
	}
	for _, n := range layers {
		s.edited[n] = true
		// A layer that only moved is checked as it was: its findings and
		// binding errors do not depend on where it is.
		if !s.WS.MovedOnly(n) {
			delete(s.layerChecks, n)
		}
	}
	// A design system's own components are what the binding check finds
	// detached copies of, in any layer.
	if s.WS.EditedComponents() && s.Doc.DesignSystem() != nil {
		for _, c := range s.layerChecks {
			c.bindingsSet = false
		}
	}
	// EditedLayers omits removed layers; drop their checks too.
	live := make(map[*ble.Node]bool, len(s.Doc.Children))
	for _, n := range s.Doc.Children {
		live[n] = true
	}
	for n := range s.layerChecks {
		if !live[n] {
			delete(s.layerChecks, n)
		}
	}
	s.laid = nil
	s.derived = documentChecks{}
	// The pending layout accounts for this change.
	s.laidRev = s.Doc.Revision()
	s.layoutGen++
	nodes, whole := s.WS.Touched()
	if whole {
		s.wholeGen = s.layoutGen
	}
	if s.touched == nil {
		s.touched = map[*ble.Node]touchGens{}
	}
	for n, how := range nodes {
		at := s.touched[n]
		if how&ble.TouchMoved != 0 {
			at.moved = s.layoutGen
		}
		if how&ble.TouchChanged != 0 {
			at.changed = s.layoutGen
		}
		s.touched[n] = at
	}
}

// Layout is the document laid out as it now stands, recomputed if it changed.
// Selection, hover and enter drop whatever the new Layout no longer has.
func (s *Session) Layout() *ble.LaidOut {
	if s.laid != nil {
		return s.laid
	}
	laid := s.Doc.Relayout(s.meas, s.reuse, s.edited)
	s.laid, s.laidRev = laid, s.Doc.Revision()
	s.reuse, s.edited = nil, nil
	s.components, s.slots = s.components[:0], s.slots[:0]
	var fonts []ble.FontUse
	var iconify []string
	marks := make(map[*ble.Expanded]*layerMarks, len(laid.Shown()))
	// The other copies of a screen shown at all its sizes can use fonts and
	// icons of their own, but hold no further components or slots.
	for _, r := range laid.Shown() {
		m, ok := s.marks[r]
		if !ok {
			m = s.gatherMarks(r)
		}
		marks[r] = m
		if !laid.Beside(r) {
			s.components = append(s.components, m.components...)
			s.slots = append(s.slots, m.slots...)
		}
		fonts = append(fonts, m.fonts...)
		for _, name := range m.iconify {
			if !slices.Contains(iconify, name) {
				iconify = append(iconify, name)
			}
		}
	}
	s.marks = marks
	s.fontUses = ble.MergeFontUses(fonts)
	s.missingFonts = missingFontsIn(s.fontUses)
	s.iconifyIcons = iconify
	var keep []string
	for _, id := range s.Sel {
		if laid.ByPath(id) != nil || s.Doc.Section(id) != nil {
			keep = append(keep, id)
		}
	}
	s.Sel = keep
	if s.Enter != "" && laid.ByPath(s.Enter) == nil {
		s.Enter = ""
	}
	return laid
}

// layerMarks is what Layout gathers from one top-level layer: its
// components, its empty slots, its linked layers, the fonts its text asks for
// and the Iconify names of the icons its expanded tree uses.
type layerMarks struct {
	components, slots []*ble.Expanded
	links             []*ble.Expanded // without those an instance takes from its component
	fonts             []ble.FontUse
	icons             []layerIcon
	iconify           []string
	// overflow is the layer's overflow findings, once overflowSet.
	overflow    []ble.Finding
	overflowSet bool
}

// layerIcon is an icon layer and the icon its properties name.
type layerIcon struct {
	layer         *ble.Expanded
	library, name string
}

func (s *Session) gatherMarks(root *ble.Expanded) *layerMarks {
	themes := s.Doc.NewThemeCache()
	m := &layerMarks{fonts: s.Doc.ExpandedFontUses(root)}
	var walk func(e *ble.Expanded)
	walk = func(e *ble.Expanded) {
		if e.Node.Type == "icon" {
			theme := themes.At(e)
			library, name := render.IconName(s.Doc, e.Node, theme)
			m.icons = append(m.icons, layerIcon{e, library, name})
			if ref, problem := icons.Resolve(library, name); problem == "" && !slices.Contains(m.iconify, ref.Name()) {
				m.iconify = append(m.iconify, ref.Name())
			}
		}
		if e.Node.Reusable() {
			m.components = append(m.components, e)
		}
		if _, ok := SlotSuggestions(e); ok && len(e.Children) == 0 {
			m.slots = append(m.slots, e)
		}
		if link, ok := e.Node.Link(); ok {
			inherited := false
			if e.Ref != nil {
				from, has := e.Source.Link()
				inherited = has && from == link
			}
			if !inherited {
				m.links = append(m.links, e)
			}
		}
		for _, k := range e.Children {
			walk(k)
		}
	}
	walk(root)
	return m
}

// documentChecks holds whole-document results the panels read every frame.
// InvalidateLayout and invalidateEdited clear them, so they are recomputed once
// per document change instead of once per frame.
type documentChecks struct {
	findings    []ble.Finding
	findingsSet bool
	errors      []string
	errorsSet   bool
}

// layerChecks are one top-level layer's findings, by kind so that they merge
// in CheckFindings' order, and its binding errors.
type layerChecks struct {
	bindings, quality       []ble.Finding
	bindingsSet, qualitySet bool
	errors                  []string
	errorsSet               bool
	// bound counts the values bound to the library boundTo.
	bound    int
	boundTo  string
	boundSet bool
}

func (s *Session) layerCheck(n *ble.Node) *layerChecks {
	if s.layerChecks == nil {
		s.layerChecks = map[*ble.Node]*layerChecks{}
	}
	c, ok := s.layerChecks[n]
	if !ok {
		c = &layerChecks{}
		s.layerChecks[n] = c
	}
	return c
}

// BindingErrors lists the design-system binding problems of the laid-out
// document, computed once per layout.
func (s *Session) BindingErrors() []string {
	if !s.derived.errorsSet {
		laid := s.Layout()
		var errors []string
		seen := map[string]bool{}
		add := func(messages []string) {
			for _, m := range messages {
				if !seen[m] {
					seen[m] = true
					errors = append(errors, m)
				}
			}
		}
		layers := make([]*layerChecks, len(laid.Roots))
		var unread []int
		for i, n := range laid.Layers() {
			layers[i] = s.layerCheck(n)
			if !layers[i].errorsSet {
				unread = append(unread, i)
			}
		}
		// Opening a design reads every layer at once.
		parallelFor(len(unread), func(j int) {
			i := unread[j]
			layers[i].errors, layers[i].errorsSet = s.Doc.LayerBindingErrors(laid.Roots[i]), true
		})
		for _, c := range layers {
			add(c.errors)
		}
		add(s.Doc.VariableBindingErrors())
		s.derived.errors, s.derived.errorsSet = errors, true
	}
	return s.derived.errors
}

// BoundValues is Document.BoundValues, counting again only the layers edited
// since it was last asked.
func (s *Session) BoundValues(alias string) int {
	n := s.Doc.BoundVariables(alias)
	for _, layer := range s.Doc.Children {
		c := s.layerCheck(layer)
		if !c.boundSet || c.boundTo != alias {
			c.bound, c.boundTo, c.boundSet = layer.BoundValues(alias), alias, true
		}
		n += c.bound
	}
	return n
}

// FindPath returns the laid-out layer with the given path, or nil.
func (s *Session) FindPath(path string) *ble.Expanded { return s.Layout().ByPath(path) }

// SelectionNodes returns the laid-out layers the session has selected.
func (s *Session) SelectionNodes() []*ble.Expanded {
	var out []*ble.Expanded
	for _, id := range s.Sel {
		if e := s.FindPath(id); e != nil {
			out = append(out, e)
		}
	}
	return out
}

// SelectedSection returns the section that is selected, or nil. A section is
// not laid out, so SelectionNodes never includes it; it is selected alone.
func (s *Session) SelectedSection() *ble.Node {
	if len(s.Sel) != 1 {
		return nil
	}
	return s.Doc.Section(s.Sel[0])
}

// SelBox returns the union of the selection's boxes and whether it is
// non-empty.
func (s *Session) SelBox() (ble.Rect, bool) {
	var rects []ble.Rect
	for _, e := range s.SelectionNodes() {
		if b, ok := s.Layout().Boxes.Get(e); ok {
			rects = append(rects, b)
		}
	}
	return ble.UnionAll(rects...)
}

// DocNode returns the document node for e when it is one (no instance
// in between).
func (s *Session) DocNode(e *ble.Expanded) *ble.Node {
	if ref, path := e.InstanceOwner(); ref != nil {
		if path == "" {
			return ref
		}
		return nil
	}
	return e.Writable()
}

// SelectedDocNodes are the document nodes of the selected layers, in
// selection order. A selected instance counts as a whole; a layer inside an
// instance has no node of its own and is left out.
func (s *Session) SelectedDocNodes() []*ble.Node {
	var nodes []*ble.Node
	for _, e := range s.SelectionNodes() {
		if n := s.DocNode(e); n != nil {
			nodes = append(nodes, n)
		}
	}
	return nodes
}

// DrawParent is the container a drawn node lands in (the entered
// container, else the canvas root).
func (s *Session) DrawParent() *ble.Node {
	if s.Enter != "" {
		if e := s.FindPath(s.Enter); e != nil && IsContainer(e.Node) {
			return e.Writable()
		}
	}
	return nil
}

// IsContainer reports whether n can hold children in the editor.
func IsContainer(n *ble.Node) bool {
	return n.Type == "frame" || n.Type == "group" || n.Type == "ref"
}

// Canvas tools.
const (
	ToolSelect Tool = iota
	ToolHand
	ToolFrame
	ToolRect
	ToolEllipse
	ToolText
	ToolNote
	ToolLine
	ToolPen
	ToolPolygon
	ToolIcon
	ToolScale
	ToolComment
	ToolSection
)

// SelectByID selects the layers with these ids (a node id or a path of ids
// from the top level), in the order given.
func (s *Session) SelectByID(ids []string) error {
	s.Sel = nil
	laid := s.Layout()
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if s.Doc.Section(id) != nil {
			s.Sel = append(s.Sel, id)
			continue
		}
		e := laid.Find(id)
		if e == nil {
			return fmt.Errorf("no layer %q", id)
		}
		s.Sel = append(s.Sel, e.Path())
	}
	return nil
}

// UseMeasurer lays text out with m from now on. A window supplies a new one
// every frame; only the first changes what layout means.
func (s *Session) UseMeasurer(m render.Measurer) {
	s.WS.Measurer = m
	if _, ok := s.meas.(render.Measurer); !ok {
		// Loading fitted the sections with estimated text sizes.
		s.Doc.FitSections(m)
		s.InvalidateLayout()
	}
	s.meas = m
	if s.Doc.Revision() != s.laidRev {
		s.InvalidateLayout()
	}
}

// Measurer returns the text measurer layout currently uses.
func (s *Session) Measurer() ble.Measurer { return s.meas }

// LayoutGen counts layout invalidations; anything derived from the layout is
// valid for one value.
func (s *Session) LayoutGen() uint64 { return s.layoutGen }

// RelaidGen counts the invalidations that lay the whole document out anew.
// Between two layouts with one value of it, nothing changed but what the
// layers an edit touched hold: no variable, theme, font or library.
func (s *Session) RelaidGen() uint64 { return s.relaidGen }

// Images is the cache painting and export draw images from. ReloadLibraries
// replaces it, so read it again after a reload.
func (s *Session) Images() *render.ImageCache { return s.images }

// Components lists the laid-out component layers, gathered with the layout.
func (s *Session) Components() []*ble.Expanded {
	s.Layout()
	return s.components
}

// Slots lists the laid-out empty slot frames, gathered with the layout.
func (s *Session) Slots() []*ble.Expanded {
	s.Layout()
	return s.slots
}

// MissingFonts returns the font families the document asks for that are not
// available.
func (s *Session) MissingFonts() []MissingFontUse {
	s.Layout()
	return s.missingFonts
}

// parallelFor calls fn for 0 to n-1, on as many cores as there are.
func parallelFor(n int, fn func(i int)) {
	var g errgroup.Group
	g.SetLimit(runtime.GOMAXPROCS(0))
	for i := range n {
		g.Go(func() error {
			fn(i)
			return nil
		})
	}
	_ = g.Wait() // fn returns no error
}
