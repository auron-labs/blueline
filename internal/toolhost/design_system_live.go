package toolhost

// design_system_live.go makes an open design system's or art file's unsaved edits
// visible to the designs that import it: the host publishes the open library's current
// contents to ble's library resolution, and reloads open consumers after every
// edit, undo or redo of that library.

import (
	"blueline/internal/ble"
	"blueline/internal/docpath"
	"blueline/internal/session"
	"sync"
)

// openLibraries holds the serialized contents of each open library by
// canonical path. It is read from any goroutine that parses a design. A
// library with no unsaved edits is read from disk, which then holds the same
// contents and also reflects writes made around the session.
type openLibraries struct {
	mu   sync.RWMutex
	data map[string]openLibrary
}

type openLibrary struct {
	// contents gives the serialized library, on any goroutine. The text is
	// put together when a design first reads it: an edit of a large drawing
	// publishes it on every step of a drag, and few are read.
	contents func() []byte
	session  *session.Session
}

func (o *openLibraries) contents(canonicalPath string) ([]byte, bool) {
	o.mu.RLock()
	defer o.mu.RUnlock()
	open, ok := o.data[canonicalPath]
	if !ok || !open.session.WS.Dirty {
		return nil, false
	}
	return open.contents(), true
}

func (o *openLibraries) set(path string, contents func() []byte, s *session.Session) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.data == nil {
		o.data = map[string]openLibrary{}
	}
	o.data[docpath.Canonical(path)] = openLibrary{contents, s}
}

func (o *openLibraries) forget(path string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	delete(o.data, docpath.Canonical(path))
}

// isImportable reports whether designs import the document at path: a design
// system or an art file.
func isImportable(path string) bool { return docpath.IsLibrary(path) || docpath.IsArt(path) }

// trackLibrary follows an open .lib.ble or .art.ble session registered at newPath: it
// publishes the contents now and after each change, and refreshes the open
// designs that import it. It moves the entry on Save As.
func (h *Host) trackLibrary(oldPath, newPath string, s *session.Session) {
	if oldPath != "" && oldPath != newPath {
		h.openLibs.forget(oldPath)
	}
	if !isImportable(newPath) {
		return
	}
	ble.SetOpenLibrarySource(h.openLibs.contents)
	h.publishLibrary(newPath, s)
	if h.hooked[s] {
		return
	}
	if h.hooked == nil {
		h.hooked = map[*session.Session]bool{}
	}
	h.hooked[s] = true
	previous := s.WS.OnChange
	s.WS.OnChange = func() {
		if previous != nil {
			previous()
		}
		if path := h.pathOf(s); path != "" {
			h.publishLibrary(path, s)
			h.RefreshSystemConsumers(path, s)
		}
	}
}

func (h *Host) publishLibrary(path string, s *session.Session) {
	h.openLibs.set(path, s.WS.CommitLater(), s)
}

// pathOf is the path s is open under, or "" when the host does not hold it.
func (h *Host) pathOf(s *session.Session) string {
	for path, open := range h.sessions {
		if open == s {
			return path
		}
	}
	return ""
}

// LibraryReplaced tells the host that the open library at path now holds
// different contents without an edit, as when the file changed on disk and was
// reloaded. It does nothing for other designs.
func (h *Host) LibraryReplaced(path string, s *session.Session) {
	if !isImportable(path) || !h.hooked[s] {
		return
	}
	h.publishLibrary(path, s)
	h.RefreshSystemConsumers(path, s)
}
