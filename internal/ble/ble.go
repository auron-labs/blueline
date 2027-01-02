// Package ble implements the .ble document model (format version 1): a typed
// node tree that preserves absent-versus-explicit properties by keeping every
// serialized field in a raw property map.
package ble

import (
	"blueline/internal/docpath"
	"blueline/internal/textfmt"
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"iter"
	"maps"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"unicode/utf8"
)

// FormatVersion is the version of the native .ble format, the only one Parse
// accepts. PenDevVersion is the pen.dev .pen schema version that import reads.
const (
	FormatVersion = "1"
	PenDevVersion = "2.22"
)

// nodeTypes is the set of node type names a .ble document accepts.
var nodeTypes = map[string]bool{
	"frame": true, "group": true, "rectangle": true, "ellipse": true,
	"polygon": true, "path": true, "text": true, "note": true,
	"icon": true, "script": true, "browser": true, "ref": true,
	"section": true,
}

// Node is one object in the document tree. props holds every serialized
// property except id, type and children so that unsupported or
// absent-versus-explicit values survive a round trip.
//
// Code outside package ble reads a node through its getters and changes an
// attached node only through Set, SetProps, Document.AddChild,
// Document.Insert, Document.Move and Node.Remove. A map or slice stored as a
// property value is immutable once set: clone it with CloneValue, change the
// clone, then Set it.
type Node struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	props    map[string]any
	children []*Node
	parent   *Node
	doc      *Document
	// shared, read and written atomically, is not 0 once another node may
	// hold the same props map: Set copies it first.
	shared uint32
}

// NewNode returns a detached node that takes ownership of props. Build a
// subtree with AppendChild before inserting it into a document.
func NewNode(id, typ string, props map[string]any) *Node {
	return &Node{ID: id, Type: typ, props: props}
}

// AppendChild adds child last under a node that is not in a document yet. Use
// Document.AddChild or Document.Insert for a node that is.
func (n *Node) AppendChild(child *Node) {
	if n.doc != nil {
		panic("ble: AppendChild on a node in a document")
	}
	child.parent = n
	n.children = append(n.children, child)
}

// Children returns the node's child list. The slice is read-only: change it
// with Document.AddChild, Document.Insert, Document.Move or Node.Remove.
func (n *Node) Children() []*Node { return n.children }

// Props iterates the node's properties in no particular order. Values that
// are maps or slices are read-only.
func (n *Node) Props() iter.Seq2[string, any] { return maps.All(n.props) }

// Get returns a property and whether it is present. A map or slice value is
// read-only.
func (n *Node) Get(key string) (any, bool) { return n.get(key) }

// Value returns a property, or nil when it is absent. A map or slice value is
// read-only.
func (n *Node) Value(key string) any {
	v, _ := n.get(key)
	return v
}

func (n *Node) get(key string) (any, bool) {
	v, ok := n.props[key]
	return v, ok
}

// Revision returns a value that differs after any node mutation, library
// load or committed workspace change of this document, so a view can tell
// that something may have changed without comparing documents.
func (d *Document) Revision() uint64 { return d.rev.Load() }

var documentInstanceSeq atomic.Uint64

// InstanceID returns a process-unique identity for this document object. It
// is not serialized, survives ReplaceWith, and differs for every newly
// parsed or cloned document, so caches keyed by Revision can tell successive
// documents apart even when their revision counters happen to agree.
func (d *Document) InstanceID() uint64 {
	for {
		id := d.instance.Load()
		if id != 0 {
			return id
		}
		next := documentInstanceSeq.Add(1)
		if d.instance.CompareAndSwap(0, next) {
			return next
		}
	}
}

// touch advances the revision; a detached node has no document to advance.
func (d *Document) touch() {
	if d != nil {
		d.rev.Add(1)
	}
}

// Set writes a property; nil deletes it, restoring "absent".
func (n *Node) Set(key string, v any) {
	n.doc.touch()
	if key == "x" || key == "y" {
		n.recordChange(TouchMoved)
	} else {
		n.recordChange(TouchChanged)
	}
	if n.props == nil {
		n.props = map[string]any{}
	} else if atomic.LoadUint32(&n.shared) != 0 {
		n.props = maps.Clone(n.props)
		atomic.StoreUint32(&n.shared, 0)
	}
	if v == nil {
		delete(n.props, key)
		return
	}
	n.props[key] = v
}

// SetProps replaces all of the node's properties with props, which the node
// then owns and must not be changed. nil leaves the node without properties.
func (n *Node) SetProps(props map[string]any) {
	n.doc.touch()
	n.recordChange(TouchChanged)
	n.props = props
	atomic.StoreUint32(&n.shared, 0)
}

// shareProps returns n's props for another node, marked shared too, to hold.
func (n *Node) shareProps() map[string]any {
	if atomic.LoadUint32(&n.shared) == 0 {
		atomic.StoreUint32(&n.shared, 1)
	}
	return n.props
}

// Has reports whether key is set on the node. Set with nil unsets it.
func (n *Node) Has(key string) bool { _, ok := n.get(key); return ok }

// Str returns property key as a string, or "" when it is absent or not a
// string.
func (n *Node) Str(key string) string {
	if v, ok := n.get(key); ok {
		if s, ok := v.(string); ok {
			return s
		}
	}
	return ""
}

// Num returns property key as a number and whether it is one.
func (n *Node) Num(key string) (float64, bool) {
	if v, ok := n.get(key); ok {
		return Number(v)
	}
	return 0, false
}

// NumOr returns property key as a number, or d when it is absent or not a
// number.
func (n *Node) NumOr(key string, d float64) float64 { return numberOr(n.props[key], d) }

func (n *Node) boolean(key string) (bool, bool) {
	if v, ok := n.get(key); ok {
		b, ok := v.(bool)
		return b, ok
	}
	return false, false
}

// BoolOr returns property key as a bool, or d when it is absent or not a
// bool.
func (n *Node) BoolOr(key string, d bool) bool {
	if v, ok := n.boolean(key); ok {
		return v
	}
	return d
}

// Number converts v to float64 for the numeric representations document
// properties use.
func Number(v any) (float64, bool) {
	switch t := v.(type) {
	case float64:
		return t, true
	case float32:
		return float64(t), true
	case int:
		return float64(t), true
	case int64:
		return float64(t), true
	case json.Number:
		f, err := t.Float64()
		return f, err == nil
	}
	return 0, false
}

