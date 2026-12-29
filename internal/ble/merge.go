package ble

// merge.go: taking the contents of one design into another.

import (
	"blueline/internal/docpath"
	"fmt"
	"maps"
	"slices"
	"strings"
)

// MergeDesign adds src's layers, sections, variables, themes, imports,
// comments and metadata to d. Both documents must be in the same folder, and
// src must not be used afterwards. Where d already defines something, it keeps
// its meaning: src's variable, layer or comment is renamed instead. renamed maps
// each layer id of src that was taken to its new one, and notes says what else
// did not carry over as it was.
func (d *Document) MergeDesign(src *Document) (renamed map[string]string, notes []string, err error) {
	renamed = src.renameTaken(d)

	imports := map[string]string{}
	for alias := range src.Imports {
		imports[alias] = docpath.Canonical(src.ImportPath(alias))
	}
	nodes := make([]*Node, len(src.Children))
	for i, n := range src.Children {
		nodes[i] = n.Clone()
	}
	// Breakpoint overrides take the same renamed variables as the layers.
	overrides, store := src.overrideNodes()
	notes, err = d.MergeClipDefs(nil, src.Variables, append(slices.Clone(nodes), overrides...), imports, src.Themes, src.dir)
	if err != nil {
		return nil, nil, err
	}
	store()
	for _, n := range nodes {
		d.AddChild(nil, n)
	}

	from := src.Blueline
	if from == nil {
		return renamed, notes, d.Validate()
	}
	to := d.EnsureBlueline()
	for _, font := range from.Fonts {
		if !slices.Contains(to.Fonts, font) {
			to.Fonts = append(to.Fonts, font)
		}
	}
	names := newUniqueNames(usedCommentIDs(to.Comments))
	for _, c := range from.Comments {
		if names.used[c.ID] {
			c.ID = names.take("c", len(to.Comments)+1, commentID)
		}
		names.used[c.ID] = true
		to.Comments = append(to.Comments, c)
	}
	for _, key := range sortedKeys(from.Metadata) {
		switch value, ok := to.Metadata[key]; {
		case !ok:
			d.SetMetadata(key, from.Metadata[key])
		case value != from.Metadata[key]:
			notes = append(notes, fmt.Sprintf("metadata %q left out: %q is already set", key, value))
		}
	}
	if len(from.LayerMetadata) > 0 && to.LayerMetadata == nil {
		to.LayerMetadata = map[string]map[string]MetadataEntry{}
	}
	maps.Copy(to.LayerMetadata, from.LayerMetadata)
	if len(from.KeptValues) > 0 && to.KeptValues == nil {
		to.KeptValues = map[string]map[string]any{}
	}
	maps.Copy(to.KeptValues, from.KeptValues)
	for _, screenID := range sortedKeys(from.Responsive) {
		d.setScreen(screenID, from.Responsive[screenID])
	}
	return renamed, notes, d.Validate()
}

// renameTaken renames the layers of d whose ids other uses, along with
// everything in d that names them, and returns the old and new ids.
func (d *Document) renameTaken(other *Document) map[string]string {
	used := other.usedIDs()
	taken := d.usedIDs()
	maps.Copy(taken, used)
	names := newUniqueNames(taken)
	renamed := map[string]string{}
	d.EachNode(func(n *Node) bool {
		if used[n.ID] {
			renamed[n.ID] = names.take(n.ID, 2, func(i int) string { return nodeID(n.ID, i) })
		}
		return true
	})
	if len(renamed) == 0 {
		return renamed
	}
	name := func(id string) string {
		if to, ok := renamed[id]; ok {
			return to
		}
		return id
	}
	// path renames an id path that starts inside from, or at the top level when
	// from is nil, stepping into the local component each instance shows.
	path := func(from *Node, p string) string {
		segments := strings.Split(p, "/")
		for i, segment := range segments {
			var next *Node
			if from == nil && i == 0 {
				next = d.FindLocal(segment)
			} else {
				for from != nil && from.Type == "ref" {
					from = d.FindLocal(from.RefID())
				}
				if from != nil {
					next = from.Find(segment)
				}
			}
			if next == nil {
				break
			}
			segments[i], from = name(segment), next
		}
		return strings.Join(segments, "/")
	}
	var value func(key string, v any) any
	value = func(key string, v any) any {
		switch v := v.(type) {
		case map[string]any:
			out := make(map[string]any, len(v))
			target, _ := v["ref"].(string)
			for k, item := range v {
				overrides, ok := item.(map[string]any)
				if k != "descendants" || !ok || d.FindLocal(target) == nil {
					out[k] = value(k, item)
					continue
				}
				moved := make(map[string]any, len(overrides))
				for old, override := range overrides {
					to := path(d.FindLocal(target), old)
					spec := value("", override)
					// A replacement carries the id of the layer it stands in for.
					if m, ok := spec.(map[string]any); ok && m["id"] == old[strings.LastIndexByte(old, '/')+1:] {
						m["id"] = to[strings.LastIndexByte(to, '/')+1:]
					}
					moved[to] = spec
				}
				out[k] = moved
			}
			if link, ok := out["link"].(map[string]any); ok && key == "blueline" {
				if to, ok := link["to"].(string); ok {
					link["to"] = name(to)
				}
			}
			return out
		case []any:
			out := make([]any, len(v))
			for i, item := range v {
				out[i] = value(key, item)
			}
			return out
		case string:
			if key == "ref" || key == "slot" {
				return name(v)
			}
		}
		return v
	}

	// Every name is resolved before any id changes.
	var nodes []*Node
	var props []map[string]any
	d.EachNode(func(n *Node) bool {
		if n.props != nil {
			nodes = append(nodes, n)
			props = append(props, value("", n.props).(map[string]any))
		}
		return true
	})
	var members [][]string
	sections := d.Sections()
	for _, s := range sections {
		ids := s.SectionMembers()
		for i, id := range ids {
			ids[i] = name(id)
		}
		members = append(members, ids)
	}
	if b := d.Blueline; b != nil {
		for i := range b.Comments {
			if b.Comments[i].NodeID != "" {
				b.Comments[i].NodeID = path(nil, b.Comments[i].NodeID)
			}
		}
		layerMetadata := map[string]map[string]MetadataEntry{}
		for id, entries := range b.LayerMetadata {
			layerMetadata[path(nil, id)] = entries
		}
		keptValues := map[string]map[string]any{}
		for id, values := range b.KeptValues {
			keptValues[path(nil, id)] = values
		}
		b.LayerMetadata, b.KeptValues = layerMetadata, keptValues
		d.renameResponsive(name)
	}

	for i, n := range nodes {
		n.SetProps(props[i])
	}
	for i, s := range sections {
		s.setSectionMembers(members[i])
	}
	d.EachNode(func(n *Node) bool {
		n.ID = name(n.ID)
		return true
	})
	d.touch()
	return renamed
}
