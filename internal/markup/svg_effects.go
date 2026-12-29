package markup

// svg_effects.go writes shadows and layer blur as the painter draws them
// (internal/render): a box layer's shadows are its box, offset and blurred,
// kept outside the box (drop) or inside it (inner), and a shaped layer's are
// filtered from the alpha of what it paints. Filter regions are given in user
// space: the default, a margin around the bounding box, crops wide shadows
// and leaves a box with no height unfiltered.

import (
	"blueline/internal/ble"
	"blueline/internal/icons"
	"blueline/internal/render"
	"fmt"
	"math"
	"strings"
)

// filter defines a filter over region and returns its id.
func (w *svgWriter) filter(region ble.Rect, primitives string) string {
	id := w.newID("filter")
	fmt.Fprintf(&w.defs, `<filter id="%s" filterUnits="userSpaceOnUse" x="%s" y="%s" width="%s" height="%s" color-interpolation-filters="sRGB">%s</filter>`+"\n",
		id, fmtNum(region.X), fmtNum(region.Y), fmtNum(region.W), fmtNum(region.H), primitives)
	return id
}

// openFiltered opens a group drawn through the filter id over region, holding
// a layer with that many children. Chrome sizes what such a group paints from
// its geometry, not from the filters inside it, and so crops nested shadows:
// an unpainted rectangle over the region keeps them.
func (w *svgWriter) openFiltered(id string, region ble.Rect, children int) {
	fmt.Fprintf(&w.body, `<g filter="url(#%s)">`, id)
	if children > 0 {
		fmt.Fprintf(&w.body, `<rect x="%s" y="%s" width="%s" height="%s" fill="none"/>`,
			fmtNum(region.X), fmtNum(region.Y), fmtNum(region.W), fmtNum(region.H))
	}
}

func (w *svgWriter) blurFilter(region ble.Rect, sigma float64) string {
	return w.filter(region, fmt.Sprintf(`<feGaussianBlur stdDeviation="%s"/>`, fmtNum(sigma)))
}

// shadowReach is how far from its shape a shadow paints.
func shadowReach(sh render.Shadow) float64 {
	return math.Abs(sh.X) + math.Abs(sh.Y) + 1.5*max(sh.Blur, 0) + math.Abs(sh.Spread) + 1
}

// shapeShadowFilter defines the filter that draws the shadows of the shape it
// filters: drop shadows under it, inner shadows over it, each in list order.
// bounds holds the shape and its drop shadows. It returns the filter's id and
// region.
func (w *svgWriter) shapeShadowFilter(shadows []render.Shadow, bounds ble.Rect, opacity float64) (string, ble.Rect) {
	var margin float64
	var prims, under, over strings.Builder
	for i, sh := range shadows {
		margin = max(margin, shadowReach(sh))
		fmt.Fprintf(&prims, `<feGaussianBlur in="SourceAlpha" stdDeviation="%s"/><feOffset dx="%s" dy="%s" result="cast%d"/>`,
			fmtNum(max(sh.Blur, 0)/2), fmtNum(sh.X), fmtNum(sh.Y), i)
		fmt.Fprintf(&prims, `<feFlood flood-color="%s" result="ink%d"/>`, icons.CSSColor(sh.Color), i)
		if !sh.Inner {
			fmt.Fprintf(&prims, `<feComposite in="ink%d" in2="cast%d" operator="in" result="shadow%d"/>`, i, i, i)
			fmt.Fprintf(&under, `<feMergeNode in="shadow%d"/>`, i)
			continue
		}
		cast := fmt.Sprintf("cast%d", i)
		// The layer's opacity fades the shape, not where the shadow falls in it.
		if opacity < 1 {
			fmt.Fprintf(&prims, `<feComponentTransfer in="%s" result="full%d"><feFuncA type="linear" slope="%s"/></feComponentTransfer>`, cast, i, fmtNum(1/opacity))
			cast = fmt.Sprintf("full%d", i)
		}
		fmt.Fprintf(&prims, `<feComposite in="ink%d" in2="%s" operator="out"/><feComposite in2="SourceAlpha" operator="in" result="shadow%d"/>`, i, cast, i)
		fmt.Fprintf(&over, `<feMergeNode in="shadow%d"/>`, i)
	}
	fmt.Fprintf(&prims, `<feMerge>%s<feMergeNode in="SourceGraphic"/>%s</feMerge>`, under.String(), over.String())
	region := bounds.Inflate(margin)
	return w.filter(region, prims.String()), region
}

// boxShadows writes the box layer's drop shadows, or its inner shadows.
func (w *svgWriter) boxShadows(n *ble.Node, r ble.Rect, t ble.Theme, shadows []render.Shadow, inner bool, opacity float64) {
	radius, corners, _ := w.src.Doc.CornerRadii(n, t)
	for _, sh := range shadows {
		if sh.Inner != inner {
			continue
		}
		reach := shadowReach(sh)
		around := r.Inflate(2 * reach)
		var clip, shape string
		if inner {
			// The shadow is all but a hole: the box, offset and shrunk.
			hole := ble.Rect{X: r.X + sh.X + sh.Spread, Y: r.Y + sh.Y + sh.Spread, W: max(0, r.W-2*sh.Spread), H: max(0, r.H-2*sh.Spread)}
			radii := corners
			for i := range radii {
				radii[i] = grownRadius(radii[i], -sh.Spread)
			}
			clip = roundedPath(r, corners)
			shape = roundedPath(around, [4]float64{}) + roundedPath(hole, radii)
		} else {
			// The painter casts a drop shadow with the widest corner's radius.
			cast := [4]float64{radius, radius, radius, radius}
			grown := grownRadius(radius, sh.Spread)
			clip = roundedPath(around, [4]float64{}) + roundedPath(r, cast)
			shape = roundedPath(ble.Rect{X: r.X + sh.X - sh.Spread, Y: r.Y + sh.Y - sh.Spread, W: max(0, r.W+2*sh.Spread), H: max(0, r.H+2*sh.Spread)},
				[4]float64{grown, grown, grown, grown})
		}
		clipID := w.newID("clip")
		fmt.Fprintf(&w.defs, "<clipPath id=\"%s\"><path clip-rule=\"evenodd\" d=\"%s\"/></clipPath>\n", clipID, clip)
		blur := ""
		if sh.Blur > 0 {
			blur = fmt.Sprintf(` filter="url(#%s)"`, w.blurFilter(around, sh.Blur/2))
		}
		fill := fmt.Sprintf(` fill="%s"`, icons.CSSColor(sh.Color))
		if opacity < 1 {
			fill += fmt.Sprintf(` fill-opacity="%g"`, opacity)
		}
		fmt.Fprintf(&w.body, `<g clip-path="url(#%s)"><path fill-rule="evenodd" d="%s"%s%s/></g>`, clipID, shape, fill, blur)
	}
}

// grownRadius is a corner's radius once its box grows by d; a square corner
// stays square.
func grownRadius(radius, d float64) float64 {
	if radius <= 0 {
		return 0
	}
	return max(0, radius+d)
}

func roundedPath(r ble.Rect, radii [4]float64) string {
	return render.SVGPathData(func(b render.PathBuilder) { render.RoundedRect(b, r, radii) })
}
