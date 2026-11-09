package editor

// fill_edit.go: editing the selected layer's fills on the canvas. The inspector
// picks one fill of a lone selected layer; when it is a gradient its geometry
// shows as draggable handles, and when the layer is in image crop mode the
// image's bounds show as a frame to move and scale. Each drag is one undo step.

import (
	"math"

	"github.com/egoist/mygo/ui"

	"penpoc/internal/pen"
)

// fillFocus is the fill the inspector is editing: an index into the layer's
// fill list, and whether its image is being cropped.
type fillFocus struct {
	path  string
	index int
	crop  bool
}

// fillGrab is how close, in screen pixels, a pointer must be to a handle.
const fillGrab = 7.0

// fillDrag is the state of a gradient handle or image crop drag.
type fillDrag struct {
	path      string
	index     int
	baseFill  any // the fill property when the drag began
	basePaint map[string]any
	kind      string // a pen.Handle* kind, "crop-move" or "crop-scale"
	stop      int
	spec      pen.GradientSpec
	rect      pen.Rect // crop: the image's rectangle when the drag began
	corner    int
	grab      pen.Pt
}

// fillFocusFor points the focus at e: its top-most fill, unless e is already
// the focused layer, which keeps the chosen fill.
func (s *session) fillFocusFor(e *pen.Expanded) {
	path := s.pathOf(e)
	n := len(pen.FillList(e.Node.Props["fill"]))
	if s.fillFocus.path != path {
		s.fillFocus = fillFocus{path: path, index: max(0, n-1)}
	}
	if s.fillFocus.index >= n {
		s.fillFocus.index = max(0, n-1)
	}
}

// activeFill is the focused fill of the lone selected layer, when it is a
// paint object that can be edited on the canvas.
func (s *session) activeFill() (e *pen.Expanded, index int, paint map[string]any, ok bool) {
	if s.tool != toolSelect || len(s.sel) != 1 || s.fillFocus.path != s.sel[0] {
		return nil, 0, nil, false
	}
	e = s.byPath[s.sel[0]]
	if e == nil {
		return nil, 0, nil, false
	}
	list := pen.FillList(e.Node.Props["fill"])
	index = s.fillFocus.index
	if index < 0 || index >= len(list) {
		return nil, 0, nil, false
	}
	paint, ok = list[index].(map[string]any)
	return e, index, paint, ok && pen.PaintEnabled(paint)
}

// fillFrame maps between a layer's box pixels and the screen, through the
// layer's own and its ancestors' rotation and flips.
type fillFrame struct {
	s     *session
	box   pen.Rect
	chain xchain
}

func (s *session) fillFrameOf(e *pen.Expanded) (fillFrame, bool) {
	box, ok := s.boxes[e]
	if !ok || box.W <= 0 || box.H <= 0 {
		return fillFrame{}, false
	}
	return fillFrame{s: s, box: box, chain: s.xchainOf(e)}, true
}

func (f fillFrame) screen(p pen.Pt) P {
	return f.s.toScreen(f.chain.toDoc(P{f.box.X + p.X, f.box.Y + p.Y}))
}

func (f fillFrame) local(pt P) pen.Pt {
	p := f.chain.toLayout(f.s.toDoc(pt))
	return pen.Pt{X: p.X - f.box.X, Y: p.Y - f.box.Y}
}

// fillHandle is a gradient handle placed on the screen.
type fillHandle struct {
	pen.GradientHandle
	at P
}

// meshVertexHandle is a mesh gradient vertex placed on the screen.
type meshVertexHandle struct {
	index int
	at    P
	fixed bool // an edge vertex, which stays where it is
}

// fillDragMeshVertex is the fillDrag kind of a mesh vertex.
const fillDragMeshVertex = "mesh"

