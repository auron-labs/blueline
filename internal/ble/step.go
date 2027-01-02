package ble

// step.go holds the undo step: what an edit changed, node by node, recorded
// as the document was before it. Applying a step through the tracked
// operations is itself an edit, so what that edit records is the step that
// reverses it.

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
)

// step records the design as it was before an edit, only where the edit
// touched it. It holds text and IDs, never nodes, so it is plain data.
type step struct {
	// id names the step in saved undo history. rev grows each time the step
	// takes in a later edit, so a saved copy can be told from the current one.
	id    string
	rev   int
	label string
	key   string // coalescing key; equal keys merge

	// nodes maps the ID of each touched node that existed before the step to
	// its own line of the document: ID, type and properties, no children.
	nodes map[string][]byte
	// lists maps the ID of each parent whose child list changed to its child
	// IDs, in order, before the step. The document's own list has the key "",
	// which no node can have.
	lists map[string][]string
	// removed holds the text of each subtree the step detached and left
	// detached.
	removed [][]byte
	// head is the document-level text before the step, set when it changed.
	head []byte

	// added holds the IDs of the nodes the step created, which have no entry
	// above. It is kept only while the step can still grow, so that an edit
	// merged into it does not mistake them for nodes that existed before.
	added map[string]bool

	// load reads the step's saved content, which is not in memory until the
	// step is first applied. See ensure.
	load func() ([]byte, error)
}

// ErrNoStep is returned by UndoBefore when the history has no such step.
var ErrNoStep = errors.New("no such undo step")

// merge adds what a later edit touched for the first time. Whatever the step
// already holds is the state before it, and whatever the step created was
// absent then.
func (s *step) merge(later *step) {
	s.rev++
	for id, line := range later.nodes {
		if _, ok := s.nodes[id]; !ok && !s.added[id] {
			s.nodes[id] = line
		}
	}
	for id, ids := range later.lists {
		if _, ok := s.lists[id]; !ok && !s.added[id] {
			s.lists[id] = ids
		}
	}
	for _, text := range later.removed {
		if !s.added[textID(text)] {
			s.removed = append(s.removed, text)
		}
	}
	if s.head == nil {
		s.head = later.head
	}
	if len(later.added) > 0 {
		if s.added == nil {
			s.added = map[string]bool{}
		}
		maps.Copy(s.added, later.added)
	}
}

// textID returns the ID a node's text starts with.
func textID(text []byte) string {
	quoted := bytes.TrimPrefix(text, []byte(`{"id":`))
	var id string
	_ = json.Unmarshal(quoted[:jsonStringLen(quoted)], &id)
	return id
}

func newStep(label string, nodes map[string][]byte, lists map[string][]string) *step {
	return &step{id: rand.Text(), label: label, nodes: nodes, lists: lists}
}

// recording is what the tracked operations touched during one edit, with
// what the step needs of it. It lives until the edit commits.
type recording struct {
	// touched maps each node whose properties changed to the layer it was in
	// when first touched, where its line in the earlier text most likely is.
	touched map[*Node]*Node
	// lists holds the child IDs of each parent, captured before its list first
	// changed. The document is the nil key.
	lists map[*Node][]string
	// removed holds the nodes detached during the edit.
	removed []*Node
	// fresh holds the nodes that did not exist before the edit, which have no
	// earlier state to record.
	fresh map[*Node]bool
	// how says in what way the properties of each touched node changed.
	how map[*Node]Touch
}

func newRecording() *recording {
	return &recording{touched: map[*Node]*Node{}, lists: map[*Node][]string{}, fresh: map[*Node]bool{}, how: map[*Node]Touch{}}
}

// markFresh marks n and its descendants as new. Nodes already in live are not
// new, even inside a subtree that is: a restored subtree has them put back.
func (r *recording) markFresh(n *Node, live *Document) {
	n.Each(func(c *Node) bool {
		if live != nil && c.doc == live {
			return false
		}
		r.fresh[c] = true
		return true
	})
}

