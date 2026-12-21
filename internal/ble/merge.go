package ble

// merge.go: taking the contents of one design into another.

import (
	"fmt"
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
		imports[alias] = CanonicalDocumentPath(src.ImportPath(alias))
	}
	nodes := make([]*Node, len(src.Children))
	for i, n := range src.Children {
		nodes[i] = n.Clone()
	}
	notes, err = d.MergeClipDefs(nil, src.Variables, nodes, imports, src.Themes, src.dir)
	if err != nil {
		return nil, nil, err
	}
	for _, n := range nodes {
		d.AddChild(nil, n)
	}

	from := src.Blueline
	if from == nil {
		return renamed, notes, d.Validate()
	}
	if d.Blueline == nil {
		d.Blueline = &BluelineMetadata{SchemaVersion: 1}
	}
	to := d.Blueline
	for _, font := range from.Fonts {
		if !slices.Contains(to.Fonts, font) {
			to.Fonts = append(to.Fonts, font)
		}
	}
	used := map[string]bool{}
	for _, c := range to.Comments {
		used[c.ID] = true
	}
	for _, c := range from.Comments {
		for i := len(to.Comments) + 1; used[c.ID]; i++ {
			c.ID = fmt.Sprintf("c%d", i)
		}
		used[c.ID] = true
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
	for id, entries := range from.LayerMetadata {
		to.LayerMetadata[id] = entries
	}
	if len(from.KeptValues) > 0 && to.KeptValues == nil {
		to.KeptValues = map[string]map[string]any{}
	}
	for id, values := range from.KeptValues {
		to.KeptValues[id] = values
	}
	return renamed, notes, d.Validate()
}

// renameTaken renames the layers of d whose ids other uses, along with
// everything in d that names them, and returns the old and new ids.
func (d *Document) renameTaken(other *Document) map[string]string {
	used := map[string]bool{}
	other.EachNode(func(n *Node) bool { used[n.ID] = true; return true })
	own := map[string]bool{}
	d.EachNode(func(n *Node) bool { own[n.ID] = true; return true })
	renamed := map[string]string{}
	d.EachNode(func(n *Node) bool {
		if !used[n.ID] {
			return true
		}
		id := n.ID
		for i := 2; used[id] || own[id]; i++ {
			id = fmt.Sprintf("%s-%d", n.ID, i)
		}
		renamed[n.ID], own[id] = id, true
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
