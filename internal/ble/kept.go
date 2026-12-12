package ble

// kept.go: the literals a person chose to keep although a token holds the same
// value, which the design check then leaves alone.

import (
	"bytes"
	"fmt"
	"maps"
)

// keptValue reports whether value, at property of the layer id, is to stay a
// literal. Another value there is checked again.
func (d *Document) keptValue(id, property string, value any) bool {
	if d.Blueline == nil {
		return false
	}
	kept, ok := d.Blueline.KeptValues[id][property]
	return ok && bytes.Equal(canonicalJSON(kept), canonicalJSON(value))
}

// KeepValues keeps the literals the findings report as they are, as one undo
// step.
func (w *Workspace) KeepValues(findings ...BindingFinding) error {
	return w.Edit("Keep as is", func(d *Document) error {
		if d.Blueline == nil {
			d.Blueline = &BluelineMetadata{SchemaVersion: 1}
		}
		all := maps.Clone(d.Blueline.KeptValues)
		if all == nil {
			all = map[string]map[string]any{}
		}
		for _, f := range findings {
			if f.Kind != FindingLiteral {
				return fmt.Errorf("only a literal value can be kept, not a %s finding", f.Kind)
			}
			layer := maps.Clone(all[f.NodeID])
			if layer == nil {
				layer = map[string]any{}
			}
			layer[f.Property] = f.Value
			all[f.NodeID] = layer
		}
		d.Blueline.KeptValues = all
		return nil
	})
}
