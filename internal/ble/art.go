package ble

// art.go: art files. An art file holds logos and illustrations drawn as
// vectors: each top-level frame is an artboard, one piece of artwork. A design
// imports the file and places an artboard as a ref, which scales the artwork to
// the instance's size.

import (
	"blueline/internal/docpath"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
)

// ArtMetadata marks a document as an art file.
type ArtMetadata struct{}

// ArtboardSize is the side of the artboard a new art file starts with.
const ArtboardSize = 512

// Art returns the document's art file metadata, or nil for other documents.
func (d *Document) Art() *ArtMetadata {
	if d.Blueline == nil {
		return nil
	}
	return d.Blueline.Art
}

// Artboard reports whether n is a piece of artwork in an art file.
func (n *Node) Artboard() bool {
	return n.Type == "frame" && n.parent == nil && n.doc != nil && n.doc.Art() != nil
}

// Placeable reports whether an instance can copy n: a component or an
// artboard.
func (n *Node) Placeable() bool { return n.Reusable() || n.Artboard() }

// Artboards returns the art file's artboards in document order, none for other
// documents.
func (d *Document) Artboards() []*Node {
	var out []*Node
	for _, n := range d.Children {
		if n.Artboard() {
			out = append(out, n)
		}
	}
	return out
}

// NewArt returns an art file with one empty square artboard.
func NewArt() *Document {
	d := NewDocument()
	d.Blueline = &BluelineMetadata{SchemaVersion: BluelineSchemaVersion, Art: &ArtMetadata{}}
	d.AddChild(nil, NewNode(d.NewID("artboard"), "frame", map[string]any{
		"name": "Artboard", "x": 0.0, "y": 0.0, "width": float64(ArtboardSize), "height": float64(ArtboardSize),
	}))
	return d
}

// setArtboardDefaults gives a new artboard the layout and clipping of a
// drawing surface, leaving what its author chose.
func setArtboardDefaults(n *Node) {
	if !n.Has("layout") {
		n.Set("layout", "none")
	}
	if !n.Has("clip") {
		n.Set("clip", true)
	}
}

// CheckImportsInto fails when adding the imports to the file own would make a
// file import itself, after which neither file would load. An import that
// cannot be read is left for loading it to report.
func CheckImportsInto(own string, imports map[string]string) error {
	if own == "" {
		return nil
	}
	own = docpath.Canonical(own)
	for _, alias := range sortedKeys(imports) {
		path := docpath.Canonical(imports[alias])
		if path == own {
			return fmt.Errorf("these layers use %s, so they can't go into that file itself", filepath.Base(path))
		}
		if lib, err := readLibraryFile(path); err == nil && lib.DependsOnSystem(own) {
			return fmt.Errorf("these layers use %s, which already uses %s, so each would include the other", filepath.Base(path), filepath.Base(own))
		}
	}
	return nil
}

// PlaceArt adds an instance of the artboard of the art file at path under
// parent (nil = top level), importing the file first when the design does not,
// as one undo step. own is the design's own file. A width or height of 0 is
// left unset, so the artwork keeps its aspect, or its own size without either.
// It returns the instance and the alias the file is imported under.
func (w *Workspace) PlaceArt(own, path, artboard string, parent *Node, x, y, width, height float64) (*Node, string, error) {
	if w.Doc.dir == "" {
		return nil, "", errors.New("save the design before placing artwork in it")
	}
	path, own = docpath.Canonical(path), docpath.Canonical(own)
	if path == own {
		return nil, "", errors.New("artwork cannot be placed in its own file; instance the artboard there instead")
	}
	art, err := ReadArt(path)
	if err != nil {
		return nil, "", err
	}
	if n := art.FindLocal(artboard); n == nil || !n.Artboard() {
		return nil, "", fmt.Errorf("%s has no artboard %q", filepath.Base(path), artboard)
	}
	// A file that imports this one back would never finish loading.
	if art.DependsOnSystem(own) {
		return nil, "", fmt.Errorf("%s already uses this file, so placing it would make each include the other", filepath.Base(path))
	}
	rel, err := w.Doc.relativeImport(path)
	if err != nil {
		return nil, "", err
	}
	var inst *Node
	alias := ""
	err = w.Edit("Place artwork", func(current *Document) error {
		d := current.Clone()
		if d.Imports == nil {
			d.Imports = map[string]string{}
		}
		alias = d.importAlias(path, "art")
		if d.Imports[alias] == "" {
			d.Imports[alias] = filepath.ToSlash(rel)
			if err := d.loadImports(); err != nil {
				return err
			}
		}
		current.ReplaceWith(d)
		props := map[string]any{"ref": alias + ":" + artboard, "x": x, "y": y}
		if width > 0 {
			props["width"] = width
		}
		if height > 0 {
			props["height"] = height
		}
		inst = NewNode(current.NewID("art"), "ref", props)
		var into *Node
		if parent != nil {
			if into = current.FindLocal(parent.ID); into == nil {
				return fmt.Errorf("no node %q to place into", parent.ID)
			}
		}
		current.AddChild(into, inst)
		return nil
	})
	if err != nil {
		return nil, "", err
	}
	return inst, alias, nil
}

