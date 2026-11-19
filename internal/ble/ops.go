package ble

// ops.go centralizes document mutations and undo/redo
// transactions. Every edit flows through Workspace.Edit which
// validates the result; a rejected edit restores the prior document so
// invalid operations can never leave an unsavable workspace.
//
// Undo steps snapshot the serialized document — robust across every
// mutation kind including imports, component changes and agent edits.
// Gestures (drags, scrubs, typing bursts) coalesce into one step.

import (
	"bytes"
	"errors"
	"fmt"
	"slices"
)

type Workspace struct {
	Doc *Document

	undo, redo []*txn
	open       *txn // gesture transaction accumulating snapshots
	coalesce   string

	// serialized is the document as last committed by Edit, valid only for
	// serializedDoc. The next Edit reuses it as its before state instead of
	// serializing the unchanged document again.
	serialized    *docText
	serializedDoc *Document
	// edited and editedAll say what the change OnChange last announced
	// touched; see EditedLayers.
	edited    []*Node
	editedAll bool

	Dirty    bool
	OnChange func()
	// OnRestore fires after a rejected edit has restored the document from its
	// snapshot, which replaces every node.
	OnRestore      func()
	OnHistoryError func(error)
	// OnHistoryStep fires after an undo or redo has changed the document.
	OnHistoryStep func()
}

type txn struct {
	label  string
	before []byte
	after  []byte
	key    string // coalescing key; equal keys merge
}

func NewWorkspace(d *Document) *Workspace {
	return &Workspace{Doc: d}
}

func (w *Workspace) snapshot(prev *docText, changed map[*Node]bool) *docText {
	t, err := w.Doc.text(prev, changed)
	if err != nil {
		panic(err)
	}
	return &t
}

// committed returns the serialized document, reusing the text the last Edit
// produced when nothing has replaced the document since.
func (w *Workspace) committed() *docText {
	if w.serialized != nil && w.serializedDoc == w.Doc {
		return w.serialized
	}
	return w.snapshot(nil, nil)
}

// EditedLayers names the top-level layers whose content the change OnChange
// last announced touched. all is true when it may have changed anything else
// too: what lies outside the layers, a component, or every node, as undo does
// when it replaces them. Nodes it left alone keep their identity, so whatever
// was derived from an untouched layer still holds.
func (w *Workspace) EditedLayers() (layers []*Node, all bool) {
	return w.edited, w.editedAll
}

// reusableKey only occurs in a document's text as a property name, since a
// quote inside a string is escaped.
var reusableKey = []byte(`"reusable":`)

// editedLayers compares two serializations of the document; see EditedLayers.
func editedLayers(before, after *docText) (layers []*Node, all bool) {
	if !bytes.Equal(before.bytes[:before.children[0]], after.bytes[:after.children[0]]) ||
		!bytes.Equal(before.bytes[before.children[1]:], after.bytes[after.children[1]:]) {
		return nil, true
	}
	was := make(map[*Node][]byte, len(before.layers))
	for i, n := range before.layers {
		was[n] = before.layer(i)
	}
	for i, n := range after.layers {
		text := after.layer(i)
		old, ok := was[n]
		delete(was, n)
		if ok && bytes.Equal(old, text) {
			continue
		}
		// Instances of a component lay out from it, wherever they are.
		if bytes.Contains(text, reusableKey) || bytes.Contains(old, reusableKey) {
			return nil, true
		}
		layers = append(layers, n)
	}
	for _, old := range was {
		if bytes.Contains(old, reusableKey) {
			return nil, true
		}
	}
	return layers, false
}

// restore replaces the document contents from a snapshot, preserving
// the workspace's directory, session theme and object identity of w.Doc.
func (w *Workspace) restore(snap []byte, cached *Document) error {
	nd, err := parseDocument(bytes.NewReader(snap), w.Doc.dir, map[string]bool{}, cached)
	if err != nil {
		return err
	}
	nd.ThemeOverride = w.Doc.ThemeOverride
	w.Doc.ReplaceWith(nd)
	return nil
}