// gradientHandles are the focused gradient's handles on the screen.
func (s *session) gradientHandles() (handles []fillHandle, ok bool) {
	e, _, paint, ok := s.activeFill()
	if !ok || s.fillFocus.crop || pen.PaintType(paint) != pen.PaintGradientType {
		return nil, false
	}
	frame, ok := s.fillFrameOf(e)
	if !ok {
		return nil, false
	}
	spec := pen.ReadGradient(paint)
	for _, h := range pen.GradientHandles(spec, pen.StopPositions(paint), frame.box.W, frame.box.H) {
		handles = append(handles, fillHandle{GradientHandle: h, at: frame.screen(h.At)})
	}
	return handles, true
}

// beginFillDrag starts dragging a gradient handle or the cropped image under
// the pointer, and reports whether it took the press.
func (s *session) beginFillDrag(pt P) bool {
	e, index, paint, ok := s.activeFill()
	if !ok {
		return false
	}
	frame, ok := s.fillFrameOf(e)
	if !ok {
		return false
	}
	drag := &fillDrag{path: s.pathOf(e), index: index, baseFill: pen.CloneValue(e.Node.Props["fill"]), basePaint: pen.CloneValue(paint).(map[string]any), grab: frame.local(pt)}
	switch {
	case s.fillFocus.crop && pen.PaintType(paint) == pen.PaintImageType:
		if !s.beginCropDrag(drag, frame, paint, pt) {
			s.fillFocus.crop = false // clicking away finishes the crop
			return false
		}
	case pen.PaintType(paint) == pen.PaintGradientType:
		if !s.beginGradientDrag(drag, paint, pt) {
			return false
		}
	case pen.PaintType(paint) == pen.PaintMeshGradientType:
		if !s.beginMeshDrag(drag, pt) {
			return false
		}
	default:
		return false
	}
	s.ws.BeginGesture()
	s.drag = &gesture{kind: "fill", fill: drag, start: s.toDoc(pt)}
	return true
}

func (s *session) beginGradientDrag(drag *fillDrag, paint map[string]any, pt P) bool {
	handles, ok := s.gradientHandles()
	if !ok {
		return false
	}
	drag.spec = pen.ReadGradient(paint)
	// Stops come last so a stop on a line end moves the end, not the stop.
	for _, h := range handles {
		if h.Kind != pen.HandleStop && withinGrab(h.at, pt) {
			drag.kind = h.Kind
			return true
		}
	}
	for _, h := range handles {
		if h.Kind == pen.HandleStop && withinGrab(h.at, pt) {
			drag.kind, drag.stop = h.Kind, h.Index
			return true
		}
	}
	return false
}

// meshHandles are the focused mesh gradient's vertices on the screen.
func (s *session) meshHandles() (handles []meshVertexHandle, ok bool) {
	e, _, paint, ok := s.activeFill()
	if !ok || s.fillFocus.crop || pen.PaintType(paint) != pen.PaintMeshGradientType {
		return nil, false
	}
	frame, ok := s.fillFrameOf(e)
	if !ok {
		return nil, false
	}
	spec := pen.ReadMesh(paint)
	if !spec.Valid() {
		return nil, false
	}
	for i, v := range spec.Points {
		at := frame.screen(pen.Pt{X: v.Pos.X * frame.box.W, Y: v.Pos.Y * frame.box.H})
		handles = append(handles, meshVertexHandle{index: i, at: at, fixed: spec.IsEdge(i)})
	}
	return handles, true
}

// beginMeshDrag picks the movable vertex under the pointer. Edge vertices stay
// where they are.
func (s *session) beginMeshDrag(drag *fillDrag, pt P) bool {
	handles, ok := s.meshHandles()
	if !ok {
		return false
	}
	for _, h := range handles {
		if !h.fixed && withinGrab(h.at, pt) {
			drag.kind, drag.stop = fillDragMeshVertex, h.index
			return true
		}
	}
	return false
}

func withinGrab(a, b P) bool { return math.Hypot(a.X-b.X, a.Y-b.Y) <= fillGrab }

// imageRect is where an image paint's whole image sits in the layer's box.
func (s *session) imageRect(e *pen.Expanded, paint map[string]any, box pen.Rect) (pen.Rect, bool) {
	rect, _, ok := s.imageRectAndBitmap(e, paint, box)
	return rect, ok
}

