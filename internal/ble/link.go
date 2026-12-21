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
	data, _ := n.Value("blueline").(map[string]any)
	raw, ok := data["link"]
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
	stored, _ := n.Value("blueline").(map[string]any)
	data := map[string]any{}
	maps.Copy(data, stored)
	switch {
	case link.Back:
		data["link"] = map[string]any{"back": true}
	case link.To != "":
		data["link"] = map[string]any{"to": link.To}
	default:
		delete(data, "link")
	}
	return data
}