// Edit applies fn to the document as one labeled undo step. The
// mutation is validated before commit; an error restores the prior
// state and the workspace is unchanged.
func (w *Workspace) Edit(label string, fn func(d *Document) error) error {
	return w.edit(label, nil, fn)
}

// EditLayers is Edit for a change confined to the top-level layers holding
// nodes: only those layers are serialized again, which keeps an edit to one
// node of a large document cheap. fn must not change anything outside them,
// or undo and EditedLayers miss that change. A node outside the document
// serializes it whole, as Edit does.
func (w *Workspace) EditLayers(label string, nodes []*Node, fn func(d *Document) error) error {
	changed := make(map[*Node]bool, len(nodes))
	for _, n := range nodes {
		for n.parent != nil {
			n = n.parent
		}
		if !slices.Contains(w.Doc.Children, n) {
			return w.edit(label, nil, fn)
		}
		changed[n] = true
	}
	return w.edit(label, changed, fn)
}

// edit is Edit, serializing again only the layers in changed when it is
// not nil.
func (w *Workspace) edit(label string, changed map[*Node]bool, fn func(d *Document) error) error {
	before := w.committed()
	dependencies := &Document{dir: w.Doc.dir, Imports: cloneStringMap(w.Doc.Imports), libs: w.Doc.libs}
	if w.open != nil && w.open.before == nil {
		w.open.before = before.bytes
	}
	err := fn(w.Doc)
	if err == nil {
		err = w.Doc.validate(changed)
	}
	if err != nil {
		w.serialized = nil
		if restoreErr := w.restore(before.bytes, dependencies); restoreErr != nil {
			panic(fmt.Errorf("cannot restore rejected edit: %w", restoreErr))
		}
		if w.OnRestore != nil {
			w.OnRestore()
		}
		return err
	}
	var prev *docText
	if changed != nil {
		prev = before
	}
	after := w.snapshot(prev, changed)
	w.serialized, w.serializedDoc = after, w.Doc
	if bytes.Equal(before.bytes, after.bytes) {
		return nil
	}
	w.Dirty = true
	if w.open != nil {
		w.open.after = after.bytes
		w.open.label = label
	} else {
		w.push(&txn{label: label, before: before.bytes, after: after.bytes})
	}
	w.edited, w.editedAll = editedLayers(before, after)
	w.Doc.touch()
	if w.OnChange != nil {
		w.OnChange()
	}
	return nil
}

func (w *Workspace) EditSimple(label string, fn func(d *Document)) error {
	return w.Edit(label, func(d *Document) error { fn(d); return nil })
}

// BeginGesture starts a transaction accumulating every edit until
// EndGesture; the whole gesture is a single undo step labeled by the
// last edit. Nested begins are ignored.
func (w *Workspace) BeginGesture() {
	if w.open == nil {
		w.open = &txn{}
	}
}

func (w *Workspace) EndGesture() {
	if w.open == nil {
		return
	}
	t := w.open
	w.open = nil
	if t.before != nil && t.after != nil {
		w.push(t)
	}
}

// Coalesce merges the next Edit into the previous undo step when the
// key matches (e.g. typing into the same field).
func (w *Workspace) Coalesce(key string) { w.coalesce = key }

func (w *Workspace) push(t *txn) {
	t.key = w.coalesce
	if t.key != "" && len(w.undo) > 0 && w.undo[len(w.undo)-1].key == t.key {
		w.undo[len(w.undo)-1].after = t.after
		w.undo[len(w.undo)-1].label = t.label
	} else {
		w.undo = append(w.undo, t)
		if len(w.undo) > 500 {
			w.undo = w.undo[len(w.undo)-500:]
		}
	}
	w.coalesce = ""
	w.redo = w.redo[:0]
}

func (w *Workspace) UndoDepth() int { return len(w.undo) }

func (w *Workspace) RedoDepth() int { return len(w.redo) }

