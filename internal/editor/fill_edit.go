package editor

// fill_edit.go: editing the selected layer's fills on the canvas. The inspector
// picks one fill of a lone selected layer; when it is a gradient its geometry
// shows as draggable handles, and when the layer is in image crop mode the
// image's bounds show as a frame to move and scale. Each drag is one undo step.

import (
	"maquette/internal/mqt"
	"maquette/internal/render"
	"maquette/internal/session"
	"math"

	"github.com/egoist/mygo/ui"
)

// fillFocus is the fill the inspector is editing: an index into the layer's
// fill list.
type fillFocus struct {
	path  string
	index int
}

// fillGrab is how close, in screen pixels, a pointer must be to a handle.
const fillGrab = 7.0

// fillDrag is the state of a gradient handle or image crop drag.
type fillDrag struct {
	path      string
	index     int
	baseFill  any // the fill property when the drag began
	basePaint map[string]any
	kind      string // a mqt.Handle* kind, "crop-move" or "crop-scale"
	stop      int
	spec      mqt.GradientSpec
	rect      mqt.Rect // crop: the image's rectangle when the drag began
	corner    int
	grab      mqt.Pt
}

// fillFocusFor points the focus at e: its top-most fill, unless e is already
// the focused layer, which keeps the chosen fill.
func (cv *canvas) fillFocusFor(e *mqt.Expanded) {
	path := e.Path()
	n := len(mqt.FillList(e.Node.Props["fill"]))
	if cv.fillFocus.path != path {
		cv.fillFocus = fillFocus{path: path, index: max(0, n-1)}
		cv.crop.on = false
	}
	if cv.fillFocus.index >= n {
		cv.fillFocus.index = max(0, n-1)
	}
}

// activeFill is the focused fill of the lone selected layer, when it is a
// paint object that can be edited on the canvas.
func (cv *canvas) activeFill() (e *mqt.Expanded, index int, paint map[string]any, ok bool) {
	if cv.Tool != session.ToolSelect || len(cv.Sel) != 1 || cv.fillFocus.path != cv.Sel[0] {
		return nil, 0, nil, false
	}
	e = cv.FindPath(cv.Sel[0])
	if e == nil {
		return nil, 0, nil, false
	}
	list := mqt.FillList(e.Node.Props["fill"])
	index = cv.fillFocus.index
	if index < 0 || index >= len(list) {
		return nil, 0, nil, false
	}
	paint, ok = list[index].(map[string]any)
	return e, index, paint, ok && mqt.PaintEnabled(paint)
}

// fillFrame maps between a layer's box pixels and the screen, through the
// layer's own and its ancestors' rotation and flips.
type fillFrame struct {
	s     *canvas
	box   mqt.Rect
	chain xchain
}

func (cv *canvas) fillFrameOf(e *mqt.Expanded) (fillFrame, bool) {
	box, ok := cv.layout().Boxes[e]
	if !ok || box.W <= 0 || box.H <= 0 {
		return fillFrame{}, false
	}
	return fillFrame{s: cv, box: box, chain: cv.xchainOf(e)}, true
}

func (f fillFrame) screen(p mqt.Pt) P {
	return f.s.toScreen(f.chain.toDoc(P{f.box.X + p.X, f.box.Y + p.Y}))
}

func (f fillFrame) local(pt P) mqt.Pt {
	p := f.chain.toLayout(f.s.toDoc(pt))
	return mqt.Pt{X: p.X - f.box.X, Y: p.Y - f.box.Y}
}

type fillHandle struct {
	mqt.GradientHandle
	at P
}

type meshVertexHandle struct {
	index int
	at    P
	fixed bool // an edge vertex, which stays where it is
}

const fillDragMeshVertex = "mesh"

