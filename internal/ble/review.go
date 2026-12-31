package ble

// review.go: comparing two states of a design layer by layer at the top level,
// and putting one of those layers back.

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
)

// LayerStatus is what happened to a top-level layer between two states.
type LayerStatus string

// The statuses of a changed layer.
const (
	LayerAdded   LayerStatus = "added"
	LayerChanged LayerStatus = "changed"
	LayerRemoved LayerStatus = "removed"
)

// LayerChange is a top-level layer that differs between two states of a design.
type LayerChange struct {
	ID, Name string
	Status   LayerStatus
}

// ChangedLayers lists the top-level layers that differ between before and
// after, in the order of after and then the removed ones. Sections are left
// out, as they only follow the layers they hold.
func ChangedLayers(before, after *Document) ([]LayerChange, error) {
	var changes []LayerChange
	for _, n := range after.Children {
		if n.Type == SectionType {
			continue
		}
		change := LayerChange{ID: n.ID, Name: cmp.Or(n.Name(), n.ID), Status: LayerAdded}
		if before.topLayer(n.ID) != nil {
			same, err := SameLayer(before, after, n.ID)
			if err != nil {
				return nil, err
			}
			if same {
				continue
			}
			change.Status = LayerChanged
		}
		changes = append(changes, change)
	}
	for _, n := range before.Children {
		if n.Type != SectionType && after.topLayer(n.ID) == nil {
			changes = append(changes, LayerChange{ID: n.ID, Name: cmp.Or(n.Name(), n.ID), Status: LayerRemoved})
		}
	}
	return changes, nil
}

// SameLayer reports whether the top-level layer with id, with its breakpoints,
// is the same in both designs. Two designs without it are the same.
func SameLayer(a, b *Document, id string) (bool, error) {
	x, y := a.topLayer(id), b.topLayer(id)
	if x == nil || y == nil {
		return x == y, nil
	}
	var text [2][]byte
	for i, side := range []any{[]any{x, a.Responsive(id)}, []any{y, b.Responsive(id)}} {
		data, err := json.Marshal(side)
		if err != nil {
			return false, fmt.Errorf("compare layer %s: %w", id, err)
		}
		text[i] = data
	}
	return bytes.Equal(text[0], text[1]), nil
}

func (d *Document) topLayer(id string) *Node {
	i := slices.IndexFunc(d.Children, func(n *Node) bool { return n.ID == id })
	if i < 0 {
		return nil
	}
	return d.Children[i]
}

// RevertLayer puts the top-level layer with id back as it is in before, with
// its breakpoints and metadata, as one undo step. A layer that before does not
// have is removed, and one that is gone returns to its place and section.
func (w *Workspace) RevertLayer(before *Document, id string) error {
	w.Coalesce("")
	return w.Edit("Revert screen", func(d *Document) error {
		was, now := before.topLayer(id), d.topLayer(id)
		at := slices.Index(before.Children, was)
		if now != nil {
			at = now.Index()
			now.Remove()
			d.dropLayerMetadata(now)
		}
		if was == nil {
			return nil
		}
		restored := was.Clone()
		d.Insert(nil, at, restored)
		d.restoreLayerMetadata(before, restored)
		if screen := before.Responsive(id); screen != nil || d.Responsive(id) != nil {
			d.SetResponsive(id, screen)
		}
		if now != nil {
			return nil
		}
		for _, section := range before.Sections() {
			if slices.Contains(section.SectionMembers(), id) {
				if current := d.Section(section.ID); current != nil {
					d.SetLayerSection(id, current)
				}
			}
		}
		return nil
	})
}

// restoreLayerMetadata gives n and the layers inside it the metadata and kept
// values they have in from.
func (d *Document) restoreLayerMetadata(from *Document, n *Node) {
	if from.Blueline == nil {
		return
	}
	n.Each(func(c *Node) bool {
		if entries := from.Blueline.LayerMetadata[c.ID]; entries != nil {
			d.editLayerMetadata(c.ID, func(m map[string]MetadataEntry) { maps.Copy(m, entries) })
		}
		if kept := from.Blueline.KeptValues[c.ID]; kept != nil {
			d.EnsureBlueline()
			all := maps.Clone(d.Blueline.KeptValues)
			if all == nil {
				all = map[string]map[string]any{}
			}
			all[c.ID] = maps.Clone(kept)
			d.Blueline.KeptValues = all
		}
		return true
	})
}