// Reusable reports whether the node is marked as a reusable component.
func (n *Node) Reusable() bool { return n.BoolOr("reusable", false) }

// Slot reports whether this frame is a slot and lists the component ids it
// suggests. `slot: false` and an absent property are not slots; an empty list
// is a slot with no suggestions.
func (n *Node) Slot() (suggested []string, ok bool) {
	switch v := n.props["slot"].(type) {
	case []string:
		return v, true
	case []any:
		for _, id := range v {
			if s, isStr := id.(string); isStr {
				suggested = append(suggested, s)
			}
		}
		return suggested, true
	}
	return nil, false
}

// Parent returns the node's parent, or nil for a top-level layer.
func (n *Node) Parent() *Node { return n.parent }

// Doc returns the owning document (nil for detached clones).
func (n *Node) Doc() *Document { return n.doc }

// RefID returns the id a ref node points at ("" for other nodes).
func (n *Node) RefID() string {
	if n.Type != "ref" {
		return ""
	}
	return n.Str("ref")
}

// Name returns the node's display name: its name property, "Instance of
// <ref>" for a ref node, or a capitalized type name.
func (n *Node) Name() string {
	if s := n.Str("name"); s != "" {
		return s
	}
	if n.Type == "ref" {
		return "Instance of " + n.RefID()
	}
	return cmp.Or(textfmt.Capitalise(n.Type), "Node")
}

// Path returns the node's id path from the top level, e.g. "a/b/c".
func (n *Node) Path() string {
	var parts []string
	for p := n; p != nil; p = p.parent {
		parts = append(parts, p.ID)
	}
	slices.Reverse(parts)
	return strings.Join(parts, "/")
}

// Clone deep-copies the node and its subtree; the copy is detached from any
// document.
func (n *Node) Clone() *Node {
	c := &Node{ID: n.ID, Type: n.Type}
	if n.props != nil {
		c.props = map[string]any{}
		for k, v := range n.props {
			c.props[k] = CloneValue(v)
		}
	}
	for _, ch := range n.children {
		cc := ch.Clone()
		cc.parent = c
		c.children = append(c.children, cc)
	}
	return c
}

// ReID gives n and its descendants fresh ids from newID, a
// Document.IDAllocator.
func (n *Node) ReID(newID func(prefix string) string) {
	n.ID = newID(n.Type)
	for _, k := range n.children {
		k.ReID(newID)
	}
}

// Each calls fn on the node and its descendants in document order, stopping
// a subtree when fn returns false.
func (n *Node) Each(fn func(*Node) bool) {
	if !fn(n) {
		return
	}
	for _, c := range n.children {
		c.Each(fn)
	}
}

// Find returns n itself or the descendant with id, or nil.
func (n *Node) Find(id string) *Node {
	if n.ID == id {
		return n
	}
	for _, c := range n.children {
		if f := c.Find(id); f != nil {
			return f
		}
	}
	return nil
}

// Variable is a typed design variable; Value is either a literal or a
// list of {value, theme} entries (last satisfied theme wins).
type Variable struct {
	Type  string `json:"type"`
	Value any    `json:"value"`
}

// Document is a .ble file: versioned variables, theme axes, imports and
// the top-level object tree, plus resolved library documents.
type Document struct {
	Version   string               `json:"version"`
	Themes    map[string][]string  `json:"themes,omitempty"`
	Imports   map[string]string    `json:"imports,omitempty"`
	Variables map[string]*Variable `json:"variables,omitempty"`
	Children  []*Node              `json:"children"`
	Blueline  *BluelineMetadata    `json:"blueline,omitempty"`

	// scripts caches script-node runs keyed by node ID (derived, not
	// serialized).
	scripts map[string]*ScriptRun

	// frozen is set on a document made by Workspace.Freeze, which has no
	// content of its own.
	frozen *frozenText

	// source is the SHA-256 of the bytes the document was read from, when the
	// reader recorded it. Replacing or cloning the document drops it.
	source    [sha256.Size]byte
	hasSource bool

	// changes is what tracked operations touched since the workspace last
	// took it; see Workspace.apply.
	changes changes

	// prepared is the text PrepareText serialized, which the first workspace
	// to commit the document starts from.
	prepared *docText

	dir      string
	libs     map[string]*Document
	rev      atomic.Uint64
	instance atomic.Uint64
	libErrs  map[string]error
	// ThemeOverride is the app's active theme selection per axis
	// (session-level, not serialized).
	ThemeOverride Theme `json:"-"`
	// FrameThemes is the modes a top-level layer shows instead, by its id.
	// Like ThemeOverride it is how the design is being looked at, not part of
	// it, and it wins over the layer's own `theme` property.
	FrameThemes map[string]Theme `json:"-"`
	// FrameViewports is the size a screen is shown at instead of its own, by
	// its id, with the breakpoints that apply there. Like ThemeOverride it is
	// how the design is being looked at; see ShowScreen.
	FrameViewports map[string]Viewport `json:"-"`
	// heldRows is where the copies of screens shown at all their sizes stay
	// for now, by screen id; see HoldRows.
	heldRows map[string][]Point
}

// ReplaceWith swaps the document's content for other's, keeping this
// document's instance identity, revision counter and change record.
func (d *Document) ReplaceWith(other *Document) {
	rec := d.changes.rec
	if rec != nil {
		rec.recordReplaced(d)
	}
	d.Version, d.Themes, d.Imports, d.Variables = other.Version, other.Themes, other.Imports, other.Variables
	d.Children, d.Blueline = other.Children, other.Blueline
	d.scripts, d.frozen, d.prepared = other.scripts, other.frozen, other.prepared
	d.source, d.hasSource = other.source, other.hasSource
	d.dir, d.libs, d.libErrs = other.dir, other.libs, other.libErrs
	d.ThemeOverride, d.FrameThemes = other.ThemeOverride, other.FrameThemes
	d.touch()
	d.attach()
	d.changes = changes{all: true, rec: rec}
	if rec != nil {
		for _, n := range d.Children {
			rec.markFresh(n, nil)
		}
	}
}

// SetSourceSum records the SHA-256 of the bytes d was read from, for
// SourceSum to report until ReplaceWith or Clone drops it.
func (d *Document) SetSourceSum(sum [sha256.Size]byte) { d.source, d.hasSource = sum, true }

// SourceSum returns the SHA-256 of the bytes d was read from, if recorded.
func (d *Document) SourceSum() ([sha256.Size]byte, bool) { return d.source, d.hasSource }

