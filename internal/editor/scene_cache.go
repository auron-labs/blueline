package editor

import (
	"blueline/internal/ble"
	"blueline/internal/render"
	"image"
	"math"
	"time"

	"github.com/auron-labs/mygo/ui"
)

// heavyWork is how much a scene holds (render.Painted.Work) from where
// painting all of it takes several frames: a drawing traced from a picture
// holds hundreds of thousands of points. The cache then spares painting it
// where it can show what it has instead.
const heavyWork = 60_000

// settleAfter is how long after the last step of a zoom or a drag a heavy
// scene, shown roughly for as long, is painted exactly.
const settleAfter = 120 * time.Millisecond

// A heavy scene is painted a stretch a frame, so that no frame waits for all
// of it. stretchTime is about how long a frame paints of what a drag or a pan
// under way needs, which shares the frame with the step itself, and restTime
// of a scene painted whole once a zoom has rested. The stretches are between
// leastStretch and mostStretch of work.
const (
	stretchTime  = 4 * time.Millisecond
	restTime     = 8 * time.Millisecond
	leastStretch = heavyWork / 3
	mostStretch  = 40 * heavyWork
)

// maxLift is the longest side of the picture kept of a dragged layer, in
// pixels.
const maxLift = 8192

// sceneMargin is how far past the area showing it a very heavy scene is
// painted on every side, in the area's units: a pan within it only moves the
// bitmap. The margin is painted again ahead of a pan, a stretch a frame, once
// less than half of it is left on a side. marginWork is how much a scene
// holds from where it has one: the strip a pan uncovers then costs most of a
// frame, however thin, as every path that reaches into it is drawn from a
// mask of its own. Tests set it.
const sceneMargin = 160

var marginWork = 8 * heavyWork

// sceneView is what a scene cache is asked to show: the layout of generation
// gen, zoomed and panned. relaid is the generation of the last layout made
// anew in full: between two layouts with one value of it nothing changed but
// what the layers hold (Session.RelaidGen).
type sceneView struct {
	gen, relaid      uint64
	zoom, panX, panY float64
	// touched, when set, is how the edits since a layout generation changed
	// each node they changed (Session.TouchedSince).
	touched func(gen uint64) (map[*ble.Node]ble.Touch, bool)
}

// sceneCache keeps a painted document in a bitmap the size of the area showing
// it, and a margin larger for a scene that is heavy to paint.
// Hover, selection and the panels redraw the window constantly; a document of
// thousands of layers is painted again only when it or the viewport changes,
// and then only where it changed: a pan shifts the last bitmap and paints the
// strip it uncovers, and an edit paints where the layers it changed were and
// are now.
//
// A scene that is heavy to paint is painted less still. While it is zoomed or
// its area resized it shows the last bitmap, scaled, until that rests, and is
// then painted over several frames, a stretch in each, with the last bitmap
// showing until it is whole. While one layer of it is dragged or edited, what
// lies below that layer and what lies above are each kept as a bitmap, and a
// step paints the layer alone between them; a layer that only moves is itself
// shown from a bitmap.
type sceneCache struct {
	// canvas shows the scene; spare is the bitmap the next partial paint
	// draws into, from canvas.
	canvas, spare *ui.Canvas
	valid         bool
	gen, relaid   uint64  // the layout generations drawn
	zoom          float64 // the zoom drawn
	ox, oy        int     // where the document origin was drawn, in pixels
	drawnAt       time.Time
	extents       *render.Extents
	// roots are the top-level layers drawn, and bounds where they paint, in
	// document space.
	roots  []*ble.Expanded
	bounds map[*ble.Expanded]ble.Rect

	// rough lets the cache show a heavy scene roughly for a while: scaled, or
	// with a layer moved as a picture, and painted exactly once that rests.
	// A cache without it always paints exactly.
	rough bool
	// work is how much the scene held when all of it in view was last
	// painted, and beneath says something in it read what was painted
	// beneath it, which cannot be painted in shares. pace is how much work a
	// second paints, as the stretches painted have told, 0 before any.
	work    int
	beneath bool
	pace    float64
	// asked is the zoom and size last asked for, and askedAt when they first
	// were.
	asked   askedView
	askedAt time.Time
	// held is the scene in shares about the layer being edited, nil when it
	// is not kept so.
	held *heldScene
	// slow is the paint of the whole scene under way, nil when there is none,
	// and building the shares about a layer being painted, to be held.
	// refill is the paint of the margin a pan has used up: the bitmap moved
	// to have it on every side again, and what that uncovers.
	slow     *slowPaint
	building *sharesBuild
	refill   *slowPaint
	// exact says the bitmap last shown was the scene as asked for, and not
	// what the cache had of it. wholes counts the paints of the whole scene.
	// margin is the margin the scene was last asked to have, and sized
	// whether the bitmap was then the size asked for.
	exact  bool
	wholes int
	margin int
	sized  bool
}

