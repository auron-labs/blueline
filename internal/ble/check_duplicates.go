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
	"fmt"
	"math"
	"slices"
	"strconv"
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
	exactChild subtreeHash // the hash a parent uses for this node
	exactRoot  subtreeHash // the hash used when this node is the candidate root
	shape      subtreeHash
	start, end int // preorder interval, inclusive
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
	for _, root := range d.Children {
		index.add(root, false)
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

func (x *SubtreeIndex) add(n *Node, excluded bool) *subtreeNodeInfo {
	info := &subtreeNodeInfo{node: n, start: x.order, order: x.order, size: 1}
	x.order++
	excludedHere := excluded || n.Type == SectionType || n.Reusable()
	var exactChildren, shapeChildren []subtreeHash
	if n.Type != "ref" {
		for _, child := range n.children {
			c := x.add(child, excludedHere)
			info.size += c.size
			exactChildren = append(exactChildren, c.exactChild)
			shapeChildren = append(shapeChildren, c.shape)
		}
	}
	info.end = info.start + info.size - 1
	exactProps, rootProps := canonicalNodePropPair(n)
	shapeProps := canonicalShapeProps(n)
	info.exactChild = makeSubtreeHash(n.Type, exactProps, exactChildren)
	info.exactRoot = makeSubtreeHash(n.Type, rootProps, exactChildren)
	info.shape = makeSubtreeHash(n.Type, shapeProps, shapeChildren)
	if !excludedHere && info.size >= minComponentCandidateNodes {
		x.shapes[info.shape] = append(x.shapes[info.shape], info)
	}
	return info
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

func canonicalNodePropPair(n *Node) (child, root []byte) {
	props := map[string]any{}
	for key, value := range n.props {
		if exactPropsIgnored[key] {
			continue
		}
		props[key] = value
	}
	child = canonicalJSON(props)
	rootProps := make(map[string]any, len(props))
	for key, value := range props {
		if !rootGeometryIgnored[key] {
			rootProps[key] = value
		}
	}
	root = canonicalJSON(rootProps)
	return child, root
}

// canonicalShapeProps keeps only identity-bearing structure. A different
// component target or script can never be a variant of the same subtree.
func canonicalShapeProps(n *Node) []byte {
	props := map[string]any{}
	if n.Type == "ref" {
		if target, ok := n.get("ref"); ok {
			props["ref"] = target
		}
	}
	if uri, ok := n.get("scriptUri"); ok {
		props["scriptUri"] = uri
	}
	return canonicalJSON(props)
}

// canonicalJSON is v in the JSON form hashing compares: object keys sorted
// and every numeric representation reduced to float64, so 1, 1.0 and
// json.Number("1.00") hash alike while absence, null, strings and booleans
// remain distinct.
func canonicalJSON(v any) []byte {
	return appendCanonicalJSON(nil, v)
}

func appendCanonicalJSON(dst []byte, v any) []byte {
	switch value := v.(type) {
	case nil:
		return append(dst, "null"...)
	case bool:
		if value {
			return append(dst, "true"...)
		}
		return append(dst, "false"...)
	case string:
		return appendJSONString(dst, value)
	case json.Number:
		if f, err := value.Float64(); err == nil {
			return strconv.AppendFloat(dst, f, 'g', -1, 64)
		}
		return appendJSONString(dst, value.String())
	case float32:
		return strconv.AppendFloat(dst, float64(value), 'g', -1, 64)
	case float64:
		return strconv.AppendFloat(dst, value, 'g', -1, 64)
	case int:
		return strconv.AppendFloat(dst, float64(value), 'g', -1, 64)
	case int8:
		return strconv.AppendFloat(dst, float64(value), 'g', -1, 64)
	case int16:
		return strconv.AppendFloat(dst, float64(value), 'g', -1, 64)
	case int32:
		return strconv.AppendFloat(dst, float64(value), 'g', -1, 64)
	case int64:
		return strconv.AppendFloat(dst, float64(value), 'g', -1, 64)
	case uint:
		return strconv.AppendFloat(dst, float64(value), 'g', -1, 64)
	case uint8:
		return strconv.AppendFloat(dst, float64(value), 'g', -1, 64)
	case uint16:
		return strconv.AppendFloat(dst, float64(value), 'g', -1, 64)
	case uint32:
		return strconv.AppendFloat(dst, float64(value), 'g', -1, 64)
	case uint64:
		return strconv.AppendFloat(dst, float64(value), 'g', -1, 64)
	case map[string]any:
		keys := make([]string, 0, len(value))
		for key := range value {
			keys = append(keys, key)
		}
		slices.Sort(keys)
		dst = append(dst, '{')
		for i, key := range keys {
			if i > 0 {
				dst = append(dst, ',')
			}
			dst = appendJSONString(dst, key)
			dst = append(dst, ':')
			dst = appendCanonicalJSON(dst, value[key])
		}
		return append(dst, '}')
	case []any:
		dst = append(dst, '[')
		for i, item := range value {
			if i > 0 {
				dst = append(dst, ',')
			}
			dst = appendCanonicalJSON(dst, item)
		}
		return append(dst, ']')
	default:
		// Documents parsed from JSON contain only the cases above. Typed slices
		// or maps from programmatic edits become generic JSON values here.
		raw, err := json.Marshal(v)
		if err != nil {
			return appendJSONString(dst, fmt.Sprintf("unserializable:%T:%v", v, v))
		}
		var decoded any
		decoder := json.NewDecoder(bytes.NewReader(raw))
		decoder.UseNumber()
		if err := decoder.Decode(&decoded); err != nil {
			return appendJSONString(dst, fmt.Sprint(v))
		}
		return appendCanonicalJSON(dst, decoded)
	}
}

func makeSubtreeHash(typ string, props []byte, children []subtreeHash) subtreeHash {
	input := binary.AppendUvarint(nil, uint64(len(typ)))
	input = append(input, typ...)
	input = binary.AppendUvarint(input, uint64(len(props)))
	input = append(input, props...)
	input = binary.AppendUvarint(input, uint64(len(children)))
	for _, child := range children {
		input = append(input, child[:]...)
	}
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
			if !variantCompatible(exact[seed][0].info.node, exact[other][0].info.node) {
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
func variantCompatible(a, b *Node) bool {
	return countVariantDifferences(a, b) <= maxVariantDifferences
}

func countVariantDifferences(a, b *Node) int {
	aa, bb := alignedNodes(a), alignedNodes(b)
	if len(aa) != len(bb) {
		return maxVariantDifferences + 1
	}
	differences := 0
	for i := range aa {
		for _, property := range unionPropertyKeys(aa[i].node, bb[i].node) {
			if !exactComparisonProperty(property, i == 0) {
				continue
			}
			av, _ := aa[i].node.get(property)
			bv, _ := bb[i].node.get(property)
			if canonicalProperty(aa[i].node, property) != canonicalProperty(bb[i].node, property) {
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

func unionPropertyKeys(a, b *Node) []string {
	seen := map[string]bool{}
	var keys []string
	for key := range a.props {
		seen[key] = true
		keys = append(keys, key)
	}
	for key := range b.props {
		if !seen[key] {
			keys = append(keys, key)
		}
	}
	slices.Sort(keys)
	return keys
}

func canonicalProperty(n *Node, property string) string {
	value, ok := n.get(property)
	if !ok {
		return "absent"
	}
	return "present:" + string(canonicalJSON(value))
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
	for position, representative := range aligned[0] {
		for _, property := range allAlignedPropertyKeys(aligned, position) {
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

func allAlignedPropertyKeys(aligned [][]alignedNode, position int) []string {
	seen := map[string]bool{}
	var keys []string
	for _, nodes := range aligned {
		for key := range nodes[position].node.props {
			if !seen[key] {
				seen[key] = true
				keys = append(keys, key)
			}
		}
	}
	slices.Sort(keys)
	return keys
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
	seen := map[string]bool{}
	for _, nodes := range aligned {
		seen[canonicalProperty(nodes[position].node, property)] = true
		if len(seen) > 1 {
			return true
		}
	}
	return false
}

// descendantOverrideDifferences flattens differing properties inside the
// descendants maps of aligned ref nodes. The returned path crosses into the
// nested instance as a descendants override path does.
func descendantOverrideDifferences(aligned [][]alignedNode, position int, ownerPath string) []ComponentOverride {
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
				fingerprint := "absent"
				if present {
					fingerprint = "present:" + string(canonicalJSON(value))
				}
				seen[fingerprint] = true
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