func (d *Document) attach() {
	for _, c := range d.Children {
		c.attachTo(d, nil)
	}
}

func (n *Node) attachTo(d *Document, parent *Node) {
	n.parent, n.doc = parent, d
	for _, c := range n.children {
		c.attachTo(d, n)
	}
}

// NewDocument returns an empty document at the current format version.
func NewDocument() *Document {
	d := &Document{Version: FormatVersion, Children: []*Node{}}
	return d
}

// Dir returns the directory the document was read from, which imports and
// image URLs resolve against.
func (d *Document) Dir() string { return d.dir }

// SetDir resolves libraries again only when the document moves.
func (d *Document) SetDir(dir string) {
	if d.dir == dir {
		return
	}
	d.dir = dir
	_ = d.loadLibraries(map[string]bool{})
}

// LibErrors returns the per-alias errors from loading the document's imports.
// The map is the document's own and must not be modified.
func (d *Document) LibErrors() map[string]error { return d.libErrs }

// Library returns the loaded library document for alias, or nil when the
// alias is unknown or its library failed to load.
func (d *Document) Library(alias string) *Document {
	if d.libs == nil {
		return nil
	}
	return d.libs[alias]
}

// dropLibrary removes a loaded library, simulating an unavailable dependency.
func (d *Document) dropLibrary(alias string) { delete(d.libs, alias) }

// ImportPath resolves alias's import path against the document's directory.
func (d *Document) ImportPath(alias string) string {
	path := d.Imports[alias]
	if !filepath.IsAbs(path) {
		path = filepath.Join(d.dir, path)
	}
	return path
}

// Find locates a top-level-visible node by id ("alias:id" resolves into
// an imported library document).
func (d *Document) Find(id string) *Node {
	if i := strings.IndexByte(id, ':'); i > 0 {
		if lib := d.Library(id[:i]); lib != nil {
			return lib.Find(id[i+1:])
		}
		return nil
	}
	return d.FindLocal(id)
}

// FindLocal finds id among this document's own nodes, without following
// library aliases.
func (d *Document) FindLocal(id string) *Node {
	for _, c := range d.Children {
		if f := c.Find(id); f != nil {
			return f
		}
	}
	return nil
}

// Reusable returns the node an instance of id copies, a component or an
// artboard, following library aliases.
func (d *Document) Reusable(id string) *Node {
	n := d.Find(id)
	if n != nil && n.Placeable() {
		return n
	}
	return nil
}

// EachNode calls fn on every node of the forest in document order, stopping a
// subtree when fn returns false.
func (d *Document) EachNode(fn func(*Node) bool) {
	for _, c := range d.Children {
		c.Each(fn)
	}
}

// ScreenCount returns the number of screens: the top-level frames.
func (d *Document) ScreenCount() int {
	n := 0
	for _, c := range d.Children {
		if c.Type == "frame" {
			n++
		}
	}
	return n
}

// NodeCount returns the number of the document's own nodes, at every depth.
// Library nodes are not counted.
func (d *Document) NodeCount() int {
	n := 0
	d.EachNode(func(*Node) bool { n++; return true })
	return n
}

// Components returns the document's own reusable nodes, at every depth, in
// document order.
func (d *Document) Components() []*Node {
	var out []*Node
	d.EachNode(func(n *Node) bool {
		if n.Reusable() {
			out = append(out, n)
		}
		return true
	})
	return out
}

// StripJSONC removes // line and /* block */ comments while preserving
// string literals (.ble files and imported pen.dev .pen files accept JSON comments).
//
// The result is src itself when it has none.
func StripJSONC(src []byte) []byte {
	var out []byte
	kept := 0 // src before kept is in out
	i := 0
	for i < len(src) {
		c := src[i]
		switch {
		case c == '"':
			i++
			for i < len(src) && src[i] != '"' {
				if src[i] == '\\' {
					i++
				}
				i++
			}
			i++
		case c == '/' && i+1 < len(src) && src[i+1] == '/':
			out = append(out, src[kept:i]...)
			for i < len(src) && src[i] != '\n' {
				i++
			}
			kept = i
		case c == '/' && i+1 < len(src) && src[i+1] == '*':
			out = append(out, src[kept:i]...)
			i += 2
			for i+1 < len(src) && (src[i] != '*' || src[i+1] != '/') {
				i++
			}
			i = min(i+2, len(src))
			kept = i
		default:
			i++
		}
	}
	if kept == 0 {
		return src
	}
	return append(out, src[kept:]...)
}

// Parse reads a .ble document (JSON or JSONC) strictly: unsupported
// versions and malformed input are errors and never produce a partial
// document.
func Parse(r io.Reader, dir string) (*Document, error) {
	if dir == "" {
		if file, ok := r.(*os.File); ok {
			dir = filepath.Dir(file.Name())
		}
	}
	return parseDocument(r, dir, map[string]bool{}, nil)
}

// rawDocument is a document as decoded from JSON, before libraries are loaded.
type rawDocument struct {
	Version   string               `json:"version"`
	Themes    map[string][]string  `json:"themes"`
	Imports   map[string]string    `json:"imports"`
	Variables map[string]*Variable `json:"variables"`
	Children  []*nodeJSON          `json:"children"`
	Blueline  *BluelineMetadata    `json:"blueline"`
}

// decodeDocument decodes a .ble document into its document-level fields and its
// layers, and checks its version.
func decodeDocument(data []byte) (*rawDocument, []*Node, error) {
	src := StripJSONC(data)
	raw, layers, fast := decodeLayers(src)
	if !fast {
		raw = &rawDocument{}
		if err := decodeJSON(src, raw); err != nil {
			return nil, nil, fmt.Errorf("not a .ble document: %w", err)
		}
	}
	if raw.Version != FormatVersion {
		return nil, nil, fmt.Errorf("unsupported .ble version %q (supported: %s)", raw.Version, FormatVersion)
	}
	if !fast && raw.Children != nil {
		layers = make([]*Node, 0, len(raw.Children))
		for _, cj := range raw.Children {
			n, err := nodeFromJSON(cj)
			if err != nil {
				return nil, nil, err
			}
			layers = append(layers, n)
		}
	}
	return raw, layers, nil
}

