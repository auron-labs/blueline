package ble

// check_duplicates.go finds repeated subtrees that may be worth turning into
// reusable components. The index is built once for an immutable document;
// detection then compares any number of those indexes without walking their
// documents again.

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"math"
	"slices"
	"strings"
)

const (
	minComponentCandidateNodes    = 4
	maxVariantDifferences         = 2
	maxVariantGroupsPerShape      = 64
	maxVariantComparisonsPerShape = 256
)

// ComponentOccurrence is one copy of a repeated subtree.
type ComponentOccurrence struct {
	FilePath string `json:"filePath"`
	NodeID   string `json:"nodeId"`
}

// ComponentOverride is one property whose value differs between the copies.
// Values align with the candidate's occurrences; nil means the property is
// absent there. Path is empty for the repeated subtree's root and otherwise
// uses the representative copy's descendant ids, in the form a ref's
// descendants overrides use. A wire representation may truncate Values and
// set ValuesOmitted to the number of occurrences left out.
type ComponentOverride struct {
	Path          string `json:"path"`
	Property      string `json:"property"`
	Values        []any  `json:"values"`
	ValuesOmitted int    `json:"valuesOmitted,omitempty"`
}

// ComponentCandidate describes a repeated subtree. Count is the number of
// surviving occurrences after copies contained in a larger repeated subtree
// are set aside, Nodes the number of nodes in one occurrence, Files the number
// of files the occurrences span, and Variant whether exact copies were merged
// with near-copies whose overridable properties differ slightly. Detection
// itself returns every occurrence. A wire representation may truncate
// Occurrences and Overrides, recording how many it left out.
type ComponentCandidate struct {
	Count              int                   `json:"count"`
	Nodes              int                   `json:"nodes"`
	Files              int                   `json:"files"`
	Variant            bool                  `json:"variant"`
	Occurrences        []ComponentOccurrence `json:"occurrences"`
	OccurrencesOmitted int                   `json:"occurrencesOmitted,omitempty"`
	Overrides          []ComponentOverride   `json:"overrides,omitempty"`
	OverridesOmitted   int                   `json:"overridesOmitted,omitempty"`
}

type subtreeHash [sha256.Size]byte

type subtreeNodeInfo struct {
	node       *Node
	exactRoot  subtreeHash // the hash used when this node is the candidate root
	start, end int         // preorder interval, inclusive
	order      int
	size       int
}

// SubtreeIndex is the exact and structural hashes of every eligible subtree
// in one document. Build it from a document no goroutine will mutate again.
type SubtreeIndex struct {
	shapes map[subtreeHash][]*subtreeNodeInfo
	order  int
}

// NewSubtreeIndex indexes d in one post-order pass. Sections, reusable
// component subtrees, and the contents of ref nodes are not candidate roots;
// refs themselves are atomic leaves because their expansion is not part of
// the document tree.
func NewSubtreeIndex(d *Document) *SubtreeIndex {
	index := &SubtreeIndex{shapes: map[subtreeHash][]*subtreeNodeInfo{}}
	if d == nil {
		return index
	}
	b := subtreeIndexer{index: index, leafShapes: map[string]subtreeHash{}}
	for _, root := range d.Children {
		b.add(root, false, false)
	}
	return index
}

// NodeCount returns how many document nodes the indexing pass visited. It is
// a stable proxy for the index's retained document tree when a caller bounds
// cache memory.
func (x *SubtreeIndex) NodeCount() int {
	if x == nil {
		return 0
	}
	return x.order
}

// subtreeIndexer builds one SubtreeIndex, reusing its buffers from node to
// node. The hashes of finished children wait on the stacks for their parent.
type subtreeIndexer struct {
	index         *SubtreeIndex
	leafShapes    map[string]subtreeHash
	exact, shapes []subtreeHash
	keys          []string
	child, root   []byte
	input         []byte
}

