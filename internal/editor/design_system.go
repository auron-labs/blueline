package editor

import (
	"blueline/internal/docpath"
	"os"
)

// State changes also include edits; compare persisted bytes to detect completed saves.
func (s *canvas) refreshSavedSystem(path string, conflict, deleted bool) {
	if (s.Doc.DesignSystem() == nil && s.systemSavedPath == "") || path == "" || conflict || deleted {
		return
	}
	raw, err := os.ReadFile(path) //nolint:gosec // G304: reads the design-system file the caller named
	if err != nil {
		return
	}
	path = docpath.Canonical(path)
	if s.systemSavedPath == path && string(s.systemSavedBytes) == string(raw) {
		return
	}
	s.systemSavedPath, s.systemSavedBytes = path, raw
	// Open designs already show the in-memory system (see toolhost.Host.trackLibrary),
	// so a save of what they show changes nothing for them.
	if current, err := s.Doc.Bytes(); err == nil && string(current) == string(raw) {
		return
	}
	s.sh.tools.RefreshSystemConsumers(path, s.Session)
}