// askedView is the zoom and the size in pixels a scene is asked to show.
type askedView struct {
	zoom float64
	w, h int
}

// slowPaint is a paint of a heavy scene, or of a share of it about a layer,
// over several frames: the frame it began in, which says what it is of, and
// what is painted so far.
type slowPaint struct {
	f     sceneFrame
	share render.Share
	layer *ble.Expanded
	order render.Order
	// regions, when set, are the parts of the bitmap to paint, one after the
	// other, over base moved by shift: region is the one being painted.
	regions []image.Rectangle
	region  int
	base    *ui.Canvas
	shift   image.Point
	// done holds the stretches painted before this frame's, which goes on
	// from place from; next is the bitmap this frame's stretch is painted
	// into, over done. begun says done holds any.
	done, next *ui.Canvas
	from       int
	begun      bool
	// at is the frame the last stretch was painted in, and last what it
	// found: painted again in that frame, it is the same stretch.
	at    time.Time
	last  render.Painted
	found render.Painted // what the stretches before it found
	// chasing says the paint was begun while the zoom was still going, to
	// catch up with it: it is of the zoom it began at.
	chasing bool
}

// sharesBuild is the shares of a scene about one layer being painted, a
// stretch a frame: what is below the layer, and then what is above it. The
// bitmap goes on showing the scene as it was meanwhile.
type sharesBuild struct {
	// layer is the layer they are about, as the layout the bitmap shows has
	// it, which is the layout they are painted from.
	layer        *ble.Expanded
	below, above *slowPaint
}

// heldScene is a scene in shares about one layer: what is painted below the
// layer and above it, each in a bitmap the size of the scene.
type heldScene struct {
	below, above *ui.Canvas
	// layer is the layer painted apart, as the layout drawn has it.
	layer *ble.Expanded
	// usedAt is the frame the shares were last shown in.
	usedAt time.Time

	// lift is a picture of the layer alone, for showing it moved: the part of
	// it in region, which is bounds, where all of it paints, held to about
	// what was in view. at is region's corner in pixels from the document
	// origin, and shift how far the layer has moved since.
	lift           *ui.Canvas
	at             image.Point
	bounds, region ble.Rect
	shift          ble.Point
	// rough says the scene shows the layer from lift, moved by whole pixels,
	// since roughAt.
	rough   bool
	roughAt time.Time
}

func (cv *canvas) paintScene(p *ui.Painter, r ui.Rect) {
	cv.scene.rough = true
	cv.scene.paint(p, r, cv.Doc, cv.layout, cv.Images(), sceneView{cv.LayoutGen(), cv.RelaidGen(), cv.zoom, cv.panX, cv.panY, cv.TouchedSince})
}

// scenePixel is the device pixel the scene's origin is placed on for a pan.
// Whole pixels only: the painter has already rounded every edge to the pixel
// grid, and a fractional shift would smear them across two.
func scenePixel(pan float64, scale float32) int {
	return int(math.Round(float64(float32(pan) * scale)))
}

// pixelsUI is a rectangle of the scene bitmap's pixels for the painter.
func pixelsUI(r image.Rectangle) ui.Rect {
	return ui.Rect{X: float32(r.Min.X), Y: float32(r.Min.Y), W: float32(r.Dx()), H: float32(r.Dy())}
}

// pixelsAround is r without hole, as up to four rectangles that do not overlap.
func pixelsAround(r, hole image.Rectangle) []image.Rectangle {
	hole = r.Intersect(hole)
	if hole.Empty() {
		return []image.Rectangle{r}
	}
	var out []image.Rectangle
	for _, part := range []image.Rectangle{
		image.Rect(r.Min.X, r.Min.Y, r.Max.X, hole.Min.Y),
		image.Rect(r.Min.X, hole.Max.Y, r.Max.X, r.Max.Y),
		image.Rect(r.Min.X, hole.Min.Y, hole.Min.X, hole.Max.Y),
		image.Rect(hole.Max.X, hole.Min.Y, r.Max.X, hole.Max.Y),
	} {
		if !part.Empty() {
			out = append(out, part)
		}
	}
	return out
}

// pixelArea is how many pixels r covers.
func pixelArea(r image.Rectangle) int { return r.Dx() * r.Dy() }