// add indexes n and returns its subtree's size. hashed says that an ancestor
// can be a candidate, whose hash covers n; when neither that nor n itself can
// be one, no hash of n is ever compared. A hashed node leaves its exact and
// shape hashes on the stacks.
func (b *subtreeIndexer) add(n *Node, excluded, hashed bool) int {
	x := b.index
	order := x.order
	x.order++
	excluded = excluded || n.Type == SectionType || n.Reusable()
	parentHashed := hashed
	hashed = hashed || !excluded
	base := len(b.exact)
	size := 1
	if n.Type != "ref" {
		for _, child := range n.children {
			size += b.add(child, excluded, hashed)
		}
	}
	if !hashed {
		return size
	}
	candidate := !excluded && size >= minComponentCandidateNodes
	var exactChild, exactRoot, shape subtreeHash
	if parentHashed || candidate {
		b.canonicalProps(n)
		if parentHashed {
			exactChild = b.hash(n.Type, b.child, b.exact[base:])
		}
		if candidate {
			exactRoot = b.hash(n.Type, b.root, b.exact[base:])
		}
		shape = b.shape(n, b.shapes[base:])
	}
	b.exact, b.shapes = b.exact[:base], b.shapes[:base]
	if parentHashed {
		b.exact, b.shapes = append(b.exact, exactChild), append(b.shapes, shape)
	}
	if candidate {
		x.shapes[shape] = append(x.shapes[shape], &subtreeNodeInfo{
			node: n, exactRoot: exactRoot, start: order, end: order + size - 1, order: order, size: size,
		})
	}
	return size
}

// exactPropsIgnored are the properties copies of one component are expected
// to personalize, plus editor metadata that is not part of the drawing.
var exactPropsIgnored = map[string]bool{
	"name":        true,
	"content":     true,
	"icon":        true,
	"descendants": true,
	"reusable":    true,
	"blueline":    true,
}

var rootGeometryIgnored = map[string]bool{"x": true, "y": true, "width": true, "height": true}

// canonicalProps writes n's compared properties as canonical JSON objects:
// child as a parent's hash covers them, and root without the placement that
// copies are expected to differ in.
func (b *subtreeIndexer) canonicalProps(n *Node) {
	b.keys = b.keys[:0]
	for key := range n.props {
		if !exactPropsIgnored[key] {
			b.keys = append(b.keys, key)
		}
	}
	slices.Sort(b.keys)
	b.child, b.root = append(b.child[:0], '{'), append(b.root[:0], '{')
	for _, key := range b.keys {
		if len(b.child) > 1 {
			b.child = append(b.child, ',')
		}
		start := len(b.child)
		b.child = appendJSONString(b.child, key)
		b.child = append(b.child, ':')
		b.child = appendCanonicalJSON(b.child, n.props[key])
		if !rootGeometryIgnored[key] {
			if len(b.root) > 1 {
				b.root = append(b.root, ',')
			}
			b.root = append(b.root, b.child[start:]...)
		}
	}
	b.child, b.root = append(b.child, '}'), append(b.root, '}')
}

// shape hashes only identity-bearing structure. A different component target
// or script can never be a variant of the same subtree.
func (b *subtreeIndexer) shape(n *Node, children []subtreeHash) subtreeHash {
	b.root = append(b.root[:0], '{')
	if n.Type == "ref" {
		if target, ok := n.get("ref"); ok {
			b.root = append(b.root, `"ref":`...)
			b.root = appendCanonicalJSON(b.root, target)
		}
	}
	if uri, ok := n.get("scriptUri"); ok {
		if len(b.root) > 1 {
			b.root = append(b.root, ',')
		}
		b.root = append(b.root, `"scriptUri":`...)
		b.root = appendCanonicalJSON(b.root, uri)
	}
	b.root = append(b.root, '}')
	if len(children) > 0 {
		return b.hash(n.Type, b.root, children)
	}
	// Leaves of one type share a handful of shapes.
	b.child = append(append(append(b.child[:0], n.Type...), 0), b.root...)
	if hash, ok := b.leafShapes[string(b.child)]; ok {
		return hash
	}
	hash := b.hash(n.Type, b.root, nil)
	b.leafShapes[string(b.child)] = hash
	return hash
}

func (b *subtreeIndexer) hash(typ string, props []byte, children []subtreeHash) subtreeHash {
	input := binary.AppendUvarint(b.input[:0], uint64(len(typ)))
	input = append(input, typ...)
	input = binary.AppendUvarint(input, uint64(len(props)))
	input = append(input, props...)
	input = binary.AppendUvarint(input, uint64(len(children)))
	for i := range children {
		input = append(input, children[i][:]...)
	}
	b.input = input
	return sha256.Sum256(input)
}

// SubtreeIndexInput is one indexed design in the input order detection uses
// for representative and occurrence order. Put the design being checked first.
type SubtreeIndexInput struct {
	FilePath string
	Index    *SubtreeIndex
}

type duplicateOccurrence struct {
	file      string
	fileOrder int
	info      *subtreeNodeInfo
}

type duplicateMatch struct {
	hits    []duplicateOccurrence
	size    int
	variant bool
}

