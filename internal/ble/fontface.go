package ble

import (
	"strconv"
	"strings"
)

// FontFace returns the node's evaluated font weight and italic flag.
func (d *Document) FontFace(n *Node, t Theme) (weight int, italic bool) {
	weight = 400
	if w, ok := d.EvalStr(n, "fontWeight", t); ok {
		switch strings.ToLower(w) {
		case "bold":
			weight = 700
		default:
			if f, err := strconv.Atoi(w); err == nil {
				weight = f
			}
		}
	}
	if s, ok := d.EvalStr(n, "fontStyle", t); ok {
		italic = s == "italic" || s == "oblique"
	}
	return weight, italic
}
