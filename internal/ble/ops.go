package ble

// ops.go centralizes document mutations and undo/redo. Every edit flows
// through Workspace.Edit which validates the result; a rejected edit restores
// the prior document so invalid operations can never leave an unsavable
// workspace.
//
// An undo step records what its edit touched, as it was before (step.go).
// Gestures (drags, scrubs, typing bursts) coalesce into one step.

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"maps"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
)

// Workspace edits a Document as undoable steps; see Edit.
type Workspace struct {
	Doc *Document

	undo, redo []*step
	// gesture is set between BeginGesture and EndGesture; open is the step the
	// gesture's edits have accumulated so far.
	gesture  bool
	open     *step
	coalesce string
	// fitAll makes the next edit fit every section, not only those its own
	// changes reach: the one that ends a gesture fits what the gesture moved.
	fitAll bool

	// text is the document as last committed, valid only for textDoc. The next
	// Edit takes its before state from it, serializing again only what changed
	// since.
	text    *docText
	textDoc *Document
	// latest is text as last committed, for other goroutines to read.
	latest atomic.Pointer[docText]
	// edited, editedComponents and editedAll say what the change OnChange
	// last announced touched; see EditedLayers.
	edited           []*Node
	editedComponents bool
	editedAll        bool
	// valid is the index of text's validation: the next edit validates again
	// only the layers it or another change touched. nil when not known.
	valid *validIndex
	// moved holds the layers in edited that the change only moved; see
	// MovedOnly.
	moved map[*Node]bool
	// touched and touchedWhole say what the change OnChange last announced
	// did node by node; see Touched.
	touched      map[*Node]Touch
	touchedWhole bool

	Dirty bool
	// Measurer sizes the text of section members when sections are fitted;
	// nil estimates it.
	Measurer Measurer
	OnChange func()
	// OnUnchanged fires after an edit that left the document as it was, as a
	// drag step that moves nothing does: before is the document's revision
	// when the edit began. Setting a property to the value it has still
	// moves the revision on, and nothing that follows it need be made anew.
	OnUnchanged func(before uint64)
	// OnRestore fires after a rejected edit has restored the document from its
	// snapshot, which replaces every node.
	OnRestore      func()
	OnHistoryError func(error)
	// OnHistoryStep fires after an undo or redo has changed the document.
	OnHistoryStep func()
}

// changes is what the tracked operations touched on a document since the
// workspace last took it. A detached node records nothing.
type changes struct {
	// layers holds the top-level layers containing a node whose properties or
	// child list changed. A layer that was removed may remain in it; the list
	// of layers itself is always read from the document.
	layers map[*Node]bool
	// all is set when the whole document was replaced.
	all bool
	// rec is set while a workspace edit records its undo step.
	rec *recording
}

// markLayerOf records n's top-level layer and returns it.
func (c *changes) markLayerOf(n *Node) *Node {
	n = n.layer()
	if c.layers == nil {
		c.layers = map[*Node]bool{}
	}
	c.layers[n] = true
	return n
}

// Touch is how an edit changed a node's properties.
type Touch uint8

const (
	// TouchMoved says the edit set the node's x or y.
	TouchMoved Touch = 1 << iota
	// TouchChanged says it set another property, or all of them.
	TouchChanged
)

// recordChange records a change of kind how to n's properties.
func (n *Node) recordChange(how Touch) {
	d := n.doc
	if d == nil {
		return
	}
	layer := d.changes.markLayerOf(n)
	if r := d.changes.rec; r != nil && !r.fresh[n] {
		if _, ok := r.touched[n]; !ok {
			r.touched[n] = layer
		}
		r.how[n] |= how
	}
}

// recordAttach records that n is about to be attached under parent (nil is
// the top level). It must run before the child list changes.
func (d *Document) recordAttach(parent, n *Node) {
	r := d.changes.rec
	if r == nil {
		return
	}
	if n.doc != d {
		r.markFresh(n, d)
	}
	r.recordList(d, parent)
}

// recordInsert records that n was attached.
func (d *Document) recordInsert(n *Node) {
	d.changes.markLayerOf(n)
}