func (s *session) imageRectAndBitmap(e *pen.Expanded, paint map[string]any, box pen.Rect) (pen.Rect, *ui.Bitmap, bool) {
	url, err := s.doc.ImageURI(paint["url"], s.themeOf(e))
	if err != nil {
		return pen.Rect{}, nil, false
	}
	img := s.images.Get(s.doc, url)
	if img == nil {
		return pen.Rect{}, nil, false
	}
	iw, ih := img.Size()
	mode, _ := paint["mode"].(string)
	return pen.ImageRect(mode, float64(iw), float64(ih), box.W, box.H, pen.ReadCrop(paint["transform"])), img, true
}

// cropCorners are the image frame's corners on the screen, clockwise from the
// top-left.
func cropCorners(frame fillFrame, r pen.Rect) [4]P {
	return [4]P{
		frame.screen(pen.Pt{X: r.X, Y: r.Y}), frame.screen(pen.Pt{X: r.X + r.W, Y: r.Y}),
		frame.screen(pen.Pt{X: r.X + r.W, Y: r.Y + r.H}), frame.screen(pen.Pt{X: r.X, Y: r.Y + r.H}),
	}
}

// cropView is the image frame of the layer in crop mode, on the screen. ghost
// is the whole image and where it is, set when the layer is drawn upright.
type cropView struct {
	corners [4]P
	ghost   *ui.Bitmap
	node    ui.Rect // the layer's box on the screen
}

func (s *session) cropFrame() (cropView, bool) {
	e, _, paint, ok := s.activeFill()
	if !ok || !s.fillFocus.crop || pen.PaintType(paint) != pen.PaintImageType {
		return cropView{}, false
	}
	frame, ok := s.fillFrameOf(e)
	if !ok {
		return cropView{}, false
	}
	rect, img, ok := s.imageRectAndBitmap(e, paint, frame.box)
	if !ok {
		return cropView{}, false
	}
	view := cropView{corners: cropCorners(frame, rect)}
	if frame.chain.identity() {
		view.ghost = img
		view.node = s.scrRect(frame.box)
	}
	return view, true
}

func (s *session) beginCropDrag(drag *fillDrag, frame fillFrame, paint map[string]any, pt P) bool {
	e := s.byPath[drag.path]
	rect, ok := s.imageRect(e, paint, frame.box)
	if !ok {
		return false
	}
	drag.rect = rect
	for i, c := range cropCorners(frame, rect) {
		if withinGrab(c, pt) {
			drag.kind, drag.corner = "crop-scale", i
			return true
		}
	}
	r := rect
	if g := drag.grab; g.X >= r.X && g.X <= r.X+r.W && g.Y >= r.Y && g.Y <= r.Y+r.H {
		drag.kind = "crop-move"
		return true
	}
	return false
}

// applyFillDrag moves the dragged handle or image to the pointer, writing the
// fill into the open gesture.
func (s *session) applyFillDrag(d *fillDrag, pt P) {
	e := s.byPath[d.path]
	if e == nil {
		return
	}
	frame, ok := s.fillFrameOf(e)
	if !ok {
		return
	}
	local := frame.local(pt)
	paint := pen.CloneValue(d.basePaint).(map[string]any)
	switch d.kind {
	case "crop-move", "crop-scale":
		cropPaint(d, paint, frame.box, local)
	case fillDragMeshVertex:
		pen.SetMeshPoint(paint, d.stop, pen.Pt{X: local.X / frame.box.W, Y: local.Y / frame.box.H})
	case pen.HandleStop:
		stops, _ := paint["colors"].([]any)
		if stop, ok := stops[d.stop].(map[string]any); ok {
			stop["position"] = pen.GradientStopAt(d.spec, local, frame.box.W, frame.box.H)
		}
	default:
		pen.WriteGradient(paint, pen.DragGradientHandle(d.spec, d.kind, local, frame.box.W, frame.box.H))
	}
	s.ws.EditSimple("Edit fill", func(*pen.Document) {
		s.setProp(e, "fill", pen.ReplaceFill(d.baseFill, d.index, paint))
	})
}

