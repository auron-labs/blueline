// Package session is the state of one open design and the operations on it
// that need no window: layout, selection, images, fonts, comments, agent
// marks, path operations, imports and exports. A tool call, the command line
// and a window's canvas all work through it.
package session

import (
	"errors"
	"fmt"
	"maquette/internal/errreport"
	"maquette/internal/mqt"
	"maquette/internal/render"
	"strings"
)

// Tool is the canvas tool in use. A headless session always has ToolSelect.
type Tool int

// Session is the state of one open design that a tool call needs: the
// document, its layout, the selection and what the agent has touched. It has
// no window; the editor's canvas adds one.
type Session struct {
	WS           *mqt.Workspace
	Doc          *mqt.Document
	images       *render.ImageCache
	Save         func() error      // writes the document to its file; ErrNoFile without one
	Redraw       func()            // asks for a redraw; does nothing without a window
	AfterEdit    func()            // runs after every committed edit, once the layout is invalidated
	LibraryError string            // why the last library reload failed, "" if it did not
	missingFonts []MissingFontUse  // gathered with the layout
	fontFamilies map[string]string // family of each loaded font file, by its path in the document

	Sel   []string // expanded paths, paint order
	Enter string   // expanded path of container whose interior is selectable
	Tool  Tool

	Status string
	// HTMLFiles exports HTML images into an assets folder instead of embedding them.
	HTMLFiles bool

	// meas sizes text in layouts: an estimate until the window paints, then
	// the canvas's own. laid is the document laid out with it, nil once
	// stale; read it through layout.
	meas    mqt.Measurer
	laid    *mqt.LaidOut
	laidRev uint64
	derived documentChecks
	// layoutGen counts invalidations; the painted scene is valid for one value.
	layoutGen uint64

	// agentMarks are layers an agent tool call just read or changed; see
	// agent_marks.go. agentResolved caches their layers for agentResolvedGen.
	agentMarks       []AgentMark
	agentResolved    []*mqt.Expanded
	agentResolvedGen uint64
	commentIndex     commentIndex
	// components and slots (empty slot frames) are the nodes the canvas marks, gathered with the
	// layout so painting does not walk the whole tree.
	components []*mqt.Expanded
	slots      []*mqt.Expanded
}

var ErrNoFile = errors.New("the design has no file")

func New(doc *mqt.Document) *Session {
	s := &Session{
		WS: mqt.NewWorkspace(doc), Doc: doc, images: render.NewImageCache(),
		Tool: ToolSelect, meas: mqt.EstimateMeasurer{},
		Save: func() error { return ErrNoFile }, Redraw: func() {}, AfterEdit: func() {},
	}
	s.InvalidateLayout()
	s.WS.OnChange = func() {
		s.InvalidateLayout()
		s.AfterEdit()
	}
	s.WS.OnRestore = s.InvalidateLayout
	s.LoadDocumentFonts()
	s.WS.OnHistoryError = func(err error) {
		errreport.Capture(err)
		s.Status = err.Error()
	}
	return s
}

// InvalidateLayout marks the layout stale: the next layout call recomputes
// it. Workspace changes do this themselves; call it after any other change
// that affects layout, such as the theme override or reloaded libraries.
func (s *Session) InvalidateLayout() {
	s.laid = nil
	s.derived = documentChecks{}
	s.layoutGen++
}

// Layout is the document laid out as it now stands, recomputed if it changed.
// Selection, hover and enter drop whatever the new Layout no longer has.
func (s *Session) Layout() *mqt.LaidOut {
	if s.laid != nil {
		return s.laid
	}
	laid := s.Doc.Layout(s.meas)
	s.laid, s.laidRev = laid, s.Doc.Revision()
	s.components, s.slots = s.components[:0], s.slots[:0]
	s.missingFonts = missingFontsIn(s.Doc.FontUses())
	var walk func(e *mqt.Expanded)
	walk = func(e *mqt.Expanded) {
		if e.Node.Reusable() {
			s.components = append(s.components, e)
		}
		if _, ok := SlotSuggestions(e); ok && len(e.Children) == 0 {
			s.slots = append(s.slots, e)
		}
		for _, k := range e.Children {
			walk(k)
		}
	}
	for _, r := range laid.Roots {
		walk(r)
	}
	var keep []string
	for _, id := range s.Sel {
		if laid.ByPath(id) != nil {
			keep = append(keep, id)
		}
	}
	s.Sel = keep
	if s.Enter != "" && laid.ByPath(s.Enter) == nil {
		s.Enter = ""
	}
	return laid
}