// recordRemoval records that n is about to leave its parent. It must run
// before n is detached, while its layer can still be found.
func (d *Document) recordRemoval(n *Node) {
	if d == nil {
		return
	}
	if n.parent != nil {
		d.changes.markLayerOf(n.parent)
	}
	if r := d.changes.rec; r != nil {
		r.recordList(d, n.parent)
		if !r.fresh[n] {
			r.removed = append(r.removed, n)
		}
	}
}

// takeChanges returns what was recorded and clears it.
func (d *Document) takeChanges() changes {
	c := d.changes
	d.changes = changes{}
	return c
}

// NewWorkspace returns a workspace editing d.
func NewWorkspace(d *Document) *Workspace {
	return &Workspace{Doc: d}
}

// committed returns the serialized document. Changes made outside an edit
// (a test writing to Doc, a library sealed during a save, a replaced document)
// are folded in without an undo step, so an edit's before state is the
// document as it is.
func (w *Workspace) committed() *docText {
	d := w.Doc
	if p := d.prepared; p != nil {
		d.prepared = nil
		if w.textDoc != d {
			w.text, w.textDoc = p, d
			w.latest.Store(p)
		}
	}
	c := d.takeChanges()
	var t *docText
	var err error
	if w.text != nil && w.textDoc == d && !c.all {
		t, err = d.textFrom(w.text, c.layers, nil)
	} else {
		t, err = d.text(nil)
	}
	if err != nil {
		panic(err)
	}
	if checkEdits() {
		checkIncremental(d, t)
	}
	if prev := w.text; prev != nil && w.textDoc == d && slices.Equal(prev.layers, t.layers) && prev.equal(t) {
		// Nothing changed: keep the text that has already been joined.
		return prev
	}
	w.text, w.textDoc = t, d
	w.latest.Store(t)
	return t
}

// PrepareText serializes d for the first workspace that commits it, so a
// document read on another goroutine arrives with the work done there. Changes
// made after it are folded in as Commit folds any change made outside an edit.
func (d *Document) PrepareText() error {
	d.takeChanges()
	t, err := d.text(nil)
	if err != nil {
		return err
	}
	t.bytes()
	d.prepared = t
	return nil
}

// Commit folds changes made outside an edit into the committed text and
// returns it, which must not be modified. It is the text CommittedText
// returns afterwards. Call it from the goroutine that edits the document.
func (w *Workspace) Commit() []byte { return w.committed().bytes() }

// CommitLater is Commit for a text that may never be read: it folds the
// changes in now and returns what gives the text, which any goroutine may
// call and which puts the text together the first time it is.
func (w *Workspace) CommitLater() func() []byte { return w.committed().bytes }

// CommittedText returns the text last committed by an edit or by Commit, or
// nil before the first. It is safe to call from any goroutine, and the result
// must not be modified.
func (w *Workspace) CommittedText() []byte {
	if t := w.latest.Load(); t != nil {
		return t.bytes()
	}
	return nil
}

// frozenText is what a frozen document carries.
type frozenText struct {
	text    *docText
	path    string
	history []SavedStep
}

// Freeze commits as Commit does and returns a document that carries only that
// text, with the undo history that leads back from it (see ExportHistory) and
// the path the history is kept for. It cannot be edited or read as a design:
// Write, Bytes, FrozenText and FrozenHistory give what it carries, and nothing
// else is valid. Unlike Clone it copies no nodes, and any goroutine may write
// it while the workspace goes on editing.
func (w *Workspace) Freeze(path string) *Document {
	return &Document{frozen: &frozenText{text: w.committed(), path: path, history: w.ExportHistory()}}
}

// FrozenHistory returns the path and undo history a frozen document carries.
func (d *Document) FrozenHistory() (path string, steps []SavedStep) {
	if d.frozen == nil {
		return "", nil
	}
	return d.frozen.path, d.frozen.history
}

// FrozenText returns the text a frozen document carries.
func (d *Document) FrozenText() ([]byte, bool) {
	if d.frozen == nil {
		return nil, false
	}
	return d.frozen.text.bytes(), true
}

// EditedLayers names the top-level layers whose layout the change OnChange
// last announced touched: those whose content changed and, when one holds a
// component, those with an instance of it. all is true when it may have
// changed anything else too: what lies outside the layers, or every node, as
// undo does when it replaces them. Nodes it left alone keep their identity,
// so whatever was derived from an untouched layer still holds.
func (w *Workspace) EditedLayers() (layers []*Node, all bool) {
	return w.edited, w.editedAll
}