// readAll is io.ReadAll that makes room for the whole of r at once when r
// says how much it holds.
func readAll(r io.Reader) ([]byte, error) {
	size := 0
	switch r := r.(type) {
	case interface{ Len() int }:
		size = r.Len()
	case *os.File:
		if info, err := r.Stat(); err == nil && info.Mode().IsRegular() {
			size = int(info.Size())
		}
	}
	var b bytes.Buffer
	// ReadFrom keeps MinRead free to find the end.
	b.Grow(size + bytes.MinRead)
	_, err := b.ReadFrom(r)
	return b.Bytes(), err
}

// ParseUnlinked reads a document without loading what it imports or
// validating it, to rewrite the files it names once one of them has moved.
func ParseUnlinked(data []byte, dir string) (*Document, error) {
	raw, layers, err := decodeDocument(data)
	if err != nil {
		return nil, err
	}
	d := &Document{
		Version:   raw.Version,
		Themes:    raw.Themes,
		Imports:   raw.Imports,
		Variables: raw.Variables,
		Blueline:  raw.Blueline,
		Children:  layers,
		dir:       dir,
	}
	d.attach()
	return d, nil
}

func parseDocument(r io.Reader, dir string, importing map[string]bool, cached *Document) (*Document, error) {
	data, err := readAll(r)
	if err != nil {
		return nil, fmt.Errorf("read document: %w", err)
	}
	d, err := ParseUnlinked(data, dir)
	if err != nil {
		return nil, err
	}
	if err := d.loadLibrariesFrom(importing, cached); err != nil {
		return nil, err
	}
	if err := d.Validate(); err != nil {
		return nil, err
	}
	d.FitSections(nil)
	return d, nil
}

// ErrCyclicImport is returned when library imports form a cycle.
var ErrCyclicImport = errors.New("cyclic library import")

// loadLibraries resolves the document's imports relative to its
// directory. Failures are recorded in libErrs and reported by the UI;
// a library that fails to load leaves its refs dangling, which
// Validate flags as missing targets.
func (d *Document) loadLibraries(importing map[string]bool) error {
	return d.loadLibrariesFrom(importing, nil)
}

func (d *Document) loadLibrariesFrom(importing map[string]bool, cached *Document) error {
	d.touch()
	d.libs = nil
	d.libErrs = nil
	if len(d.Imports) == 0 {
		return nil
	}
	d.libs = map[string]*Document{}
	d.libErrs = map[string]error{}
	for alias, rel := range d.Imports {
		// Canvas history keeps the latest loaded library only for the same source.
		if cached != nil && cached.Library(alias) != nil && docpath.Canonical(cached.ImportPath(alias)) == docpath.Canonical(d.ImportPath(alias)) {
			d.libs[alias] = cached.Library(alias)
			continue
		}
		path := d.ImportPath(alias)
		if resolved, err := filepath.EvalSymlinks(path); err == nil {
			path = resolved
		}
		path, err := filepath.Abs(path)
		if err != nil {
			d.libErrs[alias] = err
			continue
		}
		if importing[path] {
			err := fmt.Errorf("%w: %s", ErrCyclicImport, path)
			d.libErrs[alias] = err
			return err
		}
		var src io.Reader
		var file *os.File
		if contents, open := openLibraryContents(path); open {
			src = bytes.NewReader(contents)
		} else {
			f, err := os.Open(path) //nolint:gosec // G304: path comes from the document's own imports map
			if err != nil {
				d.libErrs[alias] = fmt.Errorf("import %q: %w", rel, err)
				continue
			}
			file, src = f, f
		}
		importing[path] = true
		lib, err := parseDocument(src, filepath.Dir(path), importing, nil)
		delete(importing, path)
		if file != nil {
			_ = file.Close()
		}
		if err != nil {
			d.libErrs[alias] = fmt.Errorf("import %q: %w", rel, err)
			if errors.Is(err, ErrCyclicImport) {
				return d.libErrs[alias]
			}
			continue
		}
		d.libs[alias] = lib
	}
	return nil
}

type nodeJSON struct {
	ID       string         `json:"id"`
	Type     string         `json:"type"`
	Children []*nodeJSON    `json:"children"`
	rest     map[string]any `json:"-"`
}

func (n *nodeJSON) UnmarshalJSON(data []byte) error {
	var all map[string]any
	if err := decodeJSON(data, &all); err != nil {
		return fmt.Errorf("decode node: %w", err)
	}
	return n.fromMap(all)
}

// fromMap builds the node from its already-decoded object, so a subtree is
// decoded once rather than re-encoded and re-decoded at every level.
func (n *nodeJSON) fromMap(all map[string]any) error {
	if v, ok := all["id"].(string); ok {
		n.ID = v
	}
	if v, ok := all["type"].(string); ok {
		n.Type = v
	}
	if ch, ok := all["children"].([]any); ok {
		n.Children = make([]*nodeJSON, 0, len(ch))
		for _, item := range ch {
			if item == nil {
				n.Children = append(n.Children, nil)
				continue
			}
			m, ok := item.(map[string]any)
			if !ok {
				return fmt.Errorf("child node is a %T, not an object", item)
			}
			cj := &nodeJSON{}
			if err := cj.fromMap(m); err != nil {
				return err
			}
			n.Children = append(n.Children, cj)
		}
	}
	delete(all, "id")
	delete(all, "type")
	delete(all, "children")
	n.rest = all
	return nil
}

func nodeFromJSON(cj *nodeJSON) (*Node, error) {
	if cj == nil {
		return nil, errors.New("null node in document")
	}
	n := &Node{ID: cj.ID, Type: cj.Type, props: cj.rest}
	for _, c := range cj.Children {
		cn, err := nodeFromJSON(c)
		if err != nil {
			return nil, err
		}
		cn.parent = n
		n.children = append(n.children, cn)
	}
	return n, nil
}

// MarshalJSON encodes the node as one JSON object: its properties plus id,
// type and children, which win over properties of those names. Document.Write
// is the line-per-node form a file is saved in.
func (n *Node) MarshalJSON() ([]byte, error) {
	m := map[string]any{}
	maps.Copy(m, n.props)
	m["id"] = n.ID
	m["type"] = n.Type
	if len(n.children) > 0 {
		m["children"] = n.children
	}
	data, err := json.Marshal(m)
	if err != nil {
		return nil, fmt.Errorf("marshal node %s: %w", n.ID, err)
	}
	return data, nil
}

// Write emits one node, variable, theme axis and import per line, so an edit
// to one of them is a one-line diff and unrelated edits merge cleanly.
func (d *Document) Write(w io.Writer) error {
	return d.withText(func(text []byte) error {
		if _, err := w.Write(text); err != nil {
			return fmt.Errorf("write document: %w", err)
		}
		return nil
	})
}

