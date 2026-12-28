package svgimport

// parse.go reads SVG markup into an element tree, within the limits that
// keep a hostile file cheap.

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
)

// Limits on what an import reads and writes. Markup comes from anywhere.
const (
	// MaxBytes is the largest markup Import reads.
	MaxBytes = 8 << 20
	// maxElements bounds the elements read, and again the elements drawn,
	// which <use> can multiply.
	maxElements = 20_000
	maxDepth    = 64
	// maxUseDepth bounds <use> referring to a <use>.
	maxUseDepth = 8
	// maxRead bounds the attribute and text bytes converted, which <use> and
	// shared gradients can multiply.
	maxRead = 16 << 20
	// maxText bounds the bytes of text measured, which costs far more each
	// than the rest.
	maxText = 200_000
	// maxHrefs bounds a gradient referring to a gradient.
	maxHrefs = 8
)

var errTooComplex = errors.New("svg import: the drawing is too complex to import")

type element struct {
	name     string
	attrs    map[string]string
	children []*element
	// classes are the names of the class attribute, each once.
	classes []string
	// parts are the element's character data and children in the order
	// written, which text needs.
	parts []part
}

type part struct {
	text  string
	child *element
}

const svgNamespace = "http://www.w3.org/2000/svg"

// readTree reads the root <svg> element. Elements of other namespaces, which
// drawing tools add for themselves, are dropped.
func readTree(markup []byte) (*element, error) {
	if len(markup) > MaxBytes {
		return nil, fmt.Errorf("svg import: the file is over %d MiB", MaxBytes>>20)
	}
	dec := xml.NewDecoder(bytes.NewReader(markup))
	var root *element
	var stack []*element
	count := 0
	for {
		token, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("svg import: %w", err)
		}
		switch tok := token.(type) {
		case xml.StartElement:
			if tok.Name.Space != "" && tok.Name.Space != svgNamespace {
				if err := dec.Skip(); err != nil {
					return nil, fmt.Errorf("svg import: %w", err)
				}
				continue
			}
			count++
			if count > maxElements || len(stack) >= maxDepth {
				return nil, errTooComplex
			}
			e := &element{name: tok.Name.Local, attrs: map[string]string{}}
			for _, a := range tok.Attr {
				// xlink:href and the like go by their local name; a plain
				// attribute wins.
				if _, taken := e.attrs[a.Name.Local]; !taken || a.Name.Space == "" {
					e.attrs[a.Name.Local] = a.Value
				}
			}
			e.classes = slices.Compact(slices.Sorted(strings.FieldsSeq(e.attrs["class"])))
			switch {
			case len(stack) > 0:
				parent := stack[len(stack)-1]
				parent.children = append(parent.children, e)
				parent.parts = append(parent.parts, part{child: e})
			case root == nil:
				root = e
			default:
				return nil, errors.New("svg import: more than one root element")
			}
			stack = append(stack, e)
		case xml.EndElement:
			stack = stack[:len(stack)-1]
		case xml.CharData:
			if len(stack) > 0 {
				e := stack[len(stack)-1]
				e.parts = append(e.parts, part{text: string(tok)})
			}
		}
	}
	if root == nil || root.name != "svg" {
		return nil, errors.New("svg import: not an SVG document")
	}
	return root, nil
}

// content is an element's own and descendant character data.
func (e *element) content() string {
	var b strings.Builder
	for _, p := range e.parts {
		if p.child != nil {
			b.WriteString(p.child.content())
		} else {
			b.WriteString(p.text)
		}
	}
	return b.String()
}

// length reads a CSS length in pixels, with percentages taken of whole. ok is
// false when s is empty or not a length.
func length(s string, whole float64) (float64, bool) {
	s = strings.TrimSpace(s)
	scale := 1.0
	for _, unit := range []struct {
		suffix string
		pixels float64
	}{
		{"px", 1},
		{"pt", 4.0 / 3},
		{"pc", 16},
		{"mm", 96 / 25.4},
		{"cm", 96 / 2.54},
		{"in", 96},
		{"rem", 16},
		{"em", 16},
		{"%", whole / 100},
	} {
		if n, ok := strings.CutSuffix(s, unit.suffix); ok {
			s, scale = n, unit.pixels
			break
		}
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || !finite(v*scale) {
		return 0, false
	}
	return v * scale, true
}

// numbers reads a list separated by commas or spaces.
func numbers(s string) []float64 {
	var out []float64
	for _, f := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' || r == '\n' || r == '\r' }) {
		v, err := strconv.ParseFloat(f, 64)
		if err != nil || !finite(v) {
			return out
		}
		out = append(out, v)
	}
	return out
}