// Touched reports what the change OnChange last announced did node by node:
// how it changed the properties of each node it changed. whole is true when
// it did more than that to nodes that were there: nodes came, went or changed
// places, or the document was replaced. The map must not be modified.
func (w *Workspace) Touched() (nodes map[*Node]Touch, whole bool) {
	return w.touched, w.touchedWhole
}

// EditedComponents reports that the change OnChange last announced touched a
// layer holding a component.
func (w *Workspace) EditedComponents() bool { return w.editedComponents }

// reusableKey only occurs in a document's text as a property name, since a
// quote inside a string is escaped.
var reusableKey = []byte(`"reusable":`)

// editedLayers compares two serializations of the document; see EditedLayers.
// components reports that a changed layer held a component before or after.
func editedLayers(before, after *docText) (layers []*Node, components, all bool) {
	if !bytes.Equal(before.head, after.head) || !bytes.Equal(before.tail, after.tail) {
		return nil, false, true
	}
	// Instances of a component lay out from it, wherever they are: the text
	// of a changed layer holding one names the components that changed.
	var changed [][]byte
	note := func(t *docText, i int) {
		if t.holdsComponent(i) {
			changed = append(changed, t.chunks[i])
		}
	}
	if slices.Equal(before.layers, after.layers) {
		for i, n := range after.layers {
			if sameText(before.chunks[i], after.chunks[i]) {
				continue
			}
			note(before, i)
			note(after, i)
			layers = append(layers, n)
		}
	} else {
		was := make(map[*Node]int, len(before.layers))
		for i, n := range before.layers {
			was[n] = i
		}
		for i, n := range after.layers {
			j, ok := was[n]
			delete(was, n)
			if ok && bytes.Equal(before.chunks[j], after.chunks[i]) {
				continue
			}
			if ok {
				note(before, j)
			}
			note(after, i)
			layers = append(layers, n)
		}
		for _, j := range was {
			note(before, j)
		}
	}
	if len(changed) == 0 {
		return layers, false, false
	}
	return withUsers(after.layers, layers, changed), true, false
}

// withUsers adds to edited every other layer of layers that lays out from a
// node of the changed texts: one with an instance of it, or of a component
// that has one, and one with a script, which can make any instance.
func withUsers(layers, edited []*Node, changed [][]byte) []*Node {
	ids := map[string]bool{}
	for _, text := range changed {
		nodeIDs(text, ids)
	}
	in := make(map[*Node]bool, len(edited))
	for _, n := range edited {
		in[n] = true
	}
	uses := func(layer *Node) bool {
		found := false
		layer.Each(func(n *Node) bool {
			found = found || n.Type == "script" || ids[n.RefID()]
			if desc, ok := n.props["descendants"]; ok && !found {
				found = refersTo(desc, ids)
			}
			return !found
		})
		return found
	}
	for grew := true; grew; {
		grew = false
		for _, layer := range layers {
			if in[layer] || !uses(layer) {
				continue
			}
			in[layer], grew = true, true
			edited = append(edited, layer)
			// Its own components now lay out differently too.
			layer.Each(func(n *Node) bool {
				if n.Reusable() {
					ids[n.ID] = true
				}
				return true
			})
		}
	}
	return edited
}

// refersTo reports whether a descendants override puts in an instance of one
// of ids.
func refersTo(value any, ids map[string]bool) bool {
	return anyValue(value, func(v any) bool {
		m, _ := v.(map[string]any)
		ref, ok := m["ref"].(string)
		return ok && ids[ref]
	})
}

// nodeIDs adds to ids the id of every node in a layer's text.
func nodeIDs(text []byte, ids map[string]bool) {
	const open = `{"id":`
	for {
		i := bytes.Index(text, []byte(open))
		if i < 0 {
			return
		}
		text = text[i+len(open):]
		end := 1
		for end < len(text) && text[end] != '"' {
			if text[end] == '\\' {
				end++
			}
			end++
		}
		var id string
		if end < len(text) && json.Unmarshal(text[:end+1], &id) == nil {
			ids[id] = true
		}
	}
}