// cropPaint moves or scales the image to the pointer and stores the matching
// crop transform on the paint.
func cropPaint(d *fillDrag, paint map[string]any, box pen.Rect, local pen.Pt) {
	r := d.rect
	if d.kind == "crop-move" {
		r.X += local.X - d.grab.X
		r.Y += local.Y - d.grab.Y
	} else {
		r = pen.ScaleImageRect(r, d.corner, local)
	}
	if mode, _ := paint["mode"].(string); mode == "cover" || mode == "" {
		r = pen.ConstrainCover(r, box.W, box.H)
	}
	paint["transform"] = pen.CropForImageRect(r, box.W, box.H).Value()
}

// setFill writes a layer's fill value as one undo step.
func (s *session) setFill(e *pen.Expanded, label string, fill any) {
	s.setListProp(e, "fill", label, fill)
}

// setListProp writes a layer's list property (`fill` or `effect`) as one undo
// step. An emptied list is removed, or set to an empty list on an instance,
// where removing the key would show the component's list again.
func (s *session) setListProp(e *pen.Expanded, key, label string, list any) {
	if list == nil {
		if ref, _ := s.refOwner(e); ref != nil {
			list = []any{}
		}
	}
	s.ws.EditSimple(label, func(*pen.Document) { s.setProp(e, key, list) })
}

// drawFillChrome paints the focused fill's gradient handles or image frame.
func (s *session) drawFillChrome(p *ui.Painter) {
	if view, ok := s.cropFrame(); ok {
		s.drawCropFrame(p, view)
		return
	}
	if handles, ok := s.meshHandles(); ok {
		s.drawMeshChrome(p, handles)
		return
	}
	handles, ok := s.gradientHandles()
	if !ok {
		return
	}
	e, _, paint, _ := s.activeFill()
	accent, white := ui.Hex("#087CFA"), ui.RGB(255, 255, 255)
	frame, _ := s.fillFrameOf(e)
	spec := pen.ReadGradient(paint)
	byKind := map[string]P{}
	for _, h := range handles {
		if h.Kind != pen.HandleStop {
			byKind[h.Kind] = h.at
		}
	}
	line := func(a, b P) {
		points := [][2]float32{{float32(a.X), float32(a.Y)}, {float32(b.X), float32(b.Y)}}
		p.StrokePolyline(points, 3, ui.RGBA(255, 255, 255, 0.9))
		p.StrokePolyline(points, 1, accent)
	}
	switch spec.Type {
	case "radial":
		s.drawEllipse(p, frame, spec)
		line(byKind[pen.HandleCenter], byKind[pen.HandleRadiusX])
		line(byKind[pen.HandleCenter], byKind[pen.HandleRadiusY])
	case "angular":
		line(byKind[pen.HandleCenter], byKind[pen.HandleAngle])
	default:
		line(byKind[pen.HandleStart], byKind[pen.HandleEnd])
	}
	dot := func(at P, r float32, fill ui.Color) {
		rc := ui.Rect{X: float32(at.X) - r, Y: float32(at.Y) - r, W: 2 * r, H: 2 * r}
		p.Fill(rc, white, r)
		p.Fill(insetRect(rc, 1.5), fill, r)
		p.Stroke(rc, accent, r, 1)
	}
	stops, _ := paint["colors"].([]any)
	theme := s.themeOf(e)
	for _, h := range handles {
		if h.Kind != pen.HandleStop {
			dot(h.at, 6, white)
			continue
		}
		stop, _ := stops[h.Index].(map[string]any)
		c, _ := evalColor(s.doc, stop["color"], theme)
		dot(h.at, 5, c)
	}
}