// documentChecks holds whole-document results the panels read every frame.
// invalidateLayout clears them, so they are recomputed once per document change
// instead of once per frame.
type documentChecks struct {
	findings    []mqt.BindingFinding
	findingsSet bool
	errors      []string
	errorsSet   bool
}

func (s *Session) BindingErrors() []string {
	if !s.derived.errorsSet {
		s.derived.errors, s.derived.errorsSet = s.Doc.BindingErrors(s.Layout().Roots), true
	}
	return s.derived.errors
}

func (s *Session) FindPath(path string) *mqt.Expanded { return s.Layout().ByPath(path) }

func (s *Session) SelectionNodes() []*mqt.Expanded {
	var out []*mqt.Expanded
	for _, id := range s.Sel {
		if e := s.FindPath(id); e != nil {
			out = append(out, e)
		}
	}
	return out
}

func (s *Session) SelBox() (mqt.Rect, bool) {
	var u mqt.Rect
	first := true
	for _, e := range s.SelectionNodes() {
		b, ok := s.Layout().Boxes[e]
		if !ok {
			continue
		}
		if first {
			u, first = b, false
		} else {
			u = u.Union(b)
		}
	}
	return u, !first
}

// RefOwner finds the document ref node whose subtree contains e, and
// the descendant path below it; nil when e is plain document content.
func (s *Session) RefOwner(e *mqt.Expanded) (*mqt.Node, string) {
	// the innermost expanded ancestor that is itself an instance root
	var root *mqt.Expanded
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
	var chain []*mqt.Expanded
	for cur := e; cur != nil && cur != root; cur = cur.Parent {
		chain = append(chain, cur)
	}
	for i := len(chain) - 1; i >= 0; i-- {
		segs = append(segs, chain[i].Source.ID)
	}
	return root.Ref, strings.Join(segs, "/")
}

// DocNode returns the document node for e when it is one (no instance
// in between).
func (s *Session) DocNode(e *mqt.Expanded) *mqt.Node {
	if ref, path := s.RefOwner(e); ref != nil {
		if path == "" {
			return ref
		}
		return nil
	}
	return e.Node
}

// DrawParent is the container a drawn node lands in (the entered
// container, else the canvas root).
func (s *Session) DrawParent() *mqt.Node {
	if s.Enter != "" {
		if e := s.FindPath(s.Enter); e != nil && IsContainer(e.Node) {
			return e.Node
		}
	}
	return nil
}

func IsContainer(n *mqt.Node) bool {
	return n.Type == "frame" || n.Type == "group" || n.Type == "ref"
}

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
)

// SelectByID selects the layers with these ids (a node id or a path of ids
// from the top level), in the order given.
func (s *Session) SelectByID(ids []string) error {
	s.Sel = nil
	laid := s.Layout()
	for _, id := range ids {
		id = strings.TrimSpace(id)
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
	if _, ok := s.meas.(render.Measurer); !ok {
		s.InvalidateLayout()
	}
	s.meas = m
	if s.Doc.Revision() != s.laidRev {
		s.InvalidateLayout()
	}
}

func (s *Session) Measurer() mqt.Measurer { return s.meas }

// LayoutGen counts layout invalidations; anything derived from the layout is
// valid for one value.
func (s *Session) LayoutGen() uint64 { return s.layoutGen }

func (s *Session) Images() *render.ImageCache { return s.images }

func (s *Session) Components() []*mqt.Expanded {
	s.Layout()
	return s.components
}

func (s *Session) Slots() []*mqt.Expanded {
	s.Layout()
	return s.slots
}

func (s *Session) MissingFonts() []MissingFontUse {
	s.Layout()
	return s.missingFonts
}
