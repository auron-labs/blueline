package session

// export_markup.go: HTML, React and SVG export of the selection, through the
// markup package.

import (
	"blueline/internal/ble"
	"blueline/internal/markup"
	"fmt"
	"os"
	"path/filepath"
	"sort"
)

func (s *Session) markupSource(box ble.Rect, roots []*ble.Expanded) markup.Source {
	return markup.Source{Doc: s.Doc, Layout: s.Layout(), Box: box, Roots: roots}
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
	names := make([]string, 0, len(export.Files))
	for name := range export.Files {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		target := filepath.Join(dir, filepath.FromSlash(name))
		if single && name == export.Main {
			target = path
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil { //nolint:gosec // G301: exported projects are meant to be readable
			return nil, fmt.Errorf("create folder for %s: %w", name, err)
		}
		if err := os.WriteFile(target, export.Files[name], 0o644); err != nil { //nolint:gosec // G306: exported files are meant to be readable
			return nil, fmt.Errorf("write %s: %w", target, err)
		}
	}
	return export.Warnings, nil
}

// SelectionHTML renders the selection as a self-contained HTML document with
// embedded images, for the clipboard.
func (s *Session) SelectionHTML() string {
	export, err := s.buildMarkup(markup.Options{})
	if err != nil {
		return ""
	}
	return string(export.Files[export.Main])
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
