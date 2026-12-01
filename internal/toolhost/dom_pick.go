package toolhost

import _ "embed"

//go:embed dom_pick.js
var domPickJS string

// DOMPickScript is the page script that highlights elements, swallows their
// mouse handlers, and records the picked element or an Escape cancellation.
func DOMPickScript() string { return domPickJS }
