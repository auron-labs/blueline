package ble

import (
	"errors"
	"fmt"
	"strings"
)

// maxNodes is the most nodes a document may hold.
const maxNodes = 100000

// validIndex is what validating a document gathered from each of its
// top-level layers, and every node by id. A workspace keeps it from one edit
// to the next, so that an edit to one layer validates that layer again and
// not every other.
type validIndex struct {
	doc    *Document
	layers map[*Node]*layerIndex
	ids    map[string]*Node
}

// layerIndex is what validation gathers from one top-level layer.
type layerIndex struct {
	// chunk is the layer's text in the document text committed with this
	// index, held so that its memory cannot be reused for other text: while
	// the committed text still holds this very chunk, the layer is unchanged.
	chunk []byte
	nodes []*Node
	// ids and types are each node's id and type, in nodes' order, as
	// indexed. They are public fields, which an edit may set without a
	// tracked operation.
	ids, types []string
	refs       []*Node
	// targets holds the top-level layer of each ref's target when it was
	// last checked, nil for a library's: a ref and target that no edit has
	// touched since need no check.
	targets []*Node
	// targetIDs is the id each ref names, as indexed.
	targetIDs []string
	// edges are the component graph's edges from this layer: a component and
	// what it instantiates.
	edges [][2]string
}

// validateIndexed validates d as validate does, reusing from prev the index
// of every layer that is not in changed and that keep reports unchanged since
// prev was taken; i is the layer's index in d.Children. prev must be the index
// of the last successful validation of d; it is modified, so on an error the
// caller must drop it. With a nil prev, every layer is indexed anew and the
// error is the first validate finds.
func (d *Document) validateIndexed(changed map[*Node]bool, prev *validIndex, keep func(i int, layer *Node, li *layerIndex) bool) (*validIndex, error) {
	if err := d.validateHead(); err != nil {
		return nil, err
	}
	idx := &validIndex{doc: d, layers: make(map[*Node]*layerIndex, len(d.Children))}
	fresh := make([]bool, len(d.Children))
	if prev == nil {
		idx.ids = make(map[string]*Node, min(d.NodeCount(), maxNodes))
		for i := range fresh {
			fresh[i] = true
		}
	} else {
		idx.ids = prev.ids
		for i, layer := range d.Children {
			if li, ok := prev.layers[layer]; ok && changed != nil && !changed[layer] && keep(i, layer, li) && li.current() {
				idx.layers[layer] = li
				continue
			}
			fresh[i] = true
		}
		// Forget the nodes of every layer indexed anew or gone. The last
		// validation passed, so each id was held by one node.
		for layer, li := range prev.layers {
			if idx.layers[layer] == li {
				continue
			}
			for i, n := range li.nodes {
				if idx.ids[li.ids[i]] == n {
					delete(idx.ids, li.ids[i])
				}
			}
		}
	}
	count := 0
	for _, li := range idx.layers {
		count += len(li.nodes)
	}
	for i, layer := range d.Children {
		if !fresh[i] {
			continue
		}
		li, err := d.indexLayer(layer, idx.ids, &count, changed == nil || changed[layer])
		if err != nil {
			return nil, err
		}
		idx.layers[layer] = li
	}
	// Refs are checked once every id is known, so that a ref may target a
	// node after it. A ref in a kept layer is checked again when its target
	// may have changed: it is in a library, or in a layer indexed anew.
	var anew map[*Node]bool
	for i, layer := range d.Children {
		if fresh[i] && prev != nil {
			if anew == nil {
				anew = map[*Node]bool{}
			}
			anew[layer] = true
		}
	}
	// imported holds the library components found so far: many refs share one.
	imported := map[string]*Node{}
	kept := func(layer *Node) bool { return idx.layers[layer] != nil && !anew[layer] }
	for i, layer := range d.Children {
		li := idx.layers[layer]
		for j, n := range li.refs {
			if !fresh[i] && li.targets[j] != nil && kept(li.targets[j]) {
				continue
			}
			if !fresh[i] && imported[li.targetIDs[j]] != nil {
				continue // the ref passed, and its target is still there
			}
			target, err := d.checkRef(n, idx.ids, imported)
			if err != nil {
				return nil, err
			}
			li.targets[j] = nil
			if target.doc == d && idx.ids[target.ID] == target {
				li.targets[j] = target.layer()
			}
		}
	}
	if err := idx.checkRefCycles(); err != nil {
		return nil, err
	}
	if err := d.validateResponsive(idx.ids); err != nil {
		return nil, err
	}
	return idx, nil
}

