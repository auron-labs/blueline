package ble

import (
	"math"
	"strconv"
	"strings"
)

// FontSize is the node's evaluated font size, DefaultFontSize when it sets
// none or one that is not positive.
func (d *Document) FontSize(n *Node, t Theme) float64 {
	if size, _ := d.EvalNum(n, "fontSize", t); size > 0 {
		return size
	}
	return DefaultFontSize
}

// FontFace returns the node's evaluated font weight and italic flag.
func (d *Document) FontFace(n *Node, t Theme) (weight int, italic bool) {
	weight = 400
	if s, ok := d.EvalStr(n, "fontWeight", t); ok {
		if w, ok := ParseFontWeight(s); ok {
			weight = int(math.Round(w))
		}
	}
	if s, ok := d.EvalStr(n, "fontStyle", t); ok {
		italic = s == "italic" || s == "oblique"
	}
	return weight, italic
}

// ParseFontWeight reads a CSS font weight: a number, "normal" or "bold".
func ParseFontWeight(s string) (float64, bool) {
	switch strings.ToLower(s) {
	case "normal":
		return 400, true
	case "bold":
		return 700, true
	}
	w, err := strconv.ParseFloat(s, 64)
	return w, err == nil
}
