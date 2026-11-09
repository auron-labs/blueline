package editor

import (
	"math"
	"reflect"
	"slices"

	"github.com/egoist/mygo/ui"

	"penpoc/internal/pen"
)

// On-canvas padding and gap handles of a selected auto-layout frame.

const (
	spacingMinZoom   = 0.25 // below this the handles are hidden
	spacingMinFrame  = 48   // screen px: smaller frames show no handles
	spacingPadMinPx  = 12   // thinnest padding band that gets a handle
	spacingGapMinPx  = 10   // thinnest gap that gets a handle
	spacingGripLen   = 24   // screen px along the zone
	spacingGripThick = 6    // screen px across the zone
	spacingGrabSlack = 2    // screen px of extra grab area around a grip
)

// spacingHandle is one grip over a padding band (side 0-3 as top, right,
// bottom, left) or a gap. grip and zone are screen-space rectangles.
type spacingHandle struct {
	gap      bool
	side     int
	vertical bool // the grip drags along the y axis
	grip     ui.Rect
	zone     ui.Rect
	value    float64
	disabled bool // bound to a token: unlink it in the inspector first
}

// spaceDrag is a padding or gap drag in progress.
type spaceDrag struct {
	path     string
	handle   spacingHandle
	startVal float64
	startRaw [4]any // padding as four raw sides
	form     int    // 1, 2 or 4: how the document held padding when the drag began
	shown    float64
}

// spacingFrame is the frame whose spacing handles apply: a lone selected
// auto-layout frame under the select tool, drawn upright.
func (s *session) spacingFrame() (*pen.Expanded, string, bool) {
	nodes := s.selectionNodes()
	if s.tool != toolSelect || len(nodes) != 1 || s.textEdit != "" || s.pathEdit != "" ||
		s.presenting() || s.spaceDown || s.zoomDown || s.zoom < spacingMinZoom {
		return nil, "", false
	}
	e := nodes[0]
	if e.Node.Type != "frame" || len(e.Children) == 0 {
		return nil, "", false
	}
	if _, _, rotated := s.orientedSelection(); rotated {
		return nil, "", false
	}
	layout, _ := s.doc.EvalStr(e.Node, "layout", s.themeOf(e))
	if layout == "" {
		layout = "horizontal"
	}
	return e, layout, layout != "none"
}

// spacingHandles are the grips shown for a pointer at pt (screen space), or
// nil when the pointer is not over the frame. A drag keeps its handles.
func (s *session) spacingHandles(pt P) []spacingHandle {
	e, layout, ok := s.spacingFrame()
	if !ok {
		return nil
	}
	box, ok := s.boxes[e]
	if !ok {
		return nil
	}
	frame := s.scrRect(box)
	dragging := s.drag != nil && s.drag.kind == "spacing"
	if s.drag != nil && !dragging || s.pointerOff {
		return nil
	}
	if !dragging && (pt.X < float64(frame.X) || pt.X > float64(frame.X+frame.W) || pt.Y < float64(frame.Y) || pt.Y > float64(frame.Y+frame.H)) {
		return nil
	}
	if frame.W < spacingMinFrame || frame.H < spacingMinFrame {
		return nil
	}
	th := s.themeOf(e)
	pad := s.doc.Padding(e.Node, th)
	rawPad := paddingSides(e.Node.Props["padding"])
	z := float32(s.zoom)
	var out []spacingHandle

	for side := range 4 {
		band := float32(pad[side]) * z
		if band < spacingPadMinPx {
			continue
		}
		h := spacingHandle{side: side, vertical: side%2 == 0, value: pad[side], disabled: isBound(rawPad[side])}
		switch side {
		case 0:
			h.zone = ui.Rect{X: frame.X, Y: frame.Y, W: frame.W, H: band}
		case 1:
			h.zone = ui.Rect{X: frame.X + frame.W - band, Y: frame.Y, W: band, H: frame.H}
		case 2:
			h.zone = ui.Rect{X: frame.X, Y: frame.Y + frame.H - band, W: frame.W, H: band}
		case 3:
			h.zone = ui.Rect{X: frame.X, Y: frame.Y, W: band, H: frame.H}
		}
		h.grip = centredGrip(h.zone, h.vertical)
		out = append(out, h)
	}

	justify, _ := s.doc.EvalStr(e.Node, "justifyContent", th)
	if justify != "space_between" && justify != "space_around" {
		gap, _ := s.doc.EvalNum(e.Node, "gap", th)
		var flow []pen.Rect
		for _, k := range e.Children {
			if s.inFlow(k) {
				flow = append(flow, s.boxes[k])
			}
		}
		for i := 0; i+1 < len(flow); i++ {
			a, b := s.scrRect(flow[i]), s.scrRect(flow[i+1])
			h := spacingHandle{gap: true, vertical: layout == "vertical", value: gap, disabled: isBound(e.Node.Props["gap"])}
			if h.vertical {
				h.zone = ui.Rect{X: frame.X, Y: a.Y + a.H, W: frame.W, H: b.Y - a.Y - a.H}
			} else {
				h.zone = ui.Rect{X: a.X + a.W, Y: frame.Y, W: b.X - a.X - a.W, H: frame.H}
			}
			along, across := h.zone.W, h.zone.H
			if h.vertical {
				along, across = across, along
			}
			if along < spacingGapMinPx || across < spacingGripLen {
				continue
			}
			h.grip = centredGrip(h.zone, h.vertical)
			out = append(out, h)
		}
	}

	// Children and the resize handles keep their own presses wherever a grip
	// would cover them.
	handles, haveHandles := s.handlePoints()
	return slices.DeleteFunc(out, func(h spacingHandle) bool {
		grab := gripGrab(h.grip)
		for _, k := range e.Children {
			if rectsOverlap(grab, s.scrRect(s.boxes[k])) {
				return true
			}
		}
		if haveHandles {
			for _, p := range handles {
				if float32(p.X) >= grab.X-6 && float32(p.X) <= grab.X+grab.W+6 && float32(p.Y) >= grab.Y-6 && float32(p.Y) <= grab.Y+grab.H+6 {
					return true
				}
			}
		}
		return false
	})
}