// validateHead checks the document-level Blueline data.
func (d *Document) validateHead() error {
	if d.Blueline == nil {
		return nil
	}
	if d.Blueline.SchemaVersion != BluelineSchemaVersion {
		return fmt.Errorf("unsupported blueline schema version %d (supported: %d)", d.Blueline.SchemaVersion, BluelineSchemaVersion)
	}
	if d.Blueline.Art != nil && (d.Blueline.DesignSystem != nil || d.Blueline.ComponentLibrary != nil) {
		return errors.New("an art file cannot also be a design system")
	}
	if err := validateComments(d.Blueline.Comments); err != nil {
		return err
	}
	if _, blank := d.Blueline.Metadata[""]; blank {
		return errors.New("metadata keys must not be empty")
	}
	if err := validateLayerMetadata(d.Blueline.LayerMetadata); err != nil {
		return err
	}
	if alias := d.Blueline.DesignSystemAlias; alias != "" {
		if d.Imports[alias] == "" {
			return fmt.Errorf("design system alias %q has no import", alias)
		}
		if lib := d.Library(alias); lib != nil && lib.DesignSystem() == nil {
			return fmt.Errorf("library %q is not a design system", alias)
		}
	}
	return nil
}

// indexLayer checks each node of layer, adding it to ids, and gathers the
// layer's refs and component graph edges. count is the number of nodes seen
// so far. geometry checks that literal geometry is finite.
func (d *Document) indexLayer(layer *Node, ids map[string]*Node, count *int, geometry bool) (*layerIndex, error) {
	size := 0
	layer.Each(func(*Node) bool { size++; return true })
	size = min(size, maxNodes)
	li := &layerIndex{nodes: make([]*Node, 0, size), ids: make([]string, 0, size), types: make([]string, 0, size)}
	var verr error
	layer.Each(func(n *Node) bool {
		*count++
		if *count > maxNodes {
			verr = fmt.Errorf("document exceeds %d nodes", maxNodes)
			return false
		}
		if n.ID == "" {
			verr = errors.New("node missing id")
			return false
		}
		if strings.ContainsRune(n.ID, '/') {
			verr = fmt.Errorf("id %q must not contain '/'", n.ID)
			return false
		}
		if _, dup := ids[n.ID]; dup {
			verr = fmt.Errorf("duplicate id %q", n.ID)
			return false
		}
		ids[n.ID] = n
		li.nodes, li.ids, li.types = append(li.nodes, n), append(li.ids, n.ID), append(li.types, n.Type)
		if !nodeTypes[n.Type] {
			verr = fmt.Errorf("node %q has unknown type %q", n.ID, n.Type)
			return false
		}
		if n.Type == SectionType && (n.parent != nil || len(n.children) > 0 || n.Reusable()) {
			verr = fmt.Errorf("section %q must be a top-level layer, with no children and not a component", n.ID)
			return false
		}
		if geometry {
			for _, k := range [...]string{"x", "y", "width", "height", "rotation"} {
				if v, ok := n.Num(k); ok && !finite(v) {
					verr = fmt.Errorf("node %q has non-finite %s", n.ID, k)
					return false
				}
			}
		}
		if n.Type == "ref" {
			li.refs, li.targets = append(li.refs, n), append(li.targets, nil)
			li.targetIDs = append(li.targetIDs, n.RefID())
			li.edges = appendRefEdges(li.edges, n)
		}
		return true
	})
	return li, verr
}

