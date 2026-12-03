package ble

// check_quality.go reports design problems that are not about bindings:
// generated ids on reusable components, and text that is hard to read against
// its background.

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
)

// Quality finding kinds.
const (
	FindingGeneratedID = "generated-id"
	FindingLowContrast = "low-contrast"
)

// Contrast ratios (WCAG 2.x). Text at least 24px, or 18.66px and bold, is
// "large" and needs 3:1; smaller text needs 4.5:1.
const (
	minContrastLarge = 3.0
	minContrastSmall = 4.5
)

// canvasColor is what an unfilled top-level layer sits on in a screenshot or
// export: both flatten the design on white.
var canvasColor = rgb{255, 255, 255}

type rgb struct{ r, g, b float64 }

// generatedID matches the ids the editor and doc.create assign: a node type,
// a dash and a counter.
var generatedID = func() *regexp.Regexp {
	types := make([]string, 0, len(NodeTypes))
	for t := range NodeTypes {
		types = append(types, t)
	}
	return regexp.MustCompile(`^(` + strings.Join(types, "|") + `)-\d+$`)
}()

// CheckQuality reports generated ids inside reusable components and
// low-contrast text, judged in the document's current mode.
func (d *Document) CheckQuality() []BindingFinding {
	findings := make([]BindingFinding, 0, len(d.Children))
	for _, root := range d.Children {
		findings = append(findings, d.LayerQuality(root)...)
	}
	return findings
}

// LayerQuality is what CheckQuality reports inside the top-level layer root.
func (d *Document) LayerQuality(root *Node) []BindingFinding {
	var findings []BindingFinding
	d.checkQuality(root, &canvasColor, false, &findings)
	return findings
}

// checkQuality walks n; backdrop is the nearest filled ancestor's colour (the
// canvas for none), nil when unknown: inside a component with no filled
// ancestor, or under a fill that is not one opaque colour.
func (d *Document) checkQuality(n *Node, backdrop *rgb, inComponent bool, out *[]BindingFinding) {
	if n.Reusable() {
		inComponent, backdrop = true, nil // where a component sits is not known
	}
	if inComponent && generatedID.MatchString(n.ID) {
		*out = append(*out, BindingFinding{NodeID: n.ID, Kind: FindingGeneratedID, Value: n.ID, Problem: "generated id; rename it to something readable such as " + suggestID(n)})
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

func (d *Document) contrastFinding(n *Node, backdrop rgb) (BindingFinding, bool) {
	theme := d.NodeTheme(n)
	fg, alpha, ok := d.solidFill(n, theme)
	if !ok {
		return BindingFinding{}, false
	}
	if alpha < 1 {
		fg = rgb{fg.r*alpha + backdrop.r*(1-alpha), fg.g*alpha + backdrop.g*(1-alpha), fg.b*alpha + backdrop.b*(1-alpha)}
	}
	ratio := contrastRatio(fg, backdrop)
	need := minContrastSmall
	size, _ := d.EvalNum(n, "fontSize", theme)
	if size == 0 {
		size = defaultFontSize
	}
	if weight, _ := d.EvalNum(n, "fontWeight", theme); size >= 24 || size >= 18.66 && weight >= 700 {
		need = minContrastLarge
	}
	if ratio >= need {
		return BindingFinding{}, false
	}
	return BindingFinding{
		NodeID: n.ID, Property: "fill", Kind: FindingLowContrast, Value: hexOf(fg),
		Problem: fmt.Sprintf("text colour %s on %s has contrast %.1f:1, below the %.1f:1 needed; use a colour that contrasts with its background", hexOf(fg), hexOf(backdrop), ratio, need),
	}, true
}

// opaqueFill is the colour of n's fill when it is one opaque solid paint.
func (d *Document) opaqueFill(n *Node) (rgb, bool) {
	c, alpha, ok := d.solidFill(n, d.NodeTheme(n))
	return c, ok && alpha == 1
}

// solidFill resolves n's fill in theme when it is a single enabled colour
// paint; gradients, images, meshes and stacks of paints are not judged.
func (d *Document) solidFill(n *Node, theme Theme) (c rgb, alpha float64, ok bool) {
	raw, has := n.get("fill")
	if !has {
		return rgb{}, 0, false
	}
	if list, isList := raw.([]any); isList {
		if len(list) != 1 {
			return rgb{}, 0, false
		}
		raw = list[0]
	}
	if m, isMap := raw.(map[string]any); isMap {
		if PaintType(m) != PaintColorType || !PaintEnabled(m) {
			return rgb{}, 0, false
		}
		raw = m["color"]
	}
	value, err := d.Eval(raw, theme)
	if err != nil {
		return rgb{}, 0, false
	}
	s, isStr := value.(string)
	if !isStr {
		return rgb{}, 0, false
	}
	r, g, b, a, parsed := ParseHexColor(strings.TrimSpace(s))
	if !parsed || !strings.HasPrefix(strings.TrimSpace(s), "#") {
		return rgb{}, 0, false
	}
	return rgb{float64(r), float64(g), float64(b)}, float64(a) / 255, true
}

func luminance(c rgb) float64 {
	lin := func(v float64) float64 {
		v /= 255
		if v <= 0.03928 {
			return v / 12.92
		}
		return math.Pow((v+0.055)/1.055, 2.4)
	}
	return 0.2126*lin(c.r) + 0.7152*lin(c.g) + 0.0722*lin(c.b)
}

func contrastRatio(a, b rgb) float64 {
	la, lb := luminance(a), luminance(b)
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

func hexOf(c rgb) string {
	return "#" + strconv.FormatInt(int64(1<<24|int(math.Round(c.r))<<16|int(math.Round(c.g))<<8|int(math.Round(c.b))), 16)[1:]
}