// ReadArt reads the art file at path, or fails when it is not one.
func ReadArt(path string) (*Document, error) {
	d, err := readLibraryFile(path)
	if err != nil {
		return nil, err
	}
	if d.Art() == nil {
		return nil, fmt.Errorf("%s is not an art file", filepath.Base(path))
	}
	if err := d.libraryLoadError(); err != nil {
		return nil, err
	}
	return d, nil
}

// artFit is an instance of an artboard still to be scaled: the instance's
// depth and the artboard's own size.
type artFit struct {
	depth         int
	width, height any
}

// fitExpansion scales the artwork placed in an expanded subtree, innermost
// first, each in the modes in force where it is shown.
func (d *Document) fitExpansion(e *Expanded, around Theme, top bool) {
	theme := maps.Clone(around)
	d.applyTheme(theme, e.Node, top)
	for _, child := range e.Children {
		d.fitExpansion(child, theme, false)
	}
	for _, fit := range e.fits {
		d.fitArtwork(e, fit, theme)
	}
	e.fits = nil
}

// fitArtwork scales the expansion of an artboard to the box its instances give
// it: a width or height alone scales by that side, both fit the artwork inside
// them, centred. Sides given as fit_content or fill_container, or left out, do
// not scale. It sets the side they leave out.
func (d *Document) fitArtwork(root *Expanded, fit artFit, theme Theme) {
	natural := func(value any) float64 {
		n, _ := d.EvalNum(&Node{props: map[string]any{"size": value}}, "size", theme)
		return n
	}
	w, h := natural(fit.width), natural(fit.height)
	if w <= 0 || h <= 0 {
		return
	}
	wanted := func(key string) (float64, bool) {
		if !root.wroteBy(key, fit.depth) {
			return 0, false
		}
		n, ok := d.EvalNum(root.Node, key, theme)
		return n, ok && n > 0
	}
	wantW, hasW := wanted("width")
	wantH, hasH := wanted("height")
	var factor, dx, dy float64
	switch {
	case hasW && hasH:
		factor = min(wantW/w, wantH/h)
		dx, dy = (wantW-w*factor)/2, (wantH-h*factor)/2
	case hasW:
		factor = wantW / w
	case hasH:
		factor = wantH / h
	default:
		return
	}
	d.scaleExpansion(root, root, fit.depth, factor, theme)
	if root.Node.Str("layout") != "none" {
		return
	}
	// The artwork sits in the middle of the instance's box.
	for _, child := range root.Children {
		for key, by := range map[string]float64{"x": dx, "y": dy} {
			if by != 0 && !child.wroteBy(key, fit.depth) {
				child.Node.Set(key, RoundTo(child.Node.NumOr(key, 0)+by, 3))
			}
		}
	}
}

// scaledLengths are the properties whose token bindings scaleExpansion reads
// out: a bound value would not scale.
var scaledLengths = []string{"x", "y", "width", "height", "gap", "padding", "cornerRadius", "strokeWidth", "fontSize", "letterSpacing"}

// scaleExpansion scales the values of the artwork below root. What the
// instance at depth, or one around it, wrote is at its size already. The
// artboard's own origin is not moved: its x and y are where it sits on the art
// file's canvas.
func (d *Document) scaleExpansion(root, e *Expanded, depth int, factor float64, theme Theme) {
	// A layer the instance's override put here is at its size too.
	if e != root && e.by > 0 && e.by <= depth {
		return
	}
	n := e.Node
	for _, key := range scaledLengths {
		if raw, ok := n.get(key); ok && !e.wroteBy(key, depth) && AnyVariableRef(raw, anyName) {
			n.Set(key, d.readRefs(raw, theme))
		}
	}
	if raw, ok := n.get("effect"); ok && !e.wroteBy("effect", depth) && AnyVariableRef(raw, anyName) {
		n.Set("effect", d.readEffectLengths(raw, theme))
	}
	// A stroke without a width is drawn 1 wide, which scales too.
	if n.Has("stroke") && !n.Has("strokeWidth") && !e.wroteBy("stroke", depth) {
		n.Set("strokeWidth", 1.0)
	}
	for key, v := range scaledProps(n.Type, n.props, factor) {
		if !e.wroteBy(key, depth) && (e != root || key != "x" && key != "y") {
			n.Set(key, v)
		}
	}
	for _, child := range e.Children {
		t := maps.Clone(theme)
		d.applyTheme(t, child.Node, false)
		d.scaleExpansion(root, child, depth, factor, t)
	}
}

func anyName(string) bool { return true }

// readRefs is value with the token references in it, in lists and maps too,
// replaced by what they stand for in theme. One that does not resolve stays.
func (d *Document) readRefs(value any, theme Theme) any {
	return mapRefs(value, func(name string) (any, bool) {
		v, err := d.Eval("$"+name, theme)
		return v, err == nil
	})
}

// readEffectLengths reads out the lengths of one effect or a list of them.
// Their colours stay bound, as fills do.
func (d *Document) readEffectLengths(value any, theme Theme) any {
	switch t := value.(type) {
	case []any:
		out := make([]any, len(t))
		for i, item := range t {
			out[i] = d.readEffectLengths(item, theme)
		}
		return out
	case map[string]any:
		out := maps.Clone(t)
		for _, key := range []string{"blur", "spread", "radius", "offset"} {
			if item, ok := out[key]; ok {
				out[key] = d.readRefs(item, theme)
			}
		}
		return out
	}
	return d.readRefs(value, theme)
}