// sceneFrame is one paint of a scene cache: what it is asked to show, in the
// pixels of the bitmap.
type sceneFrame struct {
	c    *sceneCache
	p    *ui.Painter
	d    *ble.Document
	laid *ble.LaidOut
	// old, when set, are the top-level layers to paint in place of laid's:
	// those the bitmap shows.
	old    []*ble.Expanded
	images *render.ImageCache
	v      sceneView
	// The bitmap's size, where the document origin goes in it, and how many
	// of its pixels a document unit spans.
	w, h, ox, oy int
	px           float64
	now          time.Time
	// asked is the bitmap asked for, which is what a paint of the whole
	// scene makes: w, h, ox and oy are the bitmap there is when the frame
	// paints that where it lies.
	asked struct{ w, h, ox, oy int }
}

// wholeFrame is f for painting the bitmap asked for.
func (f *sceneFrame) wholeFrame() sceneFrame {
	of := *f
	of.w, of.h, of.ox, of.oy, of.old = f.asked.w, f.asked.h, f.asked.ox, f.asked.oy, nil
	return of
}

// paint shows d in r as v asks. It paints the bitmap again only when the
// layout generation, the zoom, the pan or r's size changed; layout is asked
// for only then.
func (c *sceneCache) paint(p *ui.Painter, r ui.Rect, d *ble.Document, layout func() *ble.LaidOut, images *render.ImageCache, v sceneView) {
	scale := p.Scale()
	// vw by vh is the area, and (vx, vy) where the document origin goes in
	// it. The bitmap asked for is the area's size and, for a heavy scene, a
	// margin more on every side; the one there is does as long as it holds
	// the area.
	vw, vh := int(math.Ceil(float64(r.W*scale))), int(math.Ceil(float64(r.H*scale)))
	vx, vy := scenePixel(v.panX, scale), scenePixel(v.panY, scale)
	heavy, m := c.heavy(), 0
	if heavy && c.work >= marginWork {
		m = int(sceneMargin * scale)
	}
	w, h := vw+2*m, vh+2*m
	if c.canvas == nil {
		c.canvas = ui.NewCanvas(w, h)
		c.valid = false
	}
	if c.extents == nil {
		c.extents = render.NewExtents()
	}
	f := &sceneFrame{c: c, p: p, d: d, images: images, v: v, w: w, h: h, ox: vx + m, oy: vy + m, px: v.zoom * float64(scale), now: p.Now()}
	f.asked.w, f.asked.h, f.asked.ox, f.asked.oy = f.w, f.h, f.ox, f.oy
	// A frame whose glyph atlas fills is painted again with its glyphs moved;
	// what this frame already drew must be drawn again too, or text corrupts.
	again := f.now.Equal(c.drawnAt)
	// holds reports whether the bitmap holds all of the area, and returns
	// where in the bitmap the area's corner is.
	holds := func() (image.Point, bool) {
		bw, bh := c.canvas.Size()
		at := image.Pt(c.ox-vx, c.oy-vy)
		return at, at.X >= 0 && at.Y >= 0 && at.X+vw <= bw && at.Y+vh <= bh
	}
	// sized reports whether the bitmap is the size asked for.
	sized := func() bool {
		bw, bh := c.canvas.Size()
		return bw == w && bh == h
	}
	// here has the frame paint the bitmap where it lies, and not moved to
	// where the area is.
	here := func() {
		f.w, f.h = c.canvas.Size()
		f.ox, f.oy = c.ox, c.oy
	}
	at, inside := holds()
	cw, ch := c.canvas.Size()
	zoomed := c.zoom != v.zoom
	// fits reports whether the bitmap is large enough to hold the area: a
	// pan past its edge then moves it by as much as the area sticks out.
	fits := cw >= vw && ch >= vh
	// wait is how long a heavy scene asked for at another zoom goes on
	// showing what it has, and far says the zoom has gone too far for that.
	var wait time.Duration
	far := false
	if zoomed {
		wait, far = c.waits(askedView{v.zoom, w, h}, f.now)
	}
	// A paint of the whole scene under way is of one zoom and size, and of
	// layers laid out as they were: a pan or an edit meanwhile is caught up
	// with once it is whole. One begun to catch up with a zoom that had gone
	// far goes on at the zoom it began at until the zoom rests.
	if s := c.slow; s != nil {
		if other := s.f.v.zoom != v.zoom; s.f.w != w || s.f.h != h || s.f.v.relaid != v.relaid || other && (!s.chasing || wait <= 0) {
			c.slow = nil
		}
	}
	// The margin is painted for the scene as the bitmap shows it, into a
	// bitmap of the size asked for.
	if s := c.refill; s != nil && (zoomed || c.gen != v.gen || c.slow != nil || s.f.w != w || s.f.h != h) {
		c.refill = nil
	}
	// roughly shows the bitmap as it is: it shows the document from its own
	// origin at its own zoom, and scaled about that origin it shows it as
	// asked for.
	roughly := func() {
		bw, bh := c.canvas.Size()
		k := v.zoom / c.zoom
		p.Clip(r, 0, func() {
			p.Image(c.canvas.Bitmap(), ui.Rect{
				X: r.X + float32((float64(vx)-float64(c.ox)*k)/float64(scale)), Y: r.Y + float32((float64(vy)-float64(c.oy)*k)/float64(scale)),
				W: float32(float64(bw) * k / float64(scale)), H: float32(float64(bh) * k / float64(scale)),
			}, ui.FillBox)
		})
		c.exact = false
	}
	// A heavy scene asked for at another zoom shows what it has until the
	// zoom has rested, and is then painted over the frames to come. A zoom
	// gone past a doubling or a halving is not waited for. A scene that is
	// not heavy is painted at once, as is one whose bitmap is too small.
	now := false
	if c.valid && !again && c.slow == nil {
		switch {
		case !heavy && (zoomed || !fits):
			now = true
		case !zoomed:
		case wait > 0 && !far:
			roughly()
			p.RepaintAfter(wait)
			return
		default:
			f.laid = layout()
			f.whole()
			c.slow.chasing = wait > 0
		}
	}
	switch {
	case again && c.held != nil && c.held.usedAt.Equal(f.now):
		f.laid = layout()
		here()
		f.paintHeldAgain()
	case !c.valid || again || now:
		if !sized() {
			c.canvas, c.spare, c.held = ui.NewCanvas(w, h), nil, nil
		}
		c.slow = nil
		f.laid = layout()
		f.paintAll()
	case c.slow != nil:
		s := c.slow
		s.f.p, s.f.now = p, f.now
		if !s.stretch(c.stretchWork(restTime)) {
			break
		}
		// The bitmap painted last is the scene.
		found := s.painted()
		c.canvas, c.spare, c.slow = s.next, nil, nil
		c.work, c.beneath, c.held = found.Work, found.Beneath, nil
		c.wholes++
		s.f.done()
		// done notes the frame as one that painted the scene, which the frame
		// painted again would take for a reason to paint all of it. The
		// painter paints this stretch again itself.
		c.drawnAt = time.Time{}
		// What was edited since the paint began is painted now, unless the
		// zoom has gone on too.
		if c.zoom == v.zoom && c.gen != v.gen {
			f.laid = layout()
			here()
			f.paintChanged()
		}
	case c.gen != v.gen || !inside && fits:
		// An edit is painted where the bitmap lies. A pan past its edge moves
		// it by as much as the area sticks out, and paints what that uncovers.
		f.laid = layout()
		here()
		if !inside {
			f.ox -= min(at.X, 0) + max(at.X+vw-cw, 0)
			f.oy -= min(at.Y, 0) + max(at.Y+vh-ch, 0)
		}
		f.paintChanged()
	case c.held != nil && c.held.rough && f.now.Sub(c.held.roughAt) >= settleAfter:
		f.laid = layout()
		here()
		f.showHeld(nil)
	}
	// While the whole scene is being painted, or was for a zoom that has gone
	// on since, the bitmap shows what it has.
	if c.slow != nil || c.zoom != v.zoom {
		roughly()
		p.AnimationFrame()
		return
	}
	// A heavy scene's bitmap too small for the area, as after the area grew,
	// is painted anew where it lacks over the frames to come.
	at, inside = holds()
	if !inside {
		if f.refilled(layout) {
			roughly()
			p.AnimationFrame()
			return
		}
		at, _ = holds()
	}
	// A layer shown moved from its picture is painted once it rests.
	if c.held != nil && c.held.rough {
		p.RepaintAfter(settleAfter - f.now.Sub(c.held.roughAt))
	}
	// While the shares about a layer are being painted, the bitmap shows the
	// layer as it was.
	if c.building != nil {
		p.AnimationFrame()
	}
	c.exact = c.building == nil && (c.held == nil || !c.held.rough)
	// A heavy scene's margin is painted ahead of the pan that would use it
	// up, once less than half of it is left on a side, and so is a bitmap of
	// another size than asked for.
	if bw, bh := c.canvas.Size(); m > 0 && c.exact && (c.refill != nil || c.held == nil) &&
		(c.refill != nil || !sized() || min(at.X, at.Y, bw-vw-at.X, bh-vh-at.Y) < m/2) {
		if f.refilled(layout) {
			p.AnimationFrame()
		}
		at, _ = holds()
	}
	// What was painted tells how heavy the scene is, and so whether it is to
	// have a margin: the next frame sees to it.
	if c.heavy() && c.work >= marginWork != (m > 0) {
		p.AnimationFrame()
	}
	c.margin, c.sized = m, sized()
	bw, bh := c.canvas.Size()
	p.Clip(r, 0, func() {
		p.Image(c.canvas.Bitmap(), ui.Rect{X: r.X - float32(at.X)/scale, Y: r.Y - float32(at.Y)/scale, W: float32(bw) / scale, H: float32(bh) / scale}, ui.FillBox)
	})
}

