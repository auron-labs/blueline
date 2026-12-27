package ble

// decode.go reads a document's layers in one pass. encoding/json decodes a
// layer by scanning its text several times over and allocating every property
// name and value; a design repeats a few names and values thousands of times.

import (
	"bytes"
	"encoding/json"
	"unicode/utf8"
)

// maxFastDepth is the nesting the fast decoder follows; encoding/json, which
// has its own limit, decodes anything deeper.
const maxFastDepth = 1000

// maxInterned is the longest string the decoder shares between its uses.
const maxInterned = 32

// decoder decodes the plain JSON documents are written in. Whatever else it
// meets (malformed text, repeated names, invalid UTF-8) makes it give up, and
// the caller decodes the text with encoding/json, whose result and errors are
// the ones that count.
type decoder struct {
	src []byte
	pos int
	// keys, strs and nums hold one copy of each short name, string and number.
	keys map[string]string
	strs map[string]any
	nums map[string]any
	// props, items and nodes are stacks of the values read so far of the
	// objects, lists and child lists still open.
	props []property
	items []any
	nodes []*Node
}

type property struct {
	key   string
	value any
}

func newDecoder(src []byte) *decoder {
	return &decoder{src: src, keys: map[string]string{}, strs: map[string]any{}, nums: map[string]any{}}
}

// decodeNode decodes the JSON text of one node with its subtree.
func decodeNode(src []byte) (*Node, error) {
	if n, ok := newDecoder(src).root(); ok {
		return n, nil
	}
	cj := &nodeJSON{}
	if err := cj.UnmarshalJSON(src); err != nil {
		return nil, err
	}
	return nodeFromJSON(cj)
}

// decodeLayers decodes src like decodeDocument, with its layers as nodes. It
// reports false for text encoding/json has to decode.
func decodeLayers(src []byte) (*rawDocument, []*Node, bool) {
	d := newDecoder(src)
	// rest is the document without its layers.
	rest := []byte{'{'}
	var layers []*Node
	seen := map[string]bool{}
	if !d.next('{') {
		return nil, nil, false
	}
	for first := true; !d.next('}'); first = false {
		if !first && !d.next(',') {
			return nil, nil, false
		}
		key, ok := d.key()
		if !ok || seen[key] {
			return nil, nil, false
		}
		seen[key] = true
		if key == "children" {
			if layers, ok = d.children(1); !ok {
				return nil, nil, false
			}
			if layers == nil {
				layers = []*Node{} // an empty list is written back as one
			}
			continue
		}
		// encoding/json matches a field's name in any case.
		if bytes.EqualFold([]byte(key), []byte("children")) {
			return nil, nil, false
		}
		d.space()
		start := d.pos
		if _, ok := d.value(1); !ok {
			return nil, nil, false
		}
		if len(rest) > 1 {
			rest = append(rest, ',')
		}
		rest = appendJSONString(rest, key)
		rest = append(rest, ':')
		rest = append(rest, src[start:d.pos]...)
	}
	// Anything after the document is for decodeJSON to reject.
	if d.space(); d.pos != len(src) {
		return nil, nil, false
	}
	var raw rawDocument
	if err := decodeJSON(append(rest, '}'), &raw); err != nil {
		return nil, nil, false
	}
	return &raw, layers, true
}

func (d *decoder) space() {
	for d.pos < len(d.src) {
		switch d.src[d.pos] {
		case ' ', '\n', '\r', '\t':
			d.pos++
		default:
			return
		}
	}
}

// next skips white space and, when c follows, c.
func (d *decoder) next(c byte) bool {
	d.space()
	if d.pos < len(d.src) && d.src[d.pos] == c {
		d.pos++
		return true
	}
	return false
}

// text reads a string and returns what is between its quotes, and whether that
// holds escapes.
func (d *decoder) text() (text []byte, escaped, ok bool) {
	if !d.next('"') {
		return nil, false, false
	}
	start, ascii := d.pos, true
	for i := start; i < len(d.src); i++ {
		switch c := d.src[i]; {
		case c == '"':
			d.pos = i + 1
			text = d.src[start:i]
			return text, escaped, ascii || utf8.Valid(text)
		case c == '\\':
			escaped = true
			i++
		case c < 0x20:
			return nil, false, false
		case c >= utf8.RuneSelf:
			ascii = false
		}
	}
	return nil, false, false
}

func unescape(text []byte) (string, bool) {
	quoted := make([]byte, 0, len(text)+2)
	quoted = append(append(append(quoted, '"'), text...), '"')
	var s string
	err := json.Unmarshal(quoted, &s)
	return s, err == nil
}

// key reads a property name and the colon after it.
func (d *decoder) key() (string, bool) {
	text, escaped, ok := d.text()
	if !ok || !d.next(':') {
		return "", false
	}
	if escaped {
		return unescape(text)
	}
	key, ok := d.keys[string(text)]
	if !ok {
		key = string(text)
		d.keys[key] = key
	}
	return key, true
}

func (d *decoder) str() (any, bool) {
	text, escaped, ok := d.text()
	if !ok {
		return nil, false
	}
	if escaped {
		return unescape(text)
	}
	if len(text) > maxInterned {
		return string(text), true
	}
	v, ok := d.strs[string(text)]
	if !ok {
		s := string(text)
		v = s
		d.strs[s] = v
	}
	return v, true
}

