package editor

import (
	"blueline/internal/ble"
	"blueline/internal/render"
	"math"
	"strings"

	"github.com/egoist/mygo/ui"
)

// layerLabel is when the canvas names a layer above it.
type layerLabel int

const (
	labelWhileHovered layerLabel = iota
	labelAlways                  // a screen's name, accented while hovered
	labelNever                   // the design titles the screen itself
)

// labelFor says when to name e. Screens are the top-level frames and frame
// instances; component origins have their own marker.
func labelFor(laid *ble.LaidOut, e *ble.Expanded) layerLabel {
	switch {
	case e.Parent != nil || e.Node.Type != "frame" || e.Node.Reusable():
		return labelWhileHovered
	case titledByText(laid, e):
		return labelNever
	default:
		return labelAlways
	}
}

// How far a title text may sit from its screen's left edge and above its top,
// in design units.
const (
	titleMaxIndent = 4
	titleMaxGap    = 24
)

// titledByText reports whether a visible top-level text layer reading the
// screen's name sits directly above it.
func titledByText(laid *ble.LaidOut, screen *ble.Expanded) bool {
	name := screen.Node.Str("name")
	box, ok := laid.Boxes[screen]
	if name == "" || !ok {
		return false
	}
	for _, e := range laid.Roots {
		if e.Node.Type != "text" || e.Node.Str("content") != name || !e.Node.BoolOr("enabled", true) {
			continue
		}
		t, ok := laid.Boxes[e]
		gap := box.Y - (t.Y + t.H)
		if ok && math.Abs(t.X-box.X) <= titleMaxIndent && gap >= 0 && gap <= titleMaxGap {
			return true
		}
	}
	return false
}

// frameLabelMinWidth keeps a label readable over a board too small to hold it.
const frameLabelMinWidth = 48

// drawFrameLabel paints a board's name on one line above it, in color, ending
// in an ellipsis where it would run past the board's on-screen width. fits
// keeps what each name was shortened to, nil for none.
func drawFrameLabel(p *ui.Painter, x, y, boardW float32, name string, color ui.Color, fits *labelFits) {
	span := ui.Span{Size: 11, Font: "Inter", Color: color}
	width := max(boardW, frameLabelMinWidth)
	key := labelFit{name: name, width: width, scale: p.Scale()}
	text, ok := fits.get(key)
	if !ok {
		text = ellipsize(name, width, func(s string) float32 {
			span.Text = s
			var w float32
			render.OnSpanMetrics(p, span, func() { w, _ = p.MeasureText(0, span) })
			return w
		})
		fits.put(key, text)
	}
	span.Text = text
	render.RichText(p, x, y, width+1, span)
}

// labelFits remembers the text each board label was shortened to. The
// canvas paints every board's label on every frame, and measuring a name to
// shorten it costs more than painting it.
type labelFits struct{ m map[labelFit]string }

// labelFit is a name shortened to fit a width, at a display scale.
type labelFit struct {
	name         string
	width, scale float32
}

// maxLabelFits bounds labelFits: zooming gives every board a new width on
// every frame.
const maxLabelFits = 512

func (f *labelFits) get(k labelFit) (string, bool) {
	if f == nil {
		return "", false
	}
	text, ok := f.m[k]
	return text, ok
}

func (f *labelFits) put(k labelFit, text string) {
	if f == nil {
		return
	}
	if f.m == nil || len(f.m) >= maxLabelFits {
		f.m = map[labelFit]string{}
	}
	f.m[k] = text
}

// ellipsize shortens text so that measure(result) fits within width, cutting
// at a rune boundary and appending an ellipsis. Text that already fits, and
// text of which not even the ellipsis fits, are returned as they are or
// reduced to the ellipsis alone.
func ellipsize(text string, width float32, measure func(string) float32) string {
	text = strings.Join(strings.Fields(text), " ")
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