// withText serializes the document into a pooled buffer and passes fn the
// text, which is valid only during the call.
func (d *Document) withText(fn func([]byte) error) error {
	if d.frozen != nil {
		return fn(d.frozen.text.bytes())
	}
	b := writeBuffers.Get().(*bytes.Buffer)
	defer func() {
		// One very large design should not keep its buffer alive.
		if b.Cap() <= 64<<20 {
			writeBuffers.Put(b)
		}
	}()
	b.Reset()
	t, err := d.text(b)
	if err != nil {
		return err
	}
	return fn(t.joined)
}

// writeBuffers holds the buffers Write serializes into. Saving writes the
// whole design several times (the file, the check for unsaved changes, the
// version), and growing a fresh buffer to its size each time is most of the
// garbage a save makes.
var writeBuffers = sync.Pool{New: func() any { return new(bytes.Buffer) }}

// docText is a serialized document: the document-level text up to and
// including the opening bracket of the children list, each top-level layer's
// text, and the document-level text after the last layer. The layers are
// joined by commas. A text is never modified once built, so two share the
// chunks of the layers between them that did not change.
type docText struct {
	head   []byte
	layers []*Node
	chunks [][]byte
	tail   []byte

	// joined is built on first use, which may be on any goroutine once the
	// text is published (Workspace.CommittedText).
	joined     []byte
	joinedOnce sync.Once

	// components says of each chunk whether it holds a component, once
	// holdsComponent has looked or the text it was made from knew. Only the
	// goroutine that edits the document reads and writes it.
	components []componentMark
}

// componentMark is what a text knows of whether a layer holds a component.
type componentMark uint8

const (
	componentUnknown componentMark = iota
	componentNone
	componentHeld
)

// holdsComponent reports whether layer i's text names a component: a layer
// that changed and holds one changes the layers with an instance of it.
func (t *docText) holdsComponent(i int) bool {
	if t.components == nil {
		t.components = make([]componentMark, len(t.chunks))
	}
	if t.components[i] == componentUnknown {
		t.components[i] = componentNone
		if bytes.Contains(t.chunks[i], reusableKey) {
			t.components[i] = componentHeld
		}
	}
	return t.components[i] == componentHeld
}

// component is what the text knows of layer i without a look at it.
func (t *docText) component(i int) componentMark {
	if t.components == nil {
		return componentUnknown
	}
	return t.components[i]
}

// bytes returns the whole text, which must not be modified.
func (t *docText) bytes() []byte {
	t.joinedOnce.Do(func() {
		if t.joined != nil {
			return
		}
		n := len(t.head) + len(t.tail) + len(t.chunks)
		for _, c := range t.chunks {
			n += len(c)
		}
		b := make([]byte, 0, n)
		b = append(b, t.head...)
		for i, c := range t.chunks {
			if i > 0 {
				b = append(b, ',')
			}
			b = append(b, c...)
		}
		b = append(b, t.tail...)
		t.joined = b
	})
	return t.joined
}

func sameText(a, b []byte) bool { return sameChunk(a, b) || bytes.Equal(a, b) }

// equal reports whether two texts are the same bytes. Replacing a layer with
// an identical one leaves the text equal.
func (t *docText) equal(o *docText) bool {
	if !bytes.Equal(t.head, o.head) || !bytes.Equal(t.tail, o.tail) || len(t.chunks) != len(o.chunks) {
		return false
	}
	for i, c := range t.chunks {
		if !sameText(c, o.chunks[i]) {
			return false
		}
	}
	return true
}

// writeHead writes the text before the first layer.
func (d *Document) writeHead(b *bytes.Buffer, jw jsonWriter) error {
	b.WriteString("{\n  \"version\": ")
	if err := jw.value(d.Version); err != nil {
		return err
	}
	if err := writeEntryLines(jw, "themes", d.Themes); err != nil {
		return err
	}
	if err := writeEntryLines(jw, "imports", d.Imports); err != nil {
		return err
	}
	if err := writeEntryLines(jw, "variables", d.Variables); err != nil {
		return err
	}
	b.WriteString(",\n  \"children\": [")
	return nil
}

// writeTail writes the text after the last layer.
func (d *Document) writeTail(b *bytes.Buffer) error {
	if len(d.Children) > 0 {
		b.WriteString("\n  ")
	}
	b.WriteString("]")
	if d.Blueline != nil {
		var meta bytes.Buffer
		if err := newJSONWriter(&meta).value(d.Blueline); err != nil {
			return err
		}
		b.WriteString(",\n  \"blueline\": ")
		if err := json.Indent(b, meta.Bytes(), "  ", "  "); err != nil {
			return fmt.Errorf("indent blueline metadata: %w", err)
		}
	}
	b.WriteString("\n}\n")
	return nil
}

// text serializes the document into b, or a new buffer when b is nil; the
// text's chunks are slices of b.
func (d *Document) text(b *bytes.Buffer) (*docText, error) {
	if b == nil {
		b = new(bytes.Buffer)
	}
	jw := newJSONWriter(b)
	if err := d.writeHead(b, jw); err != nil {
		return nil, err
	}
	headEnd := b.Len()
	spans, err := d.writeLayers(b, jw)
	if err != nil {
		return nil, err
	}
	tailStart := b.Len()
	if err := d.writeTail(b); err != nil {
		return nil, err
	}
	all := b.Bytes()
	t := &docText{
		head: all[:headEnd:headEnd],
		// A copy: Remove shifts d.Children in place, which would rewrite this record.
		layers: slices.Clone(d.Children),
		chunks: make([][]byte, len(spans)),
		tail:   all[tailStart:],
		joined: all,
	}
	for i, sp := range spans {
		t.chunks[i] = all[sp[0]:sp[1]:sp[1]]
	}
	return t, nil
}

// layersPerWriter is how many top-level layers are worth another goroutine to
// serialize.
const layersPerWriter = 4

