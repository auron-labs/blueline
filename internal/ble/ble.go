package ble

// ble.go implements the .ble document model (format version 1): a typed node tree that preserves absent-versus-explicit properties by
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
	"strconv"
	"strings"
	"sync/atomic"
	"unicode/utf8"
)

// FormatVersion is the version of the native .ble format, the only one Parse
// accepts. PenDevVersion is the pen.dev .pen schema version that import reads.
const (
	FormatVersion = "1"
	PenDevVersion = "2.22"
)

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

// Revision returns a value that differs after any node mutation, library
// load or committed workspace change of this document, so a view can tell
// that something may have changed without comparing documents.
func (d *Document) Revision() uint64 { return atomic.LoadUint64(&d.rev) }

// touch advances the revision; a detached node has no document to advance.
func (d *Document) touch() {
	if d != nil {
		atomic.AddUint64(&d.rev, 1)
	}
}

// Set writes a property; nil deletes it, restoring "absent".
func (n *Node) Set(key string, v any) {
	n.doc.touch()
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

func (n *Node) boolean(key string) (bool, bool) {
	if v, ok := n.get(key); ok {
		b, ok := v.(bool)
		return b, ok
	}
	return false, false
}

func (n *Node) BoolOr(key string, d bool) bool {
	if v, ok := n.boolean(key); ok {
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

func (n *Node) Label() string {
	if name := n.Name(); name != "" {
		return name
	}
	return n.Type + " " + n.ID
}

func (n *Node) Path() string {
	parts := []string{n.ID}
	for p := n.parent; p != nil; p = p.parent {
		parts = append([]string{p.ID}, parts...)
	}
	return strings.Join(parts, "/")
}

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

// ReID gives n and its descendants fresh ids from newID, a
// Document.IDAllocator.
func (n *Node) ReID(newID func(prefix string) string) {
	n.ID = newID(n.Type)
	for _, k := range n.Children {
		k.ReID(newID)
	}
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

func (n *Node) Each(fn func(*Node) bool) {
	if !fn(n) {
		return
	}
	for _, c := range n.Children {
		c.Each(fn)
	}
}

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

	dir     string
	libs    map[string]*Document
	rev     uint64
	libErrs map[string]error
	// ThemeOverride is the app's active theme selection per axis
	// (session-level, not serialized).
	ThemeOverride Theme `json:"-"`
}

func (d *Document) ReplaceWith(other *Document) {
	rev := d.Revision()
	*d = *other
	atomic.StoreUint64(&d.rev, rev+1)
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

func NewDocument() *Document {
	d := &Document{Version: FormatVersion, Children: []*Node{}}
	return d
}

func (d *Document) Dir() string { return d.dir }

// SetDir resolves libraries again only when the document moves.
func (d *Document) SetDir(dir string) {
	if d.dir == dir {
		return
	}
	d.dir = dir
	_ = d.loadLibraries(map[string]bool{})
}

func (d *Document) LibErrors() map[string]error { return d.libErrs }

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

func (d *Document) EachNode(fn func(*Node) bool) {
	for _, c := range d.Children {
		c.Each(fn)
	}
}

func (d *Document) NodeCount() int {
	n := 0
	d.EachNode(func(*Node) bool { n++; return true })
	return n
}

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
			for i+1 < len(src) && (src[i] != '*' || src[i+1] != '/') {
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
		Blueline  *BluelineMetadata    `json:"blueline"`
	}
	if err := dec.Decode(&raw); err != nil {
		return nil, fmt.Errorf("not a .ble document: %w", err)
	}
	if raw.Version != FormatVersion {
		return nil, fmt.Errorf("unsupported .ble version %q (supported: %s)", raw.Version, FormatVersion)
	}
	d := &Document{
		Version:   raw.Version,
		Themes:    raw.Themes,
		Imports:   raw.Imports,
		Variables: raw.Variables,
		Blueline:  raw.Blueline,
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
		if cached != nil && cached.Library(alias) != nil && CanonicalDocumentPath(cached.ImportPath(alias)) == CanonicalDocumentPath(d.ImportPath(alias)) {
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
			f, err := os.Open(path)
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
			file.Close()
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

// Write emits one node, variable, theme axis and import per line, so an edit
// to one of them is a one-line diff and unrelated edits merge cleanly.
func (d *Document) Write(w io.Writer) error {
	t, err := d.text(nil, nil)
	if err != nil {
		return err
	}
	_, err = w.Write(t.bytes)
	return err
}

// docText is a serialized document and where each top-level layer's text lies
// in it, so two serializations show which layers an edit changed.
type docText struct {
	bytes    []byte
	layers   []*Node
	spans    [][2]int
	children [2]int // the span of the children list, layers included
}

func (t docText) layer(i int) []byte { return t.bytes[t.spans[i][0]:t.spans[i][1]] }

// text serializes the document. Layers prev holds at the same place, other
// than those in changed, are copied from prev rather than written again.
func (d *Document) text(prev *docText, changed map[*Node]bool) (docText, error) {
	var b bytes.Buffer
	if prev != nil {
		b.Grow(len(prev.bytes) + len(prev.bytes)/8)
	}
	var t docText
	jw := newJSONWriter(&b)
	b.WriteString("{\n  \"version\": ")
	if err := jw.value(d.Version); err != nil {
		return t, err
	}
	if err := writeEntryLines(jw, "themes", d.Themes); err != nil {
		return t, err
	}
	if err := writeEntryLines(jw, "imports", d.Imports); err != nil {
		return t, err
	}
	if err := writeEntryLines(jw, "variables", d.Variables); err != nil {
		return t, err
	}
	b.WriteString(",\n  \"children\": [")
	t.children[0] = b.Len()
	// A copy: Remove shifts d.Children in place, which would rewrite this record.
	t.layers, t.spans = slices.Clone(d.Children), make([][2]int, len(d.Children))
	for i, n := range d.Children {
		if i > 0 {
			b.WriteByte(',')
		}
		t.spans[i][0] = b.Len()
		if prev != nil && i < len(prev.layers) && prev.layers[i] == n && !changed[n] {
			b.Write(prev.layer(i))
		} else if err := writeNodeLine(jw, n, "    "); err != nil {
			return t, err
		}
		t.spans[i][1] = b.Len()
	}
	t.children[1] = b.Len()
	if len(d.Children) > 0 {
		b.WriteString("\n  ")
	}
	b.WriteString("]")
	if d.Blueline != nil {
		var meta bytes.Buffer
		if err := writeCompactJSON(&meta, d.Blueline); err != nil {
			return t, err
		}
		b.WriteString(",\n  \"blueline\": ")
		if err := json.Indent(&b, meta.Bytes(), "  ", "  "); err != nil {
			return t, err
		}
	}
	b.WriteString("\n}\n")
	t.bytes = b.Bytes()
	return t, nil
}

func writeCompactJSON(b *bytes.Buffer, v any) error {
	return newJSONWriter(b).value(v)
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

func (w jsonWriter) value(v any) error {
	if out, ok := appendJSON(w.b.AvailableBuffer(), v); ok {
		w.b.Write(out)
		return nil
	}
	if err := w.enc.Encode(v); err != nil {
		return err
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
		if math.IsInf(v, 0) || math.IsNaN(v) {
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
		// Only a number may start with a minus or a digit and end in a digit.
		if first, last := v[0], v[len(v)-1]; (first != '-' && (first < '0' || first > '9')) || last < '0' || last > '9' || !json.Valid([]byte(v)) {
			return b, false
		}
		return append(b, v...), true
	case map[string]any:
		if v == nil {
			return append(b, "null"...), true
		}
		b = append(b, '{')
		for i, key := range slices.Sorted(maps.Keys(v)) {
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

func appendJSONString(b []byte, s string) []byte {
	const hex = "0123456789abcdef"
	b = append(b, '"')
	start := 0
	for i := 0; i < len(s); {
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
		if err := w.value(key); err != nil {
			return err
		}
		w.b.WriteString(": ")
		if err := w.value(entries[key]); err != nil {
			return err
		}
	}
	w.b.WriteString("\n  }")
	return nil
}

// writeNodeLine puts id and type first and children last, so a node's line
// identifies it and holds only its own properties.
func writeNodeLine(w jsonWriter, n *Node, indent string) error {
	b := w.b
	b.WriteString("\n" + indent + `{"id":`)
	if err := w.value(n.ID); err != nil {
		return err
	}
	b.WriteString(`,"type":`)
	if err := w.value(n.Type); err != nil {
		return err
	}
	keys := (*w.keys)[:0]
	for key := range n.Props {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	*w.keys = keys
	for _, key := range keys {
		if key == "id" || key == "type" || key == "children" {
			continue // the node's own fields win, as in MarshalJSON
		}
		b.WriteByte(',')
		if err := w.value(key); err != nil {
			return err
		}
		b.WriteByte(':')
		if err := w.value(n.Props[key]); err != nil {
			return err
		}
	}
	if len(n.Children) > 0 {
		b.WriteString(`,"children":[`)
		for i, c := range n.Children {
			if i > 0 {
				b.WriteByte(',')
			}
			if err := writeNodeLine(w, c, indent+"  "); err != nil {
				return err
			}
		}
		b.WriteString("\n" + indent + "]")
	}
	b.WriteByte('}')
	return nil
}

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
		Blueline:      d.Blueline.Clone(),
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

// Validate enforces structural invariants: unique ids, known types,
// sane geometry where literal, valid refs (existing reusable targets,
// acyclic), valid descendant paths and import aliases.
func (d *Document) Validate() error { return d.validate(nil) }

// validate is Validate checking the geometry only of the top-level layers in
// changed, when it is not nil: an edit confined to them leaves the others'
// as they were.
func (d *Document) validate(changed map[*Node]bool) error {
	if d.Blueline != nil {
		if d.Blueline.SchemaVersion != 1 {
			return fmt.Errorf("unsupported blueline schema version %d (supported: 1)", d.Blueline.SchemaVersion)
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
	}
	ids := map[string]*Node{}
	var refs []*Node
	var verr error
	count := 0
	geometry := true
	check := func(n *Node) bool {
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
		if geometry {
			for _, k := range []string{"x", "y", "width", "height", "rotation"} {
				if v, ok := n.Num(k); ok && (math.IsNaN(v) || math.IsInf(v, 0)) {
					verr = fmt.Errorf("node %q has non-finite %s", n.ID, k)
					return false
				}
			}
		}
		if n.Type == "ref" {
			refs = append(refs, n)
		}
		return true
	}
	for _, layer := range d.Children {
		geometry = changed == nil || changed[layer]
		layer.Each(check)
	}
	if verr != nil {
		return verr
	}
	// Refs are checked once every id is known, so that a ref may target a
	// node after it.
	for _, n := range refs {
		ref := n.RefID()
		if ref == "" {
			return fmt.Errorf("ref %q has no target", n.ID)
		}
		target := ids[ref]
		if strings.IndexByte(ref, ':') > 0 {
			target = d.Find(ref)
		}
		if target == nil {
			return fmt.Errorf("ref %q targets missing node %q", n.ID, ref)
		}
		if !target.Reusable() {
			return fmt.Errorf("ref %q targets non-reusable node %q", n.ID, ref)
		}
		if n.Reusable() && ref == n.ID {
			return fmt.Errorf("ref %q targets itself", n.ID)
		}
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
	d.touch()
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

func (n *Node) Remove() {
	n.doc.touch()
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

func (d *Document) Insert(parent *Node, index int, n *Node) {
	d.touch()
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

// siblings returns the child list containing n (top-level if nil-safe).
func (n *Node) siblings() []*Node {
	if n == nil {
		return nil
	}
	if n.parent == nil {
		return n.doc.Children
	}
	return n.parent.Children
}

func (n *Node) Index() int {
	for i, c := range n.siblings() {
		if c == n {
			return i
		}
	}
	return -1
}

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

func sortedKeys[V any](m map[string]V) []string {
	return slices.Sorted(maps.Keys(m))
}
