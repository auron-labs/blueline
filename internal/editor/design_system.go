package editor

import (
	"maquette/internal/mqt"
	"os"
	"sort"
)

// State changes also include edits; compare persisted bytes to detect completed saves.
func (s *canvas) refreshSavedSystem(path string, conflict, deleted bool) {
	if (s.Doc.DesignSystem() == nil && s.systemSavedPath == "") || path == "" || conflict || deleted {
		return
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return
	}
	path = mqt.CanonicalDocumentPath(path)
	if s.systemSavedPath == path && string(s.systemSavedBytes) == string(raw) {
		return
	}
	s.systemSavedPath, s.systemSavedBytes = path, raw
	appTools.RefreshSystemConsumers(path, s.Session)
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