// drawMeshChrome draws the mesh's grid lines and its vertices, the movable ones
// filled with their colour.
func (s *session) drawMeshChrome(p *ui.Painter, handles []meshVertexHandle) {
	e, _, paint, _ := s.activeFill()
	spec := pen.ReadMesh(paint)
	colors := pen.MeshColors(paint, spec)
	accent, white := ui.Hex("#087CFA"), ui.RGB(255, 255, 255)
	at := func(col, row int) [2]float32 {
		h := handles[row*spec.Columns+col].at
		return [2]float32{float32(h.X), float32(h.Y)}
	}
	for row := 0; row < spec.Rows; row++ {
		for col := 0; col < spec.Columns; col++ {
			for _, next := range [][2]int{{col + 1, row}, {col, row + 1}} {
				if next[0] < spec.Columns && next[1] < spec.Rows {
					line := [][2]float32{at(col, row), at(next[0], next[1])}
					p.StrokePolyline(line, 3, ui.RGBA(255, 255, 255, 0.6))
					p.StrokePolyline(line, 1, ui.RGBA(8, 124, 250, 0.8))
				}
			}
		}
	}
	theme := s.themeOf(e)
	for _, h := range handles {
		c, _ := evalColor(s.doc, colors[h.index], theme)
		r := float32(5)
		rc := ui.Rect{X: float32(h.at.X) - r, Y: float32(h.at.Y) - r, W: 2 * r, H: 2 * r}
		p.Fill(rc, white, r)
		if h.fixed {
			p.Fill(insetRect(rc, 1.5), c, r)
			p.Stroke(rc, ui.RGBA(8, 124, 250, 0.6), r, 1)
			continue
		}
		p.Fill(insetRect(rc, 1.5), c, r)
		p.Stroke(rc, accent, r, 1.5)
	}
}

// drawEllipse outlines a radial gradient's ellipse.
func (s *session) drawEllipse(p *ui.Painter, frame fillFrame, spec pen.GradientSpec) {
	const steps = 48
	points := make([][2]float32, 0, steps+1)
	for i := 0; i <= steps; i++ {
		at := frame.screen(spec.EllipsePoint(2*math.Pi*float64(i)/steps, frame.box.W, frame.box.H))
		points = append(points, [2]float32{float32(at.X), float32(at.Y)})
	}
	p.StrokePolyline(points, 1, ui.RGBA(8, 124, 250, 0.7))
}

// drawCropFrame outlines the image and, upright, shows the part of it that the
// layer hides faintly beside the layer.
func (s *session) drawCropFrame(p *ui.Painter, view cropView) {
	accent := ui.Hex("#087CFA")
	corners := view.corners
	if view.ghost != nil {
		whole := ui.Rect{X: float32(corners[0].X), Y: float32(corners[0].Y), W: float32(corners[2].X - corners[0].X), H: float32(corners[2].Y - corners[0].Y)}
		n := view.node
		// the four strips of the image outside the layer's box
		for _, strip := range []ui.Rect{
			{X: whole.X, Y: whole.Y, W: whole.W, H: n.Y - whole.Y},
			{X: whole.X, Y: n.Y + n.H, W: whole.W, H: whole.Y + whole.H - n.Y - n.H},
			{X: whole.X, Y: n.Y, W: n.X - whole.X, H: n.H},
			{X: n.X + n.W, Y: n.Y, W: whole.X + whole.W - n.X - n.W, H: n.H},
		} {
			if strip.W > 0 && strip.H > 0 {
				p.Clip(strip, 0, func() {
					p.ImageRegion(view.ghost, ui.Rect{}, whole, ui.ImageOptions{Tint: ui.RGBA(255, 255, 255, 0.4)})
				})
			}
		}
	}
	outline := make([][2]float32, 0, 5)
	for i := 0; i < 5; i++ {
		c := corners[i%4]
		outline = append(outline, [2]float32{float32(c.X), float32(c.Y)})
	}
	p.StrokePolyline(outline, 3, ui.RGBA(255, 255, 255, 0.9))
	p.StrokePolyline(outline, 1.5, accent)
	for _, c := range corners {
		rc := ui.Rect{X: float32(c.X) - 4.5, Y: float32(c.Y) - 4.5, W: 9, H: 9}
		p.Fill(rc, ui.RGB(255, 255, 255), 1)
		p.Stroke(rc, accent, 1, 1.5)
	}
}