// refilled paints the bitmap asked for from the one there is: that one moved
// to where the area now is, and what it lacks painted, a stretch in each
// frame. It reports whether there is more of it to paint.
func (f *sceneFrame) refilled(layout func() *ble.LaidOut) bool {
	c := f.c
	if c.refill == nil {
		of := f.wholeFrame()
		of.laid = layout()
		bw, bh := c.canvas.Size()
		scene, shift := image.Rect(0, 0, of.w, of.h), image.Pt(of.ox-c.ox, of.oy-c.oy)
		c.refill = &slowPaint{
			f: of, base: c.canvas, shift: shift, regions: pixelsAround(scene, image.Rect(0, 0, bw, bh).Add(shift)),
			done: ui.NewCanvas(of.w, of.h), next: ui.NewCanvas(of.w, of.h),
		}
	}
	s := c.refill
	s.f.p, s.f.now = f.p, f.now
	if !s.stretch(c.stretchWork(stretchTime)) {
		return true
	}
	// The bitmap painted last shows the scene from where the area now is.
	c.canvas, c.ox, c.oy = s.next, s.f.ox, s.f.oy
	c.spare, c.held, c.refill = nil, nil, nil
	return false
}

// heavy reports whether the scene is heavy to paint, and may be shown
// roughly while it is.
func (c *sceneCache) heavy() bool { return c.rough && c.work >= heavyWork }