// recordList captures parent's child IDs, before the first change to them.
func (r *recording) recordList(d *Document, parent *Node) {
	if r.fresh[parent] {
		return
	}
	if _, ok := r.lists[parent]; ok {
		return
	}
	kids := d.Children
	if parent != nil {
		kids = parent.children
	}
	ids := make([]string, len(kids))
	for i, k := range kids {
		ids[i] = k.ID
	}
	r.lists[parent] = ids
}

// recordReplaced records that d's layers are about to be replaced.
func (r *recording) recordReplaced(d *Document) {
	r.recordList(d, nil)
	for _, n := range d.Children {
		if !r.fresh[n] {
			r.removed = append(r.removed, n)
		}
	}
}

// step builds the step for an edit that turned before into after.
func (r *recording) step(d *Document, label string, before, after *docText, trackAdded bool) (*step, error) {
	s := newStep(label, r.beforeLines(before), make(map[string][]string, len(r.lists)))
	for parent, ids := range r.lists {
		id := ""
		if parent != nil {
			id = parent.ID
		}
		s.lists[id] = ids
	}
	var buf bytes.Buffer
	jw := newJSONWriter(&buf)
	seen := map[*Node]bool{}
	for _, n := range r.removed {
		if seen[n] || d.attached(n) {
			continue
		}
		seen[n] = true
		buf.Reset()
		if err := writeNodeLine(jw, n, 0); err != nil {
			return nil, err
		}
		s.removed = append(s.removed, bytes.Clone(bytes.TrimLeft(buf.Bytes(), "\n ")))
	}
	if !bytes.Equal(before.head, after.head) || !bytes.Equal(before.tail, after.tail) {
		s.head = slices.Concat(before.head, before.tail)
	}
	if trackAdded {
		s.added = make(map[string]bool, len(r.fresh))
		for n := range r.fresh {
			s.added[n.ID] = true
		}
	}
	return s, nil
}

// attached reports whether n is in d's layer tree.
func (d *Document) attached(n *Node) bool {
	return slices.Contains(d.Children, n.layer())
}

// beforeLines returns the line of each touched node that exists in the text
// before the edit. A node's line is taken from that text, not from the live
// node, which may have been changed in place before it was set.
func (r *recording) beforeLines(before *docText) map[string][]byte {
	lines := make(map[string][]byte, len(r.touched))
	byChunk := map[int][]string{}
	var missing []string
	for n, layer := range r.touched {
		if i := slices.Index(before.layers, layer); i >= 0 {
			byChunk[i] = append(byChunk[i], n.ID)
		} else {
			missing = append(missing, n.ID)
		}
	}
	for i, ids := range byChunk {
		missing = append(missing, nodeLines(before.chunks[i], ids, lines)...)
	}
	// A node that changed layers during the edit is not in the layer it was
	// last seen in.
	for _, chunk := range before.chunks {
		if len(missing) == 0 {
			break
		}
		missing = nodeLines(chunk, missing, lines)
	}
	return lines
}

// scanThreshold is the number of nodes to find in one layer above which the
// layer is read once instead of searched for each.
const scanThreshold = 8

// nodeLines puts into lines the line of each of ids found in chunk, and
// returns the ids it did not find.
//
// A node's line starts with {"id":<id>,"type": after the indent of its own
// line. Values are compact and escape a line break, so that text is found
// nowhere else.
func nodeLines(chunk []byte, ids []string, lines map[string][]byte) (missing []string) {
	if len(ids) > scanThreshold {
		return scanNodeLines(chunk, ids, lines)
	}
	for _, id := range ids {
		if line, ok := nodeLine(chunk, id); ok {
			lines[id] = line
		} else {
			missing = append(missing, id)
		}
	}
	return missing
}

func nodeLine(chunk []byte, id string) ([]byte, bool) {
	from, _, ok := nodeLineSpan(chunk, id)
	if !ok {
		return nil, false
	}
	return ownLine(chunk[from:]), true
}

