package ble

import "maps"

// Link is where presenting goes when a layer is clicked, kept in
// blueline.link as {"to": "<id of a top-level frame>"} or {"back": true}. The
// zero Link goes nowhere.
type Link struct {
	To   string
	Back bool // the frame shown before this one
}

// Link returns the layer's link, or false when it has none. A link that is
// not written as either form is the zero Link.
func (n *Node) Link() (Link, bool) {
	raw, ok := n.bluelineData()["link"]
	if !ok {
		return Link{}, false
	}
	stored, _ := raw.(map[string]any)
	to, _ := stored["to"].(string)
	back, _ := stored["back"].(bool)
	return Link{To: to, Back: back && to == ""}, true
}

// WithLink returns the value of the layer's blueline property with link in it,
// or without one for the zero Link. It is never nil, as an instance needs an
// empty value to leave out its component's link.
func (n *Node) WithLink(link Link) map[string]any {
	switch {
	case link.Back:
		return n.WithBlueline("link", map[string]any{"back": true})
	case link.To != "":
		return n.WithBlueline("link", map[string]any{"to": link.To})
	}
	return n.WithBlueline("link", nil)
}

// bluelineData is the layer's blueline property, which holds what Blueline
// keeps about it. The map is the node's own: change it through WithBlueline.
func (n *Node) bluelineData() map[string]any {
	data, _ := n.Value("blueline").(map[string]any)
	return data
}

// WithBlueline returns a copy of the layer's blueline property with key set
// to value, or removed for nil. It is never nil.
func (n *Node) WithBlueline(key string, value any) map[string]any {
	data := maps.Clone(n.bluelineData())
	if data == nil {
		data = map[string]any{}
	}
	if value == nil {
		delete(data, key)
	} else {
		data[key] = value
	}
	return data
}