// centredGrip is the grip pill centred in zone; vertical grips drag along y
// and so lie flat across the zone.
func centredGrip(zone ui.Rect, vertical bool) ui.Rect {
	w, h := float32(spacingGripThick), float32(spacingGripLen)
	if vertical {
		w, h = h, w
	}
	return ui.Rect{X: zone.X + (zone.W-w)/2, Y: zone.Y + (zone.H-h)/2, W: w, H: h}
}

func gripGrab(g ui.Rect) ui.Rect {
	return ui.Rect{X: g.X - spacingGrabSlack, Y: g.Y - spacingGrabSlack, W: g.W + 2*spacingGrabSlack, H: g.H + 2*spacingGrabSlack}
}

func rectsOverlap(a, b ui.Rect) bool {
	return a.X < b.X+b.W && b.X < a.X+a.W && a.Y < b.Y+b.H && b.Y < a.Y+a.H
}

func (h spacingHandle) contains(pt P) bool {
	g := gripGrab(h.grip)
	return pt.X >= float64(g.X) && pt.X <= float64(g.X+g.W) && pt.Y >= float64(g.Y) && pt.Y <= float64(g.Y+g.H)
}

// spacingHandleAt is the grip under pt, if any.
func (s *session) spacingHandleAt(pt P) (spacingHandle, bool) {
	for _, h := range s.spacingHandles(pt) {
		if h.contains(pt) {
			return h, true
		}
	}
	return spacingHandle{}, false
}

// paddingSides spreads a raw padding value over top, right, bottom, left,
// with numbers as float64 so sides compare equal however they were parsed.
func paddingSides(raw any) [4]any {
	list, ok := raw.([]any)
	if !ok || len(list) != 2 && len(list) != 4 {
		list = []any{raw}
	}
	var sides [4]any
	for i := range sides {
		var item any
		switch len(list) {
		case 1:
			item = list[0]
		case 2:
			item = list[i%2]
		default:
			item = list[i]
		}
		if f, ok := pen.Number(item); ok {
			item = f
		} else if item == nil {
			item = 0.0
		}
		sides[i] = item
	}
	return sides
}

func isBound(raw any) bool {
	_, bound := pen.VarName(raw)
	return bound
}

// packPadding writes four raw sides in the narrowest form that is no
// narrower than the form the document already used.
func packPadding(sides [4]any, form int) any {
	same := func(a, b any) bool { return reflect.DeepEqual(a, b) }
	if form == 1 && same(sides[0], sides[1]) && same(sides[0], sides[2]) && same(sides[0], sides[3]) {
		return sides[0]
	}
	if form <= 2 && same(sides[0], sides[2]) && same(sides[1], sides[3]) {
		return []any{sides[0], sides[1]}
	}
	return []any{sides[0], sides[1], sides[2], sides[3]}
}

func paddingForm(raw any) int {
	if list, ok := raw.([]any); ok {
		return len(list)
	}
	return 1
}

