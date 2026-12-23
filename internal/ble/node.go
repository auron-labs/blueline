package ble

import (
	"encoding/json"
)

// ParseNode decodes one node and its subtree from its JSON form. The node is
// detached: add it to a document with Document.AddChild or Document.Insert.
func ParseNode(raw json.RawMessage) (*Node, error) {
	cj := &nodeJSON{}
	if err := cj.UnmarshalJSON(raw); err != nil {
		return nil, err
	}
	return nodeFromJSON(cj)
}
