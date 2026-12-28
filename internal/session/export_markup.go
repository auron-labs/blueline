package session

// export_markup.go: HTML and React export of the selection, through the
// markup package.

import (
	"blueline/internal/ble"
	"blueline/internal/markup"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
)

func (s *Session) markupSource(box ble.Rect, roots []*ble.Expanded) markup.Source {
	return markup.Source{Doc: s.Doc, Layout: s.Layout(), Box: box, Roots: roots}
}

// NodeSVG is one layer and what it holds as an SVG document whose viewBox is
// the layer's box at 0 0, or for a turned or flipped layer the box of what it
// draws. nodeID may be "instanceId/path".
func (s *Session) NodeSVG(nodeID string) ([]byte, error) {
	e := s.Layout().Find(nodeID)
	if e == nil {
		return nil, fmt.Errorf("no node %q; for a node inside an instance use \"instanceId/path\"", nodeID)
	}
	box := s.Layout().Boxes.At(e)
	if box.W <= 0 || box.H <= 0 {
		return nil, fmt.Errorf("node %q has no size to export", nodeID)
	}
	if !s.Doc.NodeTransform(e, box, s.Doc.ThemeAt(e)).Identity() {
		box = s.drawnBounds(e)
		if box.W <= 0 || box.H <= 0 {
			return nil, fmt.Errorf("node %q draws nothing to export", nodeID)
		}
	}
	src := s.markupSource(box, []*ble.Expanded{e})
	src.AtOrigin = true
	return []byte(markup.SVG(src)), nil
}

// drawnBounds is the box, in the space around e, of what e and its contents
// cover once turned and flipped.
func (s *Session) drawnBounds(e *ble.Expanded) ble.Rect {
	box, theme := s.Layout().Boxes.At(e), s.Doc.ThemeAt(e)
	all := box
	if clip, _ := s.Doc.EvalBool(e.Node, "clip", theme); !clip {
		for _, child := range e.Children {
			all, _ = ble.UnionAll(all, s.drawnBounds(child))
		}
	}
	all = s.Doc.NodeTransform(e, box, theme).Matrix().MapRect(all)
	// Turning leaves noise in the last digits, which the viewBox would print.
	return ble.Rect{X: ble.RoundTo(all.X, 3), Y: ble.RoundTo(all.Y, 3), W: ble.RoundTo(all.W, 3), H: ble.RoundTo(all.H, 3)}
}

// buildMarkup renders the selection (the whole design when nothing is
// selected) into the files for opts.
func (s *Session) buildMarkup(opts markup.Options) (*markup.Result, error) {
	box := s.exportBox()
	return markup.Build(s.markupSource(box, s.selectionRoots()), opts)
}

// ExportHTMLAs writes the export for opts and returns what the person should
// know about it. A single-file scaffold writes the page to path and any
// copied images to an assets folder beside it; a project scaffold writes the
// folder path.
func (s *Session) ExportHTMLAs(path string, opts markup.Options) ([]string, error) {
	export, err := s.buildMarkup(opts)
	if err != nil {
		return nil, err
	}
	single := opts.Scaffold != markup.ScaffoldProject
	dir := path
	if single {
		dir = filepath.Dir(path)
	}
	names := slices.Sorted(maps.Keys(export.Files))
	for _, name := range names {
		target := filepath.Join(dir, filepath.FromSlash(name))
		if single && name == export.Main {
			target = path
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil { //nolint:gosec // G301: exported projects are meant to be readable
			return nil, fmt.Errorf("create folder for %s: %w", name, err)
		}
		if err := writeExport(target, export.Files[name]); err != nil {
			return nil, err
		}
	}
	return export.Warnings, nil
}

// SelectionHTML renders the selection as a self-contained HTML document with
// embedded images, for the clipboard.
func (s *Session) SelectionHTML() (string, error) {
	export, err := s.buildMarkup(markup.Options{})
	if err != nil {
		return "", err
	}
	return string(export.Files[export.Main]), nil
}

// SelectionReact renders the selection as TSX components for the clipboard,
// with images embedded.
func (s *Session) SelectionReact(mode string) (string, error) {
	export, err := s.buildMarkup(markup.Options{Mode: mode})
	if err != nil {
		return "", err
	}
	return string(export.Files[export.Main]), nil
}