// whole has the whole scene painted as f asks for it: at once, or for a heavy
// scene over the frames to come, a stretch in each, while the bitmap shows
// what it has.
func (f *sceneFrame) whole() {
	c := f.c
	if !c.heavy() || !c.valid {
		f.paintAll()
		return
	}
	if c.slow == nil {
		of := f.wholeFrame()
		c.slow = &slowPaint{f: of, done: ui.NewCanvas(of.w, of.h), next: ui.NewCanvas(of.w, of.h)}
	}
}

// waits is how long the scene should go on showing its last bitmap rather
// than be painted for the view asked for, which is heavy to paint: until the
// zoom or the size has rested for settleAfter. far says the zoom is past a
// doubling or a halving of the bitmap's, which shows too little of the scene
// or shows it too coarsely to wait with.
func (c *sceneCache) waits(asked askedView, now time.Time) (wait time.Duration, far bool) {
	if c.asked != asked {
		c.asked, c.askedAt = asked, now
	}
	k := asked.zoom / c.zoom
	return settleAfter - now.Sub(c.askedAt), k > 2 || k < 0.5
}

// stretchWork is how much of a scene to paint in a frame for it to take
// about long, by how fast the stretches before were painted.
func (c *sceneCache) stretchWork(long time.Duration) int {
	if c.pace == 0 {
		return heavyWork
	}
	return int(min(max(c.pace*long.Seconds(), leastStretch), mostStretch))
}

// stretch paints the next stretch, work long, over the ones before, and
// reports whether that is all there was to paint: next then holds it.
// Called again in one frame, it paints the same stretch.
func (s *slowPaint) stretch(work int) bool {
	c, f := s.f.c, &s.f
	if !f.now.Equal(s.at) && !s.at.IsZero() {
		// The stretch of the frame before is done, and with its last the
		// region it was of.
		s.done, s.next, s.begun = s.next, s.done, true
		s.found.Work += s.last.Work
		s.found.Beneath = s.found.Beneath || s.last.Beneath
		if s.from = s.last.Next; s.from == 0 {
			s.region++
			s.order = render.Order{}
		}
	}
	s.at = f.now
	// Copies, for the painter to paint the stretch again with if it must.
	part := render.Part{Share: s.share, Layer: s.layer, From: s.from, Work: work, Order: &s.order}
	last, begun := s.done, s.begun
	whole := ui.Rect{W: float32(f.w), H: float32(f.h)}
	var region *image.Rectangle
	if s.region < len(s.regions) {
		region = &s.regions[s.region]
	}
	start := time.Now()
	s.next.Draw(f.p, func(cp *ui.Painter) {
		switch {
		case begun:
			cp.Image(last.Bitmap(), whole, ui.FillBox)
		case s.base != nil:
			bw, bh := s.base.Size()
			cp.Image(s.base.Bitmap(), ui.Rect{X: float32(s.shift.X), Y: float32(s.shift.Y), W: float32(bw), H: float32(bh)}, ui.FillBox)
		}
		switch {
		case region != nil:
			cp.Clip(pixelsUI(*region), 0, func() { s.last = f.draw(cp, region, &part) })
		case s.base == nil:
			s.last = f.draw(cp, nil, &part)
		default:
			// The bitmap moved holds all of it.
			s.last = render.Painted{}
		}
	})
	if took := time.Since(start); took > time.Millisecond/2 && s.last.Work > 0 {
		pace := float64(s.last.Work) / took.Seconds()
		if c.pace > 0 {
			pace = (pace + c.pace) / 2
		}
		c.pace = pace
	}
	return s.last.Next == 0 && s.region+1 >= len(s.regions)
}

