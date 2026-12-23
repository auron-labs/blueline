package ble

import (
	"encoding/json"
)

// ParseNode decodes one node from its JSON form.
func ParseNode(raw json.RawMessage) (*Node, error) {
	cj := &nodeJSON{}
	if err := cj.UnmarshalJSON(raw); err != nil {
		return nil, err
	}
	return nodeFromJSON(cj)
}