// writeLayers writes the top-level layers, large documents on every core, and
// returns where in b each is.
func (d *Document) writeLayers(b *bytes.Buffer, jw jsonWriter) ([][2]int, error) {
	spans := make([][2]int, len(d.Children))
	// write appends the layers from lo to hi-1 to b.
	write := func(b *bytes.Buffer, jw jsonWriter, lo, hi int) error {
		for i := lo; i < hi; i++ {
			if i > 0 {
				b.WriteByte(',')
			}
			spans[i][0] = b.Len()
			if err := writeNodeLine(jw, d.Children[i], 0); err != nil {
				return err
			}
			spans[i][1] = b.Len()
		}
		return nil
	}
	n := len(d.Children)
	workers := min(runtime.GOMAXPROCS(0), n/layersPerWriter)
	if workers < 2 {
		return spans, write(b, jw, 0, n)
	}
	parts := make([]*bytes.Buffer, workers)
	errs := make([]error, workers)
	var wg sync.WaitGroup
	for w := range workers {
		wg.Go(func() {
			part, _ := writerPool.Get().(*bytes.Buffer)
			if part == nil {
				part = new(bytes.Buffer)
			}
			parts[w] = part
			errs[w] = write(part, newJSONWriter(part), w*n/workers, (w+1)*n/workers)
		})
	}
	wg.Wait()
	for w, part := range parts {
		start := b.Len()
		b.Write(part.Bytes())
		for i := w * n / workers; i < (w+1)*n/workers; i++ {
			spans[i][0] += start
			spans[i][1] += start
		}
		part.Reset()
		writerPool.Put(part)
	}
	return spans, errors.Join(errs...)
}

// writerPool keeps the buffers writeLayers' goroutines write to.
var writerPool sync.Pool

// textFrom serializes the document again, taking the chunk of every layer prev
// holds from prev unless the layer is in touched. The document-level text is
// always written afresh. rec, when set, is what the edit being committed
// recorded: a touched layer of which it changed only properties keeps its
// text but for the lines of the nodes changed (spliced).
func (d *Document) textFrom(prev *docText, touched map[*Node]bool, rec *recording) (*docText, error) {
	var head, tail bytes.Buffer
	if err := d.writeHead(&head, newJSONWriter(&head)); err != nil {
		return nil, err
	}
	if err := d.writeTail(&tail); err != nil {
		return nil, err
	}
	t := &docText{
		head:       head.Bytes(),
		layers:     slices.Clone(d.Children),
		chunks:     make([][]byte, len(d.Children)),
		tail:       tail.Bytes(),
		components: make([]componentMark, len(d.Children)),
	}
	// was is where prev has each layer, looked up once a layer has moved.
	var was map[*Node]int
	before := func(i int, n *Node) int {
		if i < len(prev.layers) && prev.layers[i] == n {
			return i
		}
		if was == nil {
			was = make(map[*Node]int, len(prev.layers))
			for j, p := range prev.layers {
				was[p] = j
			}
		}
		if j, ok := was[n]; ok {
			return j
		}
		return -1
	}
	for i, n := range d.Children {
		j := before(i, n)
		if j >= 0 && !touched[n] {
			t.chunks[i], t.components[i] = prev.chunks[j], prev.component(j)
			continue
		}
		if j >= 0 {
			if chunk, mark, ok := spliced(prev.chunks[j], prev.component(j), n, rec); ok {
				t.chunks[i], t.components[i] = chunk, mark
				continue
			}
		}
		// A layer is mostly what it was: its last text tells how much room
		// it takes.
		var layer bytes.Buffer
		if j >= 0 {
			layer.Grow(len(prev.chunks[j]) + len(prev.chunks[j])/32 + 256)
		}
		if err := writeNodeLine(newJSONWriter(&layer), n, 0); err != nil {
			return nil, err
		}
		t.chunks[i] = layer.Bytes()
	}
	return t, nil
}

// lineCut is a stretch of a layer's text, a node's own line, and the line to
// put in its place.
type lineCut struct {
	from, to int
	line     []byte
}

// spliced is layer's text after an edit that changed nothing of the layer
// but properties of nodes it already had, as rec tells: chunk, its text
// before, with the lines of those nodes written anew. A drawing is megabytes
// of path data, and moving one part of it changes one line. mark is what was
// known of chunk holding a component, and the result comes with what is known
// of it. It reports false for any other edit, whose layers are written whole.
func spliced(chunk []byte, mark componentMark, layer *Node, rec *recording) ([]byte, componentMark, bool) {
	if rec == nil || len(rec.lists) > 0 || len(rec.removed) > 0 || len(rec.fresh) > 0 || len(chunk) == 0 {
		return nil, componentUnknown, false
	}
	const children = `,"children":[`
	var cuts []lineCut
	var line bytes.Buffer
	jw := newJSONWriter(&line)
	for n := range rec.touched {
		if n.layer() != layer {
			continue
		}
		from, to, ok := nodeLineSpan(chunk, n.ID)
		if !ok {
			return nil, componentUnknown, false
		}
		line.Reset()
		if err := writeNodeHead(jw, n); err != nil {
			return nil, componentUnknown, false
		}
		// The line ends as it did: open for the children on the lines below,
		// or closed, before a comma when another node follows.
		switch old := chunk[from:to]; {
		case bytes.HasSuffix(old, []byte(children)) && len(n.children) > 0:
			line.WriteString(children)
		case bytes.HasSuffix(old, []byte("},")) && len(n.children) == 0:
			line.WriteString("},")
		case bytes.HasSuffix(old, []byte("}")) && len(n.children) == 0:
			line.WriteByte('}')
		default:
			return nil, componentUnknown, false
		}
		if bytes.Contains(line.Bytes(), reusableKey) || (mark != componentNone && bytes.Contains(chunk[from:to], reusableKey)) {
			mark = componentUnknown
		}
		if !bytes.Equal(line.Bytes(), chunk[from:to]) {
			cuts = append(cuts, lineCut{from, to, bytes.Clone(line.Bytes())})
		}
	}
	if len(cuts) == 0 {
		return chunk, mark, true
	}
	slices.SortFunc(cuts, func(a, b lineCut) int { return a.from - b.from })
	size := len(chunk)
	for i, c := range cuts {
		if i > 0 && c.from < cuts[i-1].to {
			return nil, componentUnknown, false
		}
		size += len(c.line) - (c.to - c.from)
	}
	out := make([]byte, 0, size)
	at := 0
	for _, c := range cuts {
		out = append(out, chunk[at:c.from]...)
		out = append(out, c.line...)
		at = c.to
	}
	return append(out, chunk[at:]...), mark, true
}

// jsonWriter writes compact JSON values into one buffer with a single encoder,
// which a document's thousands of property values would otherwise each make.
type jsonWriter struct {
	b    *bytes.Buffer
	enc  *json.Encoder
	keys *[]string // scratch for a node's sorted property names
}

