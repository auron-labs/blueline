package toolhost

// library_update.go applies an update to a vendored component library,
// whether or not the editor has the copy open.

import (
	"blueline/internal/designfile"
	"blueline/internal/libraries"
	"blueline/internal/projects"
	"fmt"
)

// ApplyLibraryUpdate replaces the project's vendored library slug with the
// current global revision (see libraries.ApplyUpdate). An open session
// of the copy takes the new document and starts a fresh history, since its
// undo steps describe the replaced one; unsaved edits to it count as local
// modifications. Open designs that depend on the library are reloaded.
func (h *Host) ApplyLibraryUpdate(p projects.Project, store libraries.Store, slug string, overwriteLocal bool) (libraries.UpdateResult, error) {
	vendored, err := libraries.DiscoverVendored(p)
	if err != nil {
		return libraries.UpdateResult{}, err
	}
	var path string
	for _, lib := range vendored {
		if lib.Slug == slug {
			path = lib.Path
		}
	}
	if path == "" {
		return libraries.UpdateResult{}, fmt.Errorf("no vendored library %q in this project", slug)
	}
	s := h.Session(path)
	if s != nil && s.WS.Dirty && !overwriteLocal {
		return libraries.UpdateResult{}, &libraries.LocallyModifiedError{Library: slug}
	}
	result, err := libraries.ApplyUpdate(p, store, slug, overwriteLocal)
	if err != nil {
		return result, err
	}
	if s != nil {
		next, err := designfile.Load(path)
		if err != nil {
			return result, err
		}
		next.KeepViewThemes(s.Doc)
		s.WS.ReplaceDocument(next)
		s.Status = fmt.Sprintf("Updated to revision %d; undo history cleared", result.ToRevision)
		s.InvalidateLayout()
		s.Redraw()
	}
	h.RefreshSystemConsumers(path, s)
	return result, nil
}