// restore replaces the document contents from a snapshot, preserving
// the workspace's directory, session themes and object identity of w.Doc.
func (w *Workspace) restore(snap []byte, cached *Document) error {
	nd, err := parseDocument(bytes.NewReader(snap), w.Doc.dir, map[string]bool{}, cached)
	if err != nil {
		return err
	}
	nd.KeepView(w.Doc)
	w.Doc.ReplaceWith(nd)
	return nil
}

// apply runs fn as an edit and returns the step that undoes it, and whether it
// changed anything. The mutation is validated before commit; an error restores
// the prior state and the workspace is unchanged. The caller files the step
// and announces the change.
//
// What the edit changed is what the tracked operations recorded: only the
// layers holding a touched node are serialized again, and only their
// geometry is validated.
func (w *Workspace) apply(label string, fn func(d *Document) error, trackAdded bool) (st *step, changed bool, err error) {
	w.moved = nil
	began := w.Doc.Revision()
	before := w.committed()
	dependencies := &Document{dir: w.Doc.dir, Imports: maps.Clone(w.Doc.Imports), libs: w.Doc.libs}
	w.Doc.changes.rec = newRecording()
	err = fn(w.Doc)
	c := w.Doc.takeChanges()
	// A layer that left its screen takes its breakpoint overrides with it.
	if err == nil && (c.all || len(c.rec.lists) > 0) {
		w.Doc.pruneResponsive()
	}
	if err == nil {
		var touched map[*Node]bool
		if !c.all {
			touched = c.layers
			if touched == nil {
				touched = map[*Node]bool{}
			}
		}
		err = w.validate(touched, before)
	}
	var after *docText
	if err == nil {
		if c.all {
			after, err = w.Doc.text(nil)
		} else {
			after, err = w.Doc.textFrom(before, c.layers, c.rec)
		}
	}
	// Sections are fitted after validation, which rules out the component
	// cycles layout would not return from. Not while a gesture is open: a
	// screen dragged out of a section must not stretch it on the way.
	if err == nil && !w.gesture {
		if fitted := w.fitSections(&c, before, after); len(fitted) > 0 {
			after, err = w.Doc.textFrom(after, fitted, c.rec)
		}
	}
	if err == nil && w.valid != nil && !w.valid.seal(after) {
		w.valid = nil
	}
	if err == nil {
		w.text, w.textDoc = after, w.Doc
		w.latest.Store(after)
		if checkEdits() {
			checkIncremental(w.Doc, after)
		}
		if before.equal(after) {
			if w.OnUnchanged != nil {
				w.OnUnchanged(began)
			}
			return nil, false, nil
		}
		st, err = c.rec.step(w.Doc, label, before, after, trackAdded)
	}
	if err != nil {
		w.valid = nil
		if restoreErr := w.restore(before.bytes(), dependencies); restoreErr != nil {
			panic(fmt.Errorf("cannot restore rejected edit: %w", restoreErr))
		}
		w.Doc.changes = changes{}
		w.text = nil
		if w.OnRestore != nil {
			w.OnRestore()
		}
		return nil, false, err
	}
	w.Dirty = true
	w.touched = c.rec.how
	w.touchedWhole = c.all || len(c.rec.lists) > 0 || len(c.rec.removed) > 0 || len(c.rec.fresh) > 0
	w.edited, w.editedComponents, w.editedAll = editedLayers(before, after)
	if !w.editedAll {
		w.moved = movedLayers(before, after, w.edited)
	}
	w.Doc.touch()
	return st, true, nil
}

// fitSections fits, as part of the edit that recorded c, the sections the
// edit from before to after can have moved or resized, and returns the layers
// that fitting changed.
func (w *Workspace) fitSections(c *changes, before, after *docText) map[*Node]bool {
	var edited map[*Node]bool
	if layers, _, all := editedLayers(before, after); !all && !w.fitAll {
		edited = make(map[*Node]bool, len(layers))
		for _, n := range layers {
			edited[n] = true
		}
	}
	w.Doc.changes.rec = c.rec
	// Sections are fitted around screens at their own size, however they are
	// being looked at.
	shown := w.Doc.FrameViewports
	w.Doc.FrameViewports = nil
	w.Doc.fitSections(w.Measurer, edited)
	w.Doc.FrameViewports = shown
	fitted := w.Doc.takeChanges().layers
	for layer := range fitted {
		if c.layers == nil {
			c.layers = map[*Node]bool{}
		}
		c.layers[layer] = true
	}
	return fitted
}