func newJSONWriter(b *bytes.Buffer) jsonWriter {
	enc := json.NewEncoder(b)
	enc.SetEscapeHTML(false)
	return jsonWriter{b, enc, new([]string)}
}

// str writes a JSON string; passing s to value would box it on the heap.
func (w jsonWriter) str(s string) {
	w.b.Write(appendJSONString(w.b.AvailableBuffer(), s))
}

func (w jsonWriter) value(v any) error {
	if out, ok := appendJSON(w.b.AvailableBuffer(), v); ok {
		w.b.Write(out)
		return nil
	}
	if err := w.enc.Encode(v); err != nil {
		return fmt.Errorf("encode value: %w", err)
	}
	w.b.Truncate(w.b.Len() - 1) // Encode appends a newline
	return nil
}

// appendJSON encodes the values a document's properties hold exactly as
// encoding/json does without HTML escaping, many times faster since it needs
// no reflection. It reports false for anything else, which the caller
// encodes with encoding/json.
func appendJSON(b []byte, v any) ([]byte, bool) {
	switch v := v.(type) {
	case nil:
		return append(b, "null"...), true
	case string:
		return appendJSONString(b, v), true
	case bool:
		return strconv.AppendBool(b, v), true
	case float64:
		if !finite(v) {
			return b, false
		}
		format := byte('f')
		if abs := math.Abs(v); abs != 0 && (abs < 1e-6 || abs >= 1e21) {
			format = 'e'
		}
		b = strconv.AppendFloat(b, v, format, -1, 64)
		if n := len(b); format == 'e' && n >= 4 && b[n-4] == 'e' && b[n-3] == '-' && b[n-2] == '0' {
			// e-09 is written e-9.
			b[n-2] = b[n-1]
			b = b[:n-1]
		}
		return b, true
	case int:
		return strconv.AppendInt(b, int64(v), 10), true
	case json.Number:
		if v == "" {
			return append(b, '0'), true
		}
		if canonicalDecimal(string(v)) {
			return append(b, v...), true
		}
		// Only a number may start with a minus or a digit and end in a digit.
		if first, last := v[0], v[len(v)-1]; (first != '-' && (first < '0' || first > '9')) || last < '0' || last > '9' || !json.Valid([]byte(v)) {
			return b, false
		}
		return append(b, v...), true
	case map[string]any:
		if v == nil {
			return append(b, "null"...), true
		}
		// Most property objects are small; sorting their keys in place
		// keeps them off the heap.
		var small [16]string
		keys := small[:0]
		for key := range v {
			keys = append(keys, key)
		}
		slices.Sort(keys)
		b = append(b, '{')
		for i, key := range keys {
			if i > 0 {
				b = append(b, ',')
			}
			b = appendJSONString(b, key)
			b = append(b, ':')
			var ok bool
			if b, ok = appendJSON(b, v[key]); !ok {
				return b, false
			}
		}
		return append(b, '}'), true
	case []any:
		if v == nil {
			return append(b, "null"...), true
		}
		b = append(b, '[')
		for i, item := range v {
			if i > 0 {
				b = append(b, ',')
			}
			var ok bool
			if b, ok = appendJSON(b, item); !ok {
				return b, false
			}
		}
		return append(b, ']'), true
	}
	return b, false
}

// plainWord reports whether none of the eight bytes of s needs escaping in a
// JSON string: each is ASCII, not a control character, a quote or a backslash.
func plainWord(s string) bool {
	const ones, highs = 0x0101010101010101, 0x8080808080808080
	_ = s[7]
	w := uint64(s[0]) | uint64(s[1])<<8 | uint64(s[2])<<16 | uint64(s[3])<<24 |
		uint64(s[4])<<32 | uint64(s[5])<<40 | uint64(s[6])<<48 | uint64(s[7])<<56
	// zero has the high bit of each byte of x that is zero set, and possibly
	// those above one; no bit where none is.
	zero := func(x uint64) uint64 { return (x - ones) & ^x & highs }
	return w&highs == 0 && (w-0x20*ones)&^w&highs == 0 && zero(w^'"'*ones) == 0 && zero(w^'\\'*ones) == 0
}

