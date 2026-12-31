package editor

// canvas_view.go: the canvas view: painting the design and the editor's marks
// on it, the text editor floating over it, and pointer and key input.

import (
	"blueline/internal/ble"
	"blueline/internal/render"
	"blueline/internal/session"
	"math"

	"github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

// workMinWidth is the least width of the canvas and the inspector beside it,
// which the left panel leaves them.
func (a *editorApp) workMinWidth() float32 {
	if a.cv.showInspector {
		return narrowCanvasWidth + inspectorSize.min
	}
	return narrowCanvasWidth
}

func (a *editorApp) canvas() {
	c := ui.Current()
	ui.Column().Style(style.Grow(1), style.MinWidth(narrowCanvasWidth), style.Height(style.Fill), style.Overflow(style.Clip)).Children(func() {
		a.postRefresh = func() { c.Post(changed) }
		el := ui.Column().Style(style.Grow(1), style.Height(style.Fill), style.Background(palette.canvas), style.Overflow(style.Clip),
			style.Cursor(live(func() style.CursorShape { return a.cv.cursor }))).
			Draw(func(p *ui.Painter, r ui.Rect) { a.drawCanvas(p, r, canvasColors) }).
			Focusable().
			Label("Design canvas").
			OnPointer(a.canvasPointer).
			OnPointerMove(func(x, y float32) { a.canvasHover(ble.Point{X: float64(x), Y: float64(y)}) }).
			OnScroll(a.canvasScroll).
			OnPinch(a.canvasPinch).
			OnKey(func(ev ui.KeyEvent) bool { return a.canvasKey(ui.InputKeyDown, ev) }).
			OnKeyUp(func(ev ui.KeyEvent) bool { return a.canvasKey(ui.InputKeyUp, ev) }).
			ObserveInput(func(ev ui.InputEvent) {
				if ev.Kind == ui.InputCommand {
					a.canvasInput(ev)
				}
			}).
			OnFocus(func(focused bool) {
				// A held key's release goes elsewhere once the canvas loses focus.
				if !focused {
					a.cv.spaceDown, a.cv.zoomDown = false, false
				}
			}).
			OnHover(func(in bool) {
				if a.cv.pointerOff = !in; a.cv.pointerOff {
					a.cv.updateHover()
					changed()
				}
			})
		a.canvasEl = el
		// Presentation reads its keys from the canvas, and the button or menu
		// that started it holds the focus.
		ui.Watch(live(a.cv.present.active), func(presenting, _ bool) {
			if presenting {
				el.Focus()
			}
		})
		// Dropping a row dragged from the Assets tab places it at the point.
		el.OnDrop(func(v string, at ui.Point) {
			pt := ble.Point{X: 60, Y: 60}
			if x, y, inside := el.WindowToLocal(at.X, at.Y); inside {
				dp := a.cv.toDoc(ble.Point{X: float64(x), Y: float64(y)})
				a.cv.actAt(dp)
				pt = dp.Sub(a.cv.drawOrigin())
			}
			a.dropAsset(v, pt)
		})
		// The canvas draws what the editor holds: paint again as it changes.
		ui.Effect(func() {
			revision.Get()
			el.Repaint()
		})
		ui.Show(live(a.cv.compare.active), func() { a.compareOverlay(el) })
		a.canvasContextMenu()
		a.moveDialogView()
		ui.Show(live(func() bool { return a.cv.find.open }), a.findBar)
		a.findShortcut()
		// The editor's controls would cover links in the slide.
		ui.Show(live(func() bool { return !a.cv.present.active() }), func() {
			a.toolStrip()
			a.zoomControl()
			a.statusNotice()
			a.outlinesNotice()
		})
		ui.DynamicOn(live(a.textEditPath), func(path string) {
			if path != "" {
				a.textEditOverlay(el, path)
			}
		})
		ui.DynamicOn(live(func() string { return a.cv.titleEdit }), func(id string) {
			if id != "" {
				a.sectionTitleOverlay(el, id)
			}
		})
	})
}

// textEditPath is the layer being edited on the canvas, "" for none.
func (a *editorApp) textEditPath() string {
	if a.cv.textEdit.active() {
		return a.cv.textEdit.path
	}
	return ""
}

// textEditGeometry is where the editor of the text layer at path floats, in
// the window, and the font size it shows. It reports false once the layer is
// gone.
func (a *editorApp) textEditGeometry(canvasEl ui.Element, path string) (box ui.Rect, fontSize float32, ok bool) {
	s := a.cv
	e := s.FindPath(path)
	if e == nil {
		return ui.Rect{}, 0, false
	}
	b, found := s.layout().Boxes.Get(e)
	if !found {
		return ui.Rect{}, 0, false
	}
	cb, sr := canvasEl.Bounds(), s.scrRect(b)
	fs := propNum(s.Session, e, "fontSize") * s.zoom
	if fs <= 0 {
		fs = 16 * s.zoom
	}
	return ui.Rect{X: cb.X + sr.X, Y: cb.Y + sr.Y, W: max(80, sr.W+12), H: max(float32(fs)*1.6, sr.H+12)}, float32(fs), true
}

// textEditOverlay floats a live text editor over the edited node.
// Edits write through on every keystroke, coalesced.
func (a *editorApp) textEditOverlay(canvasEl ui.Element, path string) {
	s := a.cv
	e := s.FindPath(path)
	if e == nil {
		s.commitTextEdit()
		ui.Current().Post(changed)
		return
	}
	geometry := func() (ui.Rect, float32) {
		box, fs, _ := a.textEditGeometry(canvasEl, path)
		return box, fs
	}
	buf := bound(func() string { return s.textEdit.buf }, func(v string) { s.textEdit.buf = v })
	ui.Overlay(func() {
		s.textEdit.area = ui.TextArea(buf)
		s.textEdit.area.
			OnTextKey(func(k ui.TextKey) bool {
				if k.Key == ui.KeyEscape {
					s.commitTextEdit()
					changed()
					return true
				}
				return false
			}).
			OnChange(s.liveTextEdit).
			Style(style.Position(style.Absolute),
				style.Left(live(func() float32 { b, _ := geometry(); return b.X })),
				style.Top(live(func() float32 { b, _ := geometry(); return b.Y })),
				style.Width(live(func() float32 { b, _ := geometry(); return b.W })),
				style.Height(live(func() float32 { b, _ := geometry(); return b.H })),
				style.Font(propStr(s.Session, e, "fontFamily")),
				style.FontSize(live(func() float32 { _, fs := geometry(); return fs }))).
			Key("textedit-" + path).
			AutoFocus()
	})
}

// canvasInk is the colour of what the editor draws on the canvas outside the
// design: the screens' and components' names, section outlines and the pixel
// grid, which follow the canvas's appearance.
type canvasInk struct{ label, component, grid, section style.Color }

var canvasColors = canvasInk{
	label:     style.LightDark(style.Hex("#5F636B"), style.Hex("#8A8A92")),
	component: style.LightDark(style.Hex("#A050DC"), style.Hex("#B87AE8")),
	grid:      style.LightDark(style.RGBA(60, 64, 74, 0.14), style.RGBA(237, 237, 239, 0.08)),
	section:   style.LightDark(style.RGBA(60, 64, 74, 0.24), style.RGBA(237, 237, 239, 0.18)),
}

// selectionBlue marks what the canvas's tools act on: selection, handles,
// guides being dragged and the marquee, the same in either appearance.
// unavailableGrey marks a handle that cannot be dragged.
var selectionBlue, unavailableGrey = style.Hex("#087CFA"), style.Hex("#8A8F98")

func (a *editorApp) drawCanvas(p *ui.Painter, r ui.Rect, ink canvasInk) {
	s := a.cv
	s.UseMeasurer(render.Measurer{Painter: p})
	s.viewW, s.viewH = float64(r.W), float64(r.H)
	a.canvasWidth = r.W
	// The first frame fits the content; the panels that show the zoom hear of it
	// after the frame.
	if s.fitPending && s.viewW > 0 && s.viewH > 0 {
		if u, ok := s.CanvasBounds(); !ok {
			s.shownEmpty = true
		} else {
			s.fitPending = false
			// A design opened empty, as one an agent has just made, fits
			// the content that arrives later only when it lands out of
			// sight: what the person draws is where they are looking.
			view := ui.Rect{W: float32(s.viewW), H: float32(s.viewH)}
			if !s.shownEmpty || view.Intersect(s.scrRect(u)).Empty() {
				s.fitRect(u, s.viewW, s.viewH)
				a.refresh()
			}
		}
	}
	if s.RevealSelection && s.viewW > 0 && s.viewH > 0 {
		s.RevealSelection = false
		s.zoomFitSel()
		a.refresh()
	}
	if s.compare.fit && s.viewW > 0 && s.viewH > 0 {
		s.compare.fit = false
		if box, found := s.comparedBox(); found && box.W > 0 && box.H > 0 {
			s.fitRect(box, s.viewW, s.viewH)
			a.refresh()
		}
	}
	if s.outlines.fit && s.viewW > 0 && s.viewH > 0 {
		s.outlines.fit = false
		s.zoomFitOutlines()
		a.refresh()
	}

	p.Clip(r, 0, func() {
		// pixel grid at high zoom (⌘')
		if a.cv.sh.prefs.PixelGrid && s.zoom >= 4 {
			gx := mathMod(s.panX, s.zoom)
			gy := mathMod(s.panY, s.zoom)
			line := ink.grid
			for x := float32(gx); x < r.W; x += float32(s.zoom) {
				p.Line(r.X+x, r.Y, r.X+x, r.Y+r.H, 1, line)
			}
			for y := float32(gy); y < r.H; y += float32(s.zoom) {
				p.Line(r.X, r.Y+y, r.X+r.W, r.Y+y, 1, line)
			}
		}

		// presentation mode fits the current slide.
		if e := s.presentSlide(); e != nil {
			b, ok := s.layout().Boxes.Get(e)
			if ok {
				scale, origin := s.presentFit(b)
				p.Fill(r, style.RGBA(0, 0, 0, 1), 0)
				p.Transform(ui.Scaling(float32(scale), float32(scale)).Then(ui.Translation(r.X+float32(origin.X), r.Y+float32(origin.Y))).Around(0, 0), func() {
					render.Draw(s.Doc, p, s.layout().Boxes, []*ble.Expanded{e}, render.Measurer{Painter: p}, s.Images(), scale)
				})
			}
			return
		}

		// Sections lie behind the screens.
		p.Transform(ui.Translation(r.X, r.Y).Around(0, 0), func() { s.drawSections(p, ui.Rect{W: r.W, H: r.H}, ink) })

		s.paintScene(p, r)

		p.Transform(ui.Translation(r.X, r.Y).Around(0, 0), func() {
			s.drawFindMatches(p, ui.Rect{W: r.W, H: r.H})
			a.drawChrome(p, ui.Rect{W: r.W, H: r.H}, ink)
		})
	})
}

func mathMod(v, m float64) float64 {
	v = math.Mod(v, m)
	if v < 0 {
		v += m
	}
	return v
}

// drawChrome paints selection outlines, handles, marquee and guides in
// screen space.
func (a *editorApp) drawChrome(p *ui.Painter, r ui.Rect, ink canvasInk) {
	s := a.cv
	accent := selectionBlue
	laid := s.layout() // also gathers the components and slots below
	s.drawOutlines(p)

	if s.Enter != "" {
		if e := s.FindPath(s.Enter); e != nil {
			if b, ok := s.layout().Boxes.Get(e); ok {
				p.Border(s.scrRect(b), selectionBlue.Alpha(0.5490), 2, 0)
			}
		}
	}
	// component origins and instances get a violet identity
	violet := style.RGB(160, 80, 220)
	onScreen := func(b ui.Rect) bool { return b.X < r.W && b.Y < r.H && b.X+b.W > 0 && b.Y+b.H > 0 }
	for _, e := range s.Components() {
		if r2 := s.scrRect(laid.Boxes.At(e)); onScreen(r2) {
			p.StrokeDashed(r2, style.RGBA(160, 80, 220, 0.6275), 0, 1)
		}
	}
	// empty slots are hatched with diagonal lines; this is canvas chrome and
	// never part of an export
	if !s.pathEdit.active() {
		for _, e := range s.Slots() {
			if r2 := s.scrRect(laid.Boxes.At(e)); onScreen(r2) {
				drawSlotHatch(p, r2)
			}
		}
	}
	for _, e := range s.SelectionNodes() {
		col := accent
		if e.Node.Type == "ref" || e.Node.Reusable() {
			col = violet
		}
		s.outlineNode(p, e, col, 1.5)
		s.markInCopies(p, e, col)
	}
	a.drawHoverOutline(p, accent)
	s.drawLabels(p, r, ink)
	s.drawSwitchers(p)
	s.drawAgentActivity(p, r)
	s.drawCommentPins(p, r)
	s.drawFillChrome(p)
	s.drawSpacingHandles(p)
	// handles on the union box, or on the drawn shape of a lone rotated node
	if handles, ok := s.handlePoints(); ok {
		heightOnly := s.heightOnly()
		for i, hx := range handles {
			if heightOnly && i != 1 && i != 5 {
				continue
			}
			p.Fill(ui.Rect{X: float32(hx.X) - 3.5, Y: float32(hx.Y) - 3.5, W: 7, H: 7}, style.RGB(255, 255, 255), 1)
			p.Border(ui.Rect{X: float32(hx.X) - 3.5, Y: float32(hx.Y) - 3.5, W: 7, H: 7}, accent, 1, 1)
		}
	}
	if s.drag == nil {
		a.drawHoverDistances(p)
	}
	if g := s.drag; g != nil {
		for _, mk := range g.spacing {
			s.drawSpacingMark(p, mk, spacingPink)
		}
		for _, gd := range g.guides {
			if gd.vertical {
				x := gd.at*s.zoom + s.panX
				p.Line(r.X+float32(x), r.Y+float32(gd.from*s.zoom+s.panY), r.X+float32(x), r.Y+float32(gd.to*s.zoom+s.panY), 1, style.RGB(240, 80, 120))
			} else {
				y := gd.at*s.zoom + s.panY
				p.Line(r.X+float32(gd.from*s.zoom+s.panX), r.Y+float32(y), r.X+float32(gd.to*s.zoom+s.panX), r.Y+float32(y), 1, style.RGB(240, 80, 120))
			}
		}
		if g.kind == gestReorder {
			r := s.scrRect(g.flowLine)
			if g.flowVert {
				r.Y, r.H = r.Y-1, 2
			} else {
				r.X, r.W = r.X-1, 2
			}
			p.Fill(r, accent, 0)
		}
		if g.kind == gestMarquee || g.kind == gestZoom {
			mr := ble.Rect{
				X: min(g.start.X, g.last.X), Y: min(g.start.Y, g.last.Y),
				W: math.Abs(g.last.X - g.start.X), H: math.Abs(g.last.Y - g.start.Y),
			}
			mr2 := s.scrRect(mr)
			p.Fill(mr2, selectionBlue.Alpha(0.1176), 0)
			p.Border(mr2, selectionBlue.Alpha(0.6275), 1, 0)
		}
		if g.kind == gestDraw && g.drawR.W > 0 {
			p.StrokeDashed(s.scrRect(g.drawR), accent, 0, 1)
		}
	}

	s.pen.draw(a, p)
	s.pathEdit.draw(a, p)
}

// drawPenChrome strokes a pen-point path and draws its anchors and
// bezier handles (screen space).
func (a *editorApp) drawPenChrome(p *ui.Painter, pts []penPoint, closed bool, sel int) {
	s := a.cv
	accent := selectionBlue
	sp := func(pt ble.Point) (float32, float32) {
		return float32(pt.X*s.zoom + s.panX), float32(pt.Y*s.zoom + s.panY)
	}
	if len(pts) > 1 {
		b := penBounds(pts)
		if g, err := render.ParseSVGPath(penGeometry(pts, closed, b.X, b.Y)); err == nil {
			path := g.Path(float32(b.X*s.zoom+s.panX), float32(b.Y*s.zoom+s.panY), float32(s.zoom), float32(s.zoom))
			p.StrokePath(path, 1.5, selectionBlue.Alpha(0.7843))
		}
	}
	for i, pt := range pts {
		px, py := sp(pt.P)
		for _, h := range [2]*ble.Point{pt.C1, pt.C2} {
			if h == nil {
				continue
			}
			hx, hy := sp(*h)
			p.Line(px, py, hx, hy, 1, selectionBlue.Alpha(0.4706))
			p.Fill(ui.Rect{X: hx - 3, Y: hy - 3, W: 6, H: 6}, style.RGB(255, 255, 255), 3)
			p.Border(ui.Rect{X: hx - 3, Y: hy - 3, W: 6, H: 6}, accent, 1, 3)
		}
		fill := style.RGB(255, 255, 255)
		if i == sel || i == 0 && len(pts) > 2 && s.Tool == session.ToolPen {
			fill = accent
		}
		p.Fill(ui.Rect{X: px - 4, Y: py - 4, W: 8, H: 8}, fill, 1)
		p.Border(ui.Rect{X: px - 4, Y: py - 4, W: 8, H: 8}, accent, 1.5, 1)
	}
}

func (cv *canvas) outlineNode(p *ui.Painter, e *ble.Expanded, col style.Color, width float32) {
	b, ok := cv.layout().Boxes.Get(e)
	if !ok {
		return
	}
	if c := cv.chainOf(e); !c.Identity() {
		q := drawnQuad(c, b)
		outline := make([][2]float32, 0, 5)
		for i := range 5 {
			pt := cv.toScreen(q[i%4])
			outline = append(outline, [2]float32{float32(pt.X), float32(pt.Y)})
		}
		p.StrokePolyline(outline, width, col)
		return
	}
	p.Border(cv.scrRect(b), col, width, 0)
}

// markInCopies lightly outlines a selected layer in the other copies of a
// screen shown at all its sizes.
func (cv *canvas) markInCopies(p *ui.Painter, e *ble.Expanded, col style.Color) {
	laid := cv.layout()
	for _, c := range laid.Copies(screenOf(e).Node.ID) {
		twin := laid.ByPathAt(e.Path(), c.CopyBreakpoint())
		if twin == nil || twin == e {
			continue
		}
		if on, ok := cv.Doc.EvalBool(twin.Node, "enabled", cv.Doc.ThemeAt(twin)); ok && !on {
			continue
		}
		cv.outlineNode(p, twin, col.Alpha(0.45), 1)
	}
}

// hoveredLayer is what a click would select, or the layer under the pointer in
// the Layers panel; nil for none and during a gesture.
func (cv *canvas) hoveredLayer() *ble.Expanded {
	if cv.drag != nil {
		return nil
	}
	if cv.layerHover != "" {
		return cv.FindPath(cv.layerHover)
	}
	return cv.layout().ByPathAt(cv.hover, cv.hoverCopy)
}

func (a *editorApp) drawHoverOutline(p *ui.Painter, accent style.Color) {
	if e := a.cv.hoveredLayer(); e != nil {
		a.cv.outlineNode(p, e, accent, 1.5)
	}
}

// canvasPointer is a press, the moves while it lasts and its release.
func (a *editorApp) canvasPointer(ev ui.PointerEvent) {
	in := ui.InputEvent{Mods: ev.Mods, X: ev.X, Y: ev.Y, Button: ev.Button, Clicks: ev.Clicks, Pointer: ev.Pointer, Pressure: ev.Pressure}
	switch ev.Kind {
	case ui.PointerPress:
		in.Kind = ui.InputPointerDown
		pointerHeld = false // a drag on the canvas keeps the panels following it
		a.canvasInput(in)
	case ui.PointerMove:
		s := a.cv
		s.deepHeld = ev.Mods&ui.Cmd != 0
		if s.drag != nil {
			s.dragMove(evPt(in), in)
		} else {
			s.trackHover(evPt(in), ev.Mods&ui.Alt != 0)
		}
	case ui.PointerRelease, ui.PointerCancel:
		in.Kind, in.Canceled = ui.InputPointerUp, ev.Kind == ui.PointerCancel
		a.canvasInput(in)
	}
	changed()
}

// canvasHover follows the pointer over the canvas while no button is down.
func (a *editorApp) canvasHover(pt ble.Point) {
	mods := ui.Current().Modifiers()
	a.cv.deepHeld = mods&ui.Cmd != 0
	if a.cv.trackHover(pt, mods&ui.Alt != 0) {
		changed()
	}
}

// canvasScroll zooms or pans. ⌘/Ctrl+scroll always zooms; WheelZoom makes bare
// scroll zoom too. Shift turns vertical scroll into horizontal pan.
func (a *editorApp) canvasScroll(ev ui.ScrollEvent) bool {
	shiftTaps.cancel()
	s := a.cv
	at := ble.Point{X: float64(ev.X), Y: float64(ev.Y)}
	switch {
	case ev.Mods&ui.Ctrl != 0 || ev.Mods&ui.Cmd != 0 || a.cv.sh.prefs.WheelZoom:
		f := math.Exp(-float64(ev.DY) * 0.002)
		if a.cv.sh.prefs.InvertWheel {
			f = 1 / f
		}
		s.zoomAt(at, f)
	case ev.Mods&ui.Shift != 0:
		s.panX -= float64(ev.DY)
	default:
		s.panX -= float64(ev.DX)
		s.panY -= float64(ev.DY)
	}
	s.hoverPt = at
	s.updateHover()
	changed()
	return true
}

func (a *editorApp) canvasPinch(p ui.Pinch) {
	at := ble.Point{X: float64(p.X), Y: float64(p.Y)}
	a.cv.zoomAt(at, float64(p.Scale))
	a.cv.hoverPt = at
	a.cv.updateHover()
	changed()
}

// canvasKey is a key pressed or released with the canvas focused.
func (a *editorApp) canvasKey(kind ui.InputKind, ev ui.KeyEvent) bool {
	handled := a.canvasInput(ui.InputEvent{Kind: kind, Key: ev.Key, Physical: ev.Physical, Code: ev.Code, Mods: ev.Mods, Repeat: ev.Repeat})
	changed()
	return handled
}

// canvasInput handles the input of the kinds the canvas hears as an
// InputEvent: presses and releases, keys and the edit commands of the menus.
func (a *editorApp) canvasInput(ev ui.InputEvent) bool {
	s := a.cv
	switch ev.Kind { //nolint:exhaustive // text and compose events are ignored here
	case ui.InputCommand:
		return s.editCommand(ev.Text)
	case ui.InputPointerDown:
		if ev.Button != 0 && s.present.active() {
			return true
		}
		if ev.Button == 2 || ev.Button == 1 {
			s.drag = &gesture{kind: gestPan, screen: evPt(ev), pressScreen: evPt(ev), secondary: ev.Button == 1}
			return true
		}
		if ev.Button != 0 {
			return false
		}
		s.press(evPt(ev), ev)
		s.updateHover()
		return true
	case ui.InputPointerUp:
		click := s.drag != nil && s.drag.secondary && !s.drag.moved
		s.drop(evPt(ev), ev)
		if click && ev.Button == 1 && !ev.Canceled {
			a.openCanvasMenu(evPt(ev))
		}
		s.hoverPt = evPt(ev)
		s.updateHover()
		return true
	case ui.InputKeyDown:
		if ev.Key == ui.KeyEscape && a.browser.open {
			a.closeBrowserOnEscape()
			return true
		}
		if ev.Key == ui.KeySpace && !ev.Repeat && !s.present.active() {
			s.spaceDown = true
			s.updateHover()
			return true
		}
		if ev.Key == ui.KeyZ && !ev.Repeat && ev.Mods&(ui.Cmd|ui.Ctrl|ui.Shift) == 0 &&
			!s.textEdit.active() && !s.pathEdit.active() && !s.present.active() {
			s.zoomDown = true
			s.updateHover()
			return true
		}
		s.deepHeld = ev.Mods&ui.Cmd != 0
		handled := s.key(ev)
		return s.trackHover(s.hoverPt, ev.Mods&ui.Alt != 0) || handled
	case ui.InputKeyUp:
		s.deepHeld = ev.Mods&ui.Cmd != 0
		if ev.Key == ui.KeySpace {
			s.spaceDown = false
			s.updateHover()
			return true
		}
		if ev.Key == ui.KeyZ {
			s.zoomDown = false
			s.updateHover()
			return true
		}
		return s.trackHover(s.hoverPt, ev.Mods&ui.Alt != 0)
	}
	return false
}

func drawSlotHatch(p *ui.Painter, r ui.Rect) {
	const gap = 8
	line := style.RGBA(160, 80, 220, 0.4)
	p.Clip(r, 0, func() {
		for off := -r.H; off < r.W; off += gap {
			p.Line(r.X+off, r.Y+r.H, r.X+off+r.H, r.Y, 1, line)
		}
	})
	p.Border(r, style.RGBA(160, 80, 220, 0.55), 1, 0)
}
