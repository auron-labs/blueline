package ble

import (
	"encoding/json"
)

func ParseNode(raw json.RawMessage) (*Node, error) {
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, err
	}
	cj := &nodeJSON{}
	if err := cj.UnmarshalJSON(raw); err != nil {
		return nil, err
	}
	return nodeFromJSON(cj)
}