func (w *Workspace) HistoryLabels() (undo, redo []string) {
	for _, t := range w.undo {
		undo = append(undo, t.label)
	}
	for _, t := range w.redo {
		redo = append(redo, t.label)
	}
	return undo, redo
}

func (w *Workspace) UndoLabel() string {
	if len(w.undo) == 0 {
		return ""
	}
	return w.undo[len(w.undo)-1].label
}

func (w *Workspace) RedoLabel() string {
	if len(w.redo) == 0 {
		return ""
	}
	return w.redo[len(w.redo)-1].label
}

// UndoBefore returns the label of the undo step back steps before the latest
// (0 is the latest) and the serialized document as it was before that step.
// The snapshot is shared with the history and must not be modified.
func (w *Workspace) UndoBefore(back int) (label string, snapshot []byte, ok bool) {
	i := len(w.undo) - 1 - back
	if back < 0 || i < 0 {
		return "", nil, false
	}
	return w.undo[i].label, w.undo[i].before, true
}

// Undo reverts the latest step. An invalidated step stays in history and
// reports its error through OnHistoryError without changing the document.
func (w *Workspace) Undo() bool {
	if w.open != nil {
		return false
	}
	if len(w.undo) == 0 {
		return false
	}
	t := w.undo[len(w.undo)-1]
	if err := w.restore(t.before, w.Doc); err != nil {
		if w.OnHistoryError != nil {
			w.OnHistoryError(fmt.Errorf("Cannot undo %q with the current libraries: %w. No changes applied", t.label, err))
		}
		return false
	}
	w.undo = w.undo[:len(w.undo)-1]
	w.redo = append(w.redo, t)
	w.serialized = nil
	w.edited, w.editedAll = nil, true
	w.Dirty = true
	w.Doc.touch()
	if w.OnHistoryStep != nil {
		w.OnHistoryStep()
	}
	if w.OnChange != nil {
		w.OnChange()
	}
	return true
}

func (w *Workspace) Redo() bool {
	if len(w.redo) == 0 {
		return false
	}
	t := w.redo[len(w.redo)-1]
	if err := w.restore(t.after, w.Doc); err != nil {
		if w.OnHistoryError != nil {
			w.OnHistoryError(fmt.Errorf("Cannot redo %q with the current libraries: %w. No changes applied", t.label, err))
		}
		return false
	}
	w.redo = w.redo[:len(w.redo)-1]
	w.undo = append(w.undo, t)
	w.serialized = nil
	w.edited, w.editedAll = nil, true
	w.Dirty = true
	w.Doc.touch()
	if w.OnHistoryStep != nil {
		w.OnHistoryStep()
	}
	if w.OnChange != nil {
		w.OnChange()
	}
	return true
}

func (w *Workspace) MoveNode(n *Node, parent *Node, index int, label string) error {
	return w.Edit(label, func(d *Document) error { return d.MoveNode(n, parent, index) })
}

// MoveNode places n at index among the children of parent (nil = top
// level), counted after n has left its old position. Moving a node into
// itself or its descendants, or into an instance, is rejected.
func (d *Document) MoveNode(n *Node, parent *Node, index int) error {
	if parent == n {
		return errors.New("cannot move a node into itself")
	}
	for p := parent; p != nil; p = p.parent {
		if p == n {
			return errors.New("cannot move a node into its descendant")
		}
	}
	if parent != nil && parent.Type == "ref" {
		return fmt.Errorf("cannot move a node into instance %q: instances take descendant overrides", parent.ID)
	}
	n.Remove()
	d.Insert(parent, index, n)
	return nil
}

func (w *Workspace) Delete(nodes ...*Node) error {
	return w.Edit("Delete", func(d *Document) error {
		for _, n := range nodes {
			n.Remove()
			d.dropLayerMetadata(n)
		}
		return nil
	})
}