func appendJSONString(b []byte, s string) []byte {
	const hex = "0123456789abcdef"
	b = append(b, '"')
	start := 0
	for i := 0; i < len(s); {
		// A drawing's path data is megabytes with nothing to escape.
		for i+8 <= len(s) && plainWord(s[i:i+8]) {
			i += 8
		}
		if i == len(s) {
			break
		}
		if c := s[i]; c < utf8.RuneSelf {
			if c >= 0x20 && c != '"' && c != '\\' {
				i++
				continue
			}
			b = append(b, s[start:i]...)
			switch c {
			case '"', '\\':
				b = append(b, '\\', c)
			case '\b':
				b = append(b, '\\', 'b')
			case '\f':
				b = append(b, '\\', 'f')
			case '\n':
				b = append(b, '\\', 'n')
			case '\r':
				b = append(b, '\\', 'r')
			case '\t':
				b = append(b, '\\', 't')
			default:
				b = append(b, '\\', 'u', '0', '0', hex[c>>4], hex[c&0xF])
			}
			i++
			start = i
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		if r == utf8.RuneError && size == 1 {
			b = append(b, s[start:i]...)
			b = utf8.AppendRune(b, utf8.RuneError)
			i += size
			start = i
			continue
		}
		// U+2028 and U+2029 end lines in JavaScript.
		if r == '\u2028' || r == '\u2029' {
			b = append(b, s[start:i]...)
			b = append(b, '\\', 'u', '2', '0', '2', hex[r&0xF])
			i += size
			start = i
			continue
		}
		i += size
	}
	b = append(b, s[start:]...)
	return append(b, '"')
}

func writeEntryLines[V any](w jsonWriter, name string, entries map[string]V) error {
	if len(entries) == 0 {
		return nil
	}
	fmt.Fprintf(w.b, ",\n  %q: {", name)
	for i, key := range slices.Sorted(maps.Keys(entries)) {
		if i > 0 {
			w.b.WriteByte(',')
		}
		w.b.WriteString("\n    ")
		w.str(key)
		w.b.WriteString(": ")
		if err := w.value(entries[key]); err != nil {
			return err
		}
	}
	w.b.WriteString("\n  }")
	return nil
}

// nodeIndent is a node line's line break and indent: four spaces, and two
// more for each level of nesting.
const nodeIndent = "\n                                                                "

func writeIndent(b *bytes.Buffer, depth int) {
	if n := 5 + 2*depth; n <= len(nodeIndent) {
		b.WriteString(nodeIndent[:n])
		return
	}
	b.WriteString(nodeIndent)
	b.WriteString(strings.Repeat(" ", 5+2*depth-len(nodeIndent)))
}

// writeNodeLine puts id and type first and children last, so a node's line
// identifies it and holds only its own properties. depth is its nesting
// below the top-level layers.
func writeNodeLine(w jsonWriter, n *Node, depth int) error {
	b := w.b
	writeIndent(b, depth)
	if err := writeNodeHead(w, n); err != nil {
		return err
	}
	if len(n.children) > 0 {
		b.WriteString(`,"children":[`)
		for i, c := range n.children {
			if i > 0 {
				b.WriteByte(',')
			}
			if err := writeNodeLine(w, c, depth+1); err != nil {
				return err
			}
		}
		writeIndent(b, depth)
		b.WriteByte(']')
	}
	b.WriteByte('}')
	return nil
}

// writeNodeHead writes a node's line up to where it closes or its children
// begin: its id, type and properties.
func writeNodeHead(w jsonWriter, n *Node) error {
	b := w.b
	b.WriteString(`{"id":`)
	w.str(n.ID)
	b.WriteString(`,"type":`)
	w.str(n.Type)
	keys := (*w.keys)[:0]
	for key := range n.props {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	*w.keys = keys
	for _, key := range keys {
		if key == "id" || key == "type" || key == "children" {
			continue // the node's own fields win, as in MarshalJSON
		}
		b.WriteByte(',')
		w.str(key)
		b.WriteByte(':')
		if err := w.value(n.props[key]); err != nil {
			return err
		}
	}
	return nil
}

// Bytes returns the document's serialized .ble text.
func (d *Document) Bytes() ([]byte, error) {
	var out []byte
	err := d.withText(func(text []byte) error {
		out = bytes.Clone(text)
		return nil
	})
	return out, err
}

// Clone deep-copies the document (libraries are shared, not cloned).
func (d *Document) Clone() *Document {
	c := &Document{
		Version:       d.Version,
		dir:           d.dir,
		libs:          d.libs,
		libErrs:       d.libErrs,
		Themes:        cloneStringSlices(d.Themes),
		Imports:       maps.Clone(d.Imports),
		Variables:     map[string]*Variable{},
		Blueline:      d.Blueline.Clone(),
		ThemeOverride: maps.Clone(d.ThemeOverride),

		FrameViewports: maps.Clone(d.FrameViewports),
	}
	for id, theme := range d.FrameThemes {
		c.SetFrameTheme(id, theme)
	}
	for k, v := range d.Variables {
		c.Variables[k] = &Variable{Type: v.Type, Value: CloneValue(v.Value)}
	}
	if d.Children != nil {
		c.Children = make([]*Node, 0, len(d.Children))
	}
	for _, ch := range d.Children {
		c.Children = append(c.Children, ch.Clone())
	}
	c.attach()
	return c
}

func cloneStringSlices(m map[string][]string) map[string][]string {
	if m == nil {
		return nil
	}
	c := map[string][]string{}
	for k, v := range m {
		c[k] = append([]string(nil), v...)
	}
	return c
}

// Validate enforces structural invariants: unique ids, known types,
// sane geometry where literal, valid refs (existing reusable targets,
// acyclic), valid descendant paths and import aliases.
func (d *Document) Validate() error { return d.validate(nil) }

// validate is Validate checking the geometry only of the top-level layers in
// changed, when it is not nil: an edit confined to them leaves the others'
// as they were.
func (d *Document) validate(changed map[*Node]bool) error {
	_, err := d.validateIndexed(changed, nil, nil)
	return err
}

// componentOwner returns the nearest ancestor an instance can target (what
// would include this node when instantiated).
func (n *Node) componentOwner() *Node {
	for p := n.parent; p != nil; p = p.parent {
		if p.Placeable() {
			return p
		}
	}
	return nil
}

// AddChild appends a node under parent (nil = top level), assigning a
// fresh unique id when the node has none.
func (d *Document) AddChild(parent *Node, n *Node) {
	d.touch()
	if n.ID == "" {
		n.ID = d.NewID(n.Type)
	}
	if parent == nil && n.Type == "frame" && d.Art() != nil {
		setArtboardDefaults(n)
	}
	d.recordAttach(parent, n)
	n.attachTo(d, parent)
	if parent == nil {
		d.Children = append(d.Children, n)
	} else {
		parent.children = append(parent.children, n)
	}
	d.recordInsert(n)
}

// Remove takes the node out of its parent's children, or the top level. Doc
// still returns the document it was in.
func (n *Node) Remove() {
	n.doc.touch()
	// Record while the node still has its layer.
	n.doc.recordRemoval(n)
	// Not slices.Delete: it would nil the vacated tail slot, which a caller
	// still ranging over the old child slice would then visit.
	sibs := n.doc.childSlot(n.parent)
	if i := slices.Index(*sibs, n); i >= 0 {
		*sibs = append((*sibs)[:i], (*sibs)[i+1:]...)
	}
	n.parent = nil
}

// Move takes n out of its parent and inserts it under parent (nil = top
// level) at index. The index counts the new parent's children after n has left
// its old position, so moving within one parent reorders it.
func (d *Document) Move(n *Node, parent *Node, index int) {
	n.Remove()
	d.Insert(parent, index, n)
}

// Insert puts n under parent (nil = top level) at index, clamped to the
// child list's bounds.
func (d *Document) Insert(parent *Node, index int, n *Node) {
	d.touch()
	if n.ID == "" {
		n.ID = d.NewID(n.Type)
	}
	d.recordAttach(parent, n)
	n.attachTo(d, parent)
	sibs := d.childSlot(parent)
	*sibs = slices.Insert(*sibs, max(0, min(index, len(*sibs))), n)
	d.recordInsert(n)
}

// siblings returns the child list n is in: its parent's children or the
// document's top-level layers. A nil node has none.
func (n *Node) siblings() []*Node {
	if n == nil {
		return nil
	}
	return n.doc.childList(n.parent)
}

// Index returns n's position among its siblings, or -1 when it has none.
func (n *Node) Index() int { return slices.Index(n.siblings(), n) }

func sortedKeys[V any](m map[string]V) []string {
	return slices.Sorted(maps.Keys(m))
}
