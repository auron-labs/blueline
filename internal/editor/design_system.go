package editor

import (
	"fmt"
	"os"
	"sort"
)

// Dependency refresh runs on the UI owner, like native document callbacks.
func (h *toolHost) refreshSystemConsumers(path string, source *session) {
	for _, consumer := range h.sessions {
		if consumer != source && consumer.doc.DependsOnSystem(path) {
			consumer.reloadLibraries()
		}
	}
}

func (s *session) reloadLibraries() error {
	if err := s.doc.ReloadLibraries(); err != nil {
		s.libraryError = fmt.Sprintf("Reload failed: %s. Showing the last loaded version, if available.", err)
		s.status = s.libraryError
		if s.invalidateFn != nil {
			s.invalidateFn()
		}
		return err
	}
	s.libraryError = ""
	s.status = "Libraries reloaded"
	s.images = NewImageCache()
	s.refresh()
	if s.invalidateFn != nil {
		s.invalidateFn()
	}
	return nil
}

// State changes also include edits; compare persisted bytes to detect completed saves.
func (s *session) refreshSavedSystem(path string, conflict, deleted bool) {
	if (s.doc.DesignSystem() == nil && s.systemSavedPath == "") || path == "" || conflict || deleted {
		return
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return
	}
	path = canonicalDocumentPath(path)
	if s.systemSavedPath == path && string(s.systemSavedBytes) == string(raw) {
		return
	}
	s.systemSavedPath, s.systemSavedBytes = path, raw
	appTools.refreshSystemConsumers(path, s)
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
