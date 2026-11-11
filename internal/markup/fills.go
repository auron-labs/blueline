package markup

// fills.go: a layer's fill paints as CSS backgrounds, or as stacked
// layer elements when an image is among them.

import (
	"bytes"
	"fmt"
	"image/png"
	"maquette/internal/mqt"
	"maquette/internal/render"
	"math"
	"sort"
	"strings"

	"github.com/egoist/mygo/ui"
)

// missingImageFill is the placeholder the renderer paints for an image that
// cannot be read.
const missingImageFill = "#A0A0AA3C"

// cssBlendModes maps a blend mode to its CSS name. Linear burn has none.
var cssBlendModes = map[string]string{
	"darken": "darken", "multiply": "multiply", "colorBurn": "color-burn",
	"light": "lighten", "screen": "screen", "linearDodge": "plus-lighter", "colorDodge": "color-dodge",
	"overlay": "overlay", "softLight": "soft-light", "hardLight": "hard-light",
	"difference": "difference", "exclusion": "exclusion",
	"hue": "hue", "saturation": "saturation", "color": "color", "luminosity": "luminosity",
}

// fills writes the fill paints of a rectangle-like layer. Colours and
// gradients become CSS backgrounds; an image makes every paint a layer
// element so that paints above the image stay above it. Paints with a blend
// mode are layer elements too, so that they blend with what is beneath the
// layer as well as with the paints below them.
func (b *htmlBuilder) fills(el *htmlElem, e *mqt.Expanded, r mqt.Rect, t mqt.Theme) {
	var list []mqt.Paint
	hasImage := false
	for _, paint := range b.paints(e.Node.Props["fill"], t) {
		if paint.Blend != mqt.BlendModes[0] {
			hasImage = true
		}
		switch paint.Kind {
		case mqt.SolidPaint, mqt.GradientPaint:
			list = append(list, paint)
		case mqt.ImagePaint, mqt.MeshPaint:
			list = append(list, paint)
			hasImage = true
		}
	}
	if len(list) == 0 {
		return
	}
	if hasImage {
		for _, paint := range list {
			layer := b.paintLayer(paint, r, t)
			if mode := cssBlendModes[paint.Blend]; mode != "" {
				layer.set("mix-blend-mode", mode)
			}
			el.Children = append(el.Children, layer)
		}
		return
	}
	var images []string
	for i := len(list) - 1; i >= 0; i-- {
		paint := list[i]
		if paint.Kind == mqt.SolidPaint {
			c, ok := b.paintColor(paint, t)
			switch {
			case !ok:
			case i == 0:
				el.setToken("background-color", c.val())
			default:
				images = append(images, fmt.Sprintf("linear-gradient(%s,%s)", c.Text, c.Text))
			}
			continue
		}
		if g, ok := b.gradient(paint.Object(), r, t); ok {
			images = append(images, g)
		}
	}
	if len(images) > 0 {
		el.set("background-image", strings.Join(images, ","))
	}
}

func (b *htmlBuilder) paintLayer(paint mqt.Paint, r mqt.Rect, t mqt.Theme) *htmlElem {
	switch paint.Kind {
	case mqt.ImagePaint:
		return b.imageLayer(paint.Object(), r, t)
	case mqt.MeshPaint:
		return b.meshLayer(paint.Object(), t)
	}
	layer := &htmlElem{Tag: "div"}
	cover(layer)
	if paint.Kind == mqt.SolidPaint {
		if c, ok := b.paintColor(paint, t); ok {
			layer.setToken("background-color", c.val())
		}
	} else if g, ok := b.gradient(paint.Object(), r, t); ok {
		layer.set("background-image", g)
	}
	return layer
}

// cover makes an element fill its parent's padding box and follow its corners.
func cover(el *htmlElem) {
	el.set("position", "absolute")
	el.set("left", "0")
	el.set("top", "0")
	el.set("width", "100%")
	el.set("height", "100%")
	el.set("border-radius", "inherit")
}

// imageLayer is an image paint as an img that fits the box, or, for a cropped
// image, one placed where the crop puts it inside a clipping layer.
func (b *htmlBuilder) imageLayer(paint map[string]any, r mqt.Rect, t mqt.Theme) *htmlElem {
	layer := &htmlElem{Tag: "div"}
	cover(layer)
	src, w, h, err := b.imageSource(paint["url"], t)
	if err != nil {
		b.assets.warn(fmt.Sprintf("image fill: %v", err))
		layer.set("background-color", missingImageFill)
		return layer
	}
	mode, _ := paint["mode"].(string)
	crop := mqt.ReadCrop(paint["transform"])
	img := &htmlElem{Tag: "img"}
	img.attr("src", src)
	img.attr("alt", "")
	target := layer
	if crop == mqt.IdentityCrop || w == 0 || h == 0 {
		cover(img)
		img.set("object-fit", orDefault(map[string]string{"contain": "contain", "stretch": "fill"}[mode], "cover"))
		layer, target = img, img
	} else {
		rect := mqt.ImageRect(mode, float64(w), float64(h), r.W, r.H, crop)
		layer.set("overflow", "hidden")
		img.set("position", "absolute")
		img.set("left", fmtPx(rect.X))
		img.set("top", fmtPx(rect.Y))
		img.set("width", fmtPx(rect.W))
		img.set("height", fmtPx(rect.H))
		img.set("max-width", "none")
		layer.Children = append(layer.Children, img)
	}
	if o := paintOpacity(paint); o < 1 {
		target.set("opacity", fmtNum(o))
	}
	return layer
}