// painted is what all the stretches found.
func (s *slowPaint) painted() render.Painted {
	return render.Painted{Work: s.found.Work + s.last.Work, Beneath: s.found.Beneath || s.last.Beneath}
}

// visible is the document region that region of the bitmap shows, all of the
// bitmap for nil.
func (f *sceneFrame) visible(region *image.Rectangle) ble.Rect {
	r := image.Rect(0, 0, f.w, f.h)
	if region != nil {
		r = *region
	}
	return ble.Rect{X: float64(r.Min.X-f.ox) / f.px, Y: float64(r.Min.Y-f.oy) / f.px, W: float64(r.Dx()) / f.px, H: float64(r.Dy()) / f.px}
}

// draw paints the share part of the layout into cp, a painter of a bitmap of
// the scene: what shows in region, or everywhere for nil.
func (f *sceneFrame) draw(cp *ui.Painter, region *image.Rectangle, part *render.Part) (found render.Painted) {
	// Zoom is baked into the geometry: a scaling transform would turn
	// every clip into a mask the GPU rasterises on the CPU.
	cp.Transform(ui.Translation(float32(f.ox), float32(f.oy)).Around(0, 0), func() {
		view := f.visible(region)
		// Layers of a layout before answer for their own boxes.
		boxes, roots := ble.Boxes{}, f.old
		if roots == nil {
			boxes, roots = f.laid.Boxes, f.laid.Shown()
		}
		found = render.DrawPart(f.d, cp, boxes, roots, render.Measurer{Painter: cp}, f.images, f.px, &view, true, f.c.extents, part)
	})
	return found
}

// done notes what the bitmap now shows.
func (f *sceneFrame) done() {
	c := f.c
	c.valid, c.gen, c.relaid, c.zoom, c.ox, c.oy, c.drawnAt = true, f.v.gen, f.v.relaid, f.v.zoom, f.ox, f.oy, f.now
	c.asked, c.building, c.refill = askedView{f.v.zoom, f.w, f.h}, nil, nil
	c.remember(f.d, f.laid)
}

// paintAll paints everything in view.
func (f *sceneFrame) paintAll() {
	c := f.c
	var found render.Painted
	c.canvas.Draw(f.p, func(cp *ui.Painter) { found = f.draw(cp, nil, nil) })
	c.work, c.beneath, c.held = found.Work, found.Beneath, nil
	// A frame painted again paints the scene again: one paint of it.
	if !f.now.Equal(c.drawnAt) {
		c.wholes++
	}
	f.done()
}

// paintChanged paints what a pan uncovered and what an edit changed.
func (f *sceneFrame) paintChanged() {
	c := f.c
	scene := image.Rect(0, 0, f.w, f.h)
	panned := f.ox != c.ox || f.oy != c.oy
	var area ble.Rect
	var change render.Change
	if c.gen != f.v.gen {
		fine := false
		if c.relaid == f.v.relaid && f.v.touched != nil {
			if touched, ok := f.v.touched(c.gen); ok {
				change, fine = c.extents.Changes(f.d, c.roots, f.laid.Shown(), touched)
			}
		}
		if area = change.Area; !fine {
			var ok bool
			if area, ok = c.changed(f.d, f.laid); !ok {
				f.whole()
				return
			}
		}
	}
	// Where the last bitmap's content lands in this one.
	lw, lh := c.canvas.Size()
	kept := scene.Intersect(image.Rect(0, 0, lw, lh).Add(image.Pt(f.ox-c.ox, f.oy-c.oy)))
	if kept.Empty() {
		f.whole()
		return
	}
	redraw := pixelsAround(scene, kept)
	copied := []image.Rectangle{kept}
	var dirty image.Rectangle
	if area != (ble.Rect{}) {
		// Two pixels of margin take in anti-aliased edges.
		dirty = kept.Intersect(image.Rect(
			int(math.Floor(area.X*f.px))+f.ox-2, int(math.Floor(area.Y*f.px))+f.oy-2,
			int(math.Ceil((area.X+area.W)*f.px))+f.ox+2, int(math.Ceil((area.Y+area.H)*f.px))+f.oy+2,
		))
		copied = pixelsAround(kept, dirty)
		if !dirty.Empty() {
			redraw = append(redraw, dirty)
		}
	}
	// One layer changed: where painting again all that shows there would
	// take long, the rest is kept in shares about it, and the layer painted
	// alone. The shares are kept for the layer's next change.
	if change.Layer != nil && !panned && c.rough && !c.beneath {
		about := c.held != nil && c.held.layer == change.Was
		if (about || float64(c.work)*float64(pixelArea(dirty)) >= heavyWork*float64(pixelArea(scene))) && f.paintHeld(change) {
			return
		}
	}
	c.held, c.building = nil, nil
	redrawn := 0
	for _, rr := range redraw {
		redrawn += pixelArea(rr)
	}
	// Past most of the scene, a partial paint saves nothing.
	if redrawn*10 > pixelArea(scene)*7 {
		f.whole()
		return
	}
	if c.spare != nil {
		if sw, sh := c.spare.Size(); sw != f.w || sh != f.h {
			c.spare = nil
		}
	}
	if c.spare == nil {
		c.spare = ui.NewCanvas(f.w, f.h)
	}
	last := c.canvas.Bitmap()
	shown := ui.Rect{X: float32(f.ox - c.ox), Y: float32(f.oy - c.oy), W: float32(lw), H: float32(lh)}
	c.spare.Draw(f.p, func(cp *ui.Painter) {
		for _, rr := range copied {
			cp.Clip(pixelsUI(rr), 0, func() { cp.Image(last, shown, ui.FillBox) })
		}
		for _, rr := range redraw {
			cp.Clip(pixelsUI(rr), 0, func() { f.draw(cp, &rr, nil) })
		}
	})
	c.canvas, c.spare = c.spare, c.canvas
	f.done()
}