func (cv *canvas) gradientHandles() (handles []fillHandle, ok bool) {
	e, _, paint, ok := cv.activeFill()
	if !ok || cv.crop.active() || mqt.PaintType(paint) != mqt.PaintGradientType {
		return nil, false
	}
	frame, ok := cv.fillFrameOf(e)
	if !ok {
		return nil, false
	}
	spec := mqt.ReadGradient(paint)
	for _, h := range mqt.GradientHandles(spec, mqt.StopPositions(paint), frame.box.W, frame.box.H) {
		handles = append(handles, fillHandle{GradientHandle: h, at: frame.screen(h.At)})
	}
	return handles, true
}

// beginFillDrag starts dragging a gradient handle or the cropped image under
// the pointer, and reports whether it took the press.
func (cv *canvas) beginFillDrag(pt P) bool {
	e, index, paint, ok := cv.activeFill()
	if !ok {
		return false
	}
	frame, ok := cv.fillFrameOf(e)
	if !ok {
		return false
	}
	drag := &fillDrag{path: e.Path(), index: index, baseFill: mqt.CloneValue(e.Node.Props["fill"]), basePaint: mqt.CloneValue(paint).(map[string]any), grab: frame.local(pt)}
	switch {
	case cv.crop.active() && mqt.PaintType(paint) == mqt.PaintImageType:
		if !cv.beginCropDrag(drag, frame, paint, pt) {
			cv.crop.on = false // clicking away finishes the crop
			return false
		}
	case mqt.PaintType(paint) == mqt.PaintGradientType:
		if !cv.beginGradientDrag(drag, paint, pt) {
			return false
		}
	case mqt.PaintType(paint) == mqt.PaintMeshGradientType:
		if !cv.beginMeshDrag(drag, pt) {
			return false
		}
	default:
		return false
	}
	cv.WS.BeginGesture()
	cv.drag = &gesture{kind: gestFill, fill: drag, start: cv.toDoc(pt)}
	return true
}

func (cv *canvas) beginGradientDrag(drag *fillDrag, paint map[string]any, pt P) bool {
	handles, ok := cv.gradientHandles()
	if !ok {
		return false
	}
	drag.spec = mqt.ReadGradient(paint)
	// Stops come last so a stop on a line end moves the end, not the stop.
	for _, h := range handles {
		if h.Kind != mqt.HandleStop && withinGrab(h.at, pt) {
			drag.kind = h.Kind
			return true
		}
	}
	for _, h := range handles {
		if h.Kind == mqt.HandleStop && withinGrab(h.at, pt) {
			drag.kind, drag.stop = h.Kind, h.Index
			return true
		}
	}
	return false
}

func (cv *canvas) meshHandles() (handles []meshVertexHandle, ok bool) {
	e, _, paint, ok := cv.activeFill()
	if !ok || cv.crop.active() || mqt.PaintType(paint) != mqt.PaintMeshGradientType {
		return nil, false
	}
	frame, ok := cv.fillFrameOf(e)
	if !ok {
		return nil, false
	}
	spec := mqt.ReadMesh(paint)
	if !spec.Valid() {
		return nil, false
	}
	for i, v := range spec.Points {
		at := frame.screen(mqt.Pt{X: v.Pos.X * frame.box.W, Y: v.Pos.Y * frame.box.H})
		handles = append(handles, meshVertexHandle{index: i, at: at, fixed: spec.IsEdge(i)})
	}
	return handles, true
}