// beginSpacingDrag starts dragging the grip under pt.
func (s *session) beginSpacingDrag(pt P) bool {
	h, ok := s.spacingHandleAt(pt)
	if !ok {
		return false
	}
	if h.disabled {
		s.status = "Unlink the token in the inspector to adjust this spacing"
		return true
	}
	e, _, _ := s.spacingFrame()
	d := &spaceDrag{path: s.pathOf(e), handle: h, startVal: h.value, startRaw: paddingSides(e.Node.Props["padding"]), form: paddingForm(e.Node.Props["padding"]), shown: h.value}
	s.ws.BeginGesture()
	s.drag = &gesture{kind: "spacing", start: s.toDoc(pt), last: s.toDoc(pt), space: d}
	return true
}

// applySpacingDrag sets the dragged padding or gap for the pointer at dp.
// Alt also moves the opposite padding side and Shift every side.
func (s *session) applySpacingDrag(g *gesture, dp P, mods ui.Modifiers) {
	d := g.space
	e := s.findPath(d.path)
	if e == nil {
		return
	}
	h := d.handle
	delta := dp.X - g.start.X
	if h.vertical {
		delta = dp.Y - g.start.Y
	}
	if !h.gap && (h.side == 1 || h.side == 2) {
		delta = -delta // the right and bottom bands grow towards the frame's centre
	}
	v := d.startVal + delta
	if appPrefs.SnapPixel {
		v = math.Round(v)
	} else {
		v = roundHalf(v)
	}
	v = max(v, 0)
	d.shown = v

	s.ws.EditSimple(map[bool]string{true: "Set gap", false: "Set padding"}[h.gap], func(*pen.Document) {
		if h.gap {
			s.setProp(e, "gap", v)
			return
		}
		sides := d.startRaw
		for i := range sides {
			affected := i == h.side || mods&ui.Alt != 0 && i == (h.side+2)%4 || mods&ui.Shift != 0
			if affected && !isBound(sides[i]) {
				sides[i] = v
			}
		}
		s.setProp(e, "padding", packPadding(sides, d.form))
	})
}

// cursor is the resize cursor of an enabled grip.
func (h spacingHandle) cursor() ui.Cursor {
	switch {
	case h.disabled:
		return ui.CursorDefault
	case h.vertical:
		return ui.CursorResizeNS
	}
	return ui.CursorResizeEW
}

// drawSpacingHandles paints the revealed zones, grips and the live value.
func (s *session) drawSpacingHandles(p *ui.Painter) {
	accent := ui.Hex("#087CFA")
	pt := s.hoverPt
	handles := s.spacingHandles(pt)
	for _, h := range handles {
		active := s.drag != nil && s.drag.space != nil && s.drag.space.handle.gap == h.gap && s.drag.space.handle.side == h.side
		hot := active || s.drag == nil && h.contains(pt)
		col, fill := accent, ui.RGBA(8, 124, 250, 0.07)
		if h.disabled {
			col, fill = ui.Hex("#8A8F98"), ui.RGBA(138, 143, 152, 0.07)
		}
		if hot {
			fill = ui.RGBA(8, 124, 250, 0.16)
			if h.disabled {
				fill = ui.RGBA(138, 143, 152, 0.16)
			}
		}
		p.Fill(h.zone, fill, 0)
		p.Fill(h.grip, col, 3)
		if hot {
			s.drawSpacingLabel(p, h, active, col)
		}
	}
}

func (s *session) drawSpacingLabel(p *ui.Painter, h spacingHandle, active bool, col ui.Color) {
	value := h.value
	if active {
		value = s.drag.space.shown
	}
	label := formatDistance(value)
	w := float32(len(label))*6.5 + 10
	pill := ui.Rect{X: h.grip.X + h.grip.W/2 - w/2, Y: h.grip.Y - 20, W: w, H: 16}
	if h.vertical && h.side == 0 {
		pill.Y = h.grip.Y + h.grip.H + 4
	}
	p.Fill(pill, col, 8)
	p.Text(pill.X+5, pill.Y+3, label, 11, ui.RGB(255, 255, 255))
}

// spacingSignature changes whenever the revealed handles or the hot one do,
// so the canvas redraws for the hover without a pointer-move per pixel.
func (s *session) spacingSignature() int {
	handles := s.spacingHandles(s.hoverPt)
	sig := len(handles)
	for i, h := range handles {
		if h.contains(s.hoverPt) {
			sig += (i + 1) << 8
		}
	}
	return sig
}