// paintHeld paints the scene after a change to one layer of it alone, from
// the shares kept about that layer. When the layer is not the one they are
// about, they are painted first, a stretch a frame, while the bitmap shows
// the scene as it was. It reports false, having shown nothing, when the scene
// cannot be painted in shares.
func (f *sceneFrame) paintHeld(change render.Change) bool {
	c := f.c
	hs := c.held
	if hs == nil || hs.layer != change.Was {
		b := c.building
		if b == nil || b.layer != change.Was {
			// From the layout the bitmap shows: but for the layer, it
			// paints what the layout now does.
			of := *f
			of.laid, of.old = nil, c.roots
			b = &sharesBuild{layer: change.Was, below: &slowPaint{
				f: of, share: render.Below, layer: change.Was,
				done: ui.NewCanvas(f.w, f.h), next: ui.NewCanvas(f.w, f.h),
			}}
			// The bitmap of partial paints is not needed while these are.
			c.building, c.held, c.spare = b, nil, nil
		}
		stage := b.below
		if b.above != nil {
			stage = b.above
		}
		stage.f.p, stage.f.now = f.p, f.now
		if !stage.stretch(c.stretchWork(stretchTime)) {
			return true
		}
		if b.above == nil {
			// What is above goes on in the bitmap the stretches below were
			// painted over.
			b.above = &slowPaint{f: b.below.f, share: render.Above, layer: b.layer, done: b.below.done, next: ui.NewCanvas(f.w, f.h)}
			return true
		}
		c.building = nil
		if b.above.painted().Beneath {
			c.beneath = true
			return false
		}
		hs = &heldScene{below: b.below.next, above: b.above.next, layer: change.Was}
	}
	hs.layer = change.Layer
	if !change.Moved {
		hs.lift = nil
	} else if hs.lift != nil {
		hs.shift = hs.shift.Add(change.Shift)
	}
	c.held = hs
	var shown func(hs *heldScene) bool
	if change.Moved {
		shown = f.lifted
	}
	if !f.showHeld(shown) {
		c.held, c.beneath = nil, true
		return false
	}
	return true
}

