package ble

// component_replace.go turns layers that repeat within a design into one
// component and instances of it.

import (
	"errors"
	"slices"
	"strings"
)

// RepeatedLayers are the repeated subtrees of the design that MakeComponent can
// replace without losing anything of a copy, the most repeated first. A group
// that includes a screen is left out, as an instance is not a screen.
func (d *Document) RepeatedLayers() []ComponentCandidate {
	candidates := DetectComponentCandidates([]SubtreeIndexInput{{Index: NewSubtreeIndex(d)}})
	return slices.DeleteFunc(candidates, func(c ComponentCandidate) bool {
		ids := make([]string, len(c.Occurrences))
		for i, o := range c.Occurrences {
			ids[i] = o.NodeID
		}
		_, _, err := d.componentInstances(ids)
		return err != nil
	})
}

// MakeComponent makes the first of the layers a component and replaces each of
// the others with an instance of it that keeps what differs as overrides, as
// one undo step. It changes nothing when one of them cannot be replaced so.
func (w *Workspace) MakeComponent(nodeIDs []string) error {
	return w.Edit("Create component", func(d *Document) error {
		origin, instances, err := d.componentInstances(nodeIDs)
		if err != nil {
			return err
		}
		origin.Set("reusable", true)
		for i, instance := range instances {
			replaced := d.FindLocal(nodeIDs[i+1])
			parent, index := replaced.Parent(), replaced.Index()
			replaced.Remove()
			for _, child := range replaced.children {
				d.dropLayerMetadata(child)
			}
			d.Insert(parent, index, instance)
		}
		return nil
	})
}

var errNoInstance = errors.New("these layers cannot become instances of one component without losing something")

// componentInstances is the layer to make a component from and the instances
// that would replace the others, without changing the document.
func (d *Document) componentInstances(nodeIDs []string) (*Node, []*Node, error) {
	if len(nodeIDs) < 2 {
		return nil, nil, errNoInstance
	}
	nodes := make([]*Node, len(nodeIDs))
	for i, id := range nodeIDs {
		n := d.FindLocal(id)
		if n == nil || n.Parent() == nil {
			return nil, nil, errNoInstance
		}
		nodes[i] = n
	}
	instances := make([]*Node, 0, len(nodes)-1)
	for _, n := range nodes[1:] {
		instance, ok := d.instanceFor(nodes[0], n)
		if !ok {
			return nil, nil, errNoInstance
		}
		instances = append(instances, instance)
	}
	return nodes[0], instances, nil
}

// instanceFor is an instance of origin that stands in for copy. It reports
// false when something of copy has no place in an instance: a property origin
// sets and copy does not, which an override cannot take away, or metadata,
// comments or a component on a layer inside copy.
func (d *Document) instanceFor(origin, copied *Node) (*Node, bool) {
	from, to := alignedNodes(origin), alignedNodes(copied)
	if len(from) != len(to) {
		return nil, false
	}
	props := map[string]any{"ref": origin.ID}
	for _, key := range unionPropertyKeys(origin, copied) {
		value, ok := copied.get(key)
		placed := key == "x" || key == "y"
		switch {
		case key == "reusable" || !placed && canonicalProperty(origin, key) == canonicalProperty(copied, key):
		case ok:
			props[key] = CloneValue(value)
		case placed:
			props[key] = 0.0
		default:
			return nil, false
		}
	}
	descendants := map[string]any{}
	override := func(path, key string, value any) {
		spec, _ := descendants[path].(map[string]any)
		if spec == nil {
			spec = map[string]any{}
			descendants[path] = spec
		}
		spec[key] = CloneValue(value)
	}
	for i := 1; i < len(to); i++ {
		source, layer, path := from[i].node, to[i].node, from[i].path
		if layer.Reusable() || d.LayerMetadata(layer.ID) != nil || d.commented(layer.ID) {
			return nil, false
		}
		for _, key := range unionPropertyKeys(source, layer) {
			if canonicalProperty(source, key) == canonicalProperty(layer, key) {
				continue
			}
			if key == "descendants" {
				if !nestedOverrides(source, layer, path, override) {
					return nil, false
				}
				continue
			}
			value, ok := layer.get(key)
			switch {
			case ok:
				override(path, key, value)
			case key != "name":
				return nil, false
			}
		}
	}
	if len(descendants) > 0 {
		props["descendants"] = descendants
	}
	return &Node{ID: copied.ID, Type: "ref", props: props}, true
}

// nestedOverrides writes what differs between the overrides of two instances of
// one component as overrides under path, and reports false when it cannot.
func nestedOverrides(source, layer *Node, path string, override func(path, key string, value any)) bool {
	was, is := source.descendantsMap(), layer.descendantsMap()
	for inner, spec := range was {
		now, _ := is[inner].(map[string]any)
		properties, _ := spec.(map[string]any)
		for key := range properties {
			if _, kept := now[key]; !kept {
				return false
			}
		}
	}
	for inner, spec := range is {
		properties, _ := spec.(map[string]any)
		before, _ := was[inner].(map[string]any)
		for key, value := range properties {
			if old, had := before[key]; had && string(canonicalJSON(old)) == string(canonicalJSON(value)) {
				continue
			}
			// A replacement of the layer or its children is not a property.
			if key == "type" || key == "children" || key == "id" {
				return false
			}
			override(strings.Join([]string{path, inner}, "/"), key, value)
		}
	}
	return true
}

func (d *Document) commented(nodeID string) bool {
	return slices.ContainsFunc(d.Comments(), func(c Comment) bool { return c.NodeID == nodeID })
}
