package blecss

import "cmp"

// justifyCSS is justify-content for each justifyContent value but start.
var justifyCSS = map[string]string{
	"center":        "center",
	"end":           "flex-end",
	"space_between": "space-between",
	"space_around":  "space-around",
}

// justifyFromCSS reads the justify-content values a page uses; anything
// else is "".
var justifyFromCSS = map[string]string{
	"":              "start",
	"normal":        "start",
	"flex-start":    "start",
	"start":         "start",
	"left":          "start",
	"center":        "center",
	"flex-end":      "end",
	"end":           "end",
	"right":         "end",
	"space-between": "space_between",
	"space-around":  "space_around",
	"space-evenly":  "space_around",
}

// alignCSS is align-items for each alignItems value but start.
var alignCSS = map[string]string{
	"center": "center",
	"end":    "flex-end",
}

// alignFromCSS reads align-items; start, stretch and baseline keep the
// default.
var alignFromCSS = map[string]string{
	"center":   "center",
	"flex-end": "end",
	"end":      "end",
	"self-end": "end",
}

// objectFit is object-fit for each image fill mode but cover.
var objectFit = map[string]string{
	"contain": "contain",
	"stretch": "fill",
}

// fitFromCSS reads object-fit and background-size; everything else covers.
var fitFromCSS = map[string]string{
	"contain":    "contain",
	"scale-down": "contain",
	"fill":       "stretch",
}

// preserveAspectRatio is SVG's form of each image fill mode but cover.
var preserveAspectRatio = map[string]string{
	"contain": "xMidYMid meet",
	"stretch": "none",
}

// JustifyCSS is justify-content for a justifyContent value.
func JustifyCSS(justify string) string { return cmp.Or(justifyCSS[justify], "flex-start") }

// JustifyFromCSS is the justifyContent value for justify-content, "" for
// start, in a flex container whose direction is reversed or not: the
// reversed container's children are listed in reverse, so its start is
// the design's end.
func JustifyFromCSS(value string, reversed bool) string {
	switch justify := justifyFromCSS[value]; {
	case justify == "start" && reversed:
		return "end"
	case justify == "start", justify == "end" && reversed:
		return ""
	default:
		return justify
	}
}

// AlignCSS is align-items for an alignItems value.
func AlignCSS(align string) string { return cmp.Or(alignCSS[align], "flex-start") }

// AlignFromCSS is the alignItems value for align-items, "" for start.
func AlignFromCSS(value string) string { return alignFromCSS[value] }

// ObjectFit is object-fit for an image fill mode.
func ObjectFit(mode string) string { return cmp.Or(objectFit[mode], "cover") }

// FitFromCSS is the image fill mode for object-fit or background-size.
func FitFromCSS(value string) string { return cmp.Or(fitFromCSS[value], "cover") }

// PreserveAspectRatio is an SVG image's preserveAspectRatio for an image
// fill mode.
func PreserveAspectRatio(mode string) string {
	return cmp.Or(preserveAspectRatio[mode], "xMidYMid slice")
}
