package pen

// pen.go implements the .pen document model (schema version 2.22):
// a typed node tree that preserves absent-versus-explicit properties by
// keeping every serialized field in a raw property map.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
)

// PenVersion is the schema version this engine reads and writes.
const PenVersion = "2.22"

// NodeTypes enumerates every type the 2.22 schema admits for Child.
var NodeTypes = map[string]bool{
	"frame": true, "group": true, "rectangle": true, "ellipse": true,
	"polygon": true, "path": true, "text": true, "note": true,
	"icon": true, "script": true, "browser": true, "ref": true,
}

// Node is one object in the document tree. Props holds every serialized
// property except id, type and children so that unsupported or
// absent-versus-explicit values survive a round trip.
type Node struct {
	ID       string         `json:"id"`
	Type     string         `json:"type"`
	Props    map[string]any `json:"-"`
	Children []*Node        `json:"children,omitempty"`
	parent   *Node
	doc      *Document
}

func (n *Node) get(key string) (any, bool) {
	if n.Props == nil {
		return nil, false
	}
	v, ok := n.Props[key]
	return v, ok
}

// revision counts mutations made through the model's node and workspace
// operations, so a view can tell that something may have changed without
// comparing documents.
var revision atomic.Uint64

// Revision returns a value that differs after any node mutation or
// committed workspace change. It is process-wide: a change to any document
// advances it.
func Revision() uint64 { return revision.Load() }

// Set writes a property; nil deletes it, restoring "absent".
func (n *Node) Set(key string, v any) {
	revision.Add(1)
	if n.Props == nil {
		n.Props = map[string]any{}
	}
	if v == nil {
		delete(n.Props, key)
		return
	}
	n.Props[key] = v
}

func (n *Node) Has(key string) bool { _, ok := n.get(key); return ok }

func (n *Node) Str(key string) string {
	if v, ok := n.get(key); ok {
		if s, ok := v.(string); ok {
			return s
		}
	}
	return ""
}
func (n *Node) Num(key string) (float64, bool) {
	if v, ok := n.get(key); ok {
		return Number(v)
	}
	return 0, false
}
func (n *Node) NumOr(key string, d float64) float64 {
	if v, ok := n.Num(key); ok {
		return v
	}
	return d
}
func (n *Node) Bool(key string) (bool, bool) {
	if v, ok := n.get(key); ok {
		b, ok := v.(bool)
		return b, ok
	}
	return false, false
}
func (n *Node) BoolOr(key string, d bool) bool {
	if v, ok := n.Bool(key); ok {
		return v
	}
	return d
}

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

// IsRef reports whether this node instantiates a component.
func (n *Node) IsRef() bool { return n.Type == "ref" }

// Reusable reports whether this node is a component origin.
func (n *Node) Reusable() bool { return n.BoolOr("reusable", false) }