func (d *decoder) digits() bool {
	start := d.pos
	for d.pos < len(d.src) && d.src[d.pos] >= '0' && d.src[d.pos] <= '9' {
		d.pos++
	}
	return d.pos > start
}

func (d *decoder) at(c byte) bool { return d.pos < len(d.src) && d.src[d.pos] == c }

func (d *decoder) number() (any, bool) {
	start := d.pos
	if d.at('-') {
		d.pos++
	}
	if d.at('0') {
		d.pos++
	} else if !d.digits() {
		return nil, false
	}
	if d.at('.') {
		d.pos++
		if !d.digits() {
			return nil, false
		}
	}
	if d.at('e') || d.at('E') {
		d.pos++
		if d.at('+') || d.at('-') {
			d.pos++
		}
		if !d.digits() {
			return nil, false
		}
	}
	text := d.src[start:d.pos]
	v, ok := d.nums[string(text)]
	if !ok {
		s := string(text)
		v = json.Number(s)
		d.nums[s] = v
	}
	return v, true
}

func (d *decoder) literal(text string, v any) (any, bool) {
	if !bytes.HasPrefix(d.src[d.pos:], []byte(text)) {
		return nil, false
	}
	d.pos += len(text)
	return v, true
}

// value reads any value as encoding/json decodes it into an any, with numbers
// as json.Number.
func (d *decoder) value(depth int) (any, bool) {
	d.space()
	if d.pos >= len(d.src) || depth > maxFastDepth {
		return nil, false
	}
	switch d.src[d.pos] {
	case '"':
		return d.str()
	case '{':
		base := len(d.props)
		d.pos++
		for first := true; !d.next('}'); first = false {
			if !first && !d.next(',') {
				return nil, false
			}
			key, ok := d.key()
			if !ok {
				return nil, false
			}
			v, ok := d.value(depth + 1)
			if !ok {
				return nil, false
			}
			d.props = append(d.props, property{key, v})
		}
		m, ok := d.object(base)
		return m, ok
	case '[':
		base := len(d.items)
		d.pos++
		for first := true; !d.next(']'); first = false {
			if !first && !d.next(',') {
				return nil, false
			}
			v, ok := d.value(depth + 1)
			if !ok {
				return nil, false
			}
			d.items = append(d.items, v)
		}
		list := make([]any, len(d.items)-base)
		copy(list, d.items[base:])
		clear(d.items[base:])
		d.items = d.items[:base]
		return list, true
	case 't':
		return d.literal("true", true)
	case 'f':
		return d.literal("false", false)
	case 'n':
		return d.literal("null", nil)
	}
	return d.number()
}

// object makes a map of the properties above base on the stack. It reports
// false when a name repeats.
func (d *decoder) object(base int) (map[string]any, bool) {
	m := make(map[string]any, len(d.props)-base)
	for _, p := range d.props[base:] {
		m[p.key] = p.value
	}
	unique := len(m) == len(d.props)-base
	clear(d.props[base:])
	d.props = d.props[:base]
	return m, unique
}

// children reads a list of nodes.
func (d *decoder) children(depth int) ([]*Node, bool) {
	if !d.next('[') || depth > maxFastDepth {
		return nil, false
	}
	base := len(d.nodes)
	for first := true; !d.next(']'); first = false {
		if !first && !d.next(',') {
			return nil, false
		}
		n, ok := d.node(depth + 1)
		if !ok {
			return nil, false
		}
		d.nodes = append(d.nodes, n)
	}
	if len(d.nodes) == base {
		return nil, true
	}
	list := make([]*Node, len(d.nodes)-base)
	copy(list, d.nodes[base:])
	clear(d.nodes[base:])
	d.nodes = d.nodes[:base]
	return list, true
}

// root decodes a text that is one node and nothing else.
func (d *decoder) root() (*Node, bool) {
	n, ok := d.node(1)
	d.space()
	return n, ok && d.pos == len(d.src)
}

func (d *decoder) node(depth int) (*Node, bool) {
	if !d.next('{') {
		return nil, false
	}
	n := &Node{}
	base := len(d.props)
	var hasID, hasType, hasChildren bool
	for first := true; !d.next('}'); first = false {
		if !first && !d.next(',') {
			return nil, false
		}
		key, ok := d.key()
		if !ok {
			return nil, false
		}
		var repeated bool
		switch key {
		case "id":
			// An id is not repeated, so it is not worth remembering.
			text, escaped, ok := d.text()
			if !ok || escaped {
				return nil, false
			}
			repeated, hasID, n.ID = hasID, true, string(text)
		case "type":
			v, ok := d.value(depth + 1)
			if !ok {
				return nil, false
			}
			// Anything but a string reads as none.
			repeated, hasType = hasType, true
			n.Type, _ = v.(string)
		case "children":
			repeated, hasChildren = hasChildren, true
			d.space()
			if !d.at('[') {
				return nil, false
			}
			if n.children, ok = d.children(depth + 1); !ok {
				return nil, false
			}
			for _, c := range n.children {
				c.parent = n
			}
		default:
			v, ok := d.value(depth + 1)
			if !ok {
				return nil, false
			}
			d.props = append(d.props, property{key, v})
		}
		if repeated {
			return nil, false
		}
	}
	var ok bool
	n.props, ok = d.object(base)
	return n, ok
}
