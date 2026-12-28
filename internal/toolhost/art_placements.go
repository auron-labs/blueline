package toolhost

// art_placements.go finds the designs that place artwork from an art file.

import (
	"blueline/internal/ble"
	"blueline/internal/docpath"
	"blueline/internal/libraries"
	"blueline/internal/projects"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
)

// ArtPlacement is a design that places artboards of an art file.
type ArtPlacement struct {
	FilePath  string
	Artboards []string
}

// ArtPlacements lists what places artwork from the art file at path. Designs
// are read without loading their imports: one whose artboard is gone no longer
// loads, and still places it.
func (h *Host) ArtPlacements(path string) ([]ArtPlacement, error) {
	registered, err := h.env.RegisteredProjects()
	if err != nil {
		return nil, err
	}
	project := projects.ForDocument(registered, path)
	if project == nil {
		return nil, nil
	}
	designs, err := projects.DiscoverDesigns(*project)
	if err != nil {
		return nil, err
	}
	vendored, err := libraries.DiscoverVendored(*project)
	if err != nil {
		return nil, err
	}
	files := make([]string, 0, len(designs)+len(vendored))
	for _, d := range designs {
		files = append(files, d.Path)
	}
	for _, lib := range vendored {
		files = append(files, lib.Path)
	}
	var out []ArtPlacement
	for _, file := range files {
		if docpath.Canonical(file) == docpath.Canonical(path) {
			continue
		}
		doc, err := h.unlinkedDoc(file)
		if err != nil {
			slog.Warn("find placed artwork", "path", file, "error", err)
			continue
		}
		var artboards []string
		for _, alias := range doc.ImportAliases(path) {
			artboards = append(artboards, doc.RefsInto(alias)...)
		}
		if artboards != nil {
			out = append(out, ArtPlacement{FilePath: file, Artboards: artboards})
		}
	}
	return out, nil
}

// unlinkedDoc is the open design at path, else the file without its imports.
func (h *Host) unlinkedDoc(path string) (*ble.Document, error) {
	if key := h.sessionKey(path); key != "" {
		return h.sessions[key].Doc, nil
	}
	data, err := os.ReadFile(path) //nolint:gosec // G304: a design of the project
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	return ble.ParseUnlinked(data, filepath.Dir(path))
}
