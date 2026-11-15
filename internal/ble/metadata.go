package ble

import (
	"errors"
	"maps"
	"strings"
)

// Metadata returns the design's metadata, keyed by name. The map is the
// document's own: read it, and change it through SetMetadata and
// RemoveMetadata.
func (d *Document) Metadata() map[string]string {
	if d.Blueline == nil {
		return nil
	}
	return d.Blueline.Metadata
}

// SetMetadata stores value under key, replacing any value there. It is meant
// to run inside an edit.
func (d *Document) SetMetadata(key, value string) {
	d.editMetadata(func(m map[string]string) { m[key] = value })
}

// RemoveMetadata deletes the entry key. It is meant to run inside an edit.
func (d *Document) RemoveMetadata(key string) {
	d.editMetadata(func(m map[string]string) { delete(m, key) })
}

func (d *Document) editMetadata(change func(map[string]string)) {
	if d.Blueline == nil {
		d.Blueline = &BluelineMetadata{SchemaVersion: 1}
	}
	next := maps.Clone(d.Blueline.Metadata)
	if next == nil {
		next = map[string]string{}
	}
	change(next)
	if len(next) == 0 {
		next = nil
	}
	d.Blueline.Metadata = next
}

// SetMetadata is Document.SetMetadata as one undo step. Typing into one entry
// merges into a single step.
func (w *Workspace) SetMetadata(key, value string) error {
	key = strings.TrimSpace(key)
	if key == "" {
		return errors.New("metadata key must not be empty")
	}
	defer w.Coalesce("")
	w.Coalesce("metadata:" + key)
	return w.Edit("Edit metadata", func(d *Document) error {
		d.SetMetadata(key, value)
		return nil
	})
}

// RemoveMetadata is Document.RemoveMetadata as one undo step.
func (w *Workspace) RemoveMetadata(key string) error {
	return w.Edit("Remove metadata", func(d *Document) error {
		d.RemoveMetadata(key)
		return nil
	})
}
