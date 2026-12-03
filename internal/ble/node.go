package ble

import (
	"encoding/json"
	"fmt"
)

// ParseNode decodes one node from its JSON form.
func ParseNode(raw json.RawMessage) (*Node, error) {
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, fmt.Errorf("parse node: %w", err)
	}
	cj := &nodeJSON{}
	if err := cj.UnmarshalJSON(raw); err != nil {
		return nil, err
	}
	return nodeFromJSON(cj)
}
