package toolhost

import (
	"blueline/internal/ble"
	"errors"
	"fmt"
	"strings"
)

func (c *toolCall) setMetadata() (any, error) {
	const required = "set_metadata: filePath and metadata required"
	p, err := decode[struct {
		FilePath string             `json:"filePath"`
		NodeID   string             `json:"nodeId"`
		Metadata map[string]*string `json:"metadata"`
	}](c, fixedError(required))
	if err != nil || p.FilePath == "" || len(p.Metadata) == 0 {
		return nil, errors.New(required)
	}
	changes := make(map[string]*string, len(p.Metadata))
	for key, value := range p.Metadata {
		trimmed := strings.TrimSpace(key)
		if p.NodeID != "" {
			trimmed = ble.NormalizeMetadataKey(key)
		}
		if trimmed == "" {
			return nil, errors.New("set_metadata: keys must not be empty")
		}
		if _, dup := changes[trimmed]; dup {
			return nil, fmt.Errorf("set_metadata: key %q is given twice", trimmed)
		}
		changes[trimmed] = value
	}
	s, err := c.pickOrOpen(c.turn, p.FilePath)
	if err != nil {
		return nil, err
	}
	apply := func() (any, error) {
		err := s.WS.Edit("Edit metadata", func(d *ble.Document) error {
			if p.NodeID != "" && d.FindLocal(p.NodeID) == nil {
				return fmt.Errorf("no layer %q", p.NodeID)
			}
			for key, value := range changes {
				switch {
				case p.NodeID != "" && value == nil:
					d.RemoveLayerMetadata(p.NodeID, key)
				case p.NodeID != "":
					d.SetLayerMetadata(p.NodeID, key, *value, ble.MetadataByAgent)
				case value == nil:
					d.RemoveMetadata(key)
				default:
					d.SetMetadata(key, *value)
				}
			}
			return nil
		})
		if err != nil {
			return nil, fmt.Errorf("set_metadata: %w", err)
		}
		if p.NodeID != "" {
			return map[string]any{"ok": true, "filePath": p.FilePath, "nodeId": p.NodeID, "metadata": s.Doc.LayerMetadata(p.NodeID)}, nil
		}
		return map[string]any{"ok": true, "filePath": p.FilePath, "metadata": s.Doc.Metadata()}, nil
	}
	return c.edit(p.FilePath, s, apply)
}
