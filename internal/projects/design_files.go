package projects

// design_files.go: renaming and deleting single design files. The editor and
// the agent tools share these; each moves or closes its open designs itself.

import (
	"blueline/internal/docpath"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// DesignRenameTarget is the path the design at from has once renamed to name,
// given with or without the extension. It is from when the name does not
// change. A file cannot change kind: a design cannot take a design system's or
// an art file's name, and an art file stays one. No other file may be at the
// path.
func DesignRenameTarget(from, name string) (string, error) {
	file := strings.TrimSpace(name)
	switch {
	case docpath.IsArt(from):
		file = docpath.Title(file) + docpath.ArtExt
	case !docpath.IsDocument(file):
		file += docpath.DocumentExt
	}
	stem := file[:len(file)-len(docpath.DocumentExt)]
	if docpath.IsArt(from) {
		stem = docpath.Title(file)
	}
	if !docpath.IsName(stem) || docpath.IsLibrary(file) && !docpath.IsLibrary(from) || docpath.IsArt(file) && !docpath.IsArt(from) {
		return "", fmt.Errorf("%q is not a valid design name", name)
	}
	target := filepath.Join(filepath.Dir(from), file)
	if target == filepath.Clean(from) {
		return from, nil
	}
	if taken, err := os.Lstat(target); err == nil {
		// On a filesystem that ignores case, a change of case finds itself.
		if current, err := os.Lstat(from); err != nil || !os.SameFile(current, taken) {
			return "", fmt.Errorf("%s already exists", file)
		}
	}
	return target, nil
}

// OpenDesigns is what deleting designs needs from whoever may have them open.
type OpenDesigns struct {
	// Current is the design at path with its unsaved edits, or nil when it is
	// not open.
	Current func(path string) ([]byte, error)
	// Keep stores a final version of the design at path.
	Keep func(path string, data []byte)
	// Close closes the design at path, dropping its unsaved edits.
	Close func(path string)
}

// Retire readies design files for removal: each keeps a final version, unsaved
// edits included, and then they are closed. None is closed unless all could be
// read.
func (o OpenDesigns) Retire(files ...string) error {
	for _, file := range files {
		data, err := o.Current(file)
		if err == nil && data == nil {
			data, err = os.ReadFile(file) //nolint:gosec // G304: a design of the project
		}
		if err != nil {
			return fmt.Errorf("keep a final version of %s: %w", filepath.Base(file), err)
		}
		o.Keep(file, data)
	}
	for _, file := range files {
		o.Close(file)
	}
	return nil
}

// Delete removes the design file at path once it is retired. The caller has
// the person's confirmation.
func (o OpenDesigns) Delete(path string) error {
	if err := o.Retire(path); err != nil {
		return err
	}
	if err := os.Remove(path); err != nil {
		return fmt.Errorf("delete file: %w", err)
	}
	return nil
}