// lifted has hs show its layer from its picture of it, made anew when it has
// none or the layer has moved to where the picture lacks part of it. It
// reports false when there is no picture to show: the layer is painted.
func (f *sceneFrame) lifted(hs *heldScene) bool {
	view := f.visible(nil)
	moved := func(r ble.Rect) ble.Rect { r.X += hs.shift.X; r.Y += hs.shift.Y; return r }
	if hs.lift != nil {
		need, have := moved(hs.bounds).Intersect(view), moved(hs.region).Inflate(0.5/f.px)
		if need.Empty() || need.Intersect(have) == need {
			return true
		}
	}
	bounds, ok := f.c.extents.LayerBounds(f.d, hs.layer)
	// What a drag can bring into view before the picture is made again.
	region := bounds.Intersect(view.Inflate(max(view.W, view.H) / 4))
	if !ok || region.Empty() {
		hs.lift = nil
		return false
	}
	x0, y0 := int(math.Floor(region.X*f.px)), int(math.Floor(region.Y*f.px))
	w, h := int(math.Ceil((region.X+region.W)*f.px))-x0, int(math.Ceil((region.Y+region.H)*f.px))-y0
	if w > maxLift || h > maxLift {
		hs.lift = nil
		return false
	}
	if hs.lift != nil {
		if lw, lh := hs.lift.Size(); lw != w || lh != h {
			hs.lift = nil
		}
	}
	if hs.lift == nil {
		hs.lift = ui.NewCanvas(w, h)
	}
	hs.at, hs.bounds, hs.shift = image.Pt(x0, y0), bounds, ble.Point{}
	hs.region = ble.Rect{X: float64(x0) / f.px, Y: float64(y0) / f.px, W: float64(w) / f.px, H: float64(h) / f.px}
	var found render.Painted
	hs.lift.Draw(f.p, func(cp *ui.Painter) {
		cp.Transform(ui.Translation(float32(-x0), float32(-y0)).Around(0, 0), func() {
			found = render.DrawPart(f.d, cp, f.laid.Boxes, f.laid.Shown(), render.Measurer{Painter: cp}, f.images, f.px, &hs.region, true, f.c.extents,
				&render.Part{Share: render.Alone, Layer: hs.layer})
		})
	})
	if found.Beneath {
		hs.lift = nil
		return false
	}
	return true
}

// showHeld paints the scene from the shares of c.held: what is below its
// layer, the layer, and what is above. picture, when set and true of the
// shares, shows the layer from the picture kept of it. It reports false,
// with the bitmap not to be shown, when the layer reads what is beneath it.
func (f *sceneFrame) showHeld(picture func(hs *heldScene) bool) bool {
	c, hs := f.c, f.c.held
	part := &render.Part{Share: render.Apart, Layer: hs.layer}
	hs.rough = false
	if picture != nil && picture(hs) {
		// The picture was painted on the scene's pixels, so it moves by
		// whole ones: up to half a pixel off, until the layer rests.
		dx, dy := math.Round(hs.shift.X*f.px), math.Round(hs.shift.Y*f.px)
		lw, lh := hs.lift.Size()
		at := ui.Rect{X: float32(float64(hs.at.X) + dx), Y: float32(float64(hs.at.Y) + dy), W: float32(lw), H: float32(lh)}
		part.Instead = func(p *ui.Painter, _ ui.Rect) { p.Image(hs.lift.Bitmap(), at, ui.FillBox) }
		if hs.shift != (ble.Point{}) {
			hs.rough, hs.roughAt = true, f.now
		}
	}
	whole := ui.Rect{W: float32(f.w), H: float32(f.h)}
	var found render.Painted
	c.canvas.Draw(f.p, func(cp *ui.Painter) {
		cp.Image(hs.below.Bitmap(), whole, ui.FillBox)
		found = f.draw(cp, nil, part)
		cp.Image(hs.above.Bitmap(), whole, ui.FillBox)
	})
	if found.Beneath {
		return false
	}
	hs.usedAt = f.now
	f.done()
	return true
}

// paintHeldAgain paints again what this frame painted from the shares.
func (f *sceneFrame) paintHeldAgain() {
	hs := f.c.held
	var picture func(hs *heldScene) bool
	if hs.lift != nil {
		// Made anew, as what else this frame drew is.
		hs.lift = nil
		picture = f.lifted
	}
	if !f.showHeld(picture) {
		f.paintAll()
	}
}

// changed is where, in document space, laid paints differently from the
// layout last drawn: where the layers it laid out anew paint now and the ones
// it replaced painted. ok is false when the layers changed order, which a
// partial paint cannot follow.
func (c *sceneCache) changed(d *ble.Document, laid *ble.LaidOut) (r ble.Rect, ok bool) {
	was := make(map[*ble.Expanded]int, len(c.roots))
	for i, e := range c.roots {
		was[e] = i
	}
	var painted []ble.Rect
	last := -1
	for _, e := range laid.Shown() {
		i, kept := was[e]
		if !kept {
			if b, ok := c.extents.Bounds(d, laid.Boxes, e); ok {
				painted = append(painted, b)
			}
			continue
		}
		if i < last {
			return ble.Rect{}, false
		}
		last = i
		delete(was, e)
	}
	for e := range was {
		if b, ok := c.bounds[e]; ok {
			painted = append(painted, b)
		}
	}
	r, _ = ble.UnionAll(painted...)
	return r, true
}

// remember notes the layers just drawn and where they paint, which the next
// paint compares its layout with.
func (c *sceneCache) remember(d *ble.Document, laid *ble.LaidOut) {
	c.roots = laid.Shown()
	c.bounds = make(map[*ble.Expanded]ble.Rect, len(c.roots))
	for _, e := range c.roots {
		if b, ok := c.extents.Bounds(d, laid.Boxes, e); ok {
			c.bounds[e] = b
		}
	}
}
