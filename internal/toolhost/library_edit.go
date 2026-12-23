package toolhost

// library_edit.go edits a vendored component library through the workspace
// operations, whether or not the editor has it open.

import (
	"blueline/internal/ble"
	"blueline/internal/designfile"
)

// EditLibrary applies fn to the vendored library document at path. An open
// session is edited, so the change is on its undo stack, and saved; otherwise
// the file is loaded, edited through a workspace and written atomically.
// Open designs that depend on the library are reloaded.
func (h *Host) EditLibrary(path string, fn func(*ble.Workspace) error) error {
	if s := h.Session(path); s != nil {
		if err := fn(s.WS); err != nil {
			return err
		}
		if s.Save != nil {
			if err := s.Save(); err != nil {
				return err
			}
		}
		s.InvalidateLayout()
		h.RefreshSystemConsumers(path, s)
		return nil
	}
	d, err := designfile.Load(path)
	if err != nil {
		return err
	}
	if err := fn(ble.NewWorkspace(d)); err != nil {
		return err
	}
	if _, err := designfile.Write(path, d); err != nil {
		return err
	}
	h.RefreshSystemConsumers(path, nil)
	return nil
}