// Slot reports whether this frame is a slot and lists the component ids it
// suggests. `slot: false` and an absent property are not slots; an empty list
// is a slot with no suggestions.
func (n *Node) Slot() (suggested []string, ok bool) {
	switch v := n.Props["slot"].(type) {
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

// Parent returns the containing node, nil at top level.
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

// Name returns the display name, defaulting to a title-cased type.
func (n *Node) Name() string {
	if s := n.Str("name"); s != "" {
		return s
	}
	if n.Type == "ref" {
		return "Instance of " + n.RefID()
	}
	if len(n.Type) == 0 {
		return "Node"
	}
	return strings.ToUpper(n.Type[:1]) + n.Type[1:]
}

// Label is a short display name for the layers tree and catalogues.
func (n *Node) Label() string {
	if name := n.Name(); name != "" {
		return name
	}
	return n.Type + " " + n.ID
}

// Path returns the slash-joined id path from the document root.
func (n *Node) Path() string {
	parts := []string{n.ID}
	for p := n.parent; p != nil; p = p.parent {
		parts = append([]string{p.ID}, parts...)
	}
	return strings.Join(parts, "/")
}

// Clone deep-copies the node, detaching it from any document/parent.
func (n *Node) Clone() *Node {
	c := &Node{ID: n.ID, Type: n.Type}
	if n.Props != nil {
		c.Props = map[string]any{}
		for k, v := range n.Props {
			c.Props[k] = CloneValue(v)
		}
	}
	for _, ch := range n.Children {
		cc := ch.Clone()
		cc.parent = c
		c.Children = append(c.Children, cc)
	}
	return c
}

func CloneValue(v any) any {
	switch t := v.(type) {
	case map[string]any:
		m := map[string]any{}
		for k, x := range t {
			m[k] = CloneValue(x)
		}
		return m
	case []any:
		s := make([]any, len(t))
		for i, x := range t {
			s[i] = CloneValue(x)
		}
		return s
	default:
		return v
	}
}

// Each walks the subtree depth-first (self first).
func (n *Node) Each(fn func(*Node) bool) {
	if !fn(n) {
		return
	}
	for _, c := range n.Children {
		c.Each(fn)
	}
}

// Find locates a node by id inside this subtree.
func (n *Node) Find(id string) *Node {
	if n.ID == id {
		return n
	}
	for _, c := range n.Children {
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

// Document is a .pen file: versioned variables, theme axes, imports and
// the top-level object tree, plus resolved library documents.
type Document struct {
	Version   string               `json:"version"`
	Themes    map[string][]string  `json:"themes,omitempty"`
	Imports   map[string]string    `json:"imports,omitempty"`
	Variables map[string]*Variable `json:"variables,omitempty"`
	Children  []*Node              `json:"children"`
	Penpoc    *PenpocMetadata      `json:"penpoc,omitempty"`

	// scripts caches script-node runs keyed by node ID (derived, not
	// serialized).
	scripts map[string]*ScriptRun

	// dir resolves relative imports, images, scripts and shader URLs.
	dir string
	// libs caches imported documents by alias.
	libs map[string]*Document
	// libErrs records import load failures for surfacing in the UI.
	libErrs map[string]error
	// ThemeOverride is the app's active theme selection per axis
	// (session-level, not serialized).
	ThemeOverride Theme `json:"-"`
}

// ReplaceWith replaces the document contents and reattaches its tree to this document.
func (d *Document) ReplaceWith(other *Document) {
	*d = *other
	d.attach()
}

func (d *Document) attach() {
	var fix func(n *Node, p *Node)
	fix = func(n *Node, p *Node) {
		n.parent, n.doc = p, d
		for _, c := range n.Children {
			fix(c, n)
		}
	}
	for _, c := range d.Children {
		fix(c, nil)
	}
}

// NewDocument returns an empty 2.22 document.
func NewDocument() *Document {
	d := &Document{Version: PenVersion, Children: []*Node{}}
	return d
}

// Dir is the directory used to resolve relative URIs.
func (d *Document) Dir() string { return d.dir }

// SetDir resolves libraries again only when the document moves.
func (d *Document) SetDir(dir string) {
	if d.dir == dir {
		return
	}
	d.dir = dir
	_ = d.loadLibraries(map[string]bool{})
}

// LibErrors reports per-alias import failures (nil when none).
func (d *Document) LibErrors() map[string]error { return d.libErrs }

// Library returns the imported document for an alias.
func (d *Document) Library(alias string) *Document {
	if d.libs == nil {
		return nil
	}
	return d.libs[alias]
}

// DropLibrary removes a loaded library, simulating an unavailable dependency.
func (d *Document) DropLibrary(alias string) { delete(d.libs, alias) }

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
	for _, c := range d.Children {
		if f := c.Find(id); f != nil {
			return f
		}
	}
	return nil
}

// FindLocal is Find restricted to this document's own tree.
func (d *Document) FindLocal(id string) *Node {
	for _, c := range d.Children {
		if f := c.Find(id); f != nil {
			return f
		}
	}
	return nil
}

// Reusable returns the component origin node for an id, following
// library aliases.
func (d *Document) Reusable(id string) *Node {
	n := d.Find(id)
	if n != nil && n.Reusable() {
		return n
	}
	return nil
}

// EachNode visits every node in the tree.
func (d *Document) EachNode(fn func(*Node) bool) {
	for _, c := range d.Children {
		c.Each(fn)
	}
}

// NodeCount reports the serialized tree size.
func (d *Document) NodeCount() int {
	n := 0
	d.EachNode(func(*Node) bool { n++; return true })
	return n
}

// Components lists all reusable origins (document order).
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

// ---------- JSONC parsing ----------

// StripJSONC removes // line and /* block */ comments while preserving
// string literals (the docs state .pen accepts JSON comments).
func StripJSONC(src []byte) []byte {
	out := make([]byte, 0, len(src))
	i := 0
	for i < len(src) {
		c := src[i]
		switch {
		case c == '"':
			j := i + 1
			for j < len(src) {
				if src[j] == '\\' {
					j += 2
					continue
				}
				if src[j] == '"' {
					j++
					break
				}
				j++
			}
			out = append(out, src[i:min(j, len(src))]...)
			i = j
		case c == '/' && i+1 < len(src) && src[i+1] == '/':
			for i < len(src) && src[i] != '\n' {
				i++
			}
		case c == '/' && i+1 < len(src) && src[i+1] == '*':
			i += 2
			for i+1 < len(src) && !(src[i] == '*' && src[i+1] == '/') {
				i++
			}
			i = min(i+2, len(src))
		default:
			out = append(out, c)
			i++
		}
	}
	return out
}

// Parse reads a .pen document (JSON or JSONC) strictly: unsupported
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

func parseDocument(r io.Reader, dir string, importing map[string]bool, cached *Document) (*Document, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(StripJSONC(data)))
	dec.UseNumber()
	var raw struct {
		Version   string               `json:"version"`
		Themes    map[string][]string  `json:"themes"`
		Imports   map[string]string    `json:"imports"`
		Variables map[string]*Variable `json:"variables"`
		Children  []*nodeJSON          `json:"children"`
		Penpoc    *PenpocMetadata      `json:"penpoc"`
	}
	if err := dec.Decode(&raw); err != nil {
		return nil, fmt.Errorf("not a .pen document: %w", err)
	}
	if raw.Version != PenVersion {
		return nil, fmt.Errorf("unsupported .pen version %q (supported: %s)", raw.Version, PenVersion)
	}
	d := &Document{
		Version:   raw.Version,
		Themes:    raw.Themes,
		Imports:   raw.Imports,
		Variables: raw.Variables,
		Penpoc:    raw.Penpoc,
		dir:       dir,
	}
	if raw.Children != nil {
		d.Children = make([]*Node, 0, len(raw.Children))
	}
	for _, cj := range raw.Children {
		n, err := nodeFromJSON(cj)
		if err != nil {
			return nil, err
		}
		d.Children = append(d.Children, n)
	}
	d.attach()
	if err := d.loadLibrariesFrom(importing, cached); err != nil {
		return nil, err
	}
	if err := d.Validate(); err != nil {
		return nil, err
	}
	return d, nil
}

// loadLibraries resolves the document's imports relative to its
// directory. Failures are recorded in libErrs and reported by the UI;
// a library that fails to load leaves its refs dangling, which
// Validate flags as missing targets.
var ErrCyclicImport = errors.New("cyclic library import")

func (d *Document) loadLibraries(importing map[string]bool) error {
	return d.loadLibrariesFrom(importing, nil)
}

// LoadLibrariesFrom resolves the document's imports reusing unchanged
// libraries already loaded in cached (e.g. an agent candidate checked
// against the live document).
func (d *Document) LoadLibrariesFrom(cached *Document) error {
	return d.loadLibrariesFrom(map[string]bool{}, cached)
}

func (d *Document) loadLibrariesFrom(importing map[string]bool, cached *Document) error {
	d.libs = nil
	d.libErrs = nil
	if len(d.Imports) == 0 {
		return nil
	}
	d.libs = map[string]*Document{}
	d.libErrs = map[string]error{}
	for alias, rel := range d.Imports {
		// Canvas history keeps the latest loaded library only for the same source.
		if cached != nil && cached.Library(alias) != nil && canonicalDocumentPath(cached.ImportPath(alias)) == canonicalDocumentPath(d.ImportPath(alias)) {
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
		f, err := os.Open(path)
		if err != nil {
			d.libErrs[alias] = fmt.Errorf("import %q: %w", rel, err)
			continue
		}
		importing[path] = true
		lib, err := parseDocument(f, filepath.Dir(path), importing, nil)
		delete(importing, path)
		f.Close()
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
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	if err := dec.Decode(&all); err != nil {
		return err
	}
	if v, ok := all["id"].(string); ok {
		n.ID = v
	}
	if v, ok := all["type"].(string); ok {
		n.Type = v
	}
	if ch, ok := all["children"].([]any); ok {
		for _, item := range ch {
			b, _ := json.Marshal(item)
			cj := &nodeJSON{}
			if err := cj.UnmarshalJSON(b); err != nil {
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
	n := &Node{ID: cj.ID, Type: cj.Type, Props: cj.rest}
	for _, c := range cj.Children {
		cn, err := nodeFromJSON(c)
		if err != nil {
			return nil, err
		}
		cn.parent = n
		n.Children = append(n.Children, cn)
	}
	return n, nil
}

// ---------- serialization ----------

func (n *Node) MarshalJSON() ([]byte, error) {
	m := map[string]any{}
	for k, v := range n.Props {
		m[k] = v
	}
	m["id"] = n.ID
	m["type"] = n.Type
	if len(n.Children) > 0 {
		m["children"] = n.Children
	}
	return json.Marshal(m)
}

// Write serializes the document deterministically (indented JSON).
func (d *Document) Write(w io.Writer) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	return enc.Encode(d)
}

// Bytes returns the serialized document.
func (d *Document) Bytes() ([]byte, error) {
	var b bytes.Buffer
	if err := d.Write(&b); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// Clone deep-copies the document (libraries are shared, not cloned).
func (d *Document) Clone() *Document {
	c := &Document{
		Version:       d.Version,
		dir:           d.dir,
		libs:          d.libs,
		libErrs:       d.libErrs,
		Themes:        cloneStringSlices(d.Themes),
		Imports:       cloneStringMap(d.Imports),
		Variables:     map[string]*Variable{},
		Penpoc:        d.Penpoc.Clone(),
		ThemeOverride: Theme(cloneStringMap(d.ThemeOverride)),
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

func cloneStringMap(m map[string]string) map[string]string {
	if m == nil {
		return nil
	}
	c := map[string]string{}
	for k, v := range m {
		c[k] = v
	}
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

// ---------- validation ----------

// Validate enforces structural invariants: unique ids, known types,
// sane geometry where literal, valid refs (existing reusable targets,
// acyclic), valid descendant paths and import aliases.
func (d *Document) Validate() error {
	if d.Penpoc != nil {
		if d.Penpoc.SchemaVersion != 1 {
			return fmt.Errorf("unsupported penpoc schema version %d (supported: 1)", d.Penpoc.SchemaVersion)
		}
		if err := validateComments(d.Penpoc.Comments); err != nil {
			return err
		}
		if alias := d.Penpoc.DesignSystemAlias; alias != "" {
			if d.Imports[alias] == "" {
				return fmt.Errorf("design system alias %q has no import", alias)
			}
			if lib := d.Library(alias); lib != nil && lib.DesignSystem() == nil {
				return fmt.Errorf("library %q is not a design system", alias)
			}
		}
	}
	ids := map[string]*Node{}
	var verr error
	count := 0
	d.EachNode(func(n *Node) bool {
		count++
		if count > 100000 {
			verr = errors.New("document exceeds 100000 nodes")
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
		if !NodeTypes[n.Type] {
			verr = fmt.Errorf("node %q has unknown type %q", n.ID, n.Type)
			return false
		}
		for _, k := range []string{"x", "y", "width", "height", "rotation"} {
			if v, ok := n.Num(k); ok && (math.IsNaN(v) || math.IsInf(v, 0)) {
				verr = fmt.Errorf("node %q has non-finite %s", n.ID, k)
				return false
			}
		}
		if n.Type == "ref" {
			ref := n.RefID()
			if ref == "" {
				verr = fmt.Errorf("ref %q has no target", n.ID)
				return false
			}
			if target := d.Find(ref); target == nil {
				verr = fmt.Errorf("ref %q targets missing node %q", n.ID, ref)
				return false
			} else if !target.Reusable() {
				verr = fmt.Errorf("ref %q targets non-reusable node %q", n.ID, ref)
				return false
			}
			if n.Reusable() && ref == n.ID {
				verr = fmt.Errorf("ref %q targets itself", n.ID)
				return false
			}
		}
		return true
	})
	if verr != nil {
		return verr
	}
	return d.checkRefCycles()
}

// checkRefCycles rejects reusable nodes that (transitively) contain an
// instance of themselves — expansion would not terminate.
func (d *Document) checkRefCycles() error {
	graph := map[string][]string{}
	d.EachNode(func(n *Node) bool {
		if n.Type == "ref" {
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
			visitSpec(n.Props)
			if holder := n.componentOwner(); holder != nil {
				graph[holder.ID] = append(graph[holder.ID], targets...)
			}
			if n.Reusable() {
				graph[n.ID] = append(graph[n.ID], targets...)
			}
		}
		return true
	})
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

// componentOwner returns the nearest reusable ancestor (the component
// that would include this node when instantiated).
func (n *Node) componentOwner() *Node {
	for p := n.parent; p != nil; p = p.parent {
		if p.Reusable() {
			return p
		}
	}
	return nil
}

// AddChild appends a node under parent (nil = top level), assigning a
// fresh unique id when the node has none.
func (d *Document) AddChild(parent *Node, n *Node) {
	revision.Add(1)
	if n.ID == "" {
		n.ID = d.NewID(n.Type)
	}
	n.parent = parent
	n.doc = d
	if parent == nil {
		d.Children = append(d.Children, n)
	} else {
		parent.Children = append(parent.Children, n)
	}
}

// Remove detaches a node from its parent.
func (n *Node) Remove() {
	revision.Add(1)
	if n.parent == nil {
		d := n.doc
		for i, c := range d.Children {
			if c == n {
				d.Children = append(d.Children[:i], d.Children[i+1:]...)
				break
			}
		}
	} else {
		p := n.parent
		for i, c := range p.Children {
			if c == n {
				p.Children = append(p.Children[:i], p.Children[i+1:]...)
				break
			}
		}
	}
	n.parent = nil
}

// Insert places a node at index under parent (nil = top level).
func (d *Document) Insert(parent *Node, index int, n *Node) {
	revision.Add(1)
	if n.ID == "" {
		n.ID = d.NewID(n.Type)
	}
	n.parent = parent
	n.doc = d
	sibs := &d.Children
	if parent != nil {
		sibs = &parent.Children
	}
	index = max(0, min(index, len(*sibs)))
	*sibs = append(*sibs, nil)
	copy((*sibs)[index+1:], (*sibs)[index:])
	(*sibs)[index] = n
}

// Siblings returns the child list containing n (top-level if nil-safe).
func (n *Node) Siblings() []*Node {
	if n == nil {
		return nil
	}
	if n.parent == nil {
		return n.doc.Children
	}
	return n.parent.Children
}

// Index reports n's position among its siblings.
func (n *Node) Index() int {
	for i, c := range n.Siblings() {
		if c == n {
			return i
		}
	}
	return -1
}

// NewID mints an id unique in the document.
func (d *Document) NewID(prefix string) string {
	if prefix == "" {
		prefix = "node"
	}
	used := map[string]bool{}
	d.EachNode(func(n *Node) bool { used[n.ID] = true; return true })
	for i := 1; ; i++ {
		id := fmt.Sprintf("%s-%d", prefix, i)
		if !used[id] {
			return id
		}
	}
}

// IDAllocator returns a generator of ids that are unused in the document and
// never repeat, so a batch of nodes can be built before any is added.
// NewID alone repeats an id until its node is in the tree.
func (d *Document) IDAllocator() func(prefix string) string {
	used := map[string]bool{}
	d.EachNode(func(n *Node) bool { used[n.ID] = true; return true })
	return func(prefix string) string {
		if prefix == "" {
			prefix = "node"
		}
		for i := 1; ; i++ {
			id := fmt.Sprintf("%s-%d", prefix, i)
			if !used[id] {
				used[id] = true
				return id
			}
		}
	}
}

// sortedKeys maps deterministically for stable output.
func sortedKeys[V any](m map[string]V) []string {
	return slices.Sorted(maps.Keys(m))
}
