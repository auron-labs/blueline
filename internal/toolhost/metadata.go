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
		Metadata map[string]*string `json:"metadata"`
	}](c, fixedError(required))
	if err != nil || p.FilePath == "" || len(p.Metadata) == 0 {
		return nil, errors.New(required)
	}
	changes := make(map[string]*string, len(p.Metadata))
	for key, value := range p.Metadata {
		trimmed := strings.TrimSpace(key)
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
			for key, value := range changes {
				if value == nil {
					d.RemoveMetadata(key)
				} else {
					d.SetMetadata(key, *value)
				}
			}
			return nil
		})
		if err != nil {
			return nil, fmt.Errorf("set_metadata: %w", err)
		}
		return map[string]any{"ok": true, "filePath": p.FilePath, "metadata": s.Doc.Metadata()}, nil
	}
	return c.edit(p.FilePath, s, apply)
}