// meshLayer is a mesh gradient as the image of its grid, which the browser
// stretches over the layer and smooths as the editor does. Colours are
// resolved for the layer's theme.
func (b *htmlBuilder) meshLayer(paint map[string]any, t mqt.Theme) *htmlElem {
	layer := &htmlElem{Tag: "div"}
	cover(layer)
	src, ok := b.meshSource(paint, t)
	if !ok {
		return layer
	}
	img := &htmlElem{Tag: "img"}
	img.attr("src", src)
	img.attr("alt", "")
	cover(img)
	img.set("object-fit", "fill")
	if o := paintOpacity(paint); o < 1 {
		img.set("opacity", fmtNum(o))
	}
	return img
}

func (b *htmlBuilder) meshSource(paint map[string]any, t mqt.Theme) (string, bool) {
	spec := mqt.ReadMesh(paint)
	if !spec.Valid() {
		return "", false
	}
	raw := mqt.MeshColors(paint, spec)
	colors := make([]ui.Color, len(raw))
	for i, c := range raw {
		colors[i], _ = render.EvalColor(b.doc, c, t)
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, render.RasterizeMesh(spec, colors)); err != nil {
		b.assets.warn(fmt.Sprintf("mesh gradient: %v", err))
		return "", false
	}
	return b.assets.addPNG(buf.Bytes()), true
}

// textBackground is the CSS background that shows through a text layer's
// glyphs, or "" when its ink is a single colour. A paint's own opacity applies
// to gradients and colours; an image's crop and opacity are not carried over.
func (b *htmlBuilder) textBackground(e *mqt.Expanded, r mqt.Rect, t mqt.Theme) string {
	list := b.paints(e.Node.Props["fill"], t)
	if len(list) == 1 && list[0].Kind == mqt.SolidPaint {
		return ""
	}
	var layers []string
	for i := len(list) - 1; i >= 0; i-- {
		paint := list[i]
		object := paint.Object()
		switch paint.Kind {
		case mqt.SolidPaint:
			if c, ok := b.paintColor(paint, t); ok {
				layers = append(layers, fmt.Sprintf("linear-gradient(%s,%s)", c.Text, c.Text))
			}
		case mqt.GradientPaint:
			if g, ok := b.gradient(object, r, t); ok {
				layers = append(layers, g)
			}
		case mqt.ImagePaint:
			src, _, _, err := b.imageSource(object["url"], t)
			if err != nil {
				b.assets.warn(fmt.Sprintf("image fill: %v", err))
				continue
			}
			mode, _ := object["mode"].(string)
			size := map[string]string{"contain": "contain", "stretch": "100% 100%"}[mode]
			layers = append(layers, fmt.Sprintf("url(%q) center/%s no-repeat", src, orDefault(size, "cover")))
		case mqt.MeshPaint:
			if src, ok := b.meshSource(object, t); ok {
				layers = append(layers, fmt.Sprintf("url(%q) center/100%% 100%% no-repeat", src))
			}
		}
	}
	return strings.Join(layers, ",")
}

// imageSource returns the src for an image paint's url, adding a local file
// to the export's assets.
func (b *htmlBuilder) imageSource(raw any, t mqt.Theme) (src string, w, h int, err error) {
	if v, evalErr := b.doc.Eval(raw, t); evalErr == nil {
		if s, ok := v.(string); ok && (strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://") || strings.HasPrefix(s, "data:")) {
			return s, 0, 0, nil
		}
	}
	path, err := b.doc.ImageURI(raw, t)
	if err != nil {
		return "", 0, 0, err
	}
	return b.assets.add(path)
}

func (b *htmlBuilder) gradient(paint map[string]any, r mqt.Rect, t mqt.Theme) (string, bool) {
	type stop struct {
		color htmlColor
		at    float64
	}
	var stops []stop
	items, _ := paint["colors"].([]any)
	for _, item := range items {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		c, ok := b.color(m["color"], t)
		if !ok {
			continue
		}
		at, _ := mqt.Number(m["position"])
		stops = append(stops, stop{c.withOpacity(paintOpacity(paint)), at})
	}
	if len(stops) == 0 {
		return "", false
	}
	sort.SliceStable(stops, func(i, j int) bool { return stops[i].at < stops[j].at })
	spec := mqt.ReadGradient(paint)
	format := func(from, to float64) string {
		parts := make([]string, len(stops))
		for i, s := range stops {
			parts[i] = fmt.Sprintf("%s %s%%", s.color.Text, fmtNum((from+s.at*(to-from))*100))
		}
		return strings.Join(parts, ",")
	}
	switch spec.Type {
	case "radial":
		rx, ry := spec.Radii(r.W, r.H)
		return fmt.Sprintf("radial-gradient(%s %s at %s %s,%s)", fmtPx(rx), fmtPx(ry), fmtPx(spec.CenterX*r.W), fmtPx(spec.CenterY*r.H), format(0, 1)), true
	case "angular":
		from := math.Mod(360-spec.Rotation+360, 360)
		return fmt.Sprintf("conic-gradient(from %sdeg at %s %s,%s)", fmtNum(from), fmtPx(spec.CenterX*r.W), fmtPx(spec.CenterY*r.H), format(0, 1)), true
	}
	angle, from, to := mqt.CSSLinear(spec, r.W, r.H)
	return fmt.Sprintf("linear-gradient(%sdeg,%s)", fmtNum(angle), format(from, to)), true
}