// nodeLineSpan is where in chunk the line of the node id is, from its brace
// up to its line break.
func nodeLineSpan(chunk []byte, id string) (from, to int, ok bool) {
	needle := append([]byte(`{"id":`), appendJSONString(nil, id)...)
	needle = append(needle, `,"type":`...)
	for from := 0; ; {
		i := bytes.Index(chunk[from:], needle)
		if i < 0 {
			return 0, 0, false
		}
		i += from
		// A node's line is indented; the same text in a value is not.
		if i > 0 && chunk[i-1] == ' ' {
			to := len(chunk)
			if end := bytes.IndexByte(chunk[i:], '\n'); end >= 0 {
				to = i + end
			}
			return i, to, true
		}
		from = i + 1
	}
}

func scanNodeLines(chunk []byte, ids []string, lines map[string][]byte) []string {
	want := make(map[string]string, len(ids))
	for _, id := range ids {
		want[string(appendJSONString(nil, id))] = id
	}
	const prefix = `{"id":`
	for pos := 0; pos < len(chunk) && len(want) > 0; {
		end := bytes.IndexByte(chunk[pos:], '\n')
		if end < 0 {
			end = len(chunk) - pos
		}
		line := bytes.TrimLeft(chunk[pos:pos+end], " ")
		pos += end + 1
		if !bytes.HasPrefix(line, []byte(prefix)) {
			continue
		}
		quoted := line[len(prefix):]
		quoted = quoted[:jsonStringLen(quoted)]
		if id, ok := want[string(quoted)]; ok {
			lines[id] = ownLine(line)
			delete(want, string(quoted))
		}
	}
	return slices.Collect(maps.Values(want))
}

// jsonStringLen returns the length of the JSON string at the start of b.
func jsonStringLen(b []byte) int {
	for i := 1; i < len(b); i++ {
		switch b[i] {
		case '\\':
			i++
		case '"':
			return i + 1
		}
	}
	return len(b)
}

// ownLine returns the node line text starts with, as a copy: up to its line
// break, and closed when its children follow on the lines below.
func ownLine(text []byte) []byte {
	const children = `,"children":[`
	if end := bytes.IndexByte(text, '\n'); end >= 0 {
		text = text[:end]
	}
	if bytes.HasSuffix(text, []byte(children)) {
		return append(bytes.Clone(text[:len(text)-len(children)]), '}')
	}
	return bytes.Clone(bytes.TrimSuffix(text, []byte(",")))
}

// applyStep makes the changes that restore the state before s, through the
// tracked operations.
func (d *Document) applyStep(s *step) error {
	if err := s.ensure(); err != nil {
		return err
	}
	rec := d.changes.rec
	removed := make([]*Node, len(s.removed))
	for i, text := range s.removed {
		n, err := parseNodeText(text)
		if err != nil {
			return err
		}
		if rec != nil {
			rec.markFresh(n, nil)
		}
		removed[i] = n
	}
	want := map[string]bool{}
	for id, ids := range s.lists {
		want[id] = true
		for _, kid := range ids {
			want[kid] = true
		}
	}
	for id := range s.nodes {
		want[id] = true
	}
	delete(want, "")
	found := d.findNodes(want, removed)

	type list struct {
		parent *Node
		kids   []*Node
	}
	var lists []list
	for _, id := range slices.Sorted(maps.Keys(s.lists)) {
		var parent *Node
		if id != "" {
			if parent = found[id]; parent == nil {
				return fmt.Errorf("node %q is missing", id)
			}
		}
		kids := make([]*Node, len(s.lists[id]))
		for i, kid := range s.lists[id] {
			if kids[i] = found[kid]; kids[i] == nil {
				return fmt.Errorf("node %q is missing", kid)
			}
		}
		lists = append(lists, list{parent, kids})
	}
	// Detach everything that moves before attaching anything: a node put under
	// one of its current descendants would otherwise make a cycle until the
	// list that moves that descendant is applied.
	for _, l := range lists {
		d.detachMoved(l.parent, l.kids)
	}
	for _, l := range lists {
		d.setChildren(l.parent, l.kids)
	}
	for _, id := range slices.Sorted(maps.Keys(s.nodes)) {
		n := found[id]
		if n == nil {
			return fmt.Errorf("node %q is missing", id)
		}
		line, err := parseNodeText(s.nodes[id])
		if err != nil {
			return err
		}
		n.SetProps(line.props)
	}
	if s.head != nil {
		return d.restoreHead(s.head)
	}
	return nil
}

