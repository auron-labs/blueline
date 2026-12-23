package ble

// check_quality.go reports design problems that are not about bindings:
// generated ids on reusable components, and text that is hard to read against
// its background.

import (
	"blueline/internal/rgba"
	"fmt"
	"regexp"
	"strings"
)

// Contrast ratios (WCAG 2.x). Text at least 24px, or 18.66px and bold, is
// "large" and needs 3:1; smaller text needs 4.5:1.
const (
	minContrastLarge = 3.0
	minContrastSmall = 4.5
)

// canvasColor is what an unfilled top-level layer sits on in a screenshot or
// export: both flatten the design on white.
var canvasColor = rgba.Color{R: 255, G: 255, B: 255, A: 255}

// LayerQuality reports generated ids inside reusable components and
// low-contrast text inside the top-level layer root, judged in the document's
// current mode.
func (d *Document) LayerQuality(root *Node) []Finding {
	var findings []Finding
	d.checkQuality(root, &canvasColor, false, &findings)
	return findings
}

// checkQuality walks n; backdrop is the nearest filled ancestor's colour (the
// canvas for none), nil when unknown: inside a component with no filled
// ancestor, or under a fill that is not one opaque colour.
func (d *Document) checkQuality(n *Node, backdrop *rgba.Color, inComponent bool, out *[]Finding) {
	if n.Reusable() {
		inComponent, backdrop = true, nil // where a component sits is not known
	}
	if inComponent && generatedID.MatchString(n.ID) {
		*out = append(*out, Finding{NodeID: n.ID, Kind: FindingGeneratedID, Value: n.ID, Problem: "generated id; rename it to something readable such as " + suggestID(n)})
	}
	if n.Type == "text" && backdrop != nil {
		if finding, ok := d.contrastFinding(n, *backdrop); ok {
			*out = append(*out, finding)
		}
	}
	next := backdrop
	if _, filled := n.get("fill"); filled && n.Type != "text" && n.Type != "icon" {
		next = nil
		if c, ok := d.opaqueFill(n); ok {
			next = &c
		}
	}
	for _, child := range n.children {
		d.checkQuality(child, next, inComponent, out)
	}
}

var nonSlug = regexp.MustCompile(`[^a-z0-9]+`)

// suggestID builds a readable id from the node's name, else its type, led by
// the id of the component it belongs to when that one is readable.
func suggestID(n *Node) string {
	base := n.Str("name")
	if base == "" {
		base = n.Type
	}
	slug := strings.Trim(nonSlug.ReplaceAllString(strings.ToLower(base), "-"), "-")
	if slug == "" {
		slug = n.Type
	}
	for p := n.Parent(); p != nil; p = p.Parent() {
		if p.Reusable() {
			if !generatedID.MatchString(p.ID) {
				slug = p.ID + "-" + slug
			}
			break
		}
	}
	return `"` + slug + `"`
}

func (d *Document) contrastFinding(n *Node, backdrop rgba.Color) (Finding, bool) {
	theme := d.NodeTheme(n)
	fg, ok := d.solidFill(n, theme)
	if !ok {
		return Finding{}, false
	}
	fg = fg.Over(backdrop)
	ratio := rgba.Contrast(fg, backdrop)
	need := minContrastSmall
	size := d.FontSize(n, theme)
	if weight, _ := d.EvalNum(n, "fontWeight", theme); size >= 24 || size >= 18.66 && weight >= 700 {
		need = minContrastLarge
	}
	if ratio >= need {
		return Finding{}, false
	}
	return Finding{
		NodeID: n.ID, Property: "fill", Kind: FindingLowContrast, Value: fg.Hex(),
		Problem: fmt.Sprintf("text colour %s on %s has contrast %.1f:1, below the %.1f:1 needed; use a colour that contrasts with its background", fg.Hex(), backdrop.Hex(), ratio, need),
	}, true
}

// opaqueFill is the colour of n's fill when it is one opaque solid paint.
func (d *Document) opaqueFill(n *Node) (rgba.Color, bool) {
	c, ok := d.solidFill(n, d.NodeTheme(n))
	return c, ok && c.A == 255
}

// solidFill resolves n's fill in theme when it is a single enabled colour
// paint; gradients, images, meshes and stacks of paints are not judged.
func (d *Document) solidFill(n *Node, theme Theme) (rgba.Color, bool) {
	raw, _ := n.get("fill")
	if len(FillList(raw)) != 1 {
		return rgba.Color{}, false
	}
	paints := ResolvePaints(nil, d, raw, theme)
	if len(paints) != 1 || paints[0].Kind != SolidPaint || !paints[0].HasColor {
		return rgba.Color{}, false
	}
	return paints[0].Color, true
}