// validate validates the document after an edit that touched the layers in
// touched, or replaced it when touched is nil. before is the text committed
// before the edit: a layer whose chunk of it is the one the last validation
// sealed has not changed since, and is not validated again unless touched.
func (w *Workspace) validate(touched map[*Node]bool, before *docText) error {
	prev := w.valid
	w.valid = nil
	if prev != nil && prev.doc == w.Doc && touched != nil {
		var chunks map[*Node][]byte
		keep := func(i int, layer *Node, li *layerIndex) bool {
			if i < len(before.layers) && before.layers[i] == layer {
				return sameChunk(li.chunk, before.chunks[i])
			}
			if chunks == nil {
				chunks = make(map[*Node][]byte, len(before.layers))
				for j, n := range before.layers {
					chunks[n] = before.chunks[j]
				}
			}
			return sameChunk(li.chunk, chunks[layer])
		}
		if idx, err := w.Doc.validateIndexed(touched, prev, keep); err == nil {
			w.valid = idx
			return nil
		}
		// Validate in full for the error it reports first.
	}
	idx, err := w.Doc.validateIndexed(touched, nil, nil)
	if err == nil {
		w.valid = idx
	}
	return err
}

// Edit applies fn to the document as one labeled undo step.
func (w *Workspace) Edit(label string, fn func(d *Document) error) error {
	st, changed, err := w.apply(label, fn, w.gesture || w.coalesce != "")
	if err != nil || !changed {
		return err
	}
	if w.gesture {
		if w.open == nil {
			w.open = st
		} else {
			w.open.merge(st)
			w.open.label = label
		}
	} else {
		w.push(st)
	}
	if w.OnChange != nil {
		w.OnChange()
	}
	return nil
}

// checkEdits reports whether each edit is checked against a full
// serialization: in tests, but not while benchmarking, which would measure the
// check.
var checkEdits = sync.OnceValue(func() bool {
	bench := flag.Lookup("test.bench")
	return testing.Testing() && (bench == nil || bench.Value.String() == "")
})

// checkIncremental panics when an edit's incremental text differs from
// serializing the document in full, which means a node changed without going
// through the tracked operations.
func checkIncremental(d *Document, got *docText) {
	want, err := d.text(nil)
	if err != nil {
		panic(err)
	}
	if got.equal(want) {
		return
	}
	panic("ble: incremental text differs from a full serialization: " + firstDifference(got, want))
}

func firstDifference(got, want *docText) string {
	if !bytes.Equal(got.head, want.head) || !bytes.Equal(got.tail, want.tail) {
		return "document-level text"
	}
	if len(got.layers) != len(want.layers) {
		return fmt.Sprintf("%d layers, want %d", len(got.layers), len(want.layers))
	}
	for i, n := range want.layers {
		if got.layers[i] != n {
			return fmt.Sprintf("layer %d is %q, want %q", i, got.layers[i].ID, n.ID)
		}
		if bytes.Equal(got.chunks[i], want.chunks[i]) {
			continue
		}
		g, w := bytes.Split(got.chunks[i], []byte("\n")), bytes.Split(want.chunks[i], []byte("\n"))
		for j := range max(len(g), len(w)) {
			if j >= len(g) || j >= len(w) || !bytes.Equal(g[j], w[j]) {
				line := w
				if j >= len(w) {
					line = g
				}
				return fmt.Sprintf("layer %q, node %s was changed without a tracked operation", n.ID, lineID(line[min(j, len(line)-1)]))
			}
		}
	}
	return "unknown"
}

// lineID returns the id a node's line of text starts with.
func lineID(line []byte) string {
	_, rest, ok := bytes.Cut(line, []byte(`"id":`))
	if !ok {
		return "?"
	}
	id, _, _ := bytes.Cut(rest, []byte(","))
	return string(id)
}

// EditSimple is Edit for a change that cannot fail.
func (w *Workspace) EditSimple(label string, fn func(d *Document)) error {
	return w.Edit(label, func(d *Document) error { fn(d); return nil })
}