// parseNodeText parses the text of one node, with its subtree if it has one.
func parseNodeText(text []byte) (*Node, error) {
	n, err := decodeNode(text)
	if err != nil {
		return nil, fmt.Errorf("undo step: %w", err)
	}
	return n, nil
}

// findNodes returns the nodes with the wanted IDs. The removed subtrees come
// first, in the order they were removed, then the design: a node the step
// replaced with another of the same ID is found as it was.
func (d *Document) findNodes(want map[string]bool, removed []*Node) map[string]*Node {
	found := make(map[string]*Node, len(want))
	// An edit usually touches one or two nodes, whose ids are faster to
	// compare than to look up.
	var few []string
	if len(want) <= 4 {
		few = slices.Collect(maps.Keys(want))
	}
	take := func(n *Node) bool {
		if len(found) == len(want) {
			return false
		}
		if few != nil && !slices.Contains(few, n.ID) {
			return true
		}
		if _, ok := found[n.ID]; !ok && want[n.ID] {
			found[n.ID] = n
		}
		return true
	}
	for _, r := range removed {
		r.Each(take)
	}
	d.EachNode(take)
	return found
}

// detachMoved detaches the children of parent (nil is the document) that kids
// does not list, and the nodes kids lists that are somewhere else.
func (d *Document) detachMoved(parent *Node, kids []*Node) {
	keep := make(map[*Node]bool, len(kids))
	for _, k := range kids {
		keep[k] = true
	}
	for _, c := range slices.Clone(d.childList(parent)) {
		if !keep[c] {
			c.Remove()
		}
	}
	for _, k := range kids {
		if k.parent != parent && d.listed(k) {
			k.Remove()
		}
	}
}

func (d *Document) childList(parent *Node) []*Node { return *d.childSlot(parent) }

// listed reports whether n is in one of the document's child lists.
func (d *Document) listed(n *Node) bool {
	return n.parent != nil || slices.Contains(d.Children, n)
}

// childSlot is the child list of parent (nil is the document's top level).
func (d *Document) childSlot(parent *Node) *[]*Node {
	if parent == nil {
		return &d.Children
	}
	return &parent.children
}

// setChildren makes kids the child list of parent (nil is the document), once
// detachMoved has removed what does not belong.
func (d *Document) setChildren(parent *Node, kids []*Node) {
	for i, k := range kids {
		if cur := d.childList(parent); i < len(cur) && cur[i] == k {
			continue
		}
		if k.parent == parent && d.listed(k) {
			k.Remove() // in the list at another position
		}
		d.Insert(parent, i, k)
	}
}

// restoreHead restores the document-level state from text, loading the
// libraries again if the imports changed.
func (d *Document) restoreHead(text []byte) error {
	raw, _, err := decodeDocument(text)
	if err != nil {
		return fmt.Errorf("undo step: %w", err)
	}
	prev := &Document{dir: d.dir, Imports: d.Imports, libs: d.libs}
	d.Version, d.Themes, d.Variables, d.Blueline = raw.Version, raw.Themes, raw.Variables, raw.Blueline
	d.Imports = raw.Imports
	d.touch()
	if maps.Equal(prev.Imports, d.Imports) {
		return nil
	}
	return d.loadLibrariesFrom(map[string]bool{}, prev)
}
