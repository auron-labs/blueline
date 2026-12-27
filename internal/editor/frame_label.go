package editor

import (
	"blueline/internal/ble"
	"blueline/internal/render"
	"math"
	"strings"

	"github.com/auron-labs/mygo/style"
)

// layerLabel is when the canvas names a layer above it.
type layerLabel int

const (
	labelWhileHovered layerLabel = iota
	labelAlways                  // a screen's name, accented while hovered
	labelNever                   // the design titles the screen itself
)

// labelFor says when to name e: a screen always, unless a text above it titles
// it; any other layer, component origins included as they have their own
// marker, only while hovered.
func (cv *canvas) labelFor(e *ble.Expanded) layerLabel {
	if !e.Screen() {
		return labelWhileHovered
	}
	if _, titled := cv.titleText(e); titled {
		return labelNever
	}
	return labelAlways
}

// How far a title text may sit from its screen's left edge and above its top,
// in design units.
const (
	titleMaxIndent = 4
	titleMaxGap    = 24
)

// titleText is where a visible top-level text layer reading the screen's name
// sits directly above it.
func (cv *canvas) titleText(screen *ble.Expanded) (ble.Rect, bool) {
	name := screen.Node.Str("name")
	box, ok := cv.layout().Boxes.Get(screen)
	if name == "" || !ok {
		return ble.Rect{}, false
	}
	for _, t := range cv.textBoxes()[name] {
		gap := box.Y - (t.Y + t.H)
		if math.Abs(t.X-box.X) <= titleMaxIndent && gap >= 0 && gap <= titleMaxGap {
			return t, true
		}
	}
	return ble.Rect{}, false
}

// titleCache holds where the visible top-level texts sit, by what they read,
// for one layout generation. Every paint looks each screen up in it.
type titleCache struct {
	gen   uint64
	boxes map[string][]ble.Rect
}

func (cv *canvas) textBoxes() map[string][]ble.Rect {
	laid := cv.layout()
	if cv.titles.boxes != nil && cv.titles.gen == cv.LayoutGen() {
		return cv.titles.boxes
	}
	boxes := map[string][]ble.Rect{}
	for _, e := range laid.Roots {
		if e.Node.Type != "text" || !e.Node.BoolOr("enabled", true) {
			continue
		}
		if b, ok := laid.Boxes.Get(e); ok {
			content := e.Node.Str("content")
			boxes[content] = append(boxes[content], b)
		}
	}
	cv.titles = titleCache{gen: cv.LayoutGen(), boxes: boxes}
	return boxes
}

// frameLabelMinWidth keeps a label readable over a board too small to hold it.
const frameLabelMinWidth = 48

// labelFits remembers how wide each canvas label is and what it was shortened
// to. The canvas places its labels on every frame, and measuring a name costs
// more than painting it.
type labelFits struct {
	scale float32 // the display scale they were measured at
	m     map[labelFit]fittedLabel
}

// labelFit is a name shortened to fit a width, or as it is for width 0.
type labelFit struct {
	name  string
	look  labelLook
	width float32
}

type fittedLabel struct {
	text  string
	width float32
}

// maxLabelFits bounds labelFits: zooming gives every cut name a new width on
// every frame.
const maxLabelFits = 2048

// atScale forgets what was measured at another display scale.
func (f *labelFits) atScale(scale float32) {
	if f.scale != scale {
		f.scale, f.m = scale, nil
	}
}

// natural is name on one line, and its width.
func (f *labelFits) natural(name string, look labelLook) (string, float32) {
	key := labelFit{name: name, look: look}
	got, ok := f.m[key]
	if !ok {
		got.text = strings.Join(strings.Fields(name), " ")
		got.width = measureLabel(got.text, look)
		f.put(key, got)
	}
	return got.text, got.width
}

// fit is name on one line, ending in an ellipsis where it would run past width,
// and the width that takes.
func (f *labelFits) fit(name string, look labelLook, width float32) (string, float32) {
	text, natural := f.natural(name, look)
	if natural <= width {
		return text, natural
	}
	key := labelFit{name: name, look: look, width: width}
	got, ok := f.m[key]
	if !ok {
		got.text = ellipsize(text, width, func(s string) float32 { return measureLabel(s, look) })
		got.width = measureLabel(got.text, look)
		f.put(key, got)
	}
	return got.text, got.width
}

func (f *labelFits) put(k labelFit, v fittedLabel) {
	if f.m == nil || len(f.m) >= maxLabelFits {
		f.m = map[labelFit]fittedLabel{}
	}
	f.m[k] = v
}

// measureLabel is the width of text in look; its color changes nothing.
func measureLabel(text string, look labelLook) float32 {
	w, _ := render.MeasureSpan(look.span(text, style.Color{}), 0)
	return w
}

// ellipsize shortens text, on one line, so that measure(result) fits within
// width, cutting at a rune boundary and appending an ellipsis. Text that
// already fits, and text of which not even the ellipsis fits, are returned as
// they are or reduced to the ellipsis alone.
func ellipsize(text string, width float32, measure func(string) float32) string {
	if measure(text) <= width {
		return text
	}
	runes := []rune(text)
	lo, hi := 0, len(runes) // longest prefix length that fits
	for lo < hi {
		mid := (lo + hi + 1) / 2
		if measure(strings.TrimRight(string(runes[:mid]), " ")+"…") <= width {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	return strings.TrimRight(string(runes[:lo]), " ") + "…"
}
