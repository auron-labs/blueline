package editor

// fill_edit.go: editing the selected layer's fills on the canvas. The inspector
// picks one fill of a lone selected layer; when it is a gradient its geometry
// shows as draggable handles, and when the layer is in image crop mode the
// image's bounds show as a frame to move and scale. Each drag is one undo step.

import (
	"blueline/internal/ble"
	"blueline/internal/render"
	"blueline/internal/session"
	"math"

	"github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

// listFocus is the entry of a layer's fill or effect list the inspector is
// editing.
type listFocus struct {
	path  string
	index int
}

// follow points the focus at the layer at path, whose list has n entries:
// at first when it is a different layer, and kept within the list. It
// reports whether the layer changed.
func (f *listFocus) follow(path string, n, first int) bool {
	changed := f.path != path
	if changed {
		*f = listFocus{path: path, index: first}
	}
	if f.index >= n {
		f.index = max(0, n-1)
	}
	return changed
}

// removing keeps the focus on the same entry as entry i of n is removed.
func (f *listFocus) removing(i, n int) {
	if i < f.index {
		f.index--
	}
	f.index = max(0, min(f.index, n-2))
}

// entryAt is entry i of a fill or effect list, or nil past its end.
func entryAt(list []any, i int) any {
	if i >= len(list) {
		return nil
	}
	return list[i]
}

// fillGrab is how close, in screen pixels, a pointer must be to a handle.
const fillGrab = 7.0

// fillDrag is the state of a gradient handle or image crop drag.
type fillDrag struct {
	path      string
	index     int
	baseFill  any // the fill property when the drag began
	basePaint map[string]any
	kind      string // a ble.Handle* kind, "crop-move" or "crop-scale"
	stop      int
	spec      ble.GradientSpec
	rect      ble.Rect // crop: the image's rectangle when the drag began
	corner    int
	grab      ble.Point
}

// fillFocusFor points the focus at e: its top-most fill, unless e is already
// the focused layer, which keeps the chosen fill.
func (cv *canvas) fillFocusFor(e *ble.Expanded) {
	n := len(ble.FillList(e.Node.Value("fill")))
	if cv.fillFocus.follow(e.Path(), n, max(0, n-1)) {
		cv.crop.on = false
	}
}

// activeFill is the focused fill of the lone selected layer, when it is a
// paint object that can be edited on the canvas.
func (cv *canvas) activeFill() (e *ble.Expanded, index int, paint map[string]any, ok bool) {
	if cv.Tool != session.ToolSelect || len(cv.Sel) != 1 || cv.fillFocus.path != cv.Sel[0] {
		return nil, 0, nil, false
	}
	e = cv.FindPath(cv.Sel[0])
	if e == nil {
		return nil, 0, nil, false
	}
	list := ble.FillList(e.Node.Value("fill"))
	index = cv.fillFocus.index
	if index < 0 || index >= len(list) {
		return nil, 0, nil, false
	}
	paint, ok = list[index].(map[string]any)
	return e, index, paint, ok && ble.PaintEnabled(paint)
}

// fillFrame maps between a layer's box pixels and the screen, through the
// layer's own and its ancestors' rotation and flips.
type fillFrame struct {
	s     *canvas
	box   ble.Rect
	chain ble.Chain
}

func (cv *canvas) fillFrameOf(e *ble.Expanded) (fillFrame, bool) {
	box, ok := cv.layout().Boxes[e]
	if !ok || box.W <= 0 || box.H <= 0 {
		return fillFrame{}, false
	}
	return fillFrame{s: cv, box: box, chain: cv.chainOf(e)}, true
}

func (f fillFrame) screen(p ble.Point) ble.Point {
	return f.s.toScreen(f.chain.ToDoc(ble.Point{X: f.box.X + p.X, Y: f.box.Y + p.Y}))
}

func (f fillFrame) local(pt ble.Point) ble.Point {
	p := f.chain.ToLayout(f.s.toDoc(pt))
	return ble.Point{X: p.X - f.box.X, Y: p.Y - f.box.Y}
}

type fillHandle struct {
	ble.GradientHandle
	at ble.Point
}

type meshVertexHandle struct {
	index int
	at    ble.Point
	fixed bool // an edge vertex, which stays where it is
}

const fillDragMeshVertex = "mesh"

func (cv *canvas) gradientHandles() (handles []fillHandle, ok bool) {
	e, _, paint, ok := cv.activeFill()
	if !ok || cv.crop.active() || ble.PaintType(paint) != ble.PaintGradientType {
		return nil, false
	}
	frame, ok := cv.fillFrameOf(e)
	if !ok {
		return nil, false
	}
	spec := ble.ReadGradient(paint)
	for _, h := range ble.GradientHandles(spec, ble.StopPositions(paint), frame.box.W, frame.box.H) {
		handles = append(handles, fillHandle{GradientHandle: h, at: frame.screen(h.At)})
	}
	return handles, true
}

// beginFillDrag starts dragging a gradient handle or the cropped image under
// the pointer, and reports whether it took the press.
func (cv *canvas) beginFillDrag(pt ble.Point) bool {
	e, index, paint, ok := cv.activeFill()
	if !ok {
		return false
	}
	frame, ok := cv.fillFrameOf(e)
	if !ok {
		return false
	}
	drag := &fillDrag{path: e.Path(), index: index, baseFill: ble.CloneValue(e.Node.Value("fill")), basePaint: ble.CloneValue(paint).(map[string]any), grab: frame.local(pt)}
	switch {
	case cv.crop.active() && ble.PaintType(paint) == ble.PaintImageType:
		if !cv.beginCropDrag(drag, frame, paint, pt) {
			cv.crop.on = false // clicking away finishes the crop
			return false
		}
	case ble.PaintType(paint) == ble.PaintGradientType:
		if !cv.beginGradientDrag(drag, paint, pt) {
			return false
		}
	case ble.PaintType(paint) == ble.PaintMeshGradientType:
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

func (cv *canvas) beginGradientDrag(drag *fillDrag, paint map[string]any, pt ble.Point) bool {
	handles, ok := cv.gradientHandles()
	if !ok {
		return false
	}
	drag.spec = ble.ReadGradient(paint)
	// Stops come last so a stop on a line end moves the end, not the stop.
	for _, h := range handles {
		if h.Kind != ble.HandleStop && withinGrab(h.at, pt) {
			drag.kind = h.Kind
			return true
		}
	}
	for _, h := range handles {
		if h.Kind == ble.HandleStop && withinGrab(h.at, pt) {
			drag.kind, drag.stop = h.Kind, h.Index
			return true
		}
	}
	return false
}

func (cv *canvas) meshHandles() (handles []meshVertexHandle, ok bool) {
	e, _, paint, ok := cv.activeFill()
	if !ok || cv.crop.active() || ble.PaintType(paint) != ble.PaintMeshGradientType {
		return nil, false
	}
	frame, ok := cv.fillFrameOf(e)
	if !ok {
		return nil, false
	}
	spec := ble.ReadMesh(paint)
	if !spec.Valid() {
		return nil, false
	}
	for i, v := range spec.Points {
		at := frame.screen(ble.Point{X: v.Pos.X * frame.box.W, Y: v.Pos.Y * frame.box.H})
		handles = append(handles, meshVertexHandle{index: i, at: at, fixed: spec.IsEdge(i)})
	}
	return handles, true
}

// beginMeshDrag picks the movable vertex under the pointer. Edge vertices stay
// where they are.
func (cv *canvas) beginMeshDrag(drag *fillDrag, pt ble.Point) bool {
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

func withinGrab(a, b ble.Point) bool { return a.Dist(b) <= fillGrab }

func (cv *canvas) imageRect(e *ble.Expanded, paint map[string]any, box ble.Rect) (ble.Rect, bool) {
	rect, _, ok := cv.imageRectAndBitmap(e, paint, box)
	return rect, ok
}

func (cv *canvas) imageRectAndBitmap(e *ble.Expanded, paint map[string]any, box ble.Rect) (ble.Rect, *ui.Bitmap, bool) {
	url, err := cv.Doc.ImageURI(paint["url"], cv.Doc.ThemeAt(e))
	if err != nil {
		return ble.Rect{}, nil, false
	}
	img := cv.Images().Get(cv.Doc, url)
	if img == nil {
		return ble.Rect{}, nil, false
	}
	iw, ih := img.Size()
	mode, _ := paint["mode"].(string)
	return ble.ImageRect(mode, float64(iw), float64(ih), box.W, box.H, ble.ReadCrop(paint["transform"])), img, true
}

// cropCorners are the image frame'cv corners on the screen, clockwise from the
// top-left.
func cropCorners(frame fillFrame, r ble.Rect) [4]ble.Point {
	return [4]ble.Point{
		frame.screen(ble.Point{X: r.X, Y: r.Y}), frame.screen(ble.Point{X: r.X + r.W, Y: r.Y}),
		frame.screen(ble.Point{X: r.X + r.W, Y: r.Y + r.H}), frame.screen(ble.Point{X: r.X, Y: r.Y + r.H}),
	}
}

// cropView is the image frame of the layer in crop mode, on the screen. ghost
// is the whole image and where it is, set when the layer is drawn upright.
type cropView struct {
	corners [4]ble.Point
	ghost   *ui.Bitmap
	node    ui.Rect
}

func (cv *canvas) cropFrame() (cropView, bool) {
	e, _, paint, ok := cv.activeFill()
	if !ok || !cv.crop.active() || ble.PaintType(paint) != ble.PaintImageType {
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
	if frame.chain.Identity() {
		view.ghost = img
		view.node = cv.scrRect(frame.box)
	}
	return view, true
}

func (cv *canvas) beginCropDrag(drag *fillDrag, frame fillFrame, paint map[string]any, pt ble.Point) bool {
	e := cv.FindPath(drag.path)
	rect, ok := cv.imageRect(e, paint, frame.box)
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
	if rect.Contains(drag.grab) {
		drag.kind = "crop-move"
		return true
	}
	return false
}

// applyFillDrag moves the dragged handle or image to the pointer, writing the
// fill into the open gesture.
func (cv *canvas) applyFillDrag(d *fillDrag, pt ble.Point) {
	e := cv.FindPath(d.path)
	if e == nil {
		return
	}
	frame, ok := cv.fillFrameOf(e)
	if !ok {
		return
	}
	local := frame.local(pt)
	paint := ble.CloneValue(d.basePaint).(map[string]any)
	switch d.kind {
	case "crop-move", "crop-scale":
		cropPaint(d, paint, frame.box, local)
	case fillDragMeshVertex:
		ble.SetMeshPoint(paint, d.stop, ble.Point{X: local.X / frame.box.W, Y: local.Y / frame.box.H})
	case ble.HandleStop:
		stops, _ := paint["colors"].([]any)
		if stop, ok := stops[d.stop].(map[string]any); ok {
			stop["position"] = ble.GradientStopAt(d.spec, local, frame.box.W, frame.box.H)
		}
	default:
		ble.WriteGradient(paint, ble.DragGradientHandle(d.spec, d.kind, local, frame.box.W, frame.box.H))
	}
	cv.showError(cv.WS.EditSimple("Edit fill", func(*ble.Document) {
		cv.setProp(e, "fill", ble.ReplaceFill(d.baseFill, d.index, paint))
	}))
}

// cropPaint moves or scales the image to the pointer and stores the matching
// crop transform on the paint.
func cropPaint(d *fillDrag, paint map[string]any, box ble.Rect, local ble.Point) {
	r := d.rect
	if d.kind == "crop-move" {
		r.X += local.X - d.grab.X
		r.Y += local.Y - d.grab.Y
	} else {
		r = ble.ScaleImageRect(r, d.corner, local)
	}
	if mode, _ := paint["mode"].(string); mode == "cover" || mode == "" {
		r = ble.ConstrainCover(r, box.W, box.H)
	}
	paint["transform"] = ble.CropForImageRect(r, box.W, box.H).Value()
}

func (cv *canvas) setFill(e *ble.Expanded, label string, fill any) {
	cv.setListProp(e, "fill", label, fill)
}

// setListProp writes a layer'cv list property (`fill` or `effect`) as one undo
// step. An emptied list is removed, or set to an empty list on an instance,
// where removing the key would show the component'cv list again.
func (cv *canvas) setListProp(e *ble.Expanded, key, label string, list any) {
	if list == nil {
		if ref, _ := e.InstanceOwner(); ref != nil {
			list = []any{}
		}
	}
	if err := cv.editProps(label, e, func() { cv.setProp(e, key, list) }); err != nil {
		cv.Status = err.Error()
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
	accent, white := selectionBlue, style.RGB(255, 255, 255)
	frame, _ := cv.fillFrameOf(e)
	spec := ble.ReadGradient(paint)
	byKind := map[string]ble.Point{}
	for _, h := range handles {
		if h.Kind != ble.HandleStop {
			byKind[h.Kind] = h.at
		}
	}
	line := func(a, b ble.Point) {
		points := [][2]float32{{float32(a.X), float32(a.Y)}, {float32(b.X), float32(b.Y)}}
		p.StrokePolyline(points, 3, style.RGBA(255, 255, 255, 0.9))
		p.StrokePolyline(points, 1, accent)
	}
	switch spec.Type {
	case "radial":
		cv.drawEllipse(p, frame, spec)
		line(byKind[ble.HandleCenter], byKind[ble.HandleRadiusX])
		line(byKind[ble.HandleCenter], byKind[ble.HandleRadiusY])
	case "angular":
		line(byKind[ble.HandleCenter], byKind[ble.HandleAngle])
	default:
		line(byKind[ble.HandleStart], byKind[ble.HandleEnd])
	}
	stops, _ := paint["colors"].([]any)
	theme := cv.Doc.ThemeAt(e)
	for _, h := range handles {
		if h.Kind != ble.HandleStop {
			drawHandleDot(p, h.at, 6, white, accent, 1)
			continue
		}
		stop, _ := stops[h.Index].(map[string]any)
		c, _ := render.EvalColor(cv.Doc, stop["color"], theme)
		drawHandleDot(p, h.at, 5, c, accent, 1)
	}
}

// drawHandleDot is a round handle of radius r at the screen point at: fill in
// a white ring, edged with border.
func drawHandleDot(p *ui.Painter, at ble.Point, r float32, fill, border style.Color, borderWidth float32) {
	rc := ui.Rect{X: float32(at.X) - r, Y: float32(at.Y) - r, W: 2 * r, H: 2 * r}
	p.Fill(rc, style.RGB(255, 255, 255), r)
	p.Fill(insetRect(rc, 1.5), fill, r)
	p.Border(rc, border, borderWidth, r)
}

// drawMeshChrome draws the mesh's grid lines and its vertices, the movable ones
// filled with their colour.
func (cv *canvas) drawMeshChrome(p *ui.Painter, handles []meshVertexHandle) {
	e, _, paint, _ := cv.activeFill()
	spec := ble.ReadMesh(paint)
	colors := ble.MeshColors(paint, spec)
	at := func(col, row int) [2]float32 {
		h := handles[row*spec.Columns+col].at
		return [2]float32{float32(h.X), float32(h.Y)}
	}
	for row := range spec.Rows {
		for col := range spec.Columns {
			for _, next := range [][2]int{{col + 1, row}, {col, row + 1}} {
				if next[0] < spec.Columns && next[1] < spec.Rows {
					line := [][2]float32{at(col, row), at(next[0], next[1])}
					p.StrokePolyline(line, 3, style.RGBA(255, 255, 255, 0.6))
					p.StrokePolyline(line, 1, selectionBlue.Alpha(0.8))
				}
			}
		}
	}
	theme := cv.Doc.ThemeAt(e)
	for _, h := range handles {
		c, _ := render.EvalColor(cv.Doc, colors[h.index], theme)
		if h.fixed {
			drawHandleDot(p, h.at, 5, c, selectionBlue.Alpha(0.6), 1)
		} else {
			drawHandleDot(p, h.at, 5, c, selectionBlue, 1.5)
		}
	}
}

func (cv *canvas) drawEllipse(p *ui.Painter, frame fillFrame, spec ble.GradientSpec) {
	const steps = 48
	points := make([][2]float32, 0, steps+1)
	for i := 0; i <= steps; i++ {
		at := frame.screen(spec.EllipsePoint(2*math.Pi*float64(i)/steps, frame.box.W, frame.box.H))
		points = append(points, [2]float32{float32(at.X), float32(at.Y)})
	}
	p.StrokePolyline(points, 1, selectionBlue.Alpha(0.7))
}

// drawCropFrame outlines the image and, upright, shows the part of it that the
// layer hides faintly beside the layer.
func (cv *canvas) drawCropFrame(p *ui.Painter, view cropView) {
	accent := selectionBlue
	corners := view.corners
	if view.ghost != nil {
		whole := ui.Rect{X: float32(corners[0].X), Y: float32(corners[0].Y), W: float32(corners[2].X - corners[0].X), H: float32(corners[2].Y - corners[0].Y)}
		n := view.node
		// the four strips of the image outside the layer'cv box
		for _, strip := range []ui.Rect{
			{X: whole.X, Y: whole.Y, W: whole.W, H: n.Y - whole.Y},
			{X: whole.X, Y: n.Y + n.H, W: whole.W, H: whole.Y + whole.H - n.Y - n.H},
			{X: whole.X, Y: n.Y, W: n.X - whole.X, H: n.H},
			{X: n.X + n.W, Y: n.Y, W: whole.X + whole.W - n.X - n.W, H: n.H},
		} {
			if strip.W > 0 && strip.H > 0 {
				p.Clip(strip, 0, func() {
					p.ImageRegion(view.ghost, ui.Rect{}, whole, ui.ImageOptions{Tint: style.RGBA(255, 255, 255, 0.4)})
				})
			}
		}
	}
	outline := make([][2]float32, 0, 5)
	for i := range 5 {
		c := corners[i%4]
		outline = append(outline, [2]float32{float32(c.X), float32(c.Y)})
	}
	p.StrokePolyline(outline, 3, style.RGBA(255, 255, 255, 0.9))
	p.StrokePolyline(outline, 1.5, accent)
	for _, c := range corners {
		rc := ui.Rect{X: float32(c.X) - 4.5, Y: float32(c.Y) - 4.5, W: 9, H: 9}
		p.Fill(rc, style.RGB(255, 255, 255), 1)
		p.Border(rc, accent, 1.5, 1)
	}
}

func insetRect(r ui.Rect, d float32) ui.Rect {
	return ui.Rect{X: r.X + d, Y: r.Y + d, W: r.W - 2*d, H: r.H - 2*d}
}