// beginMeshDrag picks the movable vertex under the pointer. Edge vertices stay
// where they are.
func (cv *canvas) beginMeshDrag(drag *fillDrag, pt P) bool {
	handles, ok := cv.meshHandles()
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

func (s *canvas) imageRect(e *mqt.Expanded, paint map[string]any, box mqt.Rect) (mqt.Rect, bool) {
	rect, _, ok := s.imageRectAndBitmap(e, paint, box)
	return rect, ok
}

func (s *canvas) imageRectAndBitmap(e *mqt.Expanded, paint map[string]any, box mqt.Rect) (mqt.Rect, *ui.Bitmap, bool) {
	url, err := s.Doc.ImageURI(paint["url"], s.Doc.ThemeAt(e))
	if err != nil {
		return mqt.Rect{}, nil, false
	}
	img := s.Images().Get(s.Doc, url)
	if img == nil {
		return mqt.Rect{}, nil, false
	}
	iw, ih := img.Size()
	mode, _ := paint["mode"].(string)
	return mqt.ImageRect(mode, float64(iw), float64(ih), box.W, box.H, mqt.ReadCrop(paint["transform"])), img, true
}

// cropCorners are the image frame's corners on the screen, clockwise from the
// top-left.
func cropCorners(frame fillFrame, r mqt.Rect) [4]P {
	return [4]P{
		frame.screen(mqt.Pt{X: r.X, Y: r.Y}), frame.screen(mqt.Pt{X: r.X + r.W, Y: r.Y}),
		frame.screen(mqt.Pt{X: r.X + r.W, Y: r.Y + r.H}), frame.screen(mqt.Pt{X: r.X, Y: r.Y + r.H}),
	}
}

// cropView is the image frame of the layer in crop mode, on the screen. ghost
// is the whole image and where it is, set when the layer is drawn upright.
type cropView struct {
	corners [4]P
	ghost   *ui.Bitmap
	node    ui.Rect
}

func (cv *canvas) cropFrame() (cropView, bool) {
	e, _, paint, ok := cv.activeFill()
	if !ok || !cv.crop.active() || mqt.PaintType(paint) != mqt.PaintImageType {
		return cropView{}, false
	}
	frame, ok := cv.fillFrameOf(e)
	if !ok {
		return cropView{}, false
	}
	rect, img, ok := cv.imageRectAndBitmap(e, paint, frame.box)
	if !ok {
		return cropView{}, false
	}
	view := cropView{corners: cropCorners(frame, rect)}
	if frame.chain.identity() {
		view.ghost = img
		view.node = cv.scrRect(frame.box)
	}
	return view, true
}

func (s *canvas) beginCropDrag(drag *fillDrag, frame fillFrame, paint map[string]any, pt P) bool {
	e := s.FindPath(drag.path)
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
func (cv *canvas) applyFillDrag(d *fillDrag, pt P) {
	e := cv.FindPath(d.path)
	if e == nil {
		return
	}
	frame, ok := cv.fillFrameOf(e)
	if !ok {
		return
	}
	local := frame.local(pt)
	paint := mqt.CloneValue(d.basePaint).(map[string]any)
	switch d.kind {
	case "crop-move", "crop-scale":
		cropPaint(d, paint, frame.box, local)
	case fillDragMeshVertex:
		mqt.SetMeshPoint(paint, d.stop, mqt.Pt{X: local.X / frame.box.W, Y: local.Y / frame.box.H})
	case mqt.HandleStop:
		stops, _ := paint["colors"].([]any)
		if stop, ok := stops[d.stop].(map[string]any); ok {
			stop["position"] = mqt.GradientStopAt(d.spec, local, frame.box.W, frame.box.H)
		}
	default:
		mqt.WriteGradient(paint, mqt.DragGradientHandle(d.spec, d.kind, local, frame.box.W, frame.box.H))
	}
	cv.WS.EditSimple("Edit fill", func(*mqt.Document) {
		cv.setProp(e, "fill", mqt.ReplaceFill(d.baseFill, d.index, paint))
	})
}

// cropPaint moves or scales the image to the pointer and stores the matching
// crop transform on the paint.
func cropPaint(d *fillDrag, paint map[string]any, box mqt.Rect, local mqt.Pt) {
	r := d.rect
	if d.kind == "crop-move" {
		r.X += local.X - d.grab.X
		r.Y += local.Y - d.grab.Y
	} else {
		r = mqt.ScaleImageRect(r, d.corner, local)
	}
	if mode, _ := paint["mode"].(string); mode == "cover" || mode == "" {
		r = mqt.ConstrainCover(r, box.W, box.H)
	}
	paint["transform"] = mqt.CropForImageRect(r, box.W, box.H).Value()
}

func (s *canvas) setFill(e *mqt.Expanded, label string, fill any) {
	s.setListProp(e, "fill", label, fill)
}

// setListProp writes a layer's list property (`fill` or `effect`) as one undo
// step. An emptied list is removed, or set to an empty list on an instance,
// where removing the key would show the component's list again.
func (s *canvas) setListProp(e *mqt.Expanded, key, label string, list any) {
	if list == nil {
		if ref, _ := s.RefOwner(e); ref != nil {
			list = []any{}
		}
	}
	if err := s.editProps(label, e, func() { s.setProp(e, key, list) }); err != nil {
		s.Status = err.Error()
	}
}

func (cv *canvas) drawFillChrome(p *ui.Painter) {
	if view, ok := cv.cropFrame(); ok {
		cv.drawCropFrame(p, view)
		return
	}
	if handles, ok := cv.meshHandles(); ok {
		cv.drawMeshChrome(p, handles)
		return
	}
	handles, ok := cv.gradientHandles()
	if !ok {
		return
	}
	e, _, paint, _ := cv.activeFill()
	accent, white := ui.Hex("#087CFA"), ui.RGB(255, 255, 255)
	frame, _ := cv.fillFrameOf(e)
	spec := mqt.ReadGradient(paint)
	byKind := map[string]P{}
	for _, h := range handles {
		if h.Kind != mqt.HandleStop {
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
		cv.drawEllipse(p, frame, spec)
		line(byKind[mqt.HandleCenter], byKind[mqt.HandleRadiusX])
		line(byKind[mqt.HandleCenter], byKind[mqt.HandleRadiusY])
	case "angular":
		line(byKind[mqt.HandleCenter], byKind[mqt.HandleAngle])
	default:
		line(byKind[mqt.HandleStart], byKind[mqt.HandleEnd])
	}
	dot := func(at P, r float32, fill ui.Color) {
		rc := ui.Rect{X: float32(at.X) - r, Y: float32(at.Y) - r, W: 2 * r, H: 2 * r}
		p.Fill(rc, white, r)
		p.Fill(insetRect(rc, 1.5), fill, r)
		p.Stroke(rc, accent, r, 1)
	}
	stops, _ := paint["colors"].([]any)
	theme := cv.Doc.ThemeAt(e)
	for _, h := range handles {
		if h.Kind != mqt.HandleStop {
			dot(h.at, 6, white)
			continue
		}
		stop, _ := stops[h.Index].(map[string]any)
		c, _ := render.EvalColor(cv.Doc, stop["color"], theme)
		dot(h.at, 5, c)
	}
}

// drawMeshChrome draws the mesh's grid lines and its vertices, the movable ones
// filled with their colour.
func (cv *canvas) drawMeshChrome(p *ui.Painter, handles []meshVertexHandle) {
	e, _, paint, _ := cv.activeFill()
	spec := mqt.ReadMesh(paint)
	colors := mqt.MeshColors(paint, spec)
	accent, white := ui.Hex("#087CFA"), ui.RGB(255, 255, 255)
	at := func(col, row int) [2]float32 {
		h := handles[row*spec.Columns+col].at
		return [2]float32{float32(h.X), float32(h.Y)}
	}
	for row := range spec.Rows {
		for col := range spec.Columns {
			for _, next := range [][2]int{{col + 1, row}, {col, row + 1}} {
				if next[0] < spec.Columns && next[1] < spec.Rows {
					line := [][2]float32{at(col, row), at(next[0], next[1])}
					p.StrokePolyline(line, 3, ui.RGBA(255, 255, 255, 0.6))
					p.StrokePolyline(line, 1, ui.RGBA(8, 124, 250, 0.8))
				}
			}
		}
	}
	theme := cv.Doc.ThemeAt(e)
	for _, h := range handles {
		c, _ := render.EvalColor(cv.Doc, colors[h.index], theme)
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

func (s *canvas) drawEllipse(p *ui.Painter, frame fillFrame, spec mqt.GradientSpec) {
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
func (s *canvas) drawCropFrame(p *ui.Painter, view cropView) {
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
	for i := range 5 {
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

func insetRect(r ui.Rect, d float32) ui.Rect {
	return ui.Rect{X: r.X + d, Y: r.Y + d, W: r.W - 2*d, H: r.H - 2*d}
}