// DetectComponentCandidates merges indexed designs and reports their repeated
// subtrees, largest useful pattern first in its working order and finally by
// count times subtree size. Exact matches come first structurally; a variant
// is a group whose aligned copies differ in at most a few overridable
// properties, never in type, child structure, ref target or script.
func DetectComponentCandidates(designs []SubtreeIndexInput) []ComponentCandidate {
	shapes := map[subtreeHash][]duplicateOccurrence{}
	for fileOrder, design := range designs {
		if design.Index == nil {
			continue
		}
		for hash, infos := range design.Index.shapes {
			for _, info := range infos {
				shapes[hash] = append(shapes[hash], duplicateOccurrence{file: design.FilePath, fileOrder: fileOrder, info: info})
			}
		}
	}
	possible := make([]*duplicateMatch, 0, len(shapes))
	for _, hits := range shapes {
		possible = append(possible, matchShapeBucket(hits)...)
	}
	slices.SortFunc(possible, func(a, b *duplicateMatch) int {
		if a.size != b.size {
			return b.size - a.size
		}
		if len(a.hits) != len(b.hits) {
			return len(b.hits) - len(a.hits)
		}
		return compareOccurrence(a.hits[0], b.hits[0])
	})

	type coveredInterval struct{ start, end, size int }
	covered := map[string][]coveredInterval{}
	var accepted []*duplicateMatch
	for _, match := range possible {
		var independent []duplicateOccurrence
		for _, hit := range match.hits {
			contained := false
			for _, interval := range covered[hit.file] {
				if hit.info.start >= interval.start && hit.info.end <= interval.end && hit.info.size < interval.size {
					contained = true
					break
				}
			}
			if !contained {
				independent = append(independent, hit)
			}
		}
		if len(independent) < 2 {
			continue
		}
		match.hits = independent
		accepted = append(accepted, match)
		for _, hit := range independent {
			covered[hit.file] = append(covered[hit.file], coveredInterval{start: hit.info.start, end: hit.info.end, size: hit.info.size})
		}
	}

	slices.SortFunc(accepted, func(a, b *duplicateMatch) int {
		as, bs := len(a.hits)*a.size, len(b.hits)*b.size
		if as != bs {
			return bs - as
		}
		af, bf := occurrenceFileCount(a.hits), occurrenceFileCount(b.hits)
		if af != bf {
			return bf - af
		}
		return compareOccurrence(a.hits[0], b.hits[0])
	})
	out := make([]ComponentCandidate, 0, len(accepted))
	for _, match := range accepted {
		out = append(out, makeComponentCandidate(match))
	}
	return out
}

func matchShapeBucket(hits []duplicateOccurrence) []*duplicateMatch {
	exact := map[subtreeHash][]duplicateOccurrence{}
	for _, hit := range hits {
		exact[hit.info.exactRoot] = append(exact[hit.info.exactRoot], hit)
	}
	keys := make([]subtreeHash, 0, len(exact))
	for key := range exact {
		keys = append(keys, key)
	}
	slices.SortFunc(keys, func(a, b subtreeHash) int {
		if len(exact[a]) != len(exact[b]) {
			return len(exact[b]) - len(exact[a])
		}
		return bytes.Compare(a[:], b[:])
	})
	used := map[subtreeHash]bool{}
	comparisons := 0
	aligned := make([][]alignedNode, min(len(keys), maxVariantGroupsPerShape))
	alignedKey := func(i int) []alignedNode {
		if aligned[i] == nil {
			aligned[i] = alignedNodes(exact[keys[i]][0].info.node)
		}
		return aligned[i]
	}
	var matches []*duplicateMatch
	for i, seed := range keys {
		if used[seed] {
			continue
		}
		used[seed] = true
		groups := []subtreeHash{seed}
		for j, other := range keys[i+1:] {
			if used[other] || i >= maxVariantGroupsPerShape || i+j+1 >= maxVariantGroupsPerShape || comparisons >= maxVariantComparisonsPerShape {
				continue
			}
			comparisons++
			if !variantCompatible(alignedKey(i), alignedKey(i+j+1)) {
				continue
			}
			used[other] = true
			groups = append(groups, other)
		}
		var merged []duplicateOccurrence
		for _, group := range groups {
			merged = append(merged, exact[group]...)
		}
		if len(merged) < 2 {
			continue
		}
		slices.SortFunc(merged, compareOccurrence)
		matches = append(matches, &duplicateMatch{hits: merged, size: merged[0].info.size, variant: len(groups) > 1})
	}
	return matches
}

func compareOccurrence(a, b duplicateOccurrence) int {
	if a.fileOrder != b.fileOrder {
		return a.fileOrder - b.fileOrder
	}
	return a.info.order - b.info.order
}

func occurrenceFileCount(hits []duplicateOccurrence) int {
	files := map[string]bool{}
	for _, hit := range hits {
		files[hit.file] = true
	}
	return len(files)
}