// BeginGesture starts accumulating every edit until EndGesture; the whole
// gesture is a single undo step labeled by the last edit. Nested begins are
// ignored.
func (w *Workspace) BeginGesture() { w.gesture = true }

// EndGesture closes the gesture begun by BeginGesture, filing its
// accumulated edits as one undo step.
func (w *Workspace) EndGesture() {
	if !w.gesture {
		return
	}
	st := w.open
	w.gesture, w.open = false, nil
	if st == nil {
		return
	}
	if len(w.Doc.Sections()) > 0 {
		// Fit what the gesture left, as part of its step.
		w.fitAll = true
		fitted, changed, err := w.apply(st.label, func(*Document) error { return nil }, true)
		w.fitAll = false
		if err == nil && changed {
			st.merge(fitted)
			if w.OnChange != nil {
				w.OnChange()
			}
		}
	}
	w.push(st)
}

// Coalesce merges the next Edit into the previous undo step when the
// key matches (e.g. typing into the same field).
func (w *Workspace) Coalesce(key string) { w.coalesce = key }

func (w *Workspace) push(st *step) {
	st.key = w.coalesce
	w.coalesce = ""
	w.redo = nil
	top := len(w.undo) - 1
	if st.key != "" && top >= 0 && w.undo[top].key == st.key && w.undo[top].added != nil {
		w.undo[top].merge(st)
		w.undo[top].label = st.label
		return
	}
	if top >= 0 {
		w.undo[top].added = nil
	}
	w.undo = append(w.undo, st)
	if len(w.undo) > 500 {
		w.undo = slices.Delete(w.undo, 0, len(w.undo)-500)
	}
}

// UndoDepth is the number of steps Undo can take back.
func (w *Workspace) UndoDepth() int { return len(w.undo) }

// RedoDepth is the number of undone steps Redo can apply again.
func (w *Workspace) RedoDepth() int { return len(w.redo) }

// HistoryLabels returns the labels of the undo and redo steps, oldest first.
func (w *Workspace) HistoryLabels() (undo, redo []string) {
	for _, t := range w.undo {
		undo = append(undo, t.label)
	}
	for _, t := range w.redo {
		redo = append(redo, t.label)
	}
	return undo, redo
}

// UndoLabel returns the label of the next undo step, or "" when there is
// none.
func (w *Workspace) UndoLabel() string {
	if len(w.undo) == 0 {
		return ""
	}
	return w.undo[len(w.undo)-1].label
}

// RedoLabel returns the label of the next redo step, or "" when there is
// none.
func (w *Workspace) RedoLabel() string {
	if len(w.redo) == 0 {
		return ""
	}
	return w.redo[len(w.redo)-1].label
}

// ClearHistory forgets every undo and redo step, as when the design is
// replaced by one the steps do not describe.
func (w *Workspace) ClearHistory() {
	w.undo, w.redo, w.open, w.gesture, w.coalesce = nil, nil, nil, false, ""
}

// UndoBefore returns the label of the undo step back steps before the latest
// (0 is the latest) and a copy of the design as it was before that step.
// It returns ErrNoStep when the history has no such step.
func (w *Workspace) UndoBefore(back int) (label string, doc *Document, err error) {
	i := len(w.undo) - 1 - back
	if back < 0 || i < 0 {
		return "", nil, ErrNoStep
	}
	doc = w.Doc.Clone()
	if w.open != nil {
		if err := doc.applyStep(w.open); err != nil {
			return "", nil, err
		}
	}
	for _, s := range slices.Backward(w.undo[i:]) {
		if err := doc.applyStep(s); err != nil {
			return "", nil, err
		}
	}
	if err := doc.Validate(); err != nil {
		return "", nil, err
	}
	return w.undo[i].label, doc, nil
}

// Undo reverts the latest step and reports whether it did. It does nothing
// during a gesture. A step that no longer applies stays in history and reports
// its error through OnHistoryError without changing the document.
func (w *Workspace) Undo() bool { return w.travel(&w.undo, &w.redo, "undo") }

// Redo reapplies the latest undone step, with the same result and failures as
// Undo.
func (w *Workspace) Redo() bool { return w.travel(&w.redo, &w.undo, "redo") }

