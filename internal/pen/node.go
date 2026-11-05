package pen

import (
	"encoding/json"
)

// ParseNode decodes one serialized node (inverse of Node.MarshalJSON).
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