func makeComponentCandidate(match *duplicateMatch) ComponentCandidate {
	files := map[string]bool{}
	occurrences := make([]ComponentOccurrence, 0, len(match.hits))
	for _, hit := range match.hits {
		files[hit.file] = true
		occurrences = append(occurrences, ComponentOccurrence{FilePath: hit.file, NodeID: hit.info.node.ID})
	}
	return ComponentCandidate{
		Count: len(match.hits), Nodes: match.size, Files: len(files), Variant: match.variant,
		Occurrences: occurrences, Overrides: extractComponentOverrides(match.hits),
	}
}

// variantCompatible compares representatives by child position. Only props
// the exact hash includes can count as variant differences; text, icons,
// descendants and root placement are expected per-instance variation.
func variantCompatible(a, b []alignedNode) bool {
	return countVariantDifferences(a, b) <= maxVariantDifferences
}

func countVariantDifferences(aa, bb []alignedNode) int {
	if len(aa) != len(bb) {
		return maxVariantDifferences + 1
	}
	differences := 0
	for i := range aa {
		for _, property := range propertyKeys(aa[i].node, bb[i].node) {
			if !exactComparisonProperty(property, i == 0) {
				continue
			}
			if !sameProperty(aa[i].node, bb[i].node, property) {
				av, _ := aa[i].node.get(property)
				bv, _ := bb[i].node.get(property)
				if largeNumericVariantDifference(property, av, bv) {
					return maxVariantDifferences + 1
				}
				differences++
				if differences > maxVariantDifferences {
					return differences
				}
			}
		}
	}
	return differences
}

// largeNumericVariantDifference reports whether a numeric leaf in two forms
// of one property is too far apart to call the copies near-duplicates. A
// small positional or spacing adjustment is exactly what a variant is for;
// treating a 100px difference as equivalent merely because it is one property
// merges plainly different styles.
func largeNumericVariantDifference(property string, a, b any) bool {
	an, aNumeric := Number(a)
	bn, bNumeric := Number(b)
	if aNumeric && bNumeric {
		return math.Abs(an-bn) > variantNumericTolerance(property, an, bn)
	}
	switch av := a.(type) {
	case []any:
		bv, ok := b.([]any)
		if !ok || len(av) != len(bv) {
			return false
		}
		for i := range av {
			if largeNumericVariantDifference(property, av[i], bv[i]) {
				return true
			}
		}
	case map[string]any:
		bv, ok := b.(map[string]any)
		if !ok {
			return false
		}
		for key, avalue := range av {
			bvalue, ok := bv[key]
			if ok && largeNumericVariantDifference(property, avalue, bvalue) {
				return true
			}
		}
	}
	return false
}

func variantNumericTolerance(property string, a, b float64) float64 {
	switch property {
	case "x", "y", "width", "height", "minWidth", "maxWidth", "minHeight", "maxHeight", "padding", "gap", "cornerRadius":
		return 2
	case "opacity":
		return 0.05
	case "rotation":
		return 2
	}
	return 0.05 * math.Max(math.Abs(a), math.Abs(b))
}

func exactComparisonProperty(property string, root bool) bool {
	return !exactPropsIgnored[property] && (!root || !rootGeometryIgnored[property])
}

type alignedNode struct {
	node *Node
	path string
}

func alignedNodes(root *Node) []alignedNode {
	var out []alignedNode
	var walk func(n *Node, path string)
	walk = func(n *Node, path string) {
		out = append(out, alignedNode{node: n, path: path})
		if n.Type == "ref" {
			return
		}
		for _, child := range n.children {
			walk(child, child.ID)
		}
	}
	walk(root, "")
	return out
}

// propertyKeys is the sorted union of the nodes' property names.
func propertyKeys(nodes ...*Node) []string {
	var keys []string
	for _, n := range nodes {
		keys = appendPropertyKeys(keys, n)
	}
	slices.Sort(keys)
	return keys
}

// presence tells an absent value from any value, null included.
func presence(value any, present bool) string {
	if !present {
		return "absent"
	}
	return "present:" + string(canonicalJSON(value))
}

// appendPropertyKeys adds the properties of n that keys does not list yet.
func appendPropertyKeys(keys []string, n *Node) []string {
	for key := range n.props {
		if !slices.Contains(keys, key) {
			keys = append(keys, key)
		}
	}
	return keys
}

// sameProperty reports whether a and b agree on property: both without it, or
// with values of the same canonical form.
func sameProperty(a, b *Node, property string) bool {
	av, aok := a.get(property)
	bv, bok := b.get(property)
	return aok == bok && (!aok || sameCanonical(av, bv))
}