// travel applies the latest of from as an edit and files what that edit
// recorded, which reverses the step, on to.
func (w *Workspace) travel(from, to *[]*step, verb string) bool {
	if w.gesture || len(*from) == 0 {
		return false
	}
	s := (*from)[len(*from)-1]
	if err := s.ensure(); err != nil {
		if w.OnHistoryError != nil {
			//nolint:staticcheck // shown to the person as a sentence
			w.OnHistoryError(fmt.Errorf("Cannot %s %q: its saved history could not be read: %w. No changes applied", verb, s.label, err))
		}
		return false
	}
	reverse, changed, err := w.apply(s.label, func(d *Document) error { return d.applyStep(s) }, false)
	if err != nil {
		if w.OnHistoryError != nil {
			//nolint:staticcheck // shown to the person as a sentence
			w.OnHistoryError(fmt.Errorf("Cannot %s %q with the current libraries: %w. No changes applied", verb, s.label, err))
		}
		return false
	}
	if !changed {
		reverse = newStep(s.label, map[string][]byte{}, map[string][]string{})
	}
	reverse.label, reverse.key = s.label, s.key
	*from = slices.Delete(*from, len(*from)-1, len(*from))
	*to = append(*to, reverse)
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

// MoveNode places n at index among parent (nil = top level)'s children as
// one undo step labeled label.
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
	d.Move(n, parent, index)
	return nil
}

// Delete removes nodes and their layer metadata as one undo step.
func (w *Workspace) Delete(nodes ...*Node) error {
	return w.Edit("Delete", func(d *Document) error {
		for _, n := range nodes {
			n.Remove()
			d.dropLayerMetadata(n)
		}
		return nil
	})
}

// Group wraps sibling nodes in a new group node and returns it.
func (w *Workspace) Group(nodes []*Node, label string) (*Node, error) {
	return w.wrap(label, "group", nodes, &Node{Type: "group", props: map[string]any{}})
}

// WrapInFrame wraps sibling nodes in a new frame node and returns it.
func (w *Workspace) WrapInFrame(nodes []*Node) (*Node, error) {
	return w.wrap("Wrap in frame", "wrap", nodes, &Node{Type: "frame", props: map[string]any{"layout": "none"}})
}

// wrap moves sibling nodes, in order, into container, which takes the first
// one's place.
func (w *Workspace) wrap(label, verb string, nodes []*Node, container *Node) (*Node, error) {
	if len(nodes) == 0 {
		return nil, errors.New("nothing to " + verb)
	}
	err := w.Edit(label, func(d *Document) error {
		parent := nodes[0].parent
		index := nodes[0].Index()
		for _, n := range nodes {
			if n.parent != parent {
				return fmt.Errorf("can only %s siblings", verb)
			}
		}
		d.Insert(parent, index, container)
		for _, n := range nodes {
			d.Move(n, container, len(container.children))
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return container, nil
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
			d.dissolve(n)
		}
		return nil
	})
}

// dissolve takes n out of the document, putting its children in its place,
// and returns a func that puts it back as it was. Undo removals in the reverse
// order of making them.
func (d *Document) dissolve(n *Node) (restore func()) {
	parent, at := n.parent, n.Index()
	kids := slices.Clone(n.children)
	n.Remove()
	for i, k := range kids {
		d.Move(k, parent, at+i)
	}
	return func() {
		d.Insert(parent, at, n)
		for i, k := range kids {
			d.Move(k, n, i)
		}
	}
}

// Instantiate inserts a ref instance of the reusable component originID
// under parent at position (x, y) and returns it.
func (w *Workspace) Instantiate(originID string, parent *Node, x, y float64) (*Node, error) {
	var inst *Node
	err := w.Edit("Insert instance", func(d *Document) error {
		if d.Reusable(originID) == nil {
			return fmt.Errorf("no reusable component %q", originID)
		}
		inst = &Node{Type: "ref", props: map[string]any{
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
			if c.props != nil {
				c.SetProps(rebaseImageURLs(c.props, d.dir, d.dir).(map[string]any))
			}
			return true
		})
		// Detached nodes must not keep reusable markers or slot flags
		// that would re-link them to the source, and every descendant
		// needs a fresh id (clone ids collide with the origin's).
		newID := d.IDAllocator()
		clone.Each(func(c *Node) bool {
			if c != clone {
				c.Set("reusable", nil)
				c.ID = newID(c.Type)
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