func (w *Workspace) Group(nodes []*Node, label string) (*Node, error) {
	if len(nodes) == 0 {
		return nil, errors.New("nothing to group")
	}
	var g *Node
	err := w.Edit(label, func(d *Document) error {
		parent := nodes[0].parent
		index := nodes[0].Index()
		for _, n := range nodes {
			if n.parent != parent {
				return errors.New("can only group siblings")
			}
		}
		g = &Node{Type: "group", Props: map[string]any{}}
		g.ID = d.NewID("group")
		d.Insert(parent, index, g)
		for _, n := range nodes {
			n.Remove()
			d.AddChild(g, n)
		}
		return nil
	})
	return g, err
}

func (w *Workspace) WrapInFrame(nodes []*Node) (*Node, error) {
	if len(nodes) == 0 {
		return nil, errors.New("nothing to wrap")
	}
	var f *Node
	err := w.Edit("Wrap in frame", func(d *Document) error {
		parent := nodes[0].parent
		index := nodes[0].Index()
		for _, n := range nodes {
			if n.parent != parent {
				return errors.New("can only wrap siblings")
			}
		}
		f = &Node{Type: "frame", Props: map[string]any{"layout": "none"}}
		f.ID = d.NewID("frame")
		d.Insert(parent, index, f)
		for _, n := range nodes {
			n.Remove()
			d.AddChild(f, n)
		}
		return nil
	})
	return f, err
}

// Ungroup dissolves container nodes, lifting children into the parent
// at the container's position.
func (w *Workspace) Ungroup(nodes ...*Node) error {
	return w.Edit("Ungroup", func(d *Document) error {
		for _, n := range nodes {
			if n.Type != "group" && n.Type != "frame" {
				return fmt.Errorf("%q is not a group or frame", n.ID)
			}
		}
		for _, n := range nodes {
			parent := n.parent
			idx := n.Index()
			kids := append([]*Node(nil), n.Children...)
			var pd *Document
			if parent == nil {
				pd = n.doc
			}
			n.Remove()
			for i, c := range kids {
				c.Remove()
				if parent == nil {
					pd.Insert(nil, idx+i, c)
				} else {
					parent.doc.Insert(parent, idx+i, c)
				}
			}
		}
		return nil
	})
}

func (w *Workspace) Instantiate(originID string, parent *Node, x, y float64) (*Node, error) {
	var inst *Node
	err := w.Edit("Insert instance", func(d *Document) error {
		if d.Reusable(originID) == nil {
			return fmt.Errorf("no reusable component %q", originID)
		}
		inst = &Node{Type: "ref", Props: map[string]any{
			"ref": originID, "x": x, "y": y,
		}}
		d.AddChild(parent, inst)
		return nil
	})
	return inst, err
}

// Detach replaces a ref instance with an independent copy of its
// expanded content, retaining nested-instance links (descendants on
// the detached clone keep working).
func (w *Workspace) Detach(n *Node) error {
	if n.Type != "ref" {
		return errors.New("only instances can be detached")
	}
	return w.Edit("Detach instance", func(d *Document) error {
		e := n.doc.expandRef(n)
		if e == nil {
			return fmt.Errorf("missing component %q", n.RefID())
		}
		clone := e.Node.Clone()
		clone.Each(func(c *Node) bool {
			if c.Props != nil {
				c.Props = RebaseImageURLs(c.Props, d.dir, d.dir).(map[string]any)
			}
			return true
		})
		// Detached nodes must not keep reusable markers or slot flags
		// that would re-link them to the source, and every descendant
		// needs a fresh id (clone ids collide with the origin's).
		used := map[string]bool{}
		d.EachNode(func(x *Node) bool { used[x.ID] = true; return true })
		i := 1
		clone.Each(func(c *Node) bool {
			if c != clone {
				delete(c.Props, "reusable")
				for used[fmt.Sprintf("%s-%d", c.Type, i)] {
					i++
				}
				c.ID = fmt.Sprintf("%s-%d", c.Type, i)
				used[c.ID] = true
				i++
			}
			return true
		})
		parent := n.parent
		idx := n.Index()
		n.Remove()
		clone.ID = n.ID
		n.doc.Insert(parent, idx, clone)
		return nil
	})
}