func sameCanonical(a, b any) bool {
	switch av := a.(type) {
	case string:
		if bv, ok := b.(string); ok && av == bv {
			return true
		}
	case json.Number:
		if bv, ok := b.(json.Number); ok && av == bv {
			return true
		}
	case bool:
		if bv, ok := b.(bool); ok {
			return av == bv
		}
	}
	var abuf, bbuf [256]byte
	return bytes.Equal(appendCanonicalJSON(abuf[:0], a), appendCanonicalJSON(bbuf[:0], b))
}

func extractComponentOverrides(hits []duplicateOccurrence) []ComponentOverride {
	if len(hits) < 2 {
		return nil
	}
	aligned := make([][]alignedNode, len(hits))
	for i, hit := range hits {
		aligned[i] = alignedNodes(hit.info.node)
	}
	if len(aligned[0]) == 0 {
		return nil
	}
	for _, nodes := range aligned[1:] {
		if len(nodes) != len(aligned[0]) {
			return nil
		}
	}
	type overrideKey struct{ path, property string }
	collected := map[overrideKey]ComponentOverride{}
	var keys []string
	for position, representative := range aligned[0] {
		keys = keys[:0]
		for _, nodes := range aligned {
			keys = appendPropertyKeys(keys, nodes[position].node)
		}
		slices.Sort(keys)
		for _, property := range keys {
			if !recordableOverrideProperty(property, position == 0) || !alignedValuesDiffer(aligned, position, property) {
				continue
			}
			values := make([]any, 0, len(aligned))
			for _, nodes := range aligned {
				value, _ := nodes[position].node.get(property)
				values = append(values, CloneValue(value))
			}
			key := overrideKey{representative.path, property}
			collected[key] = ComponentOverride{Path: key.path, Property: key.property, Values: values}
		}
		for _, override := range descendantOverrideDifferences(aligned, position, representative.path) {
			collected[overrideKey{override.Path, override.Property}] = override
		}
	}
	ordered := make([]overrideKey, 0, len(collected))
	for key := range collected {
		ordered = append(ordered, key)
	}
	slices.SortFunc(ordered, func(a, b overrideKey) int {
		if a.path != b.path {
			return strings.Compare(a.path, b.path)
		}
		return strings.Compare(a.property, b.property)
	})
	out := make([]ComponentOverride, 0, len(ordered))
	for _, key := range ordered {
		out = append(out, collected[key])
	}
	return out
}

func recordableOverrideProperty(property string, root bool) bool {
	switch property {
	case "name", "descendants", "reusable", "blueline":
		return false
	case "x", "y":
		return !root
	}
	return true
}

func alignedValuesDiffer(aligned [][]alignedNode, position int, property string) bool {
	first := aligned[0][position].node
	for _, nodes := range aligned[1:] {
		if !sameProperty(first, nodes[position].node, property) {
			return true
		}
	}
	return false
}

// descendantOverrideDifferences flattens differing properties inside the
// descendants maps of aligned ref nodes. The returned path crosses into the
// nested instance as a descendants override path does.
func descendantOverrideDifferences(aligned [][]alignedNode, position int, ownerPath string) []ComponentOverride {
	if !slices.ContainsFunc(aligned, func(nodes []alignedNode) bool {
		_, ok := nodes[position].node.get("descendants")
		return ok
	}) {
		return nil
	}
	overridePaths := map[string]bool{}
	specs := make([]map[string]map[string]any, len(aligned))
	for i, nodes := range aligned {
		specs[i] = map[string]map[string]any{}
		raw, ok := nodes[position].node.get("descendants")
		if !ok {
			continue
		}
		descendants, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		for path, rawSpec := range descendants {
			spec, ok := rawSpec.(map[string]any)
			if !ok {
				continue
			}
			specs[i][path] = spec
			overridePaths[path] = true
		}
	}
	var out []ComponentOverride
	for path := range overridePaths {
		properties := map[string]bool{}
		for _, byPath := range specs {
			for property := range byPath[path] {
				properties[property] = true
			}
		}
		for property := range properties {
			seen := map[string]bool{}
			values := make([]any, 0, len(specs))
			for _, byPath := range specs {
				value, present := byPath[path][property]
				seen[presence(value, present)] = true
				values = append(values, CloneValue(value))
			}
			if len(seen) < 2 {
				continue
			}
			fullPath := path
			if ownerPath != "" {
				fullPath = ownerPath + "/" + path
			}
			out = append(out, ComponentOverride{Path: fullPath, Property: property, Values: values})
		}
	}
	return out
}
