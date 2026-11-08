package pen

// ops.go centralizes document mutations (DOC-05) and undo/redo
// transactions (DOC-06). Every edit flows through Workspace.Edit which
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
)

// Workspace wraps a Document with editing transactions.
type Workspace struct {
	Doc *Document

	undo, redo []*txn
	open       *txn // gesture transaction accumulating snapshots
	coalesce   string

	// serialized is the document as last committed by Edit, valid only for
	// serializedDoc. The next Edit reuses it as its before state instead of
	// serializing the unchanged document again.
	serialized    []byte
	serializedDoc *Document

	// Dirty is set by every committed edit; the file layer clears it.
	Dirty bool
	// OnChange fires after every committed mutation (including undo).
	OnChange func()
	// OnHistoryError reports a history step invalidated by changed dependencies.
	OnHistoryError func(error)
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

// snapshot serializes the document state.
func (w *Workspace) snapshot() []byte {
	b, err := w.Doc.Bytes()
	if err != nil {
		panic(err)
	}
	return b
}

// committed returns the serialized document, reusing the bytes the last Edit
// produced when nothing has replaced the document since.
func (w *Workspace) committed() []byte {
	if w.serialized != nil && w.serializedDoc == w.Doc {
		return w.serialized
	}
	return w.snapshot()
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
	before := w.committed()
	dependencies := &Document{dir: w.Doc.dir, Imports: cloneStringMap(w.Doc.Imports), libs: w.Doc.libs}
	if w.open != nil && w.open.before == nil {
		w.open.before = before
	}
	err := fn(w.Doc)
	if err == nil {
		err = w.Doc.Validate()
	}
	if err != nil {
		w.serialized = nil
		if restoreErr := w.restore(before, dependencies); restoreErr != nil {
			panic(fmt.Errorf("cannot restore rejected edit: %w", restoreErr))
		}
		return err
	}
	after := w.snapshot()
	w.serialized, w.serializedDoc = after, w.Doc
	if bytes.Equal(before, after) {
		return nil // no-op edits leave no step
	}
	w.Dirty = true
	if w.open != nil {
		w.open.after = after
		w.open.label = label
	} else {
		w.push(&txn{label: label, before: before, after: after})
	}
	revision.Add(1)
	if w.OnChange != nil {
		w.OnChange()
	}
	return nil
}

// EditSimple is Edit for infallible mutations.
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

// EndGesture commits the open gesture.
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

// InGesture reports whether a gesture transaction is open.
func (w *Workspace) InGesture() bool { return w.open != nil }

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

// UndoDepth reports how many steps Undo can revert.
func (w *Workspace) UndoDepth() int { return len(w.undo) }

// RedoDepth reports how many steps Redo can replay.
func (w *Workspace) RedoDepth() int { return len(w.redo) }

// HistoryLabels returns the undo and redo step labels in order, oldest first.
func (w *Workspace) HistoryLabels() (undo, redo []string) {
	for _, t := range w.undo {
		undo = append(undo, t.label)
	}
	for _, t := range w.redo {
		redo = append(redo, t.label)
	}
	return undo, redo
}

// UndoLabel names the step Undo would revert.
func (w *Workspace) UndoLabel() string {
	if len(w.undo) == 0 {
		return ""
	}
	return w.undo[len(w.undo)-1].label
}

// RedoLabel names the step Redo would replay.
func (w *Workspace) RedoLabel() string {
	if len(w.redo) == 0 {
		return ""
	}
	return w.redo[len(w.redo)-1].label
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
	w.Dirty = true
	revision.Add(1)
	if w.OnChange != nil {
		w.OnChange()
	}
	return true
}

// Redo replays the latest undone step, retaining it on validation failure.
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
	w.Dirty = true
	revision.Add(1)
	if w.OnChange != nil {
		w.OnChange()
	}
	return true
}

// ---------- common mutations used by UI, CLI and agents ----------

// SetProp changes one property (nil removes it).
func (w *Workspace) SetProp(n *Node, key string, v any, label string) error {
	return w.Edit(label, func(d *Document) error {
		n.Set(key, v)
		return nil
	})
}

// MoveNode reparents a node to an index under a new parent.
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

// Delete removes nodes (and their subtrees).
func (w *Workspace) Delete(nodes ...*Node) error {
	return w.Edit("Delete", func(d *Document) error {
		for _, n := range nodes {
			n.Remove()
		}
		return nil
	})
}

// Group wraps nodes in a new group node at their common parent.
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

// WrapInFrame is Group with a frame container.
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

// MakeComponent marks nodes reusable (component origins stay on the
// canvas, preserving the selected source — COMP-01).
func (w *Workspace) MakeComponent(nodes ...*Node) error {
	return w.Edit("Create component", func(d *Document) error {
		for _, n := range nodes {
			if n.Type == "ref" {
				return fmt.Errorf("%q is an instance; detach it first", n.ID)
			}
			n.Set("reusable", true)
		}
		return nil
	})
}

// UnmakeComponent converts an origin back to a standard element.
func (w *Workspace) UnmakeComponent(nodes ...*Node) error {
	return w.Edit("Convert to element", func(d *Document) error {
		for _, n := range nodes {
			n.Set("reusable", nil)
		}
		return nil
	})
}

// Instantiate inserts an instance of a component near a position.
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
// the detached clone keep working — COMP-04).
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
