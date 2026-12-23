package ble

import (
	"errors"
	"fmt"
	"maps"
	"strings"
)

// MetadataEntry is one entry of a layer's metadata: its text and who set it
// last.
type MetadataEntry struct {
	Value string `json:"value"`
	By    string `json:"by"`
}

// BluelineSchemaVersion is the version of the blueline section this package
// reads and writes.
const BluelineSchemaVersion = 1

// EnsureBlueline returns the document's blueline section, adding an empty one
// when it has none.
func (d *Document) EnsureBlueline() *BluelineMetadata {
	if d.Blueline == nil {
		d.Blueline = &BluelineMetadata{SchemaVersion: BluelineSchemaVersion}
	}
	return d.Blueline
}

// NormalizeMetadataKey is the form a layer's metadata key is kept in: keys
// are lowercase, so each is unique per layer however it is typed.
func NormalizeMetadataKey(key string) string { return strings.ToLower(strings.TrimSpace(key)) }

// LayerMetadata returns the metadata of the layer with the given id, keyed by
// name. The map is the document's own: read it, and change it through
// SetLayerMetadata and RemoveLayerMetadata.
func (d *Document) LayerMetadata(id string) map[string]MetadataEntry {
	if d.Blueline == nil {
		return nil
	}
	return d.Blueline.LayerMetadata[id]
}

// AllLayerMetadata returns every layer's metadata, by layer id. The map is the
// document's own, as with LayerMetadata.
func (d *Document) AllLayerMetadata() map[string]map[string]MetadataEntry {
	if d.Blueline == nil {
		return nil
	}
	return d.Blueline.LayerMetadata
}

// SetLayerMetadata stores value under key on the layer, replacing any entry
// there, and records by as who set it. It is meant to run inside an edit.
func (d *Document) SetLayerMetadata(id, key, value, by string) {
	d.editLayerMetadata(id, func(m map[string]MetadataEntry) { m[NormalizeMetadataKey(key)] = MetadataEntry{Value: value, By: by} })
}

// RemoveLayerMetadata deletes the layer's entry key. It is meant to run inside
// an edit.
func (d *Document) RemoveLayerMetadata(id, key string) {
	d.editLayerMetadata(id, func(m map[string]MetadataEntry) { delete(m, NormalizeMetadataKey(key)) })
}

// dropLayerMetadata forgets the metadata and kept values of a removed layer
// and the layers inside it.
func (d *Document) dropLayerMetadata(n *Node) {
	if d.Blueline != nil && d.Blueline.LayerMetadata[n.ID] != nil {
		all := maps.Clone(d.Blueline.LayerMetadata)
		delete(all, n.ID)
		d.Blueline.LayerMetadata = all
	}
	if d.Blueline != nil && d.Blueline.KeptValues[n.ID] != nil {
		all := maps.Clone(d.Blueline.KeptValues)
		delete(all, n.ID)
		d.Blueline.KeptValues = all
	}
	for _, child := range n.children {
		d.dropLayerMetadata(child)
	}
}

func (d *Document) editLayerMetadata(id string, change func(map[string]MetadataEntry)) {
	d.EnsureBlueline()
	all := maps.Clone(d.Blueline.LayerMetadata)
	if all == nil {
		all = map[string]map[string]MetadataEntry{}
	}
	next := maps.Clone(all[id])
	if next == nil {
		next = map[string]MetadataEntry{}
	}
	change(next)
	if len(next) == 0 {
		delete(all, id)
	} else {
		all[id] = next
	}
	if len(all) == 0 {
		all = nil
	}
	d.Blueline.LayerMetadata = all
}

func validateLayerMetadata(all map[string]map[string]MetadataEntry) error {
	for id, entries := range all {
		for key, entry := range entries {
			if key == "" || key != NormalizeMetadataKey(key) {
				return fmt.Errorf("layer %q: metadata key %q must be lowercase and not empty", id, key)
			}
			if !knownAuthor(entry.By) {
				return fmt.Errorf("layer %q: metadata %q has an unknown author %q", id, key, entry.By)
			}
		}
	}
	return nil
}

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
	d.EnsureBlueline()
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

// SetLayerMetadata is Document.SetLayerMetadata as one undo step. Typing into
// one entry merges into a single step.
func (w *Workspace) SetLayerMetadata(id, key, value, by string) error {
	if NormalizeMetadataKey(key) == "" {
		return errors.New("metadata key must not be empty")
	}
	defer w.Coalesce("")
	w.Coalesce("layer-metadata:" + id + ":" + NormalizeMetadataKey(key))
	return w.Edit("Edit metadata", func(d *Document) error {
		if d.FindLocal(id) == nil {
			return fmt.Errorf("no layer %q", id)
		}
		d.SetLayerMetadata(id, key, value, by)
		return nil
	})
}

// RemoveLayerMetadata is Document.RemoveLayerMetadata as one undo step.
func (w *Workspace) RemoveLayerMetadata(id, key string) error {
	return w.Edit("Remove metadata", func(d *Document) error {
		d.RemoveLayerMetadata(id, key)
		return nil
	})
}