// current reports whether every node of the layer still has the id and type
// it was indexed with.
func (li *layerIndex) current() bool {
	for i, n := range li.nodes {
		if n.ID != li.ids[i] || n.Type != li.types[i] {
			return false
		}
	}
	return true
}

// checkRef checks that ref n targets an existing reusable node other than
// itself, and returns the target.
func (d *Document) checkRef(n *Node, ids, imported map[string]*Node) (*Node, error) {
	ref := n.RefID()
	if ref == "" {
		return nil, fmt.Errorf("ref %q has no target", n.ID)
	}
	target := ids[ref]
	if strings.IndexByte(ref, ':') > 0 {
		if target = imported[ref]; target == nil {
			target = d.Find(ref)
		}
	}
	if target == nil {
		return nil, fmt.Errorf("ref %q targets missing node %q", n.ID, ref)
	}
	if !target.Placeable() {
		return nil, fmt.Errorf("ref %q targets non-reusable node %q", n.ID, ref)
	}
	if strings.IndexByte(ref, ':') > 0 {
		imported[ref] = target
	}
	if n.Placeable() && ref == n.ID {
		return nil, fmt.Errorf("ref %q targets itself", n.ID)
	}
	return target, nil
}

// layer is the top-level layer holding n.
func (n *Node) layer() *Node {
	for n.parent != nil {
		n = n.parent
	}
	return n
}

// appendRefEdges adds the component graph's edges from ref n: from the
// component holding it, and from n itself when it is reusable, to every
// component n and its overrides instantiate.
func appendRefEdges(edges [][2]string, n *Node) [][2]string {
	targets := []string{n.RefID()}
	var visitSpec func(map[string]any)
	visitSpec = func(spec map[string]any) {
		if spec["type"] == "ref" {
			if id, ok := spec["ref"].(string); ok {
				targets = append(targets, id)
			}
		}
		if descendants, ok := spec["descendants"].(map[string]any); ok {
			for _, value := range descendants {
				if child, ok := value.(map[string]any); ok {
					visitSpec(child)
				}
			}
		}
		if children, ok := spec["children"].([]any); ok {
			for _, value := range children {
				if child, ok := value.(map[string]any); ok {
					visitSpec(child)
				}
			}
		}
	}
	visitSpec(n.props)
	if holder := n.componentOwner(); holder != nil {
		for _, t := range targets {
			edges = append(edges, [2]string{holder.ID, t})
		}
	}
	if n.Placeable() {
		for _, t := range targets {
			edges = append(edges, [2]string{n.ID, t})
		}
	}
	return edges
}

// checkRefCycles rejects reusable nodes that (transitively) contain an
// instance of themselves — expansion would not terminate.
func (idx *validIndex) checkRefCycles() error {
	graph := map[string][]string{}
	for _, layer := range idx.doc.Children {
		for _, e := range idx.layers[layer].edges {
			graph[e[0]] = append(graph[e[0]], e[1])
		}
	}
	visiting := map[string]bool{}
	done := map[string]bool{}
	var visit func(id string) error
	visit = func(id string) error {
		if done[id] {
			return nil
		}
		if visiting[id] {
			return fmt.Errorf("component %q instantiates itself (cycle)", id)
		}
		visiting[id] = true
		for _, next := range graph[id] {
			if err := visit(next); err != nil {
				return err
			}
		}
		visiting[id] = false
		done[id] = true
		return nil
	}
	for id := range graph {
		if err := visit(id); err != nil {
			return err
		}
	}
	return nil
}

// seal records each layer's chunk of text, the document text committed
// with this index. It reports false when text does not cover the index's
// layers, and the index cannot be kept.
func (idx *validIndex) seal(text *docText) bool {
	if len(text.layers) != len(idx.layers) {
		return false
	}
	for i, layer := range text.layers {
		li, ok := idx.layers[layer]
		if !ok {
			return false
		}
		li.chunk = text.chunks[i]
	}
	return true
}

// sameChunk reports whether a and b are the same memory, not just equal text.
func sameChunk(a, b []byte) bool {
	return len(a) > 0 && len(a) == len(b) && &a[0] == &b[0]
}
