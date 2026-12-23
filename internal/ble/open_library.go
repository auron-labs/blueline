package ble

import (
	"blueline/internal/docpath"
	"sync"
)

// OpenLibrarySource returns the current contents of the library at a
// canonical path when a host holds it open, so unsaved edits are visible to
// the designs that import it. ok is false when the file should be read from
// disk. It may be called from any goroutine.
type OpenLibrarySource func(canonicalPath string) (contents []byte, ok bool)

var (
	openLibraryMu     sync.RWMutex
	openLibrarySource OpenLibrarySource
)

// SetOpenLibrarySource installs the lookup that library resolution consults
// before reading an import from disk. nil restores disk-only resolution.
func SetOpenLibrarySource(source OpenLibrarySource) {
	openLibraryMu.Lock()
	openLibrarySource = source
	openLibraryMu.Unlock()
}

func openLibraryContents(path string) ([]byte, bool) {
	openLibraryMu.RLock()
	source := openLibrarySource
	openLibraryMu.RUnlock()
	if source == nil {
		return nil, false
	}
	return source(docpath.Canonical(path))
}
