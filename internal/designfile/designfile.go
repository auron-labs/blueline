// Package designfile reads and writes design (.ble) and design system
// (.lib.ble) files. A document read from a file resolves the images, fonts and
// systems it names from the file's folder.
package designfile

import (
	"blueline/internal/atomicfile"
	"blueline/internal/ble"
	"bytes"
	"fmt"
	"os"
	"path/filepath"
)

// Load reads the document at path, resolving what it names from path's folder.
func Load(path string) (*ble.Document, error) {
	data, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		return nil, fmt.Errorf("read design: %w", err)
	}
	return Parse(data, path)
}

// Parse reads data as the document at path, which need not exist: only its
// folder is used, to resolve what the document names.
func Parse(data []byte, path string) (*ble.Document, error) {
	dir, err := filepath.Abs(filepath.Dir(path))
	if err != nil {
		return nil, fmt.Errorf("read design: %w", err)
	}
	doc, err := ble.Parse(bytes.NewReader(data), dir)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", filepath.Base(path), err)
	}
	return doc, nil
}

// Write saves d to path, replacing the file whole, and returns the bytes it
// wrote. A component library is sealed first, recording its revision when its
// content changed.
func Write(path string, d *ble.Document) ([]byte, error) {
	if _, err := d.SealComponentLibrary(); err != nil {
		return nil, err
	}
	data, err := d.Bytes()
	if err != nil {
		return nil, err
	}
	return data, atomicfile.WriteFile(path, data, 0o644)
}
